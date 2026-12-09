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
	"lazyoption/internal/broker/alpaca"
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

// AccountContext holds resolved brokerage credentials and account state for a strategy or account group.
type AccountContext struct {
	BrokerAccountID   *int64
	BrokerAccountName string
	AccountID         string
	Mode              string
	Credentials       broker.Credentials
	Positions         []broker.Position
	OptionBP          float64
	HasAccountBP      bool
}

// AutoExecuteInput holds the scan outcome context needed to auto-execute enabled strategies.
type AutoExecuteInput struct {
	RunID            int64
	Mode             string
	AccountID        string
	Strategies       []store.StrategyRecord
	Positions        []broker.Position
	OptionBP         float64
	HasAccountBP     bool
	StrategyAccounts map[int64]AccountContext
}

// ExecuteOptions specifies parameters for manual single-signal execution.
type ExecuteOptions struct {
	Quantity        int
	OrderType       string
	Duration        string
	BrokerAccountID *int64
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
	switch strings.ToLower(strings.TrimSpace(creds.Provider)) {
	case "alpaca":
		return alpaca.NewClient(env, accountID, token), env, nil
	case "", "tradier":
		return tradier.NewClient(env, token), env, nil
	default:
		return nil, "", fmt.Errorf("unsupported broker provider %q", creds.Provider)
	}
}

