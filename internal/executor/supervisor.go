package executor

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"lazyoption/internal/broker"
	"lazyoption/internal/engine"
	"lazyoption/internal/marketclock"
	"lazyoption/internal/store"
)

// SuperviseResult summarizes a single pass of the order supervisor.
type SuperviseResult struct {
	Checked           int `json:"checked"`
	Updated           int `json:"updated"`
	Canceled          int `json:"canceled"`
	FallbackSubmitted int `json:"fallback_submitted,omitempty"`
	ExitsTriggered    int `json:"exits_triggered"`
	DriftBlocked      int `json:"drift_blocked"`
	Errors            int `json:"errors"`
}

// SuperviseOpenOrders inspects all open orders, syncs broker status first (double-fill guard),
// and cancels unfilled orders past their strategy TTL (cancel_after_min).
func (e *Executor) SuperviseOpenOrders(ctx context.Context) (SuperviseResult, error) {
	var res SuperviseResult

	openOrders, err := e.store.ListTradeOrders(store.TradeOrderFilter{
		Status: "active",
		Limit:  200,
	})
	if err != nil {
		return res, err
	}
	if len(openOrders) == 0 {
		return res, nil
	}

	grouped := make(map[int64][]store.TradeOrderRecord)
	for _, ord := range openOrders {
		var key int64
		if ord.BrokerAccountID != nil {
			key = *ord.BrokerAccountID
		}
		grouped[key] = append(grouped[key], ord)
	}

	now := e.now()
	nowTS := now.UTC().Format(time.RFC3339)

	for _, orders := range grouped {
		if ctx.Err() != nil {
			return res, ctx.Err()
		}

		var accIDPtr *int64
		if orders[0].BrokerAccountID != nil {
			idCopy := *orders[0].BrokerAccountID
			accIDPtr = &idCopy
		}

		func() {
			unlock := e.lockAccount(accIDPtr)
			defer unlock()

			_, creds, err := e.resolveAccount(accIDPtr)
			if err != nil {
				res.Errors++
				log.Printf("supervisor: resolve account credentials failed: %v", err)
				return
			}
			client, _, err := e.ResolveTradingBroker(creds)
			if err != nil {
				res.Errors++
				log.Printf("supervisor: resolve trading broker failed: %v", err)
				return
			}

			// Double-fill guard: reconcile broker order statuses before any cancel.
			synced, err := e.syncOrdersWithBroker(ctx, client, creds.AccountID, accIDPtr, nowTS)
			if err != nil {
				res.Errors++
				log.Printf("supervisor: pre-check order sync failed: %v", err)
				return
			}
			res.Updated += synced

			for _, item := range orders {
				if ctx.Err() != nil {
					return
				}

				ord, err := e.store.GetTradeOrder(item.ID)
				if err != nil || ord == nil {
					continue
				}
				isOpen := strings.EqualFold(ord.Status, "open")
				isPartiallyFilled := strings.EqualFold(ord.Status, "partially_filled")
				if (!isOpen && !isPartiallyFilled) || strings.TrimSpace(ord.BrokerOrderID) == "" {
					continue
				}
				// Entry.CancelAfterMin applies only to opening orders, never to close/exit orders.
				if strings.EqualFold(ord.OrderIntent, "close") {
					continue
				}
				if ord.StrategyID == nil {
					continue
				}
				strat, err := e.store.GetStrategy(*ord.StrategyID)
				if err != nil || strat == nil {
					continue
				}

				res.Checked++

				createdAt, hasCreatedAt := parseOrderTimestamp(ord.CreatedAt)

				// Order TTL auto-cancel check (async pending_cancel + immediate sync).
				if strat.Spec.Entry.CancelAfterMin > 0 && hasCreatedAt {
					ttl := time.Duration(strat.Spec.Entry.CancelAfterMin) * time.Minute
					if now.Sub(createdAt) >= ttl {
						if err := client.CancelOrder(ctx, creds.AccountID, ord.BrokerOrderID); err != nil {
							_, _ = e.syncOrdersWithBroker(ctx, client, creds.AccountID, accIDPtr, nowTS)
							res.Errors++
							log.Printf("supervisor: cancel expired order #%d (%s) failed: %v", ord.ID, ord.BrokerOrderID, err)
							continue
						}
						if err := e.store.UpdateTradeOrderStatus(ord.ID, "pending_cancel", ord.FilledQuantity, ord.AvgFillPrice, "auto-canceled: order TTL expired", "", nil); err != nil {
							res.Errors++
							log.Printf("supervisor: update pending_cancel order #%d status failed: %v", ord.ID, err)
							continue
						}
						if _, sErr := e.syncOrdersWithBroker(ctx, client, creds.AccountID, accIDPtr, nowTS); sErr != nil {
							log.Printf("supervisor: post-TTL-cancel sync for order #%d failed (will retry): %v", ord.ID, sErr)
						}
						res.Canceled++

						// Optional TTL fallback: if the canceled limit entry still has unfilled contracts,
						// submit a market entry order for the remaining quantity (guarded against double-fill).
						if strat.Spec.Entry.FallbackToMarket && !strings.EqualFold(ord.TriggerSource, "ttl_fallback") && isUSRegularMarketHours(now) {
							updatedOrd, gErr := e.store.GetTradeOrder(ord.ID)
							if gErr == nil && updatedOrd != nil && strings.EqualFold(updatedOrd.Status, "canceled") {
								remQty := updatedOrd.Quantity - updatedOrd.FilledQuantity
								if remQty > 0 && len(updatedOrd.Legs) > 0 {
									fbLegs := make([]broker.OrderLeg, 0, len(updatedOrd.Legs))
									for _, l := range updatedOrd.Legs {
										legQty := l.Quantity
										if legQty < 1 {
											legQty = 1
										}
										fbLegs = append(fbLegs, broker.OrderLeg{
											Action:       strings.ToLower(strings.TrimSpace(l.Action)),
											OptionSymbol: l.ContractSymbol,
											Quantity:     legQty * remQty,
										})
									}
									class := "option"
									if len(fbLegs) > 1 {
										class = "multileg"
									}
									fbTag := nextClientTag(e.now())
									scale := float64(remQty) / float64(updatedOrd.Quantity)
									fbRec := store.TradeOrderRecord{
										StrategyID:        updatedOrd.StrategyID,
										StrategyName:      updatedOrd.StrategyName,
										BrokerAccountID:   updatedOrd.BrokerAccountID,
										BrokerAccountName: updatedOrd.BrokerAccountName,
										SignalID:          updatedOrd.SignalID,
										RunID:             updatedOrd.RunID,
										ClientTag:         fbTag,
										Mode:              updatedOrd.Mode,
										Symbol:            updatedOrd.Symbol,
										Structure:         updatedOrd.Structure,
										Expiration:        updatedOrd.Expiration,
										Legs:              updatedOrd.Legs,
										ContractKey:       updatedOrd.ContractKey,
										Quantity:          remQty,
										OrderType:         "market",
										Duration:          "day",
										LimitPrice:        0,
										InitialLimitPrice: 0,
										Collateral:        updatedOrd.Collateral * scale,
										MaxProfit:         updatedOrd.MaxProfit * scale,
										MaxLoss:           updatedOrd.MaxLoss * scale,
										Status:            "submitting",
										OrderIntent:       "open",
										TriggerSource:     "ttl_fallback",
									}
									createdFB, cErr := e.store.CreateTradeOrder(fbRec)
									if cErr != nil {
										res.Errors++
										log.Printf("supervisor: persist TTL fallback order for #%d failed: %v", ord.ID, cErr)
										continue
									}
									fbReq := broker.OrderRequest{
										Symbol:    strings.ToUpper(strings.TrimSpace(updatedOrd.Symbol)),
										Class:     class,
										OrderType: "market",
										Duration:  "day",
										Price:     0,
										Tag:       fbTag,
										Legs:      fbLegs,
									}
									resp, pErr := client.PlaceOrder(ctx, creds.AccountID, fbReq)
									if pErr != nil {
										_ = e.store.UpdateTradeOrderStatus(createdFB.ID, "rejected", 0, 0, fmt.Sprintf("ttl fallback market order failed: %v", pErr), "", nil)
										res.Errors++
										log.Printf("supervisor: TTL fallback PlaceOrder for #%d failed: %v", ord.ID, pErr)
										continue
									}
									if uErr := e.store.UpdateTradeOrderSubmission(createdFB.ID, resp.ID, "open", ""); uErr != nil {
										res.Errors++
										log.Printf("supervisor: update TTL fallback order #%d submitted failed: %v", createdFB.ID, uErr)
										continue
									}
									res.FallbackSubmitted++
									if _, sErr := e.syncOrdersWithBroker(ctx, client, creds.AccountID, accIDPtr, nowTS); sErr != nil {
										log.Printf("supervisor: post-TTL-fallback sync for order #%d failed: %v", createdFB.ID, sErr)
									}
								}
							}
						}
					}
				}
			}
		}()
	}

	if ctx.Err() != nil {
		return res, ctx.Err()
	}
	return res, nil
}

