package sim

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"lazyoption/internal/broker"
	"lazyoption/internal/domain"
	"lazyoption/internal/marketclock"
)

// Config configures the simulated trading broker.
type Config struct {
	InitialCash           float64
	InitialPositions      []broker.Position
	CommissionPerContract float64
	// Slippage is the half-spread slippage factor for limit order fills in [0, 1]:
	// 0.0 = exact mid, 0.5 = halfway between mid and natural bid/ask, 1.0 = natural bid/ask.
	Slippage float64
}

// Clock, OCCContract, EquityPoint, NewClock, and ParseOCC are aliased from internal/domain
// so non-sim packages do not need to import internal/broker/sim.
type (
	Clock       = domain.Clock
	OCCContract = domain.OCCContract
	EquityPoint = domain.EquityPoint
)

var (
	NewClock = domain.NewClock
	ParseOCC = domain.ParseOCC
)

// Summary aggregates final simulated account statistics.
type Summary struct {
	InitialEquity    float64 `json:"initial_equity"`
	FinalEquity      float64 `json:"final_equity"`
	RealizedPL       float64 `json:"realized_pl"`
	UnrealizedPL     float64 `json:"unrealized_pl"`
	TotalCommissions float64 `json:"total_commissions"`
	PeakCollateral   float64 `json:"peak_collateral"`
	OrdersPlaced     int     `json:"orders_placed"`
	OrdersFilled     int     `json:"orders_filled"`
	OrdersExpired    int     `json:"orders_expired"`
	OrdersCanceled   int     `json:"orders_canceled"`
	Assignments      int     `json:"assignments"`
	Expirations      int     `json:"expirations"`
}

// LedgerEvent records a cashflow, fill, expiration, or assignment event in chronological order.
type LedgerEvent struct {
	Timestamp       time.Time `json:"timestamp"`
	EventType       string    `json:"event_type"` // "fill", "expire_otm", "assign_put", "assign_call", "spread_settle", "expire_long"
	Symbol          string    `json:"symbol"`
	ContractSymbol  string    `json:"contract_symbol"`
	UnderlyingPrice float64   `json:"underlying_price"`
	Quantity        float64   `json:"quantity"`
	CashDelta       float64   `json:"cash_delta"`
	RealizedPLDelta float64   `json:"realized_pl_delta"`
	CashAfter       float64   `json:"cash_after"`
	Note            string    `json:"note"`
}

type equityPos struct {
	symbol    string
	quantity  float64
	costBasis float64 // total cost basis in dollars (positive for long)
	dateAcq   string
}

type optionPos struct {
	symbol     string
	underlying string
	expiration string
	optionType string // "put" or "call"
	strike     float64
	quantity   int     // negative = short, positive = long
	costBasis  float64 // signed cash paid (negative when credit received)
	dateAcq    string
}

type simOrder struct {
	record    broker.BrokerOrder
	req       broker.OrderRequest
	createdAt time.Time
	resting   bool
}

type settlementRecord struct {
	spot      float64
	assigned  bool
	settledAt time.Time
}

// Broker is a generic local simulated TradingBroker with order matching,
// collateral calculation, and option expiration/assignment settlement.
type Broker struct {
	mu               sync.Mutex
	clock            *Clock
	md               broker.MarketDataProvider
	cfg              Config
	initialEquity    float64
	cash             float64
	realizedPL       float64
	totalCommissions float64
	peakCollateral   float64
	assignments      int
	expirations      int
	nextOrderSeq     int64
	equities         map[string]*equityPos
	options          map[string]*optionPos
	settlements      map[string]settlementRecord
	orders           []*simOrder
	equityCurve      []EquityPoint
	ledger           []LedgerEvent
}

var _ broker.TradingBroker = (*Broker)(nil)

// New constructs a simulated TradingBroker backed by clock and market data provider md.
func New(clock *Clock, md broker.MarketDataProvider, cfg Config) *Broker {
	if clock == nil {
		clock = NewClock(time.Now())
	}
	if cfg.InitialCash <= 0 {
		cfg.InitialCash = 100000
	}
	if cfg.Slippage < 0 {
		cfg.Slippage = 0
	} else if cfg.Slippage > 1 {
		cfg.Slippage = 1
	}

	b := &Broker{
		clock:       clock,
		md:          md,
		cfg:         cfg,
		cash:        cfg.InitialCash,
		equities:    make(map[string]*equityPos),
		options:     make(map[string]*optionPos),
		settlements: make(map[string]settlementRecord),
	}

	initialPosVal := 0.0
	for _, p := range cfg.InitialPositions {
		sym := strings.ToUpper(strings.TrimSpace(p.Symbol))
		if sym == "" || p.Quantity == 0 {
			continue
		}
		if occ, err := ParseOCC(sym); err == nil {
			b.options[sym] = &optionPos{
				symbol:     sym,
				underlying: occ.Underlying,
				expiration: occ.Expiration,
				optionType: occ.OptionType,
				strike:     occ.Strike,
				quantity:   int(math.Round(p.Quantity)),
				costBasis:  p.CostBasis,
				dateAcq:    p.DateAcquired,
			}
			initialPosVal += p.CostBasis
		} else {
			b.equities[sym] = &equityPos{
				symbol:    sym,
				quantity:  p.Quantity,
				costBasis: p.CostBasis,
				dateAcq:   p.DateAcquired,
			}
			initialPosVal += p.CostBasis
		}
	}
	b.initialEquity = cfg.InitialCash + initialPosVal
	if len(cfg.InitialPositions) > 0 {
		b.updatePeakCollateralLocked(context.Background())
	}
	return b
}

// Name returns the broker identifier.
func (b *Broker) Name() string {
	return "sim"
}

// GetBalances returns current simulated equity, cash, option buying power, and P&L.
func (b *Broker) GetBalances(ctx context.Context, _ string) (broker.Balance, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.computeBalanceLocked(ctx), nil
}

