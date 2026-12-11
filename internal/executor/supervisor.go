package executor

import (
	"context"
	"log"
	"math"
	"strings"
	"sync"
	"time"

	"lazyoption/internal/broker"
	"lazyoption/internal/engine"
	"lazyoption/internal/scheduler"
	"lazyoption/internal/store"
)

// SuperviseResult summarizes a single pass of the order supervisor.
type SuperviseResult struct {
	Checked        int `json:"checked"`
	Repriced       int `json:"repriced"`
	Canceled       int `json:"canceled"`
	ExitsTriggered int `json:"exits_triggered"`
	Errors         int `json:"errors"`
}

// SuperviseOpenOrders inspects all open orders, syncs broker status first (double-fill guard),
// cancels orders past their strategy TTL, and walks limit prices for unfilled auto-reprice orders.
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

	cfg := e.settings.Get()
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

			_, creds, err := resolveAccountCredentials(e.store, cfg, accIDPtr)
			if err != nil {
				res.Errors++
				log.Printf("supervisor: resolve account credentials failed: %v", err)
				return
			}
			client, mode, err := e.ResolveTradingBroker(creds)
			if err != nil {
				res.Errors++
				log.Printf("supervisor: resolve trading broker failed: %v", err)
				return
			}
			if !isSimulatedMode(mode) {
				return
			}

			// Double-fill guard: reconcile broker order statuses before any cancel or modify.
			if _, err := syncOrdersWithBroker(ctx, e.store, client, creds.AccountID, accIDPtr, nowTS); err != nil {
				res.Errors++
				log.Printf("supervisor: pre-check order sync failed: %v", err)
				return
			}

			var mdClient broker.MarketDataProvider
			var mdResolved bool
			chainCache := make(map[string][]broker.OptionContract)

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
				if ord.StrategyID == nil {
					continue
				}
				strat, err := e.store.GetStrategy(*ord.StrategyID)
				if err != nil || strat == nil {
					continue
				}

				res.Checked++

				createdAt, hasCreatedAt := parseOrderTimestamp(ord.CreatedAt)

				// 1. Order TTL auto-cancel check (async pending_cancel + immediate sync).
				if strat.CancelAfterMin > 0 && hasCreatedAt {
					ttl := time.Duration(strat.CancelAfterMin) * time.Minute
					if now.Sub(createdAt) >= ttl {
						if err := client.CancelOrder(ctx, creds.AccountID, ord.BrokerOrderID); err != nil {
							res.Errors++
							log.Printf("supervisor: cancel expired order #%d (%s) failed: %v", ord.ID, ord.BrokerOrderID, err)
							continue
						}
						if err := e.store.UpdateTradeOrderStatus(ord.ID, "pending_cancel", ord.FilledQuantity, ord.AvgFillPrice, "auto-canceled: order TTL expired"); err != nil {
							res.Errors++
							log.Printf("supervisor: update pending_cancel order #%d status failed: %v", ord.ID, err)
							continue
						}
						if _, sErr := syncOrdersWithBroker(ctx, e.store, client, creds.AccountID, accIDPtr, nowTS); sErr != nil {
							log.Printf("supervisor: post-TTL-cancel sync for order #%d failed (will retry): %v", ord.ID, sErr)
						}
						res.Canceled++
						continue
					}
				}

				// 2. Auto-reprice (price walk) for unfilled open limit entry orders only (never partially_filled).
				if !isOpen || !strat.RepriceEnabled || strings.EqualFold(ord.OrderType, "market") || !strings.EqualFold(ord.OrderIntent, "open") {
					continue
				}
				if e.marketHoursOnly && !scheduler.IsEffectiveRegularMarketHours(now, quoteDelayForAccount(e.store, accIDPtr, mode)) {
					continue
				}
				if strat.RepriceMaxAttempts > 0 && ord.RepriceCount >= strat.RepriceMaxAttempts {
					continue
				}

				intervalSec := strat.RepriceIntervalSec
				if intervalSec <= 0 {
					intervalSec = 30
				}
				lastRef := createdAt
				hasRef := hasCreatedAt
				if ord.LastRepricedAt != nil {
					if parsed, ok := parseOrderTimestamp(*ord.LastRepricedAt); ok {
						lastRef = parsed
						hasRef = true
					}
				}
				if !hasRef || now.Sub(lastRef) < time.Duration(intervalSec)*time.Second {
					continue
				}

				initialPx := ord.InitialLimitPrice
				if initialPx <= 0 {
					initialPx = ord.LimitPrice
				}
				step := strat.RepriceStep
				if step <= 0 {
					step = 0.01
				}
				floorPx := math.Max(0.01, math.Round((initialPx-strat.RepriceMaxConcession)*100)/100)
				nextPx := math.Round((ord.LimitPrice-step)*100) / 100
				if nextPx < floorPx {
					nextPx = floorPx
				}

				// Fresh quote guard: avoid walking below fair value (Mid) or current Natural fill price.
				if ord.Symbol != "" && ord.Expiration != "" && len(ord.Legs) > 0 {
					if !mdResolved {
						mdClient, _ = e.ResolveMarketData(creds)
						mdResolved = true
					}
					if mdClient != nil {
						cacheKey := strings.ToUpper(ord.Symbol) + "|" + ord.Expiration
						chain, cached := chainCache[cacheKey]
						if !cached {
							if fetched, cErr := mdClient.GetOptionChain(ctx, ord.Symbol, ord.Expiration); cErr == nil && len(fetched) > 0 {
								chain = fetched
								chainCache[cacheKey] = fetched
							}
						}
						if len(chain) > 0 {
							if liveMid, liveNat, ok := computeLivePackageCredit(*ord, chain); ok {
								if liveMid > 0 && liveMid >= ord.LimitPrice+0.01 {
									continue
								}
								if liveNat > 0 && nextPx < liveNat {
									nextPx = math.Round(liveNat*100) / 100
								}
							}
						}
					}
				}

				if nextPx >= ord.LimitPrice-1e-9 {
					continue
				}

				resp, err := client.ModifyOrder(ctx, creds.AccountID, ord.BrokerOrderID, broker.ModifyOrderRequest{
					OrderType: ord.OrderType,
					Duration:  "day",
					Price:     nextPx,
					Quantity:  ord.Quantity,
					MultiLeg:  len(ord.Legs) > 1,
				})
				if err != nil {
					res.Errors++
					log.Printf("supervisor: modify order #%d (%s) to %.2f failed: %v", ord.ID, ord.BrokerOrderID, nextPx, err)
					continue
				}

				newBrokerID := strings.TrimSpace(resp.ID)
				if newBrokerID == "" {
					newBrokerID = ord.BrokerOrderID
				}
				if err := e.store.UpdateTradeOrderReprice(ord.ID, newBrokerID, nextPx, ord.RepriceCount+1, nowTS); err != nil {
					res.Errors++
					log.Printf("supervisor: persist reprice for order #%d failed: %v", ord.ID, err)
					continue
				}
				res.Repriced++
			}
		}()
	}

	if ctx.Err() != nil {
		return res, ctx.Err()
	}
	return res, nil
}

