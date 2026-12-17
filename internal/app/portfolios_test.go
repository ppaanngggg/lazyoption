package app

import (
	"math"
	"testing"
	"time"

	"lazyoption/internal/marketdata"
	"lazyoption/internal/settings"
	"lazyoption/internal/store"
)

// fakeBenchmarkCacheStore is a minimal offline CacheStore serving deterministic underlying bars for tests.
type fakeBenchmarkCacheStore struct {
	bars map[string]map[string][]marketdata.UnderlyingBar // symbol -> date -> bars
}

func (f *fakeBenchmarkCacheStore) Name() string { return "fake-benchmark" }
func (f *fakeBenchmarkCacheStore) WriteUnderlyingBars(symbol, date string, rows []marketdata.UnderlyingBar) (int64, error) {
	return 0, nil
}
func (f *fakeBenchmarkCacheStore) WriteOptionDefinitions(symbol, date string, defs []marketdata.OptionDefinition) (int64, error) {
	return 0, nil
}
func (f *fakeBenchmarkCacheStore) WriteOptionExpirationQuotes(symbol, date, expiration string, rows []marketdata.OptionQuote) (int64, error) {
	return 0, nil
}
func (f *fakeBenchmarkCacheStore) HasUnderlying(symbol, date string) bool {
	if byDate, ok := f.bars[symbol]; ok {
		_, exists := byDate[date]
		return exists
	}
	return false
}
func (f *fakeBenchmarkCacheStore) HasOptionDefinitions(symbol, date string) bool { return false }
func (f *fakeBenchmarkCacheStore) HasOptionExpiration(symbol, date, expiration string) bool {
	return false
}
func (f *fakeBenchmarkCacheStore) ReadUnderlyingBars(symbol, date string) ([]marketdata.UnderlyingBar, error) {
	if byDate, ok := f.bars[symbol]; ok {
		return byDate[date], nil
	}
	return nil, nil
}
func (f *fakeBenchmarkCacheStore) ReadOptionDefinitions(symbol, date string) ([]marketdata.OptionDefinition, error) {
	return nil, nil
}
func (f *fakeBenchmarkCacheStore) ReadOptionExpirationQuotes(symbol, date, expiration string) ([]marketdata.OptionQuote, error) {
	return nil, nil
}
func (f *fakeBenchmarkCacheStore) ListOptionExpirations(symbol, date string) ([]string, error) {
	return nil, nil
}
func (f *fakeBenchmarkCacheStore) WriteIndexDailyCloses(series string, rows []marketdata.IndexDailyClose) (int64, error) {
	return 0, nil
}
func (f *fakeBenchmarkCacheStore) ReadIndexDailyCloses(series string) ([]marketdata.IndexDailyClose, error) {
	return nil, nil
}
func (f *fakeBenchmarkCacheStore) ListSymbols() ([]string, error) { return nil, nil }
func (f *fakeBenchmarkCacheStore) ListTimestamps(from, to time.Time) ([]time.Time, error) {
	return nil, nil
}
func (f *fakeBenchmarkCacheStore) Stats() (marketdata.Stats, error) { return marketdata.Stats{}, nil }
func (f *fakeBenchmarkCacheStore) Inventory() (marketdata.Inventory, error) {
	return marketdata.Inventory{}, nil
}
func (f *fakeBenchmarkCacheStore) DeletePartitions(symbol, fromDate, toDate string) (marketdata.DeleteResult, error) {
	return marketdata.DeleteResult{}, nil
}
func (f *fakeBenchmarkCacheStore) Clear() error                      { return nil }
func (f *fakeBenchmarkCacheStore) CleanStaleTempFiles() (int, error) { return 0, nil }

func seedBenchmarkDay(cache *fakeBenchmarkCacheStore, symbol, date string, openPx, closePx float64) {
	if cache.bars == nil {
		cache.bars = make(map[string]map[string][]marketdata.UnderlyingBar)
	}
	if cache.bars[symbol] == nil {
		cache.bars[symbol] = make(map[string][]marketdata.UnderlyingBar)
	}
	cache.bars[symbol][date] = []marketdata.UnderlyingBar{
		{TsNs: 1000, Open: openPx, High: math.Max(openPx, closePx), Low: math.Min(openPx, closePx), Close: openPx},
		{TsNs: 2000, Open: openPx, High: math.Max(openPx, closePx), Low: math.Min(openPx, closePx), Close: closePx},
	}
}

