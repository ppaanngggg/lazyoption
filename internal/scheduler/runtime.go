package scheduler

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"lazyoption/internal/engine"
	"lazyoption/internal/marketclock"
	"lazyoption/internal/store"
)

// Store is the minimal persistence subset required by Runtime.
type Store interface {
	ListStrategies() ([]store.StrategyRecord, error)
	ListAccountStrategies(filter store.AccountStrategyFilter) ([]store.AccountStrategyRecord, error)
	ListTradeGroups(filter store.TradeGroupFilter) ([]store.TradeGroupRecord, error)
	ListScanRuns(limit int) ([]store.ScanRunRecord, error)
}

// RuntimeConfig configures the per-strategy and per-trade-group goroutine coordinator.
type RuntimeConfig struct {
	Store                   Store
	OnStrategyScan          func(ctx context.Context, strategyID int64)
	OnMonitorTradeGroup     func(ctx context.Context, groupID int64) (stillOpen bool)
	OnEODSnapshot           func(ctx context.Context)
	OnEODSettlement         func(ctx context.Context)
	OnReconcileDrift        func(ctx context.Context)
	Clock                   func() time.Time
	StrategyTickInterval    time.Duration
	PositionTickInterval    time.Duration
	EODPositionTickInterval time.Duration
	ReconcileInterval       time.Duration
	ReconcileDriftInterval  time.Duration
	// DisableMarketHoursCheck bypasses US market hours checks (intended for unit tests).
	DisableMarketHoursCheck bool
}

type workerHandle struct {
	specHash string
	cancel   context.CancelFunc
	done     chan struct{}
}

// Runtime coordinates independent goroutines for each scheduled strategy and each open TradeGroup.
// The global coordinator only starts, updates, and stops entity goroutines; each strategy and
// trade group drives its own timing loop independently.
type Runtime struct {
	cfg RuntimeConfig

	reconcileMu         sync.Mutex
	mu                  sync.Mutex
	rootCtx             context.Context
	rootCancel          context.CancelFunc
	coordDone           chan struct{}
	strategyWorkers     map[int64]*workerHandle
	positionWorkers     map[int64]*workerHandle
	lastEODDay          string
	lastSettlementCheck time.Time
	lastDriftCheck      time.Time
	wg                  sync.WaitGroup
}

// NewRuntime creates a new Runtime coordinator.
func NewRuntime(cfg RuntimeConfig) *Runtime {
	if cfg.Clock == nil {
		cfg.Clock = time.Now
	}
	if cfg.StrategyTickInterval <= 0 {
		cfg.StrategyTickInterval = 15 * time.Second
	}
	if cfg.PositionTickInterval <= 0 {
		cfg.PositionTickInterval = time.Minute
	}
	if cfg.EODPositionTickInterval <= 0 {
		cfg.EODPositionTickInterval = 10 * time.Second
	}
	if cfg.ReconcileInterval <= 0 {
		cfg.ReconcileInterval = 30 * time.Second
	}
	if cfg.ReconcileDriftInterval <= 0 {
		cfg.ReconcileDriftInterval = 2 * time.Minute
	}
	return &Runtime{
		cfg:             cfg,
		strategyWorkers: make(map[int64]*workerHandle),
		positionWorkers: make(map[int64]*workerHandle),
	}
}

// Start launches the global coordinator loop and reconciles active workers immediately.
func (r *Runtime) Start(ctx context.Context) {
	if r == nil || r.cfg.Store == nil {
		return
	}
	r.mu.Lock()
	if r.rootCancel != nil {
		r.mu.Unlock()
		return
	}
	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	r.rootCtx = runCtx
	r.rootCancel = cancel
	r.coordDone = done
	r.mu.Unlock()

	r.Reconcile()

	go func() {
		defer close(done)
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("runtime: panic in coordinator loop: %v\n%s", rec, debug.Stack())
			}
		}()
		safeStep := func() {
			defer func() {
				if rec := recover(); rec != nil {
					log.Printf("runtime: panic in reconcile tick: %v\n%s", rec, debug.Stack())
				}
			}()
			r.Reconcile()
			r.maybeRunEODSettlement(runCtx)
			r.maybeRunEODSnapshot(runCtx)
			r.maybeRunDriftCheck(runCtx)
		}
		func() {
			defer func() {
				if rec := recover(); rec != nil {
					log.Printf("runtime: panic in initial reconcile tick: %v\n%s", rec, debug.Stack())
				}
			}()
			r.maybeRunEODSettlement(runCtx)
			r.maybeRunEODSnapshot(runCtx)
			r.maybeRunDriftCheck(runCtx)
		}()
		ticker := time.NewTicker(r.cfg.ReconcileInterval)
		defer ticker.Stop()
		for {
			select {
			case <-runCtx.Done():
				return
			case <-ticker.C:
				safeStep()
			}
		}
	}()
}

