package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"lazyoption/internal/broker"
	"lazyoption/internal/domain"
	"lazyoption/internal/engine"
	"lazyoption/internal/marketdata"
	"lazyoption/internal/replay"
	"lazyoption/internal/settings"
	"lazyoption/internal/store"
)

// DefaultMaxConcurrentExperiments is the maximum number of replay experiments
// allowed to execute simultaneously; additional experiments wait in "queued" state.
const DefaultMaxConcurrentExperiments = 8

const (
	// DefaultExperimentPageLimit is the default page size for experiment sub-resource lists.
	DefaultExperimentPageLimit = 50
	// MaxExperimentPageLimit is the maximum page size accepted for experiment sub-resource lists.
	MaxExperimentPageLimit = 200
	// maxExperimentInternalFetch is an internal upper bound when loading experiment records from SQLite
	// prior to backend filtering, sorting, and pagination.
	maxExperimentInternalFetch = 100000
)

func normalizeExperimentPage(limit, offset int) (int, int) {
	if limit <= 0 {
		limit = DefaultExperimentPageLimit
	} else if limit > MaxExperimentPageLimit {
		limit = MaxExperimentPageLimit
	}
	if offset < 0 {
		offset = 0
	}
	return limit, offset
}

func paginateExperimentSlice[T any](items []T, limit, offset int) ([]T, int, int, int, bool) {
	limit, offset = normalizeExperimentPage(limit, offset)
	total := len(items)
	if offset >= total {
		return []T{}, total, limit, offset, false
	}
	end := offset + limit
	if end > total {
		end = total
	}
	page := items[offset:end]
	if page == nil {
		page = []T{}
	}
	return page, total, limit, offset, end < total
}

// ExperimentOrdersQuery configures backend filtering, sorting, and pagination for experiment orders.
type ExperimentOrdersQuery struct {
	Status     string `json:"status,omitempty"`
	Symbol     string `json:"symbol,omitempty"`
	StrategyID *int64 `json:"strategy_id,omitempty"`
	SortDir    string `json:"sort_dir,omitempty"` // desc (default) or asc
	Limit      int    `json:"limit,omitempty"`
	Offset     int    `json:"offset,omitempty"`
}

// ExperimentOrdersPage is a paginated list of simulated experiment orders.
type ExperimentOrdersPage struct {
	Items   []store.TradeOrderRecord `json:"items"`
	Total   int                      `json:"total"`
	Limit   int                      `json:"limit"`
	Offset  int                      `json:"offset"`
	HasMore bool                     `json:"has_more"`
}

// ExperimentSignalsQuery configures backend filtering, sorting, and pagination for experiment signals.
type ExperimentSignalsQuery struct {
	Symbol     string `json:"symbol,omitempty"`
	Structure  string `json:"structure,omitempty"`
	StrategyID *int64 `json:"strategy_id,omitempty"`
	RunID      *int64 `json:"run_id,omitempty"`
	SortBy     string `json:"sort_by,omitempty"`  // time (default), annual_return, net_credit
	SortDir    string `json:"sort_dir,omitempty"` // desc (default) or asc
	Limit      int    `json:"limit,omitempty"`
	Offset     int    `json:"offset,omitempty"`
}

// ExperimentSignalsPage is a paginated list of signals generated during an experiment.
type ExperimentSignalsPage struct {
	Items   []store.SignalRecord `json:"items"`
	Total   int                  `json:"total"`
	Limit   int                  `json:"limit"`
	Offset  int                  `json:"offset"`
	HasMore bool                 `json:"has_more"`
}

// ExperimentLedgerQuery configures backend filtering, sorting, and pagination for experiment ledger events.
type ExperimentLedgerQuery struct {
	EventType string `json:"event_type,omitempty"`
	Symbol    string `json:"symbol,omitempty"`
	SortDir   string `json:"sort_dir,omitempty"` // asc (default) or desc
	Limit     int    `json:"limit,omitempty"`
	Offset    int    `json:"offset,omitempty"`
}

// ExperimentLedgerPage is a paginated list of cash and PnL ledger events for an experiment.
type ExperimentLedgerPage struct {
	Items   []store.LedgerEventRecord `json:"items"`
	Total   int                       `json:"total"`
	Limit   int                       `json:"limit"`
	Offset  int                       `json:"offset"`
	HasMore bool                      `json:"has_more"`
}

// MaxConcurrentExperiments returns the current concurrency limit for replay experiments.
func (s *Service) MaxConcurrentExperiments() int {
	return cap(s.experimentSemaphore())
}

// SetMaxConcurrentExperiments overrides the experiment concurrency limit (must be >= 1; intended for tests).
func (s *Service) SetMaxConcurrentExperiments(limit int) {
	if limit < 1 {
		limit = 1
	}
	s.expMu.Lock()
	s.expSem = make(chan struct{}, limit)
	s.expMu.Unlock()
}

func (s *Service) experimentSemaphore() chan struct{} {
	s.expMu.Lock()
	defer s.expMu.Unlock()
	if s.expSem == nil {
		s.expSem = make(chan struct{}, DefaultMaxConcurrentExperiments)
	}
	return s.expSem
}

func (s *Service) registerExperimentCancel(id int64, cancel context.CancelFunc) {
	s.expMu.Lock()
	if s.expCancels == nil {
		s.expCancels = make(map[int64]context.CancelFunc)
	}
	s.expCancels[id] = cancel
	s.expMu.Unlock()
}

func (s *Service) unregisterExperimentCancel(id int64) {
	s.expMu.Lock()
	delete(s.expCancels, id)
	s.expMu.Unlock()
}

