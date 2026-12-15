package engine

import (
	"strings"
	"testing"
)

func TestValidateSpec_OnlyWithinMinOfClose(t *testing.T) {
	base := func(ex ExitRuleSpec) StrategySpec {
		spec, err := BuildPreset("bull_put_spread", PresetOptions{
			Symbols:   []string{"SPY"},
			MinDTE:    0,
			MaxDTE:    0,
			MinDelta:  0.15,
			MaxDelta:  0.25,
			WingWidth: 5,
		})
		if err != nil {
			t.Fatalf("BuildPreset: %v", err)
		}
		spec.Exits = []ExitRuleSpec{ex}
		return spec
	}

	// Valid: underlying_breach with only_within_min_of_close = 10.
	if err := ValidateSpec(base(ExitRuleSpec{
		Name:      "EOD Pin Guard",
		Trigger:   ExitTrigger{Type: "underlying_breach", Buffer: 2.0, OnlyWithinMinOfClose: 10},
		OrderType: "limit",
	})); err != nil {
		t.Fatalf("expected valid conditional underlying_breach, got %v", err)
	}

	// Valid: short_delta_gte with only_within_min_of_close = 10.
	if err := ValidateSpec(base(ExitRuleSpec{
		Name:      "EOD Delta Guard",
		Trigger:   ExitTrigger{Type: "short_delta_gte", Value: 0.25, OnlyWithinMinOfClose: 10},
		OrderType: "market",
	})); err != nil {
		t.Fatalf("expected valid conditional short_delta_gte, got %v", err)
	}

	// Invalid: negative only_within_min_of_close.
	if err := ValidateSpec(base(ExitRuleSpec{
		Name:      "Neg Gate",
		Trigger:   ExitTrigger{Type: "underlying_breach", Buffer: 2.0, OnlyWithinMinOfClose: -1},
		OrderType: "market",
	})); err == nil {
		t.Fatalf("expected error for negative only_within_min_of_close")
	}

	// Invalid: > 389 minutes.
	if err := ValidateSpec(base(ExitRuleSpec{
		Name:      "Too Large Gate",
		Trigger:   ExitTrigger{Type: "underlying_breach", Buffer: 2.0, OnlyWithinMinOfClose: 390},
		OrderType: "market",
	})); err == nil {
		t.Fatalf("expected error for only_within_min_of_close > 389")
	}

	// Invalid: combined with time_before_close.
	if err := ValidateSpec(base(ExitRuleSpec{
		Name:      "Redundant Gate",
		Trigger:   ExitTrigger{Type: "time_before_close", Value: 5, OnlyWithinMinOfClose: 10},
		OrderType: "market",
	})); err == nil {
		t.Fatalf("expected error for only_within_min_of_close on time_before_close")
	}
}

func TestEvaluateExitRules_OnlyWithinMinOfClose_UnderlyingBreach(t *testing.T) {
	rules := []ExitRuleSpec{
		{
			Name:      "EOD Breach Guard",
			Trigger:   ExitTrigger{Type: "underlying_breach", Buffer: 2.0, OnlyWithinMinOfClose: 10},
			OrderType: "limit",
		},
	}

	// (a) 14:00 ET (120m to close), spot = 590 (below short put 595): MUST be ignored!
	decMidday := EvaluateExitRules(rules, ExitState{
		UnderlyingSpot:  590.0,
		ShortPutStrikes: []float64{595.0},
		HasTimeToClose:  true,
		MinutesToClose:  120.0,
	})
	if decMidday.Triggered {
		t.Fatalf("14:00 ET breach should be ignored by only_within_min_of_close=10, got %+v", decMidday)
	}

	// (b) 15:52 ET (8m to close), spot = 596.5 (within $2 buffer of 595 put): MUST trigger!
	decNear := EvaluateExitRules(rules, ExitState{
		UnderlyingSpot:  596.5,
		ShortPutStrikes: []float64{595.0},
		HasTimeToClose:  true,
		MinutesToClose:  8.0,
	})
	if !decNear.Triggered || decNear.CloseReason != "auto_breach" || decNear.OrderType != "limit" {
		t.Fatalf("15:52 ET near-strike breach should trigger, got %+v", decNear)
	}
	if !strings.Contains(decNear.Detail, "(within 10m of close)") {
		t.Fatalf("expected Detail to mention '(within 10m of close)', got %q", decNear.Detail)
	}

	// (c) 15:52 ET (8m to close), spot = 602.0 (safely OTM beyond $2 buffer): MUST NOT trigger!
	decOTM := EvaluateExitRules(rules, ExitState{
		UnderlyingSpot:  602.0,
		ShortPutStrikes: []float64{595.0},
		HasTimeToClose:  true,
		MinutesToClose:  8.0,
	})
	if decOTM.Triggered {
		t.Fatalf("15:52 ET safely OTM should NOT trigger, got %+v", decOTM)
	}
}

