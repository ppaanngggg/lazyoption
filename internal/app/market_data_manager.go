package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sort"
	"strings"
	"sync"
	"time"

	"lazyoption/internal/domain"
	"lazyoption/internal/marketclock"
	"lazyoption/internal/marketdata"
	"lazyoption/internal/settings"
	"lazyoption/internal/store"
)

type inflightPartition struct {
	done  chan struct{}
	bytes int64
	cost  float64
	defs  map[string][]string
	err   error
}

type activeDownloadHandle struct {
	jobID    int64
	symbols  map[string]bool
	fromDate string
	toDate   string
	cancel   context.CancelFunc
	done     chan struct{}
}

// MarketDataManager serializes partition writes via per-partition singleflight,
// runs bounded concurrent downloads, tracks persistent job progress, and guards deletions.
type MarketDataManager struct {
	svc *Service

	mu         sync.Mutex
	activeJobs map[int64]*activeDownloadHandle
	inFlight   map[string]*inflightPartition
}

func newMarketDataManager(svc *Service) *MarketDataManager {
	return &MarketDataManager{
		svc:        svc,
		activeJobs: make(map[int64]*activeDownloadHandle),
		inFlight:   make(map[string]*inflightPartition),
	}
}

// RecoverOnStartup marks interrupted jobs from a prior process as canceled and removes stale *.tmp files.
func (m *MarketDataManager) RecoverOnStartup() {
	if m == nil || m.svc == nil {
		return
	}
	_, _ = m.svc.store.CancelInterruptedMarketDataJobs()
	if cache, err := m.svc.openCacheStore(); err == nil {
		_, _ = cache.CleanStaleTempFiles()
	}
}

// CreateMarketDataJobInput configures an asynchronous market data download job.
type CreateMarketDataJobInput struct {
	Provider     string   `json:"provider,omitempty"`
	APIKey       string   `json:"api_key"`
	Symbols      []string `json:"symbols"`
	FromDate     string   `json:"from_date"`
	ToDate       string   `json:"to_date"`
	MinDTE       int      `json:"min_dte"`
	MaxDTE       int      `json:"max_dte"` // <0 means full chain
	Force        bool     `json:"force"`
	Concurrency  int      `json:"concurrency"`
	Source       string   `json:"source"`
	ExperimentID *int64   `json:"experiment_id,omitempty"`
}

// DeleteMarketDataInput configures targeted partition deletion.
type DeleteMarketDataInput struct {
	Symbol   string `json:"symbol"`
	FromDate string `json:"from_date"`
	ToDate   string `json:"to_date"`
}

func normalizeSymbolsSlice(raw []string) []string {
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, s := range raw {
		clean := strings.ToUpper(strings.TrimSpace(s))
		if clean == "" {
			continue
		}
		if _, ok := seen[clean]; ok {
			continue
		}
		seen[clean] = struct{}{}
		out = append(out, clean)
	}
	sort.Strings(out)
	return out
}

func (m *MarketDataManager) StartJob(req CreateMarketDataJobInput) (store.MarketDataJobRecord, error) {
	job, _, err := m.startJobInternal(req)
	return job, err
}

func (m *MarketDataManager) EnsureRangeBlocking(ctx context.Context, req CreateMarketDataJobInput) (store.MarketDataJobRecord, error) {
	job, doneCh, err := m.startJobInternal(req)
	if err != nil {
		return store.MarketDataJobRecord{}, err
	}
	select {
	case <-ctx.Done():
		_, _ = m.CancelJob(job.ID)
		return job, ctx.Err()
	case <-doneCh:
	}
	latest, err := m.svc.store.GetMarketDataJob(job.ID)
	if err != nil || latest == nil {
		return job, err
	}
	if latest.Status == "failed" {
		return *latest, errors.New(latest.ErrorMsg)
	}
	if latest.Status == "canceled" {
		return *latest, context.Canceled
	}
	return *latest, nil
}