func seedCompletedExp(t *testing.T, st store.Store, name string, initial float64, dates []string, equities []float64) store.ExperimentRecord {
	t.Helper()
	rec, err := st.CreateExperiment(store.ExperimentRecord{
		Name:           name,
		Status:         "completed",
		FromDate:       dates[0],
		ToDate:         dates[len(dates)-1],
		InitialCash:    initial,
		InitialEquity:  initial,
		FinalEquity:    equities[len(equities)-1],
		RealizedPL:     equities[len(equities)-1] - initial,
		TotalReturnPct: ((equities[len(equities)-1] - initial) / initial) * 100,
	})
	if err != nil {
		t.Fatalf("CreateExperiment(%s): %v", name, err)
	}
	pts := make([]store.EquityPointRecord, len(dates))
	for i, d := range dates {
		pts[i] = store.EquityPointRecord{
			Timestamp:   d + "T20:00:00Z",
			TotalEquity: equities[i],
			TotalCash:   equities[i],
			OptionBP:    equities[i],
		}
	}
	if err := st.SaveExperimentEquityPoints(rec.ID, pts); err != nil {
		t.Fatalf("SaveExperimentEquityPoints(%s): %v", name, err)
	}
	return rec
}

func TestPortfolio_BenchmarkBetaAlphaAndInverseVol(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()
	cfg, err := settings.NewManager(st)
	if err != nil {
		t.Fatalf("settings.NewManager: %v", err)
	}
	svc := New(st, cfg)

	// Seed deterministic SPY benchmark daily returns: +2%, -2%, +1%, -1.5%, +2%
	dates := []string{"2026-01-02", "2026-01-05", "2026-01-06", "2026-01-07", "2026-01-08"}
	spyRets := []float64{0.02, -0.02, 0.01, -0.015, 0.02}
	cache := &fakeBenchmarkCacheStore{}
	px := 500.0
	for i, d := range dates {
		nextPx := px * (1.0 + spyRets[i])
		seedBenchmarkDay(cache, "SPY", d, px, nextPx)
		// Also seed QQQ with 1.5x SPY moves for benchmark override test.
		seedBenchmarkDay(cache, "QQQ", d, 400.0, 400.0*(1.0+spyRets[i]*1.5))
		px = nextPx
	}
	svc.SetMarketDataCacheStore(cache)

	// Exp A: exact 0.5 * SPY + 0.001 daily alpha (low vol)
	// Exp B: exact 1.5 * SPY (high vol -> should get lower weight in inverse_vol)
	eqA := make([]float64, len(dates))
	eqB := make([]float64, len(dates))
	a, b := 100000.0, 100000.0
	for i, r := range spyRets {
		a *= 1.0 + (0.5*r + 0.001)
		b *= 1.0 + (1.5 * r)
		eqA[i] = a
		eqB[i] = b
	}
	expA := seedCompletedExp(t, st, "LowVol Alpha", 100000, dates, eqA)
	expB := seedCompletedExp(t, st, "HighBeta", 100000, dates, eqB)

	// 1. Create equal-weight portfolio -> blended daily ret = 1.0 * SPY + 0.0005 -> Beta should be ~1.000, DownsideBeta ~1.000, Alpha ~ +12.6%
	pEqual, err := svc.CreatePortfolio(CreatePortfolioInput{
		Name:            "Equal SPY Blend",
		Notes:           "50/50 baseline",
		ExperimentIDs:   []int64{expA.ID, expB.ID},
		WeightingMode:   WeightingModeEqual,
		DateAlignment:   DateAlignmentOverlap,
		BenchmarkSymbol: "SPY",
		Capital:         100000,
	})
	if err != nil {
		t.Fatalf("CreatePortfolio equal: %v", err)
	}
	if pEqual.Summary.Benchmark == nil || !pEqual.Summary.Benchmark.Available {
		t.Fatalf("expected benchmark available, got %+v", pEqual.Summary.Benchmark)
	}
	if pEqual.Summary.Benchmark.Beta == nil || math.Abs(*pEqual.Summary.Benchmark.Beta-1.0) > 0.01 {
		t.Fatalf("expected blended Beta ~ 1.0, got %+v", pEqual.Summary.Benchmark.Beta)
	}
	if pEqual.Summary.Benchmark.DownsideBeta == nil || math.Abs(*pEqual.Summary.Benchmark.DownsideBeta-1.0) > 0.01 {
		t.Fatalf("expected DownsideBeta ~ 1.0, got %+v", pEqual.Summary.Benchmark.DownsideBeta)
	}
	// Daily alpha = 0.0005 -> annualized = 0.0005 * 252 * 100 = 12.6%
	if pEqual.Summary.Benchmark.AlphaPct == nil || math.Abs(*pEqual.Summary.Benchmark.AlphaPct-12.6) > 0.2 {
		t.Fatalf("expected AlphaPct ~ 12.6, got %+v", pEqual.Summary.Benchmark.AlphaPct)
	}
	// Stress days: -2% and -1.5% => 2 days
	if pEqual.Summary.Benchmark.StressDayCount != 2 {
		t.Fatalf("expected StressDayCount=2, got %d", pEqual.Summary.Benchmark.StressDayCount)
	}
	// Risk contributions should sum to ~100%
	rcSum := pEqual.Items[0].RiskContributionPct + pEqual.Items[1].RiskContributionPct
	if math.Abs(rcSum-100.0) > 0.5 {
		t.Fatalf("expected risk contribution sum ~100%%, got %.2f (%+v)", rcSum, pEqual.Items)
	}

	// 2. Inverse-volatility portfolio: Exp A has 1/3 the vol of Exp B -> weight A should be ~0.75, weight B ~0.25
	pInvVol, err := svc.CreatePortfolio(CreatePortfolioInput{
		Name:            "InvVol Blend",
		ExperimentIDs:   []int64{expA.ID, expB.ID},
		WeightingMode:   WeightingModeInverseVol,
		BenchmarkSymbol: "SPY",
	})
	if err != nil {
		t.Fatalf("CreatePortfolio inverse_vol: %v", err)
	}
	if math.Abs(pInvVol.Items[0].Weight-0.75) > 0.02 || math.Abs(pInvVol.Items[1].Weight-0.25) > 0.02 {
		t.Fatalf("expected inverse_vol weights ~0.75/0.25, got %.4f/%.4f", pInvVol.Items[0].Weight, pInvVol.Items[1].Weight)
	}

	// 3. Portfolio survives deletion of underlying experiment (self-contained snapshot)
	if err := svc.DeleteExperiment(expA.ID); err != nil {
		t.Fatalf("DeleteExperiment: %v", err)
	}
	got, err := svc.GetPortfolio(pEqual.ID, "")
	if err != nil || got.Name != "Equal SPY Blend" || len(got.EquityCurve) != 5 {
		t.Fatalf("GetPortfolio after deleting underlying exp = (%+v, %v)", got, err)
	}

	// 4. On-the-fly benchmark override to QQQ (no DB mutation)
	gotQQQ, err := svc.GetPortfolio(pEqual.ID, "QQQ")
	if err != nil || gotQQQ.BenchmarkSymbol != "QQQ" || gotQQQ.Summary.Benchmark == nil || !gotQQQ.Summary.Benchmark.Available {
		t.Fatalf("GetPortfolio QQQ override = %+v (err=%v)", gotQQQ.Summary.Benchmark, err)
	}

	// 5. ListPortfolios is lightweight and returns newest first
	list, err := svc.ListPortfolios(20)
	if err != nil || len(list) != 2 || list[0].ID != pInvVol.ID || list[0].EquityCurvePoints != 5 {
		t.Fatalf("ListPortfolios = %+v (err=%v)", list, err)
	}

	// 6. ComparePortfolios compares pEqual vs pInvVol
	cmp, err := svc.ComparePortfolios(ComparePortfoliosInput{
		IDs:             []int64{pEqual.ID, pInvVol.ID},
		DateAlignment:   DateAlignmentOverlap,
		BenchmarkSymbol: "SPY",
	})
	if err != nil {
		t.Fatalf("ComparePortfolios: %v", err)
	}
	if len(cmp.Items) != 2 || cmp.TradingDays != 5 || len(cmp.Series) != 5 {
		t.Fatalf("unexpected ComparePortfolios result: %+v", cmp)
	}
	if cmp.Correlation.Matrix[0][1] < 0.99 {
		t.Fatalf("expected high correlation between both blends, got %.3f", cmp.Correlation.Matrix[0][1])
	}

	// 7. DeletePortfolio removes it cleanly
	if err := svc.DeletePortfolio(pEqual.ID); err != nil {
		t.Fatalf("DeletePortfolio: %v", err)
	}
	if _, err := svc.GetPortfolio(pEqual.ID, ""); err != ErrNotFound {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}
}

