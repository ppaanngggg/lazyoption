package scanner

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"
	"unicode"

	"lazyoption/internal/broker"
	"lazyoption/internal/broker/alpaca"
	"lazyoption/internal/engine"
	"lazyoption/internal/rates"
	"lazyoption/internal/settings"
	"lazyoption/internal/store"
)

// AccountContext holds resolved brokerage credentials and account state for a strategy or account group.
type AccountContext struct {
	BrokerAccountID   *int64
	BrokerAccountName string
	AccountID         string
	Mode              string
	Credentials       broker.Credentials
	Positions         []broker.Position
	Balance           broker.Balance
	OptionBP          float64
	HasAccountBP      bool
}

// SymbolDiagnostic captures filter inputs and skip reasons for one (strategy, symbol) evaluation.
type SymbolDiagnostic struct {
	StrategyID  int64   `json:"strategy_id"`
	Symbol      string  `json:"symbol"`
	Spot        float64 `json:"spot,omitempty"`
	SessionOpen float64 `json:"session_open,omitempty"`
	PriorClose  float64 `json:"prior_close,omitempty"`
	VWAP        float64 `json:"vwap,omitempty"`
	ORBHigh     float64 `json:"orb_high,omitempty"`
	ORBLow      float64 `json:"orb_low,omitempty"`
	GapPct      float64 `json:"gap_pct,omitempty"`
	ATMIV       float64 `json:"atm_iv,omitempty"`
	SignalCount int     `json:"signal_count"`
	SkipReason  string  `json:"skip_reason,omitempty"`
}

// ScanDiagnostics is serialized into scan_runs.diagnostics_json for live-vs-backtest auditing.
type ScanDiagnostics struct {
	EvaluatedAt string             `json:"evaluated_at"`
	Symbols     []SymbolDiagnostic `json:"symbols,omitempty"`
	Warnings    []string           `json:"warnings,omitempty"`
}

// ScanOutcome holds the persisted scan run and the context needed by downstream execution.
type ScanOutcome struct {
	Run              store.ScanRunRecord
	Strategies       []store.StrategyRecord
	Positions        []broker.Position
	OptionBP         float64
	HasAccountBP     bool
	Mode             string
	AccountID        string
	StrategyAccounts map[int64]AccountContext
	ScanErrors       []string
	Diagnostics      ScanDiagnostics
}

// ReplayEnv injects deterministic, self-contained dependencies for offline backtest scanning
// with zero access to live broker_accounts, live settings.Manager, or Treasury HTTP fetches.
type ReplayEnv struct {
	Clock         func() time.Time
	RiskFreeRate  float64
	MarketData    broker.MarketDataProvider
	TradingBroker broker.TradingBroker
}

// Scanner orchestrates option-chain fetching, strategy evaluation, and signal persistence.
type Scanner struct {
	store             store.ExecutionStore
	liveStore         store.Store       // nil in replay mode
	settings          *settings.Manager // nil in replay mode
	isReplay          bool
	replayRate        float64
	marketDataFactory broker.MarketDataFactory
	tradingFactory    broker.TradingBrokerFactory
	treasuryBaseURL   string
	nowFunc           func() time.Time
	priorCloseMu      sync.Mutex
	priorCloseCache   map[string]float64
}

// New constructs a Scanner backed by the given live store and settings manager.
func New(st store.Store, cfg *settings.Manager) *Scanner {
	return &Scanner{
		store:             st,
		liveStore:         st,
		settings:          cfg,
		marketDataFactory: selectMarketData,
		tradingFactory:    selectTradingBroker,
		treasuryBaseURL:   rates.DefaultTreasuryXMLURL,
		nowFunc:           time.Now,
	}
}

// NewReplay constructs a self-contained Scanner for offline backtest replay with zero live DB or settings access.
func NewReplay(st store.ExecutionStore, env ReplayEnv) *Scanner {
	clock := env.Clock
	if clock == nil {
		clock = time.Now
	}
	rate := env.RiskFreeRate
	if rate <= 0 {
		rate = engine.DefaultRiskFreeRate
	}
	return &Scanner{
		store:      st,
		isReplay:   true,
		replayRate: rate,
		nowFunc:    clock,
		marketDataFactory: func(broker.Credentials) (broker.MarketDataProvider, error) {
			return env.MarketData, nil
		},
		tradingFactory: func(broker.Credentials) (broker.TradingBroker, string, error) {
			return env.TradingBroker, "replay", nil
		},
	}
}

