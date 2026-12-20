package executor

import (
	"context"
	"encoding/json"
	"math"
	"sync/atomic"
	"testing"
	"time"

	"lazyoption/internal/broker"
	"lazyoption/internal/store"
)

func TestReconcileExpiredTradeGroups_ExternalAutoLiquidationFIFO(t *testing.T) {
	ctx := context.Background()
	st, exec, _, nowPtr := setupSupervisorTest(t, false)
	loc := time.FixedZone("EST", -5*3600)

	sb := &settlementSpotMockBroker{
		supervisorMockBroker: *newSupervisorMockBroker(false),
		snapshots:            make(map[string]broker.UnderlyingSnapshot),
		bars:                 make(map[string][]broker.UnderlyingBar),
	}
	exec.SetBrokerFactory(func(_ broker.Credentials) (broker.Broker, string, error) {
		return sb, "sandbox", nil
	})

	accs, _ := st.ListBrokerAccounts()
	accID := accs[0].ID

	// Simulate 2026-12-18: #2 BPS (724P/719P @ 0.14) and #3 IC (724P/719P + 729C/734C @ 0.19)
	// share SPY261218P00724000. Alpaca auto-liquidated shorts at 15:45:11 ET via external UUID-tagged orders.
	openBPS, _ := st.CreateTradeOrder(store.TradeOrderRecord{
		BrokerAccountID: &accID, BrokerOrderID: "OPEN-BPS", ClientTag: "lo-open-bps",
		Symbol: "SPY", Structure: "bull_put_spread", Expiration: "2026-12-18",
		Quantity: 1, FilledQuantity: 1, AvgFillPrice: 0.14, Status: "filled", OrderIntent: "open",
	})
	openIC, _ := st.CreateTradeOrder(store.TradeOrderRecord{
		BrokerAccountID: &accID, BrokerOrderID: "OPEN-IC", ClientTag: "lo-open-ic",
		Symbol: "SPY", Structure: "iron_condor", Expiration: "2026-12-18",
		Quantity: 1, FilledQuantity: 1, AvgFillPrice: 0.19, Status: "filled", OrderIntent: "open",
	})
	tgBPS, _ := st.CreateTradeGroup(store.TradeGroupRecord{
		BrokerAccountID: &accID, OpenOrderID: &openBPS.ID,
		Symbol: "SPY", Structure: "bull_put_spread", Expiration: "2026-12-18",
		OpenQuantity: 1, RemainingQuantity: 1, EntryCredit: 0.14, Collateral: 485.75, Status: "open",
		OpenedAt: "2026-12-18T19:30:10Z",
		Legs: []store.SignalLegRecord{
			{Action: "sell", OptionType: "put", ContractSymbol: "SPY261218P00724000", Strike: 724, Expiration: "2026-12-18", Quantity: 1},
			{Action: "buy", OptionType: "put", ContractSymbol: "SPY261218P00719000", Strike: 719, Expiration: "2026-12-18", Quantity: 1},
		},
	})
	tgIC, _ := st.CreateTradeGroup(store.TradeGroupRecord{
		BrokerAccountID: &accID, OpenOrderID: &openIC.ID,
		Symbol: "SPY", Structure: "iron_condor", Expiration: "2026-12-18",
		OpenQuantity: 1, RemainingQuantity: 1, EntryCredit: 0.19, Collateral: 472.50, Status: "open",
		OpenedAt: "2026-12-18T19:35:14Z",
		Legs: []store.SignalLegRecord{
			{Action: "sell", OptionType: "put", ContractSymbol: "SPY261218P00724000", Strike: 724, Expiration: "2026-12-18", Quantity: 1},
			{Action: "buy", OptionType: "put", ContractSymbol: "SPY261218P00719000", Strike: 719, Expiration: "2026-12-18", Quantity: 1},
			{Action: "sell", OptionType: "call", ContractSymbol: "SPY261218C00729000", Strike: 729, Expiration: "2026-12-18", Quantity: 1},
			{Action: "buy", OptionType: "call", ContractSymbol: "SPY261218C00734000", Strike: 734, Expiration: "2026-12-18", Quantity: 1},
		},
	})

	// Opening orders (must NOT be misclassified as external).
	sb.orders["OPEN-BPS"] = broker.BrokerOrder{ID: "OPEN-BPS", Tag: "lo-open-bps", Status: "filled", ExecQuantity: 1, AvgFillPrice: 0.14}
	sb.orders["OPEN-IC"] = broker.BrokerOrder{ID: "OPEN-IC", Tag: "lo-open-ic", Status: "filled", ExecQuantity: 1, AvgFillPrice: 0.19}
	// External combined 15:45 buy-to-close orders.
	sb.orders["EXT-PUT"] = broker.BrokerOrder{
		ID: "EXT-PUT", Tag: "432578c6-a30b-4b6a-a853-c7fb700d3395",
		Class: "simple", Symbol: "SPY261218P00724000", OptionSymbol: "SPY261218P00724000",
		Side: "buy", Status: "filled", ExecQuantity: 2, AvgFillPrice: 0.07,
		FilledAt: "2026-12-18T20:45:11Z",
	}
	sb.orders["EXT-CALL"] = broker.BrokerOrder{
		ID: "EXT-CALL", Tag: "822a8f4e-01a8-4bac-9ea6-18b561a02fb5",
		Class: "simple", Symbol: "SPY261218C00729000", OptionSymbol: "SPY261218C00729000",
		Side: "buy", Status: "filled", ExecQuantity: 1, AvgFillPrice: 0.05,
		FilledAt: "2026-12-18T20:45:11Z",
	}
	//SPY closes OTM at 726.00 (even if SPY had dipped below 724 after 15:45, the externally closed shorts settle at 0.07/0.05!).
	sb.snapshots["SPY"] = broker.UnderlyingSnapshot{Price: 726.00, SessionClose: 726.00}

	*nowPtr = time.Date(2026, 12, 18, 16, 1, 13, 0, loc)
	if _, err := exec.SettleExpiredPositions(ctx); err != nil {
		t.Fatalf("SettleExpiredPositions: %v", err)
	}

	gotBPS, _ := st.GetTradeGroup(tgBPS.ID)
	if gotBPS.Status != "expired" || math.Abs(gotBPS.RealizedPL-7.0) > 1e-6 {
		t.Fatalf("BPS RealizedPL = %.2f (status=%s), want +7.00 (expired); snap=%s", gotBPS.RealizedPL, gotBPS.Status, gotBPS.ExitSnapshotJSON)
	}
	gotIC, _ := st.GetTradeGroup(tgIC.ID)
	if gotIC.Status != "expired" || math.Abs(gotIC.RealizedPL-7.0) > 1e-6 {
		t.Fatalf("IC RealizedPL = %.2f (status=%s), want +7.00 (expired); snap=%s", gotIC.RealizedPL, gotIC.Status, gotIC.ExitSnapshotJSON)
	}

	// Verify exit_snapshot_json records attributed external fills.
	var snapIC map[string]any
	if err := json.Unmarshal([]byte(gotIC.ExitSnapshotJSON), &snapIC); err != nil {
		t.Fatalf("invalid IC exit_snapshot_json: %v (%s)", err, gotIC.ExitSnapshotJSON)
	}
	extRaw, ok := snapIC["external_fills"].([]any)
	if !ok || len(extRaw) != 2 {
		t.Fatalf("expected 2 external_fills recorded on IC, got %+v", snapIC["external_fills"])
	}
}

