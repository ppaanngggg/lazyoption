package app

import (
	"math"
	"testing"

	"lazyoption/internal/store"
)

func TestCompareExperiments_CorrelationAndBlendedAllocation(t *testing.T) {
	svc, st, _ := setupTestAppService(t)

	expA, err := st.CreateExperiment(store.ExperimentRecord{
		Name: "Strat A", FromDate: "2026-01-02", ToDate: "2026-01-08",
		Status: "completed", InitialCash: 100000, InitialEquity: 100000, FinalEquity: 102000,
		TotalReturnPct: 2.0, AnnualizedReturnPct: 10.0, MaxDrawdownPct: 1.96, RiskFreeRate: 0.0, RealizedPL: 2000,
	})
	if err != nil {
		t.Fatal(err)
	}
	expB, err := st.CreateExperiment(store.ExperimentRecord{
		Name: "Strat B", FromDate: "2026-01-02", ToDate: "2026-01-08",
		Status: "completed", InitialCash: 100000, InitialEquity: 100000, FinalEquity: 102000,
		TotalReturnPct: 2.0, AnnualizedReturnPct: 10.0, MaxDrawdownPct: 1.96, RiskFreeRate: 0.0, RealizedPL: 2000,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Perfectly negatively correlated daily swings with positive drift:
	// A: +2%, -1%, +2%, -1% ; B: -1%, +2%, -1%, +2%
	if err := st.SaveExperimentEquityPoints(expA.ID, []store.EquityPointRecord{
		{Timestamp: "2026-01-02T21:00:00Z", TotalEquity: 102000},
		{Timestamp: "2026-01-05T21:00:00Z", TotalEquity: 100980},
		{Timestamp: "2026-01-06T21:00:00Z", TotalEquity: 102999.6},
		{Timestamp: "2026-01-07T21:00:00Z", TotalEquity: 101969.604},
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveExperimentEquityPoints(expB.ID, []store.EquityPointRecord{
		{Timestamp: "2026-01-02T21:00:00Z", TotalEquity: 99000},
		{Timestamp: "2026-01-05T21:00:00Z", TotalEquity: 100980},
		{Timestamp: "2026-01-06T21:00:00Z", TotalEquity: 99970.2},
		{Timestamp: "2026-01-07T21:00:00Z", TotalEquity: 101969.604},
	}); err != nil {
		t.Fatal(err)
	}

	res, err := svc.CompareExperiments(CompareExperimentsInput{
		IDs:     []int64{expA.ID, expB.ID},
		Weights: []float64{50, 50},
		Capital: 200000,
	})
	if err != nil {
		t.Fatalf("CompareExperiments: %v", err)
	}
	if len(res.Items) != 2 {
		t.Fatalf("items = %d, want 2", len(res.Items))
	}
	if res.Items[0].Weight != 0.5 || res.Items[0].AllocatedCapital != 100000 {
		t.Fatalf("item[0] allocation = %.2f / %.2f, want 0.5 / 100000", res.Items[0].Weight, res.Items[0].AllocatedCapital)
	}
	if math.Abs(res.Correlation.Matrix[0][1]-(-1.0)) > 1e-3 {
		t.Fatalf("corr(A,B) = %.4f, want -1.000", res.Correlation.Matrix[0][1])
	}
	if res.Correlation.OverlapDays[0][1] != 4 {
		t.Fatalf("overlap days = %d, want 4", res.Correlation.OverlapDays[0][1])
	}
	// Equal blend of +2% and -1% every day = +0.5% every day -> 0% drawdown!
	if res.Blended.MaxDrawdownPct != 0 {
		t.Fatalf("blended MaxDrawdownPct = %.4f, want 0", res.Blended.MaxDrawdownPct)
	}
	if res.Blended.TotalReturnPct <= 1.9 || res.Blended.TotalReturnPct >= 2.1 {
		t.Fatalf("blended TotalReturnPct = %.2f, want ~2.02", res.Blended.TotalReturnPct)
	}
	if len(res.Series) != 4 {
		t.Fatalf("series len = %d, want 4", len(res.Series))
	}
}

func TestCompareExperiments_Validation(t *testing.T) {
	svc, st, _ := setupTestAppService(t)
	running, err := st.CreateExperiment(store.ExperimentRecord{
		Name: "Running", FromDate: "2026-01-02", ToDate: "2026-01-08", Status: "running",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CompareExperiments(CompareExperimentsInput{IDs: []int64{1}}); err == nil {
		t.Fatalf("expected error for <2 IDs")
	}
	if _, err := svc.CompareExperiments(CompareExperimentsInput{IDs: []int64{1, 1}}); err == nil {
		t.Fatalf("expected error for duplicate IDs")
	}
	if _, err := svc.CompareExperiments(CompareExperimentsInput{IDs: []int64{1, 2}, Weights: []float64{1}}); err == nil {
		t.Fatalf("expected error for mismatched weights length")
	}
	if _, err := svc.CompareExperiments(CompareExperimentsInput{IDs: []int64{running.ID, 999}}); err == nil {
		t.Fatalf("expected error for non-completed experiment")
	}
}
