package engine

import (
	"fmt"
	"math"
	"testing"
	"time"

	"lazyoption/internal/domain"
)

func TestValidateSpec_RulesAndDecisions(t *testing.T) {
	validBPS, err := BuildPreset("bull_put_spread", PresetOptions{MinDTE: 0, MaxDTE: 0, MinDelta: 0.15, MaxDelta: 0.25, WingWidth: 5})
	if err != nil {
		t.Fatalf("BuildPreset: %v", err)
	}
	if err := ValidateSpec(validBPS); err != nil {
		t.Fatalf("expected valid preset, got %v", err)
	}

	// Decision #5: exit rule MUST specify explicit order_type (no outer default override).
	noOrderType := validBPS
	noOrderType.Exits = []ExitRuleSpec{{Name: "TP", Trigger: ExitTrigger{Type: "profit_pct", Value: 0.50}}}
	if err := ValidateSpec(noOrderType); err == nil {
		t.Fatal("expected error when exit rule omits order_type")
	}

	// Manual schedule mode is not supported (only fixed_times and interval).
	manualSched := validBPS
	manualSched.Schedule = ScheduleSpec{Mode: "manual"}
	if err := ValidateSpec(manualSched); err == nil {
		t.Fatal("expected error when schedule.mode is manual")
	}

	// Decision #6: fixed_times >= close - time_before_close must be rejected.
	badFixedTime := validBPS
	badFixedTime.Schedule = ScheduleSpec{Mode: "fixed_times", FixedTimes: []string{"15:45"}}
	badFixedTime.Exits = []ExitRuleSpec{{Name: "EOD", Trigger: ExitTrigger{Type: "time_before_close", Value: 15}, OrderType: "market"}}
	if err := ValidateSpec(badFixedTime); err == nil {
		t.Fatal("expected error when fixed_time == close - time_before_close")
	}

	// Decision #6: entry_window.end >= close - time_before_close must be rejected.
	badWindow := validBPS
	badWindow.Schedule = ScheduleSpec{
		Mode:        "interval",
		IntervalMin: 15,
		EntryWindow: &TimeWindow{Start: "10:00", End: "15:50"},
	}
	badWindow.Exits = []ExitRuleSpec{{Name: "EOD", Trigger: ExitTrigger{Type: "time_before_close", Value: 15}, OrderType: "market"}}
	if err := ValidateSpec(badWindow); err == nil {
		t.Fatal("expected error when entry_window.end >= close - time_before_close")
	}

	// Valid entry_window strictly before cutoff passes.
	goodWindow := badWindow
	goodWindow.Schedule.EntryWindow = &TimeWindow{Start: "10:00", End: "15:30"}
	if err := ValidateSpec(goodWindow); err != nil {
		t.Fatalf("expected valid entry_window before cutoff, got %v", err)
	}

	// Circular anchor dependency must be rejected.
	circular := validBPS
	circular.Legs = []LegSpec{
		{ID: "a", Side: "sell", Right: "put", DTE: DTERange{0, 0}, Selector: LegSelector{Mode: "offset_from", AnchorLegID: "b", StrikeOffset: 5}},
		{ID: "b", Side: "buy", Right: "put", DTE: DTERange{0, 0}, Selector: LegSelector{Mode: "offset_from", AnchorLegID: "a", StrikeOffset: -5}},
	}
	if err := ValidateSpec(circular); err == nil {
		t.Fatal("expected error for circular leg anchor dependency")
	}

	// All built-in presets must pass ValidateSpec.
	for _, p := range ListPresets() {
		if err := ValidateSpec(p.DefaultSpec); err != nil {
			t.Errorf("preset %q failed ValidateSpec: %v", p.Name, err)
		}
		if got := p.DefaultSpec.InferStructure(); got != p.Name {
			t.Errorf("preset %q InferStructure() = %q, want %q", p.Name, got, p.Name)
		}
	}

	// Index symbols reject VWAP trend filter (indices have no trading volume).
	xspVWAP := validBPS
	xspVWAP.Symbols = []string{"XSP"}
	xspVWAP.Filters = []FilterSpec{{Type: "trend", Indicator: "vwap", Relation: "above"}}
	if err := ValidateSpec(xspVWAP); err == nil {
		t.Fatal("expected error for XSP with vwap trend filter")
	}

	// XSP without VWAP passes ValidateSpec.
	xspNoVWAP := validBPS
	xspNoVWAP.Symbols = []string{"XSP"}
	xspNoVWAP.Filters = []FilterSpec{{Type: "orb", WindowMin: 30, Mode: "breakout_up"}}
	if err := ValidateSpec(xspNoVWAP); err != nil {
		t.Fatalf("expected XSP without vwap to pass ValidateSpec, got %v", err)
	}

	// SPY with VWAP passes ValidateSpec.
	spyVWAP := validBPS
	spyVWAP.Symbols = []string{"SPY"}
	spyVWAP.Filters = []FilterSpec{{Type: "trend", Indicator: "vwap", Relation: "above"}}
	if err := ValidateSpec(spyVWAP); err != nil {
		t.Fatalf("expected SPY with vwap to pass ValidateSpec, got %v", err)
	}
}

