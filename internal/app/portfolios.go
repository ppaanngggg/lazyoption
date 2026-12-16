package app

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"lazyoption/internal/store"
)

const (
	minComparePortfolios = 2
	maxComparePortfolios = 10
	maxPortfolioCurvePts = 600
)

// CreatePortfolioInput configures a new immutable saved portfolio built from 2..10 completed experiments.
type CreatePortfolioInput struct {
	Name            string    `json:"name"`
	Notes           string    `json:"notes,omitempty"`
	ExperimentIDs   []int64   `json:"experiment_ids"`
	Weights         []float64 `json:"weights,omitempty"`
	WeightingMode   string    `json:"weighting_mode,omitempty"`   // "manual", "equal", "inverse_vol"
	AllocationMode  string    `json:"allocation_mode,omitempty"`  // "" (auto), "margin_normalized", "lot_multipliers", "account_equity"
	LotMultipliers  []float64 `json:"lot_multipliers,omitempty"`  // per-experiment contract multipliers (used when allocation_mode="lot_multipliers")
	DateAlignment   string    `json:"date_alignment,omitempty"`   // "overlap" (default) or "union"
	BenchmarkSymbol string    `json:"benchmark_symbol,omitempty"` // default "SPY"
	Capital         float64   `json:"capital,omitempty"`
}

// PortfolioConstituentBrief is a compact constituent entry shown on portfolio list rows.
type PortfolioConstituentBrief struct {
	ExperimentID  int64   `json:"experiment_id"`
	Name          string  `json:"name"`
	Weight        float64 `json:"weight"`
	LotMultiplier float64 `json:"lot_multiplier,omitempty"`
	ImpliedLots   float64 `json:"implied_lots,omitempty"`
}

// portfolioPersistedConfig is stored inside portfolios.config_json.
type portfolioPersistedConfig struct {
	Items       []ExperimentCompareItem     `json:"items"`
	Correlation ExperimentCorrelationMatrix `json:"correlation"`
}

// PortfolioListItem is a lightweight summary returned by ListPortfolios (no equity curve payload).
type PortfolioListItem struct {
	ID                int64                       `json:"id"`
	Name              string                      `json:"name"`
	Notes             string                      `json:"notes"`
	BenchmarkSymbol   string                      `json:"benchmark_symbol"`
	DateAlignment     string                      `json:"date_alignment"`
	WeightingMode     string                      `json:"weighting_mode"`
	AllocationMode    string                      `json:"allocation_mode"`
	FromDate          string                      `json:"from_date"`
	ToDate            string                      `json:"to_date"`
	InitialCapital    float64                     `json:"initial_capital"`
	CreatedAt         string                      `json:"created_at"`
	ConstituentCount  int                         `json:"constituent_count"`
	Constituents      []PortfolioConstituentBrief `json:"constituents"`
	EquityCurvePoints int                         `json:"equity_curve_points"`
	Summary           BlendedPortfolioSummary     `json:"summary"`
}

// PortfolioDetail is the full single-portfolio view including constituent attribution,
// correlation matrix, monthly returns, benchmark metrics, and daily equity curve.
type PortfolioDetail struct {
	ID                int64                              `json:"id"`
	Name              string                             `json:"name"`
	Notes             string                             `json:"notes"`
	BenchmarkSymbol   string                             `json:"benchmark_symbol"`
	DateAlignment     string                             `json:"date_alignment"`
	WeightingMode     string                             `json:"weighting_mode"`
	AllocationMode    string                             `json:"allocation_mode"`
	FromDate          string                             `json:"from_date"`
	ToDate            string                             `json:"to_date"`
	InitialCapital    float64                            `json:"initial_capital"`
	CreatedAt         string                             `json:"created_at"`
	ConstituentCount  int                                `json:"constituent_count"`
	Items             []ExperimentCompareItem            `json:"items"`
	Correlation       ExperimentCorrelationMatrix        `json:"correlation"`
	Summary           BlendedPortfolioSummary            `json:"summary"`
	EquityCurvePoints int                                `json:"equity_curve_points"`
	EquityCurve       []store.PortfolioEquityPointRecord `json:"equity_curve"`
}

