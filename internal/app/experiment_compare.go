package app

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"lazyoption/internal/store"
)

const (
	minCompareExperiments = 2
	maxCompareExperiments = 10
	maxCompareSeriesPts   = 600

	DateAlignmentOverlap = "overlap"
	DateAlignmentUnion   = "union"

	WeightingModeManual     = "manual"
	WeightingModeEqual      = "equal"
	WeightingModeInverseVol = "inverse_vol"
	WeightingModeLots       = "lots"

	AllocationModeMarginNormalized = "margin_normalized"
	AllocationModeLotMultipliers   = "lot_multipliers"
	AllocationModeAccountEquity    = "account_equity"
)

// CompareExperimentsInput configures a multi-experiment comparison, correlation matrix,
// and weighted virtual portfolio blend computed purely from daily experiment equity curves.
type CompareExperimentsInput struct {
	IDs             []int64   `json:"ids"`
	Weights         []float64 `json:"weights,omitempty"`
	WeightingMode   string    `json:"weighting_mode,omitempty"`   // "manual" (default if weights given), "equal", "inverse_vol"
	AllocationMode  string    `json:"allocation_mode,omitempty"`  // "" (auto), "margin_normalized", "lot_multipliers", "account_equity"
	LotMultipliers  []float64 `json:"lot_multipliers,omitempty"`  // per-experiment contract multipliers (used when allocation_mode="lot_multipliers")
	DateAlignment   string    `json:"date_alignment,omitempty"`   // "overlap" (default) or "union"
	BenchmarkSymbol string    `json:"benchmark_symbol,omitempty"` // default "SPY"
	Capital         float64   `json:"capital,omitempty"`
	IncludeSeries   *bool     `json:"include_series,omitempty"`
}

// ExperimentCompareItem holds per-experiment allocation, attribution, and risk-adjusted metrics.
type ExperimentCompareItem struct {
	ID                    int64             `json:"id"`
	Name                  string            `json:"name"`
	FromDate              string            `json:"from_date"`
	ToDate                string            `json:"to_date"`
	TruncatedDays         int               `json:"truncated_days"`
	Weight                float64           `json:"weight"`
	AllocatedCapital      float64           `json:"allocated_capital"`
	PeakCollateral        float64           `json:"peak_collateral,omitempty"`
	LotMultiplier         float64           `json:"lot_multiplier,omitempty"`
	ImpliedLots           float64           `json:"implied_lots,omitempty"`
	InitialEquity         float64           `json:"initial_equity"`
	FinalEquity           float64           `json:"final_equity"`
	RealizedPL            float64           `json:"realized_pl"`
	TotalReturnPct        float64           `json:"total_return_pct"`
	AnnualizedReturnPct   float64           `json:"annualized_return_pct"`
	AnnualizedVolPct      float64           `json:"annualized_vol_pct"`
	MaxDrawdownPct        float64           `json:"max_drawdown_pct"`
	MaxDrawdownUSD        float64           `json:"max_drawdown_usd"`
	RoMaD                 float64           `json:"romad"`
	SharpeRatio           float64           `json:"sharpe_ratio"`
	SortinoRatio          float64           `json:"sortino_ratio"`
	CalmarRatio           float64           `json:"calmar_ratio"`
	LongestDrawdownDays   int               `json:"longest_drawdown_days"`
	WorstDayPL            float64           `json:"worst_day_pl"`
	CVaR95                float64           `json:"cvar_95"`
	ReturnContributionPct float64           `json:"return_contribution_pct"`
	RiskContributionPct   float64           `json:"risk_contribution_pct"`
	EquityPoints          int               `json:"equity_points"`
	Benchmark             *BenchmarkMetrics `json:"benchmark,omitempty"`
}

// ExperimentCorrelationMatrix holds the N×N Pearson correlation matrix of daily simple returns
// across overlapping trading dates.
type ExperimentCorrelationMatrix struct {
	ExperimentIDs []int64     `json:"experiment_ids"`
	Labels        []string    `json:"labels"`
	Matrix        [][]float64 `json:"matrix"`
	OverlapDays   [][]int     `json:"overlap_days"`
}

// PortfolioMonthlyReturn summarizes a calendar month's return (%) and positive-day win rate.
type PortfolioMonthlyReturn struct {
	Month       string  `json:"month"` // YYYY-MM
	ReturnPct   float64 `json:"return_pct"`
	TradingDays int     `json:"trading_days"`
	WinDays     int     `json:"win_days"`
}