// SetClock overrides the clock used for scan timestamps and DTE evaluation (intended for replay/tests).
func (sc *Scanner) SetClock(fn func() time.Time) {
	if fn == nil {
		sc.nowFunc = time.Now
		return
	}
	sc.nowFunc = fn
}

func (sc *Scanner) now() time.Time {
	if sc.nowFunc != nil {
		return sc.nowFunc()
	}
	return time.Now()
}

// SetMarketDataFactory overrides how the scanner resolves its market data provider.
func (sc *Scanner) SetMarketDataFactory(fn broker.MarketDataFactory) {
	if fn == nil {
		sc.marketDataFactory = selectMarketData
		return
	}
	sc.marketDataFactory = fn
}

// SetTradingBrokerFactory overrides how the scanner resolves its trading broker.
func (sc *Scanner) SetTradingBrokerFactory(fn broker.TradingBrokerFactory) {
	if fn == nil {
		sc.tradingFactory = selectTradingBroker
		return
	}
	sc.tradingFactory = fn
}

// SetBrokerFactory overrides both market data and trading broker factories from a composite BrokerFactory.
func (sc *Scanner) SetBrokerFactory(fn broker.BrokerFactory) {
	if fn == nil {
		sc.marketDataFactory = selectMarketData
		sc.tradingFactory = selectTradingBroker
		return
	}
	sc.marketDataFactory = func(creds broker.Credentials) (broker.MarketDataProvider, error) {
		b, _, err := fn(creds)
		return b, err
	}
	sc.tradingFactory = func(creds broker.Credentials) (broker.TradingBroker, string, error) {
		return fn(creds)
	}
}

// SetTreasuryBaseURL overrides the Treasury XML feed base URL (intended for tests).
func (sc *Scanner) SetTreasuryBaseURL(url string) {
	if strings.TrimSpace(url) == "" {
		sc.treasuryBaseURL = rates.DefaultTreasuryXMLURL
		return
	}
	sc.treasuryBaseURL = url
}

func resolveAccountCredentials(st store.Store, cfg settings.Config, brokerAccountID *int64) (*store.BrokerAccountRecord, broker.Credentials, error) {
	if brokerAccountID == nil {
		return nil, broker.Credentials{}, nil
	}
	acc, err := st.GetBrokerAccount(*brokerAccountID)
	if err != nil {
		return nil, broker.Credentials{}, fmt.Errorf("get broker account %d: %w", *brokerAccountID, err)
	}
	if acc == nil {
		return nil, broker.Credentials{}, fmt.Errorf("broker account %d: %w", *brokerAccountID, store.ErrNotFound)
	}
	return acc, broker.Credentials{
		Provider:  acc.Provider,
		Env:       acc.Env,
		AccountID: acc.AccountID,
		Token:     acc.Token,
	}, nil
}

// resolveMarketDataCredentials returns read-only market data credentials for signal-only
// strategies (which have no explicit execution account). It NEVER authorizes trading.
func resolveMarketDataCredentials(st store.Store) (broker.Credentials, error) {
	acc, err := st.GetDefaultBrokerAccount()
	if err != nil {
		return broker.Credentials{}, fmt.Errorf("get default broker account for market data: %w", err)
	}
	if acc == nil {
		return broker.Credentials{}, nil
	}
	return broker.Credentials{
		Provider:  acc.Provider,
		Env:       acc.Env,
		AccountID: acc.AccountID,
		Token:     acc.Token,
	}, nil
}