func isUSRegularMarketHours(t time.Time) bool {
	return marketclock.IsRegularMarketHours(t)
}

func computeLivePackageCredit(ord store.TradeOrderRecord, chain []broker.OptionContract) (liveMid, liveNatural float64, ok bool) {
	bySym := make(map[string]broker.OptionContract, len(chain))
	for _, c := range chain {
		bySym[normalizeOCCContract(c.Symbol)] = c
	}
	for _, leg := range ord.Legs {
		c, found := bySym[normalizeOCCContract(leg.ContractSymbol)]
		if !found {
			return 0, 0, false
		}
		if c.Bid < 0 || c.Ask < 0 || c.Bid > c.Ask {
			return 0, 0, false
		}
		mid := 0.0
		if c.Bid > 0 && c.Ask > 0 {
			mid = (c.Bid + c.Ask) / 2.0
		} else if c.Last > 0 {
			mid = c.Last
		}
		legQty := leg.Quantity
		if legQty < 1 {
			legQty = 1
		}
		act := strings.ToLower(strings.TrimSpace(leg.Action))
		if act == "sell" || act == "sell_to_open" || act == "sell_to_close" {
			liveMid += mid * float64(legQty)
			liveNatural += c.Bid * float64(legQty)
		} else {
			liveMid -= mid * float64(legQty)
			liveNatural -= c.Ask * float64(legQty)
		}
	}
	return liveMid, liveNatural, true
}

func computeTradeGroupCloseCost(tg store.TradeGroupRecord, chain []broker.OptionContract) (closeMid, closeNatural float64, ok bool) {
	return computeTradeGroupCloseCostAt(tg, chain, time.Time{})
}

func computeTradeGroupCloseCostAt(tg store.TradeGroupRecord, chain []broker.OptionContract, now time.Time) (closeMid, closeNatural float64, ok bool) {
	bySym := make(map[string]broker.OptionContract, len(chain))
	for _, c := range chain {
		bySym[normalizeOCCContract(c.Symbol)] = c
	}
	maxExp := tradeGroupMaxExpiration(tg)
	skipExpiredNearLegs := !now.IsZero() && maxExp != "" && !isTradeGroupExpired(maxExp, now)
	activeLegs := 0
	for _, leg := range tg.Legs {
		if skipExpiredNearLegs {
			legExp := legExpirationDate(leg, tg.Expiration)
			if legExp != "" && isTradeGroupExpired(legExp, now) {
				continue
			}
		}
		activeLegs++
		c, found := bySym[normalizeOCCContract(leg.ContractSymbol)]
		if !found {
			return 0, 0, false
		}
		if c.Bid < 0 || c.Ask < 0 || c.Bid > c.Ask {
			return 0, 0, false
		}
		legQty := leg.Quantity
		if legQty < 1 {
			legQty = 1
		}
		act := strings.ToLower(strings.TrimSpace(leg.Action))
		if act == "sell" || act == "sell_to_open" {
			// Closing a short leg = buy_to_close.
			// When Bid == 0 && Ask > 0, mid is Ask / 2.0 (do not fall back to stale Last or full Ask).
			buyMid := 0.0
			if c.Bid > 0 && c.Ask > 0 {
				buyMid = (c.Bid + c.Ask) / 2.0
			} else if c.Bid == 0 && c.Ask > 0 {
				buyMid = c.Ask / 2.0
			} else if c.Bid > 0 {
				buyMid = c.Bid
			} else if c.Last > 0 {
				buyMid = c.Last
			}
			buyNatural := c.Ask
			if buyNatural <= 0 {
				buyNatural = buyMid
			}
			closeMid += buyMid * float64(legQty)
			closeNatural += buyNatural * float64(legQty)
		} else {
			// Closing a long leg = sell_to_close.
			// When Bid == 0, there are no buyers on the book: value at $0.00
			// (do not fall back to stale Last or Ask).
			sellMid := 0.0
			if c.Bid > 0 && c.Ask > 0 {
				sellMid = (c.Bid + c.Ask) / 2.0
			} else if c.Bid > 0 {
				sellMid = c.Bid
			}
			closeMid -= sellMid * float64(legQty)
			closeNatural -= c.Bid * float64(legQty)
		}
	}
	if activeLegs == 0 {
		return 0, 0, false
	}
	// For same-expiration net credit structures (e.g. vertical credit spreads, ICs, IBs),
	// closing cost cannot mathematically be negative; stale/inverted wing quotes near expiry
	// must not inflate ProfitFraction above 100% or poison PeakProfitFrac.
	if isSameExpirationCreditTradeGroup(tg) {
		if closeMid < 0 {
			closeMid = 0
		}
		if closeNatural < 0 {
			closeNatural = 0
		}
	}
	return closeMid, closeNatural, true
}

func isSameExpirationCreditTradeGroup(tg store.TradeGroupRecord) bool {
	if tg.EntryCredit <= 0 || len(tg.Legs) == 0 {
		return false
	}
	commonExp := ""
	for _, leg := range tg.Legs {
		exp := legExpirationDate(leg, tg.Expiration)
		if exp == "" {
			return false
		}
		if commonExp == "" {
			commonExp = exp
		} else if exp != commonExp {
			return false
		}
	}
	return commonExp != ""
}

