package engine

import (
	"math"
	"testing"
	"time"
)

func makeIntradayMomentumBars(openT time.Time, count int) []IntradayBar {
	bars := make([]IntradayBar, 0, count)
	for i := 0; i < count; i++ {
		open := 100.0 + float64(i)*0.1
		bars = append(bars, IntradayBar{
			Timestamp: openT.Add(time.Duration(i) * time.Minute),
			Open:      open,
			High:      open + 0.1,
			Low:       open - 0.1,
			Close:     open + 0.05,
			Volume:    1000,
		})
	}
	return bars
}

func TestMarketSnapshot_IntradayMomentumMetrics(t *testing.T) {
	loc := nyLocation()
	openT := time.Date(2026, 6, 10, 9, 30, 0, 0, loc)
	now := time.Date(2026, 6, 10, 10, 5, 0, 0, loc)
	bars := makeIntradayMomentumBars(openT, 35)
	snap := NewMarketSnapshot("SPY", now, 103.0, 99.0, openT, bars, nil, 0.045)
	snap.SessionOpenPrice = 100.0
	snap.SnapshotVWAP = 101.5

	// session_move_pct = (103 - 100) / 100 = 0.03
	move, ok := snap.SessionMovePct()
	if !ok || math.Abs(move-0.03) > 1e-9 {
		t.Fatalf("SessionMovePct() = (%v, %v), want (0.03, true)", move, ok)
	}

	// rolling_return_pct(15m) at 10:05 uses the latest completed bar ending <= 09:50,
	// i.e. the bar starting at 09:49 (i=19), whose close is 101.95.
	roll15, ok := snap.RollingReturnPct(15)
	want15 := (103.0 - 101.95) / 101.95
	if !ok || math.Abs(roll15-want15) > 1e-9 {
		t.Fatalf("RollingReturnPct(15) = (%v, %v), want (%v, true)", roll15, ok, want15)
	}

	// rolling_return_pct(30m) at 10:05 uses bar starting 09:34 (i=4), close 100.45.
	roll30, ok := snap.RollingReturnPct(30)
	want30 := (103.0 - 100.45) / 100.45
	if !ok || math.Abs(roll30-want30) > 1e-9 {
		t.Fatalf("RollingReturnPct(30) = (%v, %v), want (%v, true)", roll30, ok, want30)
	}

	// Insufficient bars for the requested window fails closed.
	earlyBars := makeIntradayMomentumBars(openT, 5)
	earlyNow := time.Date(2026, 6, 10, 9, 36, 0, 0, loc)
	earlySnap := NewMarketSnapshot("SPY", earlyNow, 100.5, 99.0, openT, earlyBars, nil, 0.045)
	if v, ok := earlySnap.RollingReturnPct(30); ok {
		t.Fatalf("RollingReturnPct(30) with insufficient bars = (%v, true), want false", v)
	}

	// DistanceFromVWAP = |103 - 101.5| / 101.5
	dist, ok := snap.DistanceFromVWAP()
	wantDist := 1.5 / 101.5
	if !ok || math.Abs(dist-wantDist) > 1e-9 {
		t.Fatalf("DistanceFromVWAP() = (%v, %v), want (%v, true)", dist, ok, wantDist)
	}

	// range_to_em: session high 103.5 (i=34 high) - session low 99.9 (i=0 low) = 3.6.
	// expected move pct 0.01 at spot 103 -> dollar expected move 1.03.
	snap.ivReady = true
	snap.atmIV = 0.20
	snap.emPct = 0.01
	ratio, ok := snap.RangeToExpectedMove()
	wantRatio := 3.6 / 1.03
	if !ok || math.Abs(ratio-wantRatio) > 1e-9 {
		t.Fatalf("RangeToExpectedMove() = (%v, %v), want (%v, true)", ratio, ok, wantRatio)
	}
}