// GetPositions returns current non-zero equity and option positions.
func (b *Broker) GetPositions(ctx context.Context, _ string) ([]broker.Position, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	var eqQuotes map[string]float64
	if len(b.equities) > 0 && b.md != nil {
		syms := make([]string, 0, len(b.equities))
		for sym, eq := range b.equities {
			if math.Abs(eq.quantity) >= 1e-9 {
				syms = append(syms, sym)
			}
		}
		if len(syms) > 0 {
			eqQuotes, _ = b.md.GetQuotes(ctx, syms)
		}
	}

	out := make([]broker.Position, 0, len(b.equities)+len(b.options))
	for _, eq := range b.equities {
		if math.Abs(eq.quantity) < 1e-9 {
			continue
		}
		avgEntry := math.Abs(eq.costBasis / eq.quantity)
		curPx := 0.0
		if eqQuotes != nil {
			curPx = eqQuotes[eq.symbol]
		}
		mktVal := eq.costBasis
		if curPx > 0 {
			mktVal = eq.quantity * curPx
		}
		upl := roundSimMoney(mktVal - eq.costBasis)
		uplPct := 0.0
		if denom := math.Abs(eq.costBasis); denom > 1e-9 {
			uplPct = math.Round((upl/denom)*10000) / 100
		}
		out = append(out, broker.Position{
			Symbol:          eq.symbol,
			Quantity:        eq.quantity,
			CostBasis:       roundSimMoney(eq.costBasis),
			AvgEntryPrice:   math.Round(avgEntry*10000) / 10000,
			CurrentPrice:    math.Round(curPx*10000) / 10000,
			MarketValue:     roundSimMoney(mktVal),
			UnrealizedPL:    upl,
			UnrealizedPLPct: uplPct,
			DateAcquired:    eq.dateAcq,
		})
	}

	var chainCache map[string]map[string]broker.OptionContract
	if len(b.options) > 0 {
		chainCache = make(map[string]map[string]broker.OptionContract)
	}
	for _, op := range b.options {
		if op.quantity == 0 {
			continue
		}
		avgEntry := math.Abs(op.costBasis) / (math.Abs(float64(op.quantity)) * 100.0)
		mark := b.lookupOptionMarkLocked(ctx, chainCache, op)
		curPx := 0.0
		mktVal := op.costBasis
		if mark >= 0 {
			curPx = mark
			mktVal = float64(op.quantity) * mark * 100.0
		}
		upl := roundSimMoney(mktVal - op.costBasis)
		uplPct := 0.0
		if denom := math.Abs(op.costBasis); denom > 1e-9 {
			uplPct = math.Round((upl/denom)*10000) / 100
		}
		out = append(out, broker.Position{
			Symbol:          op.symbol,
			Quantity:        float64(op.quantity),
			CostBasis:       roundSimMoney(op.costBasis),
			AvgEntryPrice:   math.Round(avgEntry*10000) / 10000,
			CurrentPrice:    math.Round(curPx*10000) / 10000,
			MarketValue:     roundSimMoney(mktVal),
			UnrealizedPL:    upl,
			UnrealizedPLPct: uplPct,
			DateAcquired:    op.dateAcq,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Symbol < out[j].Symbol
	})
	return out, nil
}

// IsPennyProgram delegates Penny Interval Program lookup to the underlying MarketDataProvider when available.
func (b *Broker) IsPennyProgram(symbol string) (bool, bool) {
	if pp, ok := b.md.(broker.PennyProgramProvider); ok {
		return pp.IsPennyProgram(symbol)
	}
	return false, false
}

// PlaceOrder validates buying power and queues a simulated order as "open".
func (b *Broker) PlaceOrder(ctx context.Context, _ string, req broker.OrderRequest) (broker.OrderResponse, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if len(req.Legs) == 0 {
		return broker.OrderResponse{}, fmt.Errorf("order has no legs")
	}

	if !isClosingOrder(req.Legs) && !b.reducesExistingOptionsOnlyLocked(req.Legs) {
		reserved, uncoveredShares := b.reservedCollateralAndUncoveredLocked(ctx)
		if reqBP := b.orderRequiredBPLocked(ctx, req, uncoveredShares); reqBP > 0 {
			availBP := b.cash - reserved
			if availBP < 0 {
				availBP = 0
			}
			if reqBP > availBP+1e-6 {
				return broker.OrderResponse{}, fmt.Errorf("insufficient option buying power: order requires $%.2f, available $%.2f", reqBP, availBP)
			}
		}
	}

	b.nextOrderSeq++
	id := fmt.Sprintf("sim-%d", b.nextOrderSeq)
	now := b.clock.Now()
	nowStr := now.Format(time.RFC3339)

	orderQty := orderPackageQty(req.Legs)
	optSym := ""
	side := ""
	if len(req.Legs) == 1 {
		optSym = req.Legs[0].OptionSymbol
		side = req.Legs[0].Action
	}

	rec := broker.BrokerOrder{
		ID:           id,
		Class:        req.Class,
		Symbol:       strings.ToUpper(strings.TrimSpace(req.Symbol)),
		OptionSymbol: optSym,
		Side:         side,
		Quantity:     float64(orderQty),
		Type:         req.OrderType,
		Duration:     req.Duration,
		Price:        req.Price,
		Status:       "open",
		Tag:          req.Tag,
		CreateDate:   nowStr,
	}

	b.orders = append(b.orders, &simOrder{
		record:    rec,
		req:       req,
		createdAt: now,
	})
	return broker.OrderResponse{ID: id, Status: "open"}, nil
}

// GetOrders returns all simulated orders.
func (b *Broker) GetOrders(_ context.Context, _ string) ([]broker.BrokerOrder, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	out := make([]broker.BrokerOrder, len(b.orders))
	for i, o := range b.orders {
		out[i] = o.record
	}
	return out, nil
}

// GetOrder returns a single simulated order by ID.
func (b *Broker) GetOrder(_ context.Context, _ string, orderID string) (*broker.BrokerOrder, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	id := strings.TrimSpace(orderID)
	for _, o := range b.orders {
		if o.record.ID == id {
			rec := o.record
			if len(o.record.Legs) > 0 {
				rec.Legs = append([]broker.BrokerOrderLeg(nil), o.record.Legs...)
			}
			return &rec, nil
		}
	}
	return nil, fmt.Errorf("order %s not found", orderID)
}

// CancelOrder marks an open simulated order as canceled.
func (b *Broker) CancelOrder(_ context.Context, _ string, orderID string) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	for _, o := range b.orders {
		if o.record.ID == orderID {
			if o.record.Status != "open" {
				return fmt.Errorf("order %s is %s and cannot be canceled", orderID, o.record.Status)
			}
			o.record.Status = "canceled"
			o.record.TransactionDate = b.clock.Now().Format(time.RFC3339)
			return nil
		}
	}
	return fmt.Errorf("order %s not found", orderID)
}

// ModifyOrder updates price, type, and duration on an open simulated order.
func (b *Broker) ModifyOrder(_ context.Context, _ string, orderID string, req broker.ModifyOrderRequest) (broker.OrderResponse, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	for _, o := range b.orders {
		if o.record.ID == orderID {
			if o.record.Status != "open" {
				return broker.OrderResponse{}, fmt.Errorf("order %s is %s and cannot be modified", orderID, o.record.Status)
			}
			px := math.Round(math.Abs(req.Price)*100) / 100
			if strings.TrimSpace(req.OrderType) != "" {
				o.record.Type = strings.ToLower(strings.TrimSpace(req.OrderType))
				o.req.OrderType = o.record.Type
			}
			if strings.TrimSpace(req.Duration) != "" {
				o.record.Duration = strings.ToLower(strings.TrimSpace(req.Duration))
				o.req.Duration = o.record.Duration
			}
			now := b.clock.Now()
			o.record.Price = px
			o.req.Price = px
			o.createdAt = now
			o.resting = false
			o.record.TransactionDate = now.Format(time.RFC3339)
			return broker.OrderResponse{ID: o.record.ID, Status: o.record.Status}, nil
		}
	}
	return broker.OrderResponse{}, fmt.Errorf("order %s not found", orderID)
}

// HasOpenOrders reports whether there are any unmatched open orders.
func (b *Broker) HasOpenOrders() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, o := range b.orders {
		if o.record.Status == "open" {
			return true
		}
	}
	return false
}

// HasOpenPositions reports whether the simulated account currently holds any open option or equity positions.
func (b *Broker) HasOpenPositions() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.options) > 0 || len(b.equities) > 0
}

// Step advances simulated broker state to virtual timestamp t:
// 1. Expires any prior-session day orders whose session close < t before matching.
// 2. Settles any option positions whose session close <= t.
// 3. Matches open orders against market data at t.
// 4. Expires remaining day orders at or after their session close.
func (b *Broker) Step(ctx context.Context, t time.Time) (bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	changed := false

	if b.expireDayOrdersLocked(t, true) {
		changed = true
	}

	settled, err := b.settleExpirationsLocked(ctx, t)
	if err != nil {
		return changed, err
	}
	if settled {
		b.updatePeakCollateralLocked(ctx)
		changed = true
	}

	if marketclock.IsRegularMarketHours(t) {
		matched, err := b.matchOpenOrdersLocked(ctx, t)
		if err != nil {
			return changed, err
		}
		if matched {
			changed = true
		}
	}

	if b.expireDayOrdersLocked(t, false) {
		b.updatePeakCollateralLocked(ctx)
		changed = true
	}

	return changed, nil
}

// RecordEquityPoint snapshots account valuation at t and appends it to the equity curve.
func (b *Broker) RecordEquityPoint(ctx context.Context, t time.Time) EquityPoint {
	b.mu.Lock()
	defer b.mu.Unlock()

	bal := b.computeBalanceLocked(ctx)
	pt := EquityPoint{
		Timestamp:    t,
		TotalEquity:  bal.TotalEquity,
		TotalCash:    bal.TotalCash,
		OptionBP:     bal.OptionBP,
		UnrealizedPL: bal.UnrealizedPL,
		RealizedPL:   roundSimMoney(b.realizedPL),
	}
	b.equityCurve = append(b.equityCurve, pt)
	return pt
}

// EquityCurve returns a copy of recorded equity points.
func (b *Broker) EquityCurve() []EquityPoint {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]EquityPoint, len(b.equityCurve))
	copy(out, b.equityCurve)
	return out
}

// Ledger returns a copy of all recorded fill and settlement cashflow events.
func (b *Broker) Ledger() []LedgerEvent {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]LedgerEvent, len(b.ledger))
	copy(out, b.ledger)
	return out
}

// SettlementInfo returns the settlement underlying price, assignment flag, and timestamp
// for a contract settled at expiration, if any.
func (b *Broker) SettlementInfo(contractSymbol string) (spot float64, assigned bool, settledAt time.Time, ok bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	rec, found := b.settlements[normalizeContractSymbol(contractSymbol)]
	if !found {
		return 0, false, time.Time{}, false
	}
	return rec.spot, rec.assigned, rec.settledAt, true
}

func normalizeContractSymbol(sym string) string {
	return strings.ReplaceAll(strings.ToUpper(strings.TrimSpace(sym)), " ", "")
}

func (b *Broker) recordSettlementLocked(sym string, spot float64, assigned bool, t time.Time) {
	key := normalizeContractSymbol(sym)
	prev, exists := b.settlements[key]
	b.settlements[key] = settlementRecord{
		spot:      spot,
		assigned:  assigned || (exists && prev.assigned),
		settledAt: t,
	}
}

// Summary returns final performance counters and valuation.
func (b *Broker) Summary(ctx context.Context) Summary {
	b.mu.Lock()
	defer b.mu.Unlock()

	bal := b.computeBalanceLocked(ctx)
	s := Summary{
		InitialEquity:    b.initialEquity,
		FinalEquity:      bal.TotalEquity,
		RealizedPL:       roundSimMoney(b.realizedPL),
		UnrealizedPL:     bal.UnrealizedPL,
		TotalCommissions: b.totalCommissions,
		PeakCollateral:   roundSimMoney(b.peakCollateral),
		OrdersPlaced:     len(b.orders),
		Assignments:      b.assignments,
		Expirations:      b.expirations,
	}
	for _, o := range b.orders {
		switch o.record.Status {
		case "filled":
			s.OrdersFilled++
		case "expired":
			s.OrdersExpired++
		case "canceled":
			s.OrdersCanceled++
		}
	}
	return s
}