// ComparePortfoliosInput configures a side-by-side comparison of 2..10 saved portfolios.
type ComparePortfoliosInput struct {
	IDs             []int64 `json:"ids"`
	DateAlignment   string  `json:"date_alignment,omitempty"`   // "overlap" (default) or "union"
	BenchmarkSymbol string  `json:"benchmark_symbol,omitempty"` // default "SPY"
	IncludeSeries   *bool   `json:"include_series,omitempty"`
}

// PortfolioCompareItem holds one saved portfolio's metrics re-evaluated over the aligned comparison window.
type PortfolioCompareItem struct {
	ID                  int64             `json:"id"`
	Name                string            `json:"name"`
	OrigFromDate        string            `json:"orig_from_date"`
	OrigToDate          string            `json:"orig_to_date"`
	TruncatedDays       int               `json:"truncated_days"`
	ConstituentCount    int               `json:"constituent_count"`
	WeightingMode       string            `json:"weighting_mode"`
	AllocationMode      string            `json:"allocation_mode"`
	InitialCapital      float64           `json:"initial_capital"`
	TotalReturnPct      float64           `json:"total_return_pct"`
	AnnualizedReturnPct float64           `json:"annualized_return_pct"`
	AnnualizedVolPct    float64           `json:"annualized_vol_pct"`
	MaxDrawdownPct      float64           `json:"max_drawdown_pct"`
	MaxDrawdownUSD      float64           `json:"max_drawdown_usd"`
	RoMaD               float64           `json:"romad"`
	SharpeRatio         float64           `json:"sharpe_ratio"`
	SortinoRatio        float64           `json:"sortino_ratio"`
	CalmarRatio         float64           `json:"calmar_ratio"`
	LongestDrawdownDays int               `json:"longest_drawdown_days"`
	WorstDayPL          float64           `json:"worst_day_pl"`
	CVaR95              float64           `json:"cvar_95"`
	Benchmark           *BenchmarkMetrics `json:"benchmark,omitempty"`
}

// PortfolioCorrelationMatrix holds the N×N Pearson correlation matrix of daily returns between saved portfolios.
type PortfolioCorrelationMatrix struct {
	PortfolioIDs []int64     `json:"portfolio_ids"`
	Labels       []string    `json:"labels"`
	Matrix       [][]float64 `json:"matrix"`
	OverlapDays  [][]int     `json:"overlap_days"`
}

// PortfolioComparePoint is one aligned trading date point for overlaid portfolio return & drawdown charts.
type PortfolioComparePoint struct {
	Date               string             `json:"date"`
	BenchmarkReturnPct *float64           `json:"benchmark_return_pct,omitempty"`
	ReturnsPct         map[string]float64 `json:"returns_pct"`
	DrawdownsPct       map[string]float64 `json:"drawdowns_pct"`
}

// PortfolioComparison is the response payload for comparing 2..10 saved portfolios.
type PortfolioComparison struct {
	DateAlignment   string                     `json:"date_alignment"`
	BenchmarkSymbol string                     `json:"benchmark_symbol"`
	FromDate        string                     `json:"from_date"`
	ToDate          string                     `json:"to_date"`
	TradingDays     int                        `json:"trading_days"`
	DatesTruncated  bool                       `json:"dates_truncated"`
	TotalPoints     int                        `json:"total_points"`
	Items           []PortfolioCompareItem     `json:"items"`
	Correlation     PortfolioCorrelationMatrix `json:"correlation"`
	Series          []PortfolioComparePoint    `json:"series,omitempty"`
}

