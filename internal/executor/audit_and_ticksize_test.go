package executor

import (
	"context"
	"encoding/json"
	"math"
	"testing"
	"time"

	"lazyoption/internal/broker"
	"lazyoption/internal/engine"
	"lazyoption/internal/settings"
	"lazyoption/internal/store"
)

type pennyFakeBroker struct {
	broker.Broker
	pennyBySym map[string]bool
}

var _ broker.PennyProgramProvider = (*pennyFakeBroker)(nil)

func (f *pennyFakeBroker) IsPennyProgram(symbol string) (bool, bool) {
	v, ok := f.pennyBySym[symbol]
	return v, ok
}

func TestPeakProfitPersistenceAcrossRestart(t *testing.T) {
	st, exec1, mock, nowPtr := setupSupervisorTest(t, false)
	*nowPtr = time.Date(2026, 6, 10, 11, 0, 0, 0, time.FixedZone("EDT", -4*3600))

	accs, err := st.ListBrokerAccounts()
	if err != nil || len(accs) == 0 {
		t.Fatalf("ListBrokerAccounts: %v", err)
	}
	acc := accs[0]

	spec, _ := engine.BuildPreset("csp", engine.PresetOptions{Symbols: []string{"SPY"}})
	spec.Exits = []engine.ExitRuleSpec{
		{Name: "Trail", Trigger: engine.ExitTrigger{Type: "trailing_stop", Value: 0.20, ArmAt: 0.40}, OrderType: "market"},
	}
	strat, err := st.CreateStrategy(store.StrategyRecord{
		Name: "Trail CSP", Structure: "csp", Spec: spec,
	})
	if err != nil {
		t.Fatalf("CreateStrategy: %v", err)
	}

	tg, err := st.CreateTradeGroup(store.TradeGroupRecord{
		BrokerAccountID: &acc.ID, BrokerAccountName: acc.Name, StrategyID: &strat.ID, StrategyName: strat.Name,
		Symbol: "SPY", Structure: "csp", Expiration: "2026-06-26",
		Legs:              []store.SignalLegRecord{{Action: "sell", OptionType: "put", Strike: 590, ContractSymbol: "SPY260626P00590000", Quantity: 1}},
		OpenQuantity:      1,
		RemainingQuantity: 1,
		EntryCredit:       2.00,
		Status:            "open",
		Source:            "order",
	})
	if err != nil {
		t.Fatalf("CreateTradeGroup: %v", err)
	}

	// closeMid=1.00 -> 50% profit (arms trailing stop at 40%).
	mock.chains["SPY|2026-06-26"] = []broker.OptionContract{
		{Symbol: "SPY260626P00590000", Underlying: "SPY", OptionType: "put", Strike: 590, ExpirationDate: "2026-06-26", Bid: 0.98, Ask: 1.02},
	}

	res1, err := exec1.SuperviseExitRules(context.Background())
	if err != nil || res1.ExitsTriggered != 0 {
		t.Fatalf("pass 1 (arm): res=%+v err=%v", res1, err)
	}
	persistedTG, _ := st.GetTradeGroup(tg.ID)
	if persistedTG == nil || math.Abs(persistedTG.PeakProfitFrac-0.50) > 1e-6 {
		t.Fatalf("expected persisted PeakProfitFrac=0.50, got %+v", persistedTG)
	}

	// Simulated process restart: brand-new Executor with empty in-memory map.
	// Profit pulls back to 25% (closeMid=1.50 -> drawdown 0.25 >= 0.20 from persisted 0.50 peak) -> MUST trigger.
	mock.chains["SPY|2026-06-26"][0].Bid = 1.48
	mock.chains["SPY|2026-06-26"][0].Ask = 1.52

	cfgMgr, _ := settings.NewManager(st)
	exec2 := New(st, cfgMgr)
	exec2.SetMarketHoursOnly(false)
	exec2.SetClock(func() time.Time { return nowPtr.Add(time.Minute) })
	exec2.SetBrokerFactory(func(_ broker.Credentials) (broker.Broker, string, error) { return mock, "sandbox", nil })

	res2, err := exec2.SuperviseExitRules(context.Background())
	if err != nil || res2.ExitsTriggered != 1 {
		t.Fatalf("pass 2 after restart: expected trailing_stop to trigger from persisted peak, got res=%+v err=%v", res2, err)
	}
}