// Scan executes option screening for a single strategy (when strategyID != nil) or all enabled strategies.
func (sc *Scanner) Scan(ctx context.Context, triggerType string, strategyID *int64) (*ScanOutcome, error) {
	if triggerType == "" {
		triggerType = "manual"
	}

	var cfg settings.Config
	if sc.settings != nil {
		cfg = sc.settings.Get()
	}

	mdFactory := sc.marketDataFactory
	if mdFactory == nil {
		mdFactory = selectMarketData
	}
	trFactory := sc.tradingFactory
	if trFactory == nil {
		trFactory = selectTradingBroker
	}

	var strategies []store.StrategyRecord
	if strategyID != nil {
		st, err := sc.store.GetStrategy(*strategyID)
		if err != nil {
			return nil, fmt.Errorf("get strategy %d: %w", *strategyID, err)
		}
		if st == nil {
			return nil, fmt.Errorf("strategy %d: %w", *strategyID, store.ErrNotFound)
		}
		strategies = []store.StrategyRecord{*st}
	} else {
		allStrategies, err := sc.store.ListStrategies()
		if err != nil {
			return nil, fmt.Errorf("list strategies: %w", err)
		}
		for _, st := range allStrategies {
			if st.Enabled {
				strategies = append(strategies, st)
			}
		}
	}

	type resolvedGroup struct {
		ctx      AccountContext
		mdClient broker.MarketDataProvider
	}

	resolveGroup := func(brokerAccountID *int64) (int64, *resolvedGroup, error) {
		if sc.isReplay {
			tradingClient, mode, err := trFactory(broker.Credentials{})
			if err != nil {
				return 0, nil, err
			}
			mdClient, err := mdFactory(broker.Credentials{})
			if err != nil {
				return 0, nil, err
			}
			bal, bErr := tradingClient.GetBalances(ctx, "")
			pos, pErr := tradingClient.GetPositions(ctx, "")
			if bErr != nil || pErr != nil {
				return 0, nil, fmt.Errorf("fetch replay broker account data: balanceErr=%v positionsErr=%v", bErr, pErr)
			}
			optionBP := bal.OptionBP
			if optionBP == 0 {
				optionBP = bal.TotalCash
			}
			return 0, &resolvedGroup{
				ctx: AccountContext{
					Mode:         mode,
					Positions:    pos,
					Balance:      bal,
					OptionBP:     optionBP,
					HasAccountBP: optionBP > 0,
				},
				mdClient: mdClient,
			}, nil
		}

		if brokerAccountID == nil {
			mdCreds, err := resolveMarketDataCredentials(sc.liveStore)
			if err != nil {
				return 0, nil, err
			}
			mdClient, err := mdFactory(mdCreds)
			if err != nil {
				return 0, nil, err
			}
			return 0, &resolvedGroup{
				ctx: AccountContext{
					Mode: "signal_only",
				},
				mdClient: mdClient,
			}, nil
		}

		acc, creds, err := resolveAccountCredentials(sc.liveStore, cfg, brokerAccountID)
		if err != nil {
			return 0, nil, err
		}
		var key int64
		var accIDPtr *int64
		var accName string
		if acc != nil {
			key = acc.ID
			idCopy := acc.ID
			accIDPtr = &idCopy
			accName = acc.Name
		}

		tradingClient, mode, err := trFactory(creds)
		if err != nil {
			return 0, nil, err
		}
		mdClient, err := mdFactory(creds)
		if err != nil {
			return 0, nil, err
		}

		accountID := creds.AccountID
		bal, bErr := tradingClient.GetBalances(ctx, accountID)
		pos, pErr := tradingClient.GetPositions(ctx, accountID)
		if bErr != nil || pErr != nil {
			return 0, nil, fmt.Errorf("fetch broker account data: balanceErr=%v positionsErr=%v", bErr, pErr)
		}
		optionBP := bal.OptionBP
		if optionBP == 0 {
			optionBP = bal.TotalCash
		}
		hasAccountBP := optionBP > 0

		return key, &resolvedGroup{
			ctx: AccountContext{
				BrokerAccountID:   accIDPtr,
				BrokerAccountName: accName,
				AccountID:         accountID,
				Mode:              mode,
				Credentials:       creds,
				Positions:         pos,
				Balance:           bal,
				OptionBP:          optionBP,
				HasAccountBP:      hasAccountBP,
			},
			mdClient: mdClient,
		}, nil
	}

	groupsByKey := make(map[int64]*resolvedGroup)
	strategyAccounts := make(map[int64]AccountContext, len(strategies))
	var firstGroup *resolvedGroup

	if len(strategies) == 0 {
		key, grp, err := resolveGroup(nil)
		if err != nil {
			return nil, err
		}
		groupsByKey[key] = grp
		firstGroup = grp
	} else {
		for _, strat := range strategies {
			var key int64
			if strat.BrokerAccountID != nil {
				key = *strat.BrokerAccountID
			}
			grp, ok := groupsByKey[key]
			if !ok {
				var err error
				_, grp, err = resolveGroup(strat.BrokerAccountID)
				if err != nil {
					return nil, err
				}
				groupsByKey[key] = grp
				if firstGroup == nil {
					firstGroup = grp
				}
			}
			strategyAccounts[strat.ID] = grp.ctx
		}
	}

	runMode := firstGroup.ctx.Mode
	for _, grp := range groupsByKey {
		if grp.ctx.Mode != runMode {
			runMode = "multi"
			break
		}
	}

	run, err := sc.store.CreateScanRun(triggerType, strategyID, runMode)
	if err != nil {
		return nil, fmt.Errorf("create scan run: %w", err)
	}

	now := sc.now()
	rateForDTE := sc.resolveRateForDTEFunc(ctx, cfg, now)
	var allSignals []store.SignalRecord
	var scanErrors []string
	diag := ScanDiagnostics{
		EvaluatedAt: now.UTC().Format(time.RFC3339),
	}

	for _, strat := range strategies {
		acc, _ := strategyAccounts[strat.ID]
		var key int64
		if acc.BrokerAccountID != nil {
			key = *acc.BrokerAccountID
		}
		grp := groupsByKey[key]
		stratSignals, stratDiags, err := sc.evaluateStrategy(ctx, grp.mdClient, strat, grp.ctx.Positions, grp.ctx.OptionBP, grp.ctx.HasAccountBP, now, run.ID, rateForDTE)
		diag.Symbols = append(diag.Symbols, stratDiags...)
		if err != nil {
			scanErrors = append(scanErrors, fmt.Sprintf("strategy %d (%s): %v", strat.ID, strat.Name, err))
			continue
		}
		allSignals = append(allSignals, stratSignals...)
	}

	if err := sc.store.SaveScanSignals(run.ID, allSignals); err != nil {
		_ = sc.store.FinishScanRun(run.ID, "failed", 0, 0, err.Error())
		return nil, fmt.Errorf("save scan signals: %w", err)
	}

	if len(scanErrors) > 0 {
		diag.Warnings = append(diag.Warnings, scanErrors...)
	}
	if diagBytes, mErr := json.Marshal(diag); mErr == nil {
		_ = sc.store.SaveScanRunDiagnostics(run.ID, string(diagBytes))
	}

	status := "completed"
	errMsg := strings.Join(scanErrors, "; ")
	if err := sc.store.FinishScanRun(run.ID, status, len(allSignals), 0, errMsg); err != nil {
		return nil, fmt.Errorf("finish scan run: %w", err)
	}

	updated, err := sc.store.GetScanRun(run.ID)
	if err != nil || updated == nil {
		run.Status = status
		run.SignalCount = len(allSignals)
		run.OrderCount = 0
		run.ErrorMsg = errMsg
	} else {
		run = *updated
	}

	return &ScanOutcome{
		Run:              run,
		Strategies:       strategies,
		Positions:        firstGroup.ctx.Positions,
		OptionBP:         firstGroup.ctx.OptionBP,
		HasAccountBP:     firstGroup.ctx.HasAccountBP,
		Mode:             runMode,
		AccountID:        firstGroup.ctx.AccountID,
		StrategyAccounts: strategyAccounts,
		ScanErrors:       scanErrors,
		Diagnostics:      diag,
	}, nil
}

