package scanner

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"lazyoption/internal/broker"
	"lazyoption/internal/engine"
	"lazyoption/internal/store"
)

func TestScanner_ChainCountsAndFineGrainedSkipReason(t *testing.T) {
	sc, st, _ := setupScannerTest(t)
	ctx := context.Background()
	loc := scannerNYLocation()
	sc.SetClock(func() time.Time { return time.Date(2026, 6, 16, 13, 30, 0, 0, loc) })

	exp := "2026-06-16"
	fb := &snapshotORBFakeBroker{
		scanFakeBroker: scanFakeBroker{
			expirations: map[string][]string{"SPY": {exp}},
			chains: map[string]map[string][]broker.OptionContract{
				"SPY": {
					exp: {
						// One-sided / zero-quoted contracts => chain_contracts=2, quoted_contracts=0.
						{Symbol: "SPY260616C00732000", Underlying: "SPY", OptionType: "call", Strike: 732, ExpirationDate: exp, Bid: 0, Ask: 0.25},
						{Symbol: "SPY260616C00742000", Underlying: "SPY", OptionType: "call", Strike: 742, ExpirationDate: exp, Bid: 0, Ask: 0},
					},
				},
			},
			balance: broker.Balance{TotalEquity: 100000, TotalCash: 100000, OptionBP: 100000},
		},
		snapshots: map[string]broker.UnderlyingSnapshot{
			"SPY": {Price: 730.0, SessionOpen: 729.0, PriorClose: 728.0, VWAP: 729.5},
		},
	}
	sc.SetBrokerFactory(func(_ broker.Credentials) (broker.Broker, string, error) {
		return fb, "sandbox", nil
	})
	if _, err := st.CreateBrokerAccount(store.BrokerAccountRecord{
		Name: "Alpaca Paper", Provider: "alpaca", Env: "sandbox", AccountID: "PK-DIAG2", Token: "sec",
	}); err != nil {
		t.Fatalf("CreateBrokerAccount: %v", err)
	}

	bcsSpec := engine.StrategySpec{
		Symbols: []string{"SPY"},
		Legs: []engine.LegSpec{
			{
				ID:       "short_call",
				Side:     "sell",
				Right:    "call",
				QtyRatio: 1,
				DTE:      engine.DTERange{Min: 0, Max: 0},
				Selector: engine.LegSelector{Mode: "delta", MinDelta: 0.15, MaxDelta: 0.25},
			},
			{
				ID:       "long_call",
				Side:     "buy",
				Right:    "call",
				QtyRatio: 1,
				DTE:      engine.DTERange{Min: 0, Max: 0},
				Selector: engine.LegSelector{Mode: "offset_from", AnchorLegID: "short_call", StrikeOffset: 10, MaxTolerance: 1},
			},
		},
		Entry: engine.EntrySpec{OrderType: "limit", ValuationMode: engine.ValuationMid, PriceConcession: 0.5},
	}
	if _, err := st.CreateStrategy(store.StrategyRecord{Name: "BCS Diag", Spec: bcsSpec}); err != nil {
		t.Fatalf("CreateStrategy: %v", err)
	}

	// 1. Chains fetched with 0 two-sided quotes: both counts must be explicitly serialized (including quoted_contracts:0)
	// and skip_reason must pinpoint the failing leg.
	out, err := sc.Scan(ctx, "manual", nil)
	if err != nil {
		t.Fatalf("Scan(unquoted): %v", err)
	}
	if !strings.Contains(out.Run.DiagnosticsJSON, `"chain_contracts":2`) ||
		!strings.Contains(out.Run.DiagnosticsJSON, `"quoted_contracts":0`) {
		t.Fatalf("expected explicit chain_contracts/quoted_contracts in JSON, got %s", out.Run.DiagnosticsJSON)
	}
	var diag ScanDiagnostics
	if err := json.Unmarshal([]byte(out.Run.DiagnosticsJSON), &diag); err != nil {
		t.Fatalf("unmarshal DiagnosticsJSON: %v", err)
	}
	if len(diag.Symbols) != 1 || diag.Symbols[0].ChainContracts == nil || *diag.Symbols[0].ChainContracts != 2 ||
		diag.Symbols[0].QuotedContracts == nil || *diag.Symbols[0].QuotedContracts != 0 ||
		diag.Symbols[0].SkipReason != "leg short_call: 0 matched (call delta 0.15-0.25)" {
		t.Fatalf("unexpected diagnostics: %+v", diag)
	}

	// 2. Pre-chain VWAP filter skip: chain counts must be omitted (nil).
	fb.snapshots["SPY"] = broker.UnderlyingSnapshot{Price: 728.0, SessionOpen: 729.0, PriorClose: 728.0, VWAP: 729.5}
	bcsSpec.Filters = []engine.FilterSpec{{Type: "trend", Indicator: "vwap", Relation: "above"}}
	st.UpdateStrategy(store.StrategyRecord{ID: 1, Name: "BCS Diag", Spec: bcsSpec})
	outPre, err := sc.Scan(ctx, "manual", nil)
	if err != nil {
		t.Fatalf("Scan(pre-filter): %v", err)
	}
	if strings.Contains(outPre.Run.DiagnosticsJSON, "chain_contracts") || strings.Contains(outPre.Run.DiagnosticsJSON, "quoted_contracts") {
		t.Fatalf("expected chain counts omitted on pre-chain skip, got %s", outPre.Run.DiagnosticsJSON)
	}
}
