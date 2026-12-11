package replay

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/robfig/cron/v3"

	"lazyoption/internal/broker"
	"lazyoption/internal/broker/sim"
	"lazyoption/internal/executor"
	"lazyoption/internal/scanner"
	"lazyoption/internal/settings"
	"lazyoption/internal/store"
)

// MarketDataSource extends broker.MarketDataProvider with timeline discovery for replay.
type MarketDataSource interface {
	broker.MarketDataProvider
	Timestamps(from, to time.Time) ([]time.Time, error)
	TradingDates(from, to time.Time) (map[string]bool, error)
}

// Config configures a historical replay run.
type Config struct {
	From                  time.Time
	To                    time.Time
	CronSpec              string
	InitialCash           float64
	InitialPositions      []broker.Position
	CommissionPerContract float64
	SlippagePerShare      float64
	FillModel             string
	RiskFreeRate          float64
	StrategyID            *int64
	StepMode              string // "auto" (default) or "every_bar"
}

// Result summarizes an executed historical replay.
type Result struct {
	From                time.Time         `json:"from"`
	To                  time.Time         `json:"to"`
	ElapsedMs           int64             `json:"elapsed_ms"`
	ScanRuns            int               `json:"scan_runs"`
	TotalSignals        int               `json:"total_signals"`
	OrdersPlaced        int               `json:"orders_placed"`
	OrdersFilled        int               `json:"orders_filled"`
	OrdersExpired       int               `json:"orders_expired"`
	Assignments         int               `json:"assignments"`
	Expirations         int               `json:"expirations"`
	InitialEquity       float64           `json:"initial_equity"`
	FinalEquity         float64           `json:"final_equity"`
	TotalReturnPct      float64           `json:"total_return_pct"`
	AnnualizedReturnPct float64           `json:"annualized_return_pct"`
	MaxDrawdownPct      float64           `json:"max_drawdown_pct"`
	RealizedPL          float64           `json:"realized_pl"`
	UnrealizedPL        float64           `json:"unrealized_pl"`
	TotalCommissions    float64           `json:"total_commissions"`
	EquityCurve         []sim.EquityPoint `json:"equity_curve"`
	FinalPositions      []broker.Position `json:"final_positions"`
	Ledger              []sim.LedgerEvent `json:"ledger"`
}

// Runner drives Scanner and Executor over historical market data using a virtual Clock.
type Runner struct {
	store  store.Store
	cfgMgr *settings.Manager
	clock  *sim.Clock
	md     MarketDataSource
	cfg    Config
}

// New constructs a replay Runner.
func New(st store.Store, cfgMgr *settings.Manager, clock *sim.Clock, md MarketDataSource, cfg Config) *Runner {
	if clock == nil {
		clock = sim.NewClock(cfg.From)
	}
	return &Runner{
		store:  st,
		cfgMgr: cfgMgr,
		clock:  clock,
		md:     md,
		cfg:    cfg,
	}
}

