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
	StrategyTickInterval time.Duration
	PositionTickInterval time.Duration
	ReconcileInterval    time.Duration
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

	delayByAcc, defaultDelay := r.loadAccountDelays()
	strategies, err := r.cfg.Store.ListStrategies()
	if err != nil {
		log.Printf("runtime: list strategies failed: %v", err)
		return
	}
	stratByID := make(map[int64]store.StrategyRecord, len(strategies))
	for _, st := range strategies {
		stratByID[st.ID] = st
	}

	r.reconcileStrategies(rootCtx, strategies, delayByAcc, defaultDelay)
	r.reconcileTradeGroups(rootCtx, stratByID, delayByAcc, defaultDelay)
}

func (r *Runtime) loadAccountDelays() (map[int64]int, int) {
	accounts, err := r.cfg.Store.ListBrokerAccounts()
	if err != nil {
		return nil, 15
	}
	delays := make(map[int64]int, len(accounts))
	defaultDelay := 15
	hasDefault := false
	for _, acc := range accounts {
		delays[acc.ID] = acc.QuoteDelayMin
		if acc.IsDefault || !hasDefault {
			defaultDelay = acc.QuoteDelayMin
			hasDefault = true
		}
	}
	return delays, defaultDelay
}

func resolveQuoteDelay(accID *int64, delayByAcc map[int64]int, defaultDelay int) int {
	if accID != nil {
		if d, ok := delayByAcc[*accID]; ok {
			return d
		}
	}
	return defaultDelay
}

func strategySpecHash(st store.StrategyRecord, quoteDelayMin int) string {
	win := ""
	if st.Spec.Schedule.EntryWindow != nil {
		win = st.Spec.Schedule.EntryWindow.Start + "-" + st.Spec.Schedule.EntryWindow.End
	}
	return fmt.Sprintf("%s|%d|%s|%s|%v|%d",
		st.Spec.Schedule.Mode,
		st.Spec.Schedule.IntervalMin,
		strings.Join(st.Spec.Schedule.FixedTimes, ","),
		win,
		st.Spec.Schedule.Weekdays,
		quoteDelayMin,
	)
}

func (r *Runtime) reconcileStrategies(
	rootCtx context.Context,
	strategies []store.StrategyRecord,
	delayByAcc map[int64]int,
	defaultDelay int,
) {
	desired := make(map[int64]struct {
		strat         store.StrategyRecord
		quoteDelayMin int
		hash          string
	})
	for _, st := range strategies {
		if !st.Enabled {
			continue
		}
		if st.Spec.Schedule.Mode != "interval" && st.Spec.Schedule.Mode != "fixed_times" {
			continue
		}
		if st.Spec.Schedule.Mode == "fixed_times" && len(st.Spec.Schedule.FixedTimes) == 0 {
			continue
		}
		delay := resolveQuoteDelay(st.BrokerAccountID, delayByAcc, defaultDelay)
		desired[st.ID] = struct {
			strat         store.StrategyRecord
			quoteDelayMin int
			hash          string
		}{
			strat:         st,
			quoteDelayMin: delay,
			hash:          strategySpecHash(st, delay),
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
		go r.runStrategyWorker(wCtx, done, want.strat, want.quoteDelayMin)
	}
	r.mu.Unlock()

	for _, h := range toStop {
		<-h.done
	}
}

func (r *Runtime) reconcileTradeGroups(
	rootCtx context.Context,
	stratByID map[int64]store.StrategyRecord,
	delayByAcc map[int64]int,
	defaultDelay int,
) {
	openGroups, err := r.cfg.Store.ListTradeGroups(store.TradeGroupFilter{
		Status: "open",
		Limit:  500,
	})
	if err != nil {
		log.Printf("runtime: list open trade groups failed: %v", err)
		return
	}

	desired := make(map[int64]struct {
		quoteDelayMin int
		hash          string
	})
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
		delay := resolveQuoteDelay(tg.BrokerAccountID, delayByAcc, defaultDelay)
		desired[tg.ID] = struct {
			quoteDelayMin int
			hash          string
		}{
			quoteDelayMin: delay,
			hash:          fmt.Sprintf("tg|%d|%d", tg.ID, delay),
		}
	}

	var toStop []*workerHandle

	r.mu.Lock()
	if r.rootCtx == nil {
		r.mu.Unlock()
		return
	}
	for id, h := range r.positionWorkers {
		want, ok := desired[id]
		if !ok || h.specHash != want.hash {
			h.cancel()
			toStop = append(toStop, h)
			delete(r.positionWorkers, id)
		}
	}
	for id, want := range desired {
		if _, exists := r.positionWorkers[id]; exists {
			continue
		}
		wCtx, wCancel := context.WithCancel(rootCtx)
		done := make(chan struct{})
		handle := &workerHandle{
			specHash: want.hash,
			cancel:   wCancel,
			done:     done,
		}
		r.positionWorkers[id] = handle
		r.wg.Add(1)
		go r.runPositionWorker(wCtx, done, handle, id, want.quoteDelayMin)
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
	quoteDelayMin int,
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
		if !r.cfg.DisableMarketHoursCheck &&
			!IsEffectiveRegularMarketHours(now, quoteDelayMin) {
			return
		}
		eff := EffectiveMarketTime(now, quoteDelayMin).In(NYLocation())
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

func (r *Runtime) runPositionWorker(
	ctx context.Context,
	done chan struct{},
	self *workerHandle,
	groupID int64,
	quoteDelayMin int,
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
		if !r.cfg.DisableMarketHoursCheck && !IsEffectiveRegularMarketHours(r.cfg.Clock(), quoteDelayMin) {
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

	ticker := time.NewTicker(r.cfg.PositionTickInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if !evaluate() {
				return
			}
		}
	}
}