func (sc *Scanner) evaluateStrategy(
	ctx context.Context,
	client broker.MarketDataProvider,
	strat store.StrategyRecord,
	positions []broker.Position,
	optionBP float64,
	hasAccountBP bool,
	now time.Time,
	runID int64,
	rateForDTE func(dte int) float64,
) ([]store.SignalRecord, []SymbolDiagnostic, error) {
	symbols, costBasisBySym := resolveStrategyTargets(strat, positions)
	if len(symbols) == 0 {
		return nil, nil, nil
	}

	var (
		quotes    map[string]float64
		snapshots map[string]broker.UnderlyingSnapshot
		err       error
	)
	if snapProv, ok := client.(broker.UnderlyingSnapshotProvider); ok {
		snapshots, err = snapProv.GetUnderlyingSnapshots(ctx, symbols)
		if err != nil {
			return nil, nil, fmt.Errorf("get underlying snapshots: %w", err)
		}
		quotes = make(map[string]float64, len(snapshots))
		for sym, s := range snapshots {
			if s.Price > 0 {
				quotes[sym] = s.Price
			}
		}
	} else {
		quotes, err = client.GetQuotes(ctx, symbols)
		if err != nil {
			return nil, nil, fmt.Errorf("get quotes: %w", err)
		}
	}

	minDTE, maxDTE := strat.Spec.DTEBounds()
	var out []store.SignalRecord
	diags := make([]SymbolDiagnostic, 0, len(symbols))
	for _, sym := range symbols {
		symDiag := SymbolDiagnostic{
			StrategyID: strat.ID,
			Symbol:     sym,
			Spot:       quotes[sym],
		}
		needsORB, needsVWAP, needsGap, needsVol := filterRequirements(strat.Spec.Filters)
		loc := scannerNYLocation()
		nowET := now.In(loc)
		openET := time.Date(nowET.Year(), nowET.Month(), nowET.Day(), 9, 30, 0, 0, loc)

		snapInfo := snapshots[sym]
		var (
			snapBars      []engine.IntradayBar
			priorClose    = snapInfo.PriorClose
			sessionOpenPx = snapInfo.SessionOpen
			snapshotVWAP  = snapInfo.VWAP
			preseededORBs map[int]engine.ORBLevels
			orbFromBroker bool
		)
		symDiag.SessionOpen = sessionOpenPx
		symDiag.PriorClose = priorClose
		symDiag.VWAP = snapshotVWAP

		if needsORB {
			if orbProv, ok := client.(broker.ORBProvider); ok {
				orbFromBroker = true
				preseededORBs = make(map[int]engine.ORBLevels)
				for _, f := range strat.Spec.Filters {
					if f.Type != "orb" {
						continue
					}
					w := f.WindowMin
					if w <= 0 {
						w = 30
					}
					if _, done := preseededORBs[w]; done {
						continue
					}
					if nowET.Before(openET.Add(time.Duration(w) * time.Minute)) {
						preseededORBs[w] = engine.ORBLevels{Ready: false}
						continue
					}
					rng, oErr := orbProv.GetORBRange(ctx, sym, openET, w)
					if oErr != nil {
						log.Printf("scanner: get ORB(%dm) for %s failed: %v", w, sym, oErr)
						preseededORBs[w] = engine.ORBLevels{Ready: false}
						continue
					}
					preseededORBs[w] = engine.ORBLevels{High: rng.High, Low: rng.Low, Ready: rng.Ready}
				}
			}
		}

		needFallbackBars := (needsORB && !orbFromBroker) ||
			(needsVWAP && snapshotVWAP <= 0) ||
			(needsGap && (priorClose <= 0 || sessionOpenPx <= 0))

		if needFallbackBars {
			barProvider, ok := client.(broker.IntradayBarProvider)
			if !ok {
				symDiag.SkipReason = fmt.Sprintf("intraday bars unavailable from %s", client.Name())
				diags = append(diags, symDiag)
				log.Printf("scanner: filter for %s requires intraday data unavailable from %s", sym, client.Name())
				continue
			}
			rawBars, bErr := barProvider.GetIntradayBars(ctx, sym, openET, nowET)
			if bErr != nil {
				symDiag.SkipReason = fmt.Sprintf("get intraday bars failed: %v", bErr)
				diags = append(diags, symDiag)
				log.Printf("scanner: get intraday bars for %s failed: %v", sym, bErr)
				continue
			}
			snapBars = make([]engine.IntradayBar, len(rawBars))
			for i, b := range rawBars {
				snapBars[i] = engine.IntradayBar{
					Timestamp: b.Timestamp,
					Open:      b.Open,
					High:      b.High,
					Low:       b.Low,
					Close:     b.Close,
					Volume:    b.Volume,
				}
			}
			if needsGap && priorClose <= 0 {
				priorClose = sc.resolvePriorClose(ctx, barProvider, sym, nowET)
				symDiag.PriorClose = priorClose
			}
		}

		buildSnapshot := func(chains map[string][]broker.OptionContract, r float64) *engine.MarketSnapshot {
			snap := engine.NewMarketSnapshot(sym, now, quotes[sym], priorClose, openET, snapBars, chains, r)
			snap.SessionOpenPrice = sessionOpenPx
			snap.SnapshotVWAP = snapshotVWAP
			for w, lvl := range preseededORBs {
				snap.SetORB(w, lvl)
			}
			return snap
		}

		populateDiagFromSnap := func(snap *engine.MarketSnapshot) {
			if v, ok := snap.VWAP(); ok {
				symDiag.VWAP = v
			}
			if g, ok := snap.GapPct(); ok {
				symDiag.GapPct = g
			}
			for _, f := range strat.Spec.Filters {
				if f.Type == "orb" {
					if orb := snap.ORB(f.WindowMin); orb.Ready {
						symDiag.ORBHigh = orb.High
						symDiag.ORBLow = orb.Low
					}
					break
				}
			}
			if iv, _, ok := snap.VolRegime(); ok {
				symDiag.ATMIV = iv
			}
		}

		// Evaluate non-vol_regime filters before fetching option chains to avoid wasted chain reads.
		if len(strat.Spec.Filters) > 0 && !needsVol {
			snap := buildSnapshot(nil, rateForDTE(minDTE))
			ok, reason := engine.EvaluateFilters(strat.Spec.Filters, snap)
			populateDiagFromSnap(snap)
			if !ok {
				symDiag.SkipReason = reason
				diags = append(diags, symDiag)
				continue
			}
		}

		expirations, err := client.GetExpirations(ctx, sym)
		if err != nil {
			symDiag.SkipReason = fmt.Sprintf("get expirations failed: %v", err)
			diags = append(diags, symDiag)
			log.Printf("scanner: get expirations for %s failed: %v", sym, err)
			continue
		}

		chains := make(map[string][]broker.OptionContract)
		var lastRate float64
		for _, exp := range expirations {
			tYears, err := engine.TimeToExpirationYears(exp, now)
			if err != nil || tYears <= 0 {
				continue
			}
			dte, err := engine.DaysToExpiration(exp, now)
			if err != nil || dte < minDTE || dte > maxDTE {
				continue
			}

			chain, err := client.GetOptionChain(ctx, sym, exp)
			if err != nil {
				log.Printf("scanner: get option chain for %s %s failed: %v", sym, exp, err)
				continue
			}
			r := rateForDTE(dte)
			lastRate = r
			chains[exp] = engine.EnrichChainGreeksWithTime(chain, quotes[sym], tYears, r, true)
		}

		if len(chains) == 0 {
			symDiag.SkipReason = "no matching option chains in DTE window"
			diags = append(diags, symDiag)
			continue
		}

		if len(strat.Spec.Filters) > 0 && needsVol {
			snap := buildSnapshot(chains, lastRate)
			ok, reason := engine.EvaluateFilters(strat.Spec.Filters, snap)
			populateDiagFromSnap(snap)
			if !ok {
				symDiag.SkipReason = reason
				diags = append(diags, symDiag)
				continue
			}
		}

		mktCtx := engine.MarketContext{
			UnderlyingPrice: quotes[sym],
			CostBasis:       costBasisBySym[sym],
			OptionBP:        optionBP,
			HasAccountBP:    hasAccountBP,
			RiskFreeRate:    lastRate,
			Now:             now,
		}

		candidates, err := engine.EvaluateStrategySpec(strat.Spec, sym, mktCtx, chains)
		if err != nil {
			return nil, diags, err
		}

		symDiag.SignalCount = len(candidates)
		if len(candidates) == 0 {
			symDiag.SkipReason = "no candidates matched leg/entry rules"
		}
		diags = append(diags, symDiag)

		for _, cand := range candidates {
			out = append(out, candidateToSignalRecord(strat.ID, runID, cand, mktCtx, strat.Spec.Entry.PricingMode))
		}
	}

	return out, diags, nil
}