func (b *Broker) computeBalanceLocked(ctx context.Context) broker.Balance {
	eqMktVal := 0.0
	eqUnrealized := 0.0
	if len(b.equities) > 0 {
		syms := make([]string, 0, len(b.equities))
		for sym, eq := range b.equities {
			if math.Abs(eq.quantity) > 1e-9 {
				syms = append(syms, sym)
			}
		}
		var quotes map[string]float64
		if len(syms) > 0 && b.md != nil {
			quotes, _ = b.md.GetQuotes(ctx, syms)
		}
		for _, sym := range syms {
			eq := b.equities[sym]
			price := 0.0
			if quotes != nil {
				price = quotes[sym]
			}
			var val float64
			if price > 0 {
				val = eq.quantity * price
			} else {
				val = eq.costBasis
			}
			eqMktVal += val
			eqUnrealized += val - eq.costBasis
		}
	}

	optMktVal := 0.0
	optUnrealized := 0.0
	if len(b.options) > 0 {
		chainCache := make(map[string]map[string]broker.OptionContract)
		for _, op := range b.options {
			if op.quantity == 0 {
				continue
			}
			mark := b.lookupOptionMarkLocked(ctx, chainCache, op)
			var val float64
			if mark >= 0 {
				val = float64(op.quantity) * mark * 100.0
			} else {
				val = op.costBasis
			}
			optMktVal += val
			optUnrealized += val - op.costBasis
		}
	}

	reserved := b.reservedCollateralLocked(ctx)
	optionBP := b.cash - reserved
	if optionBP < 0 {
		optionBP = 0
	}

	mktVal := eqMktVal + optMktVal
	return broker.Balance{
		TotalEquity:  b.cash + mktVal,
		TotalCash:    b.cash,
		OptionBP:     optionBP,
		MarketValue:  mktVal,
		UnrealizedPL: eqUnrealized + optUnrealized,
	}
}

func (b *Broker) lookupOptionMarkLocked(ctx context.Context, cache map[string]map[string]broker.OptionContract, op *optionPos) float64 {
	if b.md == nil {
		return -1
	}
	key := op.underlying + "|" + op.expiration
	bySym, ok := cache[key]
	if !ok {
		chain, err := b.md.GetOptionChain(ctx, op.underlying, op.expiration)
		bySym = make(map[string]broker.OptionContract, len(chain))
		if err == nil {
			for _, c := range chain {
				bySym[strings.TrimSpace(c.Symbol)] = c
			}
		}
		cache[key] = bySym
	}
	c, ok := bySym[strings.TrimSpace(op.symbol)]
	if !ok {
		return -1
	}
	return contractMidPrice(c)
}

func (b *Broker) reservedCollateralLocked(ctx context.Context) float64 {
	totalReserved, _ := b.reservedCollateralAndUncoveredLocked(ctx)
	return totalReserved
}

func (b *Broker) positionReservedCollateralLocked(ctx context.Context) (float64, map[string]float64) {
	type groupKey struct {
		underlying string
		expiration string
	}
	groups := make(map[groupKey][]*optionPos)
	for _, op := range b.options {
		if op.quantity == 0 {
			continue
		}
		k := groupKey{underlying: op.underlying, expiration: op.expiration}
		groups[k] = append(groups[k], op)
	}

	// Track equity shares available to cover short calls across filled positions and resting open orders.
	uncoveredShares := make(map[string]float64, len(b.equities))
	for sym, eq := range b.equities {
		if eq.quantity > 0 {
			uncoveredShares[sym] = eq.quantity
		}
	}

	totalReserved := 0.0
	for k, legs := range groups {
		var puts, calls []*optionPos
		for _, l := range legs {
			if l.optionType == "put" {
				puts = append(puts, l)
			} else {
				calls = append(calls, l)
			}
		}

		putCollateral := sideCollateral(puts, "put", 0, 0)
		var spot float64
		if len(calls) > 0 && b.md != nil {
			if quotes, err := b.md.GetQuotes(ctx, []string{k.underlying}); err == nil {
				spot = quotes[k.underlying]
			}
		}
		coveredContracts := int(math.Floor(uncoveredShares[k.underlying] / 100.0))
		callCollateral, usedCovered := sideCollateralWithCovered(calls, "call", spot, coveredContracts)
		uncoveredShares[k.underlying] -= float64(usedCovered * 100)

		// Same-underlying, same-expiration put and call short exposures (Iron Condor,
		// Iron Butterfly, Short Strangle, Short Straddle) cannot both expire ITM
		// simultaneously, so collateral only needs to cover the larger side.
		totalReserved += combineTwoSidedCollateral(putCollateral, callCollateral, puts, calls)
	}

	return totalReserved, uncoveredShares
}

func (b *Broker) positionDeployedCapitalLocked(ctx context.Context) float64 {
	posReserved, _ := b.positionReservedCollateralLocked(ctx)
	deployed := posReserved
	for _, eq := range b.equities {
		if math.Abs(eq.quantity) >= 1e-9 {
			deployed += eq.costBasis
		}
	}
	for _, op := range b.options {
		if op.quantity != 0 {
			deployed += op.costBasis
		}
	}
	if deployed < 0 {
		deployed = 0
	}
	return roundSimMoney(deployed)
}

func (b *Broker) updatePeakCollateralLocked(ctx context.Context) {
	if cur := b.positionDeployedCapitalLocked(ctx); cur > b.peakCollateral {
		b.peakCollateral = cur
	}
}

func (b *Broker) reservedCollateralAndUncoveredLocked(ctx context.Context) (float64, map[string]float64) {
	totalReserved, uncoveredShares := b.positionReservedCollateralLocked(ctx)

	// Also reserve collateral/debit BP for open opening orders not yet filled.
	for _, o := range b.orders {
		if o.record.Status != "open" {
			continue
		}
		totalReserved += b.orderRequiredBPLocked(ctx, o.req, uncoveredShares)
	}

	return totalReserved, uncoveredShares
}

func sideCollateral(legs []*optionPos, optType string, spot float64, coveredContracts int) float64 {
	col, _ := sideCollateralWithCovered(legs, optType, spot, coveredContracts)
	return col
}

func sortOptionLegs(legs []*optionPos, optType string) {
	sort.Slice(legs, func(i, j int) bool {
		if legs[i].strike != legs[j].strike {
			if optType == "put" {
				return legs[i].strike > legs[j].strike
			}
			return legs[i].strike < legs[j].strike
		}
		return legs[i].symbol < legs[j].symbol
	})
}

func sideCollateralWithCovered(legs []*optionPos, optType string, spot float64, coveredContracts int) (float64, int) {
	var shorts, longs []*optionPos
	shortRem := make(map[*optionPos]int)
	longRem := make(map[*optionPos]int)

	for _, l := range legs {
		if l.quantity < 0 {
			shorts = append(shorts, l)
			shortRem[l] = -l.quantity
		} else if l.quantity > 0 {
			longs = append(longs, l)
			longRem[l] = l.quantity
		}
	}
	sortOptionLegs(shorts, optType)
	sortOptionLegs(longs, optType)

	collateral := 0.0
	// 1. Pair credit vertical spreads first (short put > long put, or long call > short call).
	for _, sh := range shorts {
		for _, lg := range longs {
			if shortRem[sh] == 0 || longRem[lg] == 0 {
				continue
			}
			if optType == "put" && sh.strike > lg.strike {
				paired := minInt(shortRem[sh], longRem[lg])
				collateral += (sh.strike - lg.strike) * 100.0 * float64(paired)
				shortRem[sh] -= paired
				longRem[lg] -= paired
			} else if optType == "call" && lg.strike > sh.strike {
				paired := minInt(shortRem[sh], longRem[lg])
				collateral += (lg.strike - sh.strike) * 100.0 * float64(paired)
				shortRem[sh] -= paired
				longRem[lg] -= paired
			}
		}
	}
	// 2. Pair debit vertical spreads (long put > short put, or short call > long call):
	//    debit is already paid in cash at entry, so additional margin collateral is $0.
	for _, sh := range shorts {
		for _, lg := range longs {
			if shortRem[sh] == 0 || longRem[lg] == 0 {
				continue
			}
			if (optType == "put" && lg.strike > sh.strike) || (optType == "call" && sh.strike > lg.strike) {
				paired := minInt(shortRem[sh], longRem[lg])
				shortRem[sh] -= paired
				longRem[lg] -= paired
			}
		}
	}

	usedCovered := 0
	for _, sh := range shorts {
		rem := shortRem[sh]
		if rem <= 0 {
			continue
		}
		if optType == "put" {
			collateral += sh.strike * 100.0 * float64(rem)
		} else {
			cov := minInt(rem, coveredContracts-usedCovered)
			usedCovered += cov
			uncov := rem - cov
			if uncov > 0 {
				ref := sh.strike
				if spot > ref {
					ref = spot
				}
				collateral += ref * 100.0 * float64(uncov)
			}
		}
	}

	return collateral, usedCovered
}