func (s *Service) cancelExperiment(id int64) {
	s.expMu.Lock()
	cancel, ok := s.expCancels[id]
	delete(s.expCancels, id)
	s.expMu.Unlock()
	if ok && cancel != nil {
		cancel()
	}
}

func (s *Service) cancelAllExperiments() {
	s.expMu.Lock()
	cancels := make([]context.CancelFunc, 0, len(s.expCancels))
	for id, fn := range s.expCancels {
		if fn != nil {
			cancels = append(cancels, fn)
		}
		delete(s.expCancels, id)
	}
	s.expMu.Unlock()
	for _, fn := range cancels {
		fn()
	}
}

func (s *Service) recoverInterruptedExperiments() {
	if s.store == nil {
		return
	}
	if n, err := s.store.FailInterruptedExperiments(); err == nil && n > 0 {
		s.publish(TopicExperiments, "recovered", 0, fmt.Sprintf("Marked %d interrupted experiment(s) as failed", n))
	}
}

// ExperimentDetail is the hydrated view of an experiment with equity curve, positions, and performance.
type ExperimentDetail struct {
	store.ExperimentRecord
	EquityCurvePoints int                         `json:"equity_curve_points"`
	EquityCurve       []domain.EquityPoint        `json:"equity_curve"`
	FinalPositions    []broker.Position           `json:"final_positions"`
	Performance       []store.StrategyPerformance `json:"performance"`
	TradeSummary      *ExperimentTradeSummary     `json:"trade_summary,omitempty"`
	ProgressPct       float64                     `json:"progress_pct,omitempty"`
	CompletedDays     int                         `json:"completed_days,omitempty"`
	TotalDays         int                         `json:"total_days,omitempty"`
	CurrentDate       string                      `json:"current_date,omitempty"`
}

// ExperimentDetailOptions controls which optional heavy sub-payloads are loaded by GetExperimentDetail.
type ExperimentDetailOptions struct {
	IncludeEquityCurve        bool
	IncludeStrategiesSnapshot bool
	IncludeSummary            bool
}

func (s *Service) setExperimentProgress(id int64, p replay.Progress) {
	s.expMu.Lock()
	if s.expProgress == nil {
		s.expProgress = make(map[int64]replay.Progress)
	}
	s.expProgress[id] = p
	s.expMu.Unlock()
}

func (s *Service) clearExperimentProgress(id int64) {
	s.expMu.Lock()
	delete(s.expProgress, id)
	s.expMu.Unlock()
}

func (s *Service) getExperimentProgress(id int64) (replay.Progress, bool) {
	s.expMu.Lock()
	p, ok := s.expProgress[id]
	s.expMu.Unlock()
	return p, ok
}

// CreateExperimentInput holds parameters for creating and starting a replay experiment.
type CreateExperimentInput struct {
	Name               string                   `json:"name,omitempty"`
	Tags               []string                 `json:"tags,omitempty"`
	FromDate           string                   `json:"from_date"`
	ToDate             string                   `json:"to_date"`
	InitialCash        float64                  `json:"initial_cash,omitempty"`
	Commission         *float64                 `json:"commission,omitempty"`
	Slippage           *float64                 `json:"slippage,omitempty"`
	RiskFreeRate       float64                  `json:"risk_free_rate,omitempty"`
	StrategyIDs        []int64                  `json:"strategy_ids,omitempty"`
	StrategiesSnapshot []store.StrategyRecord   `json:"strategies_snapshot,omitempty"`
	RiskPolicy         engine.PortfolioRiskSpec `json:"risk_policy,omitempty"`
	APIKey             string                   `json:"api_key,omitempty"`
	AutoDownload       bool                     `json:"auto_download,omitempty"`
}

// UpdateExperimentInput holds mutable organization metadata for an experiment.
// Backtest configuration and results remain strictly immutable.
type UpdateExperimentInput struct {
	Name *string   `json:"name,omitempty"`
	Tags *[]string `json:"tags,omitempty"`
}

// BatchDeleteExperimentsInput identifies experiments to delete in one operation.
type BatchDeleteExperimentsInput struct {
	IDs []int64 `json:"ids"`
}

// BatchDeleteExperimentsResult reports which experiments were deleted.
type BatchDeleteExperimentsResult struct {
	DeletedIDs   []int64 `json:"deleted_ids"`
	DeletedCount int     `json:"deleted_count"`
}

// BatchUpdateExperimentTagsInput adds and/or removes tags across multiple experiments.
type BatchUpdateExperimentTagsInput struct {
	IDs        []int64  `json:"ids"`
	AddTags    []string `json:"add_tags,omitempty"`
	RemoveTags []string `json:"remove_tags,omitempty"`
}

// BatchUpdateExperimentTagsResult reports the experiments updated by a batch tag mutation.
type BatchUpdateExperimentTagsResult struct {
	UpdatedIDs   []int64  `json:"updated_ids"`
	UpdatedCount int      `json:"updated_count"`
	AddTags      []string `json:"add_tags"`
	RemoveTags   []string `json:"remove_tags"`
}

// ExperimentSignalsResult pairs an experiment's scan runs and signals.
type ExperimentSignalsResult struct {
	Runs    []store.ScanRunRecord `json:"runs"`
	Signals []store.SignalRecord  `json:"signals"`
}