func resolveAccountCredentials(st store.Store, cfg settings.Config, brokerAccountID *int64) (*store.BrokerAccountRecord, broker.Credentials, error) {
	var (
		acc *store.BrokerAccountRecord
		err error
	)
	if brokerAccountID != nil {
		acc, err = st.GetBrokerAccount(*brokerAccountID)
		if err != nil {
			return nil, broker.Credentials{}, fmt.Errorf("get broker account %d: %w", *brokerAccountID, err)
		}
		if acc == nil {
			return nil, broker.Credentials{}, fmt.Errorf("broker account %d: %w", *brokerAccountID, store.ErrNotFound)
		}
	} else {
		acc, err = st.GetDefaultBrokerAccount()
		if err != nil {
			return nil, broker.Credentials{}, fmt.Errorf("get default broker account: %w", err)
		}
	}
	if acc != nil {
		return acc, broker.Credentials{
			Provider:  acc.Provider,
			Env:       acc.Env,
			AccountID: acc.AccountID,
			Token:     acc.Token,
		}, nil
	}
	return nil, cfg.BrokerCredentials(), nil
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

	signals, err := e.store.ListSignals(store.SignalFilter{RunID: &in.RunID})
	if err != nil {
		return 0, []string{fmt.Sprintf("auto-execution failed to load signals: %v", err)}
	}

	signalsByStrategy := make(map[int64][]store.SignalRecord)
	for _, sig := range signals {
		if sig.StrategyID == nil {
			continue
		}
		signalsByStrategy[*sig.StrategyID] = append(signalsByStrategy[*sig.StrategyID], sig)
	}

	cfg := e.settings.Get()
	today := e.now().Format("2006-01-02")
	totalPlaced := 0
	var warnings []string

	type accountRuntime struct {
		acct          AccountContext
		client        broker.TradingBroker
		remainingBP   float64
		heldContracts map[string]struct{}
		skipped       bool
	}
	runtimes := make(map[int64]*accountRuntime)

	getRuntime := func(strat store.StrategyRecord) (*accountRuntime, bool) {
		var key int64
		acct, hasCtx := in.StrategyAccounts[strat.ID]
		if !hasCtx {
			acc, creds, err := resolveAccountCredentials(e.store, cfg, strat.BrokerAccountID)
			if err != nil {
				warnings = append(warnings, fmt.Sprintf("strategy %d (%s): resolve account: %v", strat.ID, strat.Name, err))
				return nil, false
			}
			var accIDPtr *int64
			var accName string
			if acc != nil {
				idCopy := acc.ID
				accIDPtr = &idCopy
				accName = acc.Name
				key = acc.ID
			}
			accountID := in.AccountID
			if accountID == "" {
				accountID = creds.AccountID
			}
			acct = AccountContext{
				BrokerAccountID:   accIDPtr,
				BrokerAccountName: accName,
				AccountID:         accountID,
				Mode:              in.Mode,
				Credentials:       creds,
				Positions:         in.Positions,
				OptionBP:          in.OptionBP,
				HasAccountBP:      in.HasAccountBP,
			}
		} else if acct.BrokerAccountID != nil {
			key = *acct.BrokerAccountID
		}

		if rt, ok := runtimes[key]; ok {
			return rt, !rt.skipped
		}

		if !isSimulatedMode(acct.Mode) {
			warnings = append(warnings, fmt.Sprintf("auto-execution skipped for account %s: only allowed in Tradier sandbox mode", acct.AccountID))
			rt := &accountRuntime{acct: acct, skipped: true}
			runtimes[key] = rt
			return nil, false
		}

		client, _, err := e.ResolveTradingBroker(acct.Credentials)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("auto-execution failed to resolve broker: %v", err))
			rt := &accountRuntime{acct: acct, skipped: true}
			runtimes[key] = rt
			return nil, false
		}

		accountID := acct.AccountID
		if accountID == "" {
			accountID = acct.Credentials.AccountID
		}
		acct.AccountID = accountID

		if _, err := syncOrdersWithBroker(ctx, e.store, client, accountID, acct.BrokerAccountID, e.now().UTC().Format(time.RFC3339)); err != nil {
			log.Printf("executor: pre-execution order sync failed (continuing): %v", err)
		}

		held := make(map[string]struct{}, len(acct.Positions))
		for _, pos := range acct.Positions {
			sym := strings.TrimSpace(pos.Symbol)
			if sym != "" {
				held[sym] = struct{}{}
			}
		}

		rt := &accountRuntime{
			acct:          acct,
			client:        client,
			remainingBP:   acct.OptionBP,
			heldContracts: held,
		}
		runtimes[key] = rt
		return rt, true
	}

	for _, strat := range in.Strategies {
		if !strat.Enabled || !strat.AutoExecute {
			continue
		}

		rt, ok := getRuntime(strat)
		if !ok {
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
			if rt.acct.HasAccountBP && requiredBP > rt.remainingBP {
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
				if _, ok := rt.heldContracts[strings.TrimSpace(leg.ContractSymbol)]; ok {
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
				StrategyID:        &stratID,
				StrategyName:      strat.Name,
				BrokerAccountID:   rt.acct.BrokerAccountID,
				BrokerAccountName: rt.acct.BrokerAccountName,
				SignalID:          &sigID,
				RunID:             &runIDCopy,
				Mode:              rt.acct.Mode,
				Symbol:            sig.Symbol,
				Structure:         sig.Structure,
				Expiration:        sig.Expiration,
				Legs:              sig.Legs,
				ContractKey:       sigKey,
				Quantity:          qty,
				OrderType:         req.OrderType,
				Duration:          req.Duration,
				LimitPrice:        req.Price,
				Collateral:        requiredBP,
				MaxProfit:         sig.MaxProfit * float64(qty),
				MaxLoss:           sig.MaxLoss * float64(qty),
				TriggerSource:     "auto",
			}

			resp, err := rt.client.PlaceOrder(ctx, rt.acct.AccountID, req)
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

			if rt.acct.HasAccountBP {
				rt.remainingBP -= requiredBP
			}
			for _, leg := range sig.Legs {
				rt.heldContracts[strings.TrimSpace(leg.ContractSymbol)] = struct{}{}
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

	var stratID int64
	var stratName string
	targetBrokerAccountID := opts.BrokerAccountID
	if sig.StrategyID != nil {
		stratID = *sig.StrategyID
		if strat, sErr := e.store.GetStrategy(stratID); sErr == nil && strat != nil {
			stratName = strat.Name
			if targetBrokerAccountID == nil {
				targetBrokerAccountID = strat.BrokerAccountID
			}
		}
	}

	cfg := e.settings.Get()
	acc, creds, err := resolveAccountCredentials(e.store, cfg, targetBrokerAccountID)
	if err != nil {
		return store.TradeOrderRecord{}, err
	}
	client, mode, err := e.ResolveTradingBroker(creds)
	if err != nil {
		return store.TradeOrderRecord{}, err
	}
	if !isSimulatedMode(mode) {
		return store.TradeOrderRecord{}, ErrSandboxOnly
	}

	var accIDPtr *int64
	var accName string
	if acc != nil {
		idCopy := acc.ID
		accIDPtr = &idCopy
		accName = acc.Name
	}

	req := buildOrderRequest(*sig, opts.Quantity, opts.OrderType, opts.Duration, stratID)
	sigIDCopy := sig.ID
	runID := sig.RunID

	orderRec := store.TradeOrderRecord{
		StrategyID:        sig.StrategyID,
		StrategyName:      stratName,
		BrokerAccountID:   accIDPtr,
		BrokerAccountName: accName,
		SignalID:          &sigIDCopy,
		RunID:             &runID,
		Mode:              mode,
		Symbol:            sig.Symbol,
		Structure:         sig.Structure,
		Expiration:        sig.Expiration,
		Legs:              sig.Legs,
		ContractKey:       contractSignature(sig.Legs),
		Quantity:          opts.Quantity,
		OrderType:         req.OrderType,
		Duration:          req.Duration,
		LimitPrice:        req.Price,
		Collateral:        sig.Collateral * float64(opts.Quantity),
		MaxProfit:         sig.MaxProfit * float64(opts.Quantity),
		MaxLoss:           sig.MaxLoss * float64(opts.Quantity),
		TriggerSource:     "manual",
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
	accounts, err := e.store.ListBrokerAccounts()
	if err != nil {
		return nil, err
	}

	if len(accounts) == 0 {
		creds := e.settings.Get().BrokerCredentials()
		client, _, err := e.ResolveTradingBroker(creds)
		if err != nil {
			return nil, err
		}
		if _, err := syncOrdersWithBroker(ctx, e.store, client, creds.AccountID, nil, e.now().UTC().Format(time.RFC3339)); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrBrokerRejected, err)
		}
		return e.store.ListTradeOrders(store.TradeOrderFilter{})
	}

	var lastErr error
	syncedAny := false
	for _, acc := range accounts {
		creds := broker.Credentials{
			Provider:  acc.Provider,
			Env:       acc.Env,
			AccountID: acc.AccountID,
			Token:     acc.Token,
		}
		client, _, err := e.ResolveTradingBroker(creds)
		if err != nil {
			lastErr = err
			continue
		}
		accID := acc.ID
		if _, err := syncOrdersWithBroker(ctx, e.store, client, acc.AccountID, &accID, e.now().UTC().Format(time.RFC3339)); err != nil {
			lastErr = fmt.Errorf("%w: %v", ErrBrokerRejected, err)
			continue
		}
		syncedAny = true
	}
	if !syncedAny && lastErr != nil {
		return nil, lastErr
	}
	return e.store.ListTradeOrders(store.TradeOrderFilter{})
}

// AccountPortfolio holds live brokerage balances and positions for a configured broker account.
type AccountPortfolio struct {
	BrokerAccountID int64             `json:"broker_account_id"`
	Name            string            `json:"name"`
	Provider        string            `json:"provider"`
	Env             string            `json:"env"`
	AccountID       string            `json:"account_id"`
	Balance         broker.Balance    `json:"balance"`
	Positions       []broker.Position `json:"positions"`
	FetchedAt       string            `json:"fetched_at"`
}

// GetAccountPortfolio fetches live balances and positions for a single broker account.
func (e *Executor) GetAccountPortfolio(ctx context.Context, brokerAccountID int64) (AccountPortfolio, error) {
	acc, err := e.store.GetBrokerAccount(brokerAccountID)
	if err != nil {
		return AccountPortfolio{}, err
	}
	if acc == nil {
		return AccountPortfolio{}, store.ErrNotFound
	}

	creds := broker.Credentials{
		Provider:  acc.Provider,
		Env:       acc.Env,
		AccountID: acc.AccountID,
		Token:     acc.Token,
	}
	client, _, err := e.ResolveTradingBroker(creds)
	if err != nil {
		return AccountPortfolio{}, err
	}

	bal, err := client.GetBalances(ctx, acc.AccountID)
	if err != nil {
		return AccountPortfolio{}, fmt.Errorf("%w: %v", ErrBrokerRejected, err)
	}
	pos, err := client.GetPositions(ctx, acc.AccountID)
	if err != nil {
		return AccountPortfolio{}, fmt.Errorf("%w: %v", ErrBrokerRejected, err)
	}
	if pos == nil {
		pos = []broker.Position{}
	}

	return AccountPortfolio{
		BrokerAccountID: acc.ID,
		Name:            acc.Name,
		Provider:        acc.Provider,
		Env:             acc.Env,
		AccountID:       acc.AccountID,
		Balance:         bal,
		Positions:       pos,
		FetchedAt:       e.now().UTC().Format(time.RFC3339),
	}, nil
}

// SyncAccountOrders fetches latest order statuses for a single broker account, updates local records, and returns that account's orders.
func (e *Executor) SyncAccountOrders(ctx context.Context, brokerAccountID int64) ([]store.TradeOrderRecord, error) {
	acc, err := e.store.GetBrokerAccount(brokerAccountID)
	if err != nil {
		return nil, err
	}
	if acc == nil {
		return nil, store.ErrNotFound
	}

	creds := broker.Credentials{
		Provider:  acc.Provider,
		Env:       acc.Env,
		AccountID: acc.AccountID,
		Token:     acc.Token,
	}
	client, _, err := e.ResolveTradingBroker(creds)
	if err != nil {
		return nil, err
	}
	if _, err := syncOrdersWithBroker(ctx, e.store, client, acc.AccountID, &acc.ID, e.now().UTC().Format(time.RFC3339)); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBrokerRejected, err)
	}
	return e.store.ListTradeOrders(store.TradeOrderFilter{BrokerAccountID: &acc.ID})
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

	_, creds, err := resolveAccountCredentials(e.store, e.settings.Get(), ord.BrokerAccountID)
	if err != nil {
		return nil, err
	}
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

func syncOrdersWithBroker(ctx context.Context, st store.Store, client broker.TradingBroker, accountID string, brokerAccountID *int64, nowTS string) (int, error) {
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
		if brokerAccountID != nil && lo.BrokerAccountID != nil && *lo.BrokerAccountID != *brokerAccountID {
			continue
		}
		bo, ok := byBrokerID[lo.BrokerOrderID]
		if !ok {
			if strings.EqualFold(lo.Status, "filled") {
				if err := syncTradeGroupOnFill(st, lo, lo.Status, lo.Status, lo.AvgFillPrice, nowTS); err != nil {
					return updated, err
				}
			}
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
		prevStatus := lo.Status
		if newStatus != lo.Status || avgFill != lo.AvgFillPrice || errMsg != lo.ErrorMsg {
			if err := st.UpdateTradeOrderStatus(lo.ID, newStatus, avgFill, errMsg); err != nil {
				return updated, err
			}
			updated++
		}
		if err := syncTradeGroupOnFill(st, lo, prevStatus, newStatus, avgFill, nowTS); err != nil {
			return updated, err
		}
	}
	return updated, nil
}
