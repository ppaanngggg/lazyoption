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
			Entry:            engine.EntrySpec{OrderType: "limit", PricingMode: engine.PricingMid},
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
	if err := syncTradeGroupOnFill(st, ord, "open", "filled", 1, 1.50, "2026-06-10T14:00:00Z", 0); err != nil {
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
