package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"lazyoption/internal/broker"
	"lazyoption/internal/broker/tradier"
	"lazyoption/internal/engine"
	"lazyoption/internal/rates"
	"lazyoption/internal/store"
)

// ErrBrokerNotConfigured is returned when no real brokerage credentials are configured.
var ErrBrokerNotConfigured = errors.New("broker is not configured; please configure Tradier credentials in Settings")

// BrokerFactory resolves a Broker implementation and mode label from persisted settings.
type BrokerFactory func(settings map[string]string) (broker.Broker, string, error)

// Scanner orchestrates option-chain fetching, rule evaluation, and signal persistence.
type Scanner struct {
	store           *store.Store
	brokerFactory   BrokerFactory
	treasuryBaseURL string
}

// NewScanner constructs a Scanner backed by the given store.
func NewScanner(st *store.Store) *Scanner {
	return &Scanner{
		store:           st,
		brokerFactory:   selectBroker,
		treasuryBaseURL: rates.DefaultTreasuryXMLURL,
	}
}

// SetBrokerFactory overrides how the scanner resolves its broker client (intended for tests).
func (sc *Scanner) SetBrokerFactory(fn BrokerFactory) {
	if fn == nil {
		sc.brokerFactory = selectBroker
		return
	}
	sc.brokerFactory = fn
}

// SetTreasuryBaseURL overrides the Treasury XML feed base URL (intended for tests).
func (sc *Scanner) SetTreasuryBaseURL(url string) {
	if strings.TrimSpace(url) == "" {
		sc.treasuryBaseURL = rates.DefaultTreasuryXMLURL
		return
	}
	sc.treasuryBaseURL = url
}

// Scan executes option screening for a single strategy (when strategyID != nil) or all enabled strategies.
func (sc *Scanner) Scan(ctx context.Context, triggerType string, strategyID *int64) (store.ScanRunRecord, error) {
	if triggerType == "" {
		triggerType = "manual"
	}

	settings, err := sc.store.GetAllSettings()
	if err != nil {
		return store.ScanRunRecord{}, fmt.Errorf("load settings: %w", err)
	}

	factory := sc.brokerFactory
	if factory == nil {
		factory = selectBroker
	}
	client, mode, err := factory(settings)
	if err != nil {
		return store.ScanRunRecord{}, err
	}

	var (
		bal          broker.Balance
		positions    []broker.Position
		hasAccountBP bool
		optionBP     float64
	)

	bal, bErr := client.GetBalances(ctx, settings[keyTradierAccountID])
	pos, pErr := client.GetPositions(ctx, settings[keyTradierAccountID])
	if bErr != nil || pErr != nil {
		return store.ScanRunRecord{}, fmt.Errorf("fetch broker account data: balanceErr=%v positionsErr=%v", bErr, pErr)
	}
	optionBP = bal.OptionBP
	if optionBP == 0 {
		optionBP = bal.TotalCash
	}
	hasAccountBP = optionBP > 0
	positions = pos

	var strategies []store.StrategyRecord
	if strategyID != nil {
		st, err := sc.store.GetStrategy(*strategyID)
		if err != nil {
			return store.ScanRunRecord{}, fmt.Errorf("get strategy %d: %w", *strategyID, err)
		}
		if st == nil {
			return store.ScanRunRecord{}, fmt.Errorf("strategy %d not found", *strategyID)
		}
		strategies = []store.StrategyRecord{*st}
	} else {
		allStrategies, err := sc.store.ListStrategies()
		if err != nil {
			return store.ScanRunRecord{}, fmt.Errorf("list strategies: %w", err)
		}
		for _, st := range allStrategies {
			if st.Enabled {
				strategies = append(strategies, st)
			}
		}
	}

	run, err := sc.store.CreateScanRun(triggerType, strategyID, mode)
	if err != nil {
		return store.ScanRunRecord{}, fmt.Errorf("create scan run: %w", err)
	}

	now := time.Now()
	rateForDTE := sc.resolveRateForDTEFunc(ctx, settings, now)
	var allSignals []store.SignalRecord
	var scanErrors []string

	for _, strat := range strategies {
		stratSignals, err := sc.evaluateStrategy(ctx, client, strat, positions, optionBP, hasAccountBP, now, run.ID, rateForDTE)
		if err != nil {
			scanErrors = append(scanErrors, fmt.Sprintf("strategy %d (%s): %v", strat.ID, strat.Name, err))
			continue
		}
		allSignals = append(allSignals, stratSignals...)
	}

	sort.Slice(allSignals, func(i, j int) bool {
		if allSignals[i].AnnualReturn != allSignals[j].AnnualReturn {
			return allSignals[i].AnnualReturn > allSignals[j].AnnualReturn
		}
		if allSignals[i].Expiration != allSignals[j].Expiration {
			return allSignals[i].Expiration < allSignals[j].Expiration
		}
		return allSignals[i].Strike < allSignals[j].Strike
	})

	if err := sc.store.SaveScanSignals(run.ID, allSignals); err != nil {
		_ = sc.store.FinishScanRun(run.ID, "failed", 0, 0, err.Error())
		return store.ScanRunRecord{}, fmt.Errorf("save scan signals: %w", err)
	}

	orderCount, execWarnings := executeAutoStrategies(
		ctx, sc.store, client, settings[keyTradierAccountID], mode,
		run.ID, strategies, positions, optionBP, hasAccountBP,
	)
	scanErrors = append(scanErrors, execWarnings...)

	status := "completed"
	errMsg := strings.Join(scanErrors, "; ")
	if err := sc.store.FinishScanRun(run.ID, status, len(allSignals), orderCount, errMsg); err != nil {
		return store.ScanRunRecord{}, fmt.Errorf("finish scan run: %w", err)
	}

	updated, err := sc.store.GetScanRun(run.ID)
	if err != nil || updated == nil {
		run.Status = status
		run.SignalCount = len(allSignals)
		run.OrderCount = orderCount
		run.ErrorMsg = errMsg
		return run, nil
	}
	return *updated, nil
}