func (s *Service) toExperimentDetail(rec store.ExperimentRecord, includeEquityCurve bool, equityPointCount int) ExperimentDetail {
	dto := ExperimentDetail{
		ExperimentRecord:  rec,
		EquityCurvePoints: equityPointCount,
		EquityCurve:       []domain.EquityPoint{},
		FinalPositions:    []broker.Position{},
		Performance:       []store.StrategyPerformance{},
	}

	if includeEquityCurve {
		if pts, err := s.store.ListExperimentEquityPoints(rec.ID); err == nil && len(pts) > 0 {
			dto.EquityCurve = make([]domain.EquityPoint, 0, len(pts))
			for _, pt := range pts {
				ts, _ := time.Parse(time.RFC3339, pt.Timestamp)
				dto.EquityCurve = append(dto.EquityCurve, domain.EquityPoint{
					Timestamp:    ts,
					TotalEquity:  pt.TotalEquity,
					TotalCash:    pt.TotalCash,
					OptionBP:     pt.OptionBP,
					UnrealizedPL: pt.UnrealizedPL,
					RealizedPL:   pt.RealizedPL,
				})
			}
			dto.EquityCurvePoints = len(dto.EquityCurve)
		}
	}

	if strings.TrimSpace(rec.FinalPositionsJSON) != "" {
		_ = json.Unmarshal([]byte(rec.FinalPositionsJSON), &dto.FinalPositions)
	}
	if strings.TrimSpace(rec.PerformanceJSON) != "" {
		_ = json.Unmarshal([]byte(rec.PerformanceJSON), &dto.Performance)
	}
	if dto.EquityCurve == nil {
		dto.EquityCurve = []domain.EquityPoint{}
	}
	if dto.FinalPositions == nil {
		dto.FinalPositions = []broker.Position{}
	}
	if dto.Performance == nil {
		dto.Performance = []store.StrategyPerformance{}
	}
	if dto.Tags == nil {
		dto.Tags = []string{}
	}
	if rec.Status == "running" {
		if p, ok := s.getExperimentProgress(rec.ID); ok {
			dto.ProgressPct = p.ProgressPct
			dto.CompletedDays = p.CompletedDays
			dto.TotalDays = p.TotalDays
			dto.CurrentDate = p.CurrentDate
		}
	} else if rec.Status == "completed" {
		dto.ProgressPct = 100
		if dto.EquityCurvePoints > 0 {
			dto.CompletedDays = dto.EquityCurvePoints
			dto.TotalDays = dto.EquityCurvePoints
		}
	}
	return dto
}

// ListExperiments returns recent experiments as lightweight summaries (without loading full equity curves).
func (s *Service) ListExperiments(limit int) ([]ExperimentDetail, error) {
	items, _, err := s.ListExperimentsPage(limit, 0)
	return items, err
}

// ListExperimentsPage returns paginated lightweight experiment summaries along with the total SQL count.
func (s *Service) ListExperimentsPage(limit, offset int) ([]ExperimentDetail, int, error) {
	return s.QueryExperimentsPage(store.ExperimentListQuery{
		Limit:  limit,
		Offset: offset,
	})
}

// QueryExperimentsPage returns SQL-filtered, SQL-sorted, and paginated lightweight experiment summaries.
func (s *Service) QueryExperimentsPage(q store.ExperimentListQuery) ([]ExperimentDetail, int, error) {
	if q.Limit <= 0 {
		q.Limit = 100
	} else if q.Limit > 200 {
		q.Limit = 200
	}
	if q.Offset < 0 {
		q.Offset = 0
	}
	if q.MinTrades < 0 {
		q.MinTrades = 0
	}
	list, total, err := s.store.QueryExperiments(q)
	if err != nil {
		return nil, 0, err
	}
	ids := make([]int64, 0, len(list))
	for _, rec := range list {
		ids = append(ids, rec.ID)
	}
	eqCounts, err := s.store.CountExperimentEquityPoints(ids)
	if err != nil {
		eqCounts = map[int64]int{}
	}
	out := make([]ExperimentDetail, 0, len(list))
	for _, rec := range list {
		out = append(out, s.toExperimentDetail(rec, false, eqCounts[rec.ID]))
	}
	return out, total, nil
}

// GetExperiment returns a single experiment by ID with its full equity curve and strategy snapshots.
func (s *Service) GetExperiment(id int64) (ExperimentDetail, error) {
	return s.GetExperimentDetail(id, ExperimentDetailOptions{
		IncludeEquityCurve:        true,
		IncludeStrategiesSnapshot: true,
	})
}

// GetExperimentDetail returns a single experiment by ID with caller-selected optional payloads
// (equity curve, strategy snapshots, and aggregate trade summary).
func (s *Service) GetExperimentDetail(id int64, opts ExperimentDetailOptions) (ExperimentDetail, error) {
	if id <= 0 {
		return ExperimentDetail{}, invalidInput("invalid experiment id")
	}
	rec, err := s.store.GetExperiment(id)
	if err != nil {
		return ExperimentDetail{}, err
	}
	if rec == nil {
		return ExperimentDetail{}, ErrNotFound
	}
	eqCount := 0
	if !opts.IncludeEquityCurve {
		if counts, cErr := s.store.CountExperimentEquityPoints([]int64{id}); cErr == nil {
			eqCount = counts[id]
		}
	}
	detail := s.toExperimentDetail(*rec, opts.IncludeEquityCurve, eqCount)
	if !opts.IncludeEquityCurve {
		detail.EquityCurve = nil
	}
	if !opts.IncludeStrategiesSnapshot {
		detail.StrategiesSnapshot = nil
	}
	if opts.IncludeSummary {
		if tl, tErr := s.GetExperimentTimeline(id, ExperimentTimelineQuery{Limit: 1}); tErr == nil {
			sum := tl.Summary
			detail.TradeSummary = &sum
		}
	}
	return detail, nil
}