func (m *MarketDataManager) startJobInternal(req CreateMarketDataJobInput) (store.MarketDataJobRecord, <-chan struct{}, error) {
	syms := normalizeSymbolsSlice(req.Symbols)
	if len(syms) == 0 {
		return store.MarketDataJobRecord{}, nil, invalidInput("symbols is required")
	}

	loc := nyLocation()
	fromDate, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(req.FromDate), loc)
	if err != nil {
		return store.MarketDataJobRecord{}, nil, invalidInput("invalid from_date (expected YYYY-MM-DD)")
	}
	toDate, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(req.ToDate), loc)
	if err != nil {
		return store.MarketDataJobRecord{}, nil, invalidInput("invalid to_date (expected YYYY-MM-DD)")
	}
	if toDate.Before(fromDate) {
		return store.MarketDataJobRecord{}, nil, invalidInput("to_date must be >= from_date")
	}

	minDTE := req.MinDTE
	if minDTE < 0 {
		minDTE = 0
	}
	maxDTE := req.MaxDTE
	if maxDTE >= 0 && maxDTE < minDTE {
		return store.MarketDataJobRecord{}, nil, invalidInput("max_dte must be >= min_dte (or < 0 for full chain)")
	}

	conc := req.Concurrency
	if conc <= 0 {
		conc = 8
	} else if conc > 8 {
		conc = 8
	}

	source := strings.TrimSpace(req.Source)
	if source == "" {
		source = "manual"
	}

	provider := strings.ToLower(strings.TrimSpace(req.Provider))
	cfg := m.svc.settings.Get()
	if provider == "" {
		if configured := cfg.ConfiguredMarketDataProviders(); len(configured) > 0 {
			provider = configured[0]
		} else if strings.TrimSpace(req.APIKey) != "" || m.svc.customSourceFactory {
			provider = "databento"
		} else {
			return store.MarketDataJobRecord{}, nil, invalidInput("no historical market data source configured; configure one in Settings -> Market Data first")
		}
	} else if !settings.IsSupportedMarketDataProvider(provider) && !m.svc.customSourceFactory {
		return store.MarketDataJobRecord{}, nil, invalidInput(fmt.Sprintf("unsupported historical market data source %q", provider))
	}

	apiKey := cfg.ResolveMarketDataAPIKey(provider, req.APIKey)
	if apiKey == "" && !m.svc.customSourceFactory {
		return store.MarketDataJobRecord{}, nil, invalidInput(fmt.Sprintf("market data source %q is not configured; set its API key in Settings -> Market Data", provider))
	}

	created, err := m.svc.store.CreateMarketDataJob(store.MarketDataJobRecord{
		Source:       source,
		ExperimentID: req.ExperimentID,
		Status:       "queued",
		Symbols:      syms,
		FromDate:     fromDate.Format("2006-01-02"),
		ToDate:       toDate.Format("2006-01-02"),
		MinDTE:       minDTE,
		MaxDTE:       maxDTE,
		Force:        req.Force,
		Concurrency:  conc,
	})
	if err != nil {
		return store.MarketDataJobRecord{}, nil, err
	}

	jobCtx, cancel := context.WithCancel(context.Background())
	doneCh := make(chan struct{})
	symMap := make(map[string]bool, len(syms))
	for _, s := range syms {
		symMap[s] = true
	}

	handle := &activeDownloadHandle{
		jobID:    created.ID,
		symbols:  symMap,
		fromDate: created.FromDate,
		toDate:   created.ToDate,
		cancel:   cancel,
		done:     doneCh,
	}

	m.mu.Lock()
	m.activeJobs[created.ID] = handle
	m.mu.Unlock()

	m.svc.publish(TopicMarketData, "job_created", created.ID, fmt.Sprintf("Queued download #%d (%s %s..%s)", created.ID, strings.Join(syms, ","), created.FromDate, created.ToDate))

	go func() {
		defer func() {
			cancel()
			m.mu.Lock()
			delete(m.activeJobs, created.ID)
			m.mu.Unlock()
			close(doneCh)
		}()
		m.executeJob(jobCtx, created, fromDate, toDate, provider, apiKey)
	}()

	return created, doneCh, nil
}