func signedCloseLimitPrice(markCost float64) float64 {
	px := math.Round(markCost*100) / 100
	if markCost < 0 {
		if px > -0.01 {
			px = -0.01
		}
		return px
	}
	if px < 0.01 {
		px = 0.01
	}
	return px
}

func (e *Executor) updatePeakProfit(tg *store.TradeGroupRecord, plFrac float64) float64 {
	e.peakProfitMu.Lock()
	if e.peakProfit == nil {
		e.peakProfit = make(map[int64]float64)
	}
	prev, ok := e.peakProfit[tg.ID]
	if !ok {
		prev = tg.PeakProfitFrac
		e.peakProfit[tg.ID] = prev
	} else if tg.PeakProfitFrac > prev {
		prev = tg.PeakProfitFrac
		e.peakProfit[tg.ID] = prev
	}
	updated := false
	if plFrac > prev {
		e.peakProfit[tg.ID] = plFrac
		prev = plFrac
		updated = true
	}
	e.peakProfitMu.Unlock()

	if updated && e.store != nil && plFrac > tg.PeakProfitFrac {
		tg.PeakProfitFrac = plFrac
		_ = e.store.UpdateTradeGroupPeakProfit(tg.ID, plFrac)
	}
	return prev
}

func (e *Executor) clearPeakProfit(groupID int64) {
	e.peakProfitMu.Lock()
	delete(e.peakProfit, groupID)
	e.peakProfitMu.Unlock()
}

func exitRulesNeedQuotes(rules []engine.ExitRuleSpec) (needsChain, needsSpot, needsDelta bool) {
	for _, r := range rules {
		switch r.Trigger.Type {
		case "profit_pct", "loss_pct", "trailing_stop", "breakeven":
			needsChain = true
		case "short_delta_gte":
			needsChain = true
			needsSpot = true
			needsDelta = true
		case "underlying_breach":
			needsSpot = true
		}
		if strings.EqualFold(r.OrderType, "limit") {
			needsChain = true
		}
	}
	return needsChain, needsSpot, needsDelta
}

func (e *Executor) evaluateTradeGroupExit(
	ctx context.Context,
	tg *store.TradeGroupRecord,
	strat *store.StrategyRecord,
	mdClient broker.MarketDataProvider,
	now time.Time,
	chainCache map[string][]broker.OptionContract,
) (engine.ExitDecision, float64, bool, string) {
	if strat == nil || len(strat.Spec.Exits) == 0 {
		return engine.ExitDecision{}, 0, false, ""
	}

	needsChain, needsSpot, needsDelta := exitRulesNeedQuotes(strat.Spec.Exits)

	maxExp := tradeGroupMaxExpiration(*tg)
	var closeMid, closeNatural float64
	var hasQuote bool
	var matchedChain []broker.OptionContract
	if needsChain && mdClient != nil && tg.Symbol != "" && maxExp != "" {
		if lookup, ok := mdClient.(broker.OptionContractLookup); ok {
			legSyms := make([]string, 0, len(tg.Legs))
			for _, leg := range tg.Legs {
				legExp := legExpirationDate(leg, tg.Expiration)
				if legExp != "" && isTradeGroupExpired(legExp, now) {
					continue
				}
				if sym := strings.TrimSpace(leg.ContractSymbol); sym != "" {
					legSyms = append(legSyms, sym)
				}
			}
			if len(legSyms) > 0 {
				fallbackExp := tg.Expiration
				if fallbackExp == "" {
					fallbackExp = maxExp
				}
				if fetched, cErr := lookup.GetOptionContracts(ctx, tg.Symbol, fallbackExp, legSyms); cErr == nil && len(fetched) > 0 {
					matchedChain = fetched
					closeMid, closeNatural, hasQuote = computeTradeGroupCloseCostAt(*tg, fetched, now)
				}
			}
		} else {
			seenExps := make(map[string]bool, len(tg.Legs))
			var activeExps []string
			for _, leg := range tg.Legs {
				legExp := legExpirationDate(leg, tg.Expiration)
				if legExp == "" || isTradeGroupExpired(legExp, now) || seenExps[legExp] {
					continue
				}
				seenExps[legExp] = true
				activeExps = append(activeExps, legExp)
			}
			if len(activeExps) == 0 && tg.Expiration != "" && !isTradeGroupExpired(tg.Expiration, now) {
				activeExps = []string{tg.Expiration}
			}
			for _, exp := range activeExps {
				cacheKey := strings.ToUpper(tg.Symbol) + "|" + exp
				chain, cached := chainCache[cacheKey]
				if !cached {
					if fetched, cErr := mdClient.GetOptionChain(ctx, tg.Symbol, exp); cErr == nil && len(fetched) > 0 {
						chain = fetched
						if chainCache != nil {
							chainCache[cacheKey] = fetched
						}
					}
				}
				if len(chain) > 0 {
					matchedChain = append(matchedChain, chain...)
				}
			}
			if len(matchedChain) > 0 {
				closeMid, closeNatural, hasQuote = computeTradeGroupCloseCostAt(*tg, matchedChain, now)
			}
		}
	}

	var spot float64
	if needsSpot && mdClient != nil && tg.Symbol != "" {
		if quotes, qErr := mdClient.GetQuotes(ctx, []string{tg.Symbol}); qErr == nil {
			spot = quotes[strings.ToUpper(tg.Symbol)]
			if spot == 0 {
				spot = quotes[tg.Symbol]
			}
		}
	}

	var maxShortAbsDelta float64
	if needsDelta && spot > 0 && len(matchedChain) > 0 {
		rawBySym := make(map[string]broker.OptionContract, len(matchedChain))
		for _, c := range matchedChain {
			rawBySym[normalizeOCCContract(c.Symbol)] = c
		}
		for _, leg := range tg.Legs {
			if !isShortOpeningLegAction(leg.Action) {
				continue
			}
			legExp := legExpirationDate(leg, tg.Expiration)
			if legExp == "" || isTradeGroupExpired(legExp, now) {
				continue
			}
			c, ok := rawBySym[normalizeOCCContract(leg.ContractSymbol)]
			if !ok {
				continue
			}
			tYears, err := engine.TimeToExpirationYears(legExp, now)
			if err != nil || tYears <= 0 {
				continue
			}
			dteForRate := 0
			if d, dErr := engine.DaysToExpiration(legExp, now); dErr == nil {
				dteForRate = d
			}
			enriched := engine.EnrichChainGreeksWithTime([]broker.OptionContract{c}, spot, tYears, e.riskFreeRateForDTE(dteForRate), true)
			if len(enriched) > 0 {
				ad := math.Abs(enriched[0].Greeks.Delta)
				if ad > maxShortAbsDelta {
					maxShortAbsDelta = ad
				}
			}
		}
	}

	var shortPuts, shortCalls []float64
	for _, leg := range tg.Legs {
		if !isShortOpeningLegAction(leg.Action) {
			continue
		}
		legExp := legExpirationDate(leg, tg.Expiration)
		if legExp != "" && isTradeGroupExpired(legExp, now) {
			continue
		}
		if strings.EqualFold(leg.OptionType, "put") {
			shortPuts = append(shortPuts, leg.Strike)
		} else if strings.EqualFold(leg.OptionType, "call") {
			shortCalls = append(shortCalls, leg.Strike)
		}
	}

	markCost := closeMid
	if strat.Spec.Entry.ValuationMode == engine.ValuationNatural && hasQuote {
		markCost = closeNatural
	}

	effExp := strings.TrimSpace(tg.Expiration)
	if effExp == "" || isTradeGroupExpired(effExp, now) {
		effExp = maxExp
	}
	remDTE := 0
	if effExp != "" {
		if d, err := engine.DaysToExpiration(effExp, now); err == nil {
			remDTE = d
		}
	}

	var minsToClose float64
	hasTimeToClose := false
	if _, closeT, isTrading := marketclock.SessionBounds(now); isTrading {
		// On multi-day positions, time_before_close applies on expiration day (DTE == 0) or when expiration is unset.
		if effExp == "" || remDTE == 0 {
			minsToClose = closeT.Sub(now).Minutes()
			hasTimeToClose = true
		}
	}

	state := engine.ExitState{
		EntryNetCredit:   tg.EntryCredit,
		CloseCost:        markCost,
		HasCloseQuote:    hasQuote,
		CloseNaturalCost: closeNatural,
		HasCloseNatural:  hasQuote,
		UnderlyingSpot:   spot,
		ShortPutStrikes:  shortPuts,
		ShortCallStrikes: shortCalls,
		MaxShortAbsDelta: maxShortAbsDelta,
		RemainingDTE:     remDTE,
		MinutesToClose:   minsToClose,
		HasTimeToClose:   hasTimeToClose,
	}
	if plFrac, ok := state.ProfitFraction(); ok {
		state.PeakProfitFrac = e.updatePeakProfit(tg, plFrac)
	}

	dec := engine.EvaluateExitRules(strat.Spec.Exits, state)
	var exitSnapJSON string
	if dec.Triggered {
		snapBytes, _ := json.Marshal(map[string]any{
			"triggered_at":        now.UTC().Format(time.RFC3339),
			"rule_name":           dec.RuleName,
			"close_reason":        dec.CloseReason,
			"order_type":          dec.OrderType,
			"spot":                spot,
			"close_cost":          markCost,
			"peak_profit_frac":    state.PeakProfitFrac,
			"max_short_abs_delta": maxShortAbsDelta,
			"remaining_dte":       remDTE,
			"minutes_to_close":    minsToClose,
		})
		exitSnapJSON = string(snapBytes)
	}
	return dec, markCost, hasQuote, exitSnapJSON
}

