package scanner

import (
	"context"
	"math"
	"testing"
	"time"

	"lazyoption/internal/broker"
	"lazyoption/internal/domain"
	"lazyoption/internal/engine"
	"lazyoption/internal/marketdata"
	"lazyoption/internal/marketdata/parquet"
	"lazyoption/internal/store"
)

type barOnlyMD struct {
	barsByDate map[string][]broker.UnderlyingBar
}

func (m *barOnlyMD) Name() string                                                    { return "bar-only" }
func (m *barOnlyMD) GetQuotes(context.Context, []string) (map[string]float64, error) { return nil, nil }
func (m *barOnlyMD) GetExpirations(context.Context, string, string, string) ([]string, error) {
	return nil, nil
}
func (m *barOnlyMD) GetOptionChain(context.Context, string, string) ([]broker.OptionContract, error) {
	return nil, nil
}
func (m *barOnlyMD) GetIntradayBars(_ context.Context, sym string, from, to time.Time) ([]broker.UnderlyingBar, error) {
	key := sym + "|" + from.Format("2006-01-02")
	var out []broker.UnderlyingBar
	for _, b := range m.barsByDate[key] {
		if !b.Timestamp.Before(from) && b.Timestamp.Before(to) {
			out = append(out, b)
		}
	}
	return out, nil
}