func buildSyntheticBSChain(t *testing.T, symbol, exp string, spot float64, now time.Time, strikes []float64, iv float64, spread float64) []domain.OptionContract {
	t.Helper()
	tYears, err := TimeToExpirationYears(exp, now)
	if err != nil || tYears <= 0 {
		t.Fatalf("TimeToExpirationYears(%s): t=%v err=%v", exp, tYears, err)
	}
	r := 0.045
	var out []domain.OptionContract
	for _, k := range strikes {
		for _, optType := range []string{"put", "call"} {
			theo := BSPrice(optType, spot, k, tYears, r, iv)
			bid := math.Max(0.01, math.Round((theo-spread/2)*100)/100)
			ask := math.Round((bid+spread)*100) / 100
			out = append(out, domain.OptionContract{
				Symbol:     fmt.Sprintf("%s_%s_%s_%.0f", symbol, exp, optType[:1], k),
				Underlying: symbol,
				OptionType: optType,
				Strike:     k,
				Bid:        bid,
				Ask:        ask,
				Volume:     500,
			})
		}
	}
	return out
}

func TestEvaluateStrategySpec_AsymmetricIC_Butterfly_Debit_Calendar_AndTolerance(t *testing.T) {
	loc := nyLocation()
	now := time.Date(2026, 6, 10, 10, 30, 0, 0, loc)
	exp0 := "2026-06-10"
	exp7 := "2026-06-17"
	spot := 600.0
	strikes := []float64{585, 590, 592, 595, 597, 598, 600, 602, 603, 605, 608, 610, 615}

	chains := map[string][]domain.OptionContract{
		exp0: buildSyntheticBSChain(t, "SPY", exp0, spot, now, strikes, 0.22, 0.04),
		exp7: buildSyntheticBSChain(t, "SPY", exp7, spot, now, strikes, 0.20, 0.06),
	}
	// Intentionally set OptionBP=0 to verify engine NEVER filters by BP (decision #2).
	ctx := MarketContext{
		UnderlyingPrice: spot,
		RiskFreeRate:    0.045,
		OptionBP:        0,
		HasAccountBP:    true,
		Now:             now,
	}

	// 1. Asymmetric Iron Condor (Put 20-35d, Call 10-25d, exact $5w tolerance=0).
	asymIC, err := BuildPreset("iron_condor", PresetOptions{
		Symbols:      []string{"SPY"},
		MinDTE:       0,
		MaxDTE:       0,
		MinDelta:     0.15,
		MaxDelta:     0.40,
		CallMinDelta: 0.05,
		CallMaxDelta: 0.25,
		WingWidth:    5,
		MaxTolerance: 0,
	})
	if err != nil {
		t.Fatalf("BuildPreset asymIC: %v", err)
	}
	cands, err := EvaluateStrategySpec(asymIC, "SPY", ctx, chains)
	if err != nil || len(cands) == 0 {
		t.Fatalf("expected asymmetric IC candidates even with OptionBP=0, got len=%d err=%v", len(cands), err)
	}
	top := cands[0]
	if len(top.Legs) != 4 || top.NetCredit <= 0 || top.Collateral <= 0 {
		t.Fatalf("unexpected asymIC top candidate: %+v", top)
	}
	if top.SufficientBP {
		t.Fatal("expected SufficientBP=false when OptionBP=0, yet candidate still returned")
	}
	// Verify exact $5 wing width on both sides.
	if math.Abs((top.Legs[0].Strike-top.Legs[1].Strike)-5.0) > 1e-6 || math.Abs((top.Legs[3].Strike-top.Legs[2].Strike)-5.0) > 1e-6 {
		t.Fatalf("expected exact $5 wings, got legs: %+v", top.Legs)
	}

	// 2. Iron Butterfly (ATM shortPut == shortCall == 600, $5 wings).
	fly, err := BuildPreset("iron_butterfly", PresetOptions{Symbols: []string{"SPY"}, MinDTE: 0, MaxDTE: 0, WingWidth: 5})
	if err != nil {
		t.Fatalf("BuildPreset iron_butterfly: %v", err)
	}
	flyCands, err := EvaluateStrategySpec(fly, "SPY", ctx, chains)
	if err != nil || len(flyCands) == 0 {
		t.Fatalf("expected iron_butterfly candidates, got len=%d err=%v", len(flyCands), err)
	}
	if flyCands[0].Legs[0].Strike != 600 || flyCands[0].Legs[2].Strike != 600 {
		t.Fatalf("expected ATM short strikes at 600, got put=%.1f call=%.1f", flyCands[0].Legs[0].Strike, flyCands[0].Legs[2].Strike)
	}

	// 3. Debit Bull Call Spread (net_credit < 0, MaxLoss == debit*100).
	debitBCS, err := BuildPreset("bull_call_spread", PresetOptions{Symbols: []string{"SPY"}, MinDTE: 0, MaxDTE: 0, WingWidth: 5})
	if err != nil {
		t.Fatalf("BuildPreset bull_call_spread: %v", err)
	}
	debitCands, err := EvaluateStrategySpec(debitBCS, "SPY", ctx, chains)
	if err != nil || len(debitCands) == 0 {
		t.Fatalf("expected bull_call_spread candidates, got len=%d err=%v", len(debitCands), err)
	}
	if debitCands[0].NetCredit >= 0 {
		t.Fatalf("expected negative NetCredit for debit spread, got %.2f", debitCands[0].NetCredit)
	}
	if math.Abs(debitCands[0].MaxLoss-(-debitCands[0].NetCredit*100.0)) > 1.0 {
		t.Fatalf("expected MaxLoss ~= debit*100, got MaxLoss=%.2f NetCredit=%.2f", debitCands[0].MaxLoss, debitCands[0].NetCredit)
	}

	// 4. Calendar Spread (cross-DTE: near 0DTE short call + far 7DTE long call).
	cal, err := BuildPreset("calendar_spread", PresetOptions{Symbols: []string{"SPY"}, MinDTE: 0, MaxDTE: 0, FarMinDTE: 5, FarMaxDTE: 10})
	if err != nil {
		t.Fatalf("BuildPreset calendar_spread: %v", err)
	}
	calCands, err := EvaluateStrategySpec(cal, "SPY", ctx, chains)
	if err != nil || len(calCands) == 0 {
		t.Fatalf("expected calendar_spread candidates, got len=%d err=%v", len(calCands), err)
	}
	if calCands[0].Legs[0].Expiration != exp0 || calCands[0].Legs[1].Expiration != exp7 {
		t.Fatalf("expected cross-expiration %s/%s, got %s/%s", exp0, exp7, calCands[0].Legs[0].Expiration, calCands[0].Legs[1].Expiration)
	}

	// 5. Strict MaxTolerance=0 rejects missing exact wing strike (removing 590P & 592P when short is 597P -> 592P missing).
	sparseStrikes := []float64{585, 597, 600, 605}
	sparseChains := map[string][]domain.OptionContract{
		exp0: buildSyntheticBSChain(t, "SPY", exp0, spot, now, sparseStrikes, 0.22, 0.04),
	}
	strictBPS, _ := BuildPreset("bull_put_spread", PresetOptions{Symbols: []string{"SPY"}, MinDTE: 0, MaxDTE: 0, MinDelta: 0.10, MaxDelta: 0.45, WingWidth: 5, MaxTolerance: 0})
	sparseCands, err := EvaluateStrategySpec(strictBPS, "SPY", ctx, sparseChains)
	if err != nil {
		t.Fatalf("EvaluateStrategySpec sparse: %v", err)
	}
	for _, c := range sparseCands {
		if math.Abs((c.Legs[0].Strike-c.Legs[1].Strike)-5.0) > 1e-6 {
			t.Fatalf("strict tolerance=0 violated: got width %.2f", c.Legs[0].Strike-c.Legs[1].Strike)
		}
	}

	// 6. Per-leg MaxSpreadAbs protects cheap wings ($0.04/$0.06 = 40% pct spread, but $0.02 abs spread).
	cheapChain := buildSyntheticBSChain(t, "SPY", exp0, spot, now, []float64{590, 595, 600}, 0.22, 0.02)
	for i := range cheapChain {
		if cheapChain[i].Strike == 590 && cheapChain[i].OptionType == "put" {
			cheapChain[i].Bid = 0.04
			cheapChain[i].Ask = 0.06
		}
	}
	absSpec, _ := BuildPreset("bull_put_spread", PresetOptions{Symbols: []string{"SPY"}, MinDTE: 0, MaxDTE: 0, MinDelta: 0.05, MaxDelta: 0.45, WingWidth: 5})
	absSpec.Legs[1].Liquidity = LegLiquidity{MaxSpreadAbs: 0.03}
	absCands, err := EvaluateStrategySpec(absSpec, "SPY", ctx, map[string][]domain.OptionContract{exp0: cheapChain})
	if err != nil || len(absCands) == 0 {
		t.Fatalf("expected cheap wing with $0.02 abs spread to pass MaxSpreadAbs=0.03, got len=%d err=%v", len(absCands), err)
	}
}