// SuperviseExitRules evaluates open TradeGroups against strategy take-profit, stop-loss, and DTE exit rules.
func (e *Executor) SuperviseExitRules(ctx context.Context) (SuperviseResult, error) {
	var res SuperviseResult
	now := e.now()
	if e.marketHoursOnly && !isUSRegularMarketHours(now) {
		return res, nil
	}

	openGroups, err := e.store.ListTradeGroups(store.TradeGroupFilter{
		Status: "open",
		Limit:  500,
	})
	if err != nil {
		return res, err
	}
	if len(openGroups) == 0 {
		return res, nil
	}

	grouped := make(map[int64][]store.TradeGroupRecord)
	for _, tg := range openGroups {
		var key int64
		if tg.BrokerAccountID != nil {
			key = *tg.BrokerAccountID
		}
		grouped[key] = append(grouped[key], tg)
	}

	nowTS := now.UTC().Format(time.RFC3339)

	for _, groups := range grouped {
		if ctx.Err() != nil {
			return res, ctx.Err()
		}

		var accIDPtr *int64
		if groups[0].BrokerAccountID != nil {
			idCopy := *groups[0].BrokerAccountID
			accIDPtr = &idCopy
		}

		func() {
			unlock := e.lockAccount(accIDPtr)
			defer unlock()

			acc, creds, err := e.resolveAccount(accIDPtr)
			if err != nil {
				res.Errors++
				log.Printf("supervisor: exit rules resolve account credentials failed: %v", err)
				return
			}
			client, mode, err := e.ResolveTradingBroker(creds)
			if err != nil {
				res.Errors++
				log.Printf("supervisor: exit rules resolve trading broker failed: %v", err)
				return
			}

			if _, err := e.syncOrdersWithBroker(ctx, client, creds.AccountID, accIDPtr, nowTS); err != nil {
				res.Errors++
				log.Printf("supervisor: exit rules pre-check order sync failed: %v", err)
				return
			}

			activeOrders, err := e.store.ListTradeOrders(store.TradeOrderFilter{
				BrokerAccountID: accIDPtr,
				Status:          "active",
				Limit:           500,
			})
			if err != nil {
				res.Errors++
				log.Printf("supervisor: exit rules list active orders failed: %v", err)
				return
			}
			activeCloseByGroup := make(map[int64][]store.TradeOrderRecord)
			for _, ord := range activeOrders {
				if strings.EqualFold(ord.OrderIntent, "close") && ord.TradeGroupID != nil {
					activeCloseByGroup[*ord.TradeGroupID] = append(activeCloseByGroup[*ord.TradeGroupID], ord)
				}
			}

			var mdClient broker.MarketDataProvider
			var mdResolved bool
			chainCache := make(map[string][]broker.OptionContract)

			accName := groups[0].BrokerAccountName
			if acc != nil {
				accName = acc.Name
			}

			for _, item := range groups {
				if ctx.Err() != nil {
					return
				}

				tg, err := e.store.GetTradeGroup(item.ID)
				if err != nil || tg == nil {
					continue
				}
				if !strings.EqualFold(tg.Status, "open") || tg.RemainingQuantity <= 0 {
					continue
				}
				if isTradeGroupExpired(tradeGroupMaxExpiration(*tg), now) {
					continue
				}
				restingCloses := activeCloseByGroup[tg.ID]
				if hasNonPreemptableActiveClose(restingCloses) {
					continue
				}
				if len(tg.Legs) == 0 {
					continue
				}

				strat, err := e.resolveStrategyForTradeGroup(tg)
				if err != nil || strat == nil || len(strat.Spec.Exits) == 0 {
					continue
				}

				needsChain, needsSpot, _ := exitRulesNeedQuotes(strat.Spec.Exits)
				if (needsChain || needsSpot) && !mdResolved {
					mdClient, _ = e.ResolveMarketData(e.resolveMarketDataCredentials(creds))
					mdResolved = true
				}

				dec, markCost, hasQuote, exitSnapJSON := e.evaluateTradeGroupExit(ctx, tg, strat, mdClient, now, chainCache)
				if !dec.Triggered {
					continue
				}
				if !strings.EqualFold(dec.OrderType, "market") && !hasQuote {
					continue
				}

				limitPx := signedCloseLimitPrice(markCost)
				_, newBrokerOrderType, newAlignedPrice := computeAlignedCloseOrderPriceAndTypeAt(tg, client, dec.OrderType, limitPx, now)

				if len(restingCloses) > 0 {
					updatedTG, proceed := e.preemptRestingClosesLocked(ctx, tg.ID, restingCloses, dec, newAlignedPrice, newBrokerOrderType, false, client, creds.AccountID, accIDPtr, nowTS, &res)
					if !proceed {
						continue
					}
					tg = updatedTG
				}

				if tg.OpenOrderID != nil {
					updatedTG, proceed := e.cancelRestingOpenOrderBeforeCloseLocked(ctx, tg, dec.CloseReason, client, creds.AccountID, accIDPtr, &res)
					if !proceed {
						continue
					}
					tg = updatedTG
				}

				createdOrd, cErr := e.submitCloseTradeGroupLocked(ctx, tg, accIDPtr, accName, creds, client, mode, CloseTradeGroupOptions{
					Quantity:      tg.RemainingQuantity,
					OrderType:     dec.OrderType,
					LimitPrice:    limitPx,
					Duration:      "day",
					TriggerSource: dec.CloseReason,
				})
				if cErr != nil {
					res.Errors++
					log.Printf("supervisor: auto-exit trade group #%d (%s) failed: %v", tg.ID, dec.CloseReason, cErr)
					continue
				}
				if exitSnapJSON != "" && e.store != nil {
					tg.ExitSnapshotJSON = exitSnapJSON
					_, _ = e.store.UpdateTradeGroup(*tg)
				}
				e.clearPeakProfit(tg.ID)
				activeCloseByGroup[tg.ID] = []store.TradeOrderRecord{createdOrd}
				res.ExitsTriggered++
			}
		}()
	}

	if ctx.Err() != nil {
		return res, ctx.Err()
	}
	return res, nil
}