func TestReconcileExpiredTradeGroups_ExternalPartialCloseFIFODistinctPrices(t *testing.T) {
	ctx := context.Background()
	st, exec, _, nowPtr := setupSupervisorTest(t, false)
	loc := time.FixedZone("EST", -5*3600)

	sb := &settlementSpotMockBroker{
		supervisorMockBroker: *newSupervisorMockBroker(false),
		snapshots:            make(map[string]broker.UnderlyingSnapshot),
	}
	exec.SetBrokerFactory(func(_ broker.Credentials) (broker.Broker, string, error) {
		return sb, "sandbox", nil
	})
	accs, _ := st.ListBrokerAccounts()
	accID := accs[0].ID

	// Two CSPs sharing SPY 724P opened 5 minutes apart; only 1 contract closed externally @ 0.10.
	// FIFO: earlier CSP absorbs the external close (RealizedPL = 0.20 - 0.10 = +$10, NOT assigned even though SPY closes ITM at 723!).
	// Later CSP remains unclosed and gets assigned at 723 (RealizedPL = 0.20 - 1.00 = -$80, status=assigned).
	tgEarly, _ := st.CreateTradeGroup(store.TradeGroupRecord{
		BrokerAccountID: &accID, Symbol: "SPY", Structure: "csp", Expiration: "2026-12-18",
		OpenQuantity: 1, RemainingQuantity: 1, EntryCredit: 0.20, Collateral: 72400, Status: "open",
		OpenedAt: "2026-12-18T19:30:00Z",
		Legs:     []store.SignalLegRecord{{Action: "sell", OptionType: "put", ContractSymbol: "SPY261218P00724000", Strike: 724, Expiration: "2026-12-18", Quantity: 1}},
	})
	tgLate, _ := st.CreateTradeGroup(store.TradeGroupRecord{
		BrokerAccountID: &accID, Symbol: "SPY", Structure: "csp", Expiration: "2026-12-18",
		OpenQuantity: 1, RemainingQuantity: 1, EntryCredit: 0.20, Collateral: 72400, Status: "open",
		OpenedAt: "2026-12-18T19:35:00Z",
		Legs:     []store.SignalLegRecord{{Action: "sell", OptionType: "put", ContractSymbol: "SPY261218P00724000", Strike: 724, Expiration: "2026-12-18", Quantity: 1}},
	})
	sb.orders["EXT-1"] = broker.BrokerOrder{
		ID: "EXT-1", Tag: "uuid-ext-1", Class: "simple",
		Symbol: "SPY261218P00724000", OptionSymbol: "SPY261218P00724000",
		Side: "buy", Status: "filled", ExecQuantity: 1, AvgFillPrice: 0.10,
		FilledAt: "2026-12-18T20:45:00Z",
	}
	sb.snapshots["SPY"] = broker.UnderlyingSnapshot{Price: 723.00, SessionClose: 723.00}

	*nowPtr = time.Date(2026, 12, 18, 16, 1, 0, 0, loc)
	if _, err := exec.SettleExpiredPositions(ctx); err != nil {
		t.Fatalf("SettleExpiredPositions: %v", err)
	}

	gotEarly, _ := st.GetTradeGroup(tgEarly.ID)
	if gotEarly.Status != "closed" || gotEarly.CloseReason != "external_close" || math.Abs(gotEarly.RealizedPL-10.0) > 1e-6 {
		t.Fatalf("earlier CSP should be closed/external_close (+10), got status=%s reason=%s pl=%.2f", gotEarly.Status, gotEarly.CloseReason, gotEarly.RealizedPL)
	}
	gotLate, _ := st.GetTradeGroup(tgLate.ID)
	if gotLate.Status != "assigned" || math.Abs(gotLate.RealizedPL-(-80.0)) > 1e-6 {
		t.Fatalf("later CSP should be assigned (-80), got status=%s reason=%s pl=%.2f", gotLate.Status, gotLate.CloseReason, gotLate.RealizedPL)
	}
}

