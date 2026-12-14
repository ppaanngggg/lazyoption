package scanner

import (
	"context"
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"lazyoption/internal/broker"
	"lazyoption/internal/engine"
	"lazyoption/internal/store"
)

type snapshotORBFakeBroker struct {
	scanFakeBroker
	snapshots map[string]broker.UnderlyingSnapshot
	orbRanges map[string]broker.ORBRange
	orbCalls  atomic.Int32
}

var (
	_ broker.UnderlyingSnapshotProvider = (*snapshotORBFakeBroker)(nil)
	_ broker.ORBProvider                = (*snapshotORBFakeBroker)(nil)
)

func (f *snapshotORBFakeBroker) GetUnderlyingSnapshots(_ context.Context, symbols []string) (map[string]broker.UnderlyingSnapshot, error) {
	out := make(map[string]broker.UnderlyingSnapshot, len(symbols))
	for _, s := range symbols {
		if snap, ok := f.snapshots[s]; ok {
			out[s] = snap
		}
	}
	return out, nil
}

func (f *snapshotORBFakeBroker) GetORBRange(_ context.Context, symbol string, _ time.Time, _ int) (broker.ORBRange, error) {
	f.orbCalls.Add(1)
	if rng, ok := f.orbRanges[symbol]; ok {
		return rng, nil
	}
	return broker.ORBRange{Ready: false}, nil
}

func TestScanner_SnapshotGapVWAP_ORBProvider_AndDiagnosticsPersistence(t *testing.T) {
	sc, st, _ := setupScannerTest(t)
	ctx := context.Background()

	loc := scannerNYLocation()
	sc.SetClock(func() time.Time { return time.Date(2026, 6, 10, 10, 15, 0, 0, loc) })

	exp := "2026-06-26"
	fb := &snapshotORBFakeBroker{
		scanFakeBroker: scanFakeBroker{
			expirations: map[string][]string{"SPY": {exp}},
			chains: map[string]map[string][]broker.OptionContract{
				"SPY": {
					exp: {
						{Symbol: "SPY260626P00590000", Underlying: "SPY", OptionType: "put", Strike: 590, ExpirationDate: exp, Bid: 2.10, Ask: 2.30, OpenInterest: 1000},
					},
				},
			},
			balance: broker.Balance{TotalEquity: 100000, TotalCash: 100000, OptionBP: 100000},
		},
		snapshots: map[string]broker.UnderlyingSnapshot{
			"SPY": {Price: 604.0, SessionOpen: 601.0, PriorClose: 600.0, VWAP: 602.5},
		},
		orbRanges: map[string]broker.ORBRange{
			"SPY": {High: 605.0, Low: 599.5, Ready: true},
		},
	}

	sc.SetBrokerFactory(func(_ broker.Credentials) (broker.Broker, string, error) {
		return fb, "sandbox", nil
	})
	if _, err := st.CreateBrokerAccount(store.BrokerAccountRecord{
		Name: "Alpaca Paper", Provider: "alpaca", Env: "sandbox", AccountID: "PK-DIAG", Token: "sec", IsDefault: true,
	}); err != nil {
		t.Fatalf("CreateBrokerAccount: %v", err)
	}

	spec, _ := engine.BuildPreset("csp", engine.PresetOptions{Symbols: []string{"SPY"}, MinDTE: 5, MaxDTE: 45, MinDelta: 0.05, MaxDelta: 0.45})
	spec.Constraints.MinAnnualReturn = 0.01
	spec.Legs[0].Liquidity.MaxSpreadPct = 0.30
	spec.Filters = []engine.FilterSpec{
		{Type: "gap", Min: -0.01, Max: 0.01, HasMin: true, HasMax: true},
		{Type: "trend", Indicator: "vwap", Relation: "above"},
		{Type: "orb", WindowMin: 30, Mode: "breakout_up"},
	}
	if _, err := st.CreateStrategy(store.StrategyRecord{Name: "Snapshot Filters", Enabled: true, Spec: spec}); err != nil {
		t.Fatalf("CreateStrategy: %v", err)
	}

	// 1. Spot 604.0 <= ORB high 605.0 -> blocked by ORB, diagnostics_json records exact skip_reason & metrics.
	outBlocked, err := sc.Scan(ctx, "manual", nil)
	if err != nil {
		t.Fatalf("Scan(blocked): %v", err)
	}
	if outBlocked.Run.SignalCount != 0 || fb.orbCalls.Load() != 1 {
		t.Fatalf("expected 0 signals and 1 ORB call, got signals=%d orbCalls=%d", outBlocked.Run.SignalCount, fb.orbCalls.Load())
	}
	var diag ScanDiagnostics
	if err := json.Unmarshal([]byte(outBlocked.Run.DiagnosticsJSON), &diag); err != nil {
		t.Fatalf("unmarshal DiagnosticsJSON (%q): %v", outBlocked.Run.DiagnosticsJSON, err)
	}
	if len(diag.Symbols) != 1 || diag.Symbols[0].VWAP != 602.5 || diag.Symbols[0].PriorClose != 600.0 ||
		diag.Symbols[0].ORBHigh != 605.0 || !strings.Contains(diag.Symbols[0].SkipReason, "ORB high") {
		t.Fatalf("unexpected blocked diagnostics: %+v", diag)
	}

	// 2. Spot breaks above ORB high to 606.0 -> passes gap + vwap + orb without needing IntradayBarProvider!
	fb.snapshots["SPY"] = broker.UnderlyingSnapshot{Price: 606.0, SessionOpen: 601.0, PriorClose: 600.0, VWAP: 602.5}
	outPass, err := sc.Scan(ctx, "manual", nil)
	if err != nil {
		t.Fatalf("Scan(pass): %v", err)
	}
	if outPass.Run.SignalCount == 0 {
		t.Fatalf("expected >=1 signal when spot > ORB high, diagnostics=%s", outPass.Run.DiagnosticsJSON)
	}
}