func isShortOpeningLegAction(action string) bool {
	act := strings.ToLower(strings.TrimSpace(action))
	return act == "sell" || act == "sell_to_open"
}

func exitTriggerUrgency(triggerSource string) int {
	switch strings.ToLower(strings.TrimSpace(triggerSource)) {
	case "auto_tp":
		return 1
	case "auto_breakeven", "auto_trailing":
		return 2
	case "auto_sl", "auto_breach", "auto_delta":
		return 3
	case "auto_time", "auto_dte":
		return 4
	default:
		return 0
	}
}

const limitExitRepriceTimeout = 30 * time.Second

// shouldPreemptRestingClose returns true if a newly triggered exit decision should cancel
// and replace an unfilled resting limit close order (e.g. SL/breach/EOD/market superseding TP limit,
// or a resting limit exit order that has gone unfilled past limitExitRepriceTimeout and needs repricing
// to a DIFFERENT tick-aligned limit price). A limit exit rule is NEVER converted to a market order.
func shouldPreemptRestingClose(resting store.TradeOrderRecord, dec engine.ExitDecision, newAlignedPrice float64, newBrokerOrderType string, now time.Time) bool {
	if strings.EqualFold(resting.OrderType, "market") {
		return false
	}
	if strings.EqualFold(dec.OrderType, "market") {
		return true
	}
	if strings.EqualFold(strings.TrimSpace(resting.TriggerSource), strings.TrimSpace(dec.CloseReason)) {
		if createdAt, ok := parseOrderTimestamp(resting.CreatedAt); ok && now.Sub(createdAt) >= limitExitRepriceTimeout {
			if math.Abs(newAlignedPrice-resting.LimitPrice) < 1e-6 &&
				(newBrokerOrderType == "" || strings.EqualFold(resting.OrderType, newBrokerOrderType)) {
				return false
			}
			return true
		}
		return false
	}
	return exitTriggerUrgency(dec.CloseReason) > exitTriggerUrgency(resting.TriggerSource)
}

func isTerminalOrderStatus(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "canceled", "cancelled", "expired", "rejected", "filled", "error":
		return true
	default:
		return false
	}
}

func hasNonPreemptableActiveClose(restingCloses []store.TradeOrderRecord) bool {
	for _, rc := range restingCloses {
		stLower := strings.ToLower(strings.TrimSpace(rc.Status))
		if strings.EqualFold(rc.OrderType, "market") || stLower == "pending_cancel" || stLower == "submitting" {
			return true
		}
	}
	return false
}

// cancelRestingOpenOrderBeforeCloseLocked cancels any still-working opening order on tg.OpenOrderID
// (e.g. a partially_filled entry whose remaining contracts are still resting at the broker) and syncs
// fills before submitting a closing order, preventing broker wash-trade opposite-order rejections.
// Caller must hold the per-account lock.
func (e *Executor) cancelRestingOpenOrderBeforeCloseLocked(
	ctx context.Context,
	tg *store.TradeGroupRecord,
	reason string,
	client broker.TradingBroker,
	brokerAccountID string,
	accIDPtr *int64,
	res *SuperviseResult,
) (*store.TradeGroupRecord, bool) {
	if tg == nil || tg.OpenOrderID == nil {
		return tg, true
	}
	openOrd, err := e.store.GetTradeOrder(*tg.OpenOrderID)
	if err != nil {
		if res != nil {
			res.Errors++
		}
		return tg, false
	}
	if openOrd == nil || !isActiveLocalOrderStatus(openOrd.Status) {
		return tg, true
	}

	if openOrd.BrokerOrderID != "" && !strings.EqualFold(openOrd.Status, "pending_cancel") {
		if cErr := client.CancelOrder(ctx, brokerAccountID, openOrd.BrokerOrderID); cErr != nil {
			syncTS := e.now().UTC().Format(time.RFC3339)
			_, _ = e.syncOrdersWithBroker(ctx, client, brokerAccountID, accIDPtr, syncTS)
			refreshedOrd, gErr := e.store.GetTradeOrder(openOrd.ID)
			if gErr != nil || refreshedOrd == nil || !isTerminalOrderStatus(refreshedOrd.Status) {
				if res != nil {
					res.Errors++
				}
				log.Printf("supervisor: cancel resting open order #%d (%s) before %s close failed: %v", openOrd.ID, openOrd.BrokerOrderID, reason, cErr)
				refreshedTG, _ := e.store.GetTradeGroup(tg.ID)
				return refreshedTG, false
			}
		} else {
			if uErr := e.store.UpdateTradeOrderStatus(openOrd.ID, "pending_cancel", openOrd.FilledQuantity, openOrd.AvgFillPrice, fmt.Sprintf("canceled remainder before %s close", reason), "", nil); uErr != nil {
				if res != nil {
					res.Errors++
				}
				return tg, false
			}
			if res != nil {
				res.Canceled++
			}
		}
	}

	maxAttempts := 1
	if !e.isReplay && e.preemptSyncRetries > 0 {
		maxAttempts += e.preemptSyncRetries
	}
	confirmed := false
	for attempt := 0; attempt < maxAttempts; attempt++ {
		if attempt > 0 {
			delay := e.preemptSyncInterval
			if delay > 0 {
				timer := time.NewTimer(delay)
				select {
				case <-ctx.Done():
					timer.Stop()
					return tg, false
				case <-timer.C:
				}
			}
		}
		syncTS := e.now().UTC().Format(time.RFC3339)
		if _, sErr := e.syncOrdersWithBroker(ctx, client, brokerAccountID, accIDPtr, syncTS); sErr != nil {
			log.Printf("supervisor: post-open-cancel sync for trade group #%d failed: %v", tg.ID, sErr)
			return tg, false
		}
		curOrd, gErr := e.store.GetTradeOrder(openOrd.ID)
		if gErr == nil && (curOrd == nil || isTerminalOrderStatus(curOrd.Status)) {
			confirmed = true
			break
		}
	}
	if !confirmed {
		refreshedTG, _ := e.store.GetTradeGroup(tg.ID)
		return refreshedTG, false
	}
	refreshedTG, err := e.store.GetTradeGroup(tg.ID)
	if err != nil || refreshedTG == nil || !strings.EqualFold(refreshedTG.Status, "open") || refreshedTG.RemainingQuantity <= 0 {
		return refreshedTG, false
	}
	return refreshedTG, true
}

