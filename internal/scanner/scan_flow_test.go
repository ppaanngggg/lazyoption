package scanner

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"lazyoption/internal/broker"
	"lazyoption/internal/engine"
	"lazyoption/internal/rates"
	"lazyoption/internal/settings"
	"lazyoption/internal/store"
)

type scanFakeBroker struct {
	quotes        map[string]float64
	expirations   map[string][]string
	expirationErr map[string]error
	chains        map[string]map[string][]broker.OptionContract
	intradayBars  map[string][]broker.UnderlyingBar
	balance       broker.Balance
	positions     []broker.Position
	chainCalls    int32
}

func (f *scanFakeBroker) Name() string { return "scan-fake" }

func (f *scanFakeBroker) GetQuotes(_ context.Context, symbols []string) (map[string]float64, error) {
	out := make(map[string]float64, len(symbols))
	for _, s := range symbols {
		if px, ok := f.quotes[s]; ok {
			out[s] = px
		}
	}
	return out, nil
}

func (f *scanFakeBroker) GetExpirations(_ context.Context, symbol string) ([]string, error) {
	if err := f.expirationErr[symbol]; err != nil {
		return nil, err
	}
	return f.expirations[symbol], nil
}

func (f *scanFakeBroker) GetOptionChain(_ context.Context, symbol, expiration string) ([]broker.OptionContract, error) {
	atomic.AddInt32(&f.chainCalls, 1)
	if byExp := f.chains[symbol]; byExp != nil {
		return byExp[expiration], nil
	}
	return nil, nil
}

func (f *scanFakeBroker) GetIntradayBars(_ context.Context, symbol string, from, to time.Time) ([]broker.UnderlyingBar, error) {
	var out []broker.UnderlyingBar
	for _, b := range f.intradayBars[symbol] {
		if !b.Timestamp.Before(from) && b.Timestamp.Before(to) {
			out = append(out, b)
		}
	}
	return out, nil
}

func (f *scanFakeBroker) GetBalances(_ context.Context, _ string) (broker.Balance, error) {
	return f.balance, nil
}

func (f *scanFakeBroker) GetPositions(_ context.Context, _ string) ([]broker.Position, error) {
	return f.positions, nil
}

func (f *scanFakeBroker) PlaceOrder(_ context.Context, _ string, _ broker.OrderRequest) (broker.OrderResponse, error) {
	return broker.OrderResponse{}, nil
}

func (f *scanFakeBroker) ModifyOrder(_ context.Context, _ string, _ string, _ broker.ModifyOrderRequest) (broker.OrderResponse, error) {
	return broker.OrderResponse{}, nil
}

func (f *scanFakeBroker) GetOrders(_ context.Context, _ string) ([]broker.BrokerOrder, error) {
	return nil, nil
}

func (f *scanFakeBroker) CancelOrder(_ context.Context, _ string, _ string) error {
	return nil
}

func setupScannerTest(t *testing.T) (*Scanner, store.Store, *settings.Manager) {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	cfgMgr, err := settings.NewManager(st)
	if err != nil {
		t.Fatalf("settings.NewManager: %v", err)
	}
	// Use manual rate by default so tests never hit live Treasury XML.
	rate := 0.045
	if _, err := cfgMgr.Update(settings.UpdateInput{
		RiskFreeRateMode:   "manual",
		RiskFreeRateManual: &rate,
	}); err != nil {
		t.Fatalf("settings.Update: %v", err)
	}

	sc := New(st, cfgMgr)
	return sc, st, cfgMgr
}

