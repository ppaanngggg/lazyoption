package scanner

import (
	"context"
	"encoding/json"
	"math"
	"strings"
	"testing"
	"time"

	"lazyoption/internal/broker"
	"lazyoption/internal/engine"
	"lazyoption/internal/store"
)

func TestScanner_IntradayMomentumFilter_FetchesBarsWithoutORB(t *testing.T) {
	sc, st, _ := setupScannerTest(t)
	ctx := context.Background()

	loc := scannerNYLocation()
	now := time.Date(2026, 6, 10, 10, 15, 0, 0, loc)
	sc.SetClock(func() time.Time { return now })

	bars := make([]broker.UnderlyingBar, 0, 45)
	openET := time.Date(2026, 6, 10, 9, 30, 0, 0, loc)
	for i := 0; i < 45; i++ {
		px := 600.0 + float64(i)*0.1
		bars = append(bars, broker.UnderlyingBar{
			Timestamp: openET.Add(time.Duration(i) * time.Minute),
			Open:      px,
			High:      px + 0.2,
			Low:       px - 0.2,
			Close:     px + 0.05,
			Volume:    1000,
		})
	}

	exp := "2026-06-26"
	fb := &scanFakeBroker{
		quotes:      map[string]float64{"SPY": 604.0},
		expirations: map[string][]string{"SPY": {exp}},
		chains: map[string]map[string][]broker.OptionContract{
			"SPY": {
				exp: {
					{Symbol: "SPY260626P00590000", Underlying: "SPY", OptionType: "put", Strike: 590, ExpirationDate: exp, Bid: 2.10, Ask: 2.30, OpenInterest: 1000},
				},
			},
		},
		intradayBars: map[string][]broker.UnderlyingBar{"SPY": bars},
		balance:      broker.Balance{TotalEquity: 100000, TotalCash: 100000, OptionBP: 100000},
	}
	sc.SetBrokerFactory(func(_ broker.Credentials) (broker.Broker, string, error) {
		return fb, "sandbox", nil
	})
	if _, err := st.CreateBrokerAccount(store.BrokerAccountRecord{
		Name: "Alpaca Paper", Provider: "alpaca", Env: "sandbox", AccountID: "PK-INTRA", Token: "sec",
	}); err != nil {
		t.Fatalf("CreateBrokerAccount: %v", err)
	}

	spec, _ := engine.BuildPreset("csp", engine.PresetOptions{Symbols: []string{"SPY"}, MinDTE: 5, MaxDTE: 45, MinDelta: 0.05, MaxDelta: 0.45})
	spec.Constraints.MinAnnualReturn = 0.01
	spec.Legs[0].Liquidity.MaxSpreadPct = 0.30
	// Only an intraday momentum filter: bars must still be fetched even though there is no ORB/VWAP/GAP filter.
	spec.Filters = []engine.FilterSpec{
		{Type: "intraday_momentum", Metric: "session_move_pct", Max: 0.01, HasMax: true},
	}
	if _, err := st.CreateStrategy(store.StrategyRecord{Name: "Intraday Momentum CSP", Spec: spec}); err != nil {
		t.Fatalf("CreateStrategy: %v", err)
	}

	// Spot 604 vs session open 600 -> +0.667% <= 1% max -> passes.
	outPass, err := sc.Scan(ctx, "manual", nil)
	if err != nil {
		t.Fatalf("Scan(pass): %v", err)
	}
	if outPass.Run.SignalCount == 0 {
		t.Fatalf("expected >=1 signal when session_move_pct passes, diagnostics=%s", outPass.Run.DiagnosticsJSON)
	}
	var diagPass ScanDiagnostics
	if err := json.Unmarshal([]byte(outPass.Run.DiagnosticsJSON), &diagPass); err != nil {
		t.Fatalf("unmarshal pass diagnostics: %v", err)
	}
	if len(diagPass.Symbols) != 1 {
		t.Fatalf("expected 1 symbol diagnostic, got %+v", diagPass.Symbols)
	}
	wantMove := (604.0 - 600.0) / 600.0
	if math.Abs(diagPass.Symbols[0].SessionMovePct-wantMove) > 1e-6 {
		t.Fatalf("diagnostic session_move_pct = %v, want %v", diagPass.Symbols[0].SessionMovePct, wantMove)
	}

	// Spot 607 vs session open 600 -> +1.167% > 1% max -> blocked by intraday_momentum filter.
	callsAfterPass := fb.chainCalls
	fb.quotes["SPY"] = 607.0
	outBlocked, err := sc.Scan(ctx, "manual", nil)
	if err != nil {
		t.Fatalf("Scan(blocked): %v", err)
	}
	if outBlocked.Run.SignalCount != 0 {
		t.Fatalf("expected 0 signals when session_move_pct exceeds max, diagnostics=%s", outBlocked.Run.DiagnosticsJSON)
	}
	var diagBlocked ScanDiagnostics
	if err := json.Unmarshal([]byte(outBlocked.Run.DiagnosticsJSON), &diagBlocked); err != nil {
		t.Fatalf("unmarshal blocked diagnostics: %v", err)
	}
	if len(diagBlocked.Symbols) != 1 || !strings.Contains(diagBlocked.Symbols[0].SkipReason, "session_move_pct") {
		t.Fatalf("expected session_move_pct skip reason, got %+v", diagBlocked.Symbols)
	}
	if fb.chainCalls != callsAfterPass {
		t.Fatalf("expected blocked intraday_momentum non-vol filter to be evaluated before chain fetch, chainCalls=%d (after pass=%d)", fb.chainCalls, callsAfterPass)
	}
}