// preemptRestingClosesLocked cancels unfilled resting limit close orders when a more urgent exit triggers
// (or when force=true on manual CloseTradeGroup), syncs with the broker, confirms terminal cancel status,
// and re-fetches the TradeGroup. Caller must hold the per-account lock.
func (e *Executor) preemptRestingClosesLocked(
	ctx context.Context,
	tgID int64,
	restingCloses []store.TradeOrderRecord,
	dec engine.ExitDecision,
	newAlignedPrice float64,
	newBrokerOrderType string,
	force bool,
	client broker.TradingBroker,
	brokerAccountID string,
	accIDPtr *int64,
	nowTS string,
	res *SuperviseResult,
) (*store.TradeGroupRecord, bool) {
	now := e.now()
	if !force {
		for _, rc := range restingCloses {
			if !shouldPreemptRestingClose(rc, dec, newAlignedPrice, newBrokerOrderType, now) {
				return nil, false
			}
		}
	}
	for _, rc := range restingCloses {
		if rc.BrokerOrderID != "" {
			if cErr := client.CancelOrder(ctx, brokerAccountID, rc.BrokerOrderID); cErr != nil {
				syncTS := e.now().UTC().Format(time.RFC3339)
				_, _ = e.syncOrdersWithBroker(ctx, client, brokerAccountID, accIDPtr, syncTS)
				curOrd, gErr := e.store.GetTradeOrder(rc.ID)
				if gErr == nil && curOrd != nil && isTerminalOrderStatus(curOrd.Status) {
					continue
				}
				if res != nil {
					res.Errors++
				}
				log.Printf("supervisor: cancel resting close order #%d (%s) for %s failed: %v", rc.ID, rc.BrokerOrderID, dec.CloseReason, cErr)
				tg, _ := e.store.GetTradeGroup(tgID)
				return tg, false
			}
		}
		if uErr := e.store.UpdateTradeOrderStatus(rc.ID, "pending_cancel", rc.FilledQuantity, rc.AvgFillPrice, fmt.Sprintf("superseded by %s exit", dec.CloseReason), "", nil); uErr != nil {
			if res != nil {
				res.Errors++
			}
			log.Printf("supervisor: mark pending_cancel on order #%d failed: %v", rc.ID, uErr)
			return nil, false
		}
		if res != nil {
			res.Canceled++
		}
	}
	allTerminal := func() bool {
		for _, rc := range restingCloses {
			if curOrd, gErr := e.store.GetTradeOrder(rc.ID); gErr == nil && curOrd != nil {
				if !isTerminalOrderStatus(curOrd.Status) {
					return false
				}
			}
		}
		return true
	}

	maxAttempts := 1
	if !e.isReplay && e.preemptSyncRetries > 0 {
		maxAttempts += e.preemptSyncRetries
	}
	confirmed := false
	for attempt := 0; attempt < maxAttempts; attempt++ {
		if attempt > 0 {
			delay := e.preemptSyncInterval
			if delay > 0 {
				timer := time.NewTimer(delay)
				select {
				case <-ctx.Done():
					timer.Stop()
					return nil, false
				case <-timer.C:
				}
			}
		}
		syncTS := e.now().UTC().Format(time.RFC3339)
		if _, sErr := e.syncOrdersWithBroker(ctx, client, brokerAccountID, accIDPtr, syncTS); sErr != nil {
			log.Printf("supervisor: post-preempt cancel sync for trade group #%d failed: %v", tgID, sErr)
			return nil, false
		}
		if allTerminal() {
			confirmed = true
			break
		}
	}
	if !confirmed {
		return nil, false
	}
	tg, err := e.store.GetTradeGroup(tgID)
	if err != nil || tg == nil || !strings.EqualFold(tg.Status, "open") || tg.RemainingQuantity <= 0 {
		return tg, false
	}
	return tg, true
}

func nyLocation() *time.Location {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		return time.FixedZone("EST", -5*3600)
	}
	return loc
}

