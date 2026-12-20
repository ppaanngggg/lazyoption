package executor

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"lazyoption/internal/broker"
	"lazyoption/internal/engine"
	"lazyoption/internal/rates"
	"lazyoption/internal/settings"
	"lazyoption/internal/store"
)

var (
	// ErrNoLegs is returned when a signal has no option legs to trade.
	ErrNoLegs = errors.New("signal has no option legs")
	// ErrNoBrokerOrderID is returned when attempting to cancel an order without a broker order ID.
	ErrNoBrokerOrderID = errors.New("order has no broker order id")
	// ErrNoBrokerAccount is returned when order execution is attempted without an explicitly assigned broker account.
	ErrNoBrokerAccount = errors.New("no broker account assigned to strategy; assign a broker account before executing")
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

// AutoExecuteInput holds the scan outcome context needed to auto-execute enabled account strategies (live) or strategies (replay).
type AutoExecuteInput struct {
	RunID            int64
	BrokerAccountID  *int64
	Mode             string
	AccountID        string
	Strategies       []store.StrategyRecord
	Positions        []broker.Position
	OptionBP         float64
	HasAccountBP     bool
	AccountEquity    float64
	PortfolioRisk    engine.PortfolioRiskSpec
	StrategyAccounts map[int64]AccountContext
}

// ReplayEnv injects deterministic, self-contained dependencies for offline backtest execution
// with zero access to live broker_accounts or live settings.Manager.
type ReplayEnv struct {
	Clock                 func() time.Time
	RiskFreeRate          float64
	CommissionPerContract float64
	MarketData            broker.MarketDataProvider
	TradingBroker         broker.TradingBroker
}

// IndexCloseLookupFunc fetches the official daily closing spot for a PM-settled index symbol
// (already scaled to the option underlying, e.g. SP500 * 0.1 for XSP) on expDate (YYYY-MM-DD).
type IndexCloseLookupFunc func(ctx context.Context, symbol, expDate string) (float64, bool, error)

// Executor handles order construction, risk guardrails, auto-execution, and broker order synchronization.
type Executor struct {
	store                 store.ExecutionStore
	liveStore             store.Store       // nil in replay mode
	settings              *settings.Manager // nil in replay mode
	rates                 *rates.Manager    // nil in replay mode
	isReplay              bool
	replayRate            float64
	tradingFactory        broker.TradingBrokerFactory
	marketDataFactory     broker.MarketDataFactory
	indexCloseLookup      IndexCloseLookupFunc
	marketHoursOnly       bool
	commissionPerContract float64
	nowFunc               func() time.Time
	acctLocksMu           sync.Mutex
	acctLocks             map[int64]*sync.Mutex
	peakProfitMu          sync.Mutex
	peakProfit            map[int64]float64
	lastOrderSyncMu       sync.Mutex
	lastOrderSync         map[int64]time.Time
	indexCloseMu          sync.Mutex
	indexCloseLastAttempt map[string]time.Time
	indexCloseCache       map[string]float64
	superviseSyncTTL      time.Duration
	preemptSyncRetries    int
	preemptSyncInterval   time.Duration
}

// New constructs an Executor backed by the given live store and settings manager.
func New(st store.Store, cfg *settings.Manager) *Executor {
	rm, _ := rates.NewManager(st)
	return &Executor{
		store:                 st,
		liveStore:             st,
		settings:              cfg,
		rates:                 rm,
		marketHoursOnly:       true,
		nowFunc:               time.Now,
		acctLocks:             make(map[int64]*sync.Mutex),
		peakProfit:            make(map[int64]float64),
		lastOrderSync:         make(map[int64]time.Time),
		indexCloseLastAttempt: make(map[string]time.Time),
		indexCloseCache:       make(map[string]float64),
		superviseSyncTTL:      3 * time.Second,
		preemptSyncRetries:    3,
		preemptSyncInterval:   time.Second,
	}
}

// SetIndexCloseLookup configures an optional lookup for official PM-settled index daily closing spots.
func (e *Executor) SetIndexCloseLookup(fn IndexCloseLookupFunc) {
	e.indexCloseLookup = fn
}

// SetRatesManager overrides the shared US Treasury rates manager used in live mode.
func (e *Executor) SetRatesManager(rm *rates.Manager) {
	e.rates = rm
}

// NewReplay constructs a self-contained Executor for offline backtest replay with zero live DB or settings access.
func NewReplay(st store.ExecutionStore, env ReplayEnv) *Executor {
	clock := env.Clock
	if clock == nil {
		clock = time.Now
	}
	rate := env.RiskFreeRate
	if rate <= 0 {
		rate = engine.DefaultRiskFreeRate
	}
	return &Executor{
		store:                 st,
		isReplay:              true,
		replayRate:            rate,
		marketHoursOnly:       false,
		commissionPerContract: env.CommissionPerContract,
		nowFunc:               clock,
		tradingFactory: func(broker.Credentials) (broker.TradingBroker, string, error) {
			return env.TradingBroker, "replay", nil
		},
		marketDataFactory: func(broker.Credentials) (broker.MarketDataProvider, error) {
			return env.MarketData, nil
		},
		acctLocks:  make(map[int64]*sync.Mutex),
		peakProfit: make(map[int64]float64),
	}
}

func (e *Executor) riskFreeRateForDTE(dte int) float64 {
	if e.isReplay || e.settings == nil {
		if e.replayRate > 0 {
			return e.replayRate
		}
		return engine.DefaultRiskFreeRate
	}
	cfg := e.settings.Get()
	if strings.EqualFold(strings.TrimSpace(cfg.RiskFreeRateMode), "auto") && e.rates != nil {
		return e.rates.RiskFreeRateForDTE(float64(dte), cfg.RiskFreeRateManual)
	}
	return cfg.RiskFreeRateManual
}

func (e *Executor) resolveMarketDataCredentials(fallback broker.Credentials) broker.Credentials {
	if e.isReplay || e.settings == nil || e.liveStore == nil {
		return fallback
	}
	cfg := e.settings.Get()
	if cfg.MarketDataAccountID != nil {
		if acc, err := e.liveStore.GetBrokerAccount(*cfg.MarketDataAccountID); err == nil && acc != nil {
			return broker.Credentials{
				Provider:  acc.Provider,
				Env:       acc.Env,
				AccountID: acc.AccountID,
				Token:     acc.Token,
			}
		}
	}
	return fallback
}

func (e *Executor) resolveAccount(brokerAccountID *int64) (*store.BrokerAccountRecord, broker.Credentials, error) {
	if e.isReplay || e.liveStore == nil {
		return nil, broker.Credentials{}, nil
	}
	var cfg settings.Config
	if e.settings != nil {
		cfg = e.settings.Get()
	}
	return resolveAccountCredentials(e.liveStore, cfg, brokerAccountID)
}

func (e *Executor) lockAccount(brokerAccountID *int64) func() {
	var key int64
	if brokerAccountID != nil {
		key = *brokerAccountID
	}
	e.acctLocksMu.Lock()
	if e.acctLocks == nil {
		e.acctLocks = make(map[int64]*sync.Mutex)
	}
	mu, ok := e.acctLocks[key]
	if !ok {
		mu = &sync.Mutex{}
		e.acctLocks[key] = mu
	}
	e.acctLocksMu.Unlock()

	mu.Lock()
	return mu.Unlock
}

// SetMarketHoursOnly configures whether automated order supervision is restricted to US regular market hours (09:30-16:00 ET).
func (e *Executor) SetMarketHoursOnly(enabled bool) {
	e.marketHoursOnly = enabled
}

// SetCommissionPerContract sets the per-contract commission (in USD) deducted from TradeGroup.RealizedPL
// on opening and closing fills so TradeGroup analytics stay net-of-commission.
func (e *Executor) SetCommissionPerContract(fee float64) {
	if fee < 0 {
		fee = 0
	}
	e.commissionPerContract = fee
}

// SetMarketDataFactory overrides how the executor resolves its market data provider.
func (e *Executor) SetMarketDataFactory(fn broker.MarketDataFactory) {
	e.marketDataFactory = fn
}

// ResolveMarketData resolves the configured MarketDataProvider from brokerage credentials.
func (e *Executor) ResolveMarketData(creds broker.Credentials) (broker.MarketDataProvider, error) {
	if e.marketDataFactory != nil {
		return e.marketDataFactory(creds)
	}
	return nil, broker.ErrNotConfigured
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

var clientTagSeq atomic.Uint64

func nextClientTag(now time.Time) string {
	seq := clientTagSeq.Add(1)
	return fmt.Sprintf("lo-%d-%d", now.UnixMilli(), seq)
}

// SetTradingBrokerFactory overrides how the executor resolves its trading broker.
func (e *Executor) SetTradingBrokerFactory(fn broker.TradingBrokerFactory) {
	e.tradingFactory = fn
}

// SetBrokerFactory overrides the trading and market data factories from a composite BrokerFactory.
func (e *Executor) SetBrokerFactory(fn broker.BrokerFactory) {
	if fn == nil {
		e.tradingFactory = nil
		e.marketDataFactory = nil
		return
	}
	e.tradingFactory = func(creds broker.Credentials) (broker.TradingBroker, string, error) {
		return fn(creds)
	}
	e.marketDataFactory = func(creds broker.Credentials) (broker.MarketDataProvider, error) {
		b, _, err := fn(creds)
		return b, err
	}
}

// ResolveTradingBroker resolves the configured TradingBroker and mode ("sandbox" or "production").
func (e *Executor) ResolveTradingBroker(creds broker.Credentials) (broker.TradingBroker, string, error) {
	if e.tradingFactory != nil {
		return e.tradingFactory(creds)
	}
	return nil, "", broker.ErrNotConfigured
}

func resolveAccountCredentials(st store.Store, cfg settings.Config, brokerAccountID *int64) (*store.BrokerAccountRecord, broker.Credentials, error) {
	if brokerAccountID == nil {
		return nil, broker.Credentials{}, nil
	}
	acc, err := st.GetBrokerAccount(*brokerAccountID)
	if err != nil {
		return nil, broker.Credentials{}, fmt.Errorf("get broker account %d: %w", *brokerAccountID, err)
	}
	if acc == nil {
		return nil, broker.Credentials{}, fmt.Errorf("broker account %d: %w", *brokerAccountID, store.ErrNotFound)
	}
	return acc, broker.Credentials{
		Provider:  acc.Provider,
		Env:       acc.Env,
		AccountID: acc.AccountID,
		Token:     acc.Token,
	}, nil
}

// ExecuteAuto evaluates strategies for a completed scan run and places orders via the configured broker.
// In live mode, callers invoke ExecuteAuto per enabled "auto" account-strategy binding (passing BrokerAccountID + StrategyAccounts);
// in replay mode, all strategies in Strategies execute against the isolated sim.Broker.
func (e *Executor) ExecuteAuto(ctx context.Context, in AutoExecuteInput) (int, []string) {
	if len(in.Strategies) == 0 {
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

	today := e.now().In(nyLocation()).Format("2006-01-02")
	totalPlaced := 0
	var warnings []string

	type accountRuntime struct {
		acct          AccountContext
		client        broker.TradingBroker
		remainingBP   float64
		contractSides map[string]int
		skipped       bool
	}
	runtimes := make(map[int64]*accountRuntime)

	getRuntime := func(strat store.StrategyRecord, targetAccID *int64) (*accountRuntime, bool) {
		var key int64
		acct, hasCtx := in.StrategyAccounts[strat.ID]
		if !hasCtx {
			acc, creds, err := e.resolveAccount(targetAccID)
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

		if _, err := e.syncOrdersWithBroker(ctx, client, accountID, acct.BrokerAccountID, e.now().UTC().Format(time.RFC3339)); err != nil {
			log.Printf("executor: pre-execution order sync failed (continuing): %v", err)
		}

		sides := make(map[string]int, len(acct.Positions))
		for _, pos := range acct.Positions {
			if pos.Quantity == 0 {
				continue
			}
			contract := normalizeOCCContract(pos.Symbol)
			if contract == "" {
				continue
			}
			if pos.Quantity > 0 {
				sides[contract] = 1
			} else {
				sides[contract] = -1
			}
		}
		if workingOrders, oErr := e.store.ListTradeOrders(store.TradeOrderFilter{
			BrokerAccountID: acct.BrokerAccountID,
			Status:          "active",
			Limit:           500,
		}); oErr == nil {
			for _, wo := range workingOrders {
				if strings.EqualFold(wo.OrderIntent, "close") {
					continue
				}
				for _, leg := range wo.Legs {
					contract := normalizeOCCContract(leg.ContractSymbol)
					side := legOpenSide(leg.Action)
					if contract != "" && side != 0 {
						if _, exists := sides[contract]; !exists {
							sides[contract] = side
						}
					}
				}
			}
		}

		rt := &accountRuntime{
			acct:          acct,
			client:        client,
			remainingBP:   acct.OptionBP,
			contractSides: sides,
		}
		runtimes[key] = rt
		return rt, true
	}

	for _, strat := range in.Strategies {
		targetAccID := in.BrokerAccountID
		if acctCtx, ok := in.StrategyAccounts[strat.ID]; ok && acctCtx.BrokerAccountID != nil {
			targetAccID = acctCtx.BrokerAccountID
		}
		if !e.isReplay && targetAccID == nil {
			warnings = append(warnings, fmt.Sprintf("strategy %d (%s): skipped auto-execution (no broker_account_id assigned)", strat.ID, strat.Name))
			continue
		}

		func() {
			unlock := e.lockAccount(targetAccID)
			defer unlock()

			rt, ok := getRuntime(strat, targetAccID)
			if !ok {
				return
			}

			// 1) Single-strategy max_open_positions check (scoped to account+strategy in live, strategy in replay).
			if strat.Spec.MaxOpenPositions > 0 {
				var activeCount int
				var err error
				if rt.acct.BrokerAccountID != nil {
					activeCount, err = e.store.CountActiveOrdersForAccountStrategy(*rt.acct.BrokerAccountID, strat.ID, today)
				} else {
					activeCount, err = e.store.CountActiveOrdersForStrategy(strat.ID, today)
				}
				if err != nil {
					warnings = append(warnings, fmt.Sprintf("strategy %d (%s): count active orders: %v", strat.ID, strat.Name, err))
					return
				}
				if activeCount >= strat.Spec.MaxOpenPositions {
					return
				}
			}

			// 2) Portfolio-level risk policy (BrokerAccount in live/paper, Experiment in replay).
			riskPolicy := in.PortfolioRisk
			if !e.isReplay && e.liveStore != nil && riskPolicy.MaxOpenPositions == 0 && riskPolicy.MaxTradesPerDay == 0 && targetAccID != nil {
				if accRec, aErr := e.liveStore.GetBrokerAccount(*targetAccID); aErr == nil && accRec != nil {
					riskPolicy = accRec.RiskPolicy
				}
			}
			if riskPolicy.MaxOpenPositions > 0 {
				accActive, err := e.store.CountActiveOrdersForAccount(rt.acct.BrokerAccountID, today)
				if err != nil {
					warnings = append(warnings, fmt.Sprintf("strategy %d (%s): count account active orders: %v", strat.ID, strat.Name, err))
					return
				}
				if accActive >= riskPolicy.MaxOpenPositions {
					return
				}
			}
			if riskPolicy.MaxTradesPerDay > 0 {
				loc := nyLocation()
				etNow := e.now().In(loc)
				dayStartUTC := time.Date(etNow.Year(), etNow.Month(), etNow.Day(), 0, 0, 0, 0, loc).UTC().Format("2006-01-02 15:04:05")
				dayEndUTC := time.Date(etNow.Year(), etNow.Month(), etNow.Day()+1, 0, 0, 0, 0, loc).UTC().Format("2006-01-02 15:04:05")
				todayTrades, err := e.store.CountOpeningOrdersBetween(rt.acct.BrokerAccountID, dayStartUTC, dayEndUTC)
				if err != nil {
					warnings = append(warnings, fmt.Sprintf("strategy %d (%s): count daily trades: %v", strat.ID, strat.Name, err))
					return
				}
				if todayTrades >= riskPolicy.MaxTradesPerDay {
					return
				}
			}

			tgFilter := store.TradeGroupFilter{
				StrategyID: &strat.ID,
				Status:     "open",
				Limit:      500,
			}
			if rt.acct.BrokerAccountID != nil {
				tgFilter.BrokerAccountID = rt.acct.BrokerAccountID
			}
			allGroups, tgErr := e.store.ListTradeGroups(tgFilter)
			if tgErr != nil {
				warnings = append(warnings, fmt.Sprintf("strategy %d (%s): list trade groups: %v", strat.ID, strat.Name, tgErr))
				return
			}
			openGroupKeys := make(map[string]struct{}, len(allGroups))
			for _, tg := range allGroups {
				if strings.EqualFold(tg.Status, "open") && tg.RemainingQuantity > 0 && tg.ContractKey != "" {
					openGroupKeys[tg.ContractKey] = struct{}{}
				}
			}

			accountEquity := in.AccountEquity
			if accountEquity <= 0 && strat.Spec.Sizing.Mode == "risk_pct" {
				if bal, aErr := rt.client.GetBalances(ctx, rt.acct.AccountID); aErr == nil && bal.TotalEquity > 0 {
					accountEquity = bal.TotalEquity
				} else if rt.acct.OptionBP > 0 {
					accountEquity = rt.acct.OptionBP
				}
			}

			placedForStrategy := 0
			for _, sig := range signalsByStrategy[strat.ID] {
				if placedForStrategy >= 1 {
					break
				}
				if len(sig.Legs) == 0 {
					continue
				}

				qty := computeOrderQuantity(strat.Spec.Sizing, accountEquity, sig)
				if qty < 1 {
					continue
				}

				// Covered Call per-account guard: validate share ownership and optional above_cost_basis
				// strictly against this target account's own real positions (both live and replay).
				if strings.EqualFold(strat.Structure, "cc") || strings.EqualFold(sig.Structure, "cc") {
					ownedShares := 0.0
					totalCostBasis := 0.0
					for _, pos := range rt.acct.Positions {
						if strings.EqualFold(strings.TrimSpace(pos.Symbol), strings.TrimSpace(sig.Symbol)) && pos.Quantity > 0 {
							ownedShares += pos.Quantity
							if pos.CostBasis > 0 {
								totalCostBasis += pos.CostBasis
							}
						}
					}
					if ownedShares < float64(100*qty) {
						continue
					}
					if strat.Spec.Constraints.AboveCostBasis && totalCostBasis > 0 {
						avgCostBasis := totalCostBasis / ownedShares
						callStrike := sig.Strike
						if callStrike <= 0 && len(sig.Legs) > 0 {
							callStrike = sig.Legs[0].Strike
						}
						if callStrike > 0 && callStrike < avgCostBasis-1e-9 {
							continue
						}
					}
				}

				requiredBP := sig.Collateral * float64(qty)
				if rt.acct.HasAccountBP && requiredBP > rt.remainingBP {
					continue
				}

				sigKey := contractSignature(sig.Legs)
				var dup bool
				var err error
				if rt.acct.BrokerAccountID != nil {
					dup, err = e.store.HasActiveOrderForAccountStrategyContracts(*rt.acct.BrokerAccountID, strat.ID, sigKey, today)
				} else {
					dup, err = e.store.HasActiveOrderForContracts(strat.ID, sigKey, today)
				}
				if err != nil {
					warnings = append(warnings, fmt.Sprintf("strategy %d (%s): dedupe check: %v", strat.ID, strat.Name, err))
					continue
				}
				if dup {
					continue
				}
				if _, hasOpenGroup := openGroupKeys[sigKey]; hasOpenGroup {
					continue
				}

				hasOppositeConflict := false
				for _, leg := range sig.Legs {
					contract := normalizeOCCContract(leg.ContractSymbol)
					if contract == "" {
						continue
					}
					newSide := legOpenSide(leg.Action)
					if existingSide, ok := rt.contractSides[contract]; ok && existingSide != 0 && newSide != 0 && existingSide != newSide {
						hasOppositeConflict = true
						break
					}
				}
				if hasOppositeConflict {
					continue
				}

				isPenny := true
				if pp, ok := rt.client.(broker.PennyProgramProvider); ok {
					if v, known := pp.IsPennyProgram(sig.Symbol); known {
						isPenny = v
					}
				}
				req := buildOrderRequestForEntry(sig, qty, strat.Spec.Entry, "day", strat.ID, isPenny)
				clientTag := nextClientTag(e.now())
				req.Tag = clientTag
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
					ClientTag:         clientTag,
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
					InitialLimitPrice: req.Price,
					Collateral:        requiredBP,
					MaxProfit:         sig.MaxProfit * float64(qty),
					MaxLoss:           sig.MaxLoss * float64(qty),
					Status:            "submitting",
					TriggerSource:     "auto",
				}

				createdOrder, cErr := e.store.CreateTradeOrder(orderRec)
				if cErr != nil {
					warnings = append(warnings, fmt.Sprintf("strategy %d (%s) persist submitting order failed: %v", strat.ID, strat.Name, cErr))
					continue
				}

				resp, err := rt.client.PlaceOrder(ctx, rt.acct.AccountID, req)
				if err != nil {
					if uErr := e.store.UpdateTradeOrderSubmission(createdOrder.ID, "", "rejected", err.Error()); uErr != nil {
						log.Printf("executor: failed to mark order #%d rejected: %v", createdOrder.ID, uErr)
					}
					warnings = append(warnings, fmt.Sprintf("strategy %d (%s) order rejected: %v", strat.ID, strat.Name, err))
					if strings.Contains(strings.ToLower(err.Error()), "insufficient") && strings.Contains(strings.ToLower(err.Error()), "buying power") {
						break
					}
					continue
				}

				if uErr := e.store.UpdateTradeOrderSubmission(createdOrder.ID, resp.ID, "open", ""); uErr != nil {
					log.Printf("executor: failed to record placed order #%d (%s): %v", createdOrder.ID, resp.ID, uErr)
				}

				if rt.acct.HasAccountBP {
					rt.remainingBP -= requiredBP
				}
				openGroupKeys[sigKey] = struct{}{}
				for _, leg := range sig.Legs {
					contract := normalizeOCCContract(leg.ContractSymbol)
					newSide := legOpenSide(leg.Action)
					if contract != "" && newSide != 0 {
						rt.contractSides[contract] = newSide
					}
				}
				placedForStrategy++
				totalPlaced++
			}
		}()
	}

	return totalPlaced, warnings
}

func computeOrderQuantity(sizing engine.SizingSpec, accountEquity float64, sig store.SignalRecord) int {
	switch strings.ToLower(strings.TrimSpace(sizing.Mode)) {
	case "risk_pct":
		if sizing.RiskPct <= 0 || accountEquity <= 0 {
			return 0
		}
		unitRisk := sig.MaxLoss
		if unitRisk <= 0 {
			unitRisk = sig.Collateral
		}
		if unitRisk <= 0 {
			return 0
		}
		qty := int(math.Floor((accountEquity * sizing.RiskPct) / unitRisk))
		if sizing.MinQty > 0 && qty < sizing.MinQty {
			qty = sizing.MinQty
		}
		if sizing.MaxQty > 0 && qty > sizing.MaxQty {
			qty = sizing.MaxQty
		}
		return qty
	default:
		if sizing.Quantity < 1 {
			return 1
		}
		return sizing.Quantity
	}
}

// SyncOrders fetches latest order statuses from the trading broker, updates local records, and returns all orders.
func (e *Executor) SyncOrders(ctx context.Context) ([]store.TradeOrderRecord, error) {
	var accounts []store.BrokerAccountRecord
	if !e.isReplay && e.liveStore != nil {
		var err error
		accounts, err = e.liveStore.ListBrokerAccounts()
		if err != nil {
			return nil, err
		}
	}

	if len(accounts) == 0 {
		unlock := e.lockAccount(nil)
		defer unlock()
		creds := broker.Credentials{}
		client, _, err := e.ResolveTradingBroker(creds)
		if err != nil {
			return nil, err
		}
		if _, err := e.syncOrdersWithBroker(ctx, client, creds.AccountID, nil, e.now().UTC().Format(time.RFC3339)); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrBrokerRejected, err)
		}
		return e.store.ListTradeOrders(store.TradeOrderFilter{})
	}

	var lastErr error
	syncedAny := false
	for _, acc := range accounts {
		accID := acc.ID
		func() {
			unlock := e.lockAccount(&accID)
			defer unlock()
			creds := broker.Credentials{
				Provider:  acc.Provider,
				Env:       acc.Env,
				AccountID: acc.AccountID,
				Token:     acc.Token,
			}
			client, _, err := e.ResolveTradingBroker(creds)
			if err != nil {
				lastErr = err
				return
			}
			if _, err := e.syncOrdersWithBroker(ctx, client, acc.AccountID, &accID, e.now().UTC().Format(time.RFC3339)); err != nil {
				lastErr = fmt.Errorf("%w: %v", ErrBrokerRejected, err)
				return
			}
			syncedAny = true
		}()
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
	if e.liveStore == nil {
		return AccountPortfolio{}, store.ErrNotFound
	}
	acc, err := e.liveStore.GetBrokerAccount(brokerAccountID)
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
	unlock := e.lockAccount(&brokerAccountID)
	defer unlock()

	if e.liveStore == nil {
		return nil, store.ErrNotFound
	}
	acc, err := e.liveStore.GetBrokerAccount(brokerAccountID)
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
	if _, err := e.syncOrdersWithBroker(ctx, client, acc.AccountID, &acc.ID, e.now().UTC().Format(time.RFC3339)); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBrokerRejected, err)
	}
	return e.store.ListTradeOrders(store.TradeOrderFilter{BrokerAccountID: &acc.ID})
}

