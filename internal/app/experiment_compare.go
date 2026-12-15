package app

import (
	"fmt"
	"math"
	"sort"
	"strconv"

	"lazyoption/internal/store"
)

const (
	minCompareExperiments = 2
	maxCompareExperiments = 10
	maxCompareSeriesPts   = 600
)

// CompareExperimentsInput configures a multi-experiment comparison, correlation matrix,
// and weighted virtual portfolio blend computed purely from daily experiment equity curves.
type CompareExperimentsInput struct {
	IDs           []int64   `json:"ids"`
	Weights       []float64 `json:"weights,omitempty"`
	Capital       float64   `json:"capital,omitempty"`
	IncludeSeries *bool     `json:"include_series,omitempty"`
}

// ExperimentCompareItem holds per-experiment allocation and risk-adjusted metrics.
type ExperimentCompareItem struct {
	ID                  int64   `json:"id"`
	Name                string  `json:"name"`
	FromDate            string  `json:"from_date"`
	ToDate              string  `json:"to_date"`
	Weight              float64 `json:"weight"`
	AllocatedCapital    float64 `json:"allocated_capital"`
	InitialEquity       float64 `json:"initial_equity"`
	FinalEquity         float64 `json:"final_equity"`
	RealizedPL          float64 `json:"realized_pl"`
	TotalReturnPct      float64 `json:"total_return_pct"`
	AnnualizedReturnPct float64 `json:"annualized_return_pct"`
	MaxDrawdownPct      float64 `json:"max_drawdown_pct"`
	SharpeRatio         float64 `json:"sharpe_ratio"`
	SortinoRatio        float64 `json:"sortino_ratio"`
	CalmarRatio         float64 `json:"calmar_ratio"`
	LongestDrawdownDays int     `json:"longest_drawdown_days"`
	WorstDayPL          float64 `json:"worst_day_pl"`
	CVaR95              float64 `json:"cvar_95"`
	EquityPoints        int     `json:"equity_points"`
}

// ExperimentCorrelationMatrix holds the N×N Pearson correlation matrix of daily simple returns
// across overlapping trading dates.
type ExperimentCorrelationMatrix struct {
	ExperimentIDs []int64     `json:"experiment_ids"`
	Labels        []string    `json:"labels"`
	Matrix        [][]float64 `json:"matrix"`
	OverlapDays   [][]int     `json:"overlap_days"`
}

// BlendedPortfolioSummary summarizes the weighted linear combination of daily returns across
// the selected experiments.
type BlendedPortfolioSummary struct {
	FromDate            string  `json:"from_date"`
	ToDate              string  `json:"to_date"`
	TradingDays         int     `json:"trading_days"`
	InitialCapital      float64 `json:"initial_capital"`
	FinalEquity         float64 `json:"final_equity"`
	NetPL               float64 `json:"net_pl"`
	TotalReturnPct      float64 `json:"total_return_pct"`
	AnnualizedReturnPct float64 `json:"annualized_return_pct"`
	MaxDrawdownPct      float64 `json:"max_drawdown_pct"`
	SharpeRatio         float64 `json:"sharpe_ratio"`
	SortinoRatio        float64 `json:"sortino_ratio"`
	CalmarRatio         float64 `json:"calmar_ratio"`
	LongestDrawdownDays int     `json:"longest_drawdown_days"`
	WorstDayPL          float64 `json:"worst_day_pl"`
	CVaR95              float64 `json:"cvar_95"`
}

// ExperimentComparePoint is one aligned date point for overlaid return and blended drawdown charts.
type ExperimentComparePoint struct {
	Date               string             `json:"date"`
	BlendedReturnPct   float64            `json:"blended_return_pct"`
	BlendedDrawdownPct float64            `json:"blended_drawdown_pct"`
	ReturnsPct         map[string]float64 `json:"returns_pct"`
}

// ExperimentComparison is the response payload for multi-experiment comparison and allocation analysis.
type ExperimentComparison struct {
	Capital     float64                     `json:"capital"`
	TotalPoints int                         `json:"total_points"`
	Items       []ExperimentCompareItem     `json:"items"`
	Correlation ExperimentCorrelationMatrix `json:"correlation"`
	Blended     BlendedPortfolioSummary     `json:"blended"`
	Series      []ExperimentComparePoint    `json:"series,omitempty"`
}