func (r *Runtime) maybeRunEODSettlement(ctx context.Context) {
	if r.cfg.OnEODSettlement == nil || r.cfg.Store == nil {
		return
	}
	now := r.cfg.Clock()
	r.mu.Lock()
	if !r.lastSettlementCheck.IsZero() && now.Sub(r.lastSettlementCheck) < time.Minute {
		r.mu.Unlock()
		return
	}
	r.mu.Unlock()

	openGroups, err := r.cfg.Store.ListTradeGroups(store.TradeGroupFilter{
		Status: "open",
		Limit:  500,
	})
	if err != nil || len(openGroups) == 0 {
		return
	}

	loc := marketclock.NYLocation()
	hasDueExpired := false
	for _, tg := range openGroups {
		if tg.RemainingQuantity <= 0 || len(tg.Legs) == 0 {
			continue
		}
		maxExp := ""
		for _, leg := range tg.Legs {
			exp := strings.TrimSpace(leg.Expiration)
			if exp > maxExp {
				maxExp = exp
			}
		}
		if maxExp == "" {
			maxExp = strings.TrimSpace(tg.Expiration)
		}
		if maxExp == "" {
			continue
		}
		d, pErr := time.ParseInLocation("2006-01-02", maxExp, loc)
		if pErr != nil {
			continue
		}
		var expClose time.Time
		if _, closeT, isTrading := marketclock.SessionBounds(d); isTrading {
			expClose = closeT
		} else {
			expClose = time.Date(d.Year(), d.Month(), d.Day(), 16, 0, 0, 0, loc)
		}
		settleAt := expClose.Add(time.Minute)
		if r.cfg.DisableMarketHoursCheck {
			settleAt = expClose
		}
		if !now.Before(settleAt) {
			hasDueExpired = true
			break
		}
	}
	if !hasDueExpired {
		return
	}

	r.mu.Lock()
	if !r.lastSettlementCheck.IsZero() && now.Sub(r.lastSettlementCheck) < time.Minute {
		r.mu.Unlock()
		return
	}
	r.lastSettlementCheck = now
	r.mu.Unlock()

	settleCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	r.cfg.OnEODSettlement(settleCtx)
}

func (r *Runtime) maybeRunEODSnapshot(ctx context.Context) {
	if r.cfg.OnEODSnapshot == nil {
		return
	}
	now := r.cfg.Clock()
	eff := now.In(marketclock.NYLocation())
	dayKey := eff.Format("2006-01-02")
	if !r.cfg.DisableMarketHoursCheck {
		_, closeT, isTrading := marketclock.SessionBounds(now)
		if !isTrading {
			return
		}
		windowStart := closeT.Add(-5 * time.Minute)
		windowEnd := closeT.Add(15 * time.Minute)
		if now.Before(windowStart) || now.After(windowEnd) {
			return
		}
	}
	r.mu.Lock()
	if r.lastEODDay == dayKey {
		r.mu.Unlock()
		return
	}
	r.lastEODDay = dayKey
	r.mu.Unlock()

	snapCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	r.cfg.OnEODSnapshot(snapCtx)
}

func (r *Runtime) maybeRunDriftCheck(ctx context.Context) {
	if r.cfg.OnReconcileDrift == nil {
		return
	}
	now := r.cfg.Clock()
	r.mu.Lock()
	isInitial := r.lastDriftCheck.IsZero()
	if !isInitial && !r.cfg.DisableMarketHoursCheck && !marketclock.IsRegularMarketHours(now) {
		r.mu.Unlock()
		return
	}
	if !isInitial && now.Sub(r.lastDriftCheck) < r.cfg.ReconcileDriftInterval {
		r.mu.Unlock()
		return
	}
	r.lastDriftCheck = now
	r.mu.Unlock()

	driftCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	r.cfg.OnReconcileDrift(driftCtx)
}