func TestMarketSnapshot_AndEvaluateFilters(t *testing.T) {
	loc := nyLocation()
	openT := time.Date(2026, 6, 10, 9, 30, 0, 0, loc)
	now := time.Date(2026, 6, 10, 10, 5, 0, 0, loc)

	bars := make([]IntradayBar, 0, 35)
	for i := 0; i < 35; i++ {
		px := 600.0 + float64(i)*0.1
		bars = append(bars, IntradayBar{
			Timestamp: openT.Add(time.Duration(i) * time.Minute),
			Open:      px,
			High:      px + 0.2,
			Low:       px - 0.2,
			Close:     px + 0.05,
			Volume:    1000,
		})
	}
	chain := buildSyntheticBSChain(t, "SPY", "2026-06-10", 604.0, now, []float64{600, 604, 608}, 0.25, 0.04)
	snap := NewMarketSnapshot("SPY", now, 604.0, 598.0, openT, bars, map[string][]domain.OptionContract{"2026-06-10": chain}, 0.045)

	filters := []FilterSpec{
		{Type: "orb", WindowMin: 30, Mode: "breakout_up"},
		{Type: "trend", Indicator: "vwap", Relation: "above"},
		{Type: "gap", Min: 0.001, Max: 0.02, HasMin: true, HasMax: true},
		{Type: "vol_regime", Metric: "atm_iv", Min: 0.15, Max: 0.40, HasMin: true, HasMax: true},
	}
	if ok, reason := EvaluateFilters(filters, snap); !ok {
		t.Fatalf("expected all filters to pass, failed with: %s", reason)
	}

	// Direct snapshot fields (Alpaca path without 1m bars) must also pass gap/vwap/orb.
	directSnap := NewMarketSnapshot("SPY", now, 604.0, 598.0, openT, nil, map[string][]domain.OptionContract{"2026-06-10": chain}, 0.045)
	directSnap.SessionOpenPrice = 600.0
	directSnap.SnapshotVWAP = 601.5
	directSnap.SetORB(30, ORBLevels{High: 603.1, Low: 599.8, Ready: true})
	if ok, reason := EvaluateFilters(filters, directSnap); !ok {
		t.Fatalf("expected direct snapshot filters to pass, failed with: %s", reason)
	}

	// Failing filter returns clear reason.
	if ok, _ := EvaluateFilters([]FilterSpec{{Type: "orb", WindowMin: 30, Mode: "breakout_down"}}, snap); ok {
		t.Fatal("expected orb breakout_down to fail when spot is above ORB high")
	}

	// Index symbols return (0, false) for VWAP even if bars or SnapshotVWAP are populated.
	xspSnap := NewMarketSnapshot("XSP", now, 604.0, 598.0, openT, bars, map[string][]domain.OptionContract{"2026-06-10": chain}, 0.045)
	xspSnap.SnapshotVWAP = 601.5
	if v, ok := xspSnap.VWAP(); ok || v != 0 {
		t.Fatalf("XSP VWAP() = (%v, %v), want (0, false)", v, ok)
	}
	if ok, _ := EvaluateFilters([]FilterSpec{{Type: "trend", Indicator: "vwap", Relation: "above"}}, xspSnap); ok {
		t.Fatal("expected XSP vwap trend filter to fail")
	}
}