// CreatePortfolio computes and persists a new immutable saved portfolio from 2..10 completed experiments.
func (s *Service) CreatePortfolio(in CreatePortfolioInput) (PortfolioDetail, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return PortfolioDetail{}, invalidInput("portfolio name is required")
	}

	includeSeries := false
	blend, err := s.computeExperimentBlend(CompareExperimentsInput{
		IDs:             in.ExperimentIDs,
		Weights:         in.Weights,
		WeightingMode:   in.WeightingMode,
		AllocationMode:  in.AllocationMode,
		LotMultipliers:  in.LotMultipliers,
		DateAlignment:   in.DateAlignment,
		BenchmarkSymbol: in.BenchmarkSymbol,
		Capital:         in.Capital,
		IncludeSeries:   &includeSeries,
	})
	if err != nil {
		return PortfolioDetail{}, err
	}

	cfg := portfolioPersistedConfig{
		Items:       blend.comparison.Items,
		Correlation: blend.comparison.Correlation,
	}
	cfgBytes, err := json.Marshal(cfg)
	if err != nil {
		return PortfolioDetail{}, fmt.Errorf("marshal portfolio config: %w", err)
	}
	summaryBytes, err := json.Marshal(blend.comparison.Blended)
	if err != nil {
		return PortfolioDetail{}, fmt.Errorf("marshal portfolio summary: %w", err)
	}

	rec, err := s.store.CreatePortfolio(store.PortfolioRecord{
		Name:            name,
		Notes:           strings.TrimSpace(in.Notes),
		BenchmarkSymbol: blend.comparison.BenchmarkSymbol,
		DateAlignment:   blend.comparison.DateAlignment,
		WeightingMode:   blend.comparison.WeightingMode,
		FromDate:        blend.comparison.Blended.FromDate,
		ToDate:          blend.comparison.Blended.ToDate,
		InitialCapital:  blend.comparison.Capital,
		ConfigJSON:      string(cfgBytes),
		SummaryJSON:     string(summaryBytes),
	}, blend.equityPoints)
	if err != nil {
		return PortfolioDetail{}, err
	}

	s.publish(TopicPortfolios, "created", rec.ID, fmt.Sprintf("Saved portfolio #%d (%s)", rec.ID, rec.Name))

	return PortfolioDetail{
		ID:                rec.ID,
		Name:              rec.Name,
		Notes:             rec.Notes,
		BenchmarkSymbol:   rec.BenchmarkSymbol,
		DateAlignment:     rec.DateAlignment,
		WeightingMode:     rec.WeightingMode,
		AllocationMode:    blend.comparison.AllocationMode,
		FromDate:          rec.FromDate,
		ToDate:            rec.ToDate,
		InitialCapital:    rec.InitialCapital,
		CreatedAt:         rec.CreatedAt,
		ConstituentCount:  len(cfg.Items),
		Items:             cfg.Items,
		Correlation:       cfg.Correlation,
		Summary:           blend.comparison.Blended,
		EquityCurvePoints: len(blend.equityPoints),
		EquityCurve:       downsamplePortfolioPoints(blend.equityPoints, maxPortfolioCurvePts),
	}, nil
}

// ListPortfolios returns recent saved portfolios as lightweight summaries without loading equity curves.
func (s *Service) ListPortfolios(limit int) ([]PortfolioListItem, error) {
	return s.QueryPortfolios(store.PortfolioListQuery{Limit: limit})
}

// QueryPortfolios returns SQL-sorted saved portfolios as lightweight summaries without loading equity curves.
func (s *Service) QueryPortfolios(q store.PortfolioListQuery) ([]PortfolioListItem, error) {
	if q.Limit <= 0 {
		q.Limit = 50
	} else if q.Limit > 200 {
		q.Limit = 200
	}
	recs, err := s.store.QueryPortfolios(q)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, len(recs))
	for i, r := range recs {
		ids[i] = r.ID
	}
	pointCounts, err := s.store.CountPortfolioEquityPoints(ids)
	if err != nil {
		return nil, err
	}

	out := make([]PortfolioListItem, 0, len(recs))
	for _, r := range recs {
		var cfg portfolioPersistedConfig
		_ = json.Unmarshal([]byte(r.ConfigJSON), &cfg)
		var summary BlendedPortfolioSummary
		_ = json.Unmarshal([]byte(r.SummaryJSON), &summary)
		// Omit monthly breakdown on list summaries to keep payloads compact.
		summary.MonthlyReturns = nil
		allocMode := summary.AllocationMode
		if allocMode == "" {
			allocMode = AllocationModeAccountEquity
			summary.AllocationMode = allocMode
		}

		briefs := make([]PortfolioConstituentBrief, 0, len(cfg.Items))
		for _, it := range cfg.Items {
			briefs = append(briefs, PortfolioConstituentBrief{
				ExperimentID:  it.ID,
				Name:          it.Name,
				Weight:        it.Weight,
				LotMultiplier: it.LotMultiplier,
				ImpliedLots:   it.ImpliedLots,
			})
		}
		out = append(out, PortfolioListItem{
			ID:                r.ID,
			Name:              r.Name,
			Notes:             r.Notes,
			BenchmarkSymbol:   r.BenchmarkSymbol,
			DateAlignment:     r.DateAlignment,
			WeightingMode:     r.WeightingMode,
			AllocationMode:    allocMode,
			FromDate:          r.FromDate,
			ToDate:            r.ToDate,
			InitialCapital:    r.InitialCapital,
			CreatedAt:         r.CreatedAt,
			ConstituentCount:  len(cfg.Items),
			Constituents:      briefs,
			EquityCurvePoints: pointCounts[r.ID],
			Summary:           summary,
		})
	}
	return out, nil
}

