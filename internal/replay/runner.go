package replay

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"lazyoption/internal/broker"
	"lazyoption/internal/broker/sim"
	"lazyoption/internal/domain"
	"lazyoption/internal/engine"
	"lazyoption/internal/executor"
	"lazyoption/internal/marketclock"
	"lazyoption/internal/scanner"
	"lazyoption/internal/store"
)

// MarketDataSource extends broker.MarketDataProvider with timeline discovery for replay.
type MarketDataSource interface {
	broker.MarketDataProvider
	Timestamps(from, to time.Time) ([]time.Time, error)
	TradingDates(from, to time.Time) (map[string]bool, error)
}

// Progress reports replay execution progress across trading days.
type Progress struct {
	CompletedDays int     `json:"completed_days"`
	TotalDays     int     `json:"total_days"`
	CurrentDate   string  `json:"current_date,omitempty"`
	ProgressPct   float64 `json:"progress_pct"`
}

// Config configures a historical replay run.
type Config struct {
	From                  time.Time
	To                    time.Time
	InitialCash           float64
	InitialPositions      []broker.Position
	CommissionPerContract float64
	Slippage              float64
	RiskFreeRate          float64
	RiskPolicy            engine.PortfolioRiskSpec
	StrategyID            *int64
	OnProgress            func(Progress)
}

// Result summarizes an executed historical replay.
type Result struct {
	From                time.Time            `json:"from"`
	To                  time.Time            `json:"to"`
	ElapsedMs           int64                `json:"elapsed_ms"`
	ScanRuns            int                  `json:"scan_runs"`
	TotalSignals        int                  `json:"total_signals"`
	OrdersPlaced        int                  `json:"orders_placed"`
	OrdersFilled        int                  `json:"orders_filled"`
	OrdersExpired       int                  `json:"orders_expired"`
	Assignments         int                  `json:"assignments"`
	Expirations         int                  `json:"expirations"`
	InitialEquity       float64              `json:"initial_equity"`
	FinalEquity         float64              `json:"final_equity"`
	TotalReturnPct      float64              `json:"total_return_pct"`
	AnnualizedReturnPct float64              `json:"annualized_return_pct"`
	MaxDrawdownPct      float64              `json:"max_drawdown_pct"`
	MaxDrawdownUSD      float64              `json:"max_drawdown_usd"`
	PeakCollateral      float64              `json:"peak_collateral"`
	RealizedPL          float64              `json:"realized_pl"`
	UnrealizedPL        float64              `json:"unrealized_pl"`
	TotalCommissions    float64              `json:"total_commissions"`
	EquityCurve         []domain.EquityPoint `json:"equity_curve"`
	FinalPositions      []broker.Position    `json:"final_positions"`
	Ledger              []sim.LedgerEvent    `json:"ledger"`
}

// Runner drives Scanner and Executor over historical market data using a virtual Clock.
type Runner struct {
	store store.ExecutionStore
	clock *domain.Clock
	md    MarketDataSource
	cfg   Config
}