func combineTwoSidedCollateral(putCol, callCol float64, puts, calls []*optionPos) float64 {
	if putCol > 0 && callCol > 0 && legsShareExpiration(puts, calls) {
		return math.Max(putCol, callCol)
	}
	return putCol + callCol
}

func legsShareExpiration(puts, calls []*optionPos) bool {
	exp := ""
	for _, l := range puts {
		if l.expiration == "" {
			return false
		}
		if exp == "" {
			exp = l.expiration
		} else if l.expiration != exp {
			return false
		}
	}
	for _, l := range calls {
		if l.expiration == "" {
			return false
		}
		if exp == "" {
			exp = l.expiration
		} else if l.expiration != exp {
			return false
		}
	}
	return exp != ""
}

func (b *Broker) reducesExistingOptionsOnlyLocked(legs []broker.OrderLeg) bool {
	if len(legs) == 0 {
		return false
	}
	for _, l := range legs {
		op := b.options[normalizeContractSymbol(l.OptionSymbol)]
		if op == nil || op.quantity == 0 {
			return false
		}
		if isBuyAction(l.Action) {
			if op.quantity >= 0 || -op.quantity < l.Quantity {
				return false
			}
		} else if isSellAction(l.Action) {
			if op.quantity <= 0 || op.quantity < l.Quantity {
				return false
			}
		} else {
			return false
		}
	}
	return true
}

func (b *Broker) orderRequiredBPLocked(ctx context.Context, req broker.OrderRequest, uncoveredShares map[string]float64) float64 {
	if isClosingOrder(req.Legs) || b.reducesExistingOptionsOnlyLocked(req.Legs) {
		return 0
	}
	orderQty := orderPackageQty(req.Legs)
	if orderQty <= 0 {
		orderQty = 1
	}

	var puts, calls []*optionPos
	var underlyingSym string
	for _, l := range req.Legs {
		occ, err := ParseOCC(l.OptionSymbol)
		if err != nil {
			continue
		}
		if underlyingSym == "" {
			underlyingSym = occ.Underlying
		}
		qty := l.Quantity
		if isSellAction(l.Action) {
			qty = -qty
		}
		p := &optionPos{
			symbol:     l.OptionSymbol,
			underlying: occ.Underlying,
			expiration: occ.Expiration,
			optionType: occ.OptionType,
			strike:     occ.Strike,
			quantity:   qty,
		}
		if occ.OptionType == "put" {
			puts = append(puts, p)
		} else {
			calls = append(calls, p)
		}
	}

	var spot float64
	if len(calls) > 0 && underlyingSym != "" && b.md != nil {
		if quotes, err := b.md.GetQuotes(ctx, []string{underlyingSym}); err == nil {
			spot = quotes[underlyingSym]
		}
	}
	coveredContracts := 0
	if uncoveredShares != nil {
		coveredContracts = int(math.Floor(uncoveredShares[underlyingSym] / 100.0))
	}
	putCol := sideCollateral(puts, "put", 0, 0)
	callCol, usedCovered := sideCollateralWithCovered(calls, "call", spot, coveredContracts)
	if uncoveredShares != nil && usedCovered > 0 {
		uncoveredShares[underlyingSym] -= float64(usedCovered * 100)
	}
	colReq := combineTwoSidedCollateral(putCol, callCol, puts, calls)

	debitReq := 0.0
	if isDebitOrder(req) {
		if req.Price > 0 {
			debitReq = req.Price * 100.0 * float64(orderQty)
		} else if strings.EqualFold(req.OrderType, "market") && b.md != nil {
			netDebit := 0.0
			for _, l := range req.Legs {
				occ, err := ParseOCC(l.OptionSymbol)
				if err != nil {
					continue
				}
				chain, cErr := b.md.GetOptionChain(ctx, occ.Underlying, occ.Expiration)
				if cErr != nil {
					continue
				}
				for _, c := range chain {
					if normalizeContractSymbol(c.Symbol) == normalizeContractSymbol(l.OptionSymbol) {
						if px, ok := legFillPrice(c, l.Action, true, len(req.Legs) > 1, b.cfg.Slippage); ok {
							if isBuyAction(l.Action) {
								netDebit += px * 100.0 * float64(l.Quantity)
							} else {
								netDebit -= px * 100.0 * float64(l.Quantity)
							}
						}
						break
					}
				}
			}
			if netDebit > 0 {
				debitReq = netDebit
			}
		}
	}
	return colReq + debitReq
}

func estimateOrderCollateral(req broker.OrderRequest) float64 {
	var puts, calls []*optionPos
	for _, l := range req.Legs {
		occ, err := ParseOCC(l.OptionSymbol)
		if err != nil {
			continue
		}
		qty := l.Quantity
		if isSellAction(l.Action) {
			qty = -qty
		}
		p := &optionPos{
			symbol:     l.OptionSymbol,
			underlying: occ.Underlying,
			expiration: occ.Expiration,
			optionType: occ.OptionType,
			strike:     occ.Strike,
			quantity:   qty,
		}
		if occ.OptionType == "put" {
			puts = append(puts, p)
		} else {
			calls = append(calls, p)
		}
	}
	putCol := sideCollateral(puts, "put", 0, 0)
	callCol := sideCollateral(calls, "call", 0, 0)
	return combineTwoSidedCollateral(putCol, callCol, puts, calls)
}