// GetPortfolio fetches a single saved portfolio with its full equity curve and attribution.
// If benchmarkOverride is non-empty and differs from the stored benchmark_symbol, benchmark
// metrics and curve are recomputed on the fly without mutating the saved portfolio.
func (s *Service) GetPortfolio(id int64, benchmarkOverride string) (PortfolioDetail, error) {
	if id <= 0 {
		return PortfolioDetail{}, invalidInput("invalid portfolio id")
	}
	rec, err := s.store.GetPortfolio(id)
	if err != nil {
		return PortfolioDetail{}, err
	}
	if rec == nil {
		return PortfolioDetail{}, ErrNotFound
	}
	pts, err := s.store.ListPortfolioEquityPoints(id)
	if err != nil {
		return PortfolioDetail{}, err
	}

	var cfg portfolioPersistedConfig
	_ = json.Unmarshal([]byte(rec.ConfigJSON), &cfg)
	var summary BlendedPortfolioSummary
	_ = json.Unmarshal([]byte(rec.SummaryJSON), &summary)
	if cfg.Items == nil {
		cfg.Items = []ExperimentCompareItem{}
	}
	allocMode := summary.AllocationMode
	if allocMode == "" {
		allocMode = AllocationModeAccountEquity
		summary.AllocationMode = allocMode
	}

	activeBench := rec.BenchmarkSymbol
	overrideSym := strings.ToUpper(strings.TrimSpace(benchmarkOverride))
	if overrideSym != "" && overrideSym != strings.ToUpper(strings.TrimSpace(rec.BenchmarkSymbol)) {
		activeBench = overrideSym
		dates := make([]string, len(pts))
		dailyRet := make(map[string]float64, len(pts))
		for i, pt := range pts {
			dates[i] = pt.TradingDate
			dailyRet[pt.TradingDate] = pt.DailyReturn
		}
		benchSeries := s.loadBenchmarkSeries(activeBench, dates)
		bm := computeBenchmarkMetrics(dailyRet, dates, summary.TotalReturnPct, benchSeries)
		summary.Benchmark = &bm
		for i := range pts {
			if bc, ok := benchSeries.cumPct[pts[i].TradingDate]; ok {
				v := roundTo(bc, 2)
				pts[i].BenchmarkCumReturnPct = &v
			} else {
				pts[i].BenchmarkCumReturnPct = nil
			}
		}
	}

	return PortfolioDetail{
		ID:                rec.ID,
		Name:              rec.Name,
		Notes:             rec.Notes,
		BenchmarkSymbol:   activeBench,
		DateAlignment:     rec.DateAlignment,
		WeightingMode:     rec.WeightingMode,
		AllocationMode:    allocMode,
		FromDate:          rec.FromDate,
		ToDate:            rec.ToDate,
		InitialCapital:    rec.InitialCapital,
		CreatedAt:         rec.CreatedAt,
		ConstituentCount:  len(cfg.Items),
		Items:             cfg.Items,
		Correlation:       cfg.Correlation,
		Summary:           summary,
		EquityCurvePoints: len(pts),
		EquityCurve:       downsamplePortfolioPoints(pts, maxPortfolioCurvePts),
	}, nil
}

// DeletePortfolio deletes a saved portfolio and its equity curve points.
func (s *Service) DeletePortfolio(id int64) error {
	if id <= 0 {
		return invalidInput("invalid portfolio id")
	}
	rec, err := s.store.GetPortfolio(id)
	if err != nil {
		return err
	}
	if rec == nil {
		return ErrNotFound
	}
	if err := s.store.DeletePortfolio(id); err != nil {
		return err
	}
	s.publish(TopicPortfolios, "deleted", id, fmt.Sprintf("Deleted portfolio #%d (%s)", id, rec.Name))
	return nil
}

