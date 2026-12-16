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
	"lazyoption/internal/marketclock"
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

func parseOCCExpirationDate(sym string) (string, bool) {
	norm := normalizeOCCContract(sym)
	if !occOptionSymbolRe.MatchString(norm) || len(norm) < 16 {
		return "", false
	}
	yymmdd := norm[len(norm)-15 : len(norm)-9]
	expDate := "20" + yymmdd[0:2] + "-" + yymmdd[2:4] + "-" + yymmdd[4:6]
	if _, err := time.ParseInLocation("2006-01-02", expDate, marketclock.NYLocation()); err != nil {
		return "", false
	}
	return expDate, true
}

func expirationSessionBounds(expiration string) (openT, closeT time.Time, ok bool) {
	exp := strings.TrimSpace(expiration)
	if exp == "" {
		return time.Time{}, time.Time{}, false
	}
	loc := marketclock.NYLocation()
	d, err := time.ParseInLocation("2006-01-02", exp, loc)
	if err != nil {
		return time.Time{}, time.Time{}, false
	}
	if sOpen, sClose, isTrading := marketclock.SessionBounds(d); isTrading {
		return sOpen, sClose, true
	}
	return time.Date(d.Year(), d.Month(), d.Day(), 9, 30, 0, 0, loc),
		time.Date(d.Year(), d.Month(), d.Day(), 16, 0, 0, 0, loc),
		true
}

func legExpirationDate(leg store.SignalLegRecord, groupExpiration string) string {
	if exp := strings.TrimSpace(leg.Expiration); exp != "" {
		return exp
	}
	if occExp, ok := parseOCCExpirationDate(leg.ContractSymbol); ok {
		return occExp
	}
	return strings.TrimSpace(groupExpiration)
}

func tradeGroupMaxExpiration(tg store.TradeGroupRecord) string {
	maxExp := ""
	for _, leg := range tg.Legs {
		exp := legExpirationDate(leg, tg.Expiration)
		if exp > maxExp {
			maxExp = exp
		}
	}
	if maxExp != "" {
		return maxExp
	}
	return strings.TrimSpace(tg.Expiration)
}

func isOCCContractExpired(contractSymbol string, now time.Time) bool {
	expDate, ok := parseOCCExpirationDate(contractSymbol)
	if !ok {
		return false
	}
	return isTradeGroupExpired(expDate, now)
}

func isTradeGroupExpired(expiration string, now time.Time) bool {
	_, expClose, ok := expirationSessionBounds(expiration)
	if !ok {
		return false
	}
	return !now.Before(expClose)
}

func isTradeGroupReadyForLiveSettlement(expiration string, now time.Time) (time.Time, bool) {
	_, expClose, ok := expirationSessionBounds(expiration)
	if !ok {
		return time.Time{}, false
	}
	return expClose, !now.Before(expClose.Add(time.Minute))
}

func activeTradeGroupLegsAt(tg *store.TradeGroupRecord, now time.Time) []store.SignalLegRecord {
	if tg == nil || len(tg.Legs) == 0 {
		return nil
	}
	maxExp := tradeGroupMaxExpiration(*tg)
	if now.IsZero() || maxExp == "" || isTradeGroupExpired(maxExp, now) {
		return tg.Legs
	}
	out := make([]store.SignalLegRecord, 0, len(tg.Legs))
	for _, leg := range tg.Legs {
		legExp := legExpirationDate(leg, tg.Expiration)
		if legExp != "" && isTradeGroupExpired(legExp, now) {
			continue
		}
		out = append(out, leg)
	}
	return out
}

func sessionsOpenedAfter(afterTime, now time.Time) int {
	loc := marketclock.NYLocation()
	curET := afterTime.In(loc)
	endET := now.In(loc)
	d := time.Date(curET.Year(), curET.Month(), curET.Day(), 12, 0, 0, 0, loc).AddDate(0, 0, 1)
	endDay := time.Date(endET.Year(), endET.Month(), endET.Day(), 12, 0, 0, 0, loc)
	count := 0
	for !d.After(endDay) {
		if openT, _, isTrading := marketclock.SessionBounds(d); isTrading {
			if !now.Before(openT) {
				count++
			}
		}
		d = d.AddDate(0, 0, 1)
		if count > 5 {
			break
		}
	}
	return count
}

