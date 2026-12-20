package store

import (
	"sort"
	"strings"
	"sync"
	"time"
)

// ReplayStore is a pure in-memory implementation of ExecutionStore for deterministic
// backtest replay. It holds zero *sql.DB handles, zero broker_accounts, and zero live
// settings, making live-state leakage compile-time impossible and eliminating all
// SQLite I/O during simulation.
type ReplayStore struct {
	mu      sync.RWMutex
	nowFunc func() time.Time

	strategies     []StrategyRecord
	strategiesByID map[int64]StrategyRecord

	nextScanRunID int64
	scanRuns      []ScanRunRecord
	scanRunsByID  map[int64]int // id -> index in scanRuns

	nextSignalID int64
	signals      []SignalRecord
	signalsByID  map[int64]int
	signalsByRun map[int64][]int

	nextOrderID    int64
	orders         []TradeOrderRecord
	ordersByID     map[int64]int
	activeOrderIDs map[int64]struct{}

	nextGroupID        int64
	groups             []TradeGroupRecord
	groupsByID         map[int64]int
	groupByOpenOrderID map[int64]int
	openGroupIDs       map[int64]struct{}
}

// Compile-time check that *ReplayStore satisfies ExecutionStore.
var _ ExecutionStore = (*ReplayStore)(nil)

// NewReplayStore constructs an isolated in-memory ExecutionStore seeded with deep-copied
// strategies (with BrokerAccountID cleared and Enabled forced true) and the given virtual clock.
func NewReplayStore(strategies []StrategyRecord, clock func() time.Time) *ReplayStore {
	if clock == nil {
		clock = time.Now
	}
	rs := &ReplayStore{
		nowFunc:            clock,
		strategies:         make([]StrategyRecord, 0, len(strategies)),
		strategiesByID:     make(map[int64]StrategyRecord, len(strategies)),
		scanRunsByID:       make(map[int64]int),
		signalsByID:        make(map[int64]int),
		signalsByRun:       make(map[int64][]int),
		ordersByID:         make(map[int64]int),
		activeOrderIDs:     make(map[int64]struct{}),
		groupsByID:         make(map[int64]int),
		groupByOpenOrderID: make(map[int64]int),
		openGroupIDs:       make(map[int64]struct{}),
	}
	for _, st := range strategies {
		cp := NormalizeStrategyRecord(st)
		rs.strategies = append(rs.strategies, cp)
		rs.strategiesByID[cp.ID] = cp
	}
	return rs
}

func (r *ReplayStore) nowUTC() string {
	return r.nowFunc().UTC().Format("2006-01-02 15:04:05")
}

func isActiveOrderStatusStr(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "submitting", "pending", "pending_new", "open", "partially_filled", "pending_cancel", "accepted", "new", "held":
		return true
	default:
		return false
	}
}

func cloneInt64Ptr(p *int64) *int64 {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneStringPtr(p *string) *string {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneSignalRecord(s SignalRecord) SignalRecord {
	s.StrategyID = cloneInt64Ptr(s.StrategyID)
	if s.Breakevens != nil {
		be := make([]float64, len(s.Breakevens))
		copy(be, s.Breakevens)
		s.Breakevens = be
	}
	if s.Legs != nil {
		legs := make([]SignalLegRecord, len(s.Legs))
		copy(legs, s.Legs)
		s.Legs = legs
	}
	return s
}

func cloneOrderRecord(o TradeOrderRecord) TradeOrderRecord {
	o.StrategyID = cloneInt64Ptr(o.StrategyID)
	o.BrokerAccountID = cloneInt64Ptr(o.BrokerAccountID)
	o.SignalID = cloneInt64Ptr(o.SignalID)
	o.RunID = cloneInt64Ptr(o.RunID)
	o.TradeGroupID = cloneInt64Ptr(o.TradeGroupID)
	o.FilledAt = cloneStringPtr(o.FilledAt)
	if o.Legs != nil {
		legs := make([]SignalLegRecord, len(o.Legs))
		copy(legs, o.Legs)
		o.Legs = legs
	}
	return o
}

func cloneGroupRecord(g TradeGroupRecord) TradeGroupRecord {
	g.BrokerAccountID = cloneInt64Ptr(g.BrokerAccountID)
	g.StrategyID = cloneInt64Ptr(g.StrategyID)
	g.OpenOrderID = cloneInt64Ptr(g.OpenOrderID)
	g.ClosedAt = cloneStringPtr(g.ClosedAt)
	if g.Legs != nil {
		legs := make([]SignalLegRecord, len(g.Legs))
		copy(legs, g.Legs)
		g.Legs = legs
	}
	return g
}

// --- Strategies (read-only) ---

func (r *ReplayStore) ListStrategies() ([]StrategyRecord, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]StrategyRecord, len(r.strategies))
	copy(out, r.strategies)
	return out, nil
}