// CancelJob cancels an in-progress market data download job.
func (m *MarketDataManager) CancelJob(id int64) (store.MarketDataJobRecord, error) {
	if id <= 0 {
		return store.MarketDataJobRecord{}, invalidInput("invalid job id")
	}
	rec, err := m.svc.store.GetMarketDataJob(id)
	if err != nil {
		return store.MarketDataJobRecord{}, err
	}
	if rec == nil {
		return store.MarketDataJobRecord{}, ErrNotFound
	}

	m.mu.Lock()
	handle, active := m.activeJobs[id]
	m.mu.Unlock()

	if active {
		handle.cancel()
		return *rec, nil
	}

	if rec.Status == "queued" || rec.Status == "running" {
		now := time.Now().UTC().Format(time.RFC3339)
		rec.Status = "canceled"
		rec.FinishedAt = &now
		rec.ErrorMsg = "canceled by user"
		if err := m.svc.store.UpdateMarketDataJob(*rec); err != nil {
			return store.MarketDataJobRecord{}, err
		}
		m.svc.publish(TopicMarketData, "job_canceled", rec.ID, fmt.Sprintf("Canceled download #%d", rec.ID))
	}
	return *rec, nil
}

// CheckDeleteSafe refuses deletion if an active download job or running experiment overlaps the target scope.
func (m *MarketDataManager) CheckDeleteSafe(symbol, fromDate, toDate string) error {
	normSym := strings.ToUpper(strings.TrimSpace(symbol))

	m.mu.Lock()
	for _, h := range m.activeJobs {
		symMatch := normSym == "" || h.symbols[normSym]
		dateOverlap := (fromDate == "" || h.toDate >= fromDate) && (toDate == "" || h.fromDate <= toDate)
		if symMatch && dateOverlap {
			m.mu.Unlock()
			return invalidInput(fmt.Sprintf("cannot delete market data while download job #%d is running; cancel it first", h.jobID))
		}
	}
	m.mu.Unlock()

	if exps, _, err := m.svc.store.QueryExperiments(store.ExperimentListQuery{Status: "running", Limit: 1}); err == nil && len(exps) > 0 {
		return invalidInput(fmt.Sprintf("cannot delete market data while experiment #%d (%s) is running", exps[0].ID, exps[0].Name))
	}
	return nil
}

func (m *MarketDataManager) doSingleflight(ctx context.Context, key string, fn func() (int64, float64, map[string][]string, error)) (int64, float64, map[string][]string, error) {
	m.mu.Lock()
	if call, ok := m.inFlight[key]; ok {
		m.mu.Unlock()
		select {
		case <-ctx.Done():
			return 0, 0, nil, ctx.Err()
		case <-call.done:
			// Follower shares the leader's in-flight request; do not double-count billed cost.
			return call.bytes, 0, call.defs, call.err
		}
	}
	call := &inflightPartition{done: make(chan struct{})}
	m.inFlight[key] = call
	m.mu.Unlock()

	bytes, cost, defs, err := fn()
	call.bytes = bytes
	call.cost = cost
	call.defs = defs
	call.err = err

	m.mu.Lock()
	delete(m.inFlight, key)
	m.mu.Unlock()
	close(call.done)

	return bytes, cost, defs, err
}