func isUSRegularMarketHours(t time.Time) bool {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		loc = time.FixedZone("ET", -5*3600)
	}
	et := t.In(loc)
	wd := et.Weekday()
	if wd == time.Saturday || wd == time.Sunday {
		return false
	}
	mins := et.Hour()*60 + et.Minute()
	return mins >= 9*60+30 && mins < 16*60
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
	bySym := make(map[string]broker.OptionContract, len(chain))
	for _, c := range chain {
		bySym[normalizeOCCContract(c.Symbol)] = c
	}
	for _, leg := range tg.Legs {
		c, found := bySym[normalizeOCCContract(leg.ContractSymbol)]
		if !found {
			return 0, 0, false
		}
		mid := 0.0
		if c.Bid > 0 && c.Ask > 0 {
			mid = (c.Bid + c.Ask) / 2.0
		} else if c.Last > 0 {
			mid = c.Last
		} else if c.Ask > 0 {
			mid = c.Ask
		}
		askOrMid := c.Ask
		if askOrMid <= 0 {
			askOrMid = mid
		}
		legQty := leg.Quantity
		if legQty < 1 {
			legQty = 1
		}
		act := strings.ToLower(strings.TrimSpace(leg.Action))
		if act == "sell" || act == "sell_to_open" {
			closeMid += mid * float64(legQty)
			closeNatural += askOrMid * float64(legQty)
		} else {
			closeMid -= mid * float64(legQty)
			closeNatural -= c.Bid * float64(legQty)
		}
	}
	if closeMid < 0 {
		closeMid = 0
	}
	if closeNatural < 0 {
		closeNatural = 0
	}
	return closeMid, closeNatural, true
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

	cfg := e.settings.Get()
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

			acc, creds, err := resolveAccountCredentials(e.store, cfg, accIDPtr)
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
			if !isSimulatedMode(mode) {
				return
			}

			if _, err := syncOrdersWithBroker(ctx, e.store, client, creds.AccountID, accIDPtr, nowTS); err != nil {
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
			activeCloseGroupIDs := make(map[int64]bool)
			for _, ord := range activeOrders {
				if strings.EqualFold(ord.OrderIntent, "close") && ord.TradeGroupID != nil {
					activeCloseGroupIDs[*ord.TradeGroupID] = true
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
				if activeCloseGroupIDs[tg.ID] {
					continue
				}
				if tg.StrategyID == nil || len(tg.Legs) == 0 {
					continue
				}

				strat, err := e.store.GetStrategy(*tg.StrategyID)
				if err != nil || strat == nil || !strat.ExitEnabled {
					continue
				}
				if strat.TakeProfitPct <= 0 && strat.StopLossPct <= 0 && strat.ExitDTE <= 0 && strings.TrimSpace(strat.ExitTimeET) == "" {
					continue
				}

				needsQuote := (tg.EntryCredit > 0 && (strat.TakeProfitPct > 0 || strat.StopLossPct > 0)) ||
					!strings.EqualFold(strat.ExitOrderType, "market")

				var closeMid, closeNatural float64
				var hasQuote bool
				if needsQuote && tg.Symbol != "" && tg.Expiration != "" {
					if !mdResolved {
						mdClient, _ = e.ResolveMarketData(creds)
						mdResolved = true
					}
					if mdClient != nil {
						cacheKey := strings.ToUpper(tg.Symbol) + "|" + tg.Expiration
						chain, cached := chainCache[cacheKey]
						if !cached {
							if fetched, cErr := mdClient.GetOptionChain(ctx, tg.Symbol, tg.Expiration); cErr == nil && len(fetched) > 0 {
								chain = fetched
								chainCache[cacheKey] = fetched
							}
						}
						if len(chain) > 0 {
							closeMid, closeNatural, hasQuote = computeTradeGroupCloseCost(*tg, chain)
						}
					}
				}

				markCost := closeMid
				if strings.EqualFold(strat.PricingMode, "natural") && closeNatural > 0 {
					markCost = closeNatural
				}

				triggerSource := ""
				if hasQuote && tg.EntryCredit > 0 {
					plFrac := (tg.EntryCredit - markCost) / tg.EntryCredit
					if strat.StopLossPct > 0 && plFrac <= -strat.StopLossPct {
						triggerSource = "auto_sl"
					} else if strat.TakeProfitPct > 0 && plFrac >= strat.TakeProfitPct {
						triggerSource = "auto_tp"
					}
				}
				if triggerSource == "" && strat.ExitDTE > 0 && tg.Expiration != "" {
					if dte, dErr := engine.DaysToExpiration(tg.Expiration, now); dErr == nil && dte <= strat.ExitDTE {
						triggerSource = "auto_dte"
					}
				}
				if triggerSource == "" && strings.TrimSpace(strat.ExitTimeET) != "" {
					if exitH, exitM, ok := store.ParseClockHHMM(strat.ExitTimeET); ok {
						nowET := now.In(nyLocation())
						if nowET.Hour()*60+nowET.Minute() >= exitH*60+exitM {
							triggerSource = "auto_time"
						}
					}
				}
				if triggerSource == "" {
					continue
				}
				if !strings.EqualFold(strat.ExitOrderType, "market") && !hasQuote {
					continue
				}

				limitPx := math.Round(markCost*100) / 100
				if limitPx < 0.01 {
					limitPx = 0.01
				}

				_, cErr := e.submitCloseTradeGroupLocked(ctx, tg, accIDPtr, accName, creds.AccountID, client, mode, CloseTradeGroupOptions{
					Quantity:      tg.RemainingQuantity,
					OrderType:     strat.ExitOrderType,
					LimitPrice:    limitPx,
					Duration:      "day",
					TriggerSource: triggerSource,
				})
				if cErr != nil {
					res.Errors++
					log.Printf("supervisor: auto-exit trade group #%d (%s) failed: %v", tg.ID, triggerSource, cErr)
					continue
				}
				activeCloseGroupIDs[tg.ID] = true
				res.ExitsTriggered++
			}
		}()
	}

	if ctx.Err() != nil {
		return res, ctx.Err()
	}
	return res, nil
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
	if tg.StrategyID == nil || len(tg.Legs) == 0 {
		return res, false, nil
	}

	strat, err := e.store.GetStrategy(*tg.StrategyID)
	if err != nil {
		return res, true, err
	}
	if strat == nil || !strat.ExitEnabled {
		return res, false, nil
	}
	if strat.TakeProfitPct <= 0 && strat.StopLossPct <= 0 && strat.ExitDTE <= 0 && strings.TrimSpace(strat.ExitTimeET) == "" {
		return res, false, nil
	}

	var accIDPtr *int64
	if tg.BrokerAccountID != nil {
		idCopy := *tg.BrokerAccountID
		accIDPtr = &idCopy
	}

	unlock := e.lockAccount(accIDPtr)
	defer unlock()

	cfg := e.settings.Get()
	now := e.now()
	nowTS := now.UTC().Format(time.RFC3339)

	acc, creds, err := resolveAccountCredentials(e.store, cfg, accIDPtr)
	if err != nil {
		res.Errors++
		return res, true, err
	}
	client, mode, err := e.ResolveTradingBroker(creds)
	if err != nil {
		res.Errors++
		return res, true, err
	}
	if !isSimulatedMode(mode) {
		return res, true, nil
	}

	delayMin := quoteDelayForResolvedAccount(acc, mode)
	if e.marketHoursOnly && !scheduler.IsEffectiveRegularMarketHours(now, delayMin) {
		return res, true, nil
	}

	if _, err := syncOrdersWithBroker(ctx, e.store, client, creds.AccountID, accIDPtr, nowTS); err != nil {
		res.Errors++
		log.Printf("supervisor: trade group #%d pre-check order sync failed: %v", groupID, err)
		return res, true, err
	}

	// Re-read trade group after sync (a pending close order may have just filled).
	tg, err = e.store.GetTradeGroup(groupID)
	if err != nil || tg == nil || !strings.EqualFold(tg.Status, "open") || tg.RemainingQuantity <= 0 {
		return res, false, err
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
	for _, ord := range activeOrders {
		if strings.EqualFold(ord.OrderIntent, "close") && ord.TradeGroupID != nil && *ord.TradeGroupID == tg.ID {
			return res, true, nil
		}
	}

	res.Checked++
	effectiveNow := scheduler.EffectiveMarketTime(now, delayMin)

	needsQuote := (tg.EntryCredit > 0 && (strat.TakeProfitPct > 0 || strat.StopLossPct > 0)) ||
		!strings.EqualFold(strat.ExitOrderType, "market")

	var closeMid, closeNatural float64
	var hasQuote bool
	if needsQuote && tg.Symbol != "" && tg.Expiration != "" {
		if mdClient, mErr := e.ResolveMarketData(creds); mErr == nil && mdClient != nil {
			if chain, cErr := mdClient.GetOptionChain(ctx, tg.Symbol, tg.Expiration); cErr == nil && len(chain) > 0 {
				closeMid, closeNatural, hasQuote = computeTradeGroupCloseCost(*tg, chain)
			}
		}
	}

	markCost := closeMid
	if strings.EqualFold(strat.PricingMode, "natural") && closeNatural > 0 {
		markCost = closeNatural
	}

	triggerSource := ""
	if hasQuote && tg.EntryCredit > 0 {
		plFrac := (tg.EntryCredit - markCost) / tg.EntryCredit
		if strat.StopLossPct > 0 && plFrac <= -strat.StopLossPct {
			triggerSource = "auto_sl"
		} else if strat.TakeProfitPct > 0 && plFrac >= strat.TakeProfitPct {
			triggerSource = "auto_tp"
		}
	}
	if triggerSource == "" && strat.ExitDTE > 0 && tg.Expiration != "" {
		if dte, dErr := engine.DaysToExpiration(tg.Expiration, effectiveNow); dErr == nil && dte <= strat.ExitDTE {
			triggerSource = "auto_dte"
		}
	}
	if triggerSource == "" && strings.TrimSpace(strat.ExitTimeET) != "" {
		if exitH, exitM, ok := store.ParseClockHHMM(strat.ExitTimeET); ok {
			nowET := effectiveNow.In(nyLocation())
			if nowET.Hour()*60+nowET.Minute() >= exitH*60+exitM {
				triggerSource = "auto_time"
			}
		}
	}
	if triggerSource == "" {
		return res, true, nil
	}
	if !strings.EqualFold(strat.ExitOrderType, "market") && !hasQuote {
		return res, true, nil
	}

	limitPx := math.Round(markCost*100) / 100
	if limitPx < 0.01 {
		limitPx = 0.01
	}

	accName := tg.BrokerAccountName
	if acc != nil {
		accName = acc.Name
	}
	_, cErr := e.submitCloseTradeGroupLocked(ctx, tg, accIDPtr, accName, creds.AccountID, client, mode, CloseTradeGroupOptions{
		Quantity:      tg.RemainingQuantity,
		OrderType:     strat.ExitOrderType,
		LimitPrice:    limitPx,
		Duration:      "day",
		TriggerSource: triggerSource,
	})
	if cErr != nil {
		res.Errors++
		log.Printf("supervisor: auto-exit trade group #%d (%s) failed: %v", tg.ID, triggerSource, cErr)
		return res, true, cErr
	}
	res.ExitsTriggered++
	return res, true, nil
}

