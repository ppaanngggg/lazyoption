package executor

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"sort"
	"strings"
	"time"

	"lazyoption/internal/broker"
	"lazyoption/internal/broker/tradier"
	"lazyoption/internal/settings"
	"lazyoption/internal/store"
)

var (
	// ErrSandboxOnly is returned when order execution is attempted outside Tradier sandbox mode.
	ErrSandboxOnly = errors.New("order execution is only allowed in Tradier sandbox mode")
	// ErrNoLegs is returned when a signal has no option legs to trade.
	ErrNoLegs = errors.New("signal has no option legs")
	// ErrNoBrokerOrderID is returned when attempting to cancel an order without a broker order ID.
	ErrNoBrokerOrderID = errors.New("order has no broker order id")
	// ErrBrokerRejected is returned when the brokerage rejects or fails an order request.
	ErrBrokerRejected = errors.New("broker rejected request")
)

// AutoExecuteInput holds the scan outcome context needed to auto-execute enabled strategies.
type AutoExecuteInput struct {
	RunID        int64
	Mode         string
	AccountID    string
	Strategies   []store.StrategyRecord
	Positions    []broker.Position
	OptionBP     float64
	HasAccountBP bool
}

// ExecuteOptions specifies parameters for manual single-signal execution.
type ExecuteOptions struct {
	Quantity  int
	OrderType string
	Duration  string
}

// Executor handles order construction, risk guardrails, auto-execution, and broker order synchronization.
type Executor struct {
	store          store.Store
	settings       *settings.Manager
	tradingFactory broker.TradingBrokerFactory
	nowFunc        func() time.Time
}

// New constructs an Executor backed by the given store and settings manager.
func New(st store.Store, cfg *settings.Manager) *Executor {
	return &Executor{
		store:          st,
		settings:       cfg,
		tradingFactory: selectTradingBroker,
		nowFunc:        time.Now,
	}
}

// SetClock overrides the clock used for active-order date checks (intended for replay/tests).
func (e *Executor) SetClock(fn func() time.Time) {
	if fn == nil {
		e.nowFunc = time.Now
		return
	}
	e.nowFunc = fn
}

func (e *Executor) now() time.Time {
	if e.nowFunc != nil {
		return e.nowFunc()
	}
	return time.Now()
}

func isSimulatedMode(mode string) bool {
	return mode == "sandbox" || mode == "replay"
}

// SetTradingBrokerFactory overrides how the executor resolves its trading broker.
func (e *Executor) SetTradingBrokerFactory(fn broker.TradingBrokerFactory) {
	if fn == nil {
		e.tradingFactory = selectTradingBroker
		return
	}
	e.tradingFactory = fn
}

// SetBrokerFactory overrides the trading broker factory from a composite BrokerFactory.
func (e *Executor) SetBrokerFactory(fn broker.BrokerFactory) {
	if fn == nil {
		e.tradingFactory = selectTradingBroker
		return
	}
	e.tradingFactory = func(creds broker.Credentials) (broker.TradingBroker, string, error) {
		return fn(creds)
	}
}

// ResolveTradingBroker resolves the configured TradingBroker and mode ("sandbox" or "production").
func (e *Executor) ResolveTradingBroker(creds broker.Credentials) (broker.TradingBroker, string, error) {
	if e.tradingFactory != nil {
		return e.tradingFactory(creds)
	}
	return selectTradingBroker(creds)
}

func selectTradingBroker(creds broker.Credentials) (broker.TradingBroker, string, error) {
	token := strings.TrimSpace(creds.Token)
	accountID := strings.TrimSpace(creds.AccountID)
	if token == "" || accountID == "" {
		return nil, "", broker.ErrNotConfigured
	}
	env := strings.ToLower(strings.TrimSpace(creds.Env))
	if env != "production" {
		env = "sandbox"
	}
	return tradier.NewClient(env, token), env, nil
}

