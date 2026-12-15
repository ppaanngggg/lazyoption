package scheduler

import (
	"context"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"lazyoption/internal/store"
)

// RuntimeConfig configures the per-strategy and per-trade-group goroutine coordinator.
type RuntimeConfig struct {
	Store                store.Store
	OnStrategyScan       func(ctx context.Context, strategyID int64)
	OnMonitorTradeGroup  func(ctx context.Context, groupID int64) (stillOpen bool)
	Clock                func() time.Time
	StrategyTickInterval    time.Duration
	PositionTickInterval    time.Duration
	EODPositionTickInterval time.Duration
	ReconcileInterval       time.Duration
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

	mu              sync.Mutex
	rootCtx         context.Context
	rootCancel      context.CancelFunc
	coordDone       chan struct{}
	strategyWorkers map[int64]*workerHandle
	positionWorkers map[int64]*workerHandle
	wg              sync.WaitGroup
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
		ticker := time.NewTicker(r.cfg.ReconcileInterval)
		defer ticker.Stop()
		for {
			select {
			case <-runCtx.Done():
				return
			case <-ticker.C:
				r.Reconcile()
			}
		}
	}()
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
func (r *Runtime) Stats() (strategyWorkers int, positionWorkers int) {
	if r == nil {
		return 0, 0
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.strategyWorkers), len(r.positionWorkers)
}

// Reconcile synchronizes running strategy and trade-group goroutines against persisted store state.
func (r *Runtime) Reconcile() {
	if r == nil || r.cfg.Store == nil {
		return
	}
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
	deployments, err := r.cfg.Store.ListDeployments(store.DeploymentFilter{Enabled: &enabledTrue})
	if err != nil {
		log.Printf("runtime: list enabled deployments failed: %v", err)
		return
	}
	deployedStrategyIDs := make(map[int64]bool, len(deployments))
	for _, dep := range deployments {
		for _, sid := range dep.StrategyIDs {
			deployedStrategyIDs[sid] = true
		}
	}

	r.reconcileStrategies(rootCtx, strategies, deployedStrategyIDs)
	r.reconcileTradeGroups(rootCtx, stratByID)
}

func strategySpecHash(st store.StrategyRecord) string {
	win := ""
	if st.Spec.Schedule.EntryWindow != nil {
		win = st.Spec.Schedule.EntryWindow.Start + "-" + st.Spec.Schedule.EntryWindow.End
	}
	return fmt.Sprintf("%s|%d|%s|%s|%v",
		st.Spec.Schedule.Mode,
		st.Spec.Schedule.IntervalMin,
		strings.Join(st.Spec.Schedule.FixedTimes, ","),
		win,
		st.Spec.Schedule.Weekdays,
	)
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
		if tg.StrategyID == nil {
			continue
		}
		st, ok := stratByID[*tg.StrategyID]
		if !ok || len(st.Spec.Exits) == 0 {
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

	var lastRun time.Time
	firedSlots := make(map[string]bool)
	fixedSet := make(map[string]bool, len(strat.Spec.Schedule.FixedTimes))
	for _, hhmm := range strat.Spec.Schedule.FixedTimes {
		fixedSet[hhmm] = true
	}
	weekdaySet := make(map[time.Weekday]bool, len(strat.Spec.Schedule.Weekdays))
	for _, wd := range strat.Spec.Schedule.Weekdays {
		weekdaySet[time.Weekday(wd)] = true
	}

	evaluate := func() {
		now := r.cfg.Clock()
		if !r.cfg.DisableMarketHoursCheck && !IsRegularMarketHours(now) {
			return
		}
		eff := now.In(NYLocation())
		if len(weekdaySet) > 0 && !weekdaySet[eff.Weekday()] {
			return
		}
		hhmm := eff.Format("15:04")
		if ew := strat.Spec.Schedule.EntryWindow; ew != nil {
			if (ew.Start != "" && hhmm < ew.Start) || (ew.End != "" && hhmm > ew.End) {
				return
			}
		}

		shouldRun := false
		switch strat.Spec.Schedule.Mode {
		case "interval":
			interval := time.Duration(strat.Spec.Schedule.IntervalMin) * time.Minute
			if interval <= 0 {
				interval = 15 * time.Minute
			}
			if lastRun.IsZero() || now.Sub(lastRun) >= interval {
				shouldRun = true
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
			lastRun = now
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
	openT, closeT, isTrading := SessionBounds(now)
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
		r.mu.Lock()
		if cur, ok := r.positionWorkers[groupID]; ok && cur == self {
			delete(r.positionWorkers, groupID)
		}
		r.mu.Unlock()
	}()

	evaluate := func() bool {
		if !r.cfg.DisableMarketHoursCheck && !IsRegularMarketHours(r.cfg.Clock()) {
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