func TestScanner_Scan_FilterByBP_AutoCC_PartialError_AndScoping(t *testing.T) {
	sc, st, _ := setupScannerTest(t)
	ctx := context.Background()

	loc := scannerNYLocation()
	now := time.Date(2026, 5, 4, 11, 0, 0, 0, loc)
	sc.SetClock(func() time.Time { return now })

	exp := "2026-05-22"
	fb := &scanFakeBroker{
		quotes: map[string]float64{
			"SPY":  510.0,
			"AAPL": 200.0,
			"NVDA": 125.0,
			"BAD":  100.0,
		},
		expirations: map[string][]string{
			"SPY":  {exp},
			"AAPL": {exp},
			"NVDA": {exp},
		},
		expirationErr: map[string]error{
			"BAD": errors.New("upstream expiration timeout"),
		},
		chains: map[string]map[string][]broker.OptionContract{
			"SPY": {
				exp: {
					{Symbol: "SPY260522P00500000", Underlying: "SPY", OptionType: "put", Strike: 500, ExpirationDate: exp, Bid: 3.10, Ask: 3.30, OpenInterest: 800},
				},
			},
			"AAPL": {
				exp: {
					{Symbol: "AAPL260522P00190000", Underlying: "AAPL", OptionType: "put", Strike: 190, ExpirationDate: exp, Bid: 1.90, Ask: 2.10, OpenInterest: 600},
				},
			},
			"NVDA": {
				exp: {
					{Symbol: "NVDA260522C00135000", Underlying: "NVDA", OptionType: "call", Strike: 135, ExpirationDate: exp, Bid: 1.40, Ask: 1.60, OpenInterest: 900},
				},
			},
		},
		// OptionBP = $25,000 -> AAPL 190P ($19,000 collateral) is affordable, SPY 500P ($50,000) is NOT.
		balance: broker.Balance{TotalEquity: 50000, TotalCash: 25000, OptionBP: 25000},
		// Hold 200 shares of NVDA at $120/sh ($24,000 total cost basis) for Auto-CC discovery.
		positions: []broker.Position{
			{Symbol: "NVDA", Quantity: 200, CostBasis: 24000},
			{Symbol: "MSFT", Quantity: 50, CostBasis: 20000}, // <100 shares, ignored for CC
		},
	}

	sc.SetBrokerFactory(func(_ broker.Credentials) (broker.Broker, string, error) {
		return fb, "sandbox", nil
	})

	acc, err := st.CreateBrokerAccount(store.BrokerAccountRecord{
		Name:      "Scan Sandbox",
		Provider:  "tradier",
		Env:       "sandbox",
		AccountID: "VA-SCAN",
		Token:     "tok",
		IsDefault: true,
	})
	if err != nil {
		t.Fatalf("CreateBrokerAccount: %v", err)
	}

	cspSpec, _ := engine.BuildPreset("csp", engine.PresetOptions{Symbols: []string{"SPY", "AAPL", "BAD"}, MinDTE: 5, MaxDTE: 45, MinDelta: 0.05, MaxDelta: 0.45})
	cspSpec.Constraints.MinAnnualReturn = 0.01
	cspSpec.Legs[0].Liquidity.MaxSpreadPct = 0.30
	cspStrat, err := st.CreateStrategy(store.StrategyRecord{
		Name:            "Affordable CSP",
		BrokerAccountID: &acc.ID,
		Enabled:         true,
		Spec:            cspSpec,
	})
	if err != nil {
		t.Fatalf("CreateStrategy(csp): %v", err)
	}

	ccSpec, _ := engine.BuildPreset("cc", engine.PresetOptions{Symbols: []string{}, MinDTE: 5, MaxDTE: 45, MinDelta: 0.05, MaxDelta: 0.45})
	ccSpec.Symbols = nil
	ccSpec.Constraints.MinAnnualReturn = 0.01
	ccSpec.Legs[0].Liquidity.MaxSpreadPct = 0.30
	ccStrat, err := st.CreateStrategy(store.StrategyRecord{
		Name:            "Auto CC",
		BrokerAccountID: &acc.ID,
		AutoCCPositions: true,
		Enabled:         true,
		Spec:            ccSpec,
	})
	if err != nil {
		t.Fatalf("CreateStrategy(cc): %v", err)
	}

	// Full scan across both enabled strategies: BAD symbol fails GetExpirations gracefully without aborting healthy symbols.
	outcome, err := sc.Scan(ctx, "manual", nil)
	if err != nil {
		t.Fatalf("Scan(all): %v", err)
	}
	if outcome.Run.Status != "completed" {
		t.Fatalf("expected completed scan run despite BAD symbol failure, got %+v", outcome.Run)
	}

	sigs, err := st.ListSignals(store.SignalFilter{RunID: &outcome.Run.ID})
	if err != nil {
		t.Fatalf("ListSignals: %v", err)
	}

	// Expect SPY CSP marked SufficientBP=false (scanner never hides unaffordable signals), AAPL CSP SufficientBP=true, and NVDA Auto-CC.
	var gotAAPLCSP, gotNVDACC, gotSPYUnaffordable bool
	for _, s := range sigs {
		switch {
		case s.Symbol == "SPY":
			if s.SufficientBP {
				t.Fatalf("expected SPY 500P ($50k collateral > $25k BP) to be marked SufficientBP=false")
			}
			gotSPYUnaffordable = true
		case s.Symbol == "AAPL" && s.Structure == "csp":
			gotAAPLCSP = true
			if !s.SufficientBP {
				t.Fatalf("expected AAPL CSP to be marked SufficientBP=true")
			}
		case s.Symbol == "NVDA" && s.Structure == "cc":
			gotNVDACC = true
			if math.Abs(s.CostBasis-120.0) > 0.01 {
				t.Fatalf("expected NVDA CC cost basis 120.0, got %.2f", s.CostBasis)
			}
		}
	}
	if !gotSPYUnaffordable || !gotAAPLCSP || !gotNVDACC {
		t.Fatalf("expected SPY(SufficientBP=false), AAPL CSP, and NVDA Auto-CC signals, got %+v", sigs)
	}

	// Strategy-scoped scan only evaluates ccStrat.
	scopedOut, err := sc.Scan(ctx, "scheduled", &ccStrat.ID)
	if err != nil {
		t.Fatalf("Scan(scoped): %v", err)
	}
	scopedSigs, _ := st.ListSignals(store.SignalFilter{RunID: &scopedOut.Run.ID})
	if len(scopedSigs) != 1 || scopedSigs[0].StrategyID == nil || *scopedSigs[0].StrategyID != ccStrat.ID {
		t.Fatalf("expected only ccStrat signal in scoped scan, got %+v", scopedSigs)
	}

	// Nonexistent strategyID returns store.ErrNotFound.
	missingID := int64(99999)
	if _, err := sc.Scan(ctx, "manual", &missingID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("Scan(missing strategy) err=%v, want ErrNotFound", err)
	}
	_ = cspStrat
}