func resolveExpirationCloseSpot(ctx context.Context, mdClient broker.MarketDataProvider, symbol, expDate string, now time.Time) float64 {
	if mdClient == nil {
		return 0
	}
	sym := strings.ToUpper(strings.TrimSpace(symbol))
	if sym == "" {
		return 0
	}
	expOpen, expClose, hasBounds := expirationSessionBounds(expDate)
	usp, hasSnap := mdClient.(broker.UnderlyingSnapshotProvider)
	ibp, hasBars := mdClient.(broker.IntradayBarProvider)

	lastRegularBarClose := func() float64 {
		if !hasBars || !hasBounds {
			return 0
		}
		bars, err := ibp.GetIntradayBars(ctx, sym, expOpen, expClose)
		if err != nil || len(bars) == 0 {
			return 0
		}
		for i := len(bars) - 1; i >= 0; i-- {
			b := bars[i]
			if !b.Timestamp.IsZero() && (b.Timestamp.Before(expOpen) || !b.Timestamp.Before(expClose)) {
				continue
			}
			if b.Close > 0 {
				return b.Close
			}
		}
		return 0
	}

	// Case 1: Settling on expiration day within 30 minutes after regular session close.
	if hasBounds && !now.Before(expClose) && !now.After(expClose.Add(30*time.Minute)) {
		var snapPrice float64
		if hasSnap {
			if snaps, err := usp.GetUnderlyingSnapshots(ctx, []string{sym}); err == nil {
				if snap, ok := snaps[sym]; ok {
					if snap.SessionClose > 0 {
						return snap.SessionClose
					}
					snapPrice = snap.Price
				}
			}
		}
		if barClose := lastRegularBarClose(); barClose > 0 {
			return barClose
		}
		if snapPrice > 0 {
			return snapPrice
		}
		if quotes, err := mdClient.GetQuotes(ctx, []string{sym}); err == nil {
			if px := quotes[sym]; px > 0 {
				return px
			}
		}
		return 0
	}

	// Case 2: Catching up later (late night, weekend, or subsequent trading day such as Monday morning).
	if barClose := lastRegularBarClose(); barClose > 0 {
		return barClose
	}
	if hasSnap && hasBounds {
		if snaps, err := usp.GetUnderlyingSnapshots(ctx, []string{sym}); err == nil {
			if snap, ok := snaps[sym]; ok {
				sessionsSince := sessionsOpenedAfter(expClose, now)
				if sessionsSince == 0 && snap.SessionClose > 0 {
					return snap.SessionClose
				}
				if sessionsSince == 1 && snap.PriorClose > 0 {
					return snap.PriorClose
				}
			}
		}
	}
	if quotes, err := mdClient.GetQuotes(ctx, []string{sym}); err == nil {
		if px := quotes[sym]; px > 0 {
			return px
		}
	}
	return 0
}