func TestComputeTradeGroupCloseCostAt_SameExpCreditFlooredAtZero(t *testing.T) {
	now := time.Date(2026, 12, 18, 20, 50, 0, 0, time.UTC)

	// Same-expiration credit spread where stale/inverted long wing produces raw closeMid = -0.04.
	creditSpread := store.TradeGroupRecord{
		Symbol: "SPY", Structure: "bull_put_spread", Expiration: "2026-12-18",
		EntryCredit: 0.14,
		Legs: []store.SignalLegRecord{
			{Action: "sell", OptionType: "put", ContractSymbol: "SPY261218P00724000", Strike: 724, Expiration: "2026-12-18", Quantity: 1},
			{Action: "buy", OptionType: "put", ContractSymbol: "SPY261218P00719000", Strike: 719, Expiration: "2026-12-18", Quantity: 1},
		},
	}
	chain := []broker.OptionContract{
		{Symbol: "SPY261218P00724000", Bid: 0.00, Ask: 0.02}, // buyMid = 0.01, buyNatural = 0.02
		{Symbol: "SPY261218P00719000", Bid: 0.04, Ask: 0.06}, // sellMid = 0.05, sellNatural = 0.04
	}
	mid, nat, ok := computeTradeGroupCloseCostAt(creditSpread, chain, now)
	if !ok {
		t.Fatal("expected ok=true")
	}
	if mid != 0 || nat != 0 {
		t.Fatalf("same-expiration credit spread close cost must floor at 0, got mid=%.4f nat=%.4f", mid, nat)
	}

	// Debit spread must NOT be floored at 0 (negative close cost represents positive value received on close).
	debitSpread := store.TradeGroupRecord{
		Symbol: "SPY", Structure: "bull_call_spread", Expiration: "2026-12-18",
		EntryCredit: -1.00,
		Legs: []store.SignalLegRecord{
			{Action: "buy", OptionType: "call", ContractSymbol: "SPY261218C00720000", Strike: 720, Expiration: "2026-12-18", Quantity: 1},
			{Action: "sell", OptionType: "call", ContractSymbol: "SPY261218C00725000", Strike: 725, Expiration: "2026-12-18", Quantity: 1},
		},
	}
	dChain := []broker.OptionContract{
		{Symbol: "SPY261218C00720000", Bid: 4.00, Ask: 4.20},
		{Symbol: "SPY261218C00725000", Bid: 0.10, Ask: 0.20},
	}
	dMid, _, dOk := computeTradeGroupCloseCostAt(debitSpread, dChain, now)
	if !dOk || dMid >= 0 {
		t.Fatalf("debit spread close cost must remain negative (credit received), got mid=%.4f ok=%v", dMid, dOk)
	}

	// Multi-expiration calendar credit spread must NOT be floored at 0.
	calendar := store.TradeGroupRecord{
		Symbol: "SPY", Structure: "calendar_spread", Expiration: "2026-12-24",
		EntryCredit: 0.50,
		Legs: []store.SignalLegRecord{
			{Action: "sell", OptionType: "call", ContractSymbol: "SPY261218C00730000", Strike: 730, Expiration: "2026-12-18", Quantity: 1},
			{Action: "buy", OptionType: "call", ContractSymbol: "SPY261224C00730000", Strike: 730, Expiration: "2026-12-24", Quantity: 1},
		},
	}
	cChain := []broker.OptionContract{
		{Symbol: "SPY261218C00730000", Bid: 0.00, Ask: 0.02},
		{Symbol: "SPY261224C00730000", Bid: 1.50, Ask: 1.60},
	}
	cMid, _, cOk := computeTradeGroupCloseCostAt(calendar, cChain, now)
	if !cOk || cMid >= 0 {
		t.Fatalf("calendar spread close cost must remain negative, got mid=%.4f ok=%v", cMid, cOk)
	}
}