// CompareExperiments compares 2..10 completed experiments using their persisted daily equity curves,
// returning per-experiment risk metrics, an N×N daily return correlation matrix, a weighted blended
// portfolio summary, and optional aligned return/drawdown time-series.
func (s *Service) CompareExperiments(in CompareExperimentsInput) (ExperimentComparison, error) {
	if len(in.IDs) < minCompareExperiments {
		return ExperimentComparison{}, invalidInput(fmt.Sprintf("at least %d experiment IDs are required", minCompareExperiments))
	}
	if len(in.IDs) > maxCompareExperiments {
		return ExperimentComparison{}, invalidInput(fmt.Sprintf("at most %d experiments can be compared at once", maxCompareExperiments))
	}

	// Validate uniqueness and order of IDs.
	seen := make(map[int64]bool, len(in.IDs))
	for _, id := range in.IDs {
		if id <= 0 {
			return ExperimentComparison{}, invalidInput("experiment IDs must be positive")
		}
		if seen[id] {
			return ExperimentComparison{}, invalidInput(fmt.Sprintf("duplicate experiment id %d", id))
		}
		seen[id] = true
	}

	n := len(in.IDs)
	weights, err := normalizeCompareWeights(n, in.Weights)
	if err != nil {
		return ExperimentComparison{}, err
	}

	type loadedExp struct {
		rec      store.ExperimentRecord
		points   []store.EquityPointRecord
		dailyRet map[string]float64
		cumRet   map[string]float64
	}
	loaded := make([]loadedExp, 0, n)
	unionDatesSet := make(map[string]struct{})
	weightedRFR := 0.0

	for i, id := range in.IDs {
		rec, err := s.store.GetExperiment(id)
		if err != nil {
			return ExperimentComparison{}, err
		}
		if rec == nil {
			return ExperimentComparison{}, ErrNotFound
		}
		if rec.Status != "completed" {
			return ExperimentComparison{}, invalidInput(fmt.Sprintf("experiment #%d (%s) is not completed (status=%s)", rec.ID, rec.Name, rec.Status))
		}
		pts, err := s.store.ListExperimentEquityPoints(id)
		if err != nil {
			return ExperimentComparison{}, err
		}
		dRet, cRet := buildDailyAndCumReturns(pts, rec.InitialEquity)
		for _, pt := range pts {
			if d := equityPointDate(pt.Timestamp); d != "" {
				unionDatesSet[d] = struct{}{}
			}
		}
		weightedRFR += weights[i] * rec.RiskFreeRate
		loaded = append(loaded, loadedExp{
			rec:      *rec,
			points:   pts,
			dailyRet: dRet,
			cumRet:   cRet,
		})
	}

	capital := in.Capital
	if capital <= 0 {
		if loaded[0].rec.InitialEquity > 0 {
			capital = loaded[0].rec.InitialEquity
		} else if loaded[0].rec.InitialCash > 0 {
			capital = loaded[0].rec.InitialCash
		} else {
			capital = 100000
		}
	}

	// Build per-experiment items.
	items := make([]ExperimentCompareItem, n)
	labels := make([]string, n)
	for i, le := range loaded {
		eqM := computeEquityRiskMetrics(
			le.points,
			le.rec.InitialEquity,
			le.rec.AnnualizedReturnPct,
			le.rec.MaxDrawdownPct,
			le.rec.RiskFreeRate,
		)
		labels[i] = fmt.Sprintf("#%d %s", le.rec.ID, le.rec.Name)
		items[i] = ExperimentCompareItem{
			ID:                  le.rec.ID,
			Name:                le.rec.Name,
			FromDate:            le.rec.FromDate,
			ToDate:              le.rec.ToDate,
			Weight:              math.Round(weights[i]*10000) / 10000,
			AllocatedCapital:    math.Round(capital*weights[i]*100) / 100,
			InitialEquity:       math.Round(le.rec.InitialEquity*100) / 100,
			FinalEquity:         math.Round(le.rec.FinalEquity*100) / 100,
			RealizedPL:          math.Round(le.rec.RealizedPL*100) / 100,
			TotalReturnPct:      math.Round(le.rec.TotalReturnPct*10000) / 10000,
			AnnualizedReturnPct: math.Round(le.rec.AnnualizedReturnPct*10000) / 10000,
			MaxDrawdownPct:      math.Round(le.rec.MaxDrawdownPct*10000) / 10000,
			SharpeRatio:         eqM.sharpeRatio,
			SortinoRatio:        eqM.sortinoRatio,
			CalmarRatio:         eqM.calmarRatio,
			LongestDrawdownDays: eqM.longestDrawdownDays,
			WorstDayPL:          eqM.worstDayPL,
			CVaR95:              eqM.cvar95,
			EquityPoints:        len(le.points),
		}
	}

	// Sort union dates chronologically.
	unionDates := make([]string, 0, len(unionDatesSet))
	for d := range unionDatesSet {
		unionDates = append(unionDates, d)
	}
	sort.Strings(unionDates)

	// Build N×N daily return Pearson correlation matrix on overlapping dates.
	matrix := make([][]float64, n)
	overlaps := make([][]int, n)
	for i := 0; i < n; i++ {
		matrix[i] = make([]float64, n)
		overlaps[i] = make([]int, n)
		matrix[i][i] = 1.0
		overlaps[i][i] = len(loaded[i].dailyRet)
	}
	for i := 0; i < n; i++ {
		for j := i + 1; j < n; j++ {
			corr, count := pearsonOverlap(loaded[i].dailyRet, loaded[j].dailyRet, unionDates)
			matrix[i][j] = corr
			matrix[j][i] = corr
			overlaps[i][j] = count
			overlaps[j][i] = count
		}
	}

	// Build blended virtual portfolio curve across union dates.
	blendedEq := capital
	blendedPeak := capital
	blendedMaxDD := 0.0
	blendedPoints := make([]store.EquityPointRecord, 0, len(unionDates))
	fullSeries := make([]ExperimentComparePoint, 0, len(unionDates))
	lastCum := make([]float64, n)
	idKeys := make([]string, n)
	for i, le := range loaded {
		idKeys[i] = strconv.FormatInt(le.rec.ID, 10)
	}

	for _, d := range unionDates {
		dayRet := 0.0
		retMap := make(map[string]float64, n)
		for i, le := range loaded {
			if r, ok := le.dailyRet[d]; ok {
				dayRet += weights[i] * r
			}
			if cr, ok := le.cumRet[d]; ok {
				lastCum[i] = cr
			}
			retMap[idKeys[i]] = math.Round(lastCum[i]*10000) / 10000
		}
		blendedEq *= (1.0 + dayRet)
		if blendedEq > blendedPeak {
			blendedPeak = blendedEq
		}
		ddPct := 0.0
		if blendedPeak > 1e-9 {
			ddPct = ((blendedPeak - blendedEq) / blendedPeak) * 100.0
			if ddPct > blendedMaxDD {
				blendedMaxDD = ddPct
			}
		}
		blendedPoints = append(blendedPoints, store.EquityPointRecord{
			Timestamp:   d,
			TotalEquity: blendedEq,
		})
		fullSeries = append(fullSeries, ExperimentComparePoint{
			Date:               d,
			BlendedReturnPct:   math.Round(((blendedEq-capital)/capital)*10000) / 100,
			BlendedDrawdownPct: -math.Round(ddPct*100) / 100,
			ReturnsPct:         retMap,
		})
	}

	blendedTotalRetPct := 0.0
	blendedAnnRetPct := 0.0
	if capital > 1e-9 {
		blendedTotalRetPct = ((blendedEq - capital) / capital) * 100.0
		if len(unionDates) > 0 {
			years := float64(len(unionDates)) / 252.0
			if years > 0 && blendedEq > 0 {
				blendedAnnRetPct = (math.Pow(blendedEq/capital, 1.0/years) - 1.0) * 100.0
			}
		}
	}
	blendedRisk := computeEquityRiskMetrics(
		blendedPoints,
		capital,
		blendedAnnRetPct,
		blendedMaxDD,
		weightedRFR,
	)

	blended := BlendedPortfolioSummary{
		TradingDays:         len(unionDates),
		InitialCapital:      math.Round(capital*100) / 100,
		FinalEquity:         math.Round(blendedEq*100) / 100,
		NetPL:               math.Round((blendedEq-capital)*100) / 100,
		TotalReturnPct:      math.Round(blendedTotalRetPct*100) / 100,
		AnnualizedReturnPct: math.Round(blendedAnnRetPct*100) / 100,
		MaxDrawdownPct:      math.Round(blendedMaxDD*100) / 100,
		SharpeRatio:         blendedRisk.sharpeRatio,
		SortinoRatio:        blendedRisk.sortinoRatio,
		CalmarRatio:         blendedRisk.calmarRatio,
		LongestDrawdownDays: blendedRisk.longestDrawdownDays,
		WorstDayPL:          blendedRisk.worstDayPL,
		CVaR95:              blendedRisk.cvar95,
	}
	if len(unionDates) > 0 {
		blended.FromDate = unionDates[0]
		blended.ToDate = unionDates[len(unionDates)-1]
	}

	includeSeries := true
	if in.IncludeSeries != nil {
		includeSeries = *in.IncludeSeries
	}
	var outSeries []ExperimentComparePoint
	if includeSeries {
		outSeries = downsampleCompareSeries(fullSeries, maxCompareSeriesPts)
	}

	return ExperimentComparison{
		Capital:     math.Round(capital*100) / 100,
		TotalPoints: len(fullSeries),
		Items:       items,
		Correlation: ExperimentCorrelationMatrix{
			ExperimentIDs: append([]int64(nil), in.IDs...),
			Labels:        labels,
			Matrix:        matrix,
			OverlapDays:   overlaps,
		},
		Blended: blended,
		Series:  outSeries,
	}, nil
}