func isExperimentActiveStatus(status string) bool {
	return status == "queued" || status == "running"
}

// WaitForExperiment blocks until experiment id leaves queued/running status, ctx is canceled,
// or timeout elapses, using the in-process EventBus rather than polling.
func (s *Service) WaitForExperiment(ctx context.Context, id int64, timeout time.Duration) (ExperimentDetail, error) {
	if id <= 0 {
		return ExperimentDetail{}, invalidInput("invalid experiment id")
	}
	if timeout <= 0 {
		timeout = 60 * time.Second
	} else if timeout > 300*time.Second {
		timeout = 300 * time.Second
	}

	detailOpts := ExperimentDetailOptions{
		IncludeEquityCurve:        false,
		IncludeStrategiesSnapshot: false,
	}

	// Subscribe BEFORE checking initial status so a completion event emitted concurrently
	// cannot be missed between the initial read and entering the select loop.
	var ch <-chan Event
	unsub := func() {}
	if s.events != nil {
		ch, unsub = s.events.Subscribe(64)
	}
	defer unsub()

	exp, err := s.GetExperimentDetail(id, detailOpts)
	if err != nil {
		return ExperimentDetail{}, err
	}
	if !isExperimentActiveStatus(exp.Status) {
		return exp, nil
	}

	timer := time.NewTimer(timeout)
	defer timer.Stop()

	for isExperimentActiveStatus(exp.Status) {
		select {
		case <-ctx.Done():
			return exp, nil
		case <-timer.C:
			return exp, nil
		case evt, ok := <-ch:
			if !ok {
				if latest, gErr := s.GetExperimentDetail(id, detailOpts); gErr == nil {
					exp = latest
				}
				return exp, nil
			}
			if evt.Topic != TopicExperiments {
				continue
			}
			if evt.ResourceID != id && evt.ResourceID != 0 {
				continue
			}
			if evt.Action == "progress" {
				continue
			}
			latest, gErr := s.GetExperimentDetail(id, detailOpts)
			if gErr != nil {
				if errors.Is(gErr, ErrNotFound) {
					return ExperimentDetail{}, gErr
				}
				continue
			}
			exp = latest
		}
	}
	return exp, nil
}

// CreateExperiment validates inputs, creates an experiment record, and launches async replay execution.
func (s *Service) CreateExperiment(req CreateExperimentInput) (ExperimentDetail, error) {
	loc := nyLocation()
	fromDate, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(req.FromDate), loc)
	if err != nil {
		return ExperimentDetail{}, invalidInput("invalid from_date (expected YYYY-MM-DD)")
	}
	toDate, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(req.ToDate), loc)
	if err != nil {
		return ExperimentDetail{}, invalidInput("invalid to_date (expected YYYY-MM-DD)")
	}
	if toDate.Before(fromDate) {
		return ExperimentDetail{}, invalidInput("to_date must be >= from_date")
	}
	toEnd := time.Date(toDate.Year(), toDate.Month(), toDate.Day(), 23, 59, 59, 0, loc)

	if len(req.StrategyIDs) == 0 && len(req.StrategiesSnapshot) == 0 {
		return ExperimentDetail{}, invalidInput("at least one strategy is required (provide strategies_snapshot or strategy_ids)")
	}

	var snapshots []store.StrategyRecord
	usedGlobalIDs := make(map[int64]bool)
	symSet := make(map[string]struct{})

	if len(req.StrategyIDs) > 0 {
		allStrats, err := s.store.ListStrategies()
		if err != nil {
			return ExperimentDetail{}, err
		}
		byID := make(map[int64]store.StrategyRecord, len(allStrats))
		for _, st := range allStrats {
			byID[st.ID] = st
		}
		for _, id := range req.StrategyIDs {
			st, ok := byID[id]
			if !ok {
				return ExperimentDetail{}, invalidInput(fmt.Sprintf("strategy %d not found", id))
			}
			if usedGlobalIDs[st.ID] {
				continue
			}
			snapshots = append(snapshots, st)
			usedGlobalIDs[st.ID] = true
		}
	}

	for i, st := range req.StrategiesSnapshot {
		if msg := validateStrategySpecInputs(st); msg != "" {
			return ExperimentDetail{}, invalidInput(fmt.Sprintf("strategies_snapshot[%d]: %s", i, msg))
		}
		st = store.NormalizeStrategyRecord(st)
		snapshots = append(snapshots, st)
	}

	resolvedIDs := make([]int64, len(snapshots))
	for i := range snapshots {
		snapshots[i].ID = int64(i + 1)
		resolvedIDs[i] = snapshots[i].ID
	}

	if err := engine.ValidatePortfolioRisk(req.RiskPolicy); err != nil {
		return ExperimentDetail{}, invalidInput(err.Error())
	}
	if len(snapshots) == 0 {
		return ExperimentDetail{}, invalidInput("at least one strategy is required (provide strategies_snapshot or strategy_ids)")
	}
	for _, st := range snapshots {
		for _, sym := range st.Spec.Symbols {
			if clean := strings.ToUpper(strings.TrimSpace(sym)); clean != "" {
				symSet[clean] = struct{}{}
			}
		}
	}

	cache, err := s.openCacheStore()
	if err != nil {
		return ExperimentDetail{}, err
	}
	stats, err := cache.Stats()
	if err != nil {
		return ExperimentDetail{}, err
	}
	apiKey := s.settings.Get().ResolveDatabentoAPIKey(req.APIKey)
	if !stats.Exists && !(req.AutoDownload && apiKey != "") {
		return ExperimentDetail{}, invalidInput("no offline market data available; download Databento data first or enable auto-download with an API key")
	}

	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = fmt.Sprintf("Replay %s → %s", req.FromDate, req.ToDate)
	}
	tags, err := store.NormalizeExperimentTags(req.Tags)
	if err != nil {
		return ExperimentDetail{}, invalidInput(err.Error())
	}
	if req.InitialCash <= 0 {
		req.InitialCash = 100000
	}
	commission := 0.65
	if req.Commission != nil && *req.Commission >= 0 {
		commission = *req.Commission
	}
	slippage := 0.0
	if req.Slippage != nil {
		if *req.Slippage < 0 || *req.Slippage > 1 {
			return ExperimentDetail{}, invalidInput("slippage must be between 0 and 1 (half-spread fraction)")
		}
		slippage = *req.Slippage
	}
	if req.RiskFreeRate <= 0 {
		req.RiskFreeRate = settings.DefaultRiskFreeRate
	}

	sem := s.experimentSemaphore()
	acquired := false
	select {
	case sem <- struct{}{}:
		acquired = true
	default:
	}

	initialStatus := "queued"
	if acquired {
		initialStatus = "running"
	}

	created, err := s.store.CreateExperiment(store.ExperimentRecord{
		Name:               name,
		Tags:               tags,
		Status:             initialStatus,
		FromDate:           strings.TrimSpace(req.FromDate),
		ToDate:             strings.TrimSpace(req.ToDate),
		InitialCash:        req.InitialCash,
		Commission:         commission,
		Slippage:           slippage,
		RiskFreeRate:       req.RiskFreeRate,
		StrategyIDs:        resolvedIDs,
		StrategiesSnapshot: snapshots,
		RiskPolicy:         req.RiskPolicy,
	})
	if err != nil {
		if acquired {
			<-sem
		}
		return ExperimentDetail{}, err
	}

	symbols := make([]string, 0, len(symSet))
	for sym := range symSet {
		symbols = append(symbols, sym)
	}

	expCtx, cancel := context.WithCancel(context.Background())
	s.registerExperimentCancel(created.ID, cancel)

	if acquired {
		s.publish(TopicExperiments, "created", created.ID, fmt.Sprintf("Started experiment: %s", created.Name))
	} else {
		s.publish(TopicExperiments, "created", created.ID, fmt.Sprintf("Queued experiment: %s", created.Name))
	}
	go s.executeExperimentAsync(expCtx, sem, acquired, created, fromDate, toEnd, symbols, apiKey, req.AutoDownload)

	return s.toExperimentDetail(created, false, 0), nil
}