func TestIndexSettlement_DelaysForOfficialCloseAndSkipsDrift(t *testing.T) {
	ctx := context.Background()
	st, exec, _, nowPtr := setupSupervisorTest(t, false)
	loc := time.FixedZone("EST", -5*3600)

	sb := &settlementSpotMockBroker{
		supervisorMockBroker: *newSupervisorMockBroker(false),
		snapshots:            make(map[string]broker.UnderlyingSnapshot),
	}
	exec.SetBrokerFactory(func(_ broker.Credentials) (broker.Broker, string, error) {
		return sb, "sandbox", nil
	})
	var officialReady atomic.Bool
	exec.SetIndexCloseLookup(func(_ context.Context, symbol, expDate string) (float64, bool, error) {
		if officialReady.Load() && symbol == "XSP" && expDate == "2026-12-18" {
			return 730.133, true, nil
		}
		return 0, false, nil
	})

	accs, _ := st.ListBrokerAccounts()
	accID := accs[0].ID
	tgXSP, _ := st.CreateTradeGroup(store.TradeGroupRecord{
		BrokerAccountID: &accID, Symbol: "XSP", Structure: "iron_butterfly", Expiration: "2026-12-18",
		OpenQuantity: 1, RemainingQuantity: 1, EntryCredit: 1.63, Collateral: 838.75, Status: "open",
		OpenedAt: "2026-12-18T18:45:04Z",
		Legs: []store.SignalLegRecord{
			{Action: "sell", OptionType: "put", ContractSymbol: "XSP261218P00730000", Strike: 730, Expiration: "2026-12-18", Quantity: 1},
			{Action: "buy", OptionType: "put", ContractSymbol: "XSP261218P00720000", Strike: 720, Expiration: "2026-12-18", Quantity: 1},
			{Action: "sell", OptionType: "call", ContractSymbol: "XSP261218C00730000", Strike: 730, Expiration: "2026-12-18", Quantity: 1},
			{Action: "buy", OptionType: "call", ContractSymbol: "XSP261218C00740000", Strike: 740, Expiration: "2026-12-18", Quantity: 1},
		},
	})
	sb.snapshots["XSP"] = broker.UnderlyingSnapshot{Price: 730.145} // noisy synthetic spot

	// 1. At 16:01 ET: MUST NOT settle XSP yet.
	*nowPtr = time.Date(2026, 12, 18, 16, 1, 13, 0, loc)
	if n, err := exec.SettleExpiredPositions(ctx); err != nil || n != 0 {
		t.Fatalf("at 16:01 ET XSP must remain open, got n=%d err=%v", n, err)
	}

	// 2. At 16:25 ET while official SP500 close is not published yet: MUST defer (keep open).
	*nowPtr = time.Date(2026, 12, 18, 16, 25, 0, 0, loc)
	if n, err := exec.SettleExpiredPositions(ctx); err != nil || n != 0 {
		t.Fatalf("at 16:25 ET without official close XSP must defer, got n=%d err=%v", n, err)
	}

	// 3. Overnight after OCC clears XSP positions: ReconcileAccount must NOT flag false drift for expired cash-settled index waiting for official close.
	sb.positions = nil
	recon, err := exec.ReconcileAccount(ctx, accID)
	if err != nil || recon.DriftCount != 0 {
		t.Fatalf("expected 0 drift while expired XSP awaits official close, got %+v err=%v", recon, err)
	}

	// 4. Official close becomes available: settles cleanly at 730.133 -> intrinsic 0.133 -> PL = 163 - 13.30 = +149.70.
	officialReady.Store(true)
	*nowPtr = time.Date(2026, 12, 18, 16, 40, 0, 0, loc) // past 10m retry backoff
	if n, err := exec.SettleExpiredPositions(ctx); err != nil || n != 1 {
		t.Fatalf("expected XSP settled once official close ready, got n=%d err=%v", n, err)
	}
	gotXSP, _ := st.GetTradeGroup(tgXSP.ID)
	if gotXSP.Status != "expired" || math.Abs(gotXSP.RealizedPL-149.70) > 1e-6 {
		t.Fatalf("XSP RealizedPL = %.2f (status=%s), want +149.70 (expired); snap=%s", gotXSP.RealizedPL, gotXSP.Status, gotXSP.ExitSnapshotJSON)
	}
}