func normalizeCompareWeights(n int, raw []float64) ([]float64, error) {
	if len(raw) == 0 {
		w := 1.0 / float64(n)
		out := make([]float64, n)
		for i := range out {
			out[i] = w
		}
		return out, nil
	}
	if len(raw) != n {
		return nil, invalidInput(fmt.Sprintf("weights length (%d) must match ids length (%d)", len(raw), n))
	}
	sum := 0.0
	for _, v := range raw {
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
			return nil, invalidInput("weights must be non-negative finite numbers")
		}
		sum += v
	}
	if sum <= 1e-12 {
		return nil, invalidInput("at least one weight must be positive")
	}
	out := make([]float64, n)
	for i, v := range raw {
		out[i] = v / sum
	}
	return out, nil
}

func equityPointDate(ts string) string {
	if len(ts) >= 10 && !containsTimeSep(ts) {
		return ts[:10]
	}
	if parsed, ok := parseFlexibleTimestamp(ts); ok {
		return parsed.In(usEasternLocation()).Format("2006-01-02")
	}
	if len(ts) >= 10 {
		return ts[:10]
	}
	return ts
}

func containsTimeSep(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] == 'T' || s[i] == ' ' {
			return true
		}
	}
	return false
}

func buildDailyAndCumReturns(points []store.EquityPointRecord, initialEquity float64) (map[string]float64, map[string]float64) {
	daily := make(map[string]float64, len(points))
	cum := make(map[string]float64, len(points))
	if len(points) == 0 {
		return daily, cum
	}
	baseEq := initialEquity
	prevEq := initialEquity
	startIdx := 0
	if prevEq <= 1e-9 {
		baseEq = points[0].TotalEquity
		prevEq = points[0].TotalEquity
		if d := equityPointDate(points[0].Timestamp); d != "" {
			cum[d] = 0
		}
		startIdx = 1
	}
	for i := startIdx; i < len(points); i++ {
		eq := points[i].TotalEquity
		d := equityPointDate(points[i].Timestamp)
		if d != "" {
			if prevEq > 1e-9 {
				daily[d] = (eq - prevEq) / prevEq
			}
			if baseEq > 1e-9 {
				cum[d] = ((eq - baseEq) / baseEq) * 100.0
			}
		}
		prevEq = eq
	}
	return daily, cum
}