func resolveExperimentDTEBounds(strategies []store.StrategyRecord) (int, int) {
	if len(strategies) == 0 {
		return 0, -1
	}
	minDTE := -1
	maxDTE := 0
	for _, st := range strategies {
		sMin, sMax := st.Spec.DTEBounds()
		if sMin < 0 {
			sMin = 0
		}
		if minDTE < 0 || sMin < minDTE {
			minDTE = sMin
		}
		if sMax > maxDTE {
			maxDTE = sMax
		}
	}
	if minDTE < 0 {
		minDTE = 0
	}
	return minDTE, maxDTE
}

func (s *Service) executeExperimentAsync(
	ctx context.Context,
	sem chan struct{},
	alreadyAcquired bool,
	rec store.ExperimentRecord,
	fromDate, toEnd time.Time,
	symbols []string,
	apiKey string,
	autoDownload bool,
) {
	defer s.unregisterExperimentCancel(rec.ID)

	if alreadyAcquired {
		defer func() { <-sem }()
	} else {
		select {
		case sem <- struct{}{}:
			defer func() { <-sem }()
		case <-ctx.Done():
			return
		}
		if ctx.Err() != nil {
			return
		}
		rec.Status = "running"
		if err := s.store.UpdateExperiment(rec); err != nil {
			if ctx.Err() != nil {
				return
			}
			rec.Status = "failed"
			rec.ErrorMsg = fmt.Errorf("start queued experiment: %w", err).Error()
			_ = s.store.UpdateExperiment(rec)
			s.publish(TopicExperiments, "failed", rec.ID, fmt.Sprintf("Experiment failed: %s", rec.Name))
			return
		}
		s.publish(TopicExperiments, "started", rec.ID, fmt.Sprintf("Started experiment: %s", rec.Name))
	}

	fail := func(err error) {
		if ctx.Err() != nil {
			return
		}
		rec.Status = "failed"
		rec.ErrorMsg = err.Error()
		_ = s.store.UpdateExperiment(rec)
		s.publish(TopicExperiments, "failed", rec.ID, fmt.Sprintf("Experiment failed: %s", rec.Name))
	}

	cache, err := s.openCacheStore()
	if err != nil {
		fail(err)
		return
	}

	if autoDownload && apiKey != "" && len(symbols) > 0 {
		minDTE, maxDTE := resolveExperimentDTEBounds(rec.StrategiesSnapshot)
		expID := rec.ID
		if _, err := s.mdManager.EnsureRangeBlocking(ctx, CreateMarketDataJobInput{
			APIKey:       apiKey,
			Symbols:      symbols,
			FromDate:     rec.FromDate,
			ToDate:       rec.ToDate,
			MinDTE:       minDTE,
			MaxDTE:       maxDTE,
			Concurrency:  8,
			Source:       "experiment",
			ExperimentID: &expID,
		}); err != nil {
			fail(fmt.Errorf("download market data: %w", err))
			return
		}
	}

	clock := domain.NewClock(fromDate)
	memStore := store.NewReplayStore(rec.StrategiesSnapshot, clock.Now)

	defer s.clearExperimentProgress(rec.ID)

	var lastProgressPublish time.Time
	var publishedFinalProgress bool
	provider := marketdata.NewReplayProvider(cache, clock)
	runner := replay.New(memStore, clock, provider, replay.Config{
		From:                  fromDate,
		To:                    toEnd,
		InitialCash:           rec.InitialCash,
		CommissionPerContract: rec.Commission,
		Slippage:              rec.Slippage,
		RiskFreeRate:          rec.RiskFreeRate,
		RiskPolicy:            rec.RiskPolicy,
		OnProgress: func(p replay.Progress) {
			s.setExperimentProgress(rec.ID, p)
			nowWall := time.Now()
			isFinal := p.TotalDays > 0 && p.CompletedDays >= p.TotalDays
			if isFinal && publishedFinalProgress {
				return
			}
			if lastProgressPublish.IsZero() || isFinal || nowWall.Sub(lastProgressPublish) >= 500*time.Millisecond {
				lastProgressPublish = nowWall
				if isFinal {
					publishedFinalProgress = true
				}
				s.publishData(TopicExperiments, "progress", rec.ID, "", p)
			}
		},
	})

	res, err := runner.Run(ctx)
	if err != nil {
		fail(err)
		return
	}
	if ctx.Err() != nil {
		return
	}

	ledgerRows := make([]store.LedgerEventRecord, 0, len(res.Ledger))
	for _, ev := range res.Ledger {
		ledgerRows = append(ledgerRows, store.LedgerEventRecord{
			ExperimentID:    rec.ID,
			Timestamp:       ev.Timestamp.UTC().Format(time.RFC3339),
			EventType:       ev.EventType,
			Symbol:          ev.Symbol,
			ContractSymbol:  ev.ContractSymbol,
			UnderlyingPrice: ev.UnderlyingPrice,
			Quantity:        ev.Quantity,
			CashDelta:       ev.CashDelta,
			RealizedPLDelta: ev.RealizedPLDelta,
			CashAfter:       ev.CashAfter,
			Note:            ev.Note,
		})
	}

	eqRows := make([]store.EquityPointRecord, 0, len(res.EquityCurve))
	for _, pt := range res.EquityCurve {
		eqRows = append(eqRows, store.EquityPointRecord{
			ExperimentID: rec.ID,
			Timestamp:    pt.Timestamp.Format(time.RFC3339),
			TotalEquity:  pt.TotalEquity,
			TotalCash:    pt.TotalCash,
			OptionBP:     pt.OptionBP,
			UnrealizedPL: pt.UnrealizedPL,
			RealizedPL:   pt.RealizedPL,
		})
	}

	perf, err := memStore.GetStrategyPerformance(nil)
	if err != nil || perf == nil {
		perf = []store.StrategyPerformance{}
	}

	posBytes, _ := json.Marshal(res.FinalPositions)
	perfBytes, _ := json.Marshal(perf)

	rec.Status = "completed"
	rec.ElapsedMs = res.ElapsedMs
	rec.ScanRuns = res.ScanRuns
	rec.TotalSignals = res.TotalSignals
	rec.OrdersPlaced = res.OrdersPlaced
	rec.OrdersFilled = res.OrdersFilled
	rec.OrdersExpired = res.OrdersExpired
	rec.Assignments = res.Assignments
	rec.Expirations = res.Expirations
	rec.InitialEquity = res.InitialEquity
	rec.FinalEquity = res.FinalEquity
	rec.TotalReturnPct = res.TotalReturnPct
	rec.AnnualizedReturnPct = res.AnnualizedReturnPct
	rec.MaxDrawdownPct = res.MaxDrawdownPct
	rec.RealizedPL = res.RealizedPL
	rec.UnrealizedPL = res.UnrealizedPL
	rec.TotalCommissions = res.TotalCommissions
	rec.FinalPositionsJSON = string(posBytes)
	rec.PerformanceJSON = string(perfBytes)

	runData := memStore.Snapshot()
	tradeSum := computeTradeGroupScalarSummary(runData.TradeGroups, runData.TradeOrders)
	eqMetrics := computeEquityRiskMetrics(eqRows, res.InitialEquity, res.AnnualizedReturnPct, res.MaxDrawdownPct)
	netPL := res.FinalEquity - res.InitialEquity
	if res.InitialEquity <= 0 {
		netPL = res.RealizedPL + res.UnrealizedPL
	}
	calDays := toEnd.Sub(fromDate).Hours() / 24.0
	marginM := computeMarginNormalizedMetrics(netPL, res.PeakCollateral, res.MaxDrawdownUSD, len(eqRows), calDays)

	rec.HasExtendedMetrics = true
	rec.SizingMode = inferExperimentSizingMode(rec.StrategiesSnapshot)
	rec.PeakCollateral = roundTo(res.PeakCollateral, 2)
	rec.MaxDrawdownUSD = roundTo(res.MaxDrawdownUSD, 2)
	rec.RequiredCapital = marginM.requiredCapital
	rec.RoMCPct = marginM.romcPct
	rec.AnnRoMCPct = marginM.annRoMCPct
	rec.RoRCPct = marginM.rorcPct
	rec.MaxDDMarginPct = marginM.maxDDMarginPct
	rec.RoMaD = marginM.romad
	rec.ClosedTrades = tradeSum.closedTrades
	rec.Wins = tradeSum.wins
	rec.Losses = tradeSum.losses
	rec.WinRate = tradeSum.winRate
	rec.ProfitFactor = tradeSum.profitFactor
	rec.Expectancy = tradeSum.expectancy
	rec.AvgRoRPct = tradeSum.avgRoRPct
	rec.SharpeRatio = eqMetrics.sharpeRatio
	rec.SortinoRatio = eqMetrics.sortinoRatio
	rec.CalmarRatio = eqMetrics.calmarRatio
	rec.LongestDrawdownDays = eqMetrics.longestDrawdownDays
	rec.WorstDayPL = eqMetrics.worstDayPL
	rec.CVaR95 = eqMetrics.cvar95

	runData.Experiment = rec
	runData.Ledger = ledgerRows
	runData.EquityPoints = eqRows

	if ctx.Err() != nil {
		return
	}
	if err := s.store.PersistExperimentRun(rec.ID, runData); err != nil {
		fail(fmt.Errorf("persist experiment run: %w", err))
		return
	}
	s.publish(TopicExperiments, "completed", rec.ID, fmt.Sprintf("Experiment completed: %s", rec.Name))
}