func TestIndexSettlement_FullyExternalClosedDoesNotWaitForOfficialClose(t *testing.T) {
	ctx := context.Background()
	st, exec, _, nowPtr := setupSupervisorTest(t, false)
	loc := time.FixedZone("EST", -5*3600)

	sb := &settlementSpotMockBroker{
		supervisorMockBroker: *newSupervisorMockBroker(false),
		snapshots:            make(map[string]broker.UnderlyingSnapshot),
	}
	exec.SetBrokerFactory(func(_ broker.Credentials) (broker.Broker, string, error) {
		return sb, "sandbox", nil
	})
	var lookupCalls atomic.Int32
	exec.SetIndexCloseLookup(func(_ context.Context, _ string, _ string) (float64, bool, error) {
		lookupCalls.Add(1)
		return 0, false, nil // official SP500 close not published yet
	})

	accs, _ := st.ListBrokerAccounts()
	accID := accs[0].ID
	tgEarly, _ := st.CreateTradeGroup(store.TradeGroupRecord{
		BrokerAccountID: &accID, Symbol: "XSP", Structure: "csp", Expiration: "2026-12-18",
		OpenQuantity: 1, RemainingQuantity: 1, EntryCredit: 0.30, Collateral: 72400, Status: "open",
		OpenedAt: "2026-12-18T18:30:00Z",
		Legs:     []store.SignalLegRecord{{Action: "sell", OptionType: "put", ContractSymbol: "XSP261218P00724000", Strike: 724, Expiration: "2026-12-18", Quantity: 1}},
	})
	tgLate, _ := st.CreateTradeGroup(store.TradeGroupRecord{
		BrokerAccountID: &accID, Symbol: "XSP", Structure: "csp", Expiration: "2026-12-18",
		OpenQuantity: 1, RemainingQuantity: 1, EntryCredit: 0.30, Collateral: 72400, Status: "open",
		OpenedAt: "2026-12-18T18:35:00Z",
		Legs:     []store.SignalLegRecord{{Action: "sell", OptionType: "put", ContractSymbol: "XSP261218P00724000", Strike: 724, Expiration: "2026-12-18", Quantity: 1}},
	})
	// External order closes 1 contract at 15:45:11 ET @ 0.12 (FIFO -> absorbs tgEarly only).
	sb.orders["EXT-XSP-1"] = broker.BrokerOrder{
		ID: "EXT-XSP-1", Tag: "uuid-ext-xsp-1", Class: "simple",
		Symbol: "XSP261218P00724000", OptionSymbol: "XSP261218P00724000",
		Side: "buy", Status: "filled", ExecQuantity: 1, AvgFillPrice: 0.12,
		FilledAt: "2026-12-18T20:45:11Z",
	}

	*nowPtr = time.Date(2026, 12, 18, 16, 25, 0, 0, loc)
	n, err := exec.SettleExpiredPositions(ctx)
	if err != nil {
		t.Fatalf("SettleExpiredPositions: %v", err)
	}
	if n != 1 {
		t.Fatalf("expected exactly 1 group (tgEarly) settled immediately, got n=%d", n)
	}

	gotEarly, _ := st.GetTradeGroup(tgEarly.ID)
	if gotEarly.Status != "closed" || gotEarly.CloseReason != "external_close" || math.Abs(gotEarly.RealizedPL-18.0) > 1e-6 {
		t.Fatalf("tgEarly should be closed/external_close (+18.00), got status=%s reason=%s pl=%.2f", gotEarly.Status, gotEarly.CloseReason, gotEarly.RealizedPL)
	}
	if gotEarly.ClosedAt == nil || *gotEarly.ClosedAt != "2026-12-18T20:45:11Z" {
		t.Fatalf("tgEarly ClosedAt = %v, want 2026-12-18T20:45:11Z", gotEarly.ClosedAt)
	}
	var snapEarly map[string]any
	if err := json.Unmarshal([]byte(gotEarly.ExitSnapshotJSON), &snapEarly); err != nil {
		t.Fatalf("invalid ExitSnapshotJSON: %v (%s)", err, gotEarly.ExitSnapshotJSON)
	}
	if _, hasSpotSource := snapEarly["spot_source"]; hasSpotSource {
		t.Fatalf("fully externally closed group must not record spot_source, got %s", gotEarly.ExitSnapshotJSON)
	}

	gotLate, _ := st.GetTradeGroup(tgLate.ID)
	if gotLate.Status != "open" || gotLate.RemainingQuantity != 1 {
		t.Fatalf("tgLate must remain open awaiting official close, got status=%s rem=%d", gotLate.Status, gotLate.RemainingQuantity)
	}
	if lookupCalls.Load() != 1 {
		t.Fatalf("expected official close lookup called once for tgLate, got %d", lookupCalls.Load())
	}
}