// hasUnpairedITMShortLeg mirrors sim.Broker's settlement pairing rules: paired vertical/condor wings
// and all long option legs settle as "expired" (assigned=false); only net-unpaired ITM short legs
// settle as "assigned" (assigned=true).
func hasUnpairedITMShortLeg(legs []store.SignalLegRecord, groupExpiration, symbol string, spotBySymExp map[string]float64) bool {
	type bucketKey struct {
		exp     string
		optType string
	}
	type legUnit struct {
		strike float64
		symbol string
		rem    int
	}
	shortsByBucket := make(map[bucketKey][]*legUnit)
	longsByBucket := make(map[bucketKey][]*legUnit)
	var keys []bucketKey
	seenKey := make(map[bucketKey]bool)

	for _, leg := range legs {
		optType := strings.ToLower(strings.TrimSpace(leg.OptionType))
		if optType != "put" && optType != "call" {
			continue
		}
		exp := legExpirationDate(leg, groupExpiration)
		bk := bucketKey{exp: exp, optType: optType}
		if !seenKey[bk] {
			seenKey[bk] = true
			keys = append(keys, bk)
		}
		qty := leg.Quantity
		if qty < 1 {
			qty = 1
		}
		u := &legUnit{
			strike: leg.Strike,
			symbol: normalizeOCCContract(leg.ContractSymbol),
			rem:    qty,
		}
		if isShortOpeningLegAction(leg.Action) {
			shortsByBucket[bk] = append(shortsByBucket[bk], u)
		} else {
			longsByBucket[bk] = append(longsByBucket[bk], u)
		}
	}

	sortUnits := func(units []*legUnit, optType string) {
		sort.Slice(units, func(i, j int) bool {
			if units[i].strike != units[j].strike {
				if optType == "put" {
					return units[i].strike > units[j].strike
				}
				return units[i].strike < units[j].strike
			}
			return units[i].symbol < units[j].symbol
		})
	}

	sym := strings.ToUpper(strings.TrimSpace(symbol))
	for _, bk := range keys {
		shorts := shortsByBucket[bk]
		if len(shorts) == 0 {
			continue
		}
		longs := longsByBucket[bk]
		sortUnits(shorts, bk.optType)
		sortUnits(longs, bk.optType)

		pairFn := func(sh, lg *legUnit) {
			paired := sh.rem
			if lg.rem < paired {
				paired = lg.rem
			}
			if paired > 0 {
				sh.rem -= paired
				lg.rem -= paired
			}
		}
		// 1) Credit-spread pairs first, matching sim.Broker.
		for _, sh := range shorts {
			for _, lg := range longs {
				if sh.rem == 0 || lg.rem == 0 {
					continue
				}
				isCredit := (bk.optType == "put" && sh.strike > lg.strike) ||
					(bk.optType == "call" && lg.strike > sh.strike)
				if isCredit {
					pairFn(sh, lg)
				}
			}
		}
		// 2) Debit-spread (or equal-strike) pairs next.
		for _, sh := range shorts {
			for _, lg := range longs {
				if sh.rem == 0 || lg.rem == 0 {
					continue
				}
				pairFn(sh, lg)
			}
		}

		spot := spotBySymExp[sym+"|"+bk.exp]
		for _, sh := range shorts {
			if sh.rem > 0 && optionIntrinsicPrice(bk.optType, sh.strike, spot) > 0 {
				return true
			}
		}
	}
	return false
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

	var activeOrderIDs map[int64]bool
	var activeGroupIDs map[int64]bool
	if !hasSettlement {
		if activeOrders, aErr := st.ListTradeOrders(store.TradeOrderFilter{
			BrokerAccountID: brokerAccountID,
			Status:          "active",
			Limit:           500,
		}); aErr == nil && len(activeOrders) > 0 {
			activeOrderIDs = make(map[int64]bool, len(activeOrders))
			activeGroupIDs = make(map[int64]bool, len(activeOrders))
			for _, ord := range activeOrders {
				if brokerAccountID != nil && ord.BrokerAccountID != nil && *ord.BrokerAccountID != *brokerAccountID {
					continue
				}
				activeOrderIDs[ord.ID] = true
				if ord.TradeGroupID != nil {
					activeGroupIDs[*ord.TradeGroupID] = true
				}
			}
		}
	}

	var candidates []store.TradeGroupRecord
	for _, tg := range openGroups {
		if tg.RemainingQuantity <= 0 || len(tg.Legs) == 0 {
			continue
		}
		maxExp := tradeGroupMaxExpiration(tg)
		if hasSettlement {
			if isTradeGroupExpired(maxExp, now) {
				candidates = append(candidates, tg)
			}
			continue
		}
		expClose, ready := isTradeGroupReadyForLiveSettlement(maxExp, now)
		if !ready {
			continue
		}
		hasWorkingOrder := activeGroupIDs[tg.ID] || (tg.OpenOrderID != nil && activeOrderIDs[*tg.OpenOrderID])
		if hasWorkingOrder && now.Before(expClose.Add(15*time.Minute)) {
			continue
		}
		candidates = append(candidates, tg)
	}
	if len(candidates) == 0 {
		return 0, nil
	}

	// For live/paper brokers without SettlementInfo, resolve a MarketDataProvider once
	// and fetch the exact regular-session closing spot on each expired leg's expiration date
	// without waiting for overnight OCC/broker position purging.
	spotBySymExp := make(map[string]float64)
	if !hasSettlement {
		var mdClient broker.MarketDataProvider
		if _, creds, aErr := e.resolveAccount(brokerAccountID); aErr == nil {
			mdClient, _ = e.ResolveMarketData(e.resolveMarketDataCredentials(creds))
		}
		if mdClient == nil {
			if mdp, ok := client.(broker.MarketDataProvider); ok {
				mdClient = mdp
			}
		}
		if mdClient != nil {
			for _, tg := range candidates {
				sym := strings.ToUpper(strings.TrimSpace(tg.Symbol))
				if sym == "" {
					continue
				}
				for _, leg := range tg.Legs {
					exp := legExpirationDate(leg, tg.Expiration)
					if exp == "" {
						continue
					}
					key := sym + "|" + exp
					if _, seen := spotBySymExp[key]; !seen {
						spotBySymExp[key] = resolveExpirationCloseSpot(ctx, mdClient, sym, exp, now)
					}
				}
			}
		}
	}

	updated := 0
	for _, tg := range candidates {
		sym := strings.ToUpper(strings.TrimSpace(tg.Symbol))
		var assigned bool
		var settledAt time.Time
		legSpots := make(map[string]float64, len(tg.Legs))

		if hasSettlement {
			anySettled := false
			allHaveSpot := true
			for _, leg := range tg.Legs {
				s, asgn, sat, ok := sp.SettlementInfo(leg.ContractSymbol)
				if !ok || s <= 0 {
					allHaveSpot = false
					continue
				}
				anySettled = true
				exp := legExpirationDate(leg, tg.Expiration)
				legSpots[sym+"|"+exp] = s
				if asgn {
					assigned = true
				}
				if sat.After(settledAt) {
					settledAt = sat
				}
			}
			if !anySettled || !allHaveSpot {
				continue
			}
		} else {
			if sym == "" {
				continue
			}
			allHaveSpot := true
			for _, leg := range tg.Legs {
				exp := legExpirationDate(leg, tg.Expiration)
				key := sym + "|" + exp
				if spotBySymExp[key] <= 0 {
					allHaveSpot = false
					break
				}
				legSpots[key] = spotBySymExp[key]
			}
			if !allHaveSpot {
				continue
			}
			assigned = hasUnpairedITMShortLeg(tg.Legs, tg.Expiration, sym, legSpots)
		}

		settleCloseCost := 0.0
		for _, leg := range tg.Legs {
			legQty := leg.Quantity
			if legQty < 1 {
				legQty = 1
			}
			exp := legExpirationDate(leg, tg.Expiration)
			spot := legSpots[sym+"|"+exp]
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

// SettleExpiredPositions runs a forced broker order sync (absorbing any last-second fills)
// followed by immediate expiration/assignment settlement for every account holding expired open TradeGroups.
func (e *Executor) SettleExpiredPositions(ctx context.Context) (int, error) {
	now := e.now()
	openGroups, err := e.store.ListTradeGroups(store.TradeGroupFilter{
		Status: "open",
		Limit:  500,
	})
	if err != nil || len(openGroups) == 0 {
		return 0, err
	}

	accountIDs := make(map[int64]bool)
	hasNilAccount := false
	for _, tg := range openGroups {
		if tg.RemainingQuantity <= 0 || len(tg.Legs) == 0 {
			continue
		}
		maxExp := tradeGroupMaxExpiration(tg)
		if e.isReplay {
			if !isTradeGroupExpired(maxExp, now) {
				continue
			}
		} else {
			if _, ready := isTradeGroupReadyForLiveSettlement(maxExp, now); !ready {
				continue
			}
		}
		if tg.BrokerAccountID != nil {
			accountIDs[*tg.BrokerAccountID] = true
		} else {
			hasNilAccount = true
		}
	}
	if len(accountIDs) == 0 && !hasNilAccount {
		return 0, nil
	}

	totalUpdated := 0
	var lastErr error
	nowTS := now.UTC().Format(time.RFC3339)

	if hasNilAccount {
		func() {
			unlock := e.lockAccount(nil)
			defer unlock()
			_, creds, rErr := e.resolveAccount(nil)
			if rErr != nil {
				lastErr = rErr
				return
			}
			client, _, bErr := e.ResolveTradingBroker(creds)
			if bErr != nil {
				lastErr = bErr
				return
			}
			n, sErr := e.syncOrdersWithBroker(ctx, client, creds.AccountID, nil, nowTS)
			totalUpdated += n
			if sErr != nil {
				lastErr = sErr
			}
		}()
	}

	for accID := range accountIDs {
		if ctx.Err() != nil {
			return totalUpdated, ctx.Err()
		}
		idCopy := accID
		func() {
			unlock := e.lockAccount(&idCopy)
			defer unlock()
			_, creds, rErr := e.resolveAccount(&idCopy)
			if rErr != nil {
				lastErr = rErr
				return
			}
			client, _, bErr := e.ResolveTradingBroker(creds)
			if bErr != nil {
				lastErr = bErr
				return
			}
			n, sErr := e.syncOrdersWithBroker(ctx, client, creds.AccountID, &idCopy, nowTS)
			totalUpdated += n
			if sErr != nil {
				lastErr = sErr
			}
		}()
	}
	return totalUpdated, lastErr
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
		if ok, detail := verifyBrokerHoldsTradeGroupAt(positions, tg, qty, activeOrders, e.now()); !ok {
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
	return computeAlignedCloseOrderPriceAndTypeAt(tg, client, rawOrderType, signedLimitPx, time.Time{})
}

func computeAlignedCloseOrderPriceAndTypeAt(
	tg *store.TradeGroupRecord,
	client broker.TradingBroker,
	rawOrderType string,
	signedLimitPx float64,
	now time.Time,
) (orderType, brokerOrderType string, alignedPrice float64) {
	orderType = "limit"
	if strings.EqualFold(strings.TrimSpace(rawOrderType), "market") {
		orderType = "market"
	}
	brokerOrderType = orderType
	effLegs := activeTradeGroupLegsAt(tg, now)
	multiLeg := len(effLegs) > 1
	if multiLeg && orderType == "limit" {
		if signedLimitPx < 0 || (tg != nil && tg.EntryCredit < 0) {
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
	minInc := 0.0
	if tg != nil {
		sym = tg.Symbol
		if !multiLeg && len(effLegs) == 1 && effLegs[0].MinPriceIncrement > 0 {
			minInc = effLegs[0].MinPriceIncrement
			if minInc > 0.01+1e-6 {
				isPenny = false
			}
		}
	}
	price := math.Round(math.Abs(signedLimitPx)*100) / 100
	price = engine.AlignOptionPrice(sym, price, isPenny, multiLeg, minInc)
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

	now := e.now()
	maxExp := tradeGroupMaxExpiration(*tg)
	skipExpiredNearLegs := maxExp != "" && !isTradeGroupExpired(maxExp, now)

	brokerLegs := make([]broker.OrderLeg, 0, len(tg.Legs))
	orderLegs := make([]store.SignalLegRecord, 0, len(tg.Legs))
	for _, l := range tg.Legs {
		if skipExpiredNearLegs {
			legExp := legExpirationDate(l, tg.Expiration)
			if legExp != "" && isTradeGroupExpired(legExp, now) {
				continue
			}
		}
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
	_, brokerOrderType, price := computeAlignedCloseOrderPriceAndTypeAt(tg, client, opts.OrderType, opts.LimitPrice, now)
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

	now := e.now()
	type localAgg struct {
		qty  int
		refs []ReconciliationGroupRef
	}
	localByContract := make(map[string]*localAgg)
	for _, tg := range groups {
		if tg.RemainingQuantity <= 0 {
			continue
		}
		for _, leg := range activeTradeGroupLegsAt(&tg, now) {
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
		qty := int(math.Round(pos.Quantity))
		if qty == 0 {
			continue
		}
		// Skip already-expired OCC option remnants still lingering in broker /v2/positions
		// overnight after LazyOption has settled the local TradeGroup (localQty == 0).
		if localByContract[contract] == nil && isOCCContractExpired(contract, now) {
			continue
		}
		brokerByContract[contract] += qty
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
