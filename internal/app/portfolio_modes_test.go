package app

import (
	"math"
	"testing"

	"lazyoption/internal/settings"
	"lazyoption/internal/store"
)

func seedMarginExp(t *testing.T, st store.Store, name string, initial, peak float64, dates []string, equities []float64) store.ExperimentRecord {
	t.Helper()
	rec, err := st.CreateExperiment(store.ExperimentRecord{
		Name: name, Status: "completed", FromDate: dates[0], ToDate: dates[len(dates)-1],
		InitialCash: initial, InitialEquity: initial, FinalEquity: equities[len(equities)-1],
		RealizedPL: equities[len(equities)-1] - initial, HasExtendedMetrics: true, SizingMode: "fixed", PeakCollateral: peak,
	})
	if err != nil {
		t.Fatalf("CreateExperiment(%s): %v", name, err)
	}
	pts := make([]store.EquityPointRecord, len(dates))
	for i, d := range dates {
		pts[i] = store.EquityPointRecord{Timestamp: d + "T20:00:00Z", TotalEquity: equities[i], TotalCash: equities[i], OptionBP: equities[i]}
	}
	if err := st.SaveExperimentEquityPoints(rec.ID, pts); err != nil {
		t.Fatalf("SaveExperimentEquityPoints: %v", err)
	}
	return rec
}

func newPortfolioTestService(t *testing.T) (*Service, store.Store) {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	cfg, err := settings.NewManager(st)
	if err != nil {
		t.Fatalf("settings.NewManager: %v", err)
	}
	return New(st, cfg), st
}

func TestCompareExperiments_MarginNormalizedInvariantToInitialCash(t *testing.T) {
	dates := []string{"2026-01-02", "2026-01-05", "2026-01-06", "2026-01-07"}
	pl := []float64{200, 100, 400, 400}
	mk := func(initial float64) []float64 {
		out := make([]float64, len(pl))
		for i, v := range pl {
			out[i] = initial + v
		}
		return out
	}

	svcA, stA := newPortfolioTestService(t)
	a1 := seedMarginExp(t, stA, "A", 100000, 500, dates, mk(100000))
	a2 := seedMarginExp(t, stA, "B", 100000, 1000, dates, mk(100000))
	resA, err := svcA.CompareExperiments(CompareExperimentsInput{IDs: []int64{a1.ID, a2.ID}, Capital: 50000})
	if err != nil {
		t.Fatalf("compare A: %v", err)
	}

	svcB, stB := newPortfolioTestService(t)
	b1 := seedMarginExp(t, stB, "A", 10000, 500, dates, mk(10000))
	b2 := seedMarginExp(t, stB, "B", 10000, 1000, dates, mk(10000))
	resB, err := svcB.CompareExperiments(CompareExperimentsInput{IDs: []int64{b1.ID, b2.ID}, Capital: 50000})
	if err != nil {
		t.Fatalf("compare B: %v", err)
	}

	if resA.AllocationMode != AllocationModeMarginNormalized {
		t.Fatalf("expected auto margin_normalized, got %q", resA.AllocationMode)
	}
	if resA.Blended.TotalReturnPct != resB.Blended.TotalReturnPct || resA.Blended.SharpeRatio != resB.Blended.SharpeRatio ||
		resA.Blended.MaxDrawdownPct != resB.Blended.MaxDrawdownPct {
		t.Fatalf("metrics depend on InitialCash: A=%+v B=%+v", resA.Blended, resB.Blended)
	}
	if got := resA.Items[0].ImpliedLots; math.Abs(got-50) > 1e-6 {
		t.Fatalf("implied lots item0 = %v, want 50", got)
	}
	if got := resA.Items[1].ImpliedLots; math.Abs(got-25) > 1e-6 {
		t.Fatalf("implied lots item1 = %v, want 25", got)
	}
}

