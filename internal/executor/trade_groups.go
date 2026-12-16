package executor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"

	"lazyoption/internal/broker"
	"lazyoption/internal/engine"
	"lazyoption/internal/scheduler"
	"lazyoption/internal/store"
)

var (
	// ErrInvalidTradeGroupOp is returned when a TradeGroup operation has invalid state or parameters.
	ErrInvalidTradeGroupOp = errors.New("invalid trade group operation")
)

var occOptionSymbolRe = regexp.MustCompile(`^[A-Z]{1,6}\d{6}[CP]\d{8}$`)

// CloseTradeGroupOptions specifies parameters for placing a closing order on a TradeGroup.
type CloseTradeGroupOptions struct {
	Quantity      int     `json:"quantity"`
	OrderType     string  `json:"order_type"`
	LimitPrice    float64 `json:"limit_price"`
	Duration      string  `json:"duration"`
	TriggerSource string  `json:"-"`
}

// MarkTradeGroupInput specifies parameters for manually marking a TradeGroup closed, expired, or assigned.
type MarkTradeGroupInput struct {
	Status     string  `json:"status"`
	Quantity   int     `json:"quantity"`
	ClosePrice float64 `json:"close_price"`
	Notes      string  `json:"notes"`
}

// ClaimPositionInput specifies parameters for claiming an unattributed broker position into a TradeGroup.
type ClaimPositionInput struct {
	StrategyID  *int64                  `json:"strategy_id"`
	Symbol      string                  `json:"symbol"`
	Structure   string                  `json:"structure"`
	Expiration  string                  `json:"expiration"`
	Legs        []store.SignalLegRecord `json:"legs"`
	Quantity    int                     `json:"quantity"`
	EntryCredit float64                 `json:"entry_credit"`
	Collateral  float64                 `json:"collateral"`
	Notes       string                  `json:"notes"`
}

// ReconciliationGroupRef identifies an open TradeGroup contributing to a contract's local net quantity.
type ReconciliationGroupRef struct {
	TradeGroupID      int64  `json:"trade_group_id"`
	StrategyName      string `json:"strategy_name"`
	Structure         string `json:"structure"`
	RemainingQuantity int    `json:"remaining_quantity"`
	SignedLegQty      int    `json:"signed_leg_qty"`
}

// ReconciliationItem compares local sub-ledger net quantity against broker net quantity for one OCC contract.
type ReconciliationItem struct {
	ContractSymbol string                   `json:"contract_symbol"`
	LocalQty       int                      `json:"local_qty"`
	BrokerQty      int                      `json:"broker_qty"`
	Delta          int                      `json:"delta"`  // broker_qty - local_qty
	Status         string                   `json:"status"` // "matched", "local_excess", "broker_excess", "mismatch"
	TradeGroups    []ReconciliationGroupRef `json:"trade_groups"`
}

// AccountReconciliation summarizes account-level option position drift between local TradeGroups and broker positions.
type AccountReconciliation struct {
	BrokerAccountID int64                `json:"broker_account_id"`
	Synced          bool                 `json:"synced"`
	DriftCount      int                  `json:"drift_count"`
	MatchedCount    int                  `json:"matched_count"`
	Items           []ReconciliationItem `json:"items"`
	FetchedAt       string               `json:"fetched_at"`
}

func normalizeOCCContract(sym string) string {
	return strings.ReplaceAll(strings.ToUpper(strings.TrimSpace(sym)), " ", "")
}

func isOCCOptionSymbol(sym string) bool {
	return occOptionSymbolRe.MatchString(normalizeOCCContract(sym))
}

type settlementInfoProvider interface {
	SettlementInfo(contractSymbol string) (spot float64, assigned bool, settledAt time.Time, ok bool)
}

func isTradeGroupExpired(expiration string, now time.Time) bool {
	exp := strings.TrimSpace(expiration)
	if exp == "" {
		return false
	}
	loc := scheduler.NYLocation()
	d, err := time.ParseInLocation("2006-01-02", exp, loc)
	if err != nil {
		return false
	}
	var expClose time.Time
	if _, closeT, ok := scheduler.SessionBounds(d); ok {
		expClose = closeT
	} else {
		expClose = time.Date(d.Year(), d.Month(), d.Day(), 16, 0, 0, 0, loc)
	}
	return !now.Before(expClose)
}