func (r *ReplayStore) GetStrategy(id int64) (*StrategyRecord, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	st, ok := r.strategiesByID[id]
	if !ok {
		return nil, nil
	}
	cp := st
	return &cp, nil
}

// --- Scan runs ---

func (r *ReplayStore) CreateScanRun(triggerType string, strategyID *int64, mode string) (ScanRunRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.nextScanRunID++
	rec := ScanRunRecord{
		ID:              r.nextScanRunID,
		TriggerType:     triggerType,
		StrategyID:      cloneInt64Ptr(strategyID),
		Mode:            mode,
		Status:          "running",
		DiagnosticsJSON: "{}",
		StartedAt:       r.nowUTC(),
	}
	r.scanRunsByID[rec.ID] = len(r.scanRuns)
	r.scanRuns = append(r.scanRuns, rec)
	return rec, nil
}

func (r *ReplayStore) FinishScanRun(id int64, status string, signalCount int, orderCount int, errMsg string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	idx, ok := r.scanRunsByID[id]
	if !ok {
		return nil
	}
	fin := r.nowUTC()
	r.scanRuns[idx].Status = status
	r.scanRuns[idx].SignalCount = signalCount
	r.scanRuns[idx].OrderCount = orderCount
	r.scanRuns[idx].ErrorMsg = errMsg
	r.scanRuns[idx].FinishedAt = &fin
	return nil
}

func (r *ReplayStore) SaveScanRunDiagnostics(id int64, diagnosticsJSON string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	idx, ok := r.scanRunsByID[id]
	if !ok {
		return nil
	}
	if strings.TrimSpace(diagnosticsJSON) == "" {
		diagnosticsJSON = "{}"
	}
	r.scanRuns[idx].DiagnosticsJSON = diagnosticsJSON
	return nil
}

func (r *ReplayStore) GetScanRun(id int64) (*ScanRunRecord, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	idx, ok := r.scanRunsByID[id]
	if !ok {
		return nil, nil
	}
	cp := r.scanRuns[idx]
	cp.StrategyID = cloneInt64Ptr(cp.StrategyID)
	cp.FinishedAt = cloneStringPtr(cp.FinishedAt)
	return &cp, nil
}

// --- Signals ---

func (r *ReplayStore) SaveScanSignals(runID int64, signals []SignalRecord) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	nowTS := r.nowUTC()
	for _, sig := range signals {
		r.nextSignalID++
		cp := cloneSignalRecord(sig)
		cp.ID = r.nextSignalID
		cp.RunID = runID
		cp.Symbol = strings.ToUpper(strings.TrimSpace(cp.Symbol))
		if cp.ValuationMode == "" {
			cp.ValuationMode = "mid"
		}
		if cp.ContractSymbol == "" && len(cp.Legs) > 0 {
			cp.ContractSymbol = cp.Legs[0].ContractSymbol
		}
		if cp.Strike == 0 && len(cp.Legs) > 0 {
			cp.Strike = cp.Legs[0].Strike
		}
		if cp.Delta == 0 && len(cp.Legs) > 0 {
			cp.Delta = cp.Legs[0].Delta
		}
		if cp.Premium == 0 {
			cp.Premium = cp.NetCredit
		}
		for i := range cp.Legs {
			if cp.Legs[i].LegIndex == 0 && i > 0 {
				cp.Legs[i].LegIndex = i
			}
			if cp.Legs[i].Quantity <= 0 {
				cp.Legs[i].Quantity = 1
			}
		}
		cp.CreatedAt = nowTS
		idx := len(r.signals)
		r.signals = append(r.signals, cp)
		r.signalsByID[cp.ID] = idx
		r.signalsByRun[runID] = append(r.signalsByRun[runID], idx)
	}
	return nil
}