// ListExperimentOrders returns filtered, sorted, and paginated simulated orders for an experiment.
func (s *Service) ListExperimentOrders(id int64, q ExperimentOrdersQuery) (ExperimentOrdersPage, error) {
	if id <= 0 {
		return ExperimentOrdersPage{}, invalidInput("invalid experiment id")
	}
	if q.StrategyID != nil && *q.StrategyID <= 0 {
		return ExperimentOrdersPage{}, invalidInput("invalid strategy_id")
	}
	rec, err := s.store.GetExperiment(id)
	if err != nil {
		return ExperimentOrdersPage{}, err
	}
	if rec == nil {
		return ExperimentOrdersPage{}, ErrNotFound
	}
	limit, offset := normalizeExperimentPage(q.Limit, q.Offset)
	filter := store.TradeOrderFilter{
		StrategyID: q.StrategyID,
		Status:     q.Status,
		Symbol:     q.Symbol,
		SortDir:    q.SortDir,
		Limit:      limit,
		Offset:     offset,
	}
	items, total, err := s.store.QueryExperimentOrders(id, filter)
	if err != nil {
		return ExperimentOrdersPage{}, err
	}
	if items == nil {
		items = []store.TradeOrderRecord{}
	}
	return ExperimentOrdersPage{
		Items:   items,
		Total:   total,
		Limit:   limit,
		Offset:  offset,
		HasMore: offset+len(items) < total,
	}, nil
}

