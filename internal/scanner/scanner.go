package scanner

import (
	"context"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"
	"unicode"

	"lazyoption/internal/broker"
	"lazyoption/internal/broker/alpaca"
	"lazyoption/internal/broker/tradier"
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
	OptionBP          float64
	HasAccountBP      bool
	QuoteDelayMin     int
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
}

// Scanner orchestrates option-chain fetching, strategy evaluation, and signal persistence.
type Scanner struct {
	store             store.Store
	settings          *settings.Manager
	marketDataFactory broker.MarketDataFactory
	tradingFactory    broker.TradingBrokerFactory
	treasuryBaseURL   string
	nowFunc           func() time.Time
	priorCloseMu      sync.Mutex
	priorCloseCache   map[string]float64
}

// New constructs a Scanner backed by the given store and settings manager.
func New(st store.Store, cfg *settings.Manager) *Scanner {
	return &Scanner{
		store:             st,
		settings:          cfg,
		marketDataFactory: selectMarketData,
		tradingFactory:    selectTradingBroker,
		treasuryBaseURL:   rates.DefaultTreasuryXMLURL,
		nowFunc:           time.Now,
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
	var (
		acc *store.BrokerAccountRecord
		err error
	)
	if brokerAccountID != nil {
		acc, err = st.GetBrokerAccount(*brokerAccountID)
		if err != nil {
			return nil, broker.Credentials{}, fmt.Errorf("get broker account %d: %w", *brokerAccountID, err)
		}
		if acc == nil {
			return nil, broker.Credentials{}, fmt.Errorf("broker account %d: %w", *brokerAccountID, store.ErrNotFound)
		}
	} else {
		acc, err = st.GetDefaultBrokerAccount()
		if err != nil {
			return nil, broker.Credentials{}, fmt.Errorf("get default broker account: %w", err)
		}
	}
	if acc != nil {
		return acc, broker.Credentials{
			Provider:  acc.Provider,
			Env:       acc.Env,
			AccountID: acc.AccountID,
			Token:     acc.Token,
		}, nil
	}
	return nil, broker.Credentials{}, nil
}

// Scan executes option screening for a single strategy (when strategyID != nil) or all enabled strategies.
func (sc *Scanner) Scan(ctx context.Context, triggerType string, strategyID *int64) (*ScanOutcome, error) {
	if triggerType == "" {
		triggerType = "manual"
	}

	cfg := sc.settings.Get()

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
		acc, creds, err := resolveAccountCredentials(sc.store, cfg, brokerAccountID)
		if err != nil {
			return 0, nil, err
		}
		var key int64
		var accIDPtr *int64
		var accName string
		quoteDelayMin := 0
		if acc != nil {
			key = acc.ID
			idCopy := acc.ID
			accIDPtr = &idCopy
			accName = acc.Name
			quoteDelayMin = acc.QuoteDelayMin
		} else if !strings.EqualFold(creds.Env, "production") {
			quoteDelayMin = 15
		}

		tradingClient, mode, err := trFactory(creds)
		if err != nil {
			return 0, nil, err
		}
		if mode == "replay" {
			quoteDelayMin = 0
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
				OptionBP:          optionBP,
				HasAccountBP:      hasAccountBP,
				QuoteDelayMin:     quoteDelayMin,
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
			acc, _, err := resolveAccountCredentials(sc.store, cfg, strat.BrokerAccountID)
			if err != nil {
				return nil, err
			}
			var key int64
			if acc != nil {
				key = acc.ID
			}
			grp, ok := groupsByKey[key]
			if !ok {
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

	for _, strat := range strategies {
		acc, _ := strategyAccounts[strat.ID]
		var key int64
		if acc.BrokerAccountID != nil {
			key = *acc.BrokerAccountID
		}
		grp := groupsByKey[key]
		evalNow := now
		if grp.ctx.QuoteDelayMin > 0 {
			evalNow = now.Add(-time.Duration(grp.ctx.QuoteDelayMin) * time.Minute)
		}
		stratSignals, err := sc.evaluateStrategy(ctx, grp.mdClient, strat, grp.ctx.Positions, grp.ctx.OptionBP, grp.ctx.HasAccountBP, evalNow, run.ID, rateForDTE)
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
) ([]store.SignalRecord, error) {
	symbols, costBasisBySym := resolveStrategyTargets(strat, positions)
	if len(symbols) == 0 {
		return nil, nil
	}

	quotes, err := client.GetQuotes(ctx, symbols)
	if err != nil {
		return nil, fmt.Errorf("get quotes: %w", err)
	}

	minDTE, maxDTE := strat.Spec.DTEBounds()
	var out []store.SignalRecord
	for _, sym := range symbols {
		needsBars, needsGap, needsVol := filterRequirements(strat.Spec.Filters)
		var snapBars []engine.IntradayBar
		var openET time.Time
		var priorClose float64
		if needsBars {
			loc := scannerNYLocation()
			nowET := now.In(loc)
			openET = time.Date(nowET.Year(), nowET.Month(), nowET.Day(), 9, 30, 0, 0, loc)
			barProvider, ok := client.(broker.IntradayBarProvider)
			if !ok {
				log.Printf("scanner: bar-based filter for %s requires intraday bars (unsupported by %s)", sym, client.Name())
				continue
			}
			rawBars, bErr := barProvider.GetIntradayBars(ctx, sym, openET, nowET)
			if bErr != nil {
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
			if needsGap {
				priorClose = sc.resolvePriorClose(ctx, barProvider, sym, nowET)
			}
		}

		// Evaluate non-vol_regime filters before fetching option chains to avoid wasted chain reads.
		if len(strat.Spec.Filters) > 0 && !needsVol {
			snap := engine.NewMarketSnapshot(sym, now, quotes[sym], priorClose, openET, snapBars, nil, rateForDTE(minDTE))
			if ok, _ := engine.EvaluateFilters(strat.Spec.Filters, snap); !ok {
				continue
			}
		}

		expirations, err := client.GetExpirations(ctx, sym)
		if err != nil {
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
			continue
		}

		if len(strat.Spec.Filters) > 0 && needsVol {
			snap := engine.NewMarketSnapshot(sym, now, quotes[sym], priorClose, openET, snapBars, chains, lastRate)
			if ok, _ := engine.EvaluateFilters(strat.Spec.Filters, snap); !ok {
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
			return nil, err
		}

		for _, cand := range candidates {
			out = append(out, candidateToSignalRecord(strat.ID, runID, cand, mktCtx, strat.Spec.Entry.PricingMode))
		}
	}

	return out, nil
}

func filterRequirements(filters []engine.FilterSpec) (needsBars bool, needsGap bool, needsVol bool) {
	for _, f := range filters {
		switch f.Type {
		case "orb", "trend":
			needsBars = true
		case "gap":
			needsBars = true
			needsGap = true
		case "vol_regime":
			needsVol = true
		}
	}
	return needsBars, needsGap, needsVol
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
	case "alpaca":
		return alpaca.NewClient(env, accountID, token), env, nil
	case "", "tradier":
		return tradier.NewClient(env, token), env, nil
	default:
		return nil, "", fmt.Errorf("unsupported broker provider %q", creds.Provider)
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