func (r *ReplayStore) ListSignals(f SignalFilter) ([]SignalRecord, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	var indices []int
	if f.RunID != nil {
		indices = r.signalsByRun[*f.RunID]
	} else if len(f.RunIDs) > 0 {
		seen := make(map[int64]struct{}, len(f.RunIDs))
		for _, rid := range f.RunIDs {
			if _, ok := seen[rid]; ok {
				continue
			}
			seen[rid] = struct{}{}
			indices = append(indices, r.signalsByRun[rid]...)
		}
	} else {
		indices = make([]int, len(r.signals))
		for i := range r.signals {
			indices[i] = i
		}
	}

	out := make([]SignalRecord, 0, len(indices))
	symUpper := strings.ToUpper(strings.TrimSpace(f.Symbol))
	structLower := strings.ToLower(strings.TrimSpace(f.Structure))
	for _, idx := range indices {
		sig := r.signals[idx]
		if f.StrategyID != nil && (sig.StrategyID == nil || *sig.StrategyID != *f.StrategyID) {
			continue
		}
		if symUpper != "" && strings.ToUpper(sig.Symbol) != symUpper {
			continue
		}
		if structLower != "" && strings.ToLower(sig.Structure) != structLower {
			continue
		}
		if f.OnlyAffordable && !sig.SufficientBP {
			continue
		}
		out = append(out, cloneSignalRecord(sig))
	}

	sortDesc := strings.EqualFold(strings.TrimSpace(f.SortDir), "desc")
	switch strings.ToLower(strings.TrimSpace(f.SortBy)) {
	case "annual_return":
		sort.Slice(out, func(i, j int) bool {
			if out[i].AnnualReturn != out[j].AnnualReturn {
				if sortDesc {
					return out[i].AnnualReturn > out[j].AnnualReturn
				}
				return out[i].AnnualReturn < out[j].AnnualReturn
			}
			return out[i].ID < out[j].ID
		})
	case "net_credit":
		sort.Slice(out, func(i, j int) bool {
			if out[i].NetCredit != out[j].NetCredit {
				if sortDesc {
					return out[i].NetCredit > out[j].NetCredit
				}
				return out[i].NetCredit < out[j].NetCredit
			}
			return out[i].ID < out[j].ID
		})
	case "time":
		sort.Slice(out, func(i, j int) bool {
			if sortDesc {
				return out[i].ID > out[j].ID
			}
			return out[i].ID < out[j].ID
		})
	default:
		sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	}

	if f.Offset > 0 {
		if f.Offset >= len(out) {
			return []SignalRecord{}, nil
		}
		out = out[f.Offset:]
	}
	if f.Limit > 0 && len(out) > f.Limit {
		out = out[:f.Limit]
	}
	return out, nil
}

func (r *ReplayStore) GetSignalByID(id int64) (*SignalRecord, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	idx, ok := r.signalsByID[id]
	if !ok {
		return nil, nil
	}
	cp := cloneSignalRecord(r.signals[idx])
	return &cp, nil
}

// --- Trade orders & performance ---

func (r *ReplayStore) CreateTradeOrder(o TradeOrderRecord) (TradeOrderRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.nextOrderID++
	nowTS := r.nowUTC()
	cp := cloneOrderRecord(o)
	cp.ID = r.nextOrderID
	if cp.Quantity <= 0 {
		cp.Quantity = 1
	}
	if strings.TrimSpace(cp.OrderType) == "" {
		cp.OrderType = "limit"
	}
	if strings.TrimSpace(cp.Duration) == "" {
		cp.Duration = "day"
	}
	if strings.TrimSpace(cp.Status) == "" {
		cp.Status = "open"
	}
	if strings.TrimSpace(cp.TriggerSource) == "" {
		cp.TriggerSource = "auto"
	}
	if strings.TrimSpace(cp.OrderIntent) == "" {
		cp.OrderIntent = "open"
	}
	if cp.InitialLimitPrice == 0 && cp.LimitPrice > 0 {
		cp.InitialLimitPrice = cp.LimitPrice
	}
	cp.Symbol = strings.ToUpper(strings.TrimSpace(cp.Symbol))
	cp.CreatedAt = nowTS
	cp.UpdatedAt = nowTS

	idx := len(r.orders)
	r.orders = append(r.orders, cp)
	r.ordersByID[cp.ID] = idx
	if isActiveOrderStatusStr(cp.Status) {
		r.activeOrderIDs[cp.ID] = struct{}{}
	}
	return cloneOrderRecord(cp), nil
}

