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
	"lazyoption/internal/engine"
	"lazyoption/internal/marketclock"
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
	StrategyID       int64   `json:"strategy_id"`
	Symbol           string  `json:"symbol"`
	Spot             float64 `json:"spot,omitempty"`
	SessionOpen      float64 `json:"session_open,omitempty"`
	PriorClose       float64 `json:"prior_close,omitempty"`
	VWAP             float64 `json:"vwap,omitempty"`
	ORBHigh          float64 `json:"orb_high,omitempty"`
	ORBLow           float64 `json:"orb_low,omitempty"`
	GapPct           float64 `json:"gap_pct,omitempty"`
	ATMIV            float64 `json:"atm_iv,omitempty"`
	SessionMovePct   float64 `json:"session_move_pct,omitempty"`
	RollingReturnPct float64 `json:"rolling_return_pct,omitempty"`
	RangeToEM        float64 `json:"range_to_em,omitempty"`
	VWAPDistPct      float64 `json:"vwap_dist_pct,omitempty"`
	ChainContracts   *int    `json:"chain_contracts,omitempty"`
	QuotedContracts  *int    `json:"quoted_contracts,omitempty"`
	SignalCount      int     `json:"signal_count"`
	SkipReason       string  `json:"skip_reason,omitempty"`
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
	rates             *rates.Manager    // nil in replay mode
	isReplay          bool
	replayRate        float64
	marketDataFactory broker.MarketDataFactory
	tradingFactory    broker.TradingBrokerFactory
	nowFunc           func() time.Time
	priorCloseMu      sync.Mutex
	priorCloseCache   map[string]float64
}

