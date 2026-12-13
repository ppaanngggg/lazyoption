package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"lazyoption/internal/broker"
	"lazyoption/internal/broker/sim"
	"lazyoption/internal/marketdata"
	"lazyoption/internal/replay"
	"lazyoption/internal/settings"
	"lazyoption/internal/store"
)

// DefaultMaxConcurrentExperiments is the maximum number of replay experiments
// allowed to execute simultaneously; additional experiments wait in "queued" state.
const DefaultMaxConcurrentExperiments = 4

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
	EquityCurve    []sim.EquityPoint           `json:"equity_curve"`
	FinalPositions []broker.Position           `json:"final_positions"`
	Performance    []store.StrategyPerformance `json:"performance"`
}

// CreateExperimentInput holds parameters for creating and starting a replay experiment.
type CreateExperimentInput struct {
	Name               string                 `json:"name,omitempty"`
	FromDate           string                 `json:"from_date"`
	ToDate             string                 `json:"to_date"`
	InitialCash        float64                `json:"initial_cash,omitempty"`
	Commission         *float64               `json:"commission,omitempty"`
	Slippage           *float64               `json:"slippage,omitempty"`
	RiskFreeRate       float64                `json:"risk_free_rate,omitempty"`
	StrategyIDs        []int64                `json:"strategy_ids,omitempty"`
	StrategiesSnapshot []store.StrategyRecord `json:"strategies_snapshot,omitempty"`
	APIKey             string                 `json:"api_key,omitempty"`
	AutoDownload       bool                   `json:"auto_download,omitempty"`
}

// ExperimentSignalsResult pairs an experiment's scan runs and signals.
type ExperimentSignalsResult struct {
	Runs    []store.ScanRunRecord `json:"runs"`
	Signals []store.SignalRecord  `json:"signals"`
}

func (s *Service) toExperimentDetail(rec store.ExperimentRecord) ExperimentDetail {
	dto := ExperimentDetail{
		ExperimentRecord: rec,
		EquityCurve:      []sim.EquityPoint{},
		FinalPositions:   []broker.Position{},
		Performance:      []store.StrategyPerformance{},
	}

	if pts, err := s.store.ListExperimentEquityPoints(rec.ID); err == nil && len(pts) > 0 {
		dto.EquityCurve = make([]sim.EquityPoint, 0, len(pts))
		for _, pt := range pts {
			ts, _ := time.Parse(time.RFC3339, pt.Timestamp)
			dto.EquityCurve = append(dto.EquityCurve, sim.EquityPoint{
				Timestamp:    ts,
				TotalEquity:  pt.TotalEquity,
				TotalCash:    pt.TotalCash,
				OptionBP:     pt.OptionBP,
				UnrealizedPL: pt.UnrealizedPL,
				RealizedPL:   pt.RealizedPL,
			})
		}
	}

	if strings.TrimSpace(rec.FinalPositionsJSON) != "" {
		_ = json.Unmarshal([]byte(rec.FinalPositionsJSON), &dto.FinalPositions)
	}
	if strings.TrimSpace(rec.PerformanceJSON) != "" {
		_ = json.Unmarshal([]byte(rec.PerformanceJSON), &dto.Performance)
	}
	if dto.EquityCurve == nil {
		dto.EquityCurve = []sim.EquityPoint{}
	}
	if dto.FinalPositions == nil {
		dto.FinalPositions = []broker.Position{}
	}
	if dto.Performance == nil {
		dto.Performance = []store.StrategyPerformance{}
	}
	return dto
}

// ListExperiments returns recent experiments with full detail DTOs.
func (s *Service) ListExperiments(limit int) ([]ExperimentDetail, error) {
	if limit <= 0 {
		limit = 100
	}
	list, err := s.store.ListExperiments(limit)
	if err != nil {
		return nil, err
	}
	out := make([]ExperimentDetail, 0, len(list))
	for _, rec := range list {
		out = append(out, s.toExperimentDetail(rec))
	}
	return out, nil
}