// ComparePortfolios compares 2..10 saved portfolios side-by-side over their common overlap (default)
// or union trading dates, rebasing all curves to 0% at the start of the comparison window.
func (s *Service) ComparePortfolios(in ComparePortfoliosInput) (PortfolioComparison, error) {
	if len(in.IDs) < minComparePortfolios {
		return PortfolioComparison{}, invalidInput(fmt.Sprintf("at least %d portfolio IDs are required", minComparePortfolios))
	}
	if len(in.IDs) > maxComparePortfolios {
		return PortfolioComparison{}, invalidInput(fmt.Sprintf("at most %d portfolios can be compared at once", maxComparePortfolios))
	}
	seen := make(map[int64]bool, len(in.IDs))
	for _, id := range in.IDs {
		if id <= 0 {
			return PortfolioComparison{}, invalidInput("portfolio IDs must be positive")
		}
		if seen[id] {
			return PortfolioComparison{}, invalidInput(fmt.Sprintf("duplicate portfolio id %d", id))
		}
		seen[id] = true
	}

	alignment, err := normalizeDateAlignment(in.DateAlignment)
	if err != nil {
		return PortfolioComparison{}, err
	}
	benchmarkSym := normalizeBenchmarkSymbol(in.BenchmarkSymbol)

	n := len(in.IDs)
	type loadedPortfolio struct {
		rec       store.PortfolioRecord
		cfg       portfolioPersistedConfig
		allocMode string
		dailyRet  map[string]float64
		datesSet  map[string]struct{}
	}
	loaded := make([]loadedPortfolio, 0, n)
	unionDatesSet := make(map[string]struct{})

	for _, id := range in.IDs {
		rec, err := s.store.GetPortfolio(id)
		if err != nil {
			return PortfolioComparison{}, err
		}
		if rec == nil {
			return PortfolioComparison{}, ErrNotFound
		}
		pts, err := s.store.ListPortfolioEquityPoints(id)
		if err != nil {
			return PortfolioComparison{}, err
		}
		var cfg portfolioPersistedConfig
		_ = json.Unmarshal([]byte(rec.ConfigJSON), &cfg)
		var sum BlendedPortfolioSummary
		_ = json.Unmarshal([]byte(rec.SummaryJSON), &sum)
		allocMode := sum.AllocationMode
		if allocMode == "" {
			allocMode = AllocationModeAccountEquity
		}

		dRet := make(map[string]float64, len(pts))
		dSet := make(map[string]struct{}, len(pts))
		for _, pt := range pts {
			dRet[pt.TradingDate] = pt.DailyReturn
			dSet[pt.TradingDate] = struct{}{}
			unionDatesSet[pt.TradingDate] = struct{}{}
		}
		loaded = append(loaded, loadedPortfolio{
			rec:       *rec,
			cfg:       cfg,
			allocMode: allocMode,
			dailyRet:  dRet,
			datesSet:  dSet,
		})
	}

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
			return PortfolioComparison{}, invalidInput(
				fmt.Sprintf("selected portfolios have only %d overlapping trading day(s); at least 2 are required for overlap alignment (or switch date_alignment to 'union')", len(alignedDates)),
			)
		}
	} else {
		for d := range unionDatesSet {
			alignedDates = append(alignedDates, d)
		}
		sort.Strings(alignedDates)
	}

	benchSeries := s.loadBenchmarkSeries(benchmarkSym, alignedDates)

	// N×N correlation matrix across alignedDates.
	labels := make([]string, n)
	idKeys := make([]string, n)
	for i, lp := range loaded {
		labels[i] = fmt.Sprintf("#%d %s", lp.rec.ID, lp.rec.Name)
		idKeys[i] = strconv.FormatInt(lp.rec.ID, 10)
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

	// Simulate rebased curves for each portfolio over alignedDates.
	portEq := make([]float64, n)
	portPeak := make([]float64, n)
	portCumRet := make([]float64, n)
	portMaxDD := make([]float64, n)
	portMaxDDUSD := make([]float64, n)
	portPoints := make([][]store.EquityPointRecord, n)
	portDailyRetSlice := make([][]float64, n)
	portDailyPLSlice := make([][]float64, n)
	for i, lp := range loaded {
		base := lp.rec.InitialCapital
		if base <= 1e-9 {
			base = 100000
		}
		portEq[i] = base
		portPeak[i] = base
		portPoints[i] = make([]store.EquityPointRecord, 0, len(alignedDates))
		portDailyRetSlice[i] = make([]float64, 0, len(alignedDates))
		portDailyPLSlice[i] = make([]float64, 0, len(alignedDates))
	}

	fullSeries := make([]PortfolioComparePoint, 0, len(alignedDates))
	for _, d := range alignedDates {
		retMap := make(map[string]float64, n)
		ddMap := make(map[string]float64, n)
		for i, lp := range loaded {
			base := lp.rec.InitialCapital
			if base <= 1e-9 {
				base = 100000
			}
			r := lp.dailyRet[d]
			var pl, ddPct float64
			if lp.allocMode == AllocationModeMarginNormalized {
				pl = r * base
				portCumRet[i] += r
				portEq[i] = base * (1.0 + portCumRet[i])
				if portEq[i] > portPeak[i] {
					portPeak[i] = portEq[i]
				}
				ddUSD := portPeak[i] - portEq[i]
				if ddUSD > portMaxDDUSD[i] {
					portMaxDDUSD[i] = ddUSD
				}
				ddPct = (ddUSD / base) * 100.0
				if ddPct > portMaxDD[i] {
					portMaxDD[i] = ddPct
				}
			} else {
				prevEq := portEq[i]
				portEq[i] *= (1.0 + r)
				pl = portEq[i] - prevEq
				if portEq[i] > portPeak[i] {
					portPeak[i] = portEq[i]
				}
				ddUSD := portPeak[i] - portEq[i]
				if ddUSD > portMaxDDUSD[i] {
					portMaxDDUSD[i] = ddUSD
				}
				if portPeak[i] > 1e-9 {
					ddPct = (ddUSD / portPeak[i]) * 100.0
					if ddPct > portMaxDD[i] {
						portMaxDD[i] = ddPct
					}
				}
			}
			portDailyRetSlice[i] = append(portDailyRetSlice[i], r)
			portDailyPLSlice[i] = append(portDailyPLSlice[i], pl)
			portPoints[i] = append(portPoints[i], store.EquityPointRecord{
				Timestamp:   d,
				TotalEquity: portEq[i],
			})
			retMap[idKeys[i]] = roundTo(((portEq[i]-base)/base)*100.0, 2)
			ddMap[idKeys[i]] = -roundTo(ddPct, 2)
		}
		var benchPtr *float64
		if bc, ok := benchSeries.cumPct[d]; ok {
			v := roundTo(bc, 2)
			benchPtr = &v
		}
		fullSeries = append(fullSeries, PortfolioComparePoint{
			Date:               d,
			BenchmarkReturnPct: benchPtr,
			ReturnsPct:         retMap,
			DrawdownsPct:       ddMap,
		})
	}

	items := make([]PortfolioCompareItem, n)
	datesTruncated := false
	for i, lp := range loaded {
		base := lp.rec.InitialCapital
		if base <= 1e-9 {
			base = 100000
		}
		trunc := len(lp.datesSet) - len(alignedDates)
		if trunc < 0 {
			trunc = 0
		}
		if trunc > 0 {
			datesTruncated = true
		}
		totRetPct := ((portEq[i] - base) / base) * 100.0
		annRetPct := 0.0
		if len(alignedDates) > 0 && base > 1e-9 {
			if lp.allocMode == AllocationModeMarginNormalized {
				annRetPct = totRetPct * (252.0 / float64(len(alignedDates)))
			} else if portEq[i] > 0 {
				years := float64(len(alignedDates)) / 252.0
				if years > 0 {
					annRetPct = (math.Pow(portEq[i]/base, 1.0/years) - 1.0) * 100.0
				}
			}
		}
		eqM := computeRiskMetricsFromDailyReturns(portDailyRetSlice[i], portDailyPLSlice[i], portPoints[i], base, annRetPct, portMaxDD[i])
		annVol := dailyReturnStdDev(lp.dailyRet, alignedDates) * math.Sqrt(252.0) * 100.0
		bm := computeBenchmarkMetrics(lp.dailyRet, alignedDates, totRetPct, benchSeries)
		pRoMaD := 0.0
		if portMaxDDUSD[i] > 1e-9 {
			pRoMaD = roundTo((portEq[i]-base)/portMaxDDUSD[i], 2)
		}

		items[i] = PortfolioCompareItem{
			ID:                  lp.rec.ID,
			Name:                lp.rec.Name,
			OrigFromDate:        lp.rec.FromDate,
			OrigToDate:          lp.rec.ToDate,
			TruncatedDays:       trunc,
			ConstituentCount:    len(lp.cfg.Items),
			WeightingMode:       lp.rec.WeightingMode,
			AllocationMode:      lp.allocMode,
			InitialCapital:      roundTo(base, 2),
			TotalReturnPct:      roundTo(totRetPct, 2),
			AnnualizedReturnPct: roundTo(annRetPct, 2),
			AnnualizedVolPct:    roundTo(annVol, 2),
			MaxDrawdownPct:      roundTo(portMaxDD[i], 2),
			MaxDrawdownUSD:      roundTo(portMaxDDUSD[i], 2),
			RoMaD:               pRoMaD,
			SharpeRatio:         eqM.sharpeRatio,
			SortinoRatio:        eqM.sortinoRatio,
			CalmarRatio:         eqM.calmarRatio,
			LongestDrawdownDays: eqM.longestDrawdownDays,
			WorstDayPL:          eqM.worstDayPL,
			CVaR95:              eqM.cvar95,
			Benchmark:           &bm,
		}
	}

	includeSeries := true
	if in.IncludeSeries != nil {
		includeSeries = *in.IncludeSeries
	}
	var outSeries []PortfolioComparePoint
	if includeSeries {
		outSeries = downsamplePortfolioCompareSeries(fullSeries, maxCompareSeriesPts)
	}

	fromDate, toDate := "", ""
	if len(alignedDates) > 0 {
		fromDate = alignedDates[0]
		toDate = alignedDates[len(alignedDates)-1]
	}

	return PortfolioComparison{
		DateAlignment:   alignment,
		BenchmarkSymbol: benchmarkSym,
		FromDate:        fromDate,
		ToDate:          toDate,
		TradingDays:     len(alignedDates),
		DatesTruncated:  datesTruncated,
		TotalPoints:     len(fullSeries),
		Items:           items,
		Correlation: PortfolioCorrelationMatrix{
			PortfolioIDs: append([]int64(nil), in.IDs...),
			Labels:       labels,
			Matrix:       matrix,
			OverlapDays:  overlaps,
		},
		Series: outSeries,
	}, nil
}