func TestEvaluateExitRules_OnlyWithinMinOfClose_ShortDeltaAndChainedPreemption(t *testing.T) {
	// 1. short_delta_gte + only_within_min_of_close: 10
	deltaRules := []ExitRuleSpec{
		{
			Name:      "EOD Delta Guard",
			Trigger:   ExitTrigger{Type: "short_delta_gte", Value: 0.25, OnlyWithinMinOfClose: 10},
			OrderType: "market",
		},
	}
	if dec := EvaluateExitRules(deltaRules, ExitState{
		MaxShortAbsDelta: 0.40,
		HasTimeToClose:   true,
		MinutesToClose:   60.0,
	}); dec.Triggered {
		t.Fatalf("midday high delta should be ignored by only_within_min_of_close=10, got %+v", dec)
	}
	decDelta := EvaluateExitRules(deltaRules, ExitState{
		MaxShortAbsDelta: 0.30,
		HasTimeToClose:   true,
		MinutesToClose:   8.0,
	})
	if !decDelta.Triggered || decDelta.CloseReason != "auto_delta" || !strings.Contains(decDelta.Detail, "(within 10m of close)") {
		t.Fatalf("15:52 ET delta >= 0.25 should trigger with gated detail, got %+v", decDelta)
	}

	// 2. Chained [underlying_breach buffer=2 only_within=10 limit, underlying_breach buffer=2 only_within=2 market]
	chained := []ExitRuleSpec{
		{
			Name:      "EOD Breach Limit",
			Trigger:   ExitTrigger{Type: "underlying_breach", Buffer: 2.0, OnlyWithinMinOfClose: 10},
			OrderType: "limit",
		},
		{
			Name:      "EOD Breach Market Backstop",
			Trigger:   ExitTrigger{Type: "underlying_breach", Buffer: 2.0, OnlyWithinMinOfClose: 2},
			OrderType: "market",
		},
	}

	// At 15:55 ET (5m to close): only 10m limit triggers.
	dec1555 := EvaluateExitRules(chained, ExitState{
		UnderlyingSpot:  596.0,
		ShortPutStrikes: []float64{595.0},
		HasTimeToClose:  true,
		MinutesToClose:  5.0,
	})
	if !dec1555.Triggered || dec1555.OrderType != "limit" || dec1555.RuleName != "EOD Breach Limit" {
		t.Fatalf("at 5m to close: got %+v, want EOD Breach Limit (limit)", dec1555)
	}

	// At 15:58 ET (2m to close): BOTH trigger -> 2m market backstop MUST preempt 10m limit.
	dec1558 := EvaluateExitRules(chained, ExitState{
		UnderlyingSpot:  596.0,
		ShortPutStrikes: []float64{595.0},
		HasTimeToClose:  true,
		MinutesToClose:  2.0,
	})
	if !dec1558.Triggered || dec1558.OrderType != "market" || dec1558.RuleName != "EOD Breach Market Backstop" {
		t.Fatalf("at 2m to close: got %+v, want EOD Breach Market Backstop (market)", dec1558)
	}

	// 3. Same OrderType tie-break prefers tighter OnlyWithinMinOfClose.
	sameType := []ExitRuleSpec{
		{Name: "Loose 10m", Trigger: ExitTrigger{Type: "underlying_breach", Buffer: 2.0, OnlyWithinMinOfClose: 10}, OrderType: "limit"},
		{Name: "Tight 4m", Trigger: ExitTrigger{Type: "underlying_breach", Buffer: 2.0, OnlyWithinMinOfClose: 4}, OrderType: "limit"},
	}
	decTight := EvaluateExitRules(sameType, ExitState{
		UnderlyingSpot:  596.0,
		ShortPutStrikes: []float64{595.0},
		HasTimeToClose:  true,
		MinutesToClose:  3.0,
	})
	if !decTight.Triggered || decTight.RuleName != "Tight 4m" {
		t.Fatalf("expected tighter OnlyWithinMinOfClose to win tie-break, got %+v", decTight)
	}
}