// GetExperiment returns a single experiment by ID.
func (s *Service) GetExperiment(id int64) (ExperimentDetail, error) {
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
	return s.toExperimentDetail(*rec), nil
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
	resolvedIDs := make([]int64, 0, len(req.StrategyIDs))
	usedIDs := make(map[int64]bool)
	nextSyntheticID := int64(-1)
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
			if usedIDs[st.ID] {
				continue
			}
			st.Enabled = true
			snapshots = append(snapshots, st)
			resolvedIDs = append(resolvedIDs, st.ID)
			usedIDs[st.ID] = true
		}
	}

	for i, st := range req.StrategiesSnapshot {
		if msg := validateStrategyInputs(st); msg != "" {
			return ExperimentDetail{}, invalidInput(fmt.Sprintf("strategies_snapshot[%d]: %s", i, msg))
		}
		st = store.NormalizeStrategyRecord(st)
		st.Enabled = true
		st.BrokerAccountID = nil
		if st.ID <= 0 || usedIDs[st.ID] {
			for usedIDs[nextSyntheticID] {
				nextSyntheticID--
			}
			st.ID = nextSyntheticID
			nextSyntheticID--
		} else {
			resolvedIDs = append(resolvedIDs, st.ID)
		}
		usedIDs[st.ID] = true
		snapshots = append(snapshots, st)
	}

	if len(snapshots) == 0 {
		return ExperimentDetail{}, invalidInput("at least one strategy is required (provide strategies_snapshot or strategy_ids)")
	}
	for _, st := range snapshots {
		for _, sym := range st.Symbols {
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
		Status:             initialStatus,
		FromDate:           strings.TrimSpace(req.FromDate),
		ToDate:             strings.TrimSpace(req.ToDate),
		InitialCash:        req.InitialCash,
		Commission:         commission,
		Slippage:           slippage,
		RiskFreeRate:       req.RiskFreeRate,
		StrategyIDs:        resolvedIDs,
		StrategiesSnapshot: snapshots,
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

	return s.toExperimentDetail(created), nil
}

func resolveExperimentDTEBounds(strategies []store.StrategyRecord) (int, int) {
	if len(strategies) == 0 {
		return 0, -1
	}
	minDTE := -1
	maxDTE := 0
	unbounded := false
	for _, st := range strategies {
		sMin := st.MinDTE
		if sMin < 0 {
			sMin = 0
		}
		if minDTE < 0 || sMin < minDTE {
			minDTE = sMin
		}
		if st.MaxDTE == 0 && sMin > 0 {
			unbounded = true
			continue
		}
		if st.MaxDTE > maxDTE {
			maxDTE = st.MaxDTE
		}
	}
	if minDTE < 0 {
		minDTE = 0
	}
	if unbounded {
		return minDTE, -1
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

	sq, err := s.sqliteStore()
	if err != nil {
		fail(err)
		return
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

	clock := sim.NewClock(fromDate)
	scopedStore := sq.ForExperiment(rec.ID, clock.Now, rec.StrategiesSnapshot)
	expCfgMgr, err := settings.NewManager(scopedStore)
	if err != nil {
		fail(fmt.Errorf("init experiment settings: %w", err))
		return
	}

	provider := marketdata.NewReplayProvider(cache, clock)
	runner := replay.New(scopedStore, expCfgMgr, clock, provider, replay.Config{
		From:                  fromDate,
		To:                    toEnd,
		InitialCash:           rec.InitialCash,
		CommissionPerContract: rec.Commission,
		Slippage:              rec.Slippage,
		RiskFreeRate:          rec.RiskFreeRate,
	})

	res, err := runner.Run(ctx)
	if err != nil {
		fail(err)
		return
	}

	ledgerRows := make([]store.LedgerEventRecord, 0, len(res.Ledger))
	for _, ev := range res.Ledger {
		ledgerRows = append(ledgerRows, store.LedgerEventRecord{
			ExperimentID:    rec.ID,
			Timestamp:       ev.Timestamp.UTC().Format("2006-01-02 15:04:05"),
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
	if err := s.store.SaveExperimentLedger(rec.ID, ledgerRows); err != nil {
		fail(fmt.Errorf("save experiment ledger: %w", err))
		return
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
	if err := s.store.SaveExperimentEquityPoints(rec.ID, eqRows); err != nil {
		fail(fmt.Errorf("save experiment equity points: %w", err))
		return
	}

	perf, err := scopedStore.GetStrategyPerformance()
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

	if ctx.Err() != nil {
		return
	}
	_ = s.store.UpdateExperiment(rec)
	s.publish(TopicExperiments, "completed", rec.ID, fmt.Sprintf("Experiment completed: %s", rec.Name))
}

// ListExperimentOrders returns simulated orders placed during an experiment.
func (s *Service) ListExperimentOrders(id int64, limit int) ([]store.TradeOrderRecord, error) {
	if id <= 0 {
		return nil, invalidInput("invalid experiment id")
	}
	rec, err := s.store.GetExperiment(id)
	if err != nil {
		return nil, err
	}
	if rec == nil {
		return nil, ErrNotFound
	}
	sq, err := s.sqliteStore()
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 1000
	}
	scoped := sq.ForExperiment(id, nil, rec.StrategiesSnapshot)
	return scoped.ListTradeOrders(store.TradeOrderFilter{Limit: limit})
}

// ListExperimentSignals returns scan runs and signals generated during an experiment.
func (s *Service) ListExperimentSignals(id int64) (ExperimentSignalsResult, error) {
	if id <= 0 {
		return ExperimentSignalsResult{}, invalidInput("invalid experiment id")
	}
	rec, err := s.store.GetExperiment(id)
	if err != nil {
		return ExperimentSignalsResult{}, err
	}
	if rec == nil {
		return ExperimentSignalsResult{}, ErrNotFound
	}
	sq, err := s.sqliteStore()
	if err != nil {
		return ExperimentSignalsResult{}, err
	}
	scoped := sq.ForExperiment(id, nil, rec.StrategiesSnapshot)
	runs, err := scoped.ListScanRuns(500)
	if err != nil {
		return ExperimentSignalsResult{}, err
	}
	signals, err := scoped.ListSignals(store.SignalFilter{})
	if err != nil {
		return ExperimentSignalsResult{}, err
	}
	return ExperimentSignalsResult{
		Runs:    runs,
		Signals: signals,
	}, nil
}

// ListExperimentLedger returns cash and PnL ledger events for an experiment.
func (s *Service) ListExperimentLedger(id int64) ([]store.LedgerEventRecord, error) {
	if id <= 0 {
		return nil, invalidInput("invalid experiment id")
	}
	rec, err := s.store.GetExperiment(id)
	if err != nil {
		return nil, err
	}
	if rec == nil {
		return nil, ErrNotFound
	}
	return s.store.ListExperimentLedger(id)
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