func optionIntrinsicPrice(optionType string, strike, spot float64) float64 {
	if spot <= 0 {
		return 0
	}
	if strings.EqualFold(strings.TrimSpace(optionType), "put") {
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

// reconcileExpiredTradeGroups closes open TradeGroups whose option legs were settled
// at expiration/assignment (either via simulated broker SettlementInfo or by confirming
// the expired OCC contracts have cleared from live/paper broker positions).
func (e *Executor) reconcileExpiredTradeGroups(
	ctx context.Context,
	st store.ExecutionStore,
	client broker.TradingBroker,
	accountID string,
	brokerAccountID *int64,
	now time.Time,
	nowTS string,
) (int, error) {
	sp, hasSettlement := client.(settlementInfoProvider)

	openGroups, err := st.ListTradeGroups(store.TradeGroupFilter{
		BrokerAccountID: brokerAccountID,
		Status:          "open",
		Limit:           500,
	})
	if err != nil || len(openGroups) == 0 {
		return 0, err
	}

	var candidates []store.TradeGroupRecord
	for _, tg := range openGroups {
		if tg.RemainingQuantity <= 0 || len(tg.Legs) == 0 {
			continue
		}
		if isTradeGroupExpired(tg.Expiration, now) {
			candidates = append(candidates, tg)
		}
	}
	if len(candidates) == 0 {
		return 0, nil
	}

	positions, err := client.GetPositions(ctx, accountID)
	if err != nil {
		return 0, err
	}
	heldOpts := make(map[string]bool, len(positions))
	for _, p := range positions {
		if math.Abs(p.Quantity) > 1e-9 {
			heldOpts[normalizeOCCContract(p.Symbol)] = true
		}
	}

	// For live/paper brokers without SettlementInfo, resolve a MarketDataProvider once
	// to look up underlying prices for cleared expired positions.
	var liveQuotes map[string]float64
	if !hasSettlement {
		var syms []string
		seenSym := make(map[string]bool)
		for _, tg := range candidates {
			stillHeld := false
			for _, leg := range tg.Legs {
				if heldOpts[normalizeOCCContract(leg.ContractSymbol)] {
					stillHeld = true
					break
				}
			}
			if !stillHeld && strings.TrimSpace(tg.Symbol) != "" {
				sym := strings.ToUpper(strings.TrimSpace(tg.Symbol))
				if !seenSym[sym] {
					seenSym[sym] = true
					syms = append(syms, sym)
				}
			}
		}
		if len(syms) > 0 {
			var mdClient broker.MarketDataProvider
			if mdp, ok := client.(broker.MarketDataProvider); ok {
				mdClient = mdp
			} else if _, creds, aErr := e.resolveAccount(brokerAccountID); aErr == nil {
				mdClient, _ = e.ResolveMarketData(e.resolveMarketDataCredentials(creds))
			}
			if mdClient != nil {
				if q, qErr := mdClient.GetQuotes(ctx, syms); qErr == nil {
					liveQuotes = q
				}
			}
		}
	}

	updated := 0
	for _, tg := range candidates {
		stillHeld := false
		for _, leg := range tg.Legs {
			if heldOpts[normalizeOCCContract(leg.ContractSymbol)] {
				stillHeld = true
				break
			}
		}
		if stillHeld {
			continue
		}

		var spot float64
		var assigned bool
		var settledAt time.Time
		if hasSettlement {
			anySettled := false
			for _, leg := range tg.Legs {
				s, asgn, sat, ok := sp.SettlementInfo(leg.ContractSymbol)
				if !ok {
					continue
				}
				anySettled = true
				if s > 0 {
					spot = s
				}
				if asgn {
					assigned = true
				}
				if sat.After(settledAt) {
					settledAt = sat
				}
			}
			if !anySettled {
				continue
			}
		} else {
			sym := strings.ToUpper(strings.TrimSpace(tg.Symbol))
			if liveQuotes != nil {
				spot = liveQuotes[sym]
				if spot <= 0 {
					spot = liveQuotes[tg.Symbol]
				}
			}
			if spot <= 0 {
				continue
			}
			for _, leg := range tg.Legs {
				if optionIntrinsicPrice(leg.OptionType, leg.Strike, spot) > 0 {
					assigned = true
					break
				}
			}
		}

		settleCloseCost := 0.0
		for _, leg := range tg.Legs {
			legQty := leg.Quantity
			if legQty < 1 {
				legQty = 1
			}
			intr := optionIntrinsicPrice(leg.OptionType, leg.Strike, spot)
			act := strings.ToLower(strings.TrimSpace(leg.Action))
			if act == "sell" || act == "sell_to_open" {
				settleCloseCost += intr * float64(legQty)
			} else {
				settleCloseCost -= intr * float64(legQty)
			}
		}
		tg.RealizedPL = roundMoney(tg.RealizedPL + (tg.EntryCredit-settleCloseCost)*100.0*float64(tg.RemainingQuantity))
		tg.RemainingQuantity = 0
		tg.Collateral = 0
		if assigned {
			tg.Status = "assigned"
			tg.CloseReason = "assigned"
		} else {
			tg.Status = "expired"
			tg.CloseReason = "expired"
		}
		closedTS := nowTS
		if !settledAt.IsZero() {
			closedTS = settledAt.UTC().Format(time.RFC3339)
		}
		tg.ClosedAt = &closedTS

		if _, err := st.UpdateTradeGroup(tg); err != nil {
			return updated, err
		}
		updated++
	}
	return updated, nil
}

func contractsPerPackage(legs []store.SignalLegRecord) int {
	if len(legs) == 0 {
		return 1
	}
	total := 0
	for _, l := range legs {
		q := l.Quantity
		if q < 1 {
			q = 1
		}
		total += q
	}
	return total
}

// isOpenOrderDebit determines whether an opening order is a net debit entry so
// TradeGroup.EntryCredit is stored with the proper negative sign.
func isOpenOrderDebit(lo store.TradeOrderRecord) bool {
	switch strings.ToLower(strings.TrimSpace(lo.OrderType)) {
	case "debit":
		return true
	case "credit":
		return false
	}
	if len(lo.Legs) == 1 {
		act := strings.ToLower(strings.TrimSpace(lo.Legs[0].Action))
		return act == "buy" || act == "buy_to_open"
	}
	if len(lo.Legs) > 1 {
		netMid := 0.0
		hasMid := false
		for _, l := range lo.Legs {
			if l.Mid > 0 {
				hasMid = true
			}
			q := l.Quantity
			if q < 1 {
				q = 1
			}
			act := strings.ToLower(strings.TrimSpace(l.Action))
			if act == "sell" || act == "sell_to_open" {
				netMid += l.Mid * float64(q)
			} else {
				netMid -= l.Mid * float64(q)
			}
		}
		if hasMid && math.Abs(netMid) > 1e-9 {
			return netMid < 0
		}
	}
	switch strings.ToLower(strings.TrimSpace(lo.Structure)) {
	case "bull_call_spread", "bear_put_spread", "long_call", "long_put", "long_straddle", "long_strangle", "calendar_spread", "diagonal_spread":
		return true
	}
	return false
}

func roundMoney(v float64) float64 {
	r := math.Round(v*1e6) / 1e6
	if r == 0 {
		return 0
	}
	return r
}

// syncTradeGroupOnFill creates an open TradeGroup on opening fill (or partial fill settled on cancel/expire)
// or reduces RemainingQuantity on closing fill.
func syncTradeGroupOnFill(st store.ExecutionStore, lo store.TradeOrderRecord, prevStatus, newStatus string, filledQty int, avgFill float64, nowTS string, commissionPerContract float64) error {
	return syncTradeGroupOnFillSigned(st, lo, prevStatus, newStatus, filledQty, avgFill, nil, nowTS, commissionPerContract)
}

func syncTradeGroupOnFillSigned(st store.ExecutionStore, lo store.TradeOrderRecord, prevStatus, newStatus string, filledQty int, avgFill float64, netFillCredit *float64, nowTS string, commissionPerContract float64) error {
	isFilled := strings.EqualFold(newStatus, "filled")
	isPartiallyFilled := strings.EqualFold(newStatus, "partially_filled") && filledQty > 0
	isTerminalWithPartial := (strings.EqualFold(newStatus, "canceled") || strings.EqualFold(newStatus, "expired")) && filledQty > 0

	intent := strings.ToLower(strings.TrimSpace(lo.OrderIntent))
	if intent == "" {
		intent = "open"
	}

	if intent == "open" {
		if !isFilled && !isPartiallyFilled && !isTerminalWithPartial {
			return nil
		}
	} else {
		if !isFilled && !isTerminalWithPartial {
			return nil
		}
	}

	settledQty := filledQty
	if settledQty <= 0 {
		settledQty = lo.FilledQuantity
	}
	if isFilled && settledQty <= 0 {
		settledQty = lo.Quantity
	}
	if settledQty <= 0 {
		return nil
	}

	isMarket := strings.EqualFold(strings.TrimSpace(lo.OrderType), "market")
	fillPx := avgFill
	if fillPx <= 0 {
		fillPx = lo.AvgFillPrice
	}
	if fillPx <= 0 && !isMarket {
		fillPx = lo.LimitPrice
	}

	if intent == "open" {
		var entryCredit float64
		if netFillCredit != nil {
			entryCredit = *netFillCredit
		} else {
			entryCredit = fillPx
			if isOpenOrderDebit(lo) {
				entryCredit = -fillPx
			}
		}

		existing, err := st.GetTradeGroupByOpenOrderID(lo.ID)
		if err != nil {
			return err
		}
		if existing != nil {
			if settledQty <= existing.OpenQuantity {
				return nil
			}
			prevOpenQty := existing.OpenQuantity
			prevRemQty := existing.RemainingQuantity
			deltaQty := settledQty - prevOpenQty
			existing.OpenQuantity = settledQty
			existing.RemainingQuantity += deltaQty
			if entryCredit != 0 || netFillCredit != nil {
				if prevRemQty == prevOpenQty {
					existing.EntryCredit = entryCredit
				} else if existing.RemainingQuantity > 0 {
					prevCumCredit := existing.EntryCredit
					if lo.FilledQuantity == prevOpenQty && lo.AvgFillPrice > 0 {
						prevCumCredit = lo.AvgFillPrice
						if existing.EntryCredit < 0 || (existing.EntryCredit == 0 && isOpenOrderDebit(lo)) {
							prevCumCredit = -lo.AvgFillPrice
						}
					}
					marginalTotalCredit := float64(settledQty)*entryCredit - float64(prevOpenQty)*prevCumCredit
					existing.EntryCredit = (float64(prevRemQty)*existing.EntryCredit + marginalTotalCredit) / float64(existing.RemainingQuantity)
				}
			}
			if lo.Quantity > 0 && lo.Collateral > 0 {
				existing.Collateral += lo.Collateral * (float64(deltaQty) / float64(lo.Quantity))
			}
			deltaComm := commissionPerContract * float64(contractsPerPackage(lo.Legs)*deltaQty)
			existing.RealizedPL = roundMoney(existing.RealizedPL - deltaComm)
			if existing.RemainingQuantity > 0 && !strings.EqualFold(existing.Status, "open") {
				existing.Status = "open"
				existing.CloseReason = ""
				existing.ClosedAt = nil
			}
			_, err = st.UpdateTradeGroup(*existing)
			return err
		}

		orderID := lo.ID
		collateral := lo.Collateral
		if lo.Quantity > 0 && settledQty < lo.Quantity && collateral > 0 {
			collateral = collateral * (float64(settledQty) / float64(lo.Quantity))
		}
		stratName := strings.TrimSpace(lo.StrategyName)
		if stratName == "" {
			stratName = "Manual"
		}
		openedAt := strings.TrimSpace(lo.CreatedAt)
		if openedAt == "" {
			openedAt = nowTS
		}

		openComm := commissionPerContract * float64(contractsPerPackage(lo.Legs)*settledQty)
		var stratSpecJSON string
		if lo.StrategyID != nil {
			if strat, sErr := st.GetStrategy(*lo.StrategyID); sErr == nil && strat != nil {
				if rawSpec, mErr := json.Marshal(strat.Spec); mErr == nil {
					stratSpecJSON = string(rawSpec)
				}
			}
		}
		_, err = st.CreateTradeGroup(store.TradeGroupRecord{
			BrokerAccountID:   lo.BrokerAccountID,
			BrokerAccountName: lo.BrokerAccountName,
			StrategyID:        lo.StrategyID,
			StrategyName:      stratName,
			OpenOrderID:       &orderID,
			Symbol:            lo.Symbol,
			Structure:         lo.Structure,
			Expiration:        lo.Expiration,
			Legs:              lo.Legs,
			ContractKey:       lo.ContractKey,
			OpenQuantity:      settledQty,
			RemainingQuantity: settledQty,
			EntryCredit:       entryCredit,
			Collateral:        collateral,
			RealizedPL:        roundMoney(-openComm),
			Status:            "open",
			Source:            "order",
			StrategySpecJSON:  stratSpecJSON,
			OpenedAt:          openedAt,
		})
		return err
	}

	prevWasSettled := strings.EqualFold(prevStatus, "filled") ||
		((strings.EqualFold(prevStatus, "canceled") || strings.EqualFold(prevStatus, "expired")) && lo.FilledQuantity > 0)
	if intent == "close" && lo.TradeGroupID != nil && !prevWasSettled {
		tg, err := st.GetTradeGroup(*lo.TradeGroupID)
		if err != nil || tg == nil {
			return err
		}
		if tg.RemainingQuantity <= 0 {
			return nil
		}

		closedQty := settledQty
		if closedQty > tg.RemainingQuantity {
			closedQty = tg.RemainingQuantity
		}

		var signedCloseCost float64
		if netFillCredit != nil {
			signedCloseCost = -(*netFillCredit)
		} else {
			signedCloseCost = fillPx
			switch strings.ToLower(strings.TrimSpace(lo.OrderType)) {
			case "credit":
				signedCloseCost = -fillPx
			case "debit":
				signedCloseCost = fillPx
			default:
				if tg.EntryCredit < 0 {
					signedCloseCost = -fillPx
				}
			}
		}

		closeComm := commissionPerContract * float64(contractsPerPackage(tg.Legs)*closedQty)
		tg.RealizedPL = roundMoney(tg.RealizedPL + (tg.EntryCredit-signedCloseCost)*100.0*float64(closedQty) - closeComm)
		prevRemaining := tg.RemainingQuantity
		tg.RemainingQuantity -= closedQty
		if prevRemaining > 0 && tg.Collateral > 0 {
			tg.Collateral = tg.Collateral * (float64(tg.RemainingQuantity) / float64(prevRemaining))
		}
		if tg.RemainingQuantity <= 0 {
			tg.RemainingQuantity = 0
			tg.Collateral = 0
			tg.Status = "closed"
			switch strings.ToLower(strings.TrimSpace(lo.TriggerSource)) {
			case "auto_tp":
				tg.CloseReason = "take_profit"
			case "auto_sl":
				tg.CloseReason = "stop_loss"
			case "auto_dte":
				tg.CloseReason = "dte_exit"
			case "auto_time":
				tg.CloseReason = "time_exit"
			case "auto_trailing":
				tg.CloseReason = "trailing_stop"
			case "auto_breakeven":
				tg.CloseReason = "breakeven"
			case "auto_breach":
				tg.CloseReason = "underlying_breach"
			case "auto_delta":
				tg.CloseReason = "delta_exit"
			default:
				tg.CloseReason = "order"
			}
			tg.ClosedAt = &nowTS
		}
		_, err = st.UpdateTradeGroup(*tg)
		return err
	}

	return nil
}

// CloseTradeGroup submits a reversed closing order for a single TradeGroup (canceling any resting opening
// or closing order on the group first and verifying live broker position availability).
func (e *Executor) CloseTradeGroup(ctx context.Context, tradeGroupID int64, opts CloseTradeGroupOptions) (store.TradeOrderRecord, error) {
	tg, err := e.store.GetTradeGroup(tradeGroupID)
	if err != nil {
		return store.TradeOrderRecord{}, err
	}
	if tg == nil {
		return store.TradeOrderRecord{}, store.ErrNotFound
	}
	if !strings.EqualFold(tg.Status, "open") || tg.RemainingQuantity <= 0 {
		return store.TradeOrderRecord{}, fmt.Errorf("%w: trade group #%d is not open", ErrInvalidTradeGroupOp, tg.ID)
	}
	if len(tg.Legs) == 0 {
		return store.TradeOrderRecord{}, ErrNoLegs
	}
	if opts.Quantity > tg.RemainingQuantity {
		return store.TradeOrderRecord{}, fmt.Errorf("%w: close quantity %d exceeds remaining %d", ErrInvalidTradeGroupOp, opts.Quantity, tg.RemainingQuantity)
	}
	if !strings.EqualFold(strings.TrimSpace(opts.OrderType), "market") && opts.LimitPrice <= 0 {
		return store.TradeOrderRecord{}, fmt.Errorf("%w: limit_price must be > 0 for limit close orders", ErrInvalidTradeGroupOp)
	}

	acc, creds, err := e.resolveAccount(tg.BrokerAccountID)
	if err != nil {
		return store.TradeOrderRecord{}, err
	}
	accIDPtr := tg.BrokerAccountID
	accName := tg.BrokerAccountName
	if acc != nil {
		idCopy := acc.ID
		accIDPtr = &idCopy
		accName = acc.Name
	}

	unlock := e.lockAccount(accIDPtr)
	defer unlock()

	client, mode, err := e.ResolveTradingBroker(creds)
	if err != nil {
		return store.TradeOrderRecord{}, err
	}

	// Re-fetch under per-account lock.
	tg, err = e.store.GetTradeGroup(tradeGroupID)
	if err != nil {
		return store.TradeOrderRecord{}, err
	}
	if tg == nil {
		return store.TradeOrderRecord{}, store.ErrNotFound
	}
	if !strings.EqualFold(tg.Status, "open") || tg.RemainingQuantity <= 0 {
		return store.TradeOrderRecord{}, fmt.Errorf("%w: trade group #%d is not open", ErrInvalidTradeGroupOp, tg.ID)
	}

	nowTS := e.now().UTC().Format(time.RFC3339)

	// 1) If tg still has an active/partially-filled opening order, cancel the remaining resting open order first.
	if tg.OpenOrderID != nil {
		updatedTG, proceed := e.cancelRestingOpenOrderBeforeCloseLocked(ctx, tg, "manual", client, creds.AccountID, accIDPtr, nil)
		if !proceed {
			if updatedTG != nil && (!strings.EqualFold(updatedTG.Status, "open") || updatedTG.RemainingQuantity <= 0) {
				return store.TradeOrderRecord{}, fmt.Errorf("%w: trade group #%d is no longer open", ErrInvalidTradeGroupOp, tradeGroupID)
			}
			return store.TradeOrderRecord{}, fmt.Errorf("%w: failed to cancel resting opening order before closing trade group #%d", ErrBrokerRejected, tradeGroupID)
		}
		tg = updatedTG
	}

	// 2) Inspect active orders on this account and preempt/cancel any resting limit close order on tg.ID.
	activeOrders, err := e.store.ListTradeOrders(store.TradeOrderFilter{
		BrokerAccountID: accIDPtr,
		Status:          "active",
		Limit:           500,
	})
	if err != nil {
		return store.TradeOrderRecord{}, err
	}
	var restingCloses []store.TradeOrderRecord
	for _, ord := range activeOrders {
		if strings.EqualFold(ord.OrderIntent, "close") && ord.TradeGroupID != nil && *ord.TradeGroupID == tg.ID {
			restingCloses = append(restingCloses, ord)
		}
	}
	if hasNonPreemptableActiveClose(restingCloses) {
		return store.TradeOrderRecord{}, fmt.Errorf("%w: an in-flight closing order already exists for trade group #%d", ErrInvalidTradeGroupOp, tg.ID)
	}
	if len(restingCloses) > 0 {
		manualDec := engine.ExitDecision{
			Triggered:   true,
			CloseReason: "manual",
			OrderType:   opts.OrderType,
		}
		updatedTG, proceed := e.preemptRestingClosesLocked(ctx, tg.ID, restingCloses, manualDec, 0, "", true, client, creds.AccountID, accIDPtr, nowTS, nil)
		if !proceed {
			if updatedTG != nil && (!strings.EqualFold(updatedTG.Status, "open") || updatedTG.RemainingQuantity <= 0) {
				return store.TradeOrderRecord{}, fmt.Errorf("%w: trade group #%d already closed while canceling prior close order", ErrInvalidTradeGroupOp, tg.ID)
			}
			return store.TradeOrderRecord{}, fmt.Errorf("%w: failed to cancel existing resting close order for trade group #%d", ErrBrokerRejected, tg.ID)
		}
		tg = updatedTG
		if refreshedActive, aErr := e.store.ListTradeOrders(store.TradeOrderFilter{
			BrokerAccountID: accIDPtr,
			Status:          "active",
			Limit:           500,
		}); aErr == nil {
			activeOrders = refreshedActive
		}
	}

	qty := opts.Quantity
	if qty <= 0 {
		qty = tg.RemainingQuantity
	}
	if qty > tg.RemainingQuantity {
		return store.TradeOrderRecord{}, fmt.Errorf("%w: close quantity %d exceeds remaining %d", ErrInvalidTradeGroupOp, qty, tg.RemainingQuantity)
	}
	opts.Quantity = qty

	// 3) Pre-close safety valve: verify broker holds sufficient uncommitted contracts across the account.
	if !e.isReplay {
		positions, pErr := client.GetPositions(ctx, creds.AccountID)
		if pErr != nil {
			return store.TradeOrderRecord{}, fmt.Errorf("%w: pre-close position check failed: %v", ErrBrokerRejected, pErr)
		}
		if ok, detail := verifyBrokerHoldsTradeGroup(positions, tg, qty, activeOrders); !ok {
			return store.TradeOrderRecord{}, fmt.Errorf("%w: broker position drift prevents closing trade group #%d (%s)", ErrInvalidTradeGroupOp, tg.ID, detail)
		}
	}

	return e.submitCloseTradeGroupLocked(ctx, tg, accIDPtr, accName, creds.AccountID, client, mode, opts)
}

func computeAlignedCloseOrderPriceAndType(
	tg *store.TradeGroupRecord,
	client broker.TradingBroker,
	rawOrderType string,
	signedLimitPx float64,
) (orderType, brokerOrderType string, alignedPrice float64) {
	orderType = "limit"
	if strings.EqualFold(strings.TrimSpace(rawOrderType), "market") {
		orderType = "market"
	}
	brokerOrderType = orderType
	multiLeg := tg != nil && len(tg.Legs) > 1
	if multiLeg && orderType == "limit" {
		if signedLimitPx < 0 || tg.EntryCredit < 0 {
			brokerOrderType = "credit"
		} else {
			brokerOrderType = "debit"
		}
	}
	if orderType == "market" {
		return orderType, brokerOrderType, 0
	}
	isPenny := true
	if pp, ok := client.(broker.PennyProgramProvider); ok && tg != nil {
		if v, known := pp.IsPennyProgram(tg.Symbol); known {
			isPenny = v
		}
	}
	sym := ""
	if tg != nil {
		sym = tg.Symbol
	}
	price := math.Round(math.Abs(signedLimitPx)*100) / 100
	price = engine.AlignOptionPrice(sym, price, isPenny, multiLeg, 0)
	return orderType, brokerOrderType, price
}

func (e *Executor) submitCloseTradeGroupLocked(
	ctx context.Context,
	tg *store.TradeGroupRecord,
	accIDPtr *int64,
	accName string,
	brokerAccountNumber string,
	client broker.TradingBroker,
	mode string,
	opts CloseTradeGroupOptions,
) (store.TradeOrderRecord, error) {
	qty := opts.Quantity
	if qty <= 0 {
		qty = tg.RemainingQuantity
	}
	if qty > tg.RemainingQuantity {
		return store.TradeOrderRecord{}, fmt.Errorf("%w: close quantity %d exceeds remaining %d", ErrInvalidTradeGroupOp, qty, tg.RemainingQuantity)
	}

	orderType := "limit"
	if strings.EqualFold(strings.TrimSpace(opts.OrderType), "market") {
		orderType = "market"
	}
	if orderType == "limit" && math.Abs(opts.LimitPrice) <= 0 {
		return store.TradeOrderRecord{}, fmt.Errorf("%w: limit_price must be > 0 for limit close orders", ErrInvalidTradeGroupOp)
	}
	duration := "day"
	if strings.EqualFold(strings.TrimSpace(opts.Duration), "gtc") {
		duration = "gtc"
	}

	brokerLegs := make([]broker.OrderLeg, 0, len(tg.Legs))
	orderLegs := make([]store.SignalLegRecord, 0, len(tg.Legs))
	for _, l := range tg.Legs {
		legQty := l.Quantity
		if legQty < 1 {
			legQty = 1
		}
		closeAction := "buy_to_close"
		if strings.EqualFold(strings.TrimSpace(l.Action), "buy") || strings.EqualFold(strings.TrimSpace(l.Action), "buy_to_open") {
			closeAction = "sell_to_close"
		}
		brokerLegs = append(brokerLegs, broker.OrderLeg{
			Action:       closeAction,
			OptionSymbol: l.ContractSymbol,
			Quantity:     legQty * qty,
		})
		lCopy := l
		lCopy.Action = closeAction
		orderLegs = append(orderLegs, lCopy)
	}

	class := "option"
	if len(brokerLegs) > 1 {
		class = "multileg"
	}
	_, brokerOrderType, price := computeAlignedCloseOrderPriceAndType(tg, client, opts.OrderType, opts.LimitPrice)
	if len(brokerLegs) <= 1 && orderType == "limit" {
		brokerOrderType = "limit"
	}

	clientTag := nextClientTag(e.now())
	req := broker.OrderRequest{
		Symbol:    strings.ToUpper(strings.TrimSpace(tg.Symbol)),
		Class:     class,
		OrderType: brokerOrderType,
		Duration:  duration,
		Price:     price,
		Tag:       clientTag,
		Legs:      brokerLegs,
	}

	tgIDCopy := tg.ID
	triggerSource := strings.TrimSpace(opts.TriggerSource)
	if triggerSource == "" {
		triggerSource = "manual"
	}

	orderRec := store.TradeOrderRecord{
		StrategyID:        tg.StrategyID,
		StrategyName:      tg.StrategyName,
		BrokerAccountID:   accIDPtr,
		BrokerAccountName: accName,
		ClientTag:         clientTag,
		Mode:              mode,
		Symbol:            tg.Symbol,
		Structure:         tg.Structure,
		Expiration:        tg.Expiration,
		Legs:              orderLegs,
		ContractKey:       tg.ContractKey,
		Quantity:          qty,
		OrderType:         brokerOrderType,
		Duration:          duration,
		LimitPrice:        price,
		InitialLimitPrice: price,
		Status:            "submitting",
		TriggerSource:     triggerSource,
		OrderIntent:       "close",
		TradeGroupID:      &tgIDCopy,
	}

	createdOrder, err := e.store.CreateTradeOrder(orderRec)
	if err != nil {
		return store.TradeOrderRecord{}, err
	}

	resp, placeErr := client.PlaceOrder(ctx, brokerAccountNumber, req)
	if placeErr != nil {
		_ = e.store.UpdateTradeOrderSubmission(createdOrder.ID, "", "rejected", placeErr.Error())
		return store.TradeOrderRecord{}, fmt.Errorf("%w: %v", ErrBrokerRejected, placeErr)
	}

	if err := e.store.UpdateTradeOrderSubmission(createdOrder.ID, resp.ID, "open", ""); err != nil {
		return store.TradeOrderRecord{}, err
	}
	if updated, gErr := e.store.GetTradeOrder(createdOrder.ID); gErr == nil && updated != nil {
		return *updated, nil
	}
	createdOrder.BrokerOrderID = resp.ID
	createdOrder.Status = "open"
	return createdOrder, nil
}

// MarkTradeGroup manually marks an open TradeGroup as closed, expired, or assigned without placing a broker order.
func (e *Executor) MarkTradeGroup(tradeGroupID int64, input MarkTradeGroupInput) (store.TradeGroupRecord, error) {
	tg, err := e.store.GetTradeGroup(tradeGroupID)
	if err != nil {
		return store.TradeGroupRecord{}, err
	}
	if tg == nil {
		return store.TradeGroupRecord{}, store.ErrNotFound
	}
	if !strings.EqualFold(tg.Status, "open") || tg.RemainingQuantity <= 0 {
		return store.TradeGroupRecord{}, fmt.Errorf("%w: trade group #%d is already closed", ErrInvalidTradeGroupOp, tg.ID)
	}

	status := strings.ToLower(strings.TrimSpace(input.Status))
	var closeReason string
	switch status {
	case "closed":
		closeReason = "manual_close"
	case "expired":
		closeReason = "expired"
	case "assigned":
		closeReason = "assigned"
	default:
		return store.TradeGroupRecord{}, fmt.Errorf("%w: status must be 'closed', 'expired', or 'assigned'", ErrInvalidTradeGroupOp)
	}

	qty := input.Quantity
	if qty <= 0 {
		qty = tg.RemainingQuantity
	}
	if qty > tg.RemainingQuantity {
		return store.TradeGroupRecord{}, fmt.Errorf("%w: quantity %d exceeds remaining %d", ErrInvalidTradeGroupOp, qty, tg.RemainingQuantity)
	}

	closeCost := math.Max(0, input.ClosePrice)
	if status == "expired" {
		closeCost = 0
	} else if tg.EntryCredit < 0 {
		closeCost = -closeCost
	}

	tg.RealizedPL = roundMoney(tg.RealizedPL + (tg.EntryCredit-closeCost)*100.0*float64(qty))
	prevRemaining := tg.RemainingQuantity
	tg.RemainingQuantity -= qty
	if prevRemaining > 0 && tg.Collateral > 0 {
		tg.Collateral = tg.Collateral * (float64(tg.RemainingQuantity) / float64(prevRemaining))
	}
	if strings.TrimSpace(input.Notes) != "" {
		tg.Notes = strings.TrimSpace(input.Notes)
	}
	if tg.RemainingQuantity <= 0 {
		tg.RemainingQuantity = 0
		tg.Collateral = 0
		tg.Status = status
		tg.CloseReason = closeReason
		nowTS := e.now().UTC().Format(time.RFC3339)
		tg.ClosedAt = &nowTS
	}

	return e.store.UpdateTradeGroup(*tg)
}

// ClaimBrokerPosition creates an open local TradeGroup from an unattributed broker position.
func (e *Executor) ClaimBrokerPosition(brokerAccountID int64, input ClaimPositionInput) (store.TradeGroupRecord, error) {
	if e.liveStore == nil {
		return store.TradeGroupRecord{}, store.ErrNotFound
	}
	acc, err := e.liveStore.GetBrokerAccount(brokerAccountID)
	if err != nil {
		return store.TradeGroupRecord{}, err
	}
	if acc == nil {
		return store.TradeGroupRecord{}, store.ErrNotFound
	}
	if len(input.Legs) == 0 {
		return store.TradeGroupRecord{}, ErrNoLegs
	}
	qty := input.Quantity
	if qty < 1 {
		return store.TradeGroupRecord{}, fmt.Errorf("%w: quantity must be at least 1", ErrInvalidTradeGroupOp)
	}

	stratName := "Manual"
	if input.StrategyID != nil {
		st, err := e.store.GetStrategy(*input.StrategyID)
		if err != nil {
			return store.TradeGroupRecord{}, err
		}
		if st == nil {
			return store.TradeGroupRecord{}, fmt.Errorf("strategy %d: %w", *input.StrategyID, store.ErrNotFound)
		}
		stratName = st.Name
	}

	structure := strings.TrimSpace(input.Structure)
	if structure == "" {
		structure = "csp"
	}
	symbol := strings.ToUpper(strings.TrimSpace(input.Symbol))
	if symbol == "" {
		symbol = strings.ToUpper(strings.TrimSpace(input.Legs[0].ContractSymbol))
	}

	accID := acc.ID
	return e.store.CreateTradeGroup(store.TradeGroupRecord{
		BrokerAccountID:   &accID,
		BrokerAccountName: acc.Name,
		StrategyID:        input.StrategyID,
		StrategyName:      stratName,
		Symbol:            symbol,
		Structure:         structure,
		Expiration:        strings.TrimSpace(input.Expiration),
		Legs:              input.Legs,
		ContractKey:       contractSignature(input.Legs),
		OpenQuantity:      qty,
		RemainingQuantity: qty,
		EntryCredit:       input.EntryCredit,
		Collateral:        input.Collateral,
		Status:            "open",
		Source:            "claimed",
		Notes:             strings.TrimSpace(input.Notes),
		OpenedAt:          e.now().UTC().Format(time.RFC3339),
	})
}

// ReconcileAccount compares open local TradeGroups against live broker option positions for an account.
func (e *Executor) ReconcileAccount(ctx context.Context, brokerAccountID int64) (AccountReconciliation, error) {
	portfolio, err := e.GetAccountPortfolio(ctx, brokerAccountID)
	if err != nil {
		return AccountReconciliation{}, err
	}

	groups, err := e.store.ListTradeGroups(store.TradeGroupFilter{
		BrokerAccountID: &brokerAccountID,
		Status:          "open",
		Limit:           500,
	})
	if err != nil {
		return AccountReconciliation{}, err
	}

	type localAgg struct {
		qty  int
		refs []ReconciliationGroupRef
	}
	localByContract := make(map[string]*localAgg)
	for _, tg := range groups {
		if tg.RemainingQuantity <= 0 {
			continue
		}
		for _, leg := range tg.Legs {
			contract := normalizeOCCContract(leg.ContractSymbol)
			if contract == "" {
				continue
			}
			legRatio := leg.Quantity
			if legRatio < 1 {
				legRatio = 1
			}
			signedQty := legRatio * tg.RemainingQuantity
			act := strings.ToLower(strings.TrimSpace(leg.Action))
			if act == "sell" || act == "sell_to_open" {
				signedQty = -signedQty
			}

			agg, ok := localByContract[contract]
			if !ok {
				agg = &localAgg{}
				localByContract[contract] = agg
			}
			agg.qty += signedQty
			agg.refs = append(agg.refs, ReconciliationGroupRef{
				TradeGroupID:      tg.ID,
				StrategyName:      tg.StrategyName,
				Structure:         tg.Structure,
				RemainingQuantity: tg.RemainingQuantity,
				SignedLegQty:      signedQty,
			})
		}
	}

	brokerByContract := make(map[string]int)
	for _, pos := range portfolio.Positions {
		if !isOCCOptionSymbol(pos.Symbol) {
			continue
		}
		contract := normalizeOCCContract(pos.Symbol)
		brokerByContract[contract] += int(math.Round(pos.Quantity))
	}

	allContractsMap := make(map[string]struct{}, len(localByContract)+len(brokerByContract))
	for c := range localByContract {
		allContractsMap[c] = struct{}{}
	}
	for c := range brokerByContract {
		allContractsMap[c] = struct{}{}
	}
	contracts := make([]string, 0, len(allContractsMap))
	for c := range allContractsMap {
		contracts = append(contracts, c)
	}
	sort.Strings(contracts)

	items := make([]ReconciliationItem, 0, len(contracts))
	driftCount := 0
	matchedCount := 0
	for _, contract := range contracts {
		var localQty int
		refs := []ReconciliationGroupRef{}
		if agg, ok := localByContract[contract]; ok {
			localQty = agg.qty
			refs = agg.refs
		}
		brokerQty := brokerByContract[contract]
		delta := brokerQty - localQty
		status := classifyReconciliationStatus(localQty, brokerQty)
		if status == "matched" {
			matchedCount++
		} else {
			driftCount++
		}
		items = append(items, ReconciliationItem{
			ContractSymbol: contract,
			LocalQty:       localQty,
			BrokerQty:      brokerQty,
			Delta:          delta,
			Status:         status,
			TradeGroups:    refs,
		})
	}

	return AccountReconciliation{
		BrokerAccountID: brokerAccountID,
		Synced:          driftCount == 0,
		DriftCount:      driftCount,
		MatchedCount:    matchedCount,
		Items:           items,
		FetchedAt:       portfolio.FetchedAt,
	}, nil
}

func classifyReconciliationStatus(localQty, brokerQty int) string {
	if localQty == brokerQty {
		return "matched"
	}
	if brokerQty == 0 && localQty != 0 {
		return "local_excess"
	}
	if localQty == 0 && brokerQty != 0 {
		return "broker_excess"
	}
	// Same sign: compare magnitude
	if (localQty > 0 && brokerQty > 0) || (localQty < 0 && brokerQty < 0) {
		absLocal := localQty
		if absLocal < 0 {
			absLocal = -absLocal
		}
		absBroker := brokerQty
		if absBroker < 0 {
			absBroker = -absBroker
		}
		if absLocal > absBroker {
			return "local_excess"
		}
		return "broker_excess"
	}
	return "mismatch"
}