// Stop shuts down the global coordinator and all strategy & trade-group goroutines cleanly.
func (r *Runtime) Stop() {
	if r == nil {
		return
	}
	r.mu.Lock()
	cancel := r.rootCancel
	coordDone := r.coordDone
	r.rootCancel = nil
	r.rootCtx = nil
	r.coordDone = nil

	for id, h := range r.strategyWorkers {
		h.cancel()
		delete(r.strategyWorkers, id)
	}
	for id, h := range r.positionWorkers {
		h.cancel()
		delete(r.positionWorkers, id)
	}
	r.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if coordDone != nil {
		<-coordDone
	}
	r.wg.Wait()
}

// Stats returns the current count of running strategy and position-group goroutines.
// RuntimeStatus reports the coordinator's live state and active entity worker counts.
type RuntimeStatus struct {
	Running               bool `json:"running"`
	ActiveStrategyWorkers int  `json:"active_strategy_workers"`
	ActivePositionWorkers int  `json:"active_position_workers"`
}

// Stats returns the current counts of active strategy and position worker goroutines.
func (r *Runtime) Stats() (strategyWorkers int, positionWorkers int) {
	st := r.Status()
	return st.ActiveStrategyWorkers, st.ActivePositionWorkers
}

// Status returns a thread-safe snapshot of whether the runtime is running and active worker counts.
func (r *Runtime) Status() RuntimeStatus {
	if r == nil {
		return RuntimeStatus{}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return RuntimeStatus{
		Running:               r.rootCancel != nil,
		ActiveStrategyWorkers: len(r.strategyWorkers),
		ActivePositionWorkers: len(r.positionWorkers),
	}
}

// Reconcile synchronizes running strategy and trade-group goroutines against persisted store state.
func (r *Runtime) Reconcile() {
	if r == nil || r.cfg.Store == nil {
		return
	}
	r.reconcileMu.Lock()
	defer r.reconcileMu.Unlock()

	r.mu.Lock()
	rootCtx := r.rootCtx
	r.mu.Unlock()
	if rootCtx == nil || rootCtx.Err() != nil {
		return
	}

	strategies, err := r.cfg.Store.ListStrategies()
	if err != nil {
		log.Printf("runtime: list strategies failed: %v", err)
		return
	}
	stratByID := make(map[int64]store.StrategyRecord, len(strategies))
	for _, st := range strategies {
		stratByID[st.ID] = st
	}

	enabledTrue := true
	bindings, err := r.cfg.Store.ListAccountStrategies(store.AccountStrategyFilter{Enabled: &enabledTrue})
	if err != nil {
		log.Printf("runtime: list enabled account strategies failed: %v", err)
		return
	}
	boundStrategyIDs := make(map[int64]bool, len(bindings))
	for _, b := range bindings {
		boundStrategyIDs[b.StrategyID] = true
	}

	r.reconcileStrategies(rootCtx, strategies, boundStrategyIDs)
	r.reconcileTradeGroups(rootCtx, stratByID)
}

func strategySpecHash(st store.StrategyRecord) string {
	win := ""
	if st.Spec.Schedule.EntryWindow != nil {
		win = padClockHHMM(st.Spec.Schedule.EntryWindow.Start) + "-" + padClockHHMM(st.Spec.Schedule.EntryWindow.End)
	}
	exitsJSON, _ := json.Marshal(st.Spec.Exits)
	return fmt.Sprintf("%s|%d|%s|%s|%v|%s",
		st.Spec.Schedule.Mode,
		st.Spec.Schedule.IntervalMin,
		strings.Join(st.Spec.Schedule.FixedTimes, ","),
		win,
		st.Spec.Schedule.Weekdays,
		string(exitsJSON),
	)
}

func padClockHHMM(raw string) string {
	h, m, ok := store.ParseClockHHMM(raw)
	if !ok {
		return strings.TrimSpace(raw)
	}
	return fmt.Sprintf("%02d:%02d", h, m)
}

func parseScanRunTime(run store.ScanRunRecord) (time.Time, bool) {
	if rawDiag := strings.TrimSpace(run.DiagnosticsJSON); rawDiag != "" && rawDiag != "{}" {
		var diag struct {
			EvaluatedAt string `json:"evaluated_at"`
		}
		if err := json.Unmarshal([]byte(rawDiag), &diag); err == nil && strings.TrimSpace(diag.EvaluatedAt) != "" {
			if t, ok := parseTimestampString(diag.EvaluatedAt); ok {
				return t, true
			}
		}
	}
	return parseTimestampString(run.StartedAt)
}

func parseTimestampString(raw string) (time.Time, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	if t, err := time.ParseInLocation("2006-01-02 15:04:05", s, time.UTC); err == nil {
		return t, true
	}
	return time.Time{}, false
}

func intervalGridSlot(t time.Time, interval time.Duration, disableMarketHours bool) (dayKey, slotHHMM string, ok bool) {
	if interval <= 0 {
		interval = 15 * time.Minute
	}
	loc := marketclock.NYLocation()
	eff := t.In(loc)
	dayKey = eff.Format("2006-01-02")
	openT, closeT, isTrading := marketclock.SessionBounds(eff)
	var anchor time.Time
	if isTrading && !eff.Before(openT) && eff.Before(closeT) {
		anchor = openT
	} else if disableMarketHours {
		anchor = time.Date(eff.Year(), eff.Month(), eff.Day(), 0, 0, 0, 0, loc)
	} else {
		return "", "", false
	}
	k := int(eff.Sub(anchor) / interval)
	slotT := anchor.Add(time.Duration(k) * interval)
	return dayKey, slotT.Format("15:04"), true
}

func (r *Runtime) reconcileStrategies(
	rootCtx context.Context,
	strategies []store.StrategyRecord,
	deployedStrategyIDs map[int64]bool,
) {
	desired := make(map[int64]struct {
		strat store.StrategyRecord
		hash  string
	})
	for _, st := range strategies {
		if !deployedStrategyIDs[st.ID] {
			continue
		}
		if st.Spec.Schedule.Mode != "interval" && st.Spec.Schedule.Mode != "fixed_times" {
			continue
		}
		if st.Spec.Schedule.Mode == "fixed_times" && len(st.Spec.Schedule.FixedTimes) == 0 {
			continue
		}
		desired[st.ID] = struct {
			strat store.StrategyRecord
			hash  string
		}{
			strat: st,
			hash:  strategySpecHash(st),
		}
	}

	var toStop []*workerHandle

	r.mu.Lock()
	if r.rootCtx == nil {
		r.mu.Unlock()
		return
	}
	for id, h := range r.strategyWorkers {
		want, ok := desired[id]
		if !ok || h.specHash != want.hash {
			h.cancel()
			toStop = append(toStop, h)
			delete(r.strategyWorkers, id)
		}
	}
	for id, want := range desired {
		if _, exists := r.strategyWorkers[id]; exists {
			continue
		}
		wCtx, wCancel := context.WithCancel(rootCtx)
		done := make(chan struct{})
		handle := &workerHandle{
			specHash: want.hash,
			cancel:   wCancel,
			done:     done,
		}
		r.strategyWorkers[id] = handle
		r.wg.Add(1)
		go r.runStrategyWorker(wCtx, done, want.strat)
	}
	r.mu.Unlock()

	for _, h := range toStop {
		<-h.done
	}
}

func (r *Runtime) reconcileTradeGroups(
	rootCtx context.Context,
	stratByID map[int64]store.StrategyRecord,
) {
	openGroups, err := r.cfg.Store.ListTradeGroups(store.TradeGroupFilter{
		Status: "open",
		Limit:  500,
	})
	if err != nil {
		log.Printf("runtime: list open trade groups failed: %v", err)
		return
	}

	desired := make(map[int64]string)
	for _, tg := range openGroups {
		if !strings.EqualFold(tg.Status, "open") || tg.RemainingQuantity <= 0 {
			continue
		}
		hasExits := false
		if tg.StrategyID != nil {
			if st, ok := stratByID[*tg.StrategyID]; ok && len(st.Spec.Exits) > 0 {
				hasExits = true
			}
		}
		if !hasExits && strings.TrimSpace(tg.StrategySpecJSON) != "" && strings.TrimSpace(tg.StrategySpecJSON) != "{}" {
			var snapSpec engine.StrategySpec
			if err := json.Unmarshal([]byte(tg.StrategySpecJSON), &snapSpec); err == nil && len(snapSpec.Exits) > 0 {
				hasExits = true
			}
		}
		if !hasExits {
			continue
		}
		desired[tg.ID] = fmt.Sprintf("tg|%d", tg.ID)
	}

	var toStop []*workerHandle

	r.mu.Lock()
	if r.rootCtx == nil {
		r.mu.Unlock()
		return
	}
	for id, h := range r.positionWorkers {
		wantHash, ok := desired[id]
		if !ok || h.specHash != wantHash {
			h.cancel()
			toStop = append(toStop, h)
			delete(r.positionWorkers, id)
		}
	}
	for id, wantHash := range desired {
		if _, exists := r.positionWorkers[id]; exists {
			continue
		}
		wCtx, wCancel := context.WithCancel(rootCtx)
		done := make(chan struct{})
		handle := &workerHandle{
			specHash: wantHash,
			cancel:   wCancel,
			done:     done,
		}
		r.positionWorkers[id] = handle
		r.wg.Add(1)
		go r.runPositionWorker(wCtx, done, handle, id)
	}
	r.mu.Unlock()

	for _, h := range toStop {
		<-h.done
	}
}

func (r *Runtime) runStrategyWorker(
	ctx context.Context,
	done chan struct{},
	strat store.StrategyRecord,
) {
	defer r.wg.Done()
	defer close(done)
	defer func() {
		if rec := recover(); rec != nil {
			log.Printf("runtime: panic in strategy worker #%d (%s): %v\n%s", strat.ID, strat.Name, rec, debug.Stack())
		}
	}()

	firedSlots := make(map[string]bool)
	fixedSet := make(map[string]bool, len(strat.Spec.Schedule.FixedTimes))
	for _, hhmm := range strat.Spec.Schedule.FixedTimes {
		if clean := padClockHHMM(hhmm); clean != "" {
			fixedSet[clean] = true
		}
	}
	var ewStart, ewEnd string
	if strat.Spec.Schedule.EntryWindow != nil {
		ewStart = padClockHHMM(strat.Spec.Schedule.EntryWindow.Start)
		ewEnd = padClockHHMM(strat.Spec.Schedule.EntryWindow.End)
	}
	inEntryWindowHHMM := func(hhmm string) bool {
		if ewStart != "" && hhmm < ewStart {
			return false
		}
		if ewEnd != "" && hhmm > ewEnd {
			return false
		}
		return true
	}
	weekdaySet := make(map[time.Weekday]bool, len(strat.Spec.Schedule.Weekdays))
	for _, wd := range strat.Spec.Schedule.Weekdays {
		weekdaySet[time.Weekday(wd)] = true
	}
	maxTimeBeforeCloseMin := 0
	for _, off := range strat.Spec.ExitMinutesBeforeClose() {
		if off > maxTimeBeforeCloseMin {
			maxTimeBeforeCloseMin = off
		}
	}
	interval := time.Duration(strat.Spec.Schedule.IntervalMin) * time.Minute
	if interval <= 0 {
		interval = 15 * time.Minute
	}

	// Seed today's already-fired schedule slots from persisted scheduled scan_runs so mid-day
	// restarts or worker hot-reloads never double-fire fixed_times or fire an extra interval scan.
	if r.cfg.Store != nil {
		loc := marketclock.NYLocation()
		todayKey := r.cfg.Clock().In(loc).Format("2006-01-02")
		if runs, err := r.cfg.Store.ListScanRuns(200); err == nil {
			for _, run := range runs {
				if run.StrategyID == nil || *run.StrategyID != strat.ID {
					continue
				}
				if !strings.EqualFold(strings.TrimSpace(run.TriggerType), "scheduled") {
					continue
				}
				runT, ok := parseScanRunTime(run)
				if !ok {
					continue
				}
				runET := runT.In(loc)
				if runET.Format("2006-01-02") != todayKey {
					continue
				}
				switch strat.Spec.Schedule.Mode {
				case "fixed_times":
					hhmm := runET.Format("15:04")
					if fixedSet[hhmm] {
						firedSlots[todayKey+"|"+hhmm] = true
					}
				case "interval":
					if dKey, slotHHMM, sOK := intervalGridSlot(runET, interval, r.cfg.DisableMarketHoursCheck); sOK {
						firedSlots[dKey+"|"+slotHHMM] = true
					}
				}
			}
		}
	}

	evaluate := func() {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("runtime: panic evaluating strategy #%d (%s): %v\n%s", strat.ID, strat.Name, rec, debug.Stack())
			}
		}()
		now := r.cfg.Clock()
		if !r.cfg.DisableMarketHoursCheck && !marketclock.IsRegularMarketHours(now) {
			return
		}
		eff := now.In(marketclock.NYLocation())
		if len(weekdaySet) > 0 && !weekdaySet[eff.Weekday()] {
			return
		}
		if !r.cfg.DisableMarketHoursCheck && maxTimeBeforeCloseMin > 0 {
			if _, closeT, isTrading := marketclock.SessionBounds(now); isTrading {
				cutoff := closeT.Add(-time.Duration(maxTimeBeforeCloseMin) * time.Minute)
				if !now.Before(cutoff) {
					return
				}
			}
		}
		hhmm := eff.Format("15:04")
		if !inEntryWindowHHMM(hhmm) {
			return
		}

		shouldRun := false
		switch strat.Spec.Schedule.Mode {
		case "interval":
			dayKey, slotHHMM, ok := intervalGridSlot(eff, interval, r.cfg.DisableMarketHoursCheck)
			if ok && inEntryWindowHHMM(slotHHMM) {
				slotKey := dayKey + "|" + slotHHMM
				if !firedSlots[slotKey] {
					for k := range firedSlots {
						if !strings.HasPrefix(k, dayKey+"|") {
							delete(firedSlots, k)
						}
					}
					firedSlots[slotKey] = true
					shouldRun = true
				}
			}
		case "fixed_times":
			dayKey := eff.Format("2006-01-02")
			slotKey := dayKey + "|" + hhmm
			if fixedSet[hhmm] && !firedSlots[slotKey] {
				// Prune prior days to keep map bounded.
				for k := range firedSlots {
					if !strings.HasPrefix(k, dayKey+"|") {
						delete(firedSlots, k)
					}
				}
				firedSlots[slotKey] = true
				shouldRun = true
			}
		}

		if shouldRun && r.cfg.OnStrategyScan != nil {
			scanCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
			r.cfg.OnStrategyScan(scanCtx, strat.ID)
			cancel()
		}
	}

	// Evaluate once right away when entering a valid session window.
	evaluate()

	ticker := time.NewTicker(r.cfg.StrategyTickInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			evaluate()
		}
	}
}