func pearsonOverlap(a, b map[string]float64, dates []string) (float64, int) {
	xs := make([]float64, 0, len(dates))
	ys := make([]float64, 0, len(dates))
	for _, d := range dates {
		va, okA := a[d]
		vb, okB := b[d]
		if okA && okB {
			xs = append(xs, va)
			ys = append(ys, vb)
		}
	}
	n := len(xs)
	if n < 2 {
		return 0, n
	}
	var sumX, sumY float64
	for i := 0; i < n; i++ {
		sumX += xs[i]
		sumY += ys[i]
	}
	meanX := sumX / float64(n)
	meanY := sumY / float64(n)
	var cov, varX, varY float64
	for i := 0; i < n; i++ {
		dx := xs[i] - meanX
		dy := ys[i] - meanY
		cov += dx * dy
		varX += dx * dx
		varY += dy * dy
	}
	denom := math.Sqrt(varX * varY)
	if denom <= 1e-15 {
		return 0, n
	}
	r := cov / denom
	if r > 1 {
		r = 1
	} else if r < -1 {
		r = -1
	}
	return math.Round(r*1000) / 1000, n
}

// downsampleCompareSeries preserves first, last, min/max blended return, and deepest drawdown points.
func downsampleCompareSeries(pts []ExperimentComparePoint, maxPts int) []ExperimentComparePoint {
	if len(pts) <= maxPts || maxPts < 5 {
		return pts
	}
	keep := make(map[int]bool, maxPts)
	keep[0] = true
	keep[len(pts)-1] = true

	minRetIdx, maxRetIdx, worstDDIdx := 0, 0, 0
	for i, p := range pts {
		if p.BlendedReturnPct < pts[minRetIdx].BlendedReturnPct {
			minRetIdx = i
		}
		if p.BlendedReturnPct > pts[maxRetIdx].BlendedReturnPct {
			maxRetIdx = i
		}
		if p.BlendedDrawdownPct < pts[worstDDIdx].BlendedDrawdownPct {
			worstDDIdx = i
		}
	}
	keep[minRetIdx] = true
	keep[maxRetIdx] = true
	keep[worstDDIdx] = true

	step := float64(len(pts)-1) / float64(maxPts-len(keep))
	for pos := 0.0; len(keep) < maxPts && int(math.Round(pos)) < len(pts); pos += step {
		keep[int(math.Round(pos))] = true
	}

	indices := make([]int, 0, len(keep))
	for idx := range keep {
		indices = append(indices, idx)
	}
	sort.Ints(indices)
	out := make([]ExperimentComparePoint, 0, len(indices))
	for _, idx := range indices {
		out = append(out, pts[idx])
	}
	return out
}