// BlendedPortfolioSummary summarizes the weighted linear combination of daily returns across
// the selected experiments.
type BlendedPortfolioSummary struct {
	FromDate             string                   `json:"from_date"`
	ToDate               string                   `json:"to_date"`
	DateAlignment        string                   `json:"date_alignment"`
	WeightingMode        string                   `json:"weighting_mode"`
	AllocationMode       string                   `json:"allocation_mode"`
	DatesTruncated       bool                     `json:"dates_truncated"`
	TradingDays          int                      `json:"trading_days"`
	InitialCapital       float64                  `json:"initial_capital"`
	FinalEquity          float64                  `json:"final_equity"`
	NetPL                float64                  `json:"net_pl"`
	TotalReturnPct       float64                  `json:"total_return_pct"`
	AnnualizedReturnPct  float64                  `json:"annualized_return_pct"`
	AnnualizedVolPct     float64                  `json:"annualized_vol_pct"`
	MaxDrawdownPct       float64                  `json:"max_drawdown_pct"`
	MaxDrawdownUSD       float64                  `json:"max_drawdown_usd"`
	RoMaD                float64                  `json:"romad"`
	EstimatedPeakMargin  float64                  `json:"estimated_peak_margin,omitempty"`
	MarginUtilizationPct float64                  `json:"margin_utilization_pct,omitempty"`
	SharpeRatio          float64                  `json:"sharpe_ratio"`
	SortinoRatio         float64                  `json:"sortino_ratio"`
	CalmarRatio          float64                  `json:"calmar_ratio"`
	LongestDrawdownDays  int                      `json:"longest_drawdown_days"`
	WorstDayPL           float64                  `json:"worst_day_pl"`
	CVaR95               float64                  `json:"cvar_95"`
	Benchmark            *BenchmarkMetrics        `json:"benchmark,omitempty"`
	MonthlyReturns       []PortfolioMonthlyReturn `json:"monthly_returns,omitempty"`
}

// ExperimentComparePoint is one aligned date point for overlaid return and blended drawdown charts.
type ExperimentComparePoint struct {
	Date               string             `json:"date"`
	BlendedReturnPct   float64            `json:"blended_return_pct"`
	BlendedDrawdownPct float64            `json:"blended_drawdown_pct"`
	BenchmarkReturnPct *float64           `json:"benchmark_return_pct,omitempty"`
	ReturnsPct         map[string]float64 `json:"returns_pct"`
}

// ExperimentComparison is the response payload for multi-experiment comparison and allocation analysis.
type ExperimentComparison struct {
	Capital         float64                     `json:"capital"`
	DateAlignment   string                      `json:"date_alignment"`
	WeightingMode   string                      `json:"weighting_mode"`
	AllocationMode  string                      `json:"allocation_mode"`
	BenchmarkSymbol string                      `json:"benchmark_symbol"`
	TotalPoints     int                         `json:"total_points"`
	Items           []ExperimentCompareItem     `json:"items"`
	Correlation     ExperimentCorrelationMatrix `json:"correlation"`
	Blended         BlendedPortfolioSummary     `json:"blended"`
	Series          []ExperimentComparePoint    `json:"series,omitempty"`
}

// experimentBlendComputation holds both the external comparison response and full daily
// portfolio equity points so CreatePortfolio can persist the exact computed curve.
type experimentBlendComputation struct {
	comparison   ExperimentComparison
	equityPoints []store.PortfolioEquityPointRecord
}

func normalizeDateAlignment(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", DateAlignmentOverlap:
		return DateAlignmentOverlap, nil
	case DateAlignmentUnion:
		return DateAlignmentUnion, nil
	default:
		return "", invalidInput(fmt.Sprintf("invalid date_alignment %q: must be 'overlap' or 'union'", raw))
	}
}

func normalizeAllocationMode(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "":
		return "", nil
	case AllocationModeMarginNormalized:
		return AllocationModeMarginNormalized, nil
	case AllocationModeLotMultipliers:
		return AllocationModeLotMultipliers, nil
	case AllocationModeAccountEquity:
		return AllocationModeAccountEquity, nil
	default:
		return "", invalidInput(fmt.Sprintf("invalid allocation_mode %q: must be 'margin_normalized', 'lot_multipliers', or 'account_equity'", raw))
	}
}

func normalizeLotMultipliers(n int, raw []float64) ([]float64, error) {
	if len(raw) == 0 {
		out := make([]float64, n)
		for i := range out {
			out[i] = 1.0
		}
		return out, nil
	}
	if len(raw) != n {
		return nil, invalidInput(fmt.Sprintf("lot_multipliers length (%d) must match ids length (%d)", len(raw), n))
	}
	sum := 0.0
	out := make([]float64, n)
	for i, v := range raw {
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
			return nil, invalidInput("lot_multipliers must be non-negative finite numbers")
		}
		out[i] = v
		sum += v
	}
	if sum <= 1e-12 {
		return nil, invalidInput("at least one lot_multiplier must be positive")
	}
	return out, nil
}

func normalizeWeightingMode(raw string, hasExplicitWeights bool) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "":
		if hasExplicitWeights {
			return WeightingModeManual, nil
		}
		return WeightingModeEqual, nil
	case WeightingModeManual:
		return WeightingModeManual, nil
	case WeightingModeEqual:
		return WeightingModeEqual, nil
	case WeightingModeInverseVol:
		return WeightingModeInverseVol, nil
	default:
		return "", invalidInput(fmt.Sprintf("invalid weighting_mode %q: must be 'manual', 'equal', or 'inverse_vol'", raw))
	}
}