func (b *Broker) settleExpirationsLocked(ctx context.Context, t time.Time) (bool, error) {
	loc := nyLocation()

	type groupKey struct {
		underlying string
		expiration string
		optionType string
	}
	dueGroups := make(map[groupKey][]*optionPos)
	var dueSyms []string
	seenSym := make(map[string]bool)

	for _, op := range b.options {
		if op.quantity == 0 {
			continue
		}
		expClose, err := expirationCloseTime(op.expiration, loc)
		if err != nil || t.Before(expClose) {
			continue
		}
		k := groupKey{
			underlying: op.underlying,
			expiration: op.expiration,
			optionType: op.optionType,
		}
		dueGroups[k] = append(dueGroups[k], op)
		if !seenSym[op.underlying] {
			seenSym[op.underlying] = true
			dueSyms = append(dueSyms, op.underlying)
		}
	}

	if len(dueGroups) == 0 {
		return false, nil
	}

	var quotes map[string]float64
	if b.md != nil && len(dueSyms) > 0 {
		var err error
		quotes, err = b.md.GetQuotes(ctx, dueSyms)
		if err != nil {
			return false, fmt.Errorf("settlement get quotes: %w", err)
		}
	}

	// Deterministic processing order.
	keys := make([]groupKey, 0, len(dueGroups))
	for k := range dueGroups {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].expiration != keys[j].expiration {
			return keys[i].expiration < keys[j].expiration
		}
		if keys[i].underlying != keys[j].underlying {
			return keys[i].underlying < keys[j].underlying
		}
		return keys[i].optionType < keys[j].optionType
	})

	settledAny := false
	for _, k := range keys {
		legs := dueGroups[k]
		spot := 0.0
		if quotes != nil {
			spot = quotes[k.underlying]
		}
		if spot <= 0 {
			// Guard against missing underlying spot at expiration: do not silently expire OTM worthless.
			continue
		}
		settledAny = true

		var shorts, longs []*optionPos
		shortRem := make(map[*optionPos]int)
		longRem := make(map[*optionPos]int)
		for _, l := range legs {
			if l.quantity < 0 {
				shorts = append(shorts, l)
				shortRem[l] = -l.quantity
			} else if l.quantity > 0 {
				longs = append(longs, l)
				longRem[l] = l.quantity
			}
		}
		sortOptionLegs(shorts, k.optionType)
		sortOptionLegs(longs, k.optionType)

		// Cash-settle paired vertical spreads (credit spreads first, then debit spreads)
		// so defined-risk spreads don't trigger share assignment.
		settleSpreadPair := func(sh, lg *optionPos) {
			paired := minInt(shortRem[sh], longRem[lg])
			if paired <= 0 {
				return
			}
			shIntr := optionIntrinsic(k.optionType, sh.strike, spot)
			lgIntr := optionIntrinsic(k.optionType, lg.strike, spot)
			netCash := (lgIntr - shIntr) * 100.0 * float64(paired)
			b.cash += netCash

			shBasisSlice := sh.costBasis * (float64(paired) / float64(-sh.quantity))
			lgBasisSlice := lg.costBasis * (float64(paired) / float64(lg.quantity))
			plDelta := roundSimMoney(netCash - (shBasisSlice + lgBasisSlice))
			b.realizedPL = roundSimMoney(b.realizedPL + plDelta)
			b.ledger = append(b.ledger, LedgerEvent{
				Timestamp:       t,
				EventType:       "spread_settle",
				Symbol:          k.underlying,
				ContractSymbol:  fmt.Sprintf("%s / %s", sh.symbol, lg.symbol),
				UnderlyingPrice: spot,
				Quantity:        float64(paired),
				CashDelta:       netCash,
				RealizedPLDelta: plDelta,
				CashAfter:       b.cash,
				Note:            fmt.Sprintf("Spread settled at %s (spot %.2f)", k.expiration, spot),
			})

			shortRem[sh] -= paired
			longRem[lg] -= paired
			b.expirations += 2
			b.recordSettlementLocked(sh.symbol, spot, false, t)
			b.recordSettlementLocked(lg.symbol, spot, false, t)
		}
		for _, sh := range shorts {
			for _, lg := range longs {
				if shortRem[sh] == 0 || longRem[lg] == 0 {
					continue
				}
				isCreditSpread := (k.optionType == "put" && sh.strike > lg.strike) ||
					(k.optionType == "call" && lg.strike > sh.strike)
				if isCreditSpread {
					settleSpreadPair(sh, lg)
				}
			}
		}
		for _, sh := range shorts {
			for _, lg := range longs {
				if shortRem[sh] == 0 || longRem[lg] == 0 {
					continue
				}
				isDebitSpread := (k.optionType == "put" && lg.strike > sh.strike) ||
					(k.optionType == "call" && sh.strike > lg.strike)
				if isDebitSpread {
					settleSpreadPair(sh, lg)
				}
			}
		}

		// Settle remaining unpaired shorts (CSP / CC / naked).
		for _, sh := range shorts {
			rem := shortRem[sh]
			if rem <= 0 {
				continue
			}
			basisSlice := sh.costBasis * (float64(rem) / float64(-sh.quantity))
			b.expirations++

			isPutITM := k.optionType == "put" && spot > 0 && spot < sh.strike
			isCallITM := k.optionType == "call" && spot > 0 && spot > sh.strike

			if domain.IsCashSettledIndex(k.underlying) && (isPutITM || isCallITM) {
				// Cash-settled European index options settle strictly in cash with no share assignment.
				intr := optionIntrinsic(k.optionType, sh.strike, spot)
				cashOut := intr * 100.0 * float64(rem)
				b.cash -= cashOut
				plDelta := roundSimMoney((-cashOut) - basisSlice)
				b.realizedPL = roundSimMoney(b.realizedPL + plDelta)
				b.recordSettlementLocked(sh.symbol, spot, false, t)
				b.ledger = append(b.ledger, LedgerEvent{
					Timestamp:       t,
					EventType:       "spread_settle",
					Symbol:          sh.underlying,
					ContractSymbol:  sh.symbol,
					UnderlyingPrice: spot,
					Quantity:        -float64(rem),
					CashDelta:       -cashOut,
					RealizedPLDelta: plDelta,
					CashAfter:       b.cash,
					Note:            fmt.Sprintf("Cash-settled index short %s @ strike $%.2f (spot $%.2f, intrinsic $%.2f)", k.optionType, sh.strike, spot, intr),
				})
			} else if isPutITM {
				// Short Put assigned -> buy 100 * rem shares at strike.
				shares := float64(100 * rem)
				assignCost := sh.strike * shares
				b.cash -= assignCost
				b.addEquityAssignmentLocked(sh.underlying, shares, assignCost+basisSlice, t.Format("2006-01-02"))
				b.assignments++
				b.recordSettlementLocked(sh.symbol, spot, true, t)
				b.ledger = append(b.ledger, LedgerEvent{
					Timestamp:       t,
					EventType:       "assign_put",
					Symbol:          sh.underlying,
					ContractSymbol:  sh.symbol,
					UnderlyingPrice: spot,
					Quantity:        shares,
					CashDelta:       -assignCost,
					RealizedPLDelta: 0,
					CashAfter:       b.cash,
					Note:            fmt.Sprintf("Assigned %.0f shares @ $%.2f (spot $%.2f)", shares, sh.strike, spot),
				})
			} else if isCallITM {
				// Short Call assigned -> sell shares at strike if held, else cash-settle intrinsic.
				shares := float64(100 * rem)
				eq := b.equities[sh.underlying]
				if eq != nil && eq.quantity >= shares-1e-9 {
					proceeds := sh.strike * shares
					b.cash += proceeds
					eqBasisSlice := eq.costBasis * (shares / eq.quantity)
					plDelta := roundSimMoney((proceeds - basisSlice) - eqBasisSlice)
					b.realizedPL = roundSimMoney(b.realizedPL + plDelta)
					eq.quantity -= shares
					eq.costBasis -= eqBasisSlice
					if math.Abs(eq.quantity) < 1e-9 {
						delete(b.equities, sh.underlying)
					}
					b.assignments++
					b.recordSettlementLocked(sh.symbol, spot, true, t)
					b.ledger = append(b.ledger, LedgerEvent{
						Timestamp:       t,
						EventType:       "assign_call",
						Symbol:          sh.underlying,
						ContractSymbol:  sh.symbol,
						UnderlyingPrice: spot,
						Quantity:        -shares,
						CashDelta:       proceeds,
						RealizedPLDelta: plDelta,
						CashAfter:       b.cash,
						Note:            fmt.Sprintf("Called away %.0f shares @ $%.2f (spot $%.2f)", shares, sh.strike, spot),
					})
				} else {
					intr := optionIntrinsic("call", sh.strike, spot)
					cashOut := intr * 100.0 * float64(rem)
					b.cash -= cashOut
					plDelta := roundSimMoney((-cashOut) - basisSlice)
					b.realizedPL = roundSimMoney(b.realizedPL + plDelta)
					b.assignments++
					b.recordSettlementLocked(sh.symbol, spot, true, t)
					b.ledger = append(b.ledger, LedgerEvent{
						Timestamp:       t,
						EventType:       "assign_call",
						Symbol:          sh.underlying,
						ContractSymbol:  sh.symbol,
						UnderlyingPrice: spot,
						Quantity:        -float64(rem),
						CashDelta:       -cashOut,
						RealizedPLDelta: plDelta,
						CashAfter:       b.cash,
						Note:            fmt.Sprintf("Uncovered call cash-settled @ $%.2f (spot $%.2f)", sh.strike, spot),
					})
				}
			} else {
				// Expired worthless OTM -> keep full credit as realized P&L.
				plDelta := roundSimMoney(-basisSlice)
				b.realizedPL = roundSimMoney(b.realizedPL + plDelta)
				b.recordSettlementLocked(sh.symbol, spot, false, t)
				b.ledger = append(b.ledger, LedgerEvent{
					Timestamp:       t,
					EventType:       "expire_otm",
					Symbol:          sh.underlying,
					ContractSymbol:  sh.symbol,
					UnderlyingPrice: spot,
					Quantity:        float64(rem),
					CashDelta:       0,
					RealizedPLDelta: plDelta,
					CashAfter:       b.cash,
					Note:            fmt.Sprintf("Expired OTM worthless (strike $%.2f, spot $%.2f)", sh.strike, spot),
				})
			}
		}

		// Settle remaining unpaired longs.
		for _, lg := range longs {
			rem := longRem[lg]
			if rem <= 0 {
				continue
			}
			basisSlice := lg.costBasis * (float64(rem) / float64(lg.quantity))
			intr := optionIntrinsic(k.optionType, lg.strike, spot)
			cashIn := intr * 100.0 * float64(rem)
			b.cash += cashIn
			plDelta := roundSimMoney(cashIn - basisSlice)
			b.realizedPL = roundSimMoney(b.realizedPL + plDelta)
			b.expirations++
			b.recordSettlementLocked(lg.symbol, spot, false, t)
			b.ledger = append(b.ledger, LedgerEvent{
				Timestamp:       t,
				EventType:       "expire_long",
				Symbol:          lg.underlying,
				ContractSymbol:  lg.symbol,
				UnderlyingPrice: spot,
				Quantity:        float64(rem),
				CashDelta:       cashIn,
				RealizedPLDelta: plDelta,
				CashAfter:       b.cash,
				Note:            fmt.Sprintf("Long option settled (strike $%.2f, spot $%.2f)", lg.strike, spot),
			})
		}

		for _, l := range legs {
			delete(b.options, l.symbol)
		}
	}

	return settledAny, nil
}

func (b *Broker) addEquityAssignmentLocked(symbol string, shares, adjCostBasis float64, dateAcq string) {
	eq, ok := b.equities[symbol]
	if !ok {
		b.equities[symbol] = &equityPos{
			symbol:    symbol,
			quantity:  shares,
			costBasis: adjCostBasis,
			dateAcq:   dateAcq,
		}
		return
	}
	eq.quantity += shares
	eq.costBasis += adjCostBasis
	if eq.dateAcq == "" {
		eq.dateAcq = dateAcq
	}
}