func TestTickSizeAlignmentInExecuteAuto(t *testing.T) {
	st, exec, mock, _ := setupSupervisorTest(t, false)
	accs, _ := st.ListBrokerAccounts()
	acc := accs[0]

	strat, err := st.CreateStrategy(store.StrategyRecord{
		Name:      "XYZ CSP",
		Structure: "csp",
		Spec: engine.StrategySpec{
			Symbols:          []string{"XYZ"},
			Sizing:           engine.SizingSpec{Mode: "fixed", Quantity: 1},
			Entry:            engine.EntrySpec{OrderType: "limit", ValuationMode: engine.ValuationMid},
			MaxOpenPositions: 5,
		},
	})
	if err != nil {
		t.Fatalf("CreateStrategy: %v", err)
	}

	run, _ := st.CreateScanRun("scheduled", &strat.ID, "sandbox")
	_ = st.SaveScanSignals(run.ID, []store.SignalRecord{
		{
			StrategyID: &strat.ID, Symbol: "XYZ", ContractSymbol: "XYZ260626P00100000", Structure: "csp", Strike: 100, Expiration: "2026-06-26",
			NetCredit: 4.13, SufficientBP: true,
			Legs: []store.SignalLegRecord{{Action: "sell", OptionType: "put", Strike: 100, ContractSymbol: "XYZ260626P00100000", Quantity: 1}},
		},
	})

	fb := &pennyFakeBroker{Broker: mock, pennyBySym: map[string]bool{"XYZ": false}}
	exec.SetBrokerFactory(func(_ broker.Credentials) (broker.Broker, string, error) { return fb, "sandbox", nil })

	placed, warnings := exec.ExecuteAuto(context.Background(), AutoExecuteInput{
		RunID:           run.ID,
		Mode:            "sandbox",
		BrokerAccountID: &acc.ID,
		AccountID:       acc.AccountID,
		Strategies:      []store.StrategyRecord{strat},
		OptionBP:        50000,
	})
	if placed != 1 || len(warnings) != 0 {
		t.Fatalf("ExecuteAuto: placed=%d warnings=%v", placed, warnings)
	}
	orders, err := st.ListTradeOrders(store.TradeOrderFilter{StrategyID: &strat.ID})
	if err != nil || len(orders) != 1 {
		t.Fatalf("ListTradeOrders: %+v err=%v", orders, err)
	}
	// Non-penny single-leg >= $3.00 must align $4.13 -> $4.10 ($0.10 tick).
	if math.Abs(orders[0].LimitPrice-4.10) > 1e-6 {
		t.Fatalf("expected non-penny tick-aligned limit_price=4.10, got %.2f", orders[0].LimitPrice)
	}
}

func TestStrategySpecFrozenOnTradeGroupFill(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	spec, _ := engine.BuildPreset("csp", engine.PresetOptions{Symbols: []string{"SPY"}})
	strat, _ := st.CreateStrategy(store.StrategyRecord{Name: "Frozen Spec CSP", Structure: "csp", Spec: spec})
	ord, _ := st.CreateTradeOrder(store.TradeOrderRecord{
		StrategyID: &strat.ID, StrategyName: strat.Name, Symbol: "SPY", Structure: "csp", Expiration: "2026-06-26",
		Legs:        []store.SignalLegRecord{{Action: "sell", OptionType: "put", Strike: 590, ContractSymbol: "SPY260626P00590000", Quantity: 1}},
		Quantity:    1,
		OrderIntent: "open",
		Status:      "open",
	})
	if err := syncTradeGroupOnFill(st, ord, "open", "filled", 1, 1.50, "2026-06-10T14:00:00Z", "2026-06-10T14:00:00Z", 0); err != nil {
		t.Fatalf("syncTradeGroupOnFill: %v", err)
	}
	tg, err := st.GetTradeGroupByOpenOrderID(ord.ID)
	if err != nil || tg == nil {
		t.Fatalf("GetTradeGroupByOpenOrderID: %+v err=%v", tg, err)
	}
	var decoded engine.StrategySpec
	if err := json.Unmarshal([]byte(tg.StrategySpecJSON), &decoded); err != nil || len(decoded.Symbols) != 1 || decoded.Symbols[0] != "SPY" {
		t.Fatalf("expected frozen StrategySpecJSON on trade group, got %q (err=%v)", tg.StrategySpecJSON, err)
	}
}