func TestEvaluateFilters_VolRegimeZeroMetricFailsMax(t *testing.T) {
	loc := nyLocation()
	now := time.Date(2026, 6, 10, 15, 55, 0, 0, loc)

	// Case 1: emPct > 0 (valid call+put mid prices), but atmIV == 0 (deep-ITM/zero-time IV solver failure).
	// A max atm_iv filter must fail (metric unavailable), not silently pass with val=0.
	snapZeroIV := NewMarketSnapshot("SPY", now, 600.0, 599.0, now, nil, nil, 0.045)
	snapZeroIV.ivReady = true
	snapZeroIV.atmIV = 0
	snapZeroIV.emPct = 0.01

	if ok, _ := EvaluateFilters([]FilterSpec{{Type: "vol_regime", Metric: "atm_iv", Max: 0.30, HasMax: true}}, snapZeroIV); ok {
		t.Fatal("expected vol_regime atm_iv max filter to fail when atmIV == 0")
	}

	// Case 2: atmIV > 0, but emPct == 0 (e.g. only one side quoted).
	// A max expected_move_pct filter must fail (metric unavailable), not silently pass with val=0.
	snapZeroEM := NewMarketSnapshot("SPY", now, 600.0, 599.0, now, nil, nil, 0.045)
	snapZeroEM.ivReady = true
	snapZeroEM.atmIV = 0.20
	snapZeroEM.emPct = 0

	if ok, _ := EvaluateFilters([]FilterSpec{{Type: "vol_regime", Metric: "expected_move_pct", Max: 0.02, HasMax: true}}, snapZeroEM); ok {
		t.Fatal("expected vol_regime expected_move_pct max filter to fail when emPct == 0")
	}
}