// Run executes the accelerated replay loop and returns performance summary metrics.
func (r *Runner) Run(ctx context.Context) (*Result, error) {
	if r.md == nil {
		return nil, fmt.Errorf("market data source is required")
	}
	if r.cfg.To.Before(r.cfg.From) {
		return nil, fmt.Errorf("replay end time %s is before start time %s", r.cfg.To, r.cfg.From)
	}

	wallStart := time.Now()
	loc := nyLocation()

	cronSpec := strings.TrimSpace(r.cfg.CronSpec)
	if cronSpec == "" {
		cronSpec = "0 10 * * 1-5"
	}
	sched, err := cron.ParseStandard(cronSpec)
	if err != nil {
		return nil, fmt.Errorf("parse cron %q: %w", cronSpec, err)
	}

	// Force offline manual risk-free rate so Scanner never calls Treasury XML over HTTP.
	rate := r.cfg.RiskFreeRate
	if rate <= 0 {
		rate = settings.DefaultRiskFreeRate
	}
	curCfg := r.cfgMgr.Get()
	if _, err := r.cfgMgr.Update(settings.UpdateInput{
		TradierEnv:         curCfg.TradierEnv,
		TradierAccountID:   curCfg.TradierAccountID,
		RiskFreeRateMode:   "manual",
		RiskFreeRateManual: &rate,
	}); err != nil {
		return nil, fmt.Errorf("configure offline risk-free rate: %w", err)
	}

	simBroker := sim.New(r.clock, r.md, sim.Config{
		InitialCash:           r.cfg.InitialCash,
		InitialPositions:      r.cfg.InitialPositions,
		CommissionPerContract: r.cfg.CommissionPerContract,
		SlippagePerShare:      r.cfg.SlippagePerShare,
		FillModel:             r.cfg.FillModel,
	})

	sc := scanner.New(r.store, r.cfgMgr)
	ex := executor.New(r.store, r.cfgMgr)

	sc.SetClock(r.clock.Now)
	ex.SetClock(r.clock.Now)
	ex.SetMarketHoursOnly(false)
	mdFactory := func(broker.Credentials) (broker.MarketDataProvider, error) {
		return r.md, nil
	}
	sc.SetMarketDataFactory(mdFactory)
	ex.SetMarketDataFactory(mdFactory)
	tradingFactory := func(broker.Credentials) (broker.TradingBroker, string, error) {
		return simBroker, "replay", nil
	}
	sc.SetTradingBrokerFactory(tradingFactory)
	ex.SetTradingBrokerFactory(tradingFactory)

	type exitClock struct {
		hour   int
		minute int
	}
	exitClocks := make(map[string]exitClock)
	hasExitStrategies := false
	addExitStrategy := func(st *store.StrategyRecord) {
		if st == nil || !st.Enabled || !st.ExitEnabled {
			return
		}
		hasExitStrategies = true
		if h, m, ok := store.ParseClockHHMM(st.ExitTimeET); ok {
			key := fmt.Sprintf("%02d:%02d", h, m)
			exitClocks[key] = exitClock{hour: h, minute: m}
		}
	}
	if r.cfg.StrategyID != nil {
		if st, sErr := r.store.GetStrategy(*r.cfg.StrategyID); sErr == nil {
			addExitStrategy(st)
		}
	} else if strats, sErr := r.store.ListStrategies(); sErr == nil {
		for i := range strats {
			addExitStrategy(&strats[i])
		}
	}

	if sq, ok := r.store.(*store.SQLiteStore); ok {
		sq.SetClock(r.clock.Now)
	}

	tradingDates, err := r.md.TradingDates(r.cfg.From, r.cfg.To)
	if err != nil {
		return nil, fmt.Errorf("load trading dates: %w", err)
	}

	marketTS, err := r.md.Timestamps(r.cfg.From, r.cfg.To)
	if err != nil {
		return nil, fmt.Errorf("load market timestamps: %w", err)
	}

	isCron := make(map[int64]bool)
	isClose := make(map[int64]bool)
	isExitTime := make(map[int64]bool)
	timelineMap := make(map[int64]time.Time, len(marketTS)+len(tradingDates)*(2+len(exitClocks)))

	for _, t := range marketTS {
		ns := t.UnixNano()
		timelineMap[ns] = t.In(loc)
	}

	// Build cron trigger timestamps filtered to actual trading dates.
	cursor := r.cfg.From.In(loc).Add(-time.Second)
	for {
		next := sched.Next(cursor)
		if next.After(r.cfg.To) {
			break
		}
		dateKey := next.In(loc).Format("2006-01-02")
		if tradingDates[dateKey] {
			ns := next.UnixNano()
			isCron[ns] = true
			timelineMap[ns] = next.In(loc)
		}
		cursor = next
	}

	// Add 16:00 ET market-close settlement & equity snapshot points, plus any intraday forced-close timestamps.
	for dateStr := range tradingDates {
		d, pErr := time.ParseInLocation("2006-01-02", dateStr, loc)
		if pErr != nil {
			continue
		}
		for _, ec := range exitClocks {
			exitT := time.Date(d.Year(), d.Month(), d.Day(), ec.hour, ec.minute, 0, 0, loc)
			if exitT.Before(r.cfg.From) || exitT.After(r.cfg.To) {
				continue
			}
			ns := exitT.UnixNano()
			isExitTime[ns] = true
			timelineMap[ns] = exitT
		}
		closeT := time.Date(d.Year(), d.Month(), d.Day(), 16, 0, 0, 0, loc)
		if closeT.Before(r.cfg.From) || closeT.After(r.cfg.To) {
			continue
		}
		ns := closeT.UnixNano()
		isClose[ns] = true
		timelineMap[ns] = closeT
	}

	timeline := make([]time.Time, 0, len(timelineMap))
	for _, t := range timelineMap {
		timeline = append(timeline, t)
	}
	sort.Slice(timeline, func(i, j int) bool {
		return timeline[i].Before(timeline[j])
	})

	stepMode := strings.ToLower(strings.TrimSpace(r.cfg.StepMode))
	if stepMode == "" {
		stepMode = "auto"
	}

	scanRuns := 0
	totalSignals := 0

	for _, t := range timeline {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		default:
		}

		ns := t.UnixNano()
		if stepMode == "auto" && !simBroker.HasOpenOrders() && !isCron[ns] && !isClose[ns] && !isExitTime[ns] {
			continue
		}

		r.clock.Set(t)

		changed, err := simBroker.Step(ctx, t)
		if err != nil {
			return nil, fmt.Errorf("sim step at %s: %w", t.Format(time.RFC3339), err)
		}
		if changed {
			if _, sErr := ex.SyncOrders(ctx); sErr != nil {
				return nil, fmt.Errorf("sync orders at %s: %w", t.Format(time.RFC3339), sErr)
			}
		}

		if hasExitStrategies && (isCron[ns] || isClose[ns] || isExitTime[ns] || stepMode == "every_bar") {
			exitRes, exitErr := ex.SuperviseExitRules(ctx)
			if exitErr != nil {
				return nil, fmt.Errorf("supervise exits at %s: %w", t.Format(time.RFC3339), exitErr)
			}
			if exitRes.ExitsTriggered > 0 {
				exitChanged, stepErr := simBroker.Step(ctx, t)
				if stepErr != nil {
					return nil, fmt.Errorf("post-exit sim step at %s: %w", t.Format(time.RFC3339), stepErr)
				}
				if exitChanged {
					if _, sErr := ex.SyncOrders(ctx); sErr != nil {
						return nil, fmt.Errorf("post-exit sync orders at %s: %w", t.Format(time.RFC3339), sErr)
					}
				}
			}
		}

		if isCron[ns] {
			outcome, err := sc.Scan(ctx, "replay", r.cfg.StrategyID)
			if err != nil {
				return nil, fmt.Errorf("scan at %s: %w", t.Format(time.RFC3339), err)
			}
			scanRuns++
			totalSignals += outcome.Run.SignalCount

			orderCount, warnings := ex.ExecuteAuto(ctx, executor.AutoExecuteInput{
				RunID:        outcome.Run.ID,
				Mode:         outcome.Mode,
				AccountID:    outcome.AccountID,
				Strategies:   outcome.Strategies,
				Positions:    outcome.Positions,
				OptionBP:     outcome.OptionBP,
				HasAccountBP: outcome.HasAccountBP,
			})
			if orderCount > 0 || len(warnings) > 0 {
				allErrors := append(append([]string{}, outcome.ScanErrors...), warnings...)
				errMsg := strings.Join(allErrors, "; ")
				if err := r.store.FinishScanRun(outcome.Run.ID, outcome.Run.Status, outcome.Run.SignalCount, orderCount, errMsg); err != nil {
					return nil, fmt.Errorf("finish scan run: %w", err)
				}
			}

			changed2, err := simBroker.Step(ctx, t)
			if err != nil {
				return nil, fmt.Errorf("post-scan sim step at %s: %w", t.Format(time.RFC3339), err)
			}
			if changed2 {
				if _, sErr := ex.SyncOrders(ctx); sErr != nil {
					return nil, fmt.Errorf("post-scan sync orders at %s: %w", t.Format(time.RFC3339), sErr)
				}
			}
		}

		if isClose[ns] {
			simBroker.RecordEquityPoint(ctx, t)
		}
	}

	sum := simBroker.Summary(ctx)
	curve := simBroker.EquityCurve()
	finalPositions, _ := simBroker.GetPositions(ctx, "replay")
	if finalPositions == nil {
		finalPositions = []broker.Position{}
	}
	totalRetPct := 0.0
	annRetPct := 0.0
	if sum.InitialEquity > 0 {
		totalRetPct = ((sum.FinalEquity - sum.InitialEquity) / sum.InitialEquity) * 100.0
		days := r.cfg.To.Sub(r.cfg.From).Hours() / 24.0
		if days >= 1 {
			annRetPct = (math.Pow(sum.FinalEquity/sum.InitialEquity, 365.0/days) - 1.0) * 100.0
		}
	}

	return &Result{
		From:                r.cfg.From,
		To:                  r.cfg.To,
		ElapsedMs:           time.Since(wallStart).Milliseconds(),
		ScanRuns:            scanRuns,
		TotalSignals:        totalSignals,
		OrdersPlaced:        sum.OrdersPlaced,
		OrdersFilled:        sum.OrdersFilled,
		OrdersExpired:       sum.OrdersExpired,
		Assignments:         sum.Assignments,
		Expirations:         sum.Expirations,
		InitialEquity:       sum.InitialEquity,
		FinalEquity:         sum.FinalEquity,
		TotalReturnPct:      totalRetPct,
		AnnualizedReturnPct: annRetPct,
		MaxDrawdownPct:      computeMaxDrawdownPct(curve),
		RealizedPL:          sum.RealizedPL,
		UnrealizedPL:        sum.UnrealizedPL,
		TotalCommissions:    sum.TotalCommissions,
		EquityCurve:         curve,
		FinalPositions:      finalPositions,
		Ledger:              simBroker.Ledger(),
	}, nil
}