// ListExperimentSignals returns filtered, sorted, and paginated signals generated during an experiment.
func (s *Service) ListExperimentSignals(id int64, q ExperimentSignalsQuery) (ExperimentSignalsPage, error) {
	if id <= 0 {
		return ExperimentSignalsPage{}, invalidInput("invalid experiment id")
	}
	if q.StrategyID != nil && *q.StrategyID <= 0 {
		return ExperimentSignalsPage{}, invalidInput("invalid strategy_id")
	}
	rec, err := s.store.GetExperiment(id)
	if err != nil {
		return ExperimentSignalsPage{}, err
	}
	if rec == nil {
		return ExperimentSignalsPage{}, ErrNotFound
	}
	limit, offset := normalizeExperimentPage(q.Limit, q.Offset)
	sortBy := strings.ToLower(strings.TrimSpace(q.SortBy))
	if sortBy == "" {
		sortBy = "time"
	}
	sortDir := strings.ToLower(strings.TrimSpace(q.SortDir))
	if sortDir != "asc" && sortDir != "desc" {
		sortDir = "desc"
	}
	filter := store.SignalFilter{
		RunID:      q.RunID,
		StrategyID: q.StrategyID,
		Structure:  q.Structure,
		Symbol:     q.Symbol,
		SortBy:     sortBy,
		SortDir:    sortDir,
		Limit:      limit,
		Offset:     offset,
	}
	items, total, err := s.store.QueryExperimentSignals(id, filter)
	if err != nil {
		return ExperimentSignalsPage{}, err
	}
	if items == nil {
		items = []store.SignalRecord{}
	}
	return ExperimentSignalsPage{
		Items:   items,
		Total:   total,
		Limit:   limit,
		Offset:  offset,
		HasMore: offset+len(items) < total,
	}, nil
}

// ListExperimentLedger returns filtered, sorted, and paginated cash and PnL ledger events for an experiment.
func (s *Service) ListExperimentLedger(id int64, q ExperimentLedgerQuery) (ExperimentLedgerPage, error) {
	if id <= 0 {
		return ExperimentLedgerPage{}, invalidInput("invalid experiment id")
	}
	rec, err := s.store.GetExperiment(id)
	if err != nil {
		return ExperimentLedgerPage{}, err
	}
	if rec == nil {
		return ExperimentLedgerPage{}, ErrNotFound
	}
	limit, offset := normalizeExperimentPage(q.Limit, q.Offset)
	items, total, err := s.store.QueryExperimentLedger(id, store.LedgerEventFilter{
		EventType: q.EventType,
		Symbol:    q.Symbol,
		SortDir:   q.SortDir,
		Limit:     limit,
		Offset:    offset,
	})
	if err != nil {
		return ExperimentLedgerPage{}, err
	}
	if items == nil {
		items = []store.LedgerEventRecord{}
	}
	return ExperimentLedgerPage{
		Items:   items,
		Total:   total,
		Limit:   limit,
		Offset:  offset,
		HasMore: offset+len(items) < total,
	}, nil
}