func TestCompareExperiments_DateAlignmentOverlapVsUnion(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()
	cfg, err := settings.NewManager(st)
	if err != nil {
		t.Fatalf("settings.NewManager: %v", err)
	}
	svc := New(st, cfg)

	// Exp A: 5 days (2026-01-02 .. 2026-01-08)
	// Exp B: 3 days (2026-01-06 .. 2026-01-08) -> overlap is 3 days, A has 2 truncated days.
	expA := seedCompletedExp(t, st, "Long Span", 100000,
		[]string{"2026-01-02", "2026-01-05", "2026-01-06", "2026-01-07", "2026-01-08"},
		[]float64{101000, 102000, 103020, 104050.2, 105090.702},
	)
	expB := seedCompletedExp(t, st, "Short Span", 100000,
		[]string{"2026-01-06", "2026-01-07", "2026-01-08"},
		[]float64{102000, 104040, 106120.8},
	)
	// Disjoint experiment
	expC := seedCompletedExp(t, st, "Disjoint", 100000,
		[]string{"2026-02-02", "2026-02-03"},
		[]float64{100500, 101000},
	)

	// Default overlap alignment: only 3 trading days, A truncated by 2 days, B by 0 days.
	overlapRes, err := svc.CompareExperiments(CompareExperimentsInput{
		IDs: []int64{expA.ID, expB.ID},
	})
	if err != nil {
		t.Fatalf("CompareExperiments overlap: %v", err)
	}
	if overlapRes.DateAlignment != DateAlignmentOverlap || overlapRes.Blended.TradingDays != 3 || !overlapRes.Blended.DatesTruncated {
		t.Fatalf("expected overlap 3 days truncated=true, got %+v", overlapRes.Blended)
	}
	if overlapRes.Items[0].TruncatedDays != 2 || overlapRes.Items[1].TruncatedDays != 0 {
		t.Fatalf("expected truncated days 2/0, got %d/%d", overlapRes.Items[0].TruncatedDays, overlapRes.Items[1].TruncatedDays)
	}
	// Benchmark not present in empty temp lake -> graceful degradation (Available=false, Beta=nil)
	if overlapRes.Blended.Benchmark == nil || overlapRes.Blended.Benchmark.Available || overlapRes.Blended.Benchmark.Beta != nil {
		t.Fatalf("expected unavailable benchmark graceful degradation, got %+v", overlapRes.Blended.Benchmark)
	}

	// Union alignment: all 5 trading days.
	unionRes, err := svc.CompareExperiments(CompareExperimentsInput{
		IDs:           []int64{expA.ID, expB.ID},
		DateAlignment: DateAlignmentUnion,
	})
	if err != nil {
		t.Fatalf("CompareExperiments union: %v", err)
	}
	if unionRes.Blended.TradingDays != 5 {
		t.Fatalf("expected union 5 days, got %d", unionRes.Blended.TradingDays)
	}

	// Disjoint experiments in overlap mode -> error
	if _, err := svc.CompareExperiments(CompareExperimentsInput{
		IDs:           []int64{expA.ID, expC.ID},
		DateAlignment: DateAlignmentOverlap,
	}); err == nil {
		t.Fatalf("expected error for disjoint experiments in overlap mode")
	}
}