// CopyStrategies copies all strategies from src store into dst store.
func CopyStrategies(src, dst store.Store) (int, error) {
	strats, err := src.ListStrategies()
	if err != nil {
		return 0, fmt.Errorf("list source strategies: %w", err)
	}
	copied := 0
	for _, st := range strats {
		st.ID = 0
		if _, err := dst.CreateStrategy(st); err != nil {
			return copied, fmt.Errorf("copy strategy %q: %w", st.Name, err)
		}
		copied++
	}
	return copied, nil
}

// CopySelectedStrategies copies selected strategies (or all enabled strategies if ids is empty)
// from src into dst with Enabled=true and returns the copied strategy snapshots.
func CopySelectedStrategies(src, dst store.Store, ids []int64) ([]store.StrategyRecord, error) {
	all, err := src.ListStrategies()
	if err != nil {
		return nil, fmt.Errorf("list source strategies: %w", err)
	}

	selected := make(map[int64]bool, len(ids))
	for _, id := range ids {
		selected[id] = true
	}

	var snapshots []store.StrategyRecord
	for _, st := range all {
		if len(ids) > 0 {
			if !selected[st.ID] {
				continue
			}
		} else if !st.Enabled {
			continue
		}
		orig := st
		st.ID = 0
		st.Enabled = true
		created, err := dst.CreateStrategy(st)
		if err != nil {
			return snapshots, fmt.Errorf("copy strategy %q: %w", st.Name, err)
		}
		orig.Enabled = true
		_ = created
		snapshots = append(snapshots, orig)
	}
	if snapshots == nil {
		snapshots = []store.StrategyRecord{}
	}
	return snapshots, nil
}

func computeMaxDrawdownPct(curve []sim.EquityPoint) float64 {
	if len(curve) == 0 {
		return 0
	}
	peak := curve[0].TotalEquity
	maxDD := 0.0
	for _, pt := range curve {
		if pt.TotalEquity > peak {
			peak = pt.TotalEquity
		}
		if peak > 0 {
			dd := ((peak - pt.TotalEquity) / peak) * 100.0
			if dd > maxDD {
				maxDD = dd
			}
		}
	}
	return maxDD
}

func nyLocation() *time.Location {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		return time.FixedZone("EST", -5*3600)
	}
	return loc
}