func (r *ReplayStore) GetTradeOrder(id int64) (*TradeOrderRecord, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	idx, ok := r.ordersByID[id]
	if !ok {
		return nil, nil
	}
	cp := cloneOrderRecord(r.orders[idx])
	return &cp, nil
}

func (r *ReplayStore) ListTradeOrders(f TradeOrderFilter) ([]TradeOrderRecord, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	stFilter := strings.ToLower(strings.TrimSpace(f.Status))
	symUpper := strings.ToUpper(strings.TrimSpace(f.Symbol))
	intentFilter := strings.ToLower(strings.TrimSpace(f.OrderIntent))
	var tgSet map[int64]struct{}
	if len(f.TradeGroupIDs) > 0 {
		tgSet = make(map[int64]struct{}, len(f.TradeGroupIDs))
		for _, id := range f.TradeGroupIDs {
			tgSet[id] = struct{}{}
		}
	}
	var brokerIDSet map[string]struct{}
	if ids := trimNonEmptyStrings(f.BrokerOrderIDs); len(ids) > 0 {
		brokerIDSet = make(map[string]struct{}, len(ids))
		for _, id := range ids {
			brokerIDSet[id] = struct{}{}
		}
	}
	var tagSet map[string]struct{}
	if tags := trimNonEmptyStrings(f.ClientTags); len(tags) > 0 {
		tagSet = make(map[string]struct{}, len(tags))
		for _, tag := range tags {
			tagSet[tag] = struct{}{}
		}
	}
	var runSet map[int64]struct{}
	if len(f.RunIDs) > 0 {
		runSet = make(map[int64]struct{}, len(f.RunIDs))
		for _, id := range f.RunIDs {
			runSet[id] = struct{}{}
		}
	}

	matchOrder := func(o TradeOrderRecord) bool {
		if f.BrokerAccountID != nil && (o.BrokerAccountID == nil || *o.BrokerAccountID != *f.BrokerAccountID) {
			return false
		}
		if f.StrategyID != nil && (o.StrategyID == nil || *o.StrategyID != *f.StrategyID) {
			return false
		}
		if f.TradeGroupID != nil && (o.TradeGroupID == nil || *o.TradeGroupID != *f.TradeGroupID) {
			return false
		}
		if tgSet != nil {
			if o.TradeGroupID == nil {
				return false
			}
			if _, ok := tgSet[*o.TradeGroupID]; !ok {
				return false
			}
		}
		if brokerIDSet != nil {
			if _, ok := brokerIDSet[strings.TrimSpace(o.BrokerOrderID)]; !ok {
				return false
			}
		}
		if tagSet != nil {
			if _, ok := tagSet[strings.TrimSpace(o.ClientTag)]; !ok {
				return false
			}
		}
		if runSet != nil {
			if o.RunID == nil {
				return false
			}
			if _, ok := runSet[*o.RunID]; !ok {
				return false
			}
		}
		if intentFilter == "close" {
			if !strings.EqualFold(o.OrderIntent, "close") {
				return false
			}
		} else if intentFilter == "open" {
			if strings.EqualFold(o.OrderIntent, "close") {
				return false
			}
		}
		if stFilter != "" && stFilter != "all" {
			if stFilter == "active" {
				if !isActiveOrderStatusStr(o.Status) {
					return false
				}
			} else if !strings.EqualFold(o.Status, stFilter) {
				return false
			}
		}
		if symUpper != "" && strings.ToUpper(o.Symbol) != symUpper {
			return false
		}
		return true
	}

	var out []TradeOrderRecord
	// Fast path for the hot replay query: Status == "active".
	if stFilter == "active" {
		out = make([]TradeOrderRecord, 0, len(r.activeOrderIDs))
		for id := range r.activeOrderIDs {
			o := r.orders[r.ordersByID[id]]
			if matchOrder(o) {
				out = append(out, cloneOrderRecord(o))
			}
		}
		sort.Slice(out, func(i, j int) bool { return out[i].ID > out[j].ID })
	} else {
		out = make([]TradeOrderRecord, 0, len(r.orders))
		for i := len(r.orders) - 1; i >= 0; i-- {
			o := r.orders[i]
			if matchOrder(o) {
				out = append(out, cloneOrderRecord(o))
			}
		}
	}

	if f.Offset > 0 {
		if f.Offset >= len(out) {
			return []TradeOrderRecord{}, nil
		}
		out = out[f.Offset:]
	}
	limit := f.Limit
	if limit <= 0 {
		limit = 200
	}
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (r *ReplayStore) UpdateTradeOrderStatus(id int64, status string, filledQuantity int, avgFillPrice float64, errMsg string, filledAt string, risk *TradeOrderRisk) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	idx, ok := r.ordersByID[id]
	if !ok {
		return nil
	}
	nowTS := r.nowUTC()
	o := &r.orders[idx]
	o.Status = status
	o.FilledQuantity = filledQuantity
	o.AvgFillPrice = avgFillPrice
	o.ErrorMsg = errMsg
	if risk != nil {
		o.Collateral = risk.Collateral
		o.MaxProfit = risk.MaxProfit
		o.MaxLoss = risk.MaxLoss
	}
	o.UpdatedAt = nowTS
	if strings.EqualFold(strings.TrimSpace(status), "filled") && o.FilledAt == nil {
		ts := strings.TrimSpace(filledAt)
		if ts == "" {
			ts = nowTS
		}
		o.FilledAt = &ts
	}
	if isActiveOrderStatusStr(status) {
		r.activeOrderIDs[id] = struct{}{}
	} else {
		delete(r.activeOrderIDs, id)
	}
	return nil
}