// DeleteExperiment removes an experiment and its scoped records.
func (s *Service) DeleteExperiment(id int64) error {
	if id <= 0 {
		return invalidInput("invalid experiment id")
	}
	rec, err := s.store.GetExperiment(id)
	if err != nil {
		return err
	}
	if rec == nil {
		return ErrNotFound
	}
	s.cancelExperiment(id)
	if err := s.store.DeleteExperiment(id); err != nil {
		return err
	}
	s.publish(TopicExperiments, "deleted", id, fmt.Sprintf("Deleted experiment #%d", id))
	return nil
}

// UpdateExperiment updates mutable experiment metadata (name and/or tags) without altering backtest config or results.
func (s *Service) UpdateExperiment(id int64, in UpdateExperimentInput) (ExperimentDetail, error) {
	if id <= 0 {
		return ExperimentDetail{}, invalidInput("invalid experiment id")
	}
	if in.Name == nil && in.Tags == nil {
		return ExperimentDetail{}, invalidInput("provide name and/or tags to update")
	}
	var cleanName *string
	if in.Name != nil {
		trimmed := strings.TrimSpace(*in.Name)
		if trimmed == "" {
			return ExperimentDetail{}, invalidInput("experiment name cannot be empty")
		}
		cleanName = &trimmed
	}
	var normTags *[]string
	if in.Tags != nil {
		normalized, err := store.NormalizeExperimentTags(*in.Tags)
		if err != nil {
			return ExperimentDetail{}, invalidInput(err.Error())
		}
		normTags = &normalized
	}
	updated, err := s.store.UpdateExperimentMetadata(id, cleanName, normTags)
	if err != nil {
		return ExperimentDetail{}, err
	}
	if updated == nil {
		return ExperimentDetail{}, ErrNotFound
	}
	s.publish(TopicExperiments, "updated", id, fmt.Sprintf("Updated experiment #%d", id))
	return s.toExperimentDetail(*updated, true, 0), nil
}

// ListExperimentTags returns all distinct experiment tags with their usage counts.
func (s *Service) ListExperimentTags() ([]store.ExperimentTagCount, error) {
	tags, err := s.store.ListExperimentTags()
	if err != nil {
		return nil, err
	}
	if tags == nil {
		tags = []store.ExperimentTagCount{}
	}
	return tags, nil
}

func validateBatchExperimentIDs(ids []int64) ([]int64, error) {
	if len(ids) == 0 {
		return nil, invalidInput("at least one experiment id is required")
	}
	if len(ids) > MaxExperimentPageLimit {
		return nil, invalidInput(fmt.Sprintf("too many experiment ids (%d; max %d)", len(ids), MaxExperimentPageLimit))
	}
	seen := make(map[int64]struct{}, len(ids))
	out := make([]int64, 0, len(ids))
	for _, id := range ids {
		if id <= 0 {
			return nil, invalidInput(fmt.Sprintf("invalid experiment id: %d", id))
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out, nil
}

// BatchDeleteExperiments cancels any running/queued runs among ids and deletes the matching experiments atomically.
func (s *Service) BatchDeleteExperiments(ids []int64) (BatchDeleteExperimentsResult, error) {
	uniqueIDs, err := validateBatchExperimentIDs(ids)
	if err != nil {
		return BatchDeleteExperimentsResult{}, err
	}
	for _, id := range uniqueIDs {
		s.cancelExperiment(id)
	}
	deletedIDs, err := s.store.BatchDeleteExperiments(uniqueIDs)
	if err != nil {
		return BatchDeleteExperimentsResult{}, err
	}
	if deletedIDs == nil {
		deletedIDs = []int64{}
	}
	if len(deletedIDs) > 0 {
		s.publish(TopicExperiments, "batch_deleted", 0, fmt.Sprintf("Deleted %d experiment(s)", len(deletedIDs)))
	}
	return BatchDeleteExperimentsResult{
		DeletedIDs:   deletedIDs,
		DeletedCount: len(deletedIDs),
	}, nil
}

// BatchUpdateExperimentTags adds and/or removes tags across multiple experiments in a single transaction.
func (s *Service) BatchUpdateExperimentTags(in BatchUpdateExperimentTagsInput) (BatchUpdateExperimentTagsResult, error) {
	uniqueIDs, err := validateBatchExperimentIDs(in.IDs)
	if err != nil {
		return BatchUpdateExperimentTagsResult{}, err
	}
	addTags, err := store.NormalizeExperimentTags(in.AddTags)
	if err != nil {
		return BatchUpdateExperimentTagsResult{}, invalidInput(err.Error())
	}
	removeTags, err := store.NormalizeExperimentTags(in.RemoveTags)
	if err != nil {
		return BatchUpdateExperimentTagsResult{}, invalidInput(err.Error())
	}
	if len(addTags) == 0 && len(removeTags) == 0 {
		return BatchUpdateExperimentTagsResult{}, invalidInput("provide at least one tag in add_tags or remove_tags")
	}
	updatedIDs, err := s.store.BatchUpdateExperimentTags(uniqueIDs, addTags, removeTags)
	if err != nil {
		if strings.Contains(err.Error(), "would exceed max") {
			return BatchUpdateExperimentTagsResult{}, invalidInput(err.Error())
		}
		return BatchUpdateExperimentTagsResult{}, err
	}
	if updatedIDs == nil {
		updatedIDs = []int64{}
	}
	if len(updatedIDs) > 0 {
		s.publish(TopicExperiments, "tags_updated", 0, fmt.Sprintf("Updated tags on %d experiment(s)", len(updatedIDs)))
	}
	return BatchUpdateExperimentTagsResult{
		UpdatedIDs:   updatedIDs,
		UpdatedCount: len(updatedIDs),
		AddTags:      addTags,
		RemoveTags:   removeTags,
	}, nil
}