// ExecuteAuto evaluates auto-execute strategies for a completed scan run and places orders on Sandbox.
func (e *Executor) ExecuteAuto(ctx context.Context, in AutoExecuteInput) (int, []string) {
	hasAuto := false
	for _, strat := range in.Strategies {
		if strat.Enabled && strat.AutoExecute {
			hasAuto = true
			break
		}
	}
	if !hasAuto {
		return 0, nil
	}

	if !isSimulatedMode(in.Mode) {
		return 0, []string{"auto-execution skipped: only allowed in Tradier sandbox mode"}
	}

	cfg := e.settings.Get()
	creds := cfg.BrokerCredentials()
	client, _, err := e.ResolveTradingBroker(creds)
	if err != nil {
		return 0, []string{fmt.Sprintf("auto-execution failed to resolve broker: %v", err)}
	}

	accountID := in.AccountID
	if accountID == "" {
		accountID = creds.AccountID
	}

	if _, err := syncOrdersWithBroker(ctx, e.store, client, accountID); err != nil {
		log.Printf("executor: pre-execution order sync failed (continuing): %v", err)
	}

	signals, err := e.store.ListSignals(store.SignalFilter{RunID: &in.RunID})
	if err != nil {
		return 0, []string{fmt.Sprintf("auto-execution failed to load signals: %v", err)}
	}

	heldContracts := make(map[string]struct{}, len(in.Positions))
	for _, pos := range in.Positions {
		sym := strings.TrimSpace(pos.Symbol)
		if sym != "" {
			heldContracts[sym] = struct{}{}
		}
	}

	signalsByStrategy := make(map[int64][]store.SignalRecord)
	for _, sig := range signals {
		if sig.StrategyID == nil {
			continue
		}
		signalsByStrategy[*sig.StrategyID] = append(signalsByStrategy[*sig.StrategyID], sig)
	}

	today := e.now().Format("2006-01-02")
	remainingBP := in.OptionBP
	totalPlaced := 0
	var warnings []string

	for _, strat := range in.Strategies {
		if !strat.Enabled || !strat.AutoExecute {
			continue
		}

		activeCount, err := e.store.CountActiveOrdersForStrategy(strat.ID, today)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("strategy %d (%s): count active orders: %v", strat.ID, strat.Name, err))
			continue
		}

		slots := strat.MaxOpenPositions - activeCount
		if slots <= 0 {
			continue
		}
		limit := strat.MaxOrdersPerRun
		if limit < 1 {
			limit = 1
		}
		if slots < limit {
			limit = slots
		}

		qty := strat.OrderQuantity
		if qty < 1 {
			qty = 1
		}

		placedForStrategy := 0
		for _, sig := range signalsByStrategy[strat.ID] {
			if placedForStrategy >= limit {
				break
			}
			if len(sig.Legs) == 0 {
				continue
			}

			requiredBP := sig.Collateral * float64(qty)
			if in.HasAccountBP && requiredBP > remainingBP {
				continue
			}

			sigKey := contractSignature(sig.Legs)
			dup, err := e.store.HasActiveOrderForContracts(strat.ID, sigKey, today)
			if err != nil {
				warnings = append(warnings, fmt.Sprintf("strategy %d (%s): dedupe check: %v", strat.ID, strat.Name, err))
				continue
			}
			if dup {
				continue
			}

			alreadyHeld := false
			for _, leg := range sig.Legs {
				if _, ok := heldContracts[strings.TrimSpace(leg.ContractSymbol)]; ok {
					alreadyHeld = true
					break
				}
			}
			if alreadyHeld {
				continue
			}

			req := buildOrderRequest(sig, qty, strat.OrderType, strat.OrderDuration, strat.ID)
			sigID := sig.ID
			runIDCopy := in.RunID
			stratID := strat.ID

			orderRec := store.TradeOrderRecord{
				StrategyID:    &stratID,
				StrategyName:  strat.Name,
				SignalID:      &sigID,
				RunID:         &runIDCopy,
				Mode:          in.Mode,
				Symbol:        sig.Symbol,
				Structure:     sig.Structure,
				Expiration:    sig.Expiration,
				Legs:          sig.Legs,
				ContractKey:   sigKey,
				Quantity:      qty,
				OrderType:     req.OrderType,
				Duration:      req.Duration,
				LimitPrice:    req.Price,
				Collateral:    requiredBP,
				MaxProfit:     sig.MaxProfit * float64(qty),
				MaxLoss:       sig.MaxLoss * float64(qty),
				TriggerSource: "auto",
			}

			resp, err := client.PlaceOrder(ctx, accountID, req)
			if err != nil {
				orderRec.Status = "rejected"
				orderRec.ErrorMsg = err.Error()
				if _, cErr := e.store.CreateTradeOrder(orderRec); cErr != nil {
					log.Printf("executor: failed to record rejected order: %v", cErr)
				}
				warnings = append(warnings, fmt.Sprintf("strategy %d (%s) order rejected: %v", strat.ID, strat.Name, err))
				continue
			}

			orderRec.BrokerOrderID = resp.ID
			orderRec.Status = "open"
			if _, cErr := e.store.CreateTradeOrder(orderRec); cErr != nil {
				log.Printf("executor: failed to record placed order: %v", cErr)
			}

			if in.HasAccountBP {
				remainingBP -= requiredBP
			}
			for _, leg := range sig.Legs {
				heldContracts[strings.TrimSpace(leg.ContractSymbol)] = struct{}{}
			}
			placedForStrategy++
			totalPlaced++
		}
	}

	return totalPlaced, warnings
}

