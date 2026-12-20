package scanner

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"lazyoption/internal/broker"
	"lazyoption/internal/engine"
	"lazyoption/internal/marketclock"
	"lazyoption/internal/store"
)

func TestScanner_EventBlackoutSkipReasonDiagnostics(t *testing.T) {
	sc, st, _ := setupScannerTest(t)
	ctx := context.Background()
	loc := scannerNYLocation()
	// 2026-06-16 (day before FOMC on 2026-06-17 14:00 ET).
	sc.SetClock(func() time.Time { return time.Date(2026, 6, 16, 10, 30, 0, 0, loc) })

	expSafe := "2026-06-16" // No FOMC overlap, but quote is wide/low-credit so it won't match leg/entry rules.
	expFOMC := "2026-06-26" // Matches leg/entry rules, overlaps 2026-06-17 FOMC release.
	fb := &scanFakeBroker{
		quotes:      map[string]float64{"SPY": 600.0},
		expirations: map[string][]string{"SPY": {expSafe, expFOMC}},
		chains: map[string]map[string][]broker.OptionContract{
			"SPY": {
				expSafe: {
					{Symbol: "SPY260616P00500000", Underlying: "SPY", OptionType: "put", Strike: 500, ExpirationDate: expSafe, Bid: 0.01, Ask: 0.02, OpenInterest: 1000},
				},
				expFOMC: {
					{Symbol: "SPY260626P00590000", Underlying: "SPY", OptionType: "put", Strike: 590, ExpirationDate: expFOMC, Bid: 2.10, Ask: 2.30, OpenInterest: 1000},
				},
			},
		},
		balance: broker.Balance{TotalEquity: 100000, TotalCash: 100000, OptionBP: 100000},
	}
	sc.SetBrokerFactory(func(_ broker.Credentials) (broker.Broker, string, error) {
		return fb, "sandbox", nil
	})
	if _, err := st.CreateBrokerAccount(store.BrokerAccountRecord{
		Name: "Alpaca Paper", Provider: "alpaca", Env: "sandbox", AccountID: "PK-EV", Token: "sec",
	}); err != nil {
		t.Fatalf("CreateBrokerAccount: %v", err)
	}

	spec, err := engine.BuildPreset("csp", engine.PresetOptions{Symbols: []string{"SPY"}, MinDTE: 0, MaxDTE: 15, MinDelta: 0.05, MaxDelta: 0.45})
	if err != nil {
		t.Fatalf("BuildPreset: %v", err)
	}
	spec.Constraints.MinAnnualReturn = 0.01
	spec.Legs[0].Liquidity.MaxSpreadPct = 0.30
	spec.Schedule.BlackoutEvents = []string{"FOMC"}
	if _, err := st.CreateStrategy(store.StrategyRecord{Name: "FOMC Blackout CSP", Spec: spec}); err != nil {
		t.Fatalf("CreateStrategy: %v", err)
	}

	// 1. Calendar synced: mixed expirations where expSafe misses leg rules and expFOMC hits FOMC blackout.
	raw := []byte(`{
		"event_type": "FOMC",
		"name": "FOMC Rate Decision",
		"coverage_start": "2026-01-01",
		"coverage_end": "2026-12-31",
		"source": "https://www.federalreserve.gov/monetarypolicy/fomccalendars.htm",
		"fetched_at": "2026-12-20T00:00:00Z",
		"events": [
			{"date": "2026-06-17", "time_et": "14:00", "status": "confirmed"}
		]
	}`)
	if _, err := marketclock.SetEventCalendar(raw); err != nil {
		t.Fatalf("SetEventCalendar: %v", err)
	}
	t.Cleanup(func() { marketclock.ClearEventCalendar("FOMC") })

	out, err := sc.Scan(ctx, "manual", nil)
	if err != nil {
		t.Fatalf("Scan(fomc): %v", err)
	}
	var diag ScanDiagnostics
	if err := json.Unmarshal([]byte(out.Run.DiagnosticsJSON), &diag); err != nil {
		t.Fatalf("unmarshal DiagnosticsJSON: %v", err)
	}
	if out.Run.SignalCount != 0 || len(diag.Symbols) != 1 || !strings.Contains(diag.Symbols[0].SkipReason, "FOMC on 2026-06-17") {
		t.Fatalf("expected FOMC blackout skip_reason, got signals=%d diag=%+v", out.Run.SignalCount, diag)
	}

	// 2. Calendar unsynced: surfaces actionable "not synced" reason instead of generic fallback.
	marketclock.ClearEventCalendar("FOMC")
	outUnsynced, err := sc.Scan(ctx, "manual", nil)
	if err != nil {
		t.Fatalf("Scan(unsynced): %v", err)
	}
	var diagUnsynced ScanDiagnostics
	if err := json.Unmarshal([]byte(outUnsynced.Run.DiagnosticsJSON), &diagUnsynced); err != nil {
		t.Fatalf("unmarshal DiagnosticsJSON: %v", err)
	}
	if outUnsynced.Run.SignalCount != 0 || len(diagUnsynced.Symbols) != 1 || !strings.Contains(diagUnsynced.Symbols[0].SkipReason, "not synced") {
		t.Fatalf("expected not synced skip_reason, got signals=%d diag=%+v", outUnsynced.Run.SignalCount, diagUnsynced)
	}
}