// CancelOrder submits a cancellation to the trading broker, marks the order pending_cancel,
// and immediately syncs with the broker to capture any last-millisecond fill or terminal cancel.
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

	unlock := e.lockAccount(ord.BrokerAccountID)
	defer unlock()

	ord, err = e.store.GetTradeOrder(orderID)
	if err != nil {
		return nil, err
	}
	if ord == nil {
		return nil, store.ErrNotFound
	}

	acc, creds, err := e.resolveAccount(ord.BrokerAccountID)
	if err != nil {
		return nil, err
	}
	client, _, err := e.ResolveTradingBroker(creds)
	if err != nil {
		return nil, err
	}

	var accIDPtr *int64
	if acc != nil {
		idCopy := acc.ID
		accIDPtr = &idCopy
	}
	if err := client.CancelOrder(ctx, creds.AccountID, ord.BrokerOrderID); err != nil {
		if _, sErr := e.syncOrdersWithBroker(ctx, client, creds.AccountID, accIDPtr, e.now().UTC().Format(time.RFC3339)); sErr != nil {
			log.Printf("executor: post-cancel-error sync for order #%d failed: %v", ord.ID, sErr)
		}
		return nil, fmt.Errorf("%w: %v", ErrBrokerRejected, err)
	}
	if err := e.store.UpdateTradeOrderStatus(ord.ID, "pending_cancel", ord.FilledQuantity, ord.AvgFillPrice, "", "", nil); err != nil {
		return nil, err
	}
	if _, sErr := e.syncOrdersWithBroker(ctx, client, creds.AccountID, accIDPtr, e.now().UTC().Format(time.RFC3339)); sErr != nil {
		log.Printf("executor: post-cancel sync for order #%d failed (supervisor will retry): %v", ord.ID, sErr)
	}
	return e.store.GetTradeOrder(ord.ID)
}

