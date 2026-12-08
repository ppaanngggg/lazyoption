package server

import (
	"context"
	"fmt"
	"log"
	"math"
	"sort"
	"strings"
	"time"

	"lazyoption/internal/broker"
	"lazyoption/internal/store"
)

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

	tag := ""
	if strategyID > 0 {
		tag = fmt.Sprintf("lazyoption-s%d", strategyID)
	} else {
		tag = "lazyoption-manual"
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

func syncOrdersWithBroker(ctx context.Context, st *store.Store, client broker.Broker, accountID string) (int, error) {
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

func executeAutoStrategies(
	ctx context.Context,
	st *store.Store,
	client broker.Broker,
	accountID, mode string,
	runID int64,
	strategies []store.StrategyRecord,
	positions []broker.Position,
	optionBP float64,
	hasAccountBP bool,
) (int, []string) {
	hasAuto := false
	stratByID := make(map[int64]store.StrategyRecord, len(strategies))
	for _, strat := range strategies {
		stratByID[strat.ID] = strat
		if strat.Enabled && strat.AutoExecute {
			hasAuto = true
		}
	}
	if !hasAuto {
		return 0, nil
	}

	if mode != "sandbox" {
		return 0, []string{"auto-execution skipped: only allowed in Tradier sandbox mode"}
	}

	if _, err := syncOrdersWithBroker(ctx, st, client, accountID); err != nil {
		log.Printf("executor: pre-execution order sync failed (continuing): %v", err)
	}

	signals, err := st.ListSignals(store.SignalFilter{RunID: &runID})
	if err != nil {
		return 0, []string{fmt.Sprintf("auto-execution failed to load signals: %v", err)}
	}

	heldContracts := make(map[string]struct{}, len(positions))
	for _, pos := range positions {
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

	today := time.Now().Format("2006-01-02")
	remainingBP := optionBP
	totalPlaced := 0
	var warnings []string

	for _, strat := range strategies {
		if !strat.Enabled || !strat.AutoExecute {
			continue
		}

		activeCount, err := st.CountActiveOrdersForStrategy(strat.ID, today)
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
			if hasAccountBP && requiredBP > remainingBP {
				continue
			}

			sigKey := contractSignature(sig.Legs)
			dup, err := st.HasActiveOrderForContracts(strat.ID, sigKey, today)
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
			runIDCopy := runID
			stratID := strat.ID

			orderRec := store.TradeOrderRecord{
				StrategyID:    &stratID,
				StrategyName:  strat.Name,
				SignalID:      &sigID,
				RunID:         &runIDCopy,
				Mode:          mode,
				Symbol:        sig.Symbol,
				Structure:     sig.Strategy,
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
				if _, cErr := st.CreateTradeOrder(orderRec); cErr != nil {
					log.Printf("executor: failed to record rejected order: %v", cErr)
				}
				warnings = append(warnings, fmt.Sprintf("strategy %d (%s) order rejected: %v", strat.ID, strat.Name, err))
				continue
			}

			orderRec.BrokerOrderID = resp.ID
			orderRec.Status = "open"
			if _, cErr := st.CreateTradeOrder(orderRec); cErr != nil {
				log.Printf("executor: failed to record placed order: %v", cErr)
			}

			if hasAccountBP {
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