// New constructs a replay Runner backed by an isolated ExecutionStore (typically *store.ReplayStore).
func New(st store.ExecutionStore, clock *domain.Clock, md MarketDataSource, cfg Config) *Runner {
	if clock == nil {
		clock = domain.NewClock(cfg.From)
	}
	return &Runner{
		store: st,
		clock: clock,
		md:    md,
		cfg:   cfg,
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

	rate := r.cfg.RiskFreeRate
	if rate <= 0 {
		rate = engine.DefaultRiskFreeRate
	}

	simBroker := sim.New(r.clock, r.md, sim.Config{
		InitialCash:           r.cfg.InitialCash,
		InitialPositions:      r.cfg.InitialPositions,
		CommissionPerContract: r.cfg.CommissionPerContract,
		Slippage:              r.cfg.Slippage,
	})

	sc := scanner.NewReplay(r.store, scanner.ReplayEnv{
		Clock:         r.clock.Now,
		RiskFreeRate:  rate,
		MarketData:    r.md,
		TradingBroker: simBroker,
	})
	ex := executor.NewReplay(r.store, executor.ReplayEnv{
		Clock:                 r.clock.Now,
		RiskFreeRate:          rate,
		CommissionPerContract: r.cfg.CommissionPerContract,
		MarketData:            r.md,
		TradingBroker:         simBroker,
	})
	ex.SetMarketHoursOnly(true)

	exitOffsets := make(map[int]bool)
	hasExitStrategies := false
	hasPriceOrDTEExits := false
	maxExitOffset := 0
	var activeStrategies []store.StrategyRecord
	registerStrategy := func(st *store.StrategyRecord) {
		if st == nil {
			return
		}
		cp := *st
		cp.Spec = engine.NormalizeSpec(cp.Spec)
		activeStrategies = append(activeStrategies, cp)
		if len(cp.Spec.Exits) == 0 {
			return
		}
		hasExitStrategies = true
		if cp.Spec.HasUnconditionalIntradayPriceExits() {
			hasPriceOrDTEExits = true
		}
		for _, exRule := range cp.Spec.Exits {
			if strings.EqualFold(exRule.Trigger.Type, "dte_lte") && exRule.Trigger.OnlyWithinMinOfClose <= 0 {
				hasPriceOrDTEExits = true
			}
		}
		for _, offset := range cp.Spec.ExitMinutesBeforeClose() {
			exitOffsets[offset] = true
			if offset > maxExitOffset {
				maxExitOffset = offset
			}
		}
		for _, offset := range cp.Spec.ConditionalExitWindows() {
			exitOffsets[offset] = true
			if offset > maxExitOffset {
				maxExitOffset = offset
			}
		}
	}
	if r.cfg.StrategyID != nil {
		if st, sErr := r.store.GetStrategy(*r.cfg.StrategyID); sErr == nil {
			registerStrategy(st)
		}
	} else if strats, sErr := r.store.ListStrategies(); sErr == nil {
		for i := range strats {
			registerStrategy(&strats[i])
		}
	}

	marketTS, err := r.md.Timestamps(r.cfg.From, r.cfg.To)
	if err != nil {
		return nil, fmt.Errorf("load market timestamps: %w", err)
	}

	var tradingDates map[string]bool
	if len(marketTS) > 0 {
		tradingDates = make(map[string]bool)
		for _, t := range marketTS {
			tradingDates[t.In(loc).Format("2006-01-02")] = true
		}
	} else {
		tradingDates, err = r.md.TradingDates(r.cfg.From, r.cfg.To)
		if err != nil {
			return nil, fmt.Errorf("load trading dates: %w", err)
		}
	}

	scheduledScans := make(map[int64][]int64)
	scheduledSeen := make(map[int64]map[int64]bool)
	isClose := make(map[int64]bool)
	isExitTime := make(map[int64]bool)
	timelineMap := make(map[int64]time.Time, len(marketTS)+len(tradingDates)*(2+len(exitOffsets)))

	for _, t := range marketTS {
		ns := t.UnixNano()
		timelineMap[ns] = t.In(loc)
	}

	addScanTrigger := func(t time.Time, strategyID int64) {
		if t.Before(r.cfg.From) || t.After(r.cfg.To) {
			return
		}
		ns := t.UnixNano()
		if scheduledSeen[ns] == nil {
			scheduledSeen[ns] = make(map[int64]bool)
		}
		if scheduledSeen[ns][strategyID] {
			return
		}
		scheduledSeen[ns][strategyID] = true
		scheduledScans[ns] = append(scheduledScans[ns], strategyID)
		timelineMap[ns] = t.In(loc)
	}

	// Build per-strategy scan triggers from each strategy's own schedule configuration (fixed_times or interval).
	sortedDates := make([]string, 0, len(tradingDates))
	for dateStr := range tradingDates {
		sortedDates = append(sortedDates, dateStr)
	}
	sort.Strings(sortedDates)

	for _, st := range activeStrategies {
		mode := store.NormalizeScheduleMode(st.Spec.Schedule.Mode)
		weekdayAllowed := func(d time.Time) bool {
			if len(st.Spec.Schedule.Weekdays) == 0 {
				return true
			}
			wd := int(d.Weekday())
			for _, allowed := range st.Spec.Schedule.Weekdays {
				if allowed == wd {
					return true
				}
			}
			return false
		}
		inEntryWindow := func(t time.Time) bool {
			ew := st.Spec.Schedule.EntryWindow
			if ew == nil {
				return true
			}
			hhmm := t.Format("15:04")
			if ew.Start != "" && hhmm < ew.Start {
				return false
			}
			if ew.End != "" && hhmm > ew.End {
				return false
			}
			return true
		}
		stratMaxExitMin := 0
		for _, off := range st.Spec.ExitMinutesBeforeClose() {
			if off > stratMaxExitMin {
				stratMaxExitMin = off
			}
		}

		switch {
		case mode == "fixed_times" && len(st.Spec.Schedule.FixedTimes) > 0:
			for _, dateStr := range sortedDates {
				d, pErr := time.ParseInLocation("2006-01-02", dateStr, loc)
				if pErr != nil || !weekdayAllowed(d) {
					continue
				}
				openT, closeT := sessionBoundsOrDefault(d, loc)
				cutoff := closeT
				if stratMaxExitMin > 0 {
					cutoff = closeT.Add(-time.Duration(stratMaxExitMin) * time.Minute)
				}
				for _, hhmm := range st.Spec.Schedule.FixedTimes {
					h, m, ok := store.ParseClockHHMM(hhmm)
					if !ok {
						continue
					}
					trigT := time.Date(d.Year(), d.Month(), d.Day(), h, m, 0, 0, loc)
					if trigT.Before(openT) || !trigT.Before(closeT) || !inEntryWindow(trigT) {
						continue
					}
					if stratMaxExitMin > 0 && !trigT.Before(cutoff) {
						continue
					}
					addScanTrigger(trigT, st.ID)
				}
			}

		case mode == "interval":
			intervalMin := st.Spec.Schedule.IntervalMin
			if intervalMin <= 0 {
				intervalMin = 15
			}
			step := time.Duration(intervalMin) * time.Minute
			for _, dateStr := range sortedDates {
				d, pErr := time.ParseInLocation("2006-01-02", dateStr, loc)
				if pErr != nil || !weekdayAllowed(d) {
					continue
				}
				openT, closeT := sessionBoundsOrDefault(d, loc)
				cutoff := closeT
				hasCutoff := stratMaxExitMin > 0
				if hasCutoff {
					cutoff = closeT.Add(-time.Duration(stratMaxExitMin) * time.Minute)
				}
				for trigT := openT; trigT.Before(closeT); trigT = trigT.Add(step) {
					if hasCutoff && !trigT.Before(cutoff) {
						break
					}
					if !inEntryWindow(trigT) {
						continue
					}
					addScanTrigger(trigT, st.ID)
				}
			}

		default:
			for _, dateStr := range sortedDates {
				d, pErr := time.ParseInLocation("2006-01-02", dateStr, loc)
				if pErr != nil || !weekdayAllowed(d) {
					continue
				}
				trigT := time.Date(d.Year(), d.Month(), d.Day(), 10, 0, 0, 0, loc)
				if inEntryWindow(trigT) {
					addScanTrigger(trigT, st.ID)
				}
			}
		}
	}

	// Add session-close settlement & equity snapshot points (16:00 ET regular, 13:00 ET early close),
	// plus any intraday forced-close timestamps (close - exit_minutes_before_close).
	exitWindowStartByDate := make(map[string]int64, len(tradingDates))
	for dateStr := range tradingDates {
		d, pErr := time.ParseInLocation("2006-01-02", dateStr, loc)
		if pErr != nil {
			continue
		}
		openT, closeT := sessionBoundsOrDefault(d, loc)
		if maxExitOffset > 0 {
			winStart := closeT.Add(-time.Duration(maxExitOffset) * time.Minute)
			if winStart.Before(openT) {
				winStart = openT
			}
			exitWindowStartByDate[dateStr] = winStart.UnixNano()
		}
		for offsetMin := range exitOffsets {
			exitT := closeT.Add(-time.Duration(offsetMin) * time.Minute)
			if exitT.Before(openT) {
				exitT = openT
			}
			if exitT.Before(r.cfg.From) || exitT.After(r.cfg.To) {
				continue
			}
			ns := exitT.UnixNano()
			isExitTime[ns] = true
			timelineMap[ns] = exitT
		}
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

	scanRuns := 0
	totalSignals := 0
	totalDays := len(sortedDates)
	completedDays := 0
	lastProgressEmit := time.Time{}

	emitProgress := func(currentDate string, force bool) {
		if r.cfg.OnProgress == nil || totalDays <= 0 {
			return
		}
		nowWall := time.Now()
		if !force && !lastProgressEmit.IsZero() && nowWall.Sub(lastProgressEmit) < 250*time.Millisecond {
			return
		}
		lastProgressEmit = nowWall
		pct := math.Round(float64(completedDays)*1000.0/float64(totalDays)) / 10.0
		if pct < 0 {
			pct = 0
		} else if pct > 100 {
			pct = 100
		}
		r.cfg.OnProgress(Progress{
			CompletedDays: completedDays,
			TotalDays:     totalDays,
			CurrentDate:   currentDate,
			ProgressPct:   pct,
		})
	}
	if totalDays > 0 {
		emitProgress(sortedDates[0], true)
	}

	for _, t := range timeline {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		default:
		}

		ns := t.UnixNano()
		dueIDs := scheduledScans[ns]
		hasScan := len(dueIDs) > 0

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

		inRegularHours := marketclock.IsRegularMarketHours(t)

		if inRegularHours && simBroker.HasOpenOrders() {
			supRes, supErr := ex.SuperviseOpenOrders(ctx)
			if supErr != nil {
				return nil, fmt.Errorf("supervise open orders at %s: %w", t.Format(time.RFC3339), supErr)
			}
			if supRes.FallbackSubmitted > 0 {
				fbChanged, fbErr := simBroker.Step(ctx, t)
				if fbErr != nil {
					return nil, fmt.Errorf("sim step after TTL fallback at %s: %w", t.Format(time.RFC3339), fbErr)
				}
				if fbChanged {
					if _, sErr := ex.SyncOrders(ctx); sErr != nil {
						return nil, fmt.Errorf("sync orders after TTL fallback at %s: %w", t.Format(time.RFC3339), sErr)
					}
				}
			}
		}

		if inRegularHours && hasExitStrategies && simBroker.HasOpenPositions() {
			shouldCheckExits := hasPriceOrDTEExits || isExitTime[ns]
			if !shouldCheckExits && maxExitOffset > 0 {
				if winStart, ok := exitWindowStartByDate[t.In(loc).Format("2006-01-02")]; ok && ns >= winStart {
					shouldCheckExits = true
				}
			}
			if shouldCheckExits {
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
		}

		if hasScan {
			for _, stratID := range dueIDs {
				sid := stratID
				outcome, err := sc.Scan(ctx, "replay", &sid)
				if err != nil {
					return nil, fmt.Errorf("scan at %s: %w", t.Format(time.RFC3339), err)
				}
				scanRuns++
				totalSignals += outcome.Run.SignalCount

				var acctEquity float64
				if bal, aErr := simBroker.GetBalances(ctx, outcome.AccountID); aErr == nil {
					acctEquity = bal.TotalEquity
				}
				orderCount, warnings := ex.ExecuteAuto(ctx, executor.AutoExecuteInput{
					RunID:         outcome.Run.ID,
					Mode:          outcome.Mode,
					AccountID:     outcome.AccountID,
					Strategies:    outcome.Strategies,
					Positions:     outcome.Positions,
					OptionBP:      outcome.OptionBP,
					HasAccountBP:  outcome.HasAccountBP,
					AccountEquity: acctEquity,
					PortfolioRisk: r.cfg.RiskPolicy,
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
		}

		if isClose[ns] {
			simBroker.RecordEquityPoint(ctx, t)
			completedDays++
			if completedDays > totalDays {
				completedDays = totalDays
			}
			emitProgress(t.In(loc).Format("2006-01-02"), completedDays == totalDays)
		}
	}
	if totalDays > 0 && completedDays < totalDays {
		completedDays = totalDays
		emitProgress(sortedDates[totalDays-1], true)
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

	maxDDPct, maxDDUSD := computeMaxDrawdown(curve, sum.InitialEquity)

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
		MaxDrawdownPct:      maxDDPct,
		MaxDrawdownUSD:      math.Round(maxDDUSD*100) / 100,
		PeakCollateral:      sum.PeakCollateral,
		RealizedPL:          sum.RealizedPL,
		UnrealizedPL:        sum.UnrealizedPL,
		TotalCommissions:    sum.TotalCommissions,
		EquityCurve:         curve,
		FinalPositions:      finalPositions,
		Ledger:              simBroker.Ledger(),
	}, nil
}

// StrategyCopyStore is the minimal store subset required to copy strategies between stores.
type StrategyCopyStore interface {
	ListStrategies() ([]store.StrategyRecord, error)
	CreateStrategy(rec store.StrategyRecord) (store.StrategyRecord, error)
}

// CopyStrategies copies all strategies from src store into dst store.
func CopyStrategies(src, dst StrategyCopyStore) (int, error) {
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
func CopySelectedStrategies(src, dst StrategyCopyStore, ids []int64) ([]store.StrategyRecord, error) {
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
		if len(ids) > 0 && !selected[st.ID] {
			continue
		}
		orig := st
		st.ID = 0
		created, err := dst.CreateStrategy(st)
		if err != nil {
			return snapshots, fmt.Errorf("copy strategy %q: %w", st.Name, err)
		}
		_ = created
		snapshots = append(snapshots, orig)
	}
	if snapshots == nil {
		snapshots = []store.StrategyRecord{}
	}
	return snapshots, nil
}

func computeMaxDrawdownPct(curve []domain.EquityPoint, initialEquity float64) float64 {
	pct, _ := computeMaxDrawdown(curve, initialEquity)
	return pct
}

func computeMaxDrawdown(curve []domain.EquityPoint, initialEquity float64) (float64, float64) {
	if len(curve) == 0 {
		return 0, 0
	}
	peak := curve[0].TotalEquity
	if initialEquity > 0 {
		peak = initialEquity
	}
	maxDDPct := 0.0
	maxDDUSD := 0.0
	for _, pt := range curve {
		if pt.TotalEquity > peak {
			peak = pt.TotalEquity
		}
		if peak > 0 {
			ddUSD := peak - pt.TotalEquity
			if ddUSD > maxDDUSD {
				maxDDUSD = ddUSD
			}
			ddPct := (ddUSD / peak) * 100.0
			if ddPct > maxDDPct {
				maxDDPct = ddPct
			}
		}
	}
	return maxDDPct, maxDDUSD
}

func sessionBoundsOrDefault(d time.Time, loc *time.Location) (time.Time, time.Time) {
	if openT, closeT, ok := marketclock.SessionBounds(d); ok {
		return openT, closeT
	}
	return time.Date(d.Year(), d.Month(), d.Day(), 9, 30, 0, 0, loc),
		time.Date(d.Year(), d.Month(), d.Day(), 16, 0, 0, 0, loc)
}

func nyLocation() *time.Location {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		return time.FixedZone("EST", -5*3600)
	}
	return loc
}