func TestScanner_Scan_ORBFilterIntegration(t *testing.T) {
	sc, st, _ := setupScannerTest(t)
	ctx := context.Background()

	loc := scannerNYLocation()
	// 10:15 ET (past 30-min ORB window 09:30..10:00)
	now := time.Date(2026, 5, 4, 10, 15, 0, 0, loc)
	sc.SetClock(func() time.Time { return now })

	exp := "2026-05-22"
	fb := &scanFakeBroker{
		quotes:      map[string]float64{"SPY": 501.0}, // inside ORB [499, 503]
		expirations: map[string][]string{"SPY": {exp}},
		chains: map[string]map[string][]broker.OptionContract{
			"SPY": {
				exp: {
					{Symbol: "SPY260522P00490000", Underlying: "SPY", OptionType: "put", Strike: 490, ExpirationDate: exp, Bid: 2.10, Ask: 2.30, OpenInterest: 800},
				},
			},
		},
		intradayBars: map[string][]broker.UnderlyingBar{
			"SPY": {
				{Timestamp: time.Date(2026, 5, 4, 9, 35, 0, 0, loc), Open: 500, High: 502, Low: 499, Close: 501},
				{Timestamp: time.Date(2026, 5, 4, 9, 50, 0, 0, loc), Open: 501, High: 503, Low: 500, Close: 502},
			},
		},
		balance: broker.Balance{TotalEquity: 100000, TotalCash: 100000, OptionBP: 100000},
	}

	sc.SetBrokerFactory(func(_ broker.Credentials) (broker.Broker, string, error) {
		return fb, "replay", nil
	})
	if _, err := st.CreateBrokerAccount(store.BrokerAccountRecord{
		Name: "ORB Paper", Provider: "tradier", Env: "sandbox", AccountID: "VA-ORB", Token: "tok", IsDefault: true,
	}); err != nil {
		t.Fatalf("CreateBrokerAccount: %v", err)
	}
	orbSpec, _ := engine.BuildPreset("csp", engine.PresetOptions{Symbols: []string{"SPY"}, MinDTE: 5, MaxDTE: 45, MinDelta: 0.05, MaxDelta: 0.45})
	orbSpec.Constraints.MinAnnualReturn = 0.01
	orbSpec.Legs[0].Liquidity.MaxSpreadPct = 0.30
	orbSpec.Filters = []engine.FilterSpec{{Type: "orb", WindowMin: 30, Mode: "breakout_up"}}
	if _, err := st.CreateStrategy(store.StrategyRecord{
		Name:    "ORB Breakout CSP",
		Enabled: true,
		Spec:    orbSpec,
	}); err != nil {
		t.Fatalf("CreateStrategy: %v", err)
	}

	// Spot 501 <= ORB high 503 -> blocked before fetching option chain.
	outBlocked, err := sc.Scan(ctx, "manual", nil)
	if err != nil {
		t.Fatalf("Scan(blocked): %v", err)
	}
	if outBlocked.Run.SignalCount != 0 || atomic.LoadInt32(&fb.chainCalls) != 0 {
		t.Fatalf("expected ORB filter to block scan before chain fetch (signals=%d chainCalls=%d)",
			outBlocked.Run.SignalCount, atomic.LoadInt32(&fb.chainCalls))
	}

	// Spot breaks out to 505 > ORB high 503 -> passes and produces signal.
	fb.quotes["SPY"] = 505.0
	outPassed, err := sc.Scan(ctx, "manual", nil)
	if err != nil {
		t.Fatalf("Scan(passed): %v", err)
	}
	if outPassed.Run.SignalCount == 0 || atomic.LoadInt32(&fb.chainCalls) == 0 {
		t.Fatalf("expected ORB breakout_up to pass and evaluate chain (signals=%d chainCalls=%d)",
			outPassed.Run.SignalCount, atomic.LoadInt32(&fb.chainCalls))
	}
}