func filterRequirements(filters []engine.FilterSpec) (needsORB, needsVWAP, needsGap, needsVol bool) {
	for _, f := range filters {
		switch f.Type {
		case "orb":
			needsORB = true
		case "trend":
			needsVWAP = true
		case "gap":
			needsGap = true
		case "vol_regime":
			needsVol = true
		}
	}
	return needsORB, needsVWAP, needsGap, needsVol
}

func (sc *Scanner) resolvePriorClose(ctx context.Context, barProvider broker.IntradayBarProvider, sym string, nowET time.Time) float64 {
	cacheKey := sym + "|" + nowET.Format("2006-01-02")
	sc.priorCloseMu.Lock()
	if sc.priorCloseCache != nil {
		if v, ok := sc.priorCloseCache[cacheKey]; ok {
			sc.priorCloseMu.Unlock()
			return v
		}
	}
	sc.priorCloseMu.Unlock()

	loc := nowET.Location()
	var priorClose float64
	for d := 1; d <= 10; d++ {
		prevDay := nowET.AddDate(0, 0, -d)
		if prevDay.Weekday() == time.Saturday || prevDay.Weekday() == time.Sunday {
			continue
		}
		prevOpen := time.Date(prevDay.Year(), prevDay.Month(), prevDay.Day(), 9, 30, 0, 0, loc)
		prevEnd := time.Date(prevDay.Year(), prevDay.Month(), prevDay.Day(), 16, 5, 0, 0, loc)
		prevBars, err := barProvider.GetIntradayBars(ctx, sym, prevOpen, prevEnd)
		if err != nil || len(prevBars) == 0 {
			continue
		}
		if closePx := prevBars[len(prevBars)-1].Close; closePx > 0 {
			priorClose = closePx
			break
		}
	}

	sc.priorCloseMu.Lock()
	if sc.priorCloseCache == nil {
		sc.priorCloseCache = make(map[string]float64)
	}
	sc.priorCloseCache[cacheKey] = priorClose
	sc.priorCloseMu.Unlock()
	return priorClose
}