// ExecuteSignal manually submits a single signal as an order on Tradier Sandbox.
func (e *Executor) ExecuteSignal(ctx context.Context, signalID int64, opts ExecuteOptions) (store.TradeOrderRecord, error) {
	if opts.Quantity < 1 {
		opts.Quantity = 1
	}
	if opts.OrderType == "" {
		opts.OrderType = "limit"
	}
	if opts.Duration == "" {
		opts.Duration = "day"
	}

	sig, err := e.store.GetSignalByID(signalID)
	if err != nil {
		return store.TradeOrderRecord{}, err
	}
	if sig == nil {
		return store.TradeOrderRecord{}, store.ErrNotFound
	}
	if len(sig.Legs) == 0 {
		return store.TradeOrderRecord{}, ErrNoLegs
	}

	cfg := e.settings.Get()
	creds := cfg.BrokerCredentials()
	client, mode, err := e.ResolveTradingBroker(creds)
	if err != nil {
		return store.TradeOrderRecord{}, err
	}
	if !isSimulatedMode(mode) {
		return store.TradeOrderRecord{}, ErrSandboxOnly
	}

	var stratID int64
	var stratName string
	if sig.StrategyID != nil {
		stratID = *sig.StrategyID
		if strat, sErr := e.store.GetStrategy(stratID); sErr == nil && strat != nil {
			stratName = strat.Name
		}
	}

	req := buildOrderRequest(*sig, opts.Quantity, opts.OrderType, opts.Duration, stratID)
	sigIDCopy := sig.ID
	runID := sig.RunID

	orderRec := store.TradeOrderRecord{
		StrategyID:    sig.StrategyID,
		StrategyName:  stratName,
		SignalID:      &sigIDCopy,
		RunID:         &runID,
		Mode:          mode,
		Symbol:        sig.Symbol,
		Structure:     sig.Structure,
		Expiration:    sig.Expiration,
		Legs:          sig.Legs,
		ContractKey:   contractSignature(sig.Legs),
		Quantity:      opts.Quantity,
		OrderType:     req.OrderType,
		Duration:      req.Duration,
		LimitPrice:    req.Price,
		Collateral:    sig.Collateral * float64(opts.Quantity),
		MaxProfit:     sig.MaxProfit * float64(opts.Quantity),
		MaxLoss:       sig.MaxLoss * float64(opts.Quantity),
		TriggerSource: "manual",
	}

	resp, placeErr := client.PlaceOrder(ctx, creds.AccountID, req)
	if placeErr != nil {
		orderRec.Status = "rejected"
		orderRec.ErrorMsg = placeErr.Error()
		_, _ = e.store.CreateTradeOrder(orderRec)
		return store.TradeOrderRecord{}, fmt.Errorf("%w: %v", ErrBrokerRejected, placeErr)
	}

	orderRec.BrokerOrderID = resp.ID
	orderRec.Status = "open"
	return e.store.CreateTradeOrder(orderRec)
}

// SyncOrders fetches latest order statuses from the trading broker, updates local records, and returns all orders.
func (e *Executor) SyncOrders(ctx context.Context) ([]store.TradeOrderRecord, error) {
	creds := e.settings.Get().BrokerCredentials()
	client, _, err := e.ResolveTradingBroker(creds)
	if err != nil {
		return nil, err
	}

	if _, err := syncOrdersWithBroker(ctx, e.store, client, creds.AccountID); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBrokerRejected, err)
	}
	return e.store.ListTradeOrders(store.TradeOrderFilter{})
}