func (r *ReplayStore) UpdateTradeOrderSubmission(id int64, brokerOrderID string, status string, errMsg string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	idx, ok := r.ordersByID[id]
	if !ok {
		return nil
	}
	o := &r.orders[idx]
	o.BrokerOrderID = brokerOrderID
	o.Status = status
	o.ErrorMsg = errMsg
	o.UpdatedAt = r.nowUTC()
	if isActiveOrderStatusStr(status) {
		r.activeOrderIDs[id] = struct{}{}
	} else {
		delete(r.activeOrderIDs, id)
	}
	return nil
}

func (r *ReplayStore) UpdateTradeOrderReplacement(id int64, brokerOrderID string, newLimitPrice float64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	idx, ok := r.ordersByID[id]
	if !ok {
		return nil
	}
	o := &r.orders[idx]
	o.BrokerOrderID = brokerOrderID
	o.LimitPrice = newLimitPrice
	o.ChaseCount++
	o.UpdatedAt = r.nowUTC()
	return nil
}

func isActiveTradeGroupForToday(g TradeGroupRecord, today string) bool {
	return strings.EqualFold(g.Status, "open") && g.RemainingQuantity > 0 && (g.Expiration == "" || g.Expiration >= today)
}

func (r *ReplayStore) isUnrepresentedActiveOpeningOrderLocked(o TradeOrderRecord, today string) bool {
	intent := strings.ToLower(strings.TrimSpace(o.OrderIntent))
	if intent == "" {
		intent = "open"
	}
	if intent == "close" {
		return false
	}
	if o.Expiration != "" && o.Expiration < today {
		return false
	}
	st := strings.ToLower(strings.TrimSpace(o.Status))
	if isActiveOrderStatusStr(st) {
		if gIdx, ok := r.groupByOpenOrderID[o.ID]; ok {
			if isActiveTradeGroupForToday(r.groups[gIdx], today) {
				return false
			}
		}
		return true
	}
	if st == "filled" {
		_, hasGroup := r.groupByOpenOrderID[o.ID]
		return !hasGroup
	}
	return false
}

func (r *ReplayStore) CountActiveOrdersForStrategy(strategyID int64, today string) (int, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	count := 0
	for id := range r.openGroupIDs {
		g := r.groups[r.groupsByID[id]]
		if g.StrategyID == nil || *g.StrategyID != strategyID {
			continue
		}
		if isActiveTradeGroupForToday(g, today) {
			count++
		}
	}
	for _, o := range r.orders {
		if o.StrategyID == nil || *o.StrategyID != strategyID {
			continue
		}
		if r.isUnrepresentedActiveOpeningOrderLocked(o, today) {
			count++
		}
	}
	return count, nil
}