// New constructs a Scanner backed by the given live store and settings manager.
func New(st store.Store, cfg *settings.Manager) *Scanner {
	rm, _ := rates.NewManager(st)
	return &Scanner{
		store:     st,
		liveStore: st,
		settings:  cfg,
		rates:     rm,
		nowFunc:   time.Now,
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

// SetRatesManager overrides the shared US Treasury rates manager used in live mode.
func (sc *Scanner) SetRatesManager(rm *rates.Manager) {
	sc.rates = rm
}

// SetClock overrides the clock used for scan timestamps and DTE evaluation (intended for replay/tests).
func (sc *Scanner) SetClock(fn func() time.Time) {
	if fn == nil {
		sc.nowFunc = time.Now
	} else {
		sc.nowFunc = fn
	}
	if sc.rates != nil {
		sc.rates.SetClock(fn)
	}
}

func (sc *Scanner) now() time.Time {
	if sc.nowFunc != nil {
		return sc.nowFunc()
	}
	return time.Now()
}

// SetMarketDataFactory overrides how the scanner resolves its market data provider.
func (sc *Scanner) SetMarketDataFactory(fn broker.MarketDataFactory) {
	sc.marketDataFactory = fn
}

// SetTradingBrokerFactory overrides how the scanner resolves its trading broker.
func (sc *Scanner) SetTradingBrokerFactory(fn broker.TradingBrokerFactory) {
	sc.tradingFactory = fn
}

// SetBrokerFactory overrides both market data and trading broker factories from a composite BrokerFactory.
func (sc *Scanner) SetBrokerFactory(fn broker.BrokerFactory) {
	if fn == nil {
		sc.marketDataFactory = nil
		sc.tradingFactory = nil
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
	if sc.rates != nil {
		sc.rates.SetBaseURL(url)
	}
}

// ScanStrategy evaluates a single strategy once using explicit market-data credentials,
// persists one ScanRun and one set of pure market-driven SignalRecords (independent of
// any account's positions, cost basis, or buying power), and returns the outcome for
// downstream fan-out to enabled auto account strategies.
func (sc *Scanner) ScanStrategy(
	ctx context.Context,
	triggerType string,
	strat store.StrategyRecord,
	mdCreds broker.Credentials,
	mode string,
) (*ScanOutcome, error) {
	if triggerType == "" {
		triggerType = "scheduled"
	}
	var cfg settings.Config
	if sc.settings != nil {
		cfg = sc.settings.Get()
	}

	if sc.marketDataFactory == nil {
		return nil, broker.ErrNotConfigured
	}
	mdClient, err := sc.marketDataFactory(mdCreds)
	if err != nil {
		return nil, err
	}

	runMode := strings.TrimSpace(mode)
	if runMode == "" {
		runMode = "signal_only"
	}
	stratID := strat.ID
	run, err := sc.store.CreateScanRun(triggerType, &stratID, runMode)
	if err != nil {
		return nil, fmt.Errorf("create scan run: %w", err)
	}

	now := sc.now()
	rateForDTE := sc.resolveRateForDTEFunc(ctx, cfg, now)
	diag := ScanDiagnostics{
		EvaluatedAt: now.UTC().Format(time.RFC3339),
	}

	stratSignals, stratDiags, evalErr := sc.evaluateStrategy(ctx, mdClient, strat, now, run.ID, rateForDTE)
	diag.Symbols = append(diag.Symbols, stratDiags...)
	var scanErrors []string
	if evalErr != nil {
		scanErrors = append(scanErrors, fmt.Sprintf("strategy %d (%s): %v", strat.ID, strat.Name, evalErr))
	}

	if err := sc.store.SaveScanSignals(run.ID, stratSignals); err != nil {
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
	if err := sc.store.FinishScanRun(run.ID, status, len(stratSignals), 0, errMsg); err != nil {
		return nil, fmt.Errorf("finish scan run: %w", err)
	}
	if updated, gErr := sc.store.GetScanRun(run.ID); gErr == nil && updated != nil {
		run = *updated
	} else {
		run.Status = status
		run.SignalCount = len(stratSignals)
		run.ErrorMsg = errMsg
	}

	return &ScanOutcome{
		Run:         run,
		Strategies:  []store.StrategyRecord{strat},
		Mode:        runMode,
		ScanErrors:  scanErrors,
		Diagnostics: diag,
	}, nil
}

// Scan executes option screening across all strategies in the store (used by offline replay).
func (sc *Scanner) Scan(ctx context.Context, triggerType string, strategyID *int64) (*ScanOutcome, error) {
	if triggerType == "" {
		triggerType = "replay"
	}

	var cfg settings.Config
	if sc.settings != nil {
		cfg = sc.settings.Get()
	}

	if sc.marketDataFactory == nil || sc.tradingFactory == nil {
		return nil, broker.ErrNotConfigured
	}
	mdFactory := sc.marketDataFactory
	trFactory := sc.tradingFactory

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
		strategies = allStrategies
	}

	tradingClient, mode, err := trFactory(broker.Credentials{})
	if err != nil {
		return nil, err
	}
	mdClient, err := mdFactory(broker.Credentials{})
	if err != nil {
		return nil, err
	}
	bal, bErr := tradingClient.GetBalances(ctx, "")
	pos, pErr := tradingClient.GetPositions(ctx, "")
	if bErr != nil || pErr != nil {
		return nil, fmt.Errorf("fetch replay broker account data: balanceErr=%v positionsErr=%v", bErr, pErr)
	}
	optionBP := bal.OptionBP
	if bal.TotalEquity == 0 && bal.OptionBP == 0 && bal.TotalCash > 0 {
		optionBP = bal.TotalCash
	}
	accCtx := AccountContext{
		Mode:         mode,
		Positions:    pos,
		Balance:      bal,
		OptionBP:     optionBP,
		HasAccountBP: bal.TotalEquity > 0 || bal.TotalCash > 0 || bal.OptionBP > 0,
	}
	strategyAccounts := make(map[int64]AccountContext, len(strategies))
	for _, strat := range strategies {
		strategyAccounts[strat.ID] = accCtx
	}

	run, err := sc.store.CreateScanRun(triggerType, strategyID, mode)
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
		stratSignals, stratDiags, err := sc.evaluateStrategy(ctx, mdClient, strat, now, run.ID, rateForDTE)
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
		Positions:        accCtx.Positions,
		OptionBP:         accCtx.OptionBP,
		HasAccountBP:     accCtx.HasAccountBP,
		Mode:             mode,
		AccountID:        accCtx.AccountID,
		StrategyAccounts: strategyAccounts,
		ScanErrors:       scanErrors,
		Diagnostics:      diag,
	}, nil
}

func (sc *Scanner) evaluateStrategy(
	ctx context.Context,
	client broker.MarketDataProvider,
	strat store.StrategyRecord,
	now time.Time,
	runID int64,
	rateForDTE func(dte int) float64,
) ([]store.SignalRecord, []SymbolDiagnostic, error) {
	symbols := resolveStrategyTargets(strat)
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
		needsORB, needsVWAP, needsGap, needsVol, needsIntraday := filterRequirements(strat.Spec.Filters)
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

		needFallbackBars := needsIntraday ||
			(needsORB && !orbFromBroker) ||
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
			snap.RateForDTE = rateForDTE
			snap.OverwriteGreeks = true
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
			for _, f := range strat.Spec.Filters {
				switch f.Type {
				case "intraday_momentum":
					switch f.Metric {
					case "session_move_pct":
						if v, ok := snap.SessionMovePct(); ok {
							symDiag.SessionMovePct = v
						}
					case "rolling_return_pct":
						if v, ok := snap.RollingReturnPct(f.WindowMin); ok {
							symDiag.RollingReturnPct = v
						}
					case "range_to_em":
						if v, ok := snap.RangeToExpectedMove(); ok {
							symDiag.RangeToEM = v
						}
					}
				case "trend":
					if d, ok := snap.DistanceFromVWAP(); ok {
						symDiag.VWAPDistPct = d
					}
				}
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

		todayUTC := time.Date(nowET.Year(), nowET.Month(), nowET.Day(), 0, 0, 0, 0, time.UTC)
		minDays := minDTE
		if minDays < 0 {
			minDays = 0
		}
		minExpDate := todayUTC.AddDate(0, 0, minDays).Format("2006-01-02")
		maxExpDate := ""
		if maxDTE >= 0 {
			maxExpDate = todayUTC.AddDate(0, 0, maxDTE).Format("2006-01-02")
		}
		expirations, err := client.GetExpirations(ctx, sym, minExpDate, maxExpDate)
		if err != nil {
			symDiag.SkipReason = fmt.Sprintf("get expirations failed: %v", err)
			diags = append(diags, symDiag)
			log.Printf("scanner: get expirations for %s failed: %v", sym, err)
			continue
		}

		chains := make(map[string][]broker.OptionContract)
		var lastRate float64
		chainContracts := 0
		quotedContracts := 0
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
			chainContracts += len(chain)
			for _, ct := range chain {
				if ct.Bid > 0 && ct.Ask > 0 && ct.Ask >= ct.Bid {
					quotedContracts++
				}
			}
			r := rateForDTE(dte)
			lastRate = r
			chains[exp] = chain
		}

		if len(chains) == 0 {
			symDiag.SkipReason = "no matching option chains in DTE window"
			diags = append(diags, symDiag)
			continue
		}
		symDiag.ChainContracts = &chainContracts
		symDiag.QuotedContracts = &quotedContracts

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
			RiskFreeRate:    lastRate,
			RateForDTE:      rateForDTE,
			OverwriteGreeks: true,
			Now:             now,
		}

		candidates, evalDiag, err := engine.EvaluateStrategySpecWithDiagnostics(strat.Spec, sym, mktCtx, chains)
		if err != nil {
			return nil, diags, err
		}

		symDiag.SignalCount = len(candidates)
		if len(candidates) == 0 {
			if evalDiag.FilterBlockedCount > 0 && evalDiag.FilterBlockReason != "" {
				symDiag.SkipReason = evalDiag.FilterBlockReason
			} else if evalDiag.SkipReason != "" {
				symDiag.SkipReason = evalDiag.SkipReason
			} else {
				symDiag.SkipReason = "no candidates matched leg/entry rules"
			}
		}
		diags = append(diags, symDiag)

		for _, cand := range candidates {
			out = append(out, candidateToSignalRecord(strat.ID, runID, cand, mktCtx, strat.Spec.Entry.ValuationMode))
		}
	}

	return out, diags, nil
}