func TestEvaluateFilters_IntradayMomentum(t *testing.T) {
	loc := nyLocation()
	openT := time.Date(2026, 6, 10, 9, 30, 0, 0, loc)
	now := time.Date(2026, 6, 10, 10, 5, 0, 0, loc)
	bars := makeIntradayMomentumBars(openT, 35)
	snap := NewMarketSnapshot("SPY", now, 103.0, 99.0, openT, bars, nil, 0.045)
	snap.SessionOpenPrice = 100.0
	snap.SnapshotVWAP = 101.5
	snap.ivReady = true
	snap.atmIV = 0.20
	snap.emPct = 0.01

	cases := []struct {
		name    string
		filter  FilterSpec
		want    bool
		reason  string
		prepare func(*MarketSnapshot)
	}{
		{
			name:   "session move passes within bounds",
			filter: FilterSpec{Type: "intraday_momentum", Metric: "session_move_pct", Min: 0.02, Max: 0.04, HasMin: true, HasMax: true},
			want:   true,
		},
		{
			name:   "session move blocked above max",
			filter: FilterSpec{Type: "intraday_momentum", Metric: "session_move_pct", Max: 0.02, HasMax: true},
			want:   false,
		},
		{
			name:   "rolling return passes within bounds",
			filter: FilterSpec{Type: "intraday_momentum", Metric: "rolling_return_pct", WindowMin: 15, Min: 0.01, Max: 0.011, HasMin: true, HasMax: true},
			want:   true,
		},
		{
			name:   "rolling return blocked below min",
			filter: FilterSpec{Type: "intraday_momentum", Metric: "rolling_return_pct", WindowMin: 30, Min: 0.03, HasMin: true},
			want:   false,
		},
		{
			name:   "range to em passes below max",
			filter: FilterSpec{Type: "intraday_momentum", Metric: "range_to_em", Max: 3.6, HasMax: true},
			want:   true,
		},
		{
			name:   "range to em blocked above max",
			filter: FilterSpec{Type: "intraday_momentum", Metric: "range_to_em", Max: 3.4, HasMax: true},
			want:   false,
		},
		{
			name:   "range to em unavailable fails closed",
			filter: FilterSpec{Type: "intraday_momentum", Metric: "range_to_em", Max: 10, HasMax: true},
			want:   false,
			prepare: func(s *MarketSnapshot) {
				s.ivReady = true
				s.atmIV = 0.2
				s.emPct = 0
			},
		},
		{
			name:   "rolling return unavailable without bars fails closed",
			filter: FilterSpec{Type: "intraday_momentum", Metric: "rolling_return_pct", WindowMin: 15, Max: 1, HasMax: true},
			want:   false,
			prepare: func(s *MarketSnapshot) {
				s.CompletedBars = nil
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cp := *snap
			if tc.prepare != nil {
				tc.prepare(&cp)
			}
			got, reason := EvaluateFilters([]FilterSpec{tc.filter}, &cp)
			if got != tc.want {
				t.Fatalf("EvaluateFilters(%+v) = (%v, %q), want %v", tc.filter, got, reason, tc.want)
			}
		})
	}
}

func TestEvaluateFilters_TrendVWAPDistance(t *testing.T) {
	loc := nyLocation()
	now := time.Date(2026, 6, 10, 10, 5, 0, 0, loc)
	snap := NewMarketSnapshot("SPY", now, 103.0, 99.0, now, nil, nil, 0.045)
	snap.SnapshotVWAP = 101.5 // distance = 1.5 / 101.5 ~= 0.01478

	// Legacy behavior: no distance bounds still only checks above/below.
	if ok, reason := EvaluateFilters([]FilterSpec{{Type: "trend", Indicator: "vwap", Relation: "above"}}, snap); !ok {
		t.Fatalf("legacy VWAP trend filter failed: %s", reason)
	}
	if ok, reason := EvaluateFilters([]FilterSpec{
		{Type: "trend", Indicator: "vwap", Relation: "above", MaxDistance: 0.02, HasMaxDistance: true},
	}, snap); !ok {
		t.Fatalf("VWAP trend with max_distance=0.02 should pass: %s", reason)
	}
	if ok, _ := EvaluateFilters([]FilterSpec{
		{Type: "trend", Indicator: "vwap", Relation: "above", MaxDistance: 0.01, HasMaxDistance: true},
	}, snap); ok {
		t.Fatal("VWAP trend with max_distance=0.01 should fail when distance ~= 0.0148")
	}
	if ok, _ := EvaluateFilters([]FilterSpec{
		{Type: "trend", Indicator: "vwap", Relation: "above", MinDistance: 0.02, HasMinDistance: true},
	}, snap); ok {
		t.Fatal("VWAP trend with min_distance=0.02 should fail when distance ~= 0.0148")
	}
}