func scannerNYLocation() *time.Location {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		return time.FixedZone("EST", -5*3600)
	}
	return loc
}

func (sc *Scanner) resolveRateForDTEFunc(ctx context.Context, cfg settings.Config, now time.Time) func(dte int) float64 {
	if sc.isReplay {
		rate := sc.replayRate
		return func(int) float64 { return rate }
	}
	manualRate := cfg.RiskFreeRateManual
	if manualRate <= 0 && cfg.RiskFreeRateMode == "manual" {
		manualRate = 0
	}

	if strings.EqualFold(cfg.RiskFreeRateMode, "manual") {
		return func(int) float64 { return manualRate }
	}

	var curve rates.YieldCurve
	if cfg.TreasuryCurve != nil {
		curve = *cfg.TreasuryCurve
	}

	needsSync := len(curve.Points) == 0
	if !needsSync && curve.FetchedAt != "" {
		if fetchedAt, err := time.Parse(time.RFC3339, curve.FetchedAt); err == nil {
			if now.Sub(fetchedAt) > 12*time.Hour {
				needsSync = true
			}
		} else {
			needsSync = true
		}
	}

	if needsSync {
		curves, err := rates.FetchRecentTreasuryCurves(ctx, nil, sc.treasuryBaseURL, now)
		if err != nil {
			log.Printf("scanner: treasury yield curve sync failed (using cached/manual fallback): %v", err)
		} else if len(curves) > 0 {
			curve = curves[0]
			_ = sc.settings.SaveTreasuryCurves(curves)
		}
	}

	if len(curve.Points) == 0 {
		return func(int) float64 { return manualRate }
	}
	return func(dte int) float64 {
		if r, ok := curve.RateForDTE(dte); ok {
			return r
		}
		return manualRate
	}
}