func filterRequirements(filters []engine.FilterSpec) (needsORB, needsVWAP, needsGap, needsVol, needsIntraday bool) {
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
		case "intraday_momentum":
			needsIntraday = true
			if f.Metric == "range_to_em" {
				needsVol = true
			}
		}
	}
	return needsORB, needsVWAP, needsGap, needsVol, needsIntraday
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

	var priorClose float64
	for d := 1; d <= 10; d++ {
		prevDay := nowET.AddDate(0, 0, -d)
		prevOpen, prevClose, isTrading := marketclock.SessionBounds(prevDay)
		if !isTrading {
			continue
		}
		prevBars, err := barProvider.GetIntradayBars(ctx, sym, prevOpen, prevClose)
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
	if sc.rates != nil {
		if cached := sc.rates.GetCurve(); cached != nil {
			curve = *cached
		}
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

	if needsSync && sc.rates != nil {
		synced, err := sc.rates.SyncFromTreasury(ctx)
		if err != nil {
			log.Printf("scanner: treasury yield curve sync failed (using cached/manual fallback): %v", err)
		} else if len(synced.Points) > 0 {
			curve = synced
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

func resolveStrategyTargets(strat store.StrategyRecord) []string {
	seen := make(map[string]struct{})
	var symbols []string

	for _, raw := range strat.Spec.Symbols {
		sym := strings.ToUpper(strings.TrimSpace(raw))
		if sym == "" {
			continue
		}
		if _, ok := seen[sym]; !ok {
			seen[sym] = struct{}{}
			symbols = append(symbols, sym)
		}
	}

	return symbols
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
	pricingMode engine.ValuationMode,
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
			LegIndex:          i,
			Action:            l.Action,
			OptionType:        l.OptionType,
			ContractSymbol:    l.ContractSymbol,
			Strike:            l.Strike,
			Expiration:        l.Expiration,
			Quantity:          legQty,
			Bid:               l.Bid,
			Ask:               l.Ask,
			Mid:               l.Mid,
			Delta:             l.Delta,
			Theta:             l.Theta,
			IV:                l.IV,
			OpenInterest:      int(l.OpenInterest),
			Volume:            int(l.Volume),
			SpreadPct:         spreadPct,
			MinPriceIncrement: l.MinPriceIncrement,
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
		ValuationMode:   pm,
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