func TestScanner_ResolveRateForDTE_ModesAndFallback(t *testing.T) {
	sc, _, cfgMgr := setupScannerTest(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 8, 15, 0, 0, 0, time.UTC)

	var xmlHits int32
	mockTreasury := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&xmlHits, 1)
		w.Header().Set("Content-Type", "application/xml")
		_, _ = fmt.Fprint(w, `<?xml version="1.0" encoding="utf-8"?>
<feed xmlns="http://www.w3.org/2005/Atom" xmlns:m="http://schemas.microsoft.com/ado/2007/08/dataservices/metadata" xmlns:d="http://schemas.microsoft.com/ado/2007/08/dataservices">
  <entry><content type="application/xml"><m:properties>
    <d:NEW_DATE>2026-12-07T00:00:00</d:NEW_DATE>
    <d:BC_1MONTH>4.20</d:BC_1MONTH>
    <d:BC_3MONTH>4.50</d:BC_3MONTH>
    <d:BC_1YEAR>4.00</d:BC_1YEAR>
  </m:properties></content></entry>
</feed>`)
	}))
	defer mockTreasury.Close()
	sc.SetTreasuryBaseURL(mockTreasury.URL)

	// 1. Manual mode returns exact manual rate with zero HTTP calls.
	fnManual := sc.resolveRateForDTEFunc(ctx, settings.Config{
		RiskFreeRateMode:   "manual",
		RiskFreeRateManual: 0.0375,
	}, now)
	if got := fnManual(30); math.Abs(got-0.0375) > 1e-9 || atomic.LoadInt32(&xmlHits) != 0 {
		t.Fatalf("manual mode: got=%.6f hits=%d", got, xmlHits)
	}

	// 2. Auto mode with fresh cached curve uses cache without HTTP fetch.
	freshCurve := &rates.YieldCurve{
		AsOf:      "2026-12-07",
		FetchedAt: now.Add(-2 * time.Hour).Format(time.RFC3339),
		Points:    []rates.YieldPoint{{Days: 30, Rate: 0.041}, {Days: 90, Rate: 0.047}},
	}
	fnCached := sc.resolveRateForDTEFunc(ctx, settings.Config{
		RiskFreeRateMode:   "auto",
		RiskFreeRateManual: 0.045,
		TreasuryCurve:      freshCurve,
	}, now)
	if got := fnCached(60); math.Abs(got-0.044) > 1e-6 || atomic.LoadInt32(&xmlHits) != 0 {
		t.Fatalf("fresh cache mode: got=%.6f hits=%d", got, xmlHits)
	}

	// 3. Auto mode with stale/empty cache fetches Treasury XML and persists it.
	fnFetched := sc.resolveRateForDTEFunc(ctx, settings.Config{
		RiskFreeRateMode:   "auto",
		RiskFreeRateManual: 0.045,
	}, now)
	if got := fnFetched(30); math.Abs(got-0.042) > 1e-6 || atomic.LoadInt32(&xmlHits) != 1 {
		t.Fatalf("fetched mode: got=%.6f hits=%d", got, xmlHits)
	}
	if cfgMgr.Get().TreasuryCurve == nil {
		t.Fatalf("expected fetched Treasury curve to be cached in settings")
	}

	// 4. Auto mode with broken Treasury endpoint falls back to manual rate.
	broken := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer broken.Close()
	sc.SetTreasuryBaseURL(broken.URL)

	fnFallback := sc.resolveRateForDTEFunc(ctx, settings.Config{
		RiskFreeRateMode:   "auto",
		RiskFreeRateManual: 0.049,
	}, now)
	if got := fnFallback(30); math.Abs(got-0.049) > 1e-9 {
		t.Fatalf("fallback mode: got=%.6f want=0.049", got)
	}
}