func (b *Broker) matchOpenOrdersLocked(ctx context.Context, t time.Time) (bool, error) {
	if b.md == nil {
		return false, nil
	}

	contractLookup, hasContractLookup := b.md.(broker.OptionContractLookup)
	chainCache := make(map[string]map[string]broker.OptionContract)
	spotCache := make(map[string]float64)
	getSpot := func(sym string) float64 {
		if s, ok := spotCache[sym]; ok {
			return s
		}
		quotes, err := b.md.GetQuotes(ctx, []string{sym})
		s := 0.0
		if err == nil {
			s = quotes[sym]
		}
		spotCache[sym] = s
		return s
	}
	changed := false

	for _, o := range b.orders {
		if o.record.Status != "open" {
			continue
		}

		orderQty := orderPackageQty(o.req.Legs)
		if orderQty <= 0 {
			continue
		}

		unitCredit := 0.0
		naturalCredit := 0.0
		hasNatural := true
		totalContracts := 0
		allFound := true

		resolved := make([]legResolved, 0, len(o.req.Legs))

		isMarket := strings.EqualFold(o.req.OrderType, "market")
		isMultiLeg := len(o.req.Legs) > 1
		isCloseOrder := isClosingOrder(o.req.Legs)

		var naturalResolved []legResolved
		if !isMarket && isMultiLeg {
			naturalResolved = make([]legResolved, 0, len(o.req.Legs))
		}

		// Pre-fetch only the order's legs when the provider supports direct contract lookup.
		var directBySym map[string]broker.OptionContract
		if hasContractLookup {
			byKey := make(map[string][]string, 1)
			for _, l := range o.req.Legs {
				occ, err := ParseOCC(l.OptionSymbol)
				if err != nil {
					continue
				}
				key := occ.Underlying + "|" + occ.Expiration
				byKey[key] = append(byKey[key], strings.TrimSpace(l.OptionSymbol))
			}
			directBySym = make(map[string]broker.OptionContract, len(o.req.Legs))
			for key, syms := range byKey {
				parts := strings.SplitN(key, "|", 2)
				if fetched, err := contractLookup.GetOptionContracts(ctx, parts[0], parts[1], syms); err == nil {
					for _, c := range fetched {
						directBySym[strings.TrimSpace(c.Symbol)] = c
					}
				}
			}
		}

		for _, l := range o.req.Legs {
			occ, err := ParseOCC(l.OptionSymbol)
			if err != nil {
				allFound = false
				break
			}
			var c broker.OptionContract
			var ok bool
			if hasContractLookup {
				c, ok = directBySym[strings.TrimSpace(l.OptionSymbol)]
			} else {
				key := occ.Underlying + "|" + occ.Expiration
				bySym, cached := chainCache[key]
				if !cached {
					chain, err := b.md.GetOptionChain(ctx, occ.Underlying, occ.Expiration)
					bySym = make(map[string]broker.OptionContract, len(chain))
					if err == nil {
						for _, item := range chain {
							bySym[strings.TrimSpace(item.Symbol)] = item
						}
					}
					chainCache[key] = bySym
				}
				c, ok = bySym[strings.TrimSpace(l.OptionSymbol)]
			}
			quoteFound := ok
			var px float64
			if quoteFound {
				px, ok = legFillPrice(c, l.Action, isMarket, isMultiLeg, b.cfg.Slippage)
			}
			if !quoteFound && isMarket && isCloseOrder && (isMultiLeg || isBuyAction(l.Action)) {
				// For closing market orders (e.g. EOD time_before_close backstop), a dead/quiet
				// far-OTM wing evicted by the 2m quote TTL must not block closing the position.
				// Fall back conservatively to intrinsic value from underlying spot:
				//   - sell_to_close (closing long wing in a multi-leg spread): max(0, intrinsic) ($0.00 if OTM)
				//   - buy_to_close (closing short leg): max(0.01, intrinsic) (never a free $0 cover)
				if spot := getSpot(occ.Underlying); spot > 0 {
					intrinsic := optionIntrinsic(occ.OptionType, occ.Strike, spot)
					if isSellAction(l.Action) {
						px = math.Max(0, intrinsic)
						ok = true
					} else if isBuyAction(l.Action) {
						// Never strip extrinsic value from a short leg while meaningful time remains;
						// only fall back to intrinsic on expiration day within 15 minutes of close.
						if expClose, err := expirationCloseTime(occ.Expiration, nyLocation()); err == nil && expClose.Sub(t) <= 15*time.Minute {
							px = math.Max(0.01, intrinsic)
							ok = true
						}
					}
				}
			}
			if !ok {
				allFound = false
				break
			}

			unitLegQty := l.Quantity / orderQty
			if unitLegQty < 1 {
				unitLegQty = 1
			}
			sign := 1.0
			if isBuyAction(l.Action) {
				sign = -1.0
			}
			unitCredit += sign * px * float64(unitLegQty)
			totalContracts += l.Quantity

			resolved = append(resolved, legResolved{
				leg:        l,
				occ:        occ,
				unitLegQty: unitLegQty,
				fillPrice:  px,
			})

			if !isMarket {
				if natPx, natOK := legFillPrice(c, l.Action, true, isMultiLeg, 1.0); quoteFound && natOK {
					naturalCredit += sign * natPx * float64(unitLegQty)
					if isMultiLeg {
						naturalResolved = append(naturalResolved, legResolved{
							leg:        l,
							occ:        occ,
							unitLegQty: unitLegQty,
							fillPrice:  natPx,
						})
					}
				} else {
					hasNatural = false
				}
			}
		}

		if !allFound {
			continue
		}

		// Arbitrage-free spread-width cap for single-expiration vertical spreads and Iron Condors:
		// raw individual leg quotes (especially wide ITM 15:50 ET quotes) can otherwise sum to a
		// debit exceeding the spread's theoretical maximum width (e.g. $6.27 on a $5-wide IC).
		if isMultiLeg {
			unitCredit = clampVerticalSpreadCredit(resolved, unitCredit)
			if !isMarket && hasNatural {
				naturalCredit = clampVerticalSpreadCredit(naturalResolved, naturalCredit)
			}
		}

		// Guard against impossible non-positive fills on any order (market or limit) opening a credit structure
		// (e.g. wide/one-sided quotes on XSP credit spreads, Iron Condors, or Iron Butterflies producing <= $0.00 credit).
		if !isCloseOrder && isOpeningCreditStructure(resolved) && unitCredit <= 1e-9 {
			continue
		}

		execCredit := unitCredit
		if !isMarket {
			if isDebitOrder(o.req) {
				if -unitCredit > o.req.Price+1e-9 {
					o.resting = true
					continue
				}
				// A resting passive limit order fills at its limit price when crossed on a
				// later bar rather than capturing phantom price improvement from bar jumps.
				// On the placement bar, a limit order inside the bid/ask spread (limit <= natural
				// debit) is passive and fills at its exact limit price; price improvement is only
				// granted when the limit strictly crosses natural (marketable through the ask/bid),
				// capped at the conservative cent-ceiled natural debit.
				execCredit = -o.req.Price
				if !o.resting && !t.After(o.createdAt) && hasNatural {
					naturalDebit := -naturalCredit
					if naturalDebit < 0 {
						naturalDebit = 0
					}
					if naturalDebit < o.req.Price-1e-9 {
						natAligned := math.Ceil(naturalDebit*100-1e-9) / 100
						if natAligned < 0 {
							natAligned = 0
						}
						if natAligned < o.req.Price {
							execCredit = -natAligned
						}
					}
				}
			} else {
				if unitCredit+1e-9 < o.req.Price {
					o.resting = true
					continue
				}
				// Passive/inside-spread credit limit fills at its exact limit price; only a
				// same-bar marketable limit strictly below natural improves up to the
				// conservative cent-floored natural credit (never improving to mid or gifting
				// an extra half-cent).
				execCredit = o.req.Price
				if !o.resting && !t.After(o.createdAt) && hasNatural && naturalCredit > o.req.Price+1e-9 {
					natAligned := math.Floor(naturalCredit*100+1e-9) / 100
					if natAligned > o.req.Price {
						execCredit = natAligned
					}
				}
			}
		}

		commission := b.cfg.CommissionPerContract * float64(totalContracts)
		grossCash := execCredit * 100.0 * float64(orderQty)
		b.cash += grossCash - commission
		b.totalCommissions += commission
		b.realizedPL = roundSimMoney(b.realizedPL - commission)

		// Allocate position cost basis across legs proportionally while preserving each leg's
		// economic sign (sell legs <= 0, buy legs >= 0) so sum(costBasis) == -grossCash.
		rawBases := make([]float64, len(resolved))
		legSells := make([]bool, len(resolved))
		legQtys := make([]int, len(resolved))
		for i, r := range resolved {
			sell := isSellAction(r.leg.Action)
			sign := 1.0
			if sell {
				sign = -1.0
			}
			rawBases[i] = sign * r.fillPrice * 100.0 * float64(r.leg.Quantity)
			legSells[i] = sell
			legQtys[i] = r.leg.Quantity
		}
		legBases := allocateLegCostBases(rawBases, legSells, legQtys, -grossCash)

		dateStr := t.Format("2006-01-02")
		closedPL := 0.0
		for i, r := range resolved {
			deltaQty := r.leg.Quantity
			if legSells[i] {
				deltaQty = -r.leg.Quantity
			}
			closedPL += b.applyOptionFillLocked(r.leg.OptionSymbol, r.occ, deltaQty, legBases[i], dateStr)
		}

		o.record.Status = "filled"
		signedCredit := math.Round(execCredit*10000) / 10000
		o.record.AvgFillPrice = math.Abs(signedCredit)
		o.record.NetFillCredit = &signedCredit
		o.record.ExecQuantity = float64(orderQty)
		o.record.TransactionDate = t.Format(time.RFC3339)

		contractDesc := o.record.OptionSymbol
		if contractDesc == "" && len(o.req.Legs) > 0 {
			syms := make([]string, len(o.req.Legs))
			for i, l := range o.req.Legs {
				syms[i] = l.OptionSymbol
			}
			contractDesc = strings.Join(syms, " / ")
		}
		b.ledger = append(b.ledger, LedgerEvent{
			Timestamp:       t,
			EventType:       "fill",
			Symbol:          o.record.Symbol,
			ContractSymbol:  contractDesc,
			Quantity:        float64(orderQty),
			CashDelta:       grossCash - commission,
			RealizedPLDelta: roundSimMoney(closedPL - commission),
			CashAfter:       b.cash,
			Note:            fmt.Sprintf("Order %s filled @ $%.2f (comm $%.2f)", o.record.ID, o.record.AvgFillPrice, commission),
		})
		b.updatePeakCollateralLocked(ctx)
		changed = true
	}

	return changed, nil
}