func (sc *Scanner) evaluateStrategy(
	ctx context.Context,
	client broker.Broker,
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

	var out []store.SignalRecord
	for _, sym := range symbols {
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
			if err != nil || dte < 0 {
				continue
			}
			if dte < strat.MinDTE {
				continue
			}
			if (strat.MaxDTE > 0 || (strat.MinDTE == 0 && strat.MaxDTE == 0)) && dte > strat.MaxDTE {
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

		cfg := engine.RuleConfig{
			ID:              fmt.Sprintf("%d", strat.ID),
			Name:            strat.Name,
			Symbol:          sym,
			Strategy:        engine.StrategyType(strat.Strategy),
			MinDTE:          strat.MinDTE,
			MaxDTE:          strat.MaxDTE,
			MinDelta:        strat.MinDelta,
			MaxDelta:        strat.MaxDelta,
			LongMinDelta:    strat.LongMinDelta,
			LongMaxDelta:    strat.LongMaxDelta,
			WingMode:        engine.WingMode(strat.WingMode),
			WingWidth:       strat.WingWidth,
			PricingMode:     engine.PricingMode(strat.PricingMode),
			MinAnnualReturn: strat.MinAnnualReturn,
			MinOpenInterest: int64(strat.MinOpenInterest),
			MaxSpreadPct:    strat.MaxSpreadPct,
			FilterByBP:      strat.FilterByBP,
		}

		mktCtx := engine.MarketContext{
			UnderlyingPrice: quotes[sym],
			CostBasis:       costBasisBySym[sym],
			OptionBP:        optionBP,
			HasAccountBP:    hasAccountBP,
			RiskFreeRate:    lastRate,
			Now:             now,
		}

		candidates, err := engine.EvaluateRule(cfg, mktCtx, chains)
		if err != nil {
			return nil, err
		}

		for _, cand := range candidates {
			out = append(out, candidateToSignalRecord(strat.ID, runID, cand, mktCtx, cfg.PricingMode))
		}
	}

	return out, nil
}

func (sc *Scanner) resolveRateForDTEFunc(ctx context.Context, settings map[string]string, now time.Time) func(dte int) float64 {
	manualRate := engine.DefaultRiskFreeRate
	if raw := strings.TrimSpace(settings[keyRiskFreeRateManual]); raw != "" {
		if parsed, err := strconv.ParseFloat(raw, 64); err == nil && parsed >= 0 && parsed <= 0.5 {
			manualRate = parsed
		}
	}

	if strings.EqualFold(strings.TrimSpace(settings[keyRiskFreeRateMode]), "manual") {
		return func(int) float64 { return manualRate }
	}

	var curve rates.YieldCurve
	if rawCurve := strings.TrimSpace(settings[keyTreasuryCurveJSON]); rawCurve != "" {
		_ = json.Unmarshal([]byte(rawCurve), &curve)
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
		fresh, err := rates.FetchLatestTreasuryCurve(ctx, nil, sc.treasuryBaseURL, now)
		if err != nil {
			log.Printf("scanner: treasury yield curve sync failed (using cached/manual fallback): %v", err)
		} else if len(fresh.Points) > 0 {
			curve = fresh
			if raw, mErr := json.Marshal(fresh); mErr == nil {
				_ = sc.store.SetSetting(keyTreasuryCurveJSON, string(raw))
			}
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

func selectBroker(settings map[string]string) (broker.Broker, string, error) {
	token := strings.TrimSpace(settings[keyTradierToken])
	accountID := strings.TrimSpace(settings[keyTradierAccountID])
	if token == "" || accountID == "" {
		return nil, "", ErrBrokerNotConfigured
	}
	env := strings.ToLower(strings.TrimSpace(settings[keyTradierEnv]))
	if env != "production" {
		env = "sandbox"
	}
	return tradier.NewClient(env, token), env, nil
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

	for _, s := range strat.Symbols {
		addSymbol(s)
	}

	if strings.EqualFold(strat.Strategy, string(engine.StrategyCC)) && strat.AutoCCPositions {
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
		// Still populate cost basis from positions if available for CC rules with AutoCCPositions == false.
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
		sign := 1.0
		if strings.EqualFold(l.Action, "sell") {
			sign = -1.0
		}
		netDelta += sign * l.Delta
		netTheta += sign * l.Theta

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
			Quantity:       1,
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
		Strategy:        string(cand.Strategy),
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
		Breakevens:      cand.Breakevens,
		NetDelta:        netDelta,
		NetTheta:        netTheta,
		SufficientBP:    cand.SufficientBP,
		CostBasis:       ctx.CostBasis,
		Legs:            legs,
	}
}