func (m *MarketDataManager) executeJob(ctx context.Context, job store.MarketDataJobRecord, fromDate, toDate time.Time, provider, apiKey string) {
	started := time.Now().UTC().Format(time.RFC3339)
	job.Status = "running"
	job.StartedAt = &started
	_ = m.svc.store.UpdateMarketDataJob(job)
	m.svc.publish(TopicMarketData, "job_progress", job.ID, "")

	finish := func(status, errMsg, summary string) {
		now := time.Now().UTC().Format(time.RFC3339)
		job.Status = status
		job.ErrorMsg = errMsg
		job.CurrentItem = ""
		job.FinishedAt = &now
		_ = m.svc.store.UpdateMarketDataJob(job)
		action := "job_" + status
		m.svc.publish(TopicMarketData, action, job.ID, summary)
	}

	cache, err := m.svc.openCacheStore()
	if err != nil {
		finish("failed", err.Error(), fmt.Sprintf("Download #%d failed", job.ID))
		return
	}

	src, err := m.svc.resolveHistoricalSource(provider, apiKey)
	if err != nil {
		finish("failed", err.Error(), fmt.Sprintf("Download #%d failed", job.ID))
		return
	}
	estimator, _ := src.(marketdata.CostEstimator)

	dates := marketdata.WeekdaysInRange(fromDate, toDate)
	type dayTask struct {
		sym  string
		date string
	}
	var dayTasks []dayTask
	for _, sym := range job.Symbols {
		for _, d := range dates {
			dayTasks = append(dayTasks, dayTask{sym: sym, date: d})
		}
	}

	// Each unit represents one (symbol, weekday) slot.
	var progMu sync.Mutex
	job.TotalUnits = len(dayTasks)
	_ = m.svc.store.UpdateMarketDataJob(job)
	m.svc.publish(TopicMarketData, "job_progress", job.ID, "")

	var firstErr error
	setErr := func(e error) {
		progMu.Lock()
		if firstErr == nil {
			firstErr = e
		}
		progMu.Unlock()
	}

	recordProgress := func(completedDelta, skippedDelta, failedDelta int, bytesDelta int64, costDelta float64, item string) {
		progMu.Lock()
		job.CompletedUnits += completedDelta
		job.SkippedUnits += skippedDelta
		job.FailedUnits += failedDelta
		job.BytesWritten += bytesDelta
		job.CostUSD += costDelta
		if item != "" {
			job.CurrentItem = item
		}
		snap := job
		progMu.Unlock()
		_ = m.svc.store.UpdateMarketDataJob(snap)
		m.svc.publish(TopicMarketData, "job_progress", snap.ID, "")
	}

	if len(dayTasks) == 0 {
		finish("completed", "", fmt.Sprintf("Download #%d completed (0 days)", job.ID))
		return
	}

	// Parallelize across (symbol, date) slots; allocate any remaining concurrency to per-day expirations.
	slotWorkers := len(dayTasks)
	if slotWorkers > job.Concurrency {
		slotWorkers = job.Concurrency
	}
	if slotWorkers < 1 {
		slotWorkers = 1
	}
	expWorkers := job.Concurrency / slotWorkers
	if expWorkers < 1 {
		expWorkers = 1
	}

	dayCh := make(chan dayTask, len(dayTasks))
	for _, dt := range dayTasks {
		dayCh <- dt
	}
	close(dayCh)

	var wg sync.WaitGroup
	for w := 0; w < slotWorkers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for dt := range dayCh {
				if ctx.Err() != nil {
					return
				}

				downloadedAny := false

				// 1. Underlying ohlcv-1m
				// Index symbols (e.g. XSP, SPX, SPXW) never download underlying bars from Databento;
				// their 1-minute bars are always synthesized locally from OPRA option quotes via Put-Call Parity.
				hasUndData := false
				needSynthesizeUnderlying := false
				if domain.IsIndexSymbol(dt.sym) {
					dayMid, pErr := time.ParseInLocation("2006-01-02", dt.date, marketdata.NYLocation())
					if pErr == nil {
						if _, _, isTrading := marketclock.SessionBounds(dayMid.Add(12 * time.Hour)); !isTrading {
							recordProgress(0, 1, 0, 0, 0, fmt.Sprintf("%s · %s · holiday", dt.sym, dt.date))
							continue
						}
					}
					if !job.Force && cache.HasUnderlying(dt.sym, dt.date) {
						if rows, rErr := cache.ReadUnderlyingBars(dt.sym, dt.date); rErr == nil && len(rows) > 0 {
							hasUndData = true
						}
					}
					if !hasUndData {
						needSynthesizeUnderlying = true
						hasUndData = true
					}
				} else if !job.Force && cache.HasUnderlying(dt.sym, dt.date) {
					if rows, rErr := cache.ReadUnderlyingBars(dt.sym, dt.date); rErr == nil && len(rows) > 0 {
						hasUndData = true
					}
				} else {
					key := fmt.Sprintf("ohlcv-1m|%s|%s|", dt.sym, dt.date)
					sz, cost, _, fErr := m.doSingleflight(ctx, key, func() (int64, float64, map[string][]string, error) {
						rows, err := src.FetchUnderlyingDay(ctx, dt.sym, dt.date)
						if err != nil {
							return 0, 0, nil, fmt.Errorf("ohlcv-1m %s %s: %w", dt.sym, dt.date, err)
						}
						written, err := cache.WriteUnderlyingBars(dt.sym, dt.date, rows)
						if err != nil {
							return 0, 0, nil, err
						}
						var est float64
						if estimator != nil {
							if c, cErr := estimator.EstimateUnderlyingDayCost(ctx, dt.sym, dt.date); cErr == nil {
								est = c
							}
						}
						return written, est, nil, nil
					})
					if fErr != nil {
						if !errors.Is(fErr, context.Canceled) {
							setErr(fErr)
						}
						recordProgress(0, 0, 1, 0, 0, "")
						return
					}
					downloadedAny = true
					if rows, rErr := cache.ReadUnderlyingBars(dt.sym, dt.date); rErr == nil && len(rows) > 0 {
						hasUndData = true
					}
					recordProgress(0, 0, 0, sz, cost, fmt.Sprintf("%s · %s · ohlcv-1m", dt.sym, dt.date))
				}

				if ctx.Err() != nil {
					return
				}
				if !hasUndData {
					// Market holiday (0 bars): mark day skipped without calling OPRA.
					recordProgress(0, 1, 0, 0, 0, fmt.Sprintf("%s · %s · holiday", dt.sym, dt.date))
					continue
				}

				// 2. Fast-path for 0DTE-only when already cached on disk
				if !needSynthesizeUnderlying && !job.Force && job.MinDTE == 0 && job.MaxDTE == 0 && cache.HasOptionExpiration(dt.sym, dt.date, dt.date) {
					if downloadedAny {
						recordProgress(1, 0, 0, 0, 0, fmt.Sprintf("%s · %s", dt.sym, dt.date))
					} else {
						recordProgress(0, 1, 0, 0, 0, fmt.Sprintf("%s · %s (cached)", dt.sym, dt.date))
					}
					continue
				}

				// 3. Discover expirations via cached or upstream option definitions
				var defs map[string][]string
				if !job.Force && cache.HasOptionDefinitions(dt.sym, dt.date) {
					cachedDefs, rErr := cache.ReadOptionDefinitions(dt.sym, dt.date)
					if rErr == nil {
						defs = marketdata.GroupDefinitionsByExpiration(cachedDefs)
					}
				}
				if defs == nil {
					defKey := fmt.Sprintf("definition|%s|%s|", dt.sym, dt.date)
					defSz, defCost, fetchedDefs, dErr := m.doSingleflight(ctx, defKey, func() (int64, float64, map[string][]string, error) {
						if !job.Force && cache.HasOptionDefinitions(dt.sym, dt.date) {
							if cachedDefs, rErr := cache.ReadOptionDefinitions(dt.sym, dt.date); rErr == nil {
								return 0, 0, marketdata.GroupDefinitionsByExpiration(cachedDefs), nil
							}
						}
						mDefs, err := src.FetchOptionDefinitionsDay(ctx, dt.sym, dt.date)
						if err != nil {
							return 0, 0, nil, fmt.Errorf("definition %s %s: %w", dt.sym, dt.date, err)
						}
						written, wErr := cache.WriteOptionDefinitions(dt.sym, dt.date, mDefs)
						if wErr != nil {
							return 0, 0, nil, wErr
						}
						var est float64
						if estimator != nil {
							if c, cErr := estimator.EstimateOptionDefinitionsDayCost(ctx, dt.sym, dt.date); cErr == nil {
								est = c
							}
						}
						return written, est, marketdata.GroupDefinitionsByExpiration(mDefs), nil
					})
					if dErr != nil {
						if !errors.Is(dErr, context.Canceled) {
							setErr(dErr)
						}
						recordProgress(0, 0, 1, 0, 0, "")
						return
					}
					if defSz > 0 || defCost > 0 {
						downloadedAny = true
						recordProgress(0, 0, 0, defSz, defCost, fmt.Sprintf("%s · %s · definitions", dt.sym, dt.date))
					}
					defs = fetchedDefs
				}

				allExps := make([]string, 0, len(defs))
				for exp := range defs {
					allExps = append(allExps, exp)
				}
				targetExps := marketdata.FilterExpirationsByDTE(dt.date, allExps, job.MinDTE, job.MaxDTE)

				var missingExps []string
				for _, exp := range targetExps {
					if !job.Force && cache.HasOptionExpiration(dt.sym, dt.date, exp) {
						continue
					}
					missingExps = append(missingExps, exp)
				}

				// 4. Download missing expirations for this (symbol, date) using inner expWorkers
				var dayErr error
				var dayErrMu sync.Mutex
				if len(missingExps) > 0 {
					downloadedAny = true
					innerWorkers := len(missingExps)
					if innerWorkers > expWorkers {
						innerWorkers = expWorkers
					}
					expCh := make(chan string, len(missingExps))
					for _, exp := range missingExps {
						expCh <- exp
					}
					close(expCh)

					var ewg sync.WaitGroup
					for ew := 0; ew < innerWorkers; ew++ {
						ewg.Add(1)
						go func() {
							defer ewg.Done()
							for exp := range expCh {
								if ctx.Err() != nil {
									return
								}
								rawSyms := defs[exp]
								key := fmt.Sprintf("cbbo-1m|%s|%s|%s", dt.sym, dt.date, exp)
								sz, cost, _, fErr := m.doSingleflight(ctx, key, func() (int64, float64, map[string][]string, error) {
									rows, err := src.FetchOptionQuotesForExpiration(ctx, dt.sym, dt.date, exp, rawSyms)
									if err != nil {
										return 0, 0, nil, fmt.Errorf("cbbo-1m %s %s exp=%s: %w", dt.sym, dt.date, exp, err)
									}
									written, err := cache.WriteOptionExpirationQuotes(dt.sym, dt.date, exp, rows)
									if err != nil {
										return 0, 0, nil, err
									}
									var est float64
									if estimator != nil {
										if c, cErr := estimator.EstimateOptionQuotesCost(ctx, dt.sym, dt.date, rawSyms); cErr == nil {
											est = c
										}
									}
									return written, est, nil, nil
								})
								if fErr != nil {
									dayErrMu.Lock()
									if dayErr == nil {
										dayErr = fErr
									}
									dayErrMu.Unlock()
									return
								}
								recordProgress(0, 0, 0, sz, cost, fmt.Sprintf("%s · %s · exp=%s", dt.sym, dt.date, exp))
							}
						}()
					}
					ewg.Wait()
				}

				if dayErr != nil {
					if !errors.Is(dayErr, context.Canceled) {
						setErr(dayErr)
					}
					recordProgress(0, 0, 1, 0, 0, "")
					return
				}
				if ctx.Err() != nil {
					return
				}

				// 5. Synthesize 1-minute index bars locally from downloaded OPRA option quotes
				// via Put-Call Parity (index symbols never download upstream index bar datasets).
				if needSynthesizeUnderlying && len(targetExps) > 0 {
					sort.Strings(targetExps)
					synthExp := targetExps[0]
					if quotes, qErr := cache.ReadOptionExpirationQuotes(dt.sym, dt.date, synthExp); qErr == nil && len(quotes) > 0 {
						bars := marketdata.SynthesizeIndexBarsFromOptionQuotes(dt.date, synthExp, quotes, 0.045)
						if len(bars) > 0 {
							if written, wErr := cache.WriteUnderlyingBars(dt.sym, dt.date, bars); wErr == nil {
								downloadedAny = true
								recordProgress(0, 0, 0, written, 0, fmt.Sprintf("%s · %s · parity-1m", dt.sym, dt.date))
							} else {
								setErr(fmt.Errorf("write synthesized underlying %s %s: %w", dt.sym, dt.date, wErr))
								recordProgress(0, 0, 1, 0, 0, "")
								return
							}
						}
					}
				}
				if downloadedAny {
					recordProgress(1, 0, 0, 0, 0, fmt.Sprintf("%s · %s", dt.sym, dt.date))
				} else {
					recordProgress(0, 1, 0, 0, 0, fmt.Sprintf("%s · %s (cached)", dt.sym, dt.date))
				}
			}
		}()
	}
	wg.Wait()

	if ctx.Err() != nil {
		finish("canceled", "canceled by user", fmt.Sprintf("Canceled download #%d", job.ID))
		return
	}
	if firstErr != nil {
		finish("failed", firstErr.Error(), fmt.Sprintf("Download #%d failed", job.ID))
		return
	}

	// Best-effort free sync of official PM-settlement index closes (e.g. SP500 for XSP/SPXW)
	// whenever any cached trading day in this download range is not yet covered.
	m.maybeAutoSyncIndexCloses(ctx, cache, job.Symbols, dates, job.FromDate)

	finish("completed", "", fmt.Sprintf("Download #%d completed (%d days downloaded, %d cached)", job.ID, job.CompletedUnits, job.SkippedUnits))
}