func parseOrderTimestamp(raw string) (time.Time, bool) {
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

// resolveStrategyForTradeGroup loads the live strategy record, falling back to the frozen
// StrategySpecJSON snapshot on the TradeGroup if the strategy was deleted.
func (e *Executor) resolveStrategyForTradeGroup(tg *store.TradeGroupRecord) (*store.StrategyRecord, error) {
	if tg == nil {
		return nil, nil
	}
	if tg.StrategyID != nil {
		strat, err := e.store.GetStrategy(*tg.StrategyID)
		if err != nil {
			return nil, err
		}
		if strat != nil {
			return strat, nil
		}
	}
	if raw := strings.TrimSpace(tg.StrategySpecJSON); raw != "" && raw != "{}" {
		var spec engine.StrategySpec
		if err := json.Unmarshal([]byte(raw), &spec); err == nil && len(spec.Exits) > 0 {
			return &store.StrategyRecord{
				Name:      tg.StrategyName,
				Structure: tg.Structure,
				Spec:      spec,
			}, nil
		}
	}
	return nil, nil
}

// verifyBrokerHoldsTradeGroup checks that the live broker actually holds the option contracts
// and sufficient uncommitted quantities (after subtracting contracts already committed to other
// resting active close orders on the same account) for every leg of tg before submitting a closing order.
// This prevents opening a naked/opposite position if the user already closed the trade externally
// or if multiple drifted TradeGroups share the same underlying broker contracts.
func verifyBrokerHoldsTradeGroup(positions []broker.Position, tg *store.TradeGroupRecord, closeQty int, activeOrders []store.TradeOrderRecord) (bool, string) {
	return verifyBrokerHoldsTradeGroupAt(positions, tg, closeQty, activeOrders, time.Time{})
}

func verifyBrokerHoldsTradeGroupAt(positions []broker.Position, tg *store.TradeGroupRecord, closeQty int, activeOrders []store.TradeOrderRecord, now time.Time) (bool, string) {
	if tg == nil || len(tg.Legs) == 0 || tg.RemainingQuantity <= 0 {
		return false, "empty trade group"
	}
	if closeQty <= 0 {
		closeQty = tg.RemainingQuantity
	}
	byContract := make(map[string]float64, len(positions))
	for _, p := range positions {
		sym := normalizeOCCContract(p.Symbol)
		if sym != "" {
			byContract[sym] += p.Quantity
		}
	}
	committedBuyClose := make(map[string]float64)
	committedSellClose := make(map[string]float64)
	for _, ord := range activeOrders {
		if !strings.EqualFold(ord.OrderIntent, "close") || !isActiveLocalOrderStatus(ord.Status) {
			continue
		}
		if ord.TradeGroupID != nil && *ord.TradeGroupID == tg.ID {
			continue
		}
		unfilledPkgs := ord.Quantity - ord.FilledQuantity
		if unfilledPkgs <= 0 {
			continue
		}
		for _, oLeg := range ord.Legs {
			sym := normalizeOCCContract(oLeg.ContractSymbol)
			if sym == "" {
				continue
			}
			legRatio := oLeg.Quantity
			if legRatio < 1 {
				legRatio = 1
			}
			committed := float64(legRatio * unfilledPkgs)
			act := strings.ToLower(strings.TrimSpace(oLeg.Action))
			switch act {
			case "buy", "buy_to_close":
				committedBuyClose[sym] += committed
			case "sell", "sell_to_close":
				committedSellClose[sym] += committed
			}
		}
	}

	maxExp := tradeGroupMaxExpiration(*tg)
	skipExpiredNearLegs := !now.IsZero() && maxExp != "" && !isTradeGroupExpired(maxExp, now)

	for _, leg := range tg.Legs {
		if skipExpiredNearLegs {
			legExp := legExpirationDate(leg, tg.Expiration)
			if legExp != "" && isTradeGroupExpired(legExp, now) {
				continue
			}
		}
		sym := normalizeOCCContract(leg.ContractSymbol)
		if sym == "" {
			continue
		}
		legQty := leg.Quantity
		if legQty < 1 {
			legQty = 1
		}
		reqAbs := float64(legQty * closeQty)
		held := byContract[sym]
		if isShortOpeningLegAction(leg.Action) {
			available := held + committedBuyClose[sym]
			if available > -reqAbs+1e-6 {
				if committedBuyClose[sym] > 0 {
					return false, fmt.Sprintf("%s: expected <= %.0f, broker available %.0f (held %.0f, other working closes +%.0f)", sym, -reqAbs, available, held, committedBuyClose[sym])
				}
				return false, fmt.Sprintf("%s: expected <= %.0f, broker holds %.0f", sym, -reqAbs, held)
			}
		} else {
			available := held - committedSellClose[sym]
			if available < reqAbs-1e-6 {
				if committedSellClose[sym] > 0 {
					return false, fmt.Sprintf("%s: expected >= %.0f, broker available %.0f (held %.0f, other working closes -%.0f)", sym, reqAbs, available, held, committedSellClose[sym])
				}
				return false, fmt.Sprintf("%s: expected >= %.0f, broker holds %.0f", sym, reqAbs, held)
			}
		}
	}
	return true, ""
}

// SuperviseTradeGroup evaluates a single open TradeGroup against its strategy's exit rules.
// It returns stillOpen=false when the trade group is no longer open or no longer requires exit monitoring.
func (e *Executor) SuperviseTradeGroup(ctx context.Context, groupID int64) (SuperviseResult, bool, error) {
	var res SuperviseResult

	tg, err := e.store.GetTradeGroup(groupID)
	if err != nil {
		return res, true, err
	}
	if tg == nil || !strings.EqualFold(tg.Status, "open") || tg.RemainingQuantity <= 0 {
		return res, false, nil
	}
	if len(tg.Legs) == 0 {
		return res, false, nil
	}

	strat, err := e.resolveStrategyForTradeGroup(tg)
	if err != nil {
		return res, true, err
	}
	if strat == nil || len(strat.Spec.Exits) == 0 {
		return res, false, nil
	}

	var accIDPtr *int64
	if tg.BrokerAccountID != nil {
		idCopy := *tg.BrokerAccountID
		accIDPtr = &idCopy
	}

	unlock := e.lockAccount(accIDPtr)
	defer unlock()

	now := e.now()
	nowTS := now.UTC().Format(time.RFC3339)

	acc, creds, err := e.resolveAccount(accIDPtr)
	if err != nil {
		res.Errors++
		return res, true, err
	}
	client, mode, err := e.ResolveTradingBroker(creds)
	if err != nil {
		res.Errors++
		return res, true, err
	}

	if e.marketHoursOnly && !marketclock.IsRegularMarketHours(now) {
		return res, true, nil
	}

	if _, err := e.syncOrdersWithBrokerTTL(ctx, client, creds.AccountID, accIDPtr, now, nowTS); err != nil {
		res.Errors++
		log.Printf("supervisor: trade group #%d pre-check order sync failed: %v", groupID, err)
		return res, true, err
	}

	// Re-read trade group after sync (a pending close order may have just filled, or an expired group settled).
	tg, err = e.store.GetTradeGroup(groupID)
	if err != nil || tg == nil || !strings.EqualFold(tg.Status, "open") || tg.RemainingQuantity <= 0 {
		return res, false, err
	}
	// Never submit close orders for expired option contracts; wait for broker settlement to clear them.
	if isTradeGroupExpired(tradeGroupMaxExpiration(*tg), now) {
		return res, true, nil
	}

	activeOrders, err := e.store.ListTradeOrders(store.TradeOrderFilter{
		BrokerAccountID: accIDPtr,
		Status:          "active",
		Limit:           500,
	})
	if err != nil {
		res.Errors++
		return res, true, err
	}
	var restingCloses []store.TradeOrderRecord
	for _, ord := range activeOrders {
		if strings.EqualFold(ord.OrderIntent, "close") && ord.TradeGroupID != nil && *ord.TradeGroupID == tg.ID {
			restingCloses = append(restingCloses, ord)
		}
	}
	if hasNonPreemptableActiveClose(restingCloses) {
		return res, true, nil
	}

	res.Checked++

	var mdClient broker.MarketDataProvider
	needsChain, needsSpot, _ := exitRulesNeedQuotes(strat.Spec.Exits)
	if needsChain || needsSpot {
		mdClient, _ = e.ResolveMarketData(e.resolveMarketDataCredentials(creds))
	}

	dec, markCost, hasQuote, exitSnapJSON := e.evaluateTradeGroupExit(ctx, tg, strat, mdClient, now, nil)
	if !dec.Triggered {
		return res, true, nil
	}
	if !strings.EqualFold(dec.OrderType, "market") && !hasQuote {
		return res, true, nil
	}

	limitPx := signedCloseLimitPrice(markCost)
	_, newBrokerOrderType, newAlignedPrice := computeAlignedCloseOrderPriceAndTypeAt(tg, client, dec.OrderType, limitPx, now)

	if len(restingCloses) > 0 {
		updatedTG, proceed := e.preemptRestingClosesLocked(ctx, tg.ID, restingCloses, dec, newAlignedPrice, newBrokerOrderType, false, client, creds.AccountID, accIDPtr, nowTS, &res)
		if !proceed {
			if updatedTG != nil && (!strings.EqualFold(updatedTG.Status, "open") || updatedTG.RemainingQuantity <= 0) {
				return res, false, nil
			}
			return res, true, nil
		}
		tg = updatedTG
	}

	if tg.OpenOrderID != nil {
		updatedTG, proceed := e.cancelRestingOpenOrderBeforeCloseLocked(ctx, tg, dec.CloseReason, client, creds.AccountID, accIDPtr, &res)
		if !proceed {
			if updatedTG != nil && (!strings.EqualFold(updatedTG.Status, "open") || updatedTG.RemainingQuantity <= 0) {
				return res, false, nil
			}
			return res, true, nil
		}
		tg = updatedTG
	}

	if len(restingCloses) > 0 || tg.OpenOrderID != nil {
		if refreshedActive, aErr := e.store.ListTradeOrders(store.TradeOrderFilter{
			BrokerAccountID: accIDPtr,
			Status:          "active",
			Limit:           500,
		}); aErr == nil {
			activeOrders = refreshedActive
		}
	}

	// Pre-close safety valve: verify the broker actually holds the required contracts/quantities
	// before submitting an automated closing order, preventing naked/opposite orders on external closes.
	if !e.isReplay {
		positions, pErr := client.GetPositions(ctx, creds.AccountID)
		if pErr != nil {
			res.Errors++
			log.Printf("supervisor: pre-close position check for trade group #%d failed: %v", tg.ID, pErr)
			return res, true, pErr
		}
		if ok, detail := verifyBrokerHoldsTradeGroupAt(positions, tg, tg.RemainingQuantity, activeOrders, now); !ok {
			res.DriftBlocked++
			log.Printf("supervisor: BLOCKED auto-close for trade group #%d (%s): broker position drift (%s)", tg.ID, dec.CloseReason, detail)
			return res, true, nil
		}
	}

	accName := tg.BrokerAccountName
	if acc != nil {
		accName = acc.Name
	}
	_, cErr := e.submitCloseTradeGroupLocked(ctx, tg, accIDPtr, accName, creds, client, mode, CloseTradeGroupOptions{
		Quantity:      tg.RemainingQuantity,
		OrderType:     dec.OrderType,
		LimitPrice:    limitPx,
		Duration:      "day",
		TriggerSource: dec.CloseReason,
	})
	if cErr != nil {
		res.Errors++
		log.Printf("supervisor: auto-exit trade group #%d (%s) failed: %v", tg.ID, dec.CloseReason, cErr)
		return res, true, cErr
	}
	if exitSnapJSON != "" && e.store != nil {
		tg.ExitSnapshotJSON = exitSnapJSON
		_, _ = e.store.UpdateTradeGroup(*tg)
	}
	e.clearPeakProfit(tg.ID)
	res.ExitsTriggered++
	return res, true, nil
}

// OrderSupervisor runs a non-overlapping background ticker to supervise open orders.
type OrderSupervisor struct {
	exec             *Executor
	interval         time.Duration
	exitRulesEnabled bool
	onReconcile      func()
	onStepResult     func(SuperviseResult)

	mu     sync.Mutex
	tickMu sync.Mutex
	cancel context.CancelFunc
	done   chan struct{}
}

// NewOrderSupervisor constructs an OrderSupervisor with the given polling interval (defaults to 15s).
func NewOrderSupervisor(exec *Executor, interval time.Duration) *OrderSupervisor {
	if interval <= 0 {
		interval = 15 * time.Second
	}
	return &OrderSupervisor{
		exec:             exec,
		interval:         interval,
		exitRulesEnabled: true,
	}
}

// SetExitRulesEnabled controls whether Step runs batch SuperviseExitRules (disable when per-TradeGroup goroutines handle exit monitoring).
func (s *OrderSupervisor) SetExitRulesEnabled(enabled bool) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.exitRulesEnabled = enabled
	s.mu.Unlock()
}