func buildOrderRequest(sig store.SignalRecord, qty int, orderType, duration string, strategyID int64) broker.OrderRequest {
	return buildOrderRequestWithTick(sig, qty, orderType, duration, strategyID, true)
}

func buildOrderRequestWithTick(sig store.SignalRecord, qty int, orderType, duration string, strategyID int64, isPenny bool) broker.OrderRequest {
	return buildOrderRequestWithPrice(sig, qty, orderType, duration, strategyID, sig.NetCredit, isPenny)
}

func buildOrderRequestForEntry(sig store.SignalRecord, qty int, entry engine.EntrySpec, duration string, strategyID int64, isPenny bool) broker.OrderRequest {
	orderCredit := sig.NetCredit
	if strings.EqualFold(strings.TrimSpace(entry.OrderType), "limit") {
		orderCredit = limitEntryOrderCredit(sig, entry)
	}
	return buildOrderRequestWithPrice(sig, qty, entry.OrderType, duration, strategyID, orderCredit, isPenny)
}

// limitEntryOrderCredit computes the limit entry net credit from the signal's stored leg quotes
// using the entry price concession (0 = mid, 1 = natural), independently of the signal valuation mode.
func limitEntryOrderCredit(sig store.SignalRecord, entry engine.EntrySpec) float64 {
	if len(sig.Legs) == 0 {
		return sig.NetCredit
	}
	concession := entry.PriceConcession
	if concession < 0 {
		concession = 0
	} else if concession > 1 {
		concession = 1
	}
	hasQuote := false
	for _, l := range sig.Legs {
		if math.IsNaN(l.Bid) || math.IsNaN(l.Ask) || math.IsInf(l.Bid, 0) || math.IsInf(l.Ask, 0) {
			return sig.NetCredit
		}
		if l.Bid < 0 || l.Ask < 0 || l.Bid > l.Ask {
			return sig.NetCredit
		}
		if l.Bid > 0 || l.Ask > 0 {
			hasQuote = true
		}
	}
	if !hasQuote {
		return sig.NetCredit
	}
	net := 0.0
	for _, l := range sig.Legs {
		act := strings.ToLower(strings.TrimSpace(l.Action))
		isShort := act == "sell" || act == "sell_to_open"
		side := "buy"
		if isShort {
			side = "sell"
		}
		px := engine.LegPriceWithConcession(l.Bid, l.Ask, side, concession)
		qty := l.Quantity
		if qty < 1 {
			qty = 1
		}
		if isShort {
			net += px * float64(qty)
		} else {
			net -= px * float64(qty)
		}
	}
	if math.IsNaN(net) || math.IsInf(net, 0) {
		return sig.NetCredit
	}
	if (sig.NetCredit > 0 && net <= 0) || (sig.NetCredit < 0 && net >= 0) {
		return sig.NetCredit
	}
	return net
}