func (m *MarketDataManager) maybeAutoSyncIndexCloses(ctx context.Context, cache marketdata.CacheStore, symbols, dates []string, jobFromDate string) {
	if m.svc == nil || m.svc.indexCloseFetcher == nil || len(symbols) == 0 || len(dates) == 0 {
		return
	}
	seriesToSyms := make(map[string][]string)
	for _, sym := range symbols {
		if series, _, ok := domain.SettlementCloseMapping(sym); ok {
			seriesToSyms[series] = append(seriesToSyms[series], sym)
		}
	}
	if len(seriesToSyms) == 0 {
		return
	}
	nineYearsAgo := time.Now().In(nyLocation()).AddDate(-9, 0, 0).Format("2006-01-02")
	for series, syms := range seriesToSyms {
		existing, _ := cache.ReadIndexDailyCloses(series)
		closeMap := make(map[string]float64, len(existing))
		for _, r := range existing {
			if r.Date != "" && r.Close > 0 {
				closeMap[r.Date] = r.Close
			}
		}
		needsSync := len(closeMap) == 0
		if !needsSync {
			for _, sym := range syms {
				for _, d := range dates {
					if cache.HasUnderlying(sym, d) && closeMap[d] <= 0 {
						needsSync = true
						break
					}
				}
				if needsSync {
					break
				}
			}
		}
		if !needsSync {
			continue
		}
		req := SyncIndexClosesInput{Series: series}
		if jobFromDate != "" && jobFromDate < nineYearsAgo {
			req.FromDate = jobFromDate
		}
		if _, err := m.svc.SyncIndexCloses(ctx, req); err != nil {
			log.Printf("market data manager: auto-sync %s official closes failed (non-fatal): %v", series, err)
		}
	}
}