func TestEvaluateExitRules_AllTriggersAndFastSkip(t *testing.T) {
	rules := []ExitRuleSpec{
		{Name: "TP", Trigger: ExitTrigger{Type: "profit_pct", Value: 0.50}, OrderType: "limit"},
		{Name: "Trail", Trigger: ExitTrigger{Type: "trailing_stop", Value: 0.20, ArmAt: 0.30}, OrderType: "market"},
		{Name: "BE", Trigger: ExitTrigger{Type: "breakeven", Value: 0.0, ArmAt: 0.25}, OrderType: "market"},
		{Name: "SL", Trigger: ExitTrigger{Type: "loss_pct", Value: 2.0}, OrderType: "market"},
		{Name: "Breach", Trigger: ExitTrigger{Type: "underlying_breach", Buffer: 0.50}, OrderType: "market"},
		{Name: "Delta", Trigger: ExitTrigger{Type: "short_delta_gte", Value: 0.50}, OrderType: "market"},
		{Name: "EOD", Trigger: ExitTrigger{Type: "time_before_close", Value: 15}, OrderType: "market"},
	}

	// 1. TP triggers with its own "limit" order_type.
	dec := EvaluateExitRules(rules, ExitState{EntryNetCredit: 1.00, CloseCost: 0.48, HasCloseQuote: true})
	if !dec.Triggered || dec.TriggerType != "profit_pct" || dec.OrderType != "limit" || dec.CloseReason != "auto_tp" {
		t.Fatalf("unexpected TP decision: %+v", dec)
	}

	// 2. Trailing stop triggers after peak 0.45 drops to 0.20 (drawdown 0.25 >= 0.20).
	dec = EvaluateExitRules(rules, ExitState{EntryNetCredit: 1.00, CloseCost: 0.80, HasCloseQuote: true, PeakProfitFrac: 0.45})
	if !dec.Triggered || dec.TriggerType != "trailing_stop" || dec.OrderType != "market" {
		t.Fatalf("unexpected trailing_stop decision: %+v", dec)
	}

	// 3. Breakeven triggers after peak 0.28 drops to 0.00 (drawdown 0.28 >= 0.20 -> trail not armed since peak < 0.30, BE armed since peak >= 0.25).
	dec = EvaluateExitRules(rules, ExitState{EntryNetCredit: 1.00, CloseCost: 1.00, HasCloseQuote: true, PeakProfitFrac: 0.28})
	if !dec.Triggered || dec.TriggerType != "breakeven" {
		t.Fatalf("unexpected breakeven decision: %+v", dec)
	}

	// 4. Underlying breach triggers when spot <= shortPut + buffer.
	dec = EvaluateExitRules(rules, ExitState{EntryNetCredit: 1.00, CloseCost: 1.20, HasCloseQuote: true, UnderlyingSpot: 595.4, ShortPutStrikes: []float64{595.0}})
	if !dec.Triggered || dec.TriggerType != "underlying_breach" {
		t.Fatalf("unexpected underlying_breach decision: %+v", dec)
	}

	// 5. Short delta >= 0.50 triggers.
	dec = EvaluateExitRules(rules, ExitState{EntryNetCredit: 1.00, CloseCost: 1.20, HasCloseQuote: true, MaxShortAbsDelta: 0.52})
	if !dec.Triggered || dec.TriggerType != "short_delta_gte" {
		t.Fatalf("unexpected short_delta_gte decision: %+v", dec)
	}

	// 6. Time-only exits report HasIntradayPriceExits() == false for replay fast-skip.
	timeOnlySpec := StrategySpec{
		Exits: []ExitRuleSpec{{Name: "EOD15", Trigger: ExitTrigger{Type: "time_before_close", Value: 15}, OrderType: "market"}},
	}
	if timeOnlySpec.HasIntradayPriceExits() {
		t.Fatal("expected time_before_close-only spec to have HasIntradayPriceExits() == false")
	}
	priceSpec := StrategySpec{Exits: rules}
	if !priceSpec.HasIntradayPriceExits() {
		t.Fatal("expected price-exit spec to have HasIntradayPriceExits() == true")
	}
}