func buildOrderRequestWithPrice(sig store.SignalRecord, qty int, orderType, duration string, strategyID int64, orderCredit float64, isPenny bool) broker.OrderRequest {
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
			if orderCredit < 0 {
				brokerOrderType = "debit"
			} else {
				brokerOrderType = "credit"
			}
		}
	}

	price := 0.0
	if brokerOrderType != "market" {
		minInc := 0.0
		effPenny := isPenny
		if len(sig.Legs) == 1 && sig.Legs[0].MinPriceIncrement > 0 {
			minInc = sig.Legs[0].MinPriceIncrement
			if minInc > 0.01+1e-6 {
				effPenny = false
			}
		}
		price = math.Round(math.Abs(orderCredit)*100+1e-9) / 100
		price = engine.AlignOptionPrice(sig.Symbol, price, effPenny, len(legs) > 1, minInc)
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

func isActiveOrderStatus(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "submitting", "open", "pending", "partially_filled", "filled":
		return true
	default:
		return false
	}
}

func legOpenSide(action string) int {
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "sell", "sell_to_open":
		return -1
	case "buy", "buy_to_open":
		return 1
	default:
		return 0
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

func isActiveLocalOrderStatus(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "submitting", "pending", "pending_new", "open", "partially_filled", "pending_cancel", "accepted", "new", "held":
		return true
	default:
		return false
	}
}