func quoteDelayForResolvedAccount(acc *store.BrokerAccountRecord, mode string) int {
	if mode == "replay" {
		return 0
	}
	if acc != nil {
		return acc.QuoteDelayMin
	}
	if mode == "sandbox" {
		return 15
	}
	return 0
}

func quoteDelayForAccount(st store.Store, accID *int64, mode string) int {
	if mode == "replay" {
		return 0
	}
	if accID != nil && st != nil {
		if acc, err := st.GetBrokerAccount(*accID); err == nil && acc != nil {
			return acc.QuoteDelayMin
		}
	}
	if mode == "sandbox" {
		return 15
	}
	return 0
}

// OrderSupervisor runs a non-overlapping background ticker to supervise open orders.
type OrderSupervisor struct {
	exec             *Executor
	interval         time.Duration
	exitRulesEnabled bool
	onReconcile      func()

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
		// Run an immediate recovery pass on startup before waiting for the first ticker.
		initCtx, initCancel := context.WithTimeout(runCtx, 25*time.Second)
		_, _ = s.Step(initCtx)
		initCancel()

		ticker := time.NewTicker(s.interval)
		defer ticker.Stop()

		for {
			select {
			case <-runCtx.Done():
				return
			case <-ticker.C:
				stepCtx, stepCancel := context.WithTimeout(runCtx, 25*time.Second)
				_, _ = s.Step(stepCtx)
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
		Repriced:       openRes.Repriced + exitRes.Repriced,
		Canceled:       openRes.Canceled + exitRes.Canceled,
		ExitsTriggered: openRes.ExitsTriggered + exitRes.ExitsTriggered,
		Errors:         openRes.Errors + exitRes.Errors,
	}
	if openErr != nil {
		return combined, openErr
	}
	return combined, exitErr
}
