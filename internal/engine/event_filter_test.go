package engine

import (
	"strings"
	"testing"
	"time"

	"lazyoption/internal/domain"
	"lazyoption/internal/marketclock"
)

func seedTestFOMCCalendar(t *testing.T) {
	t.Helper()
	raw := []byte(`{
		"event_type": "FOMC",
		"name": "FOMC Rate Decision",
		"coverage_start": "2025-01-01",
		"coverage_end": "2025-12-31",
		"source": "https://www.federalreserve.gov/monetarypolicy/fomccalendars.htm",
		"fetched_at": "2026-12-20T00:00:00Z",
		"events": [
			{"date": "2025-01-29", "time_et": "14:00", "status": "confirmed"}
		]
	}`)
	if _, err := marketclock.SetEventCalendar(raw); err != nil {
		t.Fatalf("SetEventCalendar: %v", err)
	}
	t.Cleanup(func() { marketclock.ClearEventCalendar("FOMC") })
}

func TestValidateSpec_BlackoutEvents(t *testing.T) {
	base, err := BuildPreset("bull_put_spread", PresetOptions{MinDTE: 0, MaxDTE: 0, MinDelta: 0.15, MaxDelta: 0.25, WingWidth: 5})
	if err != nil {
		t.Fatalf("BuildPreset: %v", err)
	}

	valid := base
	valid.Schedule.BlackoutEvents = []string{" fomc ", "FOMC", ""}
	normalized := NormalizeSpec(valid)
	if len(normalized.Schedule.BlackoutEvents) != 1 || normalized.Schedule.BlackoutEvents[0] != "FOMC" {
		t.Fatalf("expected normalized blackout_events [FOMC], got %#v", normalized.Schedule.BlackoutEvents)
	}
	if err := ValidateSpec(valid); err != nil {
		t.Fatalf("expected valid blackout_events, got %v", err)
	}

	unsupported := base
	unsupported.Schedule.BlackoutEvents = []string{"CPI"}
	if err := ValidateSpec(unsupported); err == nil || !strings.Contains(err.Error(), "unsupported schedule.blackout_events") {
		t.Fatalf("expected unsupported blackout_events error, got %v", err)
	}

	legacyFilter := base
	legacyFilter.Filters = []FilterSpec{{Type: "event_blackout"}}
	if err := ValidateSpec(legacyFilter); err == nil || !strings.Contains(err.Error(), "unsupported filter type") {
		t.Fatalf("expected legacy event_blackout filter type to be rejected, got %v", err)
	}
}

func TestEvaluateBlackoutEvents(t *testing.T) {
	seedTestFOMCCalendar(t)
	loc := marketclock.NYLocation()
	entryBeforeFOMC := time.Date(2025, 1, 28, 10, 30, 0, 0, loc) // 2025-01-29 is FOMC
	events := []string{"FOMC"}

	if ok, reason := EvaluateBlackoutEvents(events, entryBeforeFOMC, []Leg{{Expiration: "2025-01-29"}}); ok || !strings.Contains(reason, "FOMC") {
		t.Fatalf("expected FOMC holding-period block, got ok=%v reason=%q", ok, reason)
	}
	if ok, reason := EvaluateBlackoutEvents(events, entryBeforeFOMC, []Leg{{Expiration: "2025-01-28"}}); !ok {
		t.Fatalf("unexpected block when expiration precedes FOMC: %s", reason)
	}
	// Multi-leg max expiration extends holding window across FOMC.
	if ok, reason := EvaluateBlackoutEvents(events, entryBeforeFOMC, []Leg{{Expiration: "2025-01-28"}, {Expiration: "2025-01-30"}}); ok || !strings.Contains(reason, "FOMC") {
		t.Fatalf("expected max-leg expiration holding-period block, got ok=%v reason=%q", ok, reason)
	}
	// Full-day blocking: entering later on the FOMC date is still blocked.
	entryAfternoonFOMC := time.Date(2025, 1, 29, 15, 0, 0, 0, loc)
	if ok, reason := EvaluateBlackoutEvents(events, entryAfternoonFOMC, []Leg{{Expiration: "2025-01-29"}}); ok || !strings.Contains(reason, "FOMC") {
		t.Fatalf("expected full-day block on FOMC date, got ok=%v reason=%q", ok, reason)
	}
	// Empty blackout_events allows missing legs; configured blackout_events fails closed.
	if ok, reason := EvaluateBlackoutEvents(nil, entryBeforeFOMC, nil); !ok {
		t.Fatalf("empty blackout_events should not block: %s", reason)
	}
	if ok, reason := EvaluateBlackoutEvents(events, entryBeforeFOMC, nil); ok || !strings.Contains(reason, "no legs") {
		t.Fatalf("expected missing-leg failure, got ok=%v reason=%q", ok, reason)
	}
}

func TestEvaluateStrategySpec_BlackoutEventsIntegration(t *testing.T) {
	seedTestFOMCCalendar(t)
	loc := marketclock.NYLocation()
	now := time.Date(2025, 1, 28, 10, 30, 0, 0, loc)
	exp := "2025-01-29" // FOMC date overlaps holding window.
	spot := 600.0
	strikes := []float64{580, 585, 590, 595, 600, 605, 610, 615, 620}
	chains := map[string][]domain.OptionContract{
		exp: buildSyntheticBSChain(t, "SPY", exp, spot, now, strikes, 0.22, 0.04),
	}
	ctx := MarketContext{UnderlyingPrice: spot, RiskFreeRate: 0.045, Now: now}
	spec, err := BuildPreset("bull_put_spread", PresetOptions{
		Symbols: []string{"SPY"}, MinDTE: 1, MaxDTE: 1, MinDelta: 0.10, MaxDelta: 0.40, WingWidth: 5, MaxTolerance: 0,
	})
	if err != nil {
		t.Fatalf("BuildPreset: %v", err)
	}
	baseCands, err := EvaluateStrategySpec(spec, "SPY", ctx, chains)
	if err != nil || len(baseCands) == 0 {
		t.Fatalf("expected baseline candidates, got len=%d err=%v", len(baseCands), err)
	}
	spec.Schedule.BlackoutEvents = []string{"FOMC"}
	filteredCands, evalDiag, err := EvaluateStrategySpecWithDiagnostics(spec, "SPY", ctx, chains)
	if err != nil {
		t.Fatalf("filtered EvaluateStrategySpecWithDiagnostics: %v", err)
	}
	if len(filteredCands) != 0 {
		t.Fatalf("expected all candidates blocked by FOMC blackout_events, got %d", len(filteredCands))
	}
	if evalDiag.FilterBlockedCount != len(baseCands) || !strings.Contains(evalDiag.FilterBlockReason, "FOMC") {
		t.Fatalf("unexpected diagnostics: %+v (want count=%d with FOMC reason)", evalDiag, len(baseCands))
	}

	// Unsynced calendar fails closed and surfaces the actionable reason.
	marketclock.ClearEventCalendar("FOMC")
	unsyncedCands, unsyncedDiag, err := EvaluateStrategySpecWithDiagnostics(spec, "SPY", ctx, chains)
	if err != nil {
		t.Fatalf("unsynced EvaluateStrategySpecWithDiagnostics: %v", err)
	}
	if len(unsyncedCands) != 0 || unsyncedDiag.FilterBlockedCount != len(baseCands) || !strings.Contains(unsyncedDiag.FilterBlockReason, "not synced") {
		t.Fatalf("unexpected unsynced diagnostics: len=%d diag=%+v", len(unsyncedCands), unsyncedDiag)
	}
}