func (e *Executor) syncOrdersWithBroker(ctx context.Context, client broker.TradingBroker, accountID string, brokerAccountID *int64, nowTS string) (int, error) {
	st := e.store
	brokerOrders, err := client.GetOrders(ctx, accountID)
	if err != nil {
		return 0, err
	}
	byBrokerID := make(map[string]broker.BrokerOrder, len(brokerOrders))
	byTag := make(map[string]broker.BrokerOrder, len(brokerOrders))
	for _, bo := range brokerOrders {
		if bo.ID != "" {
			byBrokerID[bo.ID] = bo
		}
		if tag := strings.TrimSpace(bo.Tag); tag != "" {
			byTag[tag] = bo
		}
	}

	resolveReplacedChain := func(start broker.BrokerOrder) broker.BrokerOrder {
		cur := start
		visited := map[string]struct{}{cur.ID: {}}
		for i := 0; i < 20 && strings.TrimSpace(cur.ReplacedBy) != ""; i++ {
			nextID := strings.TrimSpace(cur.ReplacedBy)
			if _, seen := visited[nextID]; seen {
				break
			}
			nextOrder, ok := byBrokerID[nextID]
			if !ok {
				if fetched, gErr := client.GetOrder(ctx, accountID, nextID); gErr == nil && fetched != nil && fetched.ID != "" {
					byBrokerID[fetched.ID] = *fetched
					nextOrder = *fetched
					ok = true
				}
			}
			if !ok {
				break
			}
			visited[nextID] = struct{}{}
			cur = nextOrder
		}
		return cur
	}

	nowTime, hasNow := parseOrderTimestamp(nowTS)
	if !hasNow {
		nowTime = time.Now().UTC()
	}

	// Query active orders scoped strictly to brokerAccountID (when provided) so high historical
	// order volume can never push open/submitting/partially_filled orders out of the sync window.
	activeOrders, err := st.ListTradeOrders(store.TradeOrderFilter{
		BrokerAccountID: brokerAccountID,
		Status:          "active",
		Limit:           500,
	})
	if err != nil {
		return 0, err
	}
	recentFilled, err := st.ListTradeOrders(store.TradeOrderFilter{
		BrokerAccountID: brokerAccountID,
		Status:          "filled",
		Limit:           50,
	})
	if err != nil {
		return 0, err
	}
	seenID := make(map[int64]bool, len(activeOrders)+len(recentFilled))
	localOrders := make([]store.TradeOrderRecord, 0, len(activeOrders)+len(recentFilled))
	for _, lo := range activeOrders {
		seenID[lo.ID] = true
		localOrders = append(localOrders, lo)
	}
	for _, lo := range recentFilled {
		if !seenID[lo.ID] {
			seenID[lo.ID] = true
			localOrders = append(localOrders, lo)
		}
	}

	updated := 0
	for _, lo := range localOrders {
		if brokerAccountID != nil && (lo.BrokerAccountID == nil || *lo.BrokerAccountID != *brokerAccountID) {
			continue
		}

		// Case A: Write-ahead "submitting" order without broker_order_id — reclaim by client_tag or expire stale.
		if lo.BrokerOrderID == "" {
			if !strings.EqualFold(lo.Status, "submitting") {
				continue
			}
			if tag := strings.TrimSpace(lo.ClientTag); tag != "" {
				if bo, ok := byTag[tag]; ok {
					bo = resolveReplacedChain(bo)
					newStatus := strings.ToLower(strings.TrimSpace(bo.Status))
					if newStatus == "" {
						newStatus = "open"
					}
					errMsg := strings.TrimSpace(bo.Reason)
					filledQty := int(math.Round(bo.ExecQuantity))
					if filledQty < lo.FilledQuantity {
						filledQty = lo.FilledQuantity
					}
					if strings.EqualFold(newStatus, "filled") && filledQty <= 0 {
						filledQty = lo.Quantity
					}
					fillTS := brokerOrderFillTimestamp(bo, nowTS)
					var fillRisk *store.TradeOrderRisk
					if strings.EqualFold(newStatus, "filled") || filledQty > 0 || bo.NetFillCredit != nil {
						fillRisk = applyOpenOrderFillRisk(st, &lo, bo.AvgFillPrice, bo.NetFillCredit)
					}
					if err := st.UpdateTradeOrderSubmission(lo.ID, bo.ID, newStatus, errMsg); err != nil {
						return updated, err
					}
					if bo.AvgFillPrice > 0 || filledQty > 0 || bo.NetFillCredit != nil {
						if err := st.UpdateTradeOrderStatus(lo.ID, newStatus, filledQty, bo.AvgFillPrice, errMsg, fillTS, fillRisk); err != nil {
							return updated, err
						}
					}
					lo.BrokerOrderID = bo.ID
					if err := syncTradeGroupOnFillSigned(st, lo, lo.Status, newStatus, filledQty, bo.AvgFillPrice, bo.NetFillCredit, nowTS, fillTS, e.commissionPerContract); err != nil {
						return updated, err
					}
					updated++
					continue
				}
			}
			if createdAt, ok := parseOrderTimestamp(lo.CreatedAt); ok && nowTime.Sub(createdAt) > 2*time.Minute {
				if err := st.UpdateTradeOrderSubmission(lo.ID, "", "rejected", "submission unconfirmed after restart"); err != nil {
					return updated, err
				}
				updated++
			}
			continue
		}

		// Case B: Tracked order with broker_order_id (follow ReplacedBy chain if replaced).
		bo, ok := byBrokerID[lo.BrokerOrderID]
		if !ok && isActiveLocalOrderStatus(lo.Status) {
			if fetched, gErr := client.GetOrder(ctx, accountID, lo.BrokerOrderID); gErr == nil && fetched != nil && fetched.ID != "" {
				byBrokerID[fetched.ID] = *fetched
				bo = *fetched
				ok = true
			}
		}
		if !ok {
			if strings.EqualFold(lo.Status, "filled") || ((strings.EqualFold(lo.Status, "canceled") || strings.EqualFold(lo.Status, "expired")) && lo.FilledQuantity > 0) {
				fillTS := strings.TrimSpace(nowTS)
				if lo.FilledAt != nil && strings.TrimSpace(*lo.FilledAt) != "" {
					fillTS = strings.TrimSpace(*lo.FilledAt)
				}
				applyOpenOrderFillRisk(st, &lo, lo.AvgFillPrice, nil)
				if err := syncTradeGroupOnFillSigned(st, lo, lo.Status, lo.Status, lo.FilledQuantity, lo.AvgFillPrice, nil, nowTS, fillTS, e.commissionPerContract); err != nil {
					return updated, err
				}
			}
			continue
		}

		cur := resolveReplacedChain(bo)
		if cur.ID != "" && cur.ID != lo.BrokerOrderID {
			newPx := lo.LimitPrice
			if cur.Price > 0 {
				newPx = cur.Price
			}
			if err := st.UpdateTradeOrderReplacement(lo.ID, cur.ID, newPx); err != nil {
				return updated, err
			}
			lo.BrokerOrderID = cur.ID
			lo.LimitPrice = newPx
			bo = cur
			updated++
		}

		newStatus := strings.ToLower(strings.TrimSpace(bo.Status))
		if newStatus == "" {
			newStatus = lo.Status
		}
		filledQty := int(math.Round(bo.ExecQuantity))
		if filledQty < lo.FilledQuantity {
			filledQty = lo.FilledQuantity
		}
		if strings.EqualFold(newStatus, "filled") && filledQty <= 0 {
			filledQty = lo.Quantity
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
		fillTS := brokerOrderFillTimestamp(bo, nowTS)
		var fillRisk *store.TradeOrderRisk
		if strings.EqualFold(newStatus, "filled") || filledQty > 0 || bo.NetFillCredit != nil {
			fillRisk = applyOpenOrderFillRisk(st, &lo, avgFill, bo.NetFillCredit)
		}
		if newStatus != lo.Status || filledQty != lo.FilledQuantity || avgFill != lo.AvgFillPrice || errMsg != lo.ErrorMsg {
			if err := st.UpdateTradeOrderStatus(lo.ID, newStatus, filledQty, avgFill, errMsg, fillTS, fillRisk); err != nil {
				return updated, err
			}
			updated++
		}
		if err := syncTradeGroupOnFillSigned(st, lo, prevStatus, newStatus, filledQty, avgFill, bo.NetFillCredit, nowTS, fillTS, e.commissionPerContract); err != nil {
			return updated, err
		}
	}
	expUpdated, err := e.reconcileExpiredTradeGroups(ctx, st, client, accountID, brokerAccountID, nowTime, nowTS, brokerOrders, localOrders)
	if err != nil {
		return updated, err
	}
	updated += expUpdated
	e.recordOrderSync(brokerAccountID, nowTime)
	return updated, nil
}

func (e *Executor) recordOrderSync(brokerAccountID *int64, syncedAt time.Time) {
	if e.isReplay {
		return
	}
	var key int64
	if brokerAccountID != nil {
		key = *brokerAccountID
	}
	e.lastOrderSyncMu.Lock()
	if e.lastOrderSync == nil {
		e.lastOrderSync = make(map[int64]time.Time)
	}
	e.lastOrderSync[key] = syncedAt
	e.lastOrderSyncMu.Unlock()
}

func (e *Executor) syncOrdersWithBrokerTTL(ctx context.Context, client broker.TradingBroker, accountID string, brokerAccountID *int64, now time.Time, nowTS string) (int, error) {
	if !e.isReplay && e.superviseSyncTTL > 0 {
		var key int64
		if brokerAccountID != nil {
			key = *brokerAccountID
		}
		e.lastOrderSyncMu.Lock()
		last, ok := e.lastOrderSync[key]
		e.lastOrderSyncMu.Unlock()
		if ok {
			elapsed := now.Sub(last)
			if elapsed >= 0 && elapsed < e.superviseSyncTTL {
				return 0, nil
			}
		}
	}
	return e.syncOrdersWithBroker(ctx, client, accountID, brokerAccountID, nowTS)
}