// CompareExperiments compares 2..10 completed experiments using their persisted daily equity curves,
// returning per-experiment risk metrics, an N×N daily return correlation matrix, a weighted blended
// portfolio summary (with benchmark Beta/Alpha), and optional aligned return/drawdown time-series.
func (s *Service) CompareExperiments(in CompareExperimentsInput) (ExperimentComparison, error) {
	comp, err := s.computeExperimentBlend(in)
	if err != nil {
		return ExperimentComparison{}, err
	}
	return comp.comparison, nil
}

func (s *Service) computeExperimentBlend(in CompareExperimentsInput) (experimentBlendComputation, error) {
	if len(in.IDs) < minCompareExperiments {
		return experimentBlendComputation{}, invalidInput(fmt.Sprintf("at least %d experiment IDs are required", minCompareExperiments))
	}
	if len(in.IDs) > maxCompareExperiments {
		return experimentBlendComputation{}, invalidInput(fmt.Sprintf("at most %d experiments can be compared at once", maxCompareExperiments))
	}

	seen := make(map[int64]bool, len(in.IDs))
	for _, id := range in.IDs {
		if id <= 0 {
			return experimentBlendComputation{}, invalidInput("experiment IDs must be positive")
		}
		if seen[id] {
			return experimentBlendComputation{}, invalidInput(fmt.Sprintf("duplicate experiment id %d", id))
		}
		seen[id] = true
	}

	alignment, err := normalizeDateAlignment(in.DateAlignment)
	if err != nil {
		return experimentBlendComputation{}, err
	}
	reqAllocMode, err := normalizeAllocationMode(in.AllocationMode)
	if err != nil {
		return experimentBlendComputation{}, err
	}
	benchmarkSym := normalizeBenchmarkSymbol(in.BenchmarkSymbol)

	n := len(in.IDs)
	type loadedExp struct {
		rec      store.ExperimentRecord
		points   []store.EquityPointRecord
		dailyRet map[string]float64
		dailyPL  map[string]float64
		datesSet map[string]struct{}
	}
	loaded := make([]loadedExp, 0, n)
	unionDatesSet := make(map[string]struct{})
	allHavePeak := true
	allRiskPct := true

	for _, id := range in.IDs {
		rec, err := s.store.GetExperiment(id)
		if err != nil {
			return experimentBlendComputation{}, err
		}
		if rec == nil {
			return experimentBlendComputation{}, ErrNotFound
		}
		if rec.Status != "completed" {
			return experimentBlendComputation{}, invalidInput(fmt.Sprintf("experiment #%d (%s) is not completed (status=%s)", rec.ID, rec.Name, rec.Status))
		}
		pts, err := s.store.ListExperimentEquityPoints(id)
		if err != nil {
			return experimentBlendComputation{}, err
		}
		dRet, dPL := buildDailyReturnsAndPL(pts, rec.InitialEquity)
		dSet := make(map[string]struct{}, len(pts))
		for _, pt := range pts {
			if d := equityPointDate(pt.Timestamp); d != "" {
				dSet[d] = struct{}{}
				unionDatesSet[d] = struct{}{}
			}
		}
		if rec.PeakCollateral <= 1e-9 {
			allHavePeak = false
		}
		if !strings.EqualFold(rec.SizingMode, "risk_pct") {
			allRiskPct = false
		}
		loaded = append(loaded, loadedExp{
			rec:      *rec,
			points:   pts,
			dailyRet: dRet,
			dailyPL:  dPL,
			datesSet: dSet,
		})
	}

	// Resolve effective allocation mode.
	allocMode := reqAllocMode
	if allocMode == "" {
		if allHavePeak && !allRiskPct {
			allocMode = AllocationModeMarginNormalized
		} else {
			allocMode = AllocationModeAccountEquity
		}
	}
	if allocMode == AllocationModeMarginNormalized {
		for _, le := range loaded {
			if le.rec.PeakCollateral <= 1e-9 {
				return experimentBlendComputation{}, invalidInput(
					fmt.Sprintf("experiment #%d (%s) has no recorded peak_collateral; re-run it or switch allocation_mode to 'account_equity' or 'lot_multipliers'", le.rec.ID, le.rec.Name),
				)
			}
		}
		// Replace each constituent's daily return with constant-margin daily return (dPL / PeakCollateral).
		for i := range loaded {
			pc := loaded[i].rec.PeakCollateral
			mRet := make(map[string]float64, len(loaded[i].dailyPL))
			for d, pl := range loaded[i].dailyPL {
				mRet[d] = pl / pc
			}
			loaded[i].dailyRet = mRet
		}
	}

	var weightingMode string
	var manualWeights []float64
	var lotMults []float64
	if allocMode == AllocationModeLotMultipliers {
		weightingMode = WeightingModeLots
		lotMults, err = normalizeLotMultipliers(n, in.LotMultipliers)
		if err != nil {
			return experimentBlendComputation{}, err
		}
	} else {
		weightingMode, err = normalizeWeightingMode(in.WeightingMode, len(in.Weights) > 0)
		if err != nil {
			return experimentBlendComputation{}, err
		}
		if weightingMode == WeightingModeManual {
			manualWeights, err = normalizeCompareWeights(n, in.Weights)
			if err != nil {
				return experimentBlendComputation{}, err
			}
		}
	}

	// Build sorted aligned dates according to alignment mode.
	alignedDates := make([]string, 0, len(unionDatesSet))
	if alignment == DateAlignmentOverlap {
		for d := range loaded[0].datesSet {
			inAll := true
			for i := 1; i < n; i++ {
				if _, ok := loaded[i].datesSet[d]; !ok {
					inAll = false
					break
				}
			}
			if inAll {
				alignedDates = append(alignedDates, d)
			}
		}
		sort.Strings(alignedDates)
		if len(alignedDates) < 2 {
			return experimentBlendComputation{}, invalidInput(
				fmt.Sprintf("selected experiments have only %d overlapping trading day(s); at least 2 are required for overlap alignment (or switch date_alignment to 'union')", len(alignedDates)),
			)
		}
	} else {
		for d := range unionDatesSet {
			alignedDates = append(alignedDates, d)
		}
		sort.Strings(alignedDates)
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

	// Determine effective weights.
	var weights []float64
	var estimatedPeakMargin float64
	if allocMode == AllocationModeLotMultipliers {
		marginShares := make([]float64, n)
		for i, le := range loaded {
			if le.rec.PeakCollateral > 1e-9 {
				marginShares[i] = lotMults[i] * le.rec.PeakCollateral
				estimatedPeakMargin += marginShares[i]
			}
		}
		if estimatedPeakMargin > 1e-9 {
			weights = make([]float64, n)
			for i := range weights {
				weights[i] = marginShares[i] / estimatedPeakMargin
			}
		} else {
			weights, _ = normalizeCompareWeights(n, lotMults)
		}
	} else {
		switch weightingMode {
		case WeightingModeEqual:
			weights, _ = normalizeCompareWeights(n, nil)
		case WeightingModeInverseVol:
			vols := make([]float64, n)
			for i, le := range loaded {
				vols[i] = dailyReturnStdDev(le.dailyRet, alignedDates)
			}
			weights = computeInverseVolWeights(vols)
		default:
			weights = manualWeights
		}
		if allocMode == AllocationModeMarginNormalized {
			estimatedPeakMargin = capital
		}
	}

	// Load benchmark daily returns across alignedDates.
	benchSeries := s.loadBenchmarkSeries(benchmarkSym, alignedDates)

	// Build N×N daily return Pearson correlation matrix over alignedDates.
	labels := make([]string, n)
	for i, le := range loaded {
		labels[i] = fmt.Sprintf("#%d %s", le.rec.ID, le.rec.Name)
	}
	matrix := make([][]float64, n)
	overlaps := make([][]int, n)
	for i := 0; i < n; i++ {
		matrix[i] = make([]float64, n)
		overlaps[i] = make([]int, n)
		matrix[i][i] = 1.0
		cnt := 0
		for _, d := range alignedDates {
			if _, ok := loaded[i].dailyRet[d]; ok {
				cnt++
			}
		}
		overlaps[i][i] = cnt
	}
	for i := 0; i < n; i++ {
		for j := i + 1; j < n; j++ {
			corr, count := pearsonOverlap(loaded[i].dailyRet, loaded[j].dailyRet, alignedDates)
			matrix[i][j] = corr
			matrix[j][i] = corr
			overlaps[i][j] = count
			overlaps[j][i] = count
		}
	}

	// Simulate blended portfolio curve and rebased per-item curves across alignedDates.
	blendedEq := capital
	blendedPeak := capital
	blendedMaxDD := 0.0
	blendedMaxDDUSD := 0.0
	blendedCumRet := 0.0
	blendedDailyRet := make(map[string]float64, len(alignedDates))
	blendedDailyRetSlice := make([]float64, 0, len(alignedDates))
	blendedDailyPLSlice := make([]float64, 0, len(alignedDates))
	blendedPoints := make([]store.EquityPointRecord, 0, len(alignedDates))
	portfolioEqPoints := make([]store.PortfolioEquityPointRecord, 0, len(alignedDates))
	fullSeries := make([]ExperimentComparePoint, 0, len(alignedDates))

	itemBase := make([]float64, n)
	itemEq := make([]float64, n)
	itemPeak := make([]float64, n)
	itemCumRet := make([]float64, n)
	itemMaxDD := make([]float64, n)
	itemMaxDDUSD := make([]float64, n)
	itemPoints := make([][]store.EquityPointRecord, n)
	itemDailyRetSlice := make([][]float64, n)
	itemDailyPLSlice := make([][]float64, n)
	itemRetContrib := make([]float64, n)
	for i := 0; i < n; i++ {
		base := loaded[i].rec.InitialEquity
		if allocMode == AllocationModeMarginNormalized {
			base = loaded[i].rec.PeakCollateral
		} else if allocMode == AllocationModeLotMultipliers && loaded[i].rec.PeakCollateral > 1e-9 {
			base = loaded[i].rec.PeakCollateral * lotMults[i]
		}
		if base <= 1e-9 {
			base = capital
		}
		itemBase[i] = base
		itemEq[i] = base
		itemPeak[i] = base
		itemPoints[i] = make([]store.EquityPointRecord, 0, len(alignedDates))
		itemDailyRetSlice[i] = make([]float64, 0, len(alignedDates))
		itemDailyPLSlice[i] = make([]float64, 0, len(alignedDates))
	}

	idKeys := make([]string, n)
	for i, le := range loaded {
		idKeys[i] = strconv.FormatInt(le.rec.ID, 10)
	}

	for _, d := range alignedDates {
		dayRet := 0.0
		dayPL := 0.0
		retMap := make(map[string]float64, n)
		for i, le := range loaded {
			r := 0.0
			pl := 0.0
			switch allocMode {
			case AllocationModeMarginNormalized:
				if dr, ok := le.dailyRet[d]; ok {
					r = dr
					dayRet += weights[i] * dr
					itemRetContrib[i] += weights[i] * dr
				}
				pl = r * itemBase[i]
				itemCumRet[i] += r
				itemEq[i] = itemBase[i] * (1.0 + itemCumRet[i])
				if itemEq[i] > itemPeak[i] {
					itemPeak[i] = itemEq[i]
				}
				ddUSD := itemPeak[i] - itemEq[i]
				if ddUSD > itemMaxDDUSD[i] {
					itemMaxDDUSD[i] = ddUSD
				}
				if itemBase[i] > 1e-9 {
					dd := (ddUSD / itemBase[i]) * 100.0
					if dd > itemMaxDD[i] {
						itemMaxDD[i] = dd
					}
				}
			case AllocationModeLotMultipliers:
				if dpl, ok := le.dailyPL[d]; ok {
					pl = lotMults[i] * dpl
					dayPL += pl
					if capital > 1e-9 {
						itemRetContrib[i] += pl / capital
					}
				}
				prevItemEq := itemEq[i]
				itemEq[i] += pl
				if itemBase[i] > 1e-9 {
					r = pl / itemBase[i]
				} else if prevItemEq > 1e-9 {
					r = pl / prevItemEq
				}
				if itemEq[i] > itemPeak[i] {
					itemPeak[i] = itemEq[i]
				}
				ddUSD := itemPeak[i] - itemEq[i]
				if ddUSD > itemMaxDDUSD[i] {
					itemMaxDDUSD[i] = ddUSD
				}
				if itemPeak[i] > 1e-9 {
					dd := (ddUSD / itemPeak[i]) * 100.0
					if dd > itemMaxDD[i] {
						itemMaxDD[i] = dd
					}
				}
			default: // account_equity
				if dr, ok := le.dailyRet[d]; ok {
					r = dr
					dayRet += weights[i] * dr
					itemRetContrib[i] += weights[i] * dr
				}
				prevItemEq := itemEq[i]
				itemEq[i] *= (1.0 + r)
				pl = itemEq[i] - prevItemEq
				if itemEq[i] > itemPeak[i] {
					itemPeak[i] = itemEq[i]
				}
				ddUSD := itemPeak[i] - itemEq[i]
				if ddUSD > itemMaxDDUSD[i] {
					itemMaxDDUSD[i] = ddUSD
				}
				if itemPeak[i] > 1e-9 {
					dd := (ddUSD / itemPeak[i]) * 100.0
					if dd > itemMaxDD[i] {
						itemMaxDD[i] = dd
					}
				}
			}

			itemDailyRetSlice[i] = append(itemDailyRetSlice[i], r)
			itemDailyPLSlice[i] = append(itemDailyPLSlice[i], pl)
			itemPoints[i] = append(itemPoints[i], store.EquityPointRecord{
				Timestamp:   d,
				TotalEquity: itemEq[i],
			})
			cumPct := ((itemEq[i] - itemBase[i]) / itemBase[i]) * 100.0
			retMap[idKeys[i]] = roundTo(cumPct, 2)
		}

		var ddPct float64
		switch allocMode {
		case AllocationModeMarginNormalized:
			dayPL = dayRet * capital
			blendedCumRet += dayRet
			blendedEq = capital * (1.0 + blendedCumRet)
			if blendedEq > blendedPeak {
				blendedPeak = blendedEq
			}
			ddUSD := blendedPeak - blendedEq
			if ddUSD > blendedMaxDDUSD {
				blendedMaxDDUSD = ddUSD
			}
			if capital > 1e-9 {
				ddPct = (ddUSD / capital) * 100.0
				if ddPct > blendedMaxDD {
					blendedMaxDD = ddPct
				}
			}
		case AllocationModeLotMultipliers:
			prevBlendedEq := blendedEq
			blendedEq += dayPL
			if prevBlendedEq > 1e-9 {
				dayRet = dayPL / prevBlendedEq
			}
			if blendedEq > blendedPeak {
				blendedPeak = blendedEq
			}
			ddUSD := blendedPeak - blendedEq
			if ddUSD > blendedMaxDDUSD {
				blendedMaxDDUSD = ddUSD
			}
			if blendedPeak > 1e-9 {
				ddPct = (ddUSD / blendedPeak) * 100.0
				if ddPct > blendedMaxDD {
					blendedMaxDD = ddPct
				}
			}
		default: // account_equity
			prevBlendedEq := blendedEq
			blendedEq *= (1.0 + dayRet)
			dayPL = blendedEq - prevBlendedEq
			if blendedEq > blendedPeak {
				blendedPeak = blendedEq
			}
			ddUSD := blendedPeak - blendedEq
			if ddUSD > blendedMaxDDUSD {
				blendedMaxDDUSD = ddUSD
			}
			if blendedPeak > 1e-9 {
				ddPct = (ddUSD / blendedPeak) * 100.0
				if ddPct > blendedMaxDD {
					blendedMaxDD = ddPct
				}
			}
		}

		blendedDailyRet[d] = dayRet
		blendedDailyRetSlice = append(blendedDailyRetSlice, dayRet)
		blendedDailyPLSlice = append(blendedDailyPLSlice, dayPL)

		cumRetPct := roundTo(((blendedEq-capital)/capital)*100.0, 2)
		negDDPct := -roundTo(ddPct, 2)

		var benchCumPtr *float64
		if bc, ok := benchSeries.cumPct[d]; ok {
			v := roundTo(bc, 2)
			benchCumPtr = &v
		}

		blendedPoints = append(blendedPoints, store.EquityPointRecord{
			Timestamp:   d,
			TotalEquity: blendedEq,
		})
		portfolioEqPoints = append(portfolioEqPoints, store.PortfolioEquityPointRecord{
			TradingDate:           d,
			TotalEquity:           roundTo(blendedEq, 2),
			DailyReturn:           dayRet,
			CumReturnPct:          cumRetPct,
			DrawdownPct:           negDDPct,
			BenchmarkCumReturnPct: benchCumPtr,
		})
		fullSeries = append(fullSeries, ExperimentComparePoint{
			Date:               d,
			BlendedReturnPct:   cumRetPct,
			BlendedDrawdownPct: negDDPct,
			BenchmarkReturnPct: benchCumPtr,
			ReturnsPct:         retMap,
		})
	}

	// Compute risk (variance) contributions for each constituent across alignedDates.
	var riskContribs []float64
	if allocMode == AllocationModeLotMultipliers {
		unitWeights := make([]float64, n)
		for i := range unitWeights {
			unitWeights[i] = 1.0
		}
		riskContribs = computeRiskContributions(n, unitWeights, func(i int, d string) float64 {
			if capital > 1e-9 {
				return (lotMults[i] * loaded[i].dailyPL[d]) / capital
			}
			return 0
		}, blendedDailyRet, alignedDates)
	} else {
		riskContribs = computeRiskContributions(n, weights, func(i int, d string) float64 {
			return loaded[i].dailyRet[d]
		}, blendedDailyRet, alignedDates)
	}

	// Build per-experiment items (evaluated over alignedDates for apples-to-apples comparison).
	items := make([]ExperimentCompareItem, n)
	datesTruncated := false
	for i, le := range loaded {
		base := itemBase[i]
		trunc := len(le.datesSet) - len(alignedDates)
		if trunc < 0 {
			trunc = 0
		}
		if trunc > 0 {
			datesTruncated = true
		}

		totRetPct := ((itemEq[i] - base) / base) * 100.0
		annRetPct := 0.0
		if len(alignedDates) > 0 && base > 1e-9 {
			if allocMode == AllocationModeMarginNormalized {
				annRetPct = totRetPct * (252.0 / float64(len(alignedDates)))
			} else if itemEq[i] > 0 {
				years := float64(len(alignedDates)) / 252.0
				if years > 0 {
					annRetPct = (math.Pow(itemEq[i]/base, 1.0/years) - 1.0) * 100.0
				}
			}
		}
		eqM := computeRiskMetricsFromDailyReturns(itemDailyRetSlice[i], itemDailyPLSlice[i], itemPoints[i], base, annRetPct, itemMaxDD[i])
		annVol := dailyReturnStdDev(le.dailyRet, alignedDates) * math.Sqrt(252.0) * 100.0
		itemBench := computeBenchmarkMetrics(le.dailyRet, alignedDates, totRetPct, benchSeries)
		itemNetPL := itemEq[i] - base
		itemRoMaD := 0.0
		if itemMaxDDUSD[i] > 1e-9 {
			itemRoMaD = roundTo(itemNetPL/itemMaxDDUSD[i], 2)
		}
		var impliedLots, lotMult float64
		allocCap := roundTo(capital*weights[i], 2)
		if allocMode == AllocationModeMarginNormalized && le.rec.PeakCollateral > 1e-9 {
			impliedLots = roundTo((capital*weights[i])/le.rec.PeakCollateral, 2)
		} else if allocMode == AllocationModeLotMultipliers {
			lotMult = lotMults[i]
			if le.rec.PeakCollateral > 1e-9 {
				allocCap = roundTo(lotMults[i]*le.rec.PeakCollateral, 2)
			}
		}

		items[i] = ExperimentCompareItem{
			ID:                    le.rec.ID,
			Name:                  le.rec.Name,
			FromDate:              le.rec.FromDate,
			ToDate:                le.rec.ToDate,
			TruncatedDays:         trunc,
			Weight:                roundTo(weights[i], 4),
			AllocatedCapital:      allocCap,
			PeakCollateral:        roundTo(le.rec.PeakCollateral, 2),
			LotMultiplier:         lotMult,
			ImpliedLots:           impliedLots,
			InitialEquity:         roundTo(base, 2),
			FinalEquity:           roundTo(itemEq[i], 2),
			RealizedPL:            roundTo(le.rec.RealizedPL, 2),
			TotalReturnPct:        roundTo(totRetPct, 2),
			AnnualizedReturnPct:   roundTo(annRetPct, 2),
			AnnualizedVolPct:      roundTo(annVol, 2),
			MaxDrawdownPct:        roundTo(itemMaxDD[i], 2),
			MaxDrawdownUSD:        roundTo(itemMaxDDUSD[i], 2),
			RoMaD:                 itemRoMaD,
			SharpeRatio:           eqM.sharpeRatio,
			SortinoRatio:          eqM.sortinoRatio,
			CalmarRatio:           eqM.calmarRatio,
			LongestDrawdownDays:   eqM.longestDrawdownDays,
			WorstDayPL:            eqM.worstDayPL,
			CVaR95:                eqM.cvar95,
			ReturnContributionPct: roundTo(itemRetContrib[i]*100.0, 2),
			RiskContributionPct:   roundTo(riskContribs[i]*100.0, 2),
			EquityPoints:          len(le.points),
			Benchmark:             &itemBench,
		}
	}

	blendedTotalRetPct := 0.0
	blendedAnnRetPct := 0.0
	if capital > 1e-9 {
		blendedTotalRetPct = ((blendedEq - capital) / capital) * 100.0
		if len(alignedDates) > 0 {
			if allocMode == AllocationModeMarginNormalized {
				blendedAnnRetPct = blendedTotalRetPct * (252.0 / float64(len(alignedDates)))
			} else if blendedEq > 0 {
				years := float64(len(alignedDates)) / 252.0
				if years > 0 {
					blendedAnnRetPct = (math.Pow(blendedEq/capital, 1.0/years) - 1.0) * 100.0
				}
			}
		}
	}
	blendedRisk := computeRiskMetricsFromDailyReturns(blendedDailyRetSlice, blendedDailyPLSlice, blendedPoints, capital, blendedAnnRetPct, blendedMaxDD)
	blendedAnnVol := dailyReturnStdDev(blendedDailyRet, alignedDates) * math.Sqrt(252.0) * 100.0
	blendedBench := computeBenchmarkMetrics(blendedDailyRet, alignedDates, blendedTotalRetPct, benchSeries)
	monthly := computeMonthlyReturnsFromDailyMode(blendedDailyRet, alignedDates, allocMode == AllocationModeMarginNormalized)
	blendedNetPL := blendedEq - capital
	blendedRoMaD := 0.0
	if blendedMaxDDUSD > 1e-9 {
		blendedRoMaD = roundTo(blendedNetPL/blendedMaxDDUSD, 2)
	}
	marginUtilPct := 0.0
	if capital > 1e-9 && estimatedPeakMargin > 0 {
		marginUtilPct = roundTo((estimatedPeakMargin/capital)*100.0, 1)
	}

	blended := BlendedPortfolioSummary{
		DateAlignment:        alignment,
		WeightingMode:        weightingMode,
		AllocationMode:       allocMode,
		DatesTruncated:       datesTruncated,
		TradingDays:          len(alignedDates),
		InitialCapital:       roundTo(capital, 2),
		FinalEquity:          roundTo(blendedEq, 2),
		NetPL:                roundTo(blendedNetPL, 2),
		TotalReturnPct:       roundTo(blendedTotalRetPct, 2),
		AnnualizedReturnPct:  roundTo(blendedAnnRetPct, 2),
		AnnualizedVolPct:     roundTo(blendedAnnVol, 2),
		MaxDrawdownPct:       roundTo(blendedMaxDD, 2),
		MaxDrawdownUSD:       roundTo(blendedMaxDDUSD, 2),
		RoMaD:                blendedRoMaD,
		EstimatedPeakMargin:  roundTo(estimatedPeakMargin, 2),
		MarginUtilizationPct: marginUtilPct,
		SharpeRatio:          blendedRisk.sharpeRatio,
		SortinoRatio:         blendedRisk.sortinoRatio,
		CalmarRatio:          blendedRisk.calmarRatio,
		LongestDrawdownDays:  blendedRisk.longestDrawdownDays,
		WorstDayPL:           blendedRisk.worstDayPL,
		CVaR95:               blendedRisk.cvar95,
		Benchmark:            &blendedBench,
		MonthlyReturns:       monthly,
	}
	if len(alignedDates) > 0 {
		blended.FromDate = alignedDates[0]
		blended.ToDate = alignedDates[len(alignedDates)-1]
	}

	includeSeries := true
	if in.IncludeSeries != nil {
		includeSeries = *in.IncludeSeries
	}
	var outSeries []ExperimentComparePoint
	if includeSeries {
		outSeries = downsampleCompareSeries(fullSeries, maxCompareSeriesPts)
	}

	return experimentBlendComputation{
		comparison: ExperimentComparison{
			Capital:         roundTo(capital, 2),
			DateAlignment:   alignment,
			WeightingMode:   weightingMode,
			AllocationMode:  allocMode,
			BenchmarkSymbol: benchmarkSym,
			TotalPoints:     len(fullSeries),
			Items:           items,
			Correlation: ExperimentCorrelationMatrix{
				ExperimentIDs: append([]int64(nil), in.IDs...),
				Labels:        labels,
				Matrix:        matrix,
				OverlapDays:   overlaps,
			},
			Blended: blended,
			Series:  outSeries,
		},
		equityPoints: portfolioEqPoints,
	}, nil
}

func dailyReturnStdDev(daily map[string]float64, dates []string) float64 {
	vals := make([]float64, 0, len(dates))
	for _, d := range dates {
		if r, ok := daily[d]; ok {
			vals = append(vals, r)
		}
	}
	n := len(vals)
	if n < 2 {
		return 0
	}
	var sum float64
	for _, v := range vals {
		sum += v
	}
	mean := sum / float64(n)
	var sq float64
	for _, v := range vals {
		diff := v - mean
		sq += diff * diff
	}
	return math.Sqrt(sq / float64(n-1))
}

func computeInverseVolWeights(vols []float64) []float64 {
	n := len(vols)
	if n == 0 {
		return nil
	}
	raw := make([]float64, n)
	sum := 0.0
	for i, v := range vols {
		if v > 1e-12 {
			raw[i] = 1.0 / v
			sum += raw[i]
		}
	}
	if sum <= 1e-12 {
		eq := 1.0 / float64(n)
		for i := range raw {
			raw[i] = eq
		}
		return raw
	}
	// If some items had zero vol, give them the mean raw weight so they aren't zeroed out silently.
	nonZeroCount := 0
	for _, r := range raw {
		if r > 0 {
			nonZeroCount++
		}
	}
	if nonZeroCount < n && nonZeroCount > 0 {
		meanRaw := sum / float64(nonZeroCount)
		for i := range raw {
			if raw[i] == 0 {
				raw[i] = meanRaw
				sum += meanRaw
			}
		}
	}
	for i := range raw {
		raw[i] /= sum
	}
	return raw
}

func computeRiskContributions(
	n int,
	weights []float64,
	getRet func(i int, d string) float64,
	portRet map[string]float64,
	dates []string,
) []float64 {
	out := make([]float64, n)
	if len(dates) < 2 {
		copy(out, weights)
		return out
	}
	var meanP float64
	for _, d := range dates {
		meanP += portRet[d]
	}
	meanP /= float64(len(dates))

	var varP float64
	for _, d := range dates {
		dp := portRet[d] - meanP
		varP += dp * dp
	}
	if varP <= 1e-15 {
		copy(out, weights)
		return out
	}

	for i := 0; i < n; i++ {
		var meanI float64
		for _, d := range dates {
			meanI += getRet(i, d)
		}
		meanI /= float64(len(dates))

		var covIP float64
		for _, d := range dates {
			covIP += (getRet(i, d) - meanI) * (portRet[d] - meanP)
		}
		out[i] = (weights[i] * covIP) / varP
	}
	return out
}

func computeMonthlyReturnsFromDailyMode(daily map[string]float64, dates []string, additive bool) []PortfolioMonthlyReturn {
	if len(dates) == 0 {
		return nil
	}
	type acc struct {
		eq   float64
		sum  float64
		days int
		wins int
	}
	byMonth := make(map[string]*acc)
	order := make([]string, 0)
	for _, d := range dates {
		if len(d) < 7 {
			continue
		}
		ym := d[:7]
		a, ok := byMonth[ym]
		if !ok {
			a = &acc{eq: 1.0}
			byMonth[ym] = a
			order = append(order, ym)
		}
		r := daily[d]
		a.eq *= (1.0 + r)
		a.sum += r
		a.days++
		if r > 0 {
			a.wins++
		}
	}
	sort.Strings(order)
	out := make([]PortfolioMonthlyReturn, 0, len(order))
	for _, ym := range order {
		a := byMonth[ym]
		retPct := (a.eq - 1.0) * 100.0
		if additive {
			retPct = a.sum * 100.0
		}
		out = append(out, PortfolioMonthlyReturn{
			Month:       ym,
			ReturnPct:   roundTo(retPct, 2),
			TradingDays: a.days,
			WinDays:     a.wins,
		})
	}
	return out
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

func buildDailyReturnsAndPL(points []store.EquityPointRecord, initialEquity float64) (map[string]float64, map[string]float64) {
	dailyRet := make(map[string]float64, len(points))
	dailyPL := make(map[string]float64, len(points))
	if len(points) == 0 {
		return dailyRet, dailyPL
	}
	prevEq := initialEquity
	startIdx := 0
	if prevEq <= 1e-9 {
		prevEq = points[0].TotalEquity
		startIdx = 1
	}
	for i := startIdx; i < len(points); i++ {
		eq := points[i].TotalEquity
		d := equityPointDate(points[i].Timestamp)
		if d != "" {
			pl := eq - prevEq
			dailyPL[d] = pl
			if prevEq > 1e-9 {
				dailyRet[d] = pl / prevEq
			}
		}
		prevEq = eq
	}
	return dailyRet, dailyPL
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