func (r *ReplayStore) CountActiveOrdersForAccountStrategy(brokerAccountID, strategyID int64, today string) (int, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	count := 0
	for id := range r.openGroupIDs {
		g := r.groups[r.groupsByID[id]]
		if g.BrokerAccountID == nil || *g.BrokerAccountID != brokerAccountID {
			continue
		}
		if g.StrategyID == nil || *g.StrategyID != strategyID {
			continue
		}
		if isActiveTradeGroupForToday(g, today) {
			count++
		}
	}
	for _, o := range r.orders {
		if o.BrokerAccountID == nil || *o.BrokerAccountID != brokerAccountID {
			continue
		}
		if o.StrategyID == nil || *o.StrategyID != strategyID {
			continue
		}
		if r.isUnrepresentedActiveOpeningOrderLocked(o, today) {
			count++
		}
	}
	return count, nil
}

func (r *ReplayStore) CountActiveOrdersForAccount(brokerAccountID *int64, today string) (int, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	count := 0
	for id := range r.openGroupIDs {
		g := r.groups[r.groupsByID[id]]
		if brokerAccountID != nil && (g.BrokerAccountID == nil || *g.BrokerAccountID != *brokerAccountID) {
			continue
		}
		if isActiveTradeGroupForToday(g, today) {
			count++
		}
	}
	for _, o := range r.orders {
		if brokerAccountID != nil && (o.BrokerAccountID == nil || *o.BrokerAccountID != *brokerAccountID) {
			continue
		}
		if r.isUnrepresentedActiveOpeningOrderLocked(o, today) {
			count++
		}
	}
	return count, nil
}

func (r *ReplayStore) CountOpeningOrdersBetween(brokerAccountID *int64, startUTC, endUTC string) (int, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	count := 0
	for _, o := range r.orders {
		if brokerAccountID != nil && (o.BrokerAccountID == nil || *o.BrokerAccountID != *brokerAccountID) {
			continue
		}
		intent := strings.ToLower(strings.TrimSpace(o.OrderIntent))
		if intent == "close" {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(o.Status)) {
		case "rejected", "canceled", "cancelled", "expired", "error":
			if o.FilledQuantity <= 0 {
				continue
			}
		}
		if o.CreatedAt >= startUTC && o.CreatedAt < endUTC {
			count++
		}
	}
	return count, nil
}

func (r *ReplayStore) HasActiveOrderForContracts(strategyID int64, contractKey string, today string) (bool, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for id := range r.openGroupIDs {
		g := r.groups[r.groupsByID[id]]
		if g.StrategyID == nil || *g.StrategyID != strategyID {
			continue
		}
		if g.ContractKey == contractKey && isActiveTradeGroupForToday(g, today) {
			return true, nil
		}
	}
	for _, o := range r.orders {
		if o.StrategyID == nil || *o.StrategyID != strategyID {
			continue
		}
		if o.ContractKey != contractKey {
			continue
		}
		if r.isUnrepresentedActiveOpeningOrderLocked(o, today) {
			return true, nil
		}
	}
	return false, nil
}

func (r *ReplayStore) HasActiveOrderForAccountStrategyContracts(brokerAccountID, strategyID int64, contractKey string, today string) (bool, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for id := range r.openGroupIDs {
		g := r.groups[r.groupsByID[id]]
		if g.BrokerAccountID == nil || *g.BrokerAccountID != brokerAccountID {
			continue
		}
		if g.StrategyID == nil || *g.StrategyID != strategyID {
			continue
		}
		if g.ContractKey == contractKey && isActiveTradeGroupForToday(g, today) {
			return true, nil
		}
	}
	for _, o := range r.orders {
		if o.BrokerAccountID == nil || *o.BrokerAccountID != brokerAccountID {
			continue
		}
		if o.StrategyID == nil || *o.StrategyID != strategyID {
			continue
		}
		if o.ContractKey != contractKey {
			continue
		}
		if r.isUnrepresentedActiveOpeningOrderLocked(o, today) {
			return true, nil
		}
	}
	return false, nil
}