func TestReconcileExpiredTradeGroups_LocalCloseOlderThanRecentWindowNotExternal(t *testing.T) {
	ctx := context.Background()
	st, exec, _, nowPtr := setupSupervisorTest(t, false)
	loc := time.FixedZone("EST", -5*3600)

	sb := &settlementSpotMockBroker{
		supervisorMockBroker: *newSupervisorMockBroker(false),
		snapshots:            make(map[string]broker.UnderlyingSnapshot),
	}
	exec.SetBrokerFactory(func(_ broker.Credentials) (broker.Broker, string, error) {
		return sb, "sandbox", nil
	})
	accs, _ := st.ListBrokerAccounts()
	accID := accs[0].ID

	// 1. An already-closed TradeGroup #A that previously closed the same OCC contract SPY261218P00724000 locally.
	openA, _ := st.CreateTradeOrder(store.TradeOrderRecord{
		BrokerAccountID: &accID, BrokerOrderID: "OPEN-A", ClientTag: "lo-open-a",
		Symbol: "SPY", Structure: "csp", Expiration: "2026-12-18",
		Quantity: 1, FilledQuantity: 1, AvgFillPrice: 0.25, Status: "filled", OrderIntent: "open",
	})
	tgA, _ := st.CreateTradeGroup(store.TradeGroupRecord{
		BrokerAccountID: &accID, OpenOrderID: &openA.ID,
		Symbol: "SPY", Structure: "csp", Expiration: "2026-12-18",
		OpenQuantity: 1, RemainingQuantity: 0, EntryCredit: 0.25, Collateral: 0, RealizedPL: 15.0, Status: "closed",
		OpenedAt: "2026-12-18T14:30:00Z",
		Legs:     []store.SignalLegRecord{{Action: "sell", OptionType: "put", ContractSymbol: "SPY261218P00724000", Strike: 724, Expiration: "2026-12-18", Quantity: 1}},
	})
	_, _ = st.CreateTradeOrder(store.TradeOrderRecord{
		BrokerAccountID: &accID, TradeGroupID: &tgA.ID, BrokerOrderID: "CLOSE-A", ClientTag: "lo-close-a",
		Symbol: "SPY", Structure: "csp", Expiration: "2026-12-18",
		Quantity: 1, FilledQuantity: 1, AvgFillPrice: 0.10, Status: "filled", OrderIntent: "close",
	})

	// 2. An open TradeGroup #B (2 lots) on the same contract, partially closed (1 lot) locally @ 0.15.
	openB, _ := st.CreateTradeOrder(store.TradeOrderRecord{
		BrokerAccountID: &accID, BrokerOrderID: "OPEN-B", ClientTag: "lo-open-b",
		Symbol: "SPY", Structure: "csp", Expiration: "2026-12-18",
		Quantity: 2, FilledQuantity: 2, AvgFillPrice: 0.30, Status: "filled", OrderIntent: "open",
	})
	tgB, _ := st.CreateTradeGroup(store.TradeGroupRecord{
		BrokerAccountID: &accID, OpenOrderID: &openB.ID,
		Symbol: "SPY", Structure: "csp", Expiration: "2026-12-18",
		OpenQuantity: 2, RemainingQuantity: 1, EntryCredit: 0.30, Collateral: 72400, RealizedPL: 15.0, Status: "open",
		OpenedAt: "2026-12-18T15:00:00Z",
		Legs:     []store.SignalLegRecord{{Action: "sell", OptionType: "put", ContractSymbol: "SPY261218P00724000", Strike: 724, Expiration: "2026-12-18", Quantity: 1}},
	})
	_, _ = st.CreateTradeOrder(store.TradeOrderRecord{
		BrokerAccountID: &accID, TradeGroupID: &tgB.ID, BrokerOrderID: "CLOSE-B-PARTIAL", ClientTag: "lo-close-b-partial",
		Symbol: "SPY", Structure: "csp", Expiration: "2026-12-18",
		Quantity: 1, FilledQuantity: 1, AvgFillPrice: 0.15, Status: "filled", OrderIntent: "close",
	})

	// Push CLOSE-A and CLOSE-B-PARTIAL past the recentFilled (Limit: 50) window with 55 unrelated filled orders.
	for i := 0; i < 55; i++ {
		_, _ = st.CreateTradeOrder(store.TradeOrderRecord{
			BrokerAccountID: &accID, BrokerOrderID: "OTHER-" + string(rune('A'+(i%26))), ClientTag: "lo-other",
			Symbol: "QQQ", Structure: "csp", Expiration: "2026-12-18",
			Quantity: 1, FilledQuantity: 1, AvgFillPrice: 0.50, Status: "filled", OrderIntent: "open",
		})
	}

	// Broker still returns both old local close orders (matched by BrokerOrderID for CLOSE-A and by ClientTag for CLOSE-B-PARTIAL).
	sb.orders["CLOSE-A"] = broker.BrokerOrder{
		ID: "CLOSE-A", Tag: "other-tag-ignored", Class: "simple",
		Symbol: "SPY261218P00724000", OptionSymbol: "SPY261218P00724000",
		Side: "buy", Status: "filled", ExecQuantity: 1, AvgFillPrice: 0.10,
		FilledAt: "2026-12-18T16:00:00Z",
	}
	sb.orders["OTHER-ID-FOR-B"] = broker.BrokerOrder{
		ID: "OTHER-ID-FOR-B", Tag: "lo-close-b-partial", Class: "simple",
		Symbol: "SPY261218P00724000", OptionSymbol: "SPY261218P00724000",
		Side: "buy", Status: "filled", ExecQuantity: 1, AvgFillPrice: 0.15,
		FilledAt: "2026-12-18T17:00:00Z",
	}
	// SPY closes ITM at 723.00 -> remaining 1 lot settles at intrinsic 1.00 -> delta PL = (0.30 - 1.00)*100 = -70.00 -> total -55.00, status=assigned.
	sb.snapshots["SPY"] = broker.UnderlyingSnapshot{Price: 723.00, SessionClose: 723.00}

	*nowPtr = time.Date(2026, 12, 18, 16, 5, 0, 0, loc)
	if _, err := exec.SettleExpiredPositions(ctx); err != nil {
		t.Fatalf("SettleExpiredPositions: %v", err)
	}

	gotB, _ := st.GetTradeGroup(tgB.ID)
	if gotB.Status != "assigned" || gotB.CloseReason != "assigned" || math.Abs(gotB.RealizedPL-(-55.0)) > 1e-6 {
		t.Fatalf("tgB should settle remaining lot at intrinsic (-55.00, assigned), not reuse old local closes; got status=%s reason=%s pl=%.2f snap=%s",
			gotB.Status, gotB.CloseReason, gotB.RealizedPL, gotB.ExitSnapshotJSON)
	}
}