func TestCompareExperiments_MarginNormalizedLegacyFallbackAndError(t *testing.T) {
	svc, st := newPortfolioTestService(t)
	dates := []string{"2026-01-02", "2026-01-05", "2026-01-06"}
	legacy := seedCompletedExp(t, st, "Legacy", 100000, dates, []float64{100100, 100200, 100300})
	modern := seedMarginExp(t, st, "Modern", 100000, 500, dates, []float64{100100, 100200, 100300})

	res, err := svc.CompareExperiments(CompareExperimentsInput{IDs: []int64{legacy.ID, modern.ID}})
	if err != nil || res.AllocationMode != AllocationModeAccountEquity {
		t.Fatalf("expected auto fallback to account_equity, got mode=%q err=%v", res.AllocationMode, err)
	}
	if _, err := svc.CompareExperiments(CompareExperimentsInput{IDs: []int64{legacy.ID, modern.ID}, AllocationMode: AllocationModeMarginNormalized}); err == nil {
		t.Fatal("expected error for explicit margin_normalized with legacy experiment")
	}
}

func TestCompareExperiments_LotMultipliers(t *testing.T) {
	svc, st := newPortfolioTestService(t)
	dates := []string{"2026-01-02", "2026-01-05", "2026-01-06"}
	a := seedMarginExp(t, st, "A", 100000, 500, dates, []float64{100100, 100300, 100200})
	b := seedMarginExp(t, st, "B", 100000, 1000, dates, []float64{100050, 100050, 100250})
	res, err := svc.CompareExperiments(CompareExperimentsInput{
		IDs: []int64{a.ID, b.ID}, AllocationMode: AllocationModeLotMultipliers,
		LotMultipliers: []float64{2, 1}, Capital: 20000,
	})
	if err != nil {
		t.Fatalf("lot_multipliers compare: %v", err)
	}
	// Daily P&L: A=[100,200,-100]*2, B=[50,0,200]*1 -> total = 2*200 + 250 = 650.
	if math.Abs(res.Blended.NetPL-650) > 1e-6 {
		t.Fatalf("NetPL = %v, want 650", res.Blended.NetPL)
	}
	if math.Abs(res.Blended.EstimatedPeakMargin-2000) > 1e-6 || math.Abs(res.Blended.MarginUtilizationPct-10) > 1e-6 {
		t.Fatalf("margin: peak=%v util=%v", res.Blended.EstimatedPeakMargin, res.Blended.MarginUtilizationPct)
	}
	if _, err := svc.CompareExperiments(CompareExperimentsInput{IDs: []int64{a.ID, b.ID}, AllocationMode: AllocationModeLotMultipliers, LotMultipliers: []float64{1}}); err == nil {
		t.Fatal("expected error for mismatched lot_multipliers length")
	}
}

func TestQueryPortfolios_SortAndAllocationMode(t *testing.T) {
	svc, st := newPortfolioTestService(t)
	dates := []string{"2026-01-02", "2026-01-05", "2026-01-06", "2026-01-07"}
	a := seedMarginExp(t, st, "A", 100000, 500, dates, []float64{100100, 100300, 100200, 100500})
	b := seedMarginExp(t, st, "B", 100000, 1000, dates, []float64{100000, 100050, 100100, 100150})
	p1, err := svc.CreatePortfolio(CreatePortfolioInput{Name: "P1", ExperimentIDs: []int64{a.ID, b.ID}})
	if err != nil {
		t.Fatalf("create p1: %v", err)
	}
	if p1.AllocationMode != AllocationModeMarginNormalized {
		t.Fatalf("p1 mode = %q", p1.AllocationMode)
	}
	if _, err := svc.CreatePortfolio(CreatePortfolioInput{Name: "P2", ExperimentIDs: []int64{a.ID, b.ID}, AllocationMode: AllocationModeAccountEquity}); err != nil {
		t.Fatalf("create p2: %v", err)
	}
	list, err := svc.QueryPortfolios(store.PortfolioListQuery{SortBy: "total_return_pct", SortDir: "desc"})
	if err != nil || len(list) != 2 {
		t.Fatalf("QueryPortfolios = %+v err=%v", list, err)
	}
	if list[0].Summary.TotalReturnPct < list[1].Summary.TotalReturnPct {
		t.Fatalf("not sorted desc by total_return_pct: %+v", list)
	}
}