func (r *ReplayStore) GetStrategyPerformance(_ *int64) ([]StrategyPerformance, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	byID := make(map[int64]*StrategyPerformance, len(r.strategies))
	ordered := make([]*StrategyPerformance, 0, len(r.strategies))
	for _, st := range r.strategies {
		perf := &StrategyPerformance{
			StrategyID:   st.ID,
			StrategyName: st.Name,
			Structure:    st.Structure,
		}
		byID[st.ID] = perf
		ordered = append(ordered, perf)
	}

	for _, o := range r.orders {
		if o.StrategyID == nil {
			continue
		}
		perf, ok := byID[*o.StrategyID]
		if !ok {
			perf = &StrategyPerformance{
				StrategyID:   *o.StrategyID,
				StrategyName: o.StrategyName,
				Structure:    o.Structure,
			}
			byID[*o.StrategyID] = perf
			ordered = append(ordered, perf)
		}
		perf.TotalOrders++
		isClose := strings.EqualFold(o.OrderIntent, "close")
		switch strings.ToLower(strings.TrimSpace(o.Status)) {
		case "filled":
			perf.FilledOrders++
			if !isClose {
				px := o.AvgFillPrice
				if px <= 0 && !strings.EqualFold(o.OrderType, "market") {
					px = o.LimitPrice
				}
				perf.CreditCollected += px * 100.0 * float64(o.Quantity)
				perf.CollateralDeployed += o.Collateral
			}
		case "open", "pending", "partially_filled":
			perf.OpenOrders++
			if !isClose {
				perf.CollateralDeployed += o.Collateral
			}
		case "rejected", "error":
			perf.RejectedOrders++
		case "canceled", "expired":
			perf.CanceledOrders++
		}
	}

	out := make([]StrategyPerformance, 0, len(ordered))
	for _, p := range ordered {
		if p.CollateralDeployed > 0 {
			p.EstimatedROC = p.CreditCollected / p.CollateralDeployed
		}
		out = append(out, *p)
	}
	return out, nil
}

// --- Trade groups ---

func (r *ReplayStore) CreateTradeGroup(g TradeGroupRecord) (TradeGroupRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.nextGroupID++
	nowTS := r.nowUTC()
	cp := cloneGroupRecord(g)
	cp.ID = r.nextGroupID
	cp.Symbol = strings.ToUpper(strings.TrimSpace(cp.Symbol))
	if strings.TrimSpace(cp.Status) == "" {
		cp.Status = "open"
	}
	if strings.TrimSpace(cp.Source) == "" {
		cp.Source = "order"
	}
	if strings.TrimSpace(cp.OpenedAt) == "" {
		cp.OpenedAt = nowTS
	}
	cp.UpdatedAt = nowTS

	idx := len(r.groups)
	r.groups = append(r.groups, cp)
	r.groupsByID[cp.ID] = idx
	if cp.OpenOrderID != nil {
		r.groupByOpenOrderID[*cp.OpenOrderID] = idx
	}
	if strings.EqualFold(cp.Status, "open") {
		r.openGroupIDs[cp.ID] = struct{}{}
	}
	return cloneGroupRecord(cp), nil
}

func (r *ReplayStore) GetTradeGroup(id int64) (*TradeGroupRecord, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	idx, ok := r.groupsByID[id]
	if !ok {
		return nil, nil
	}
	cp := cloneGroupRecord(r.groups[idx])
	return &cp, nil
}

func (r *ReplayStore) GetTradeGroupByOpenOrderID(openOrderID int64) (*TradeGroupRecord, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	idx, ok := r.groupByOpenOrderID[openOrderID]
	if !ok {
		return nil, nil
	}
	cp := cloneGroupRecord(r.groups[idx])
	return &cp, nil
}