const eodFastPollWindow = 15 * time.Minute

func (r *Runtime) nextPositionTick(now time.Time) time.Duration {
	base := r.cfg.PositionTickInterval
	eod := r.cfg.EODPositionTickInterval
	if eod <= 0 || eod >= base {
		return base
	}
	openT, closeT, isTrading := marketclock.SessionBounds(now)
	if !isTrading || now.Before(openT) || !now.Before(closeT) {
		return base
	}
	rem := closeT.Sub(now)
	if rem <= eodFastPollWindow {
		return eod
	}
	untilWindow := rem - eodFastPollWindow
	if untilWindow < base {
		return untilWindow
	}
	return base
}

func (r *Runtime) runPositionWorker(
	ctx context.Context,
	done chan struct{},
	self *workerHandle,
	groupID int64,
) {
	defer r.wg.Done()
	defer close(done)
	defer func() {
		if rec := recover(); rec != nil {
			log.Printf("runtime: panic in position worker #%d: %v\n%s", groupID, rec, debug.Stack())
		}
	}()
	defer func() {
		r.mu.Lock()
		if cur, ok := r.positionWorkers[groupID]; ok && cur == self {
			delete(r.positionWorkers, groupID)
		}
		r.mu.Unlock()
	}()

	evaluate := func() bool {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("runtime: panic evaluating position #%d: %v\n%s", groupID, rec, debug.Stack())
			}
		}()
		if !r.cfg.DisableMarketHoursCheck && !marketclock.IsRegularMarketHours(r.cfg.Clock()) {
			return true
		}
		if r.cfg.OnMonitorTradeGroup == nil {
			return true
		}
		stepCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
		stillOpen := r.cfg.OnMonitorTradeGroup(stepCtx, groupID)
		cancel()
		return stillOpen
	}

	if !evaluate() {
		return
	}

	timer := time.NewTimer(r.nextPositionTick(r.cfg.Clock()))
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			if !evaluate() {
				return
			}
			timer.Reset(r.nextPositionTick(r.cfg.Clock()))
		}
	}
}