func TestNormalizeSpec_ClockZeroPadding_And_ConditionalPeakProfitExits(t *testing.T) {
	norm := NormalizeSpec(StrategySpec{
		Schedule: ScheduleSpec{
			Mode:       "fixed_times",
			FixedTimes: []string{" 9:35 ", "14:05"},
			EntryWindow: &TimeWindow{
				Start: "9:45",
				End:   "15:30",
			},
		},
	})
	if len(norm.Schedule.FixedTimes) != 2 || norm.Schedule.FixedTimes[0] != "09:35" || norm.Schedule.FixedTimes[1] != "14:05" {
		t.Fatalf("FixedTimes zero-padding failed: got %+v", norm.Schedule.FixedTimes)
	}
	if norm.Schedule.EntryWindow == nil || norm.Schedule.EntryWindow.Start != "09:45" || norm.Schedule.EntryWindow.End != "15:30" {
		t.Fatalf("EntryWindow zero-padding failed: got %+v", norm.Schedule.EntryWindow)
	}

	// Invalid HH:MM strings must remain untouched so ValidateSpec still rejects them.
	bad := NormalizeSpec(StrategySpec{
		Symbols: []string{"SPY"},
		Legs:    []LegSpec{{ID: "L1", Side: "sell", Right: "put", Selector: LegSelector{Mode: "delta", MinDelta: 0.1, MaxDelta: 0.3}, DTE: DTERange{Min: 1, Max: 10}}},
		Schedule: ScheduleSpec{
			Mode:        "interval",
			IntervalMin: 15,
			EntryWindow: &TimeWindow{Start: "25:00", End: "15:5"},
		},
	})
	if err := ValidateSpec(bad); err == nil {
		t.Fatal("expected ValidateSpec to reject invalid EntryWindow clock strings")
	}

	// trailing_stop and breakeven with OnlyWithinMinOfClose > 0 MUST still report
	// HasUnconditionalIntradayPriceExits() == true so Replay tracks intraday PeakProfitFrac.
	trailEOD := StrategySpec{
		Exits: []ExitRuleSpec{
			{Name: "EOD Trail", Trigger: ExitTrigger{Type: "trailing_stop", ArmAt: 0.40, Value: 0.15, OnlyWithinMinOfClose: 30}, OrderType: "market"},
		},
	}
	if !trailEOD.HasUnconditionalIntradayPriceExits() {
		t.Fatal("expected trailing_stop with OnlyWithinMinOfClose > 0 to return HasUnconditionalIntradayPriceExits() == true")
	}
	beEOD := StrategySpec{
		Exits: []ExitRuleSpec{
			{Name: "EOD BE", Trigger: ExitTrigger{Type: "breakeven", ArmAt: 0.25, OnlyWithinMinOfClose: 15}, OrderType: "market"},
		},
	}
	if !beEOD.HasUnconditionalIntradayPriceExits() {
		t.Fatal("expected breakeven with OnlyWithinMinOfClose > 0 to return HasUnconditionalIntradayPriceExits() == true")
	}
	tpEOD := StrategySpec{
		Exits: []ExitRuleSpec{
			{Name: "EOD TP", Trigger: ExitTrigger{Type: "profit_pct", Value: 0.50, OnlyWithinMinOfClose: 30}, OrderType: "limit"},
		},
	}
	if tpEOD.HasUnconditionalIntradayPriceExits() {
		t.Fatal("expected profit_pct with OnlyWithinMinOfClose > 0 to return HasUnconditionalIntradayPriceExits() == false")
	}
}