func selectBroker(creds broker.Credentials) (broker.Broker, string, error) {
	token := strings.TrimSpace(creds.Token)
	accountID := strings.TrimSpace(creds.AccountID)
	if token == "" || accountID == "" {
		return nil, "", broker.ErrNotConfigured
	}
	env := strings.ToLower(strings.TrimSpace(creds.Env))
	if env != "production" {
		env = "sandbox"
	}
	switch strings.ToLower(strings.TrimSpace(creds.Provider)) {
	case "", "alpaca":
		return alpaca.SharedClient(env, accountID, token), env, nil
	default:
		return nil, "", fmt.Errorf("unsupported broker provider %q (supported: 'alpaca')", creds.Provider)
	}
}

func selectMarketData(creds broker.Credentials) (broker.MarketDataProvider, error) {
	b, _, err := selectBroker(creds)
	return b, err
}

func selectTradingBroker(creds broker.Credentials) (broker.TradingBroker, string, error) {
	return selectBroker(creds)
}

func resolveStrategyTargets(strat store.StrategyRecord, positions []broker.Position) ([]string, map[string]float64) {
	seen := make(map[string]struct{})
	var symbols []string
	costBasis := make(map[string]float64)

	addSymbol := func(raw string) string {
		sym := strings.ToUpper(strings.TrimSpace(raw))
		if sym == "" {
			return ""
		}
		if _, ok := seen[sym]; !ok {
			seen[sym] = struct{}{}
			symbols = append(symbols, sym)
		}
		return sym
	}

	for _, s := range strat.Spec.Symbols {
		addSymbol(s)
	}

	if strings.EqualFold(strat.Structure, string(engine.StrategyCC)) && strat.AutoCCPositions {
		for _, pos := range positions {
			if pos.Quantity < 100 || !isEquitySymbol(pos.Symbol) {
				continue
			}
			sym := addSymbol(pos.Symbol)
			if sym != "" && pos.CostBasis > 0 && pos.Quantity > 0 {
				costBasis[sym] = pos.CostBasis / pos.Quantity
			}
		}
	} else {
		for _, pos := range positions {
			if pos.Quantity >= 100 && isEquitySymbol(pos.Symbol) && pos.CostBasis > 0 {
				sym := strings.ToUpper(strings.TrimSpace(pos.Symbol))
				costBasis[sym] = pos.CostBasis / pos.Quantity
			}
		}
	}

	return symbols, costBasis
}