func TestScanner_ExhaustedOptionBP_PriorCloseRegularBound_And_Replay0930GapAndMinInc(t *testing.T) {
	ctx := context.Background()
	loc := scannerNYLocation()

	// 1) resolvePriorClose must strictly bound prevEnd to regular-session close (16:00 regular / 13:00 early close),
	//    ignoring 16:04 or 13:04 after-hours bars!
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	mdBars := &barOnlyMD{
		barsByDate: map[string][]broker.UnderlyingBar{
			// Regular Friday 2026-05-01: 15:59 close = 500.00, 16:03 after-hours = 512.00.
			"SPY|2026-05-01": {
				{Timestamp: time.Date(2026, 5, 1, 15, 59, 0, 0, loc), Open: 499, High: 500.5, Low: 499, Close: 500.0, Volume: 100},
				{Timestamp: time.Date(2026, 5, 1, 16, 3, 0, 0, loc), Open: 510, High: 512, Low: 510, Close: 512.0, Volume: 50},
			},
			// Early-close Friday 2026-11-27 (13:00 ET close): 12:59 close = 600.00, 13:02 after-hours = 615.00.
			"SPY|2026-11-27": {
				{Timestamp: time.Date(2026, 11, 27, 12, 59, 0, 0, loc), Open: 599, High: 600.5, Low: 599, Close: 600.0, Volume: 100},
				{Timestamp: time.Date(2026, 11, 27, 13, 2, 0, 0, loc), Open: 610, High: 615, Low: 610, Close: 615.0, Volume: 50},
			},
		},
	}
	sc := New(st, nil)
	if got := sc.resolvePriorClose(ctx, mdBars, "SPY", time.Date(2026, 5, 4, 9, 30, 0, 0, loc)); got != 500.0 {
		t.Fatalf("regular priorClose = %.2f, want 500.00 (16:03 after-hours ignored)", got)
	}
	if got := sc.resolvePriorClose(ctx, mdBars, "SPY", time.Date(2026, 11, 30, 9, 30, 0, 0, loc)); got != 600.0 {
		t.Fatalf("early-close priorClose = %.2f, want 600.00 (13:02 after-hours ignored)", got)
	}

	// 2) Replay at exact 09:30:00 ET with gap filter (+0.5%..+2.0%), OptionDefinition MinPriceIncrement=0.05,
	//    AND exhausted OptionBP == 0 (with TotalEquity = 100000, TotalCash = 100000 reserved in collateral).
	lakeDir := t.TempDir()
	pStore, err := parquet.Open(lakeDir)
	if err != nil {
		t.Fatal(err)
	}
	prev1559 := time.Date(2026, 5, 1, 15, 59, 0, 0, loc)
	prev1603 := time.Date(2026, 5, 1, 16, 3, 0, 0, loc)
	curr0930 := time.Date(2026, 5, 4, 9, 30, 0, 0, loc)

	if _, err := pStore.WriteUnderlyingBars("MELI", "2026-05-01", []marketdata.UnderlyingBar{
		{TsNs: prev1559.UnixNano(), Open: 998, High: 1001, Low: 997, Close: 1000.0, Volume: 500},
		{TsNs: prev1603.UnixNano(), Open: 1020, High: 1025, Low: 1020, Close: 1025.0, Volume: 50},
	}); err != nil {
		t.Fatal(err)
	}
	// At 09:30:00, Open = 1010.0 (+1.0% gap vs 1000.0 regular close!), Close = 1050.0 (+5.0% future lookahead!).
	if _, err := pStore.WriteUnderlyingBars("MELI", "2026-05-04", []marketdata.UnderlyingBar{
		{TsNs: curr0930.UnixNano(), Open: 1010.0, High: 1052.0, Low: 1009.0, Close: 1050.0, Volume: 800},
	}); err != nil {
		t.Fatal(err)
	}
	meliPut := "MELI  260515P00980000"
	if _, err := pStore.WriteOptionDefinitions("MELI", "2026-05-04", []marketdata.OptionDefinition{
		{RawSymbol: meliPut, Expiration: "2026-05-15", OptionType: "put", Strike: 980, ContractMultiplier: 100, MinPriceIncrement: 0.05},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := pStore.WriteOptionExpirationQuotes("MELI", "2026-05-04", "2026-05-15", []marketdata.OptionQuote{
		{TsRecvNs: curr0930.UnixNano(), RawSymbol: meliPut, OptionType: "put", Strike: 980, Bid: 12.20, Ask: 12.60, Last: 12.40, BidSize: 10, AskSize: 10},
	}); err != nil {
		t.Fatal(err)
	}

	spec, _ := engine.BuildPreset("csp", engine.PresetOptions{
		Symbols: []string{"MELI"}, MinDTE: 5, MaxDTE: 20, MinDelta: 0.05, MaxDelta: 0.49,
	})
	spec.Constraints.MinAnnualReturn = 0.01
	spec.Legs[0].Liquidity.MaxSpreadPct = 0.30
	spec.Filters = []engine.FilterSpec{
		// Gap filter requires +0.5% to +2.0%: passes ONLY if 09:30 Open (1010 vs 1000 = +1.0%) is used
		// without 16:03 after-hours corruption (1010 vs 1025 = -1.46%) or 09:30 Close lookahead (1050 vs 1000 = +5.0%)!
		{Type: "gap", Min: 0.005, Max: 0.02, HasMin: true, HasMax: true},
	}
	strat, err := st.CreateStrategy(store.StrategyRecord{
		Name:      "MELI 09:30 Gap CSP",
		Structure: "csp",
		Spec:      spec,
	})
	if err != nil {
		t.Fatal(err)
	}

	clock := domain.NewClock(curr0930)
	replayMD := marketdata.NewReplayProvider(pStore, clock)
	exhaustedBroker := &exhaustedBPBrokerAdapter{
		bal: broker.Balance{TotalEquity: 100000, TotalCash: 100000, OptionBP: 0},
	}
	replayScanner := NewReplay(st, ReplayEnv{
		Clock:         clock.Now,
		RiskFreeRate:  0.045,
		MarketData:    replayMD,
		TradingBroker: exhaustedBroker,
	})

	outcome, err := replayScanner.Scan(ctx, "replay", &strat.ID)
	if err != nil {
		t.Fatalf("replayScanner.Scan at 09:30:00: %v", err)
	}
	// Exhausted OptionBP == 0 with TotalEquity > 0 MUST NOT fall back to TotalCash!
	if outcome.OptionBP != 0 || !outcome.HasAccountBP {
		t.Fatalf("expected OptionBP=0 and HasAccountBP=true when BP is exhausted, got OptionBP=%.2f HasAccountBP=%v", outcome.OptionBP, outcome.HasAccountBP)
	}

	sigs, err := st.ListSignals(store.SignalFilter{RunID: &outcome.Run.ID})
	if err != nil || len(sigs) != 1 {
		t.Fatalf("expected 1 signal passing 09:30:00 +1.0%% gap filter, got len=%d err=%v (diags=%+v)", len(sigs), err, outcome.Diagnostics)
	}
	if !sigs[0].SufficientBP {
		t.Fatal("expected pure market-driven signal to have SufficientBP=true (account BP is evaluated in Executor/ListSignals)")
	}
	if len(sigs[0].Legs) != 1 || math.Abs(sigs[0].Legs[0].MinPriceIncrement-0.05) > 1e-9 {
		t.Fatalf("expected SignalLegRecord.MinPriceIncrement=0.05 from OptionDefinition, got %+v", sigs[0].Legs)
	}
}

type exhaustedBPBrokerAdapter struct {
	bal broker.Balance
}

func (e *exhaustedBPBrokerAdapter) Name() string { return "exhausted-bp" }
func (e *exhaustedBPBrokerAdapter) GetBalances(context.Context, string) (broker.Balance, error) {
	return e.bal, nil
}
func (e *exhaustedBPBrokerAdapter) GetPositions(context.Context, string) ([]broker.Position, error) {
	return nil, nil
}
func (e *exhaustedBPBrokerAdapter) PlaceOrder(context.Context, string, broker.OrderRequest) (broker.OrderResponse, error) {
	return broker.OrderResponse{}, nil
}
func (e *exhaustedBPBrokerAdapter) ModifyOrder(context.Context, string, string, broker.ModifyOrderRequest) (broker.OrderResponse, error) {
	return broker.OrderResponse{}, nil
}
func (e *exhaustedBPBrokerAdapter) GetOrders(context.Context, string) ([]broker.BrokerOrder, error) {
	return nil, nil
}
func (e *exhaustedBPBrokerAdapter) GetOrder(context.Context, string, string) (*broker.BrokerOrder, error) {
	return nil, nil
}
func (e *exhaustedBPBrokerAdapter) CancelOrder(context.Context, string, string) error { return nil }