// allocateLegCostBases distributes targetBasis (= -grossCash) across legs proportionally
// while preserving each leg's economic sign (sell legs <= 0, buy legs >= 0).
func allocateLegCostBases(rawBases []float64, isSell []bool, qtys []int, targetBasis float64) []float64 {
	n := len(rawBases)
	if n == 0 {
		return nil
	}
	if n == 1 {
		return []float64{targetBasis}
	}

	allSell, allBuy := true, true
	rawSum := 0.0
	totalQty := 0
	for i := 0; i < n; i++ {
		if isSell[i] {
			allBuy = false
		} else {
			allSell = false
		}
		rawSum += rawBases[i]
		totalQty += qtys[i]
	}

	if (allSell && targetBasis <= 0 && rawSum < -1e-9) || (allBuy && targetBasis >= 0 && rawSum > 1e-9) {
		scale := targetBasis / rawSum
		out := make([]float64, n)
		for i := 0; i < n; i++ {
			out[i] = rawBases[i] * scale
		}
		return out
	}

	bases := make([]float64, n)
	copy(bases, rawBases)
	clamped := make([]bool, n)

	for iter := 0; iter <= n; iter++ {
		curSum := 0.0
		for _, b := range bases {
			curSum += b
		}
		residual := targetBasis - curSum
		if math.Abs(residual) <= 1e-9 {
			return bases
		}

		weightSum := 0.0
		useQtyWeight := false
		for i := 0; i < n; i++ {
			if !clamped[i] {
				weightSum += math.Abs(rawBases[i])
			}
		}
		if weightSum <= 1e-9 {
			useQtyWeight = true
			for i := 0; i < n; i++ {
				if !clamped[i] {
					weightSum += float64(qtys[i])
				}
			}
		}
		if weightSum <= 1e-9 {
			break
		}

		anyClamped := false
		for i := 0; i < n; i++ {
			if clamped[i] {
				continue
			}
			w := math.Abs(rawBases[i])
			if useQtyWeight {
				w = float64(qtys[i])
			}
			candidate := bases[i] + residual*(w/weightSum)
			if isSell[i] && candidate > 0 {
				bases[i] = 0
				clamped[i] = true
				anyClamped = true
			} else if !isSell[i] && candidate < 0 {
				bases[i] = 0
				clamped[i] = true
				anyClamped = true
			} else {
				bases[i] = candidate
			}
		}
		if !anyClamped {
			return bases
		}
	}

	// Fallback if all legs were clamped and a residual still remains: preserve exact sum.
	curSum := 0.0
	for _, b := range bases {
		curSum += b
	}
	if rem := targetBasis - curSum; math.Abs(rem) > 1e-9 && totalQty > 0 {
		perQty := rem / float64(totalQty)
		for i := 0; i < n; i++ {
			bases[i] += perQty * float64(qtys[i])
		}
	}
	return bases
}

func (b *Broker) applyOptionFillLocked(symbol string, occ OCCContract, deltaQty int, deltaBasis float64, dateAcq string) float64 {
	if deltaQty == 0 {
		return 0
	}
	pos, ok := b.options[symbol]
	if !ok {
		b.options[symbol] = &optionPos{
			symbol:     symbol,
			underlying: occ.Underlying,
			expiration: occ.Expiration,
			optionType: occ.OptionType,
			strike:     occ.Strike,
			quantity:   deltaQty,
			costBasis:  deltaBasis,
			dateAcq:    dateAcq,
		}
		return 0
	}

	// Same direction: add to existing position.
	if (pos.quantity > 0 && deltaQty > 0) || (pos.quantity < 0 && deltaQty < 0) {
		pos.quantity += deltaQty
		pos.costBasis += deltaBasis
		return 0
	}

	// Opposite direction: realize P&L immediately using average cost.
	oldAbs := pos.quantity
	if oldAbs < 0 {
		oldAbs = -oldAbs
	}
	deltaAbs := deltaQty
	if deltaAbs < 0 {
		deltaAbs = -deltaAbs
	}

	switch {
	case deltaAbs < oldAbs:
		// Partial close: slice proportional original cost basis and realize immediately.
		closedOrigBasis := pos.costBasis * (float64(deltaAbs) / float64(oldAbs))
		closedPL := -(closedOrigBasis + deltaBasis)
		pos.quantity += deltaQty
		pos.costBasis -= closedOrigBasis
		b.realizedPL += closedPL
		return closedPL

	case deltaAbs == oldAbs:
		// Exact full close.
		closedPL := -(pos.costBasis + deltaBasis)
		b.realizedPL += closedPL
		delete(b.options, symbol)
		return closedPL

	default:
		// Position flip: close entire existing position, open remainder in opposite direction.
		closeDeltaBasis := deltaBasis * (float64(oldAbs) / float64(deltaAbs))
		closedPL := -(pos.costBasis + closeDeltaBasis)
		b.realizedPL += closedPL
		pos.quantity += deltaQty
		pos.costBasis = deltaBasis - closeDeltaBasis
		pos.dateAcq = dateAcq
		return closedPL
	}
}

func (b *Broker) expireDayOrdersLocked(t time.Time, strictlyAfter bool) bool {
	loc := nyLocation()
	changed := false
	for _, o := range b.orders {
		if o.record.Status != "open" {
			continue
		}
		if !strings.EqualFold(o.record.Duration, "day") {
			continue
		}
		created, err := time.Parse(time.RFC3339, o.record.CreateDate)
		if err != nil {
			continue
		}
		dayClose := sessionCloseTime(created.In(loc), loc)
		expired := !t.Before(dayClose)
		if strictlyAfter {
			expired = t.After(dayClose)
		}
		if expired {
			o.record.Status = "expired"
			o.record.TransactionDate = t.Format(time.RFC3339)
			changed = true
		}
	}
	return changed
}

func isBuyAction(action string) bool {
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "buy", "buy_to_open", "buy_to_close":
		return true
	default:
		return false
	}
}

func isSellAction(action string) bool {
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "sell", "sell_to_open", "sell_to_close":
		return true
	default:
		return false
	}
}

func isClosingOrder(legs []broker.OrderLeg) bool {
	if len(legs) == 0 {
		return false
	}
	for _, l := range legs {
		a := strings.ToLower(strings.TrimSpace(l.Action))
		if a != "buy_to_close" && a != "sell_to_close" {
			return false
		}
	}
	return true
}

func isDebitOrder(req broker.OrderRequest) bool {
	if strings.EqualFold(strings.TrimSpace(req.OrderType), "debit") {
		return true
	}
	return len(req.Legs) == 1 && isBuyAction(req.Legs[0].Action)
}