// CancelOrder cancels an open/pending order on the trading broker and marks it canceled in the store.
func (e *Executor) CancelOrder(ctx context.Context, orderID int64) (*store.TradeOrderRecord, error) {
	ord, err := e.store.GetTradeOrder(orderID)
	if err != nil {
		return nil, err
	}
	if ord == nil {
		return nil, store.ErrNotFound
	}
	if ord.BrokerOrderID == "" {
		return nil, ErrNoBrokerOrderID
	}

	creds := e.settings.Get().BrokerCredentials()
	client, _, err := e.ResolveTradingBroker(creds)
	if err != nil {
		return nil, err
	}

	if err := client.CancelOrder(ctx, creds.AccountID, ord.BrokerOrderID); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBrokerRejected, err)
	}
	if err := e.store.UpdateTradeOrderStatus(ord.ID, "canceled", ord.AvgFillPrice, ""); err != nil {
		return nil, err
	}
	return e.store.GetTradeOrder(ord.ID)
}

func buildOrderRequest(sig store.SignalRecord, qty int, orderType, duration string, strategyID int64) broker.OrderRequest {
	if qty < 1 {
		qty = 1
	}
	if !strings.EqualFold(orderType, "market") {
		orderType = "limit"
	} else {
		orderType = "market"
	}
	if !strings.EqualFold(duration, "gtc") {
		duration = "day"
	} else {
		duration = "gtc"
	}

	legs := make([]broker.OrderLeg, 0, len(sig.Legs))
	for _, l := range sig.Legs {
		legQty := l.Quantity
		if legQty < 1 {
			legQty = 1
		}
		legs = append(legs, broker.OrderLeg{
			Action:       strings.ToLower(strings.TrimSpace(l.Action)),
			OptionSymbol: l.ContractSymbol,
			Quantity:     legQty * qty,
		})
	}

	class := "option"
	brokerOrderType := orderType
	if len(legs) > 1 {
		class = "multileg"
		if orderType == "limit" {
			brokerOrderType = "credit"
		}
	}

	price := math.Round(sig.NetCredit*100) / 100
	if brokerOrderType != "market" && price < 0.01 {
		price = 0.01
	}

	tag := "lazyoption-manual"
	if strategyID > 0 {
		tag = fmt.Sprintf("lazyoption-s%d", strategyID)
	}

	return broker.OrderRequest{
		Symbol:    strings.ToUpper(strings.TrimSpace(sig.Symbol)),
		Class:     class,
		OrderType: brokerOrderType,
		Duration:  duration,
		Price:     price,
		Tag:       tag,
		Legs:      legs,
	}
}

func contractSignature(legs []store.SignalLegRecord) string {
	parts := make([]string, 0, len(legs))
	for _, l := range legs {
		parts = append(parts, fmt.Sprintf("%s:%s", strings.ToLower(strings.TrimSpace(l.Action)), strings.TrimSpace(l.ContractSymbol)))
	}
	sort.Strings(parts)
	return strings.Join(parts, "|")
}

func syncOrdersWithBroker(ctx context.Context, st store.Store, client broker.TradingBroker, accountID string) (int, error) {
	brokerOrders, err := client.GetOrders(ctx, accountID)
	if err != nil {
		return 0, err
	}
	byBrokerID := make(map[string]broker.BrokerOrder, len(brokerOrders))
	for _, bo := range brokerOrders {
		if bo.ID != "" {
			byBrokerID[bo.ID] = bo
		}
	}

	localOrders, err := st.ListTradeOrders(store.TradeOrderFilter{Limit: 500})
	if err != nil {
		return 0, err
	}

	updated := 0
	for _, lo := range localOrders {
		if lo.BrokerOrderID == "" {
			continue
		}
		bo, ok := byBrokerID[lo.BrokerOrderID]
		if !ok {
			continue
		}
		newStatus := strings.ToLower(strings.TrimSpace(bo.Status))
		if newStatus == "" {
			newStatus = lo.Status
		}
		avgFill := bo.AvgFillPrice
		if avgFill == 0 {
			avgFill = lo.AvgFillPrice
		}
		errMsg := lo.ErrorMsg
		if strings.TrimSpace(bo.Reason) != "" {
			errMsg = strings.TrimSpace(bo.Reason)
		}
		if newStatus != lo.Status || avgFill != lo.AvgFillPrice || errMsg != lo.ErrorMsg {
			if err := st.UpdateTradeOrderStatus(lo.ID, newStatus, avgFill, errMsg); err != nil {
				return updated, err
			}
			updated++
		}
	}
	return updated, nil
}