func TestEntryConcession_Fallback_ProfitPct_And_RatioStructures(t *testing.T) {
	// 1. PriceConcession & FallbackToMarket validation
	base := NormalizeSpec(StrategySpec{
		Symbols: []string{"SPY"},
		Schedule: ScheduleSpec{
			Mode:       "fixed_times",
			FixedTimes: []string{"13:30"},
		},
		Legs: []LegSpec{
			{ID: "sp", Side: "sell", Right: "put", DTE: DTERange{Min: 0, Max: 0}, Selector: LegSelector{Mode: "delta", MinDelta: 0.15, MaxDelta: 0.25}},
			{ID: "lp", Side: "buy", Right: "put", DTE: DTERange{Min: 0, Max: 0}, Selector: LegSelector{Mode: "delta", MinDelta: 0.01, MaxDelta: 0.05}},
		},
		Sizing: SizingSpec{Mode: "fixed", Quantity: 1},
		Entry:  EntrySpec{OrderType: "limit", ValuationMode: ValuationMid, PriceConcession: 0.5, CancelAfterMin: 2, FallbackToMarket: true},
	})
	if err := ValidateSpec(base); err != nil {
		t.Fatalf("expected valid concession+fallback spec, got: %v", err)
	}

	badConc := base
	badConc.Entry.PriceConcession = 1.2
	if err := ValidateSpec(badConc); err == nil {
		t.Fatal("expected error for price_concession > 1")
	}

	badConcMkt := base
	badConcMkt.Entry.OrderType = "market"
	badConcMkt.Entry.FallbackToMarket = false
	if err := ValidateSpec(badConcMkt); err == nil {
		t.Fatal("expected error for price_concession with market order")
	}

	badFallbackNoTTL := base
	badFallbackNoTTL.Entry.CancelAfterMin = 0
	if err := ValidateSpec(badFallbackNoTTL); err == nil {
		t.Fatal("expected error for fallback_to_market without cancel_after_min")
	}

	// 2. legPriceForSideWithConcession math (always anchored to mid, shifted toward natural)
	c := domain.OptionContract{Bid: 1.00, Ask: 1.20}
	if got := legPriceForSideWithConcession(c, "sell", 0); math.Abs(got-1.10) > 1e-9 {
		t.Fatalf("sell conc=0: got %.4f want 1.10", got)
	}
	if got := legPriceForSideWithConcession(c, "sell", 0.5); math.Abs(got-1.05) > 1e-9 {
		t.Fatalf("sell conc=0.5: got %.4f want 1.05", got)
	}
	if got := legPriceForSideWithConcession(c, "buy", 0.5); math.Abs(got-1.15) > 1e-9 {
		t.Fatalf("buy conc=0.5: got %.4f want 1.15", got)
	}
	if got := legPriceForSideWithConcession(c, "sell", 1.0); math.Abs(got-1.00) > 1e-9 {
		t.Fatalf("sell conc=1.0: got %.4f want 1.00", got)
	}

	// 3. InferStructure for ratio_backspread, ratio_spread, long_strangle, long_straddle
	backspread := StrategySpec{
		Symbols:  []string{"SPY"},
		Schedule: ScheduleSpec{Mode: "fixed_times", FixedTimes: []string{"10:30"}},
		Legs: []LegSpec{
			{ID: "sp", Side: "sell", Right: "put", QtyRatio: 1, DTE: DTERange{Min: 0, Max: 0}, Selector: LegSelector{Mode: "delta", MinDelta: 0.30, MaxDelta: 0.40}},
			{ID: "lp", Side: "buy", Right: "put", QtyRatio: 2, DTE: DTERange{Min: 0, Max: 0}, Selector: LegSelector{Mode: "delta", MinDelta: 0.12, MaxDelta: 0.18}},
		},
		Sizing: SizingSpec{Mode: "fixed", Quantity: 1},
		Entry:  EntrySpec{OrderType: "market", ValuationMode: ValuationMid},
		Exits:  []ExitRuleSpec{{Name: "TP150", Trigger: ExitTrigger{Type: "profit_pct", Value: 1.50}, OrderType: "limit"}},
	}
	if got := backspread.InferStructure(); got != "ratio_backspread" {
		t.Fatalf("expected ratio_backspread, got %q", got)
	}
	if err := ValidateSpec(NormalizeSpec(backspread)); err != nil {
		t.Fatalf("expected ratio_backspread with profit_pct=1.50 to pass validation, got: %v", err)
	}

	ratioSpread := backspread
	ratioSpread.Legs = []LegSpec{
		{ID: "sp", Side: "sell", Right: "put", QtyRatio: 2, DTE: DTERange{Min: 0, Max: 0}, Selector: LegSelector{Mode: "delta", MinDelta: 0.15, MaxDelta: 0.25}},
		{ID: "lp", Side: "buy", Right: "put", QtyRatio: 1, DTE: DTERange{Min: 0, Max: 0}, Selector: LegSelector{Mode: "delta", MinDelta: 0.30, MaxDelta: 0.40}},
	}
	if got := ratioSpread.InferStructure(); got != "ratio_spread" {
		t.Fatalf("expected ratio_spread, got %q", got)
	}

	longStrangle := StrategySpec{
		Symbols:  []string{"SPY"},
		Schedule: ScheduleSpec{Mode: "fixed_times", FixedTimes: []string{"10:00"}},
		Legs: []LegSpec{
			{ID: "lp", Side: "buy", Right: "put", DTE: DTERange{Min: 0, Max: 0}, Selector: LegSelector{Mode: "delta", MinDelta: 0.15, MaxDelta: 0.22}},
			{ID: "lc", Side: "buy", Right: "call", DTE: DTERange{Min: 0, Max: 0}, Selector: LegSelector{Mode: "delta", MinDelta: 0.15, MaxDelta: 0.22}},
		},
		Sizing: SizingSpec{Mode: "fixed", Quantity: 1},
		Entry:  EntrySpec{OrderType: "market", ValuationMode: ValuationMid},
		Exits:  []ExitRuleSpec{{Name: "TP200", Trigger: ExitTrigger{Type: "profit_pct", Value: 2.00}, OrderType: "limit"}},
	}
	if got := longStrangle.InferStructure(); got != "long_strangle" {
		t.Fatalf("expected long_strangle, got %q", got)
	}
	if err := ValidateSpec(NormalizeSpec(longStrangle)); err != nil {
		t.Fatalf("expected long_strangle with profit_pct=2.00 to pass, got: %v", err)
	}

	// Credit-capped structure still rejects profit_pct > 1.0
	badCreditTP := base
	badCreditTP.Exits = []ExitRuleSpec{{Name: "TP150", Trigger: ExitTrigger{Type: "profit_pct", Value: 1.50}, OrderType: "limit"}}
	if err := ValidateSpec(badCreditTP); err == nil {
		t.Fatal("expected bull_put_spread with profit_pct=1.50 to fail validation")
	}
}