func validFilterTestSpec(filters []FilterSpec) StrategySpec {
	return StrategySpec{
		Symbols:  []string{"SPY"},
		Schedule: ScheduleSpec{Mode: "fixed_times", FixedTimes: []string{"10:00"}},
		Filters:  filters,
		Legs: []LegSpec{{
			ID:       "short_put",
			Side:     "sell",
			Right:    "put",
			DTE:      DTERange{Min: 1, Max: 7},
			Selector: LegSelector{Mode: "delta", MinDelta: 0.1, MaxDelta: 0.3},
		}},
		Sizing: SizingSpec{Mode: "fixed", Quantity: 1},
		Entry:  EntrySpec{OrderType: "limit", ValuationMode: ValuationMid},
	}
}

func TestValidateSpec_IntradayMomentumAndVWAPDistance(t *testing.T) {
	// Valid intraday_momentum metrics.
	for _, metric := range []string{"session_move_pct", "rolling_return_pct", "range_to_em"} {
		spec := validFilterTestSpec([]FilterSpec{{
			Type: "intraday_momentum", Metric: metric, WindowMin: 15, Min: 0.1, HasMin: true, Max: 1.0, HasMax: true,
		}})
		if err := ValidateSpec(spec); err != nil {
			t.Fatalf("expected valid intraday_momentum metric %q, got: %v", metric, err)
		}
	}

	// rolling_return_pct defaults window_min to 30 when omitted.
	norm := NormalizeSpec(validFilterTestSpec([]FilterSpec{{
		Type: "intraday_momentum", Metric: "rolling_return_pct", Max: 0.02, HasMax: true,
	}}))
	if norm.Filters[0].WindowMin != 30 {
		t.Fatalf("rolling_return_pct default window_min = %d, want 30", norm.Filters[0].WindowMin)
	}

	badCases := []StrategySpec{
		validFilterTestSpec([]FilterSpec{{Type: "intraday_momentum", Metric: "unknown", Max: 1, HasMax: true}}),
		validFilterTestSpec([]FilterSpec{{Type: "intraday_momentum", Metric: "session_move_pct"}}),
		validFilterTestSpec([]FilterSpec{{Type: "intraday_momentum", Metric: "session_move_pct", Min: 0.05, Max: 0.01, HasMin: true, HasMax: true}}),
		validFilterTestSpec([]FilterSpec{{Type: "intraday_momentum", Metric: "rolling_return_pct", WindowMin: 500, Max: 0.05, HasMax: true}}),
		validFilterTestSpec([]FilterSpec{{Type: "trend", Indicator: "vwap", Relation: "above", MinDistance: -0.01, HasMinDistance: true}}),
		validFilterTestSpec([]FilterSpec{{Type: "trend", Indicator: "vwap", Relation: "above", MinDistance: 0.02, MaxDistance: 0.01, HasMinDistance: true, HasMaxDistance: true}}),
		validFilterTestSpec([]FilterSpec{{Type: "gap", Max: 0.02, HasMax: true, MaxDistance: 0.01, HasMaxDistance: true}}),
	}
	for i, spec := range badCases {
		if err := ValidateSpec(spec); err == nil {
			t.Fatalf("badCases[%d]: expected validation error for %+v", i, spec.Filters)
		}
	}

	// Trend distance bounds are valid and legacy trend filters remain valid without bounds.
	if err := ValidateSpec(validFilterTestSpec([]FilterSpec{
		{Type: "trend", Indicator: "vwap", Relation: "above", MinDistance: 0.001, MaxDistance: 0.01, HasMinDistance: true, HasMaxDistance: true},
	})); err != nil {
		t.Fatalf("expected valid VWAP trend distance bounds, got: %v", err)
	}
	if err := ValidateSpec(validFilterTestSpec([]FilterSpec{
		{Type: "trend", Indicator: "vwap", Relation: "below"},
	})); err != nil {
		t.Fatalf("expected legacy VWAP trend filter to stay valid, got: %v", err)
	}

	// Explicit zero lower bound flag is preserved by NormalizeSpec.
	zeroMin := NormalizeSpec(validFilterTestSpec([]FilterSpec{{
		Type: "trend", Indicator: "vwap", Relation: "above", HasMinDistance: true, MinDistance: 0,
	}}))
	if !zeroMin.Filters[0].HasMinDistance || zeroMin.Filters[0].MinDistance != 0 {
		t.Fatalf("expected has_min_distance=true with min_distance=0 to be preserved, got %+v", zeroMin.Filters[0])
	}
}