func TestTickSizeFromLegMinPriceIncrement_And_CrossExpirationPerLegDeltaAndActiveFarLeg(t *testing.T) {
	// 1) buildOrderRequestWithTick & computeAlignedCloseOrderPriceAndType use leg.MinPriceIncrement=0.05
	//    on single-leg orders even when isPenny=true (unwarmed broker client), while multi-leg COB stays $0.01.
	singleLow := buildOrderRequestWithTick(store.SignalRecord{
		Symbol:    "MELI",
		NetCredit: 1.23,
		Legs: []store.SignalLegRecord{
			{Action: "sell", OptionType: "put", Strike: 1400, ContractSymbol: "MELI260619P01400000", Quantity: 1, MinPriceIncrement: 0.05},
		},
	}, 1, "limit", "day", 1, true)
	if math.Abs(singleLow.Price-1.25) > 1e-6 {
		t.Fatalf("single-leg <$3 with MinPriceIncrement=0.05: Price=%.2f, want 1.25", singleLow.Price)
	}

	singleHigh := buildOrderRequestWithTick(store.SignalRecord{
		Symbol:    "MELI",
		NetCredit: 3.04,
		Legs: []store.SignalLegRecord{
			{Action: "sell", OptionType: "put", Strike: 1400, ContractSymbol: "MELI260619P01400000", Quantity: 1, MinPriceIncrement: 0.05},
		},
	}, 1, "limit", "day", 1, true)
	if math.Abs(singleHigh.Price-3.00) > 1e-6 {
		t.Fatalf("single-leg >=$3 with MinPriceIncrement=0.05: Price=%.2f, want 3.00 ($0.10 non-penny tier)", singleHigh.Price)
	}

	multiCOB := buildOrderRequestWithTick(store.SignalRecord{
		Symbol:    "MELI",
		NetCredit: 1.23,
		Legs: []store.SignalLegRecord{
			{Action: "sell", OptionType: "put", Strike: 1400, ContractSymbol: "MELI260619P01400000", Quantity: 1, MinPriceIncrement: 0.05},
			{Action: "buy", OptionType: "put", Strike: 1390, ContractSymbol: "MELI260619P01390000", Quantity: 1, MinPriceIncrement: 0.05},
		},
	}, 1, "limit", "day", 1, true)
	if math.Abs(multiCOB.Price-1.23) > 1e-6 {
		t.Fatalf("multi-leg equity COB must preserve $0.01 increment: Price=%.2f, want 1.23", multiCOB.Price)
	}

	_, _, closePx := computeAlignedCloseOrderPriceAndType(&store.TradeGroupRecord{
		Symbol:      "MELI",
		EntryCredit: 2.50,
		Legs: []store.SignalLegRecord{
			{Action: "sell", OptionType: "put", Strike: 1400, ContractSymbol: "MELI260619P01400000", Quantity: 1, MinPriceIncrement: 0.05},
		},
	}, nil, "limit", 1.12)
	if math.Abs(closePx-1.10) > 1e-6 {
		t.Fatalf("single-leg close with MinPriceIncrement=0.05: closePx=%.2f, want 1.10", closePx)
	}

	// 2) Cross-expiration diagonal/calendar spread:
	//    - evaluateTradeGroupExit computes BS Delta for each short leg using its OWN leg.Expiration (far leg 2026-08-21, not tg.Expiration 2026-06-19).
	//    - After near leg 2026-06-19 expires (now = 2026-06-22 11:00 ET), SuperviseTradeGroup does NOT freeze the group prematurely
	//      because max leg expiration 2026-08-21 is still active, and submits a close order on the active far leg!
	ctx := context.Background()
	loc := nyLocation()
	st, exec, mock, nowPtr := setupSupervisorTest(t, false)

	accs, _ := st.ListBrokerAccounts()
	accID := accs[0].ID

	nearPut := "SPY260619P00505000"
	farShortPut := "SPY260821P00490000" // 20 pts OTM put

	tBeforeNearExpiry := time.Date(2026, 6, 18, 10, 0, 0, 0, loc)
	*nowPtr = tBeforeNearExpiry
	spot := 510.0
	// Price = $5.00 on 490P when spot = 510:
	// - With its true 64 DTE (2026-08-21), forward drift r*T shifts forward up -> lower |Delta| (~0.25).
	// - If wrongly evaluated with near leg's 1 DTE (2026-06-19), $5.00 for a 20-pt OTM 1-DTE put implies huge IV -> higher |Delta| (~0.33).
	mock.quotes["SPY"] = spot
	mock.chains["SPY|2026-06-19"] = []broker.OptionContract{
		{Symbol: nearPut, Underlying: "SPY", OptionType: "put", Strike: 505, ExpirationDate: "2026-06-19", Bid: 2.00, Ask: 2.10},
	}
	mock.chains["SPY|2026-08-21"] = []broker.OptionContract{
		{Symbol: farShortPut, Underlying: "SPY", OptionType: "put", Strike: 490, ExpirationDate: "2026-08-21", Bid: 4.95, Ask: 5.05},
	}

	tFar, _ := engine.TimeToExpirationYears("2026-08-21", tBeforeNearExpiry)
	tNear, _ := engine.TimeToExpirationYears("2026-06-19", tBeforeNearExpiry)
	farEnrichedTrue := engine.EnrichChainGreeksWithTime(mock.chains["SPY|2026-08-21"], spot, tFar, 0.045, true)
	farEnrichedWrong := engine.EnrichChainGreeksWithTime(mock.chains["SPY|2026-08-21"], spot, tNear, 0.045, true)
	trueDelta := math.Abs(farEnrichedTrue[0].Greeks.Delta)
	wrongDelta := math.Abs(farEnrichedWrong[0].Greeks.Delta)
	if !(trueDelta < wrongDelta-0.01) {
		t.Fatalf("test setup sanity: expected true 64-DTE put |delta| (%.4f) < wrong 1-DTE put |delta| (%.4f)", trueDelta, wrongDelta)
	}
	threshold := (trueDelta + wrongDelta) / 2.0

	stratDiag, err := st.CreateStrategy(store.StrategyRecord{
		Name:      "Diagonal Delta & Post-Near Exit",
		Structure: "calendar_spread",
		Spec: engine.StrategySpec{
			Symbols: []string{"SPY"},
			Exits: []engine.ExitRuleSpec{
				{Name: "ShortDelta", Trigger: engine.ExitTrigger{Type: "short_delta_gte", Value: threshold}, OrderType: "market"},
				{Name: "TP", Trigger: engine.ExitTrigger{Type: "profit_pct", Value: 0.50}, OrderType: "limit"},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	tgDiag, err := st.CreateTradeGroup(store.TradeGroupRecord{
		BrokerAccountID:   &accID,
		BrokerAccountName: accs[0].Name,
		StrategyID:        &stratDiag.ID,
		StrategyName:      stratDiag.Name,
		Symbol:            "SPY",
		Structure:         "calendar_spread",
		Expiration:        "2026-06-19", // near-leg expiration stored on tg.Expiration!
		Legs: []store.SignalLegRecord{
			{Action: "buy_to_open", OptionType: "put", Strike: 505, Expiration: "2026-06-19", ContractSymbol: nearPut, Quantity: 1},
			{Action: "sell_to_open", OptionType: "put", Strike: 490, Expiration: "2026-08-21", ContractSymbol: farShortPut, Quantity: 1},
		},
		OpenQuantity:      1,
		RemainingQuantity: 1,
		EntryCredit:       2.00,
		Status:            "open",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Must NOT trigger short_delta_gte because farShortCall uses its own 2026-08-21 tYears (trueDelta < threshold < wrongDelta)!
	dec, _, _, _ := exec.evaluateTradeGroupExit(ctx, &tgDiag, &stratDiag, mock, tBeforeNearExpiry, nil)
	if dec.Triggered {
		t.Fatalf("expected diagonal short leg to use its own 2026-08-21 tYears (delta %.4f < %.4f), but triggered: %+v", trueDelta, threshold, dec)
	}

	// Advance past near-leg expiration to Monday 2026-06-22 11:00 ET:
	// Near leg (2026-06-19) has expired, far leg (2026-08-21) drops to $0.50 mid (75% profit >= 50% TP).
	// SuperviseTradeGroup MUST NOT freeze on tg.Expiration="2026-06-19", and must close ONLY the active far leg!
	tAfterNearExpiry := time.Date(2026, 6, 22, 11, 0, 0, 0, loc)
	*nowPtr = tAfterNearExpiry
	delete(mock.chains, "SPY|2026-06-19")
	mock.chains["SPY|2026-08-21"] = []broker.OptionContract{
		{Symbol: farShortPut, Underlying: "SPY", OptionType: "put", Strike: 490, ExpirationDate: "2026-08-21", Bid: 0.48, Ask: 0.52},
	}
	mock.positions = []broker.Position{
		{Symbol: farShortPut, Quantity: -1},
	}

	res, stillOpen, err := exec.SuperviseTradeGroup(ctx, tgDiag.ID)
	if err != nil {
		t.Fatalf("SuperviseTradeGroup after near-leg expiry: %v", err)
	}
	if !stillOpen || res.ExitsTriggered != 1 {
		t.Fatalf("expected active far leg to trigger TP exit after near-leg expiry, got res=%+v stillOpen=%v", res, stillOpen)
	}
	orders, _ := st.ListTradeOrders(store.TradeOrderFilter{TradeGroupID: &tgDiag.ID})
	if len(orders) != 1 || len(orders[0].Legs) != 1 || orders[0].Legs[0].ContractSymbol != farShortPut {
		t.Fatalf("expected close order to target only the remaining active far leg (%s), got %+v", farShortPut, orders)
	}
}