func downsamplePortfolioPoints(pts []store.PortfolioEquityPointRecord, maxPts int) []store.PortfolioEquityPointRecord {
	if len(pts) <= maxPts || maxPts < 5 {
		return pts
	}
	keep := make(map[int]bool, maxPts)
	keep[0] = true
	keep[len(pts)-1] = true
	minIdx, maxIdx, worstDDIdx := 0, 0, 0
	for i, p := range pts {
		if p.CumReturnPct < pts[minIdx].CumReturnPct {
			minIdx = i
		}
		if p.CumReturnPct > pts[maxIdx].CumReturnPct {
			maxIdx = i
		}
		if p.DrawdownPct < pts[worstDDIdx].DrawdownPct {
			worstDDIdx = i
		}
	}
	keep[minIdx] = true
	keep[maxIdx] = true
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
	out := make([]store.PortfolioEquityPointRecord, 0, len(indices))
	for _, idx := range indices {
		out = append(out, pts[idx])
	}
	return out
}

func downsamplePortfolioCompareSeries(pts []PortfolioComparePoint, maxPts int) []PortfolioComparePoint {
	if len(pts) <= maxPts || maxPts < 3 {
		return pts
	}
	keep := make(map[int]bool, maxPts)
	keep[0] = true
	keep[len(pts)-1] = true
	step := float64(len(pts)-1) / float64(maxPts-2)
	for pos := 0.0; len(keep) < maxPts && int(math.Round(pos)) < len(pts); pos += step {
		keep[int(math.Round(pos))] = true
	}
	indices := make([]int, 0, len(keep))
	for idx := range keep {
		indices = append(indices, idx)
	}
	sort.Ints(indices)
	out := make([]PortfolioComparePoint, 0, len(indices))
	for _, idx := range indices {
		out = append(out, pts[idx])
	}
	return out
}