func TestAssembleSpec_IronCondorLocksSameExpirationAcrossWings(t *testing.T) {
	spec, err := BuildPreset("iron_condor", PresetOptions{
		Symbols:   []string{"SPY"},
		MinDTE:    5,
		MaxDTE:    7,
		MinDelta:  0.10,
		MaxDelta:  0.25,
		WingWidth: 10,
	})
	if err != nil {
		t.Fatalf("BuildPreset: %v", err)
	}
	now := time.Date(2025, 2, 4, 15, 30, 0, 0, time.UTC)
	chains := map[string][]domain.OptionContract{
		"2025-02-10": {
			{Symbol: "SPY   250210P00578000", Underlying: "SPY", OptionType: "put", Strike: 578, ExpirationDate: "2025-02-10", Bid: 0.34, Ask: 0.36, Volume: 10},
			{Symbol: "SPY   250210P00588000", Underlying: "SPY", OptionType: "put", Strike: 588, ExpirationDate: "2025-02-10", Bid: 1.18, Ask: 1.22, Volume: 10},
			{Symbol: "SPY   250210C00612000", Underlying: "SPY", OptionType: "call", Strike: 612, ExpirationDate: "2025-02-10", Bid: 1.08, Ask: 1.12, Volume: 10},
			{Symbol: "SPY   250210C00622000", Underlying: "SPY", OptionType: "call", Strike: 622, ExpirationDate: "2025-02-10", Bid: 0.24, Ask: 0.26, Volume: 10},
		},
		"2025-02-11": {
			{Symbol: "SPY   250211P00578000", Underlying: "SPY", OptionType: "put", Strike: 578, ExpirationDate: "2025-02-11", Bid: 0.44, Ask: 0.46, Volume: 10},
			{Symbol: "SPY   250211P00588000", Underlying: "SPY", OptionType: "put", Strike: 588, ExpirationDate: "2025-02-11", Bid: 1.38, Ask: 1.42, Volume: 10},
			{Symbol: "SPY   250211C00612000", Underlying: "SPY", OptionType: "call", Strike: 612, ExpirationDate: "2025-02-11", Bid: 1.28, Ask: 1.32, Volume: 10},
			{Symbol: "SPY   250211C00622000", Underlying: "SPY", OptionType: "call", Strike: 622, ExpirationDate: "2025-02-11", Bid: 0.30, Ask: 0.32, Volume: 10},
		},
	}

	cands, err := EvaluateStrategySpec(spec, "SPY", MarketContext{
		Now:             now,
		UnderlyingPrice: 600.0,
		RiskFreeRate:    0.045,
	}, chains)
	if err != nil {
		t.Fatalf("AssembleCandidates: %v", err)
	}
	if len(cands) == 0 {
		t.Fatal("expected at least 1 iron_condor candidate")
	}
	for i, cand := range cands {
		exp0 := cand.Legs[0].Expiration
		for _, leg := range cand.Legs[1:] {
			if leg.Expiration != exp0 {
				t.Fatalf("candidate[%d] mixed expirations across wings: %s vs %s", i, exp0, leg.Expiration)
			}
		}
		if cand.Collateral > 1000.01 {
			t.Fatalf("candidate[%d] unexpected collateral %.2f for $10-wide iron_condor", i, cand.Collateral)
		}
	}
}

func TestEvaluateExitRules_MarketTakeProfitUsesNaturalCost(t *testing.T) {
	mktTP := []ExitRuleSpec{
		{Name: "TP 50%", Trigger: ExitTrigger{Type: "profit_pct", Value: 0.50}, OrderType: "market"},
	}
	limTP := []ExitRuleSpec{
		{Name: "TP 50%", Trigger: ExitTrigger{Type: "profit_pct", Value: 0.50}, OrderType: "limit"},
	}

	// Wide spread / zero-bid snapshot: mid implies 67% profit, but natural close cost is $2.18 (a loss).
	wideState := ExitState{
		EntryNetCredit:   1.77,
		CloseCost:        0.585,
		HasCloseQuote:    true,
		CloseNaturalCost: 2.18,
		HasCloseNatural:  true,
	}
	if dec := EvaluateExitRules(mktTP, wideState); dec.Triggered {
		t.Fatalf("market TP must NOT trigger when natural close cost is a loss, got %+v", dec)
	}
	if dec := EvaluateExitRules(limTP, wideState); !dec.Triggered {
		t.Fatalf("limit TP should still evaluate against CloseCost (mid), got %+v", dec)
	}

	// When natural close cost itself achieves >= 50% profit, market TP triggers normally.
	goodState := ExitState{
		EntryNetCredit:   1.77,
		CloseCost:        0.80,
		HasCloseQuote:    true,
		CloseNaturalCost: 0.85,
		HasCloseNatural:  true,
	}
	if dec := EvaluateExitRules(mktTP, goodState); !dec.Triggered || dec.CloseReason != "auto_tp" {
		t.Fatalf("expected market TP to trigger when natural close achieves >=50%% profit, got %+v", dec)
	}
}

func TestSupportedStructures(t *testing.T) {
	got := SupportedStructures()
	if len(got) != 18 {
		t.Fatalf("expected 18 supported structures, got %d: %v", len(got), got)
	}
	seen := make(map[string]bool, len(got))
	for _, s := range got {
		if s == "" {
			t.Fatalf("empty structure name in SupportedStructures()")
		}
		if seen[s] {
			t.Fatalf("duplicate structure %q in SupportedStructures()", s)
		}
		seen[s] = true
	}
	for _, want := range []string{"csp", "cc", "bull_put_spread", "iron_condor", "iron_butterfly", "calendar_spread", "custom"} {
		if !seen[want] {
			t.Fatalf("missing expected structure %q", want)
		}
	}
}