// SetOnReconcile registers a callback invoked after each supervision pass to reconcile external runtimes.
func (s *OrderSupervisor) SetOnReconcile(fn func()) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.onReconcile = fn
	s.mu.Unlock()
}

// SetOnStepResult registers an optional callback invoked after each supervision pass with the combined result.
func (s *OrderSupervisor) SetOnStepResult(fn func(SuperviseResult)) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.onStepResult = fn
	s.mu.Unlock()
}

// Start launches the background order supervisor loop if not already running.
func (s *OrderSupervisor) Start(ctx context.Context) {
	if s == nil || s.exec == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel != nil {
		return
	}

	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	s.cancel = cancel
	s.done = done

	go func() {
		defer close(done)
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("supervisor: panic in order supervisor loop: %v\n%s", rec, debug.Stack())
			}
		}()
		safeStep := func(stepCtx context.Context) {
			defer func() {
				if rec := recover(); rec != nil {
					log.Printf("supervisor: panic in supervision step: %v\n%s", rec, debug.Stack())
				}
			}()
			_, _ = s.Step(stepCtx)
		}
		// Run an immediate recovery pass on startup before waiting for the first ticker.
		initCtx, initCancel := context.WithTimeout(runCtx, 25*time.Second)
		safeStep(initCtx)
		initCancel()

		ticker := time.NewTicker(s.interval)
		defer ticker.Stop()

		for {
			select {
			case <-runCtx.Done():
				return
			case <-ticker.C:
				stepCtx, stepCancel := context.WithTimeout(runCtx, 25*time.Second)
				safeStep(stepCtx)
				stepCancel()
			}
		}
	}()
}

// Stop halts the background order supervisor loop and waits for it to exit.
func (s *OrderSupervisor) Stop() {
	if s == nil {
		return
	}
	s.mu.Lock()
	cancel := s.cancel
	done := s.done
	s.cancel = nil
	s.done = nil
	s.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if done != nil {
		<-done
	}
}

// Step runs one non-overlapping supervision pass synchronously.
func (s *OrderSupervisor) Step(ctx context.Context) (SuperviseResult, error) {
	if s == nil || s.exec == nil {
		return SuperviseResult{}, nil
	}
	s.tickMu.Lock()
	defer s.tickMu.Unlock()

	openRes, openErr := s.exec.SuperviseOpenOrders(ctx)

	s.mu.Lock()
	runExitRules := s.exitRulesEnabled
	onReconcile := s.onReconcile
	onStepResult := s.onStepResult
	s.mu.Unlock()

	var exitRes SuperviseResult
	var exitErr error
	if runExitRules {
		exitRes, exitErr = s.exec.SuperviseExitRules(ctx)
	}
	if onReconcile != nil {
		onReconcile()
	}

	combined := SuperviseResult{
		Checked:        openRes.Checked + exitRes.Checked,
		Updated:        openRes.Updated + exitRes.Updated,
		Canceled:       openRes.Canceled + exitRes.Canceled,
		ExitsTriggered: openRes.ExitsTriggered + exitRes.ExitsTriggered,
		Errors:         openRes.Errors + exitRes.Errors,
	}
	if onStepResult != nil && (combined.Updated > 0 || combined.Canceled > 0 || combined.ExitsTriggered > 0) {
		onStepResult(combined)
	}
	if openErr != nil {
		return combined, openErr
	}
	return combined, exitErr
}