func isEquitySymbol(sym string) bool {
	s := strings.TrimSpace(sym)
	if s == "" || len(s) > 5 {
		return false
	}
	for _, r := range s {
		if unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

func candidateToSignalRecord(
	strategyID, runID int64,
	cand engine.SignalCandidate,
	ctx engine.MarketContext,
	pricingMode engine.PricingMode,
) store.SignalRecord {
	sid := strategyID
	legs := make([]store.SignalLegRecord, 0, len(cand.Legs))
	var netDelta, netTheta float64

	for i, l := range cand.Legs {
		legQty := l.Quantity
		if legQty < 1 {
			legQty = 1
		}
		sign := 1.0
		if strings.EqualFold(l.Action, "sell") {
			sign = -1.0
		}
		netDelta += sign * l.Delta * float64(legQty)
		netTheta += sign * l.Theta * float64(legQty)

		spreadPct := 0.0
		if l.Mid > 0 {
			spreadPct = (l.Ask - l.Bid) / l.Mid
		}

		legs = append(legs, store.SignalLegRecord{
			LegIndex:       i,
			Action:         l.Action,
			OptionType:     l.OptionType,
			ContractSymbol: l.ContractSymbol,
			Strike:         l.Strike,
			Expiration:     l.Expiration,
			Quantity:       legQty,
			Bid:            l.Bid,
			Ask:            l.Ask,
			Mid:            l.Mid,
			Delta:          l.Delta,
			Theta:          l.Theta,
			IV:             l.IV,
			OpenInterest:   int(l.OpenInterest),
			Volume:         int(l.Volume),
			SpreadPct:      spreadPct,
		})
	}

	contractSym := ""
	var strike float64
	if len(legs) > 0 {
		contractSym = legs[0].ContractSymbol
		strike = legs[0].Strike
	}

	pm := string(pricingMode)
	if pm == "" {
		pm = "mid"
	}

	return store.SignalRecord{
		StrategyID:      &sid,
		RunID:           runID,
		Symbol:          cand.Symbol,
		ContractSymbol:  contractSym,
		UnderlyingPrice: ctx.UnderlyingPrice,
		Structure:       string(cand.Strategy),
		Strike:          strike,
		Expiration:      cand.Expiration,
		DTE:             cand.DTE,
		Delta:           netDelta,
		Premium:         cand.NetCredit,
		PricingMode:     pm,
		NetCredit:       cand.NetCredit,
		MaxProfit:       cand.MaxProfit,
		MaxLoss:         cand.MaxLoss,
		Collateral:      cand.Collateral,
		AnnualReturn:    cand.AnnualizedReturn,
		POP:             cand.POP,
		Breakevens:      cand.Breakevens,
		NetDelta:        netDelta,
		NetTheta:        netTheta,
		SufficientBP:    cand.SufficientBP,
		CostBasis:       ctx.CostBasis,
		Legs:            legs,
	}
}