func (r *ReplayStore) ListTradeGroups(f TradeGroupFilter) ([]TradeGroupRecord, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	stFilter := strings.ToLower(strings.TrimSpace(f.Status))
	var openOrderSet map[int64]struct{}
	if len(f.OpenOrderIDs) > 0 {
		openOrderSet = make(map[int64]struct{}, len(f.OpenOrderIDs))
		for _, id := range f.OpenOrderIDs {
			openOrderSet[id] = struct{}{}
		}
	}

	matchGroup := func(g TradeGroupRecord) bool {
		if f.BrokerAccountID != nil && (g.BrokerAccountID == nil || *g.BrokerAccountID != *f.BrokerAccountID) {
			return false
		}
		if f.StrategyID != nil && (g.StrategyID == nil || *g.StrategyID != *f.StrategyID) {
			return false
		}
		if openOrderSet != nil {
			if g.OpenOrderID == nil {
				return false
			}
			if _, ok := openOrderSet[*g.OpenOrderID]; !ok {
				return false
			}
		}
		if stFilter != "" && stFilter != "all" {
			if stFilter == "active" {
				if !isActiveOrderStatusStr(g.Status) {
					return false
				}
			} else if !strings.EqualFold(g.Status, stFilter) {
				return false
			}
		}
		return true
	}

	var out []TradeGroupRecord
	// Fast path for the hot replay query: Status == "open".
	if stFilter == "open" {
		out = make([]TradeGroupRecord, 0, len(r.openGroupIDs))
		for id := range r.openGroupIDs {
			g := r.groups[r.groupsByID[id]]
			if matchGroup(g) {
				out = append(out, cloneGroupRecord(g))
			}
		}
		sort.Slice(out, func(i, j int) bool { return out[i].ID > out[j].ID })
	} else {
		out = make([]TradeGroupRecord, 0, len(r.groups))
		for i := len(r.groups) - 1; i >= 0; i-- {
			g := r.groups[i]
			if matchGroup(g) {
				out = append(out, cloneGroupRecord(g))
			}
		}
	}

	if f.Offset > 0 {
		if f.Offset >= len(out) {
			return []TradeGroupRecord{}, nil
		}
		out = out[f.Offset:]
	}
	limit := f.Limit
	if limit <= 0 {
		limit = 200
	}
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (r *ReplayStore) UpdateTradeGroup(g TradeGroupRecord) (TradeGroupRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	idx, ok := r.groupsByID[g.ID]
	if !ok {
		return TradeGroupRecord{}, ErrNotFound
	}
	cp := cloneGroupRecord(g)
	cp.Symbol = strings.ToUpper(strings.TrimSpace(cp.Symbol))
	cp.UpdatedAt = r.nowUTC()
	r.groups[idx] = cp
	if cp.OpenOrderID != nil {
		r.groupByOpenOrderID[*cp.OpenOrderID] = idx
	}
	if strings.EqualFold(cp.Status, "open") {
		r.openGroupIDs[cp.ID] = struct{}{}
	} else {
		delete(r.openGroupIDs, cp.ID)
	}
	return cloneGroupRecord(cp), nil
}

func (r *ReplayStore) UpdateTradeGroupPeakProfit(id int64, peakProfitFrac float64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	idx, ok := r.groupsByID[id]
	if !ok {
		return nil
	}
	if peakProfitFrac > r.groups[idx].PeakProfitFrac {
		r.groups[idx].PeakProfitFrac = peakProfitFrac
		r.groups[idx].UpdatedAt = r.nowUTC()
	}
	return nil
}

// Snapshot returns a deep copy of all execution artifacts recorded during the replay run,
// ready for single-transaction persistence via Store.PersistExperimentRun.
func (r *ReplayStore) Snapshot() ExperimentRunData {
	r.mu.RLock()
	defer r.mu.RUnlock()

	runs := make([]ScanRunRecord, len(r.scanRuns))
	for i, sr := range r.scanRuns {
		sr.StrategyID = cloneInt64Ptr(sr.StrategyID)
		sr.FinishedAt = cloneStringPtr(sr.FinishedAt)
		runs[i] = sr
	}
	sigs := make([]SignalRecord, len(r.signals))
	for i, s := range r.signals {
		sigs[i] = cloneSignalRecord(s)
	}
	ords := make([]TradeOrderRecord, len(r.orders))
	for i, o := range r.orders {
		ords[i] = cloneOrderRecord(o)
	}
	grps := make([]TradeGroupRecord, len(r.groups))
	for i, g := range r.groups {
		grps[i] = cloneGroupRecord(g)
	}
	return ExperimentRunData{
		ScanRuns:    runs,
		Signals:     sigs,
		TradeOrders: ords,
		TradeGroups: grps,
	}
}