func legFillPrice(c broker.OptionContract, action string, isMarket bool, isMultiLeg bool, slippage float64) (float64, bool) {
	// Order execution must rely strictly on the live quote book (Bid/Ask),
	// never on stale Last trade prices when no quote is present.
	if c.Bid < 0 || c.Ask < 0 || c.Bid > c.Ask {
		return 0, false
	}
	if c.Bid <= 0 && c.Ask <= 0 {
		return 0, false
	}

	if isMarket {
		if isSellAction(action) {
			if c.Bid > 0 {
				return c.Bid, true
			}
			// Bid == 0 && Ask > 0: active quote with no buyers (e.g., worthless 0DTE wing).
			// In a multi-leg order, allow the worthless sell leg to settle at $0.00 so the
			// spread can close; a single-leg sell cannot fill with no bid on the book.
			if isMultiLeg && c.Ask > 0 {
				return 0, true
			}
			return 0, false
		}
		if c.Ask > 0 {
			return c.Ask, true
		}
		return 0, false
	}

	if slippage < 0 {
		slippage = 0
	} else if slippage > 1 {
		slippage = 1
	}

	// Limit order effective fill reference from the live quote book:
	// interpolate between mid (slippage=0) and natural bid/ask (slippage=1).
	if c.Bid > 0 && c.Ask > 0 {
		mid := (c.Bid + c.Ask) / 2.0
		if isSellAction(action) {
			return mid - slippage*(mid-c.Bid), true
		}
		return mid + slippage*(c.Ask-mid), true
	}
	if c.Bid == 0 && c.Ask > 0 {
		if isBuyAction(action) {
			// Active ask with $0.00 bid (e.g., winning OTM 0DTE short): mid is Ask / 2.0,
			// shifting toward Ask as slippage increases from 0 to 1.
			mid := c.Ask / 2.0
			return mid + slippage*(c.Ask-mid), true
		}
		// Sell leg with Bid == 0 has no buyers on the book: never credit Ask / 2.0.
		// In a multi-leg order, allow the worthless sell wing to settle at $0.00;
		// a single-leg sell cannot fill with no bid on the book.
		if isMultiLeg {
			return 0, true
		}
		return 0, false
	}
	return 0, false
}

func contractMidPrice(c broker.OptionContract) float64 {
	if c.Bid > 0 && c.Ask > 0 {
		return (c.Bid + c.Ask) / 2.0
	}
	if c.Last > 0 {
		return c.Last
	}
	if c.Bid > 0 {
		return c.Bid
	}
	return c.Ask
}

func optionIntrinsic(optionType string, strike, spot float64) float64 {
	if spot <= 0 {
		return 0
	}
	if optionType == "put" {
		if strike > spot {
			return strike - spot
		}
		return 0
	}
	if spot > strike {
		return spot - strike
	}
	return 0
}

func orderPackageQty(legs []broker.OrderLeg) int {
	if len(legs) == 0 {
		return 0
	}
	g := legs[0].Quantity
	for _, l := range legs[1:] {
		g = gcdInt(g, l.Quantity)
	}
	if g < 1 {
		return 1
	}
	return g
}

func gcdInt(a, b int) int {
	if a < 0 {
		a = -a
	}
	if b < 0 {
		b = -b
	}
	for b != 0 {
		a, b = b, a%b
	}
	return a
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func sessionCloseTime(d time.Time, loc *time.Location) time.Time {
	if _, closeT, ok := marketclock.SessionBounds(d); ok {
		return closeT
	}
	et := d.In(loc)
	return time.Date(et.Year(), et.Month(), et.Day(), 16, 0, 0, 0, loc)
}

func expirationCloseTime(exp string, loc *time.Location) (time.Time, error) {
	d, err := time.ParseInLocation("2006-01-02", exp, loc)
	if err != nil {
		return time.Time{}, err
	}
	return sessionCloseTime(d, loc), nil
}

func nyLocation() *time.Location {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		return time.FixedZone("EST", -5*3600)
	}
	return loc
}

func roundSimMoney(v float64) float64 {
	r := math.Round(v*1e6) / 1e6
	if r == 0 {
		return 0
	}
	return r
}

type legResolved struct {
	leg        broker.OrderLeg
	occ        OCCContract
	unitLegQty int
	fillPrice  float64
}

// clampVerticalSpreadCredit enforces no-arbitrage bounds on single-expiration vertical
// spreads and Iron Condors/Butterflies so wide individual leg quotes cannot produce fills
// worse than the theoretical maximum spread width.
func clampVerticalSpreadCredit(resolved []legResolved, rawCredit float64) float64 {
	if len(resolved) != 2 && len(resolved) != 4 {
		return rawCredit
	}
	baseUnd := resolved[0].occ.Underlying
	baseExp := resolved[0].occ.Expiration
	type vertPair struct {
		optType    string
		lowStrike  float64
		highStrike float64
		highIsBuy  bool
		width      float64
		credit     float64
	}
	byType := map[string][]legResolved{}
	for _, r := range resolved {
		if r.occ.Underlying != baseUnd || r.occ.Expiration != baseExp {
			return rawCredit
		}
		byType[r.occ.OptionType] = append(byType[r.occ.OptionType], r)
	}

	var pairs []vertPair
	for optType, group := range byType {
		if len(group) != 2 {
			return rawCredit
		}
		var buyLeg, sellLeg legResolved
		var hasBuy, hasSell bool
		for _, r := range group {
			if isBuyAction(r.leg.Action) {
				buyLeg = r
				hasBuy = true
			} else if isSellAction(r.leg.Action) {
				sellLeg = r
				hasSell = true
			}
		}
		if !hasBuy || !hasSell || buyLeg.unitLegQty != sellLeg.unitLegQty {
			return rawCredit
		}
		q := float64(buyLeg.unitLegQty)
		width := math.Abs(buyLeg.occ.Strike-sellLeg.occ.Strike) * q
		if width <= 0 {
			return rawCredit
		}
		pairCredit := (sellLeg.fillPrice - buyLeg.fillPrice) * q
		if pairCredit > width {
			pairCredit = width
		} else if pairCredit < -width {
			pairCredit = -width
		}
		lowK, highK := buyLeg.occ.Strike, sellLeg.occ.Strike
		highIsBuy := false
		if buyLeg.occ.Strike > sellLeg.occ.Strike {
			lowK, highK = sellLeg.occ.Strike, buyLeg.occ.Strike
			highIsBuy = true
		}
		pairs = append(pairs, vertPair{
			optType:    optType,
			lowStrike:  lowK,
			highStrike: highK,
			highIsBuy:  highIsBuy,
			width:      width,
			credit:     pairCredit,
		})
	}

	total := 0.0
	for _, p := range pairs {
		total += p.credit
	}

	// Non-overlapping Iron Condor / Iron Butterfly (1 put vertical + 1 call vertical,
	// putHighStrike <= callLowStrike, both verticals sharing the same open/close orientation):
	// at most one wing can ever finish ITM, so no-arbitrage bounds total credit/debit to max(putWidth, callWidth).
	if len(pairs) == 2 {
		var putP, callP vertPair
		var hasPut, hasCall bool
		for _, p := range pairs {
			if p.optType == "put" {
				putP, hasPut = p, true
			} else if p.optType == "call" {
				callP, hasCall = p, true
			}
		}
		if hasPut && hasCall && putP.highStrike <= callP.lowStrike && putP.highIsBuy == !callP.highIsBuy {
			maxW := math.Max(putP.width, callP.width)
			if total > maxW {
				total = maxW
			} else if total < -maxW {
				total = -maxW
			}
		}
	}

	return roundSimMoney(total)
}

// isOpeningCreditStructure reports whether an opening option order is economically a credit
// structure (all-sell short option/strangle/straddle, or single-expiration credit vertical /
// Iron Condor / Iron Butterfly) that must never fill at <= $0.00 net credit on a market order.
func isOpeningCreditStructure(resolved []legResolved) bool {
	if len(resolved) == 0 {
		return false
	}
	allSell := true
	allBuy := true
	for _, r := range resolved {
		if isSellAction(r.leg.Action) {
			allBuy = false
		} else if isBuyAction(r.leg.Action) {
			allSell = false
		} else {
			return false
		}
	}
	if allSell {
		return true
	}
	if allBuy {
		return false
	}
	if len(resolved) != 2 && len(resolved) != 4 {
		return false
	}
	baseUnd := resolved[0].occ.Underlying
	baseExp := resolved[0].occ.Expiration
	byType := make(map[string][]legResolved, 2)
	for _, r := range resolved {
		if r.occ.Underlying != baseUnd || r.occ.Expiration != baseExp {
			return false
		}
		byType[r.occ.OptionType] = append(byType[r.occ.OptionType], r)
	}
	for optType, group := range byType {
		if len(group) != 2 {
			return false
		}
		var buyLeg, sellLeg legResolved
		var hasBuy, hasSell bool
		for _, r := range group {
			if isBuyAction(r.leg.Action) {
				buyLeg = r
				hasBuy = true
			} else if isSellAction(r.leg.Action) {
				sellLeg = r
				hasSell = true
			}
		}
		if !hasBuy || !hasSell || buyLeg.unitLegQty != sellLeg.unitLegQty {
			return false
		}
		if optType == "put" {
			if sellLeg.occ.Strike <= buyLeg.occ.Strike {
				return false
			}
		} else {
			if sellLeg.occ.Strike >= buyLeg.occ.Strike {
				return false
			}
		}
	}
	return len(byType) > 0
}
