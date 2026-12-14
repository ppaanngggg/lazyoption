package app

import (
	"context"
	"fmt"
	"strings"

	"lazyoption/internal/executor"
	"lazyoption/internal/store"
)

// ExecuteSignal places an order for a persisted signal.
func (s *Service) ExecuteSignal(ctx context.Context, signalID int64, opts executor.ExecuteOptions) (store.TradeOrderRecord, error) {
	if signalID <= 0 {
		return store.TradeOrderRecord{}, invalidInput("invalid signal id")
	}
	ord, err := s.executor.ExecuteSignal(ctx, signalID, opts)
	if err != nil {
		return store.TradeOrderRecord{}, err
	}
	s.publish(TopicOrders, "created", ord.ID, fmt.Sprintf("Placed order #%d (%s)", ord.ID, ord.Symbol))
	s.publish(TopicTradeGroups, "updated", ord.ID, "")
	return ord, nil
}

// ListOrders returns persisted trade orders matching the filter.
func (s *Service) ListOrders(filter store.TradeOrderFilter) ([]store.TradeOrderRecord, error) {
	if filter.BrokerAccountID != nil && *filter.BrokerAccountID <= 0 {
		return nil, invalidInput("invalid broker_account_id")
	}
	if filter.StrategyID != nil && *filter.StrategyID <= 0 {
		return nil, invalidInput("invalid strategy_id")
	}
	filter.Status = strings.TrimSpace(filter.Status)
	return s.store.ListTradeOrders(filter)
}

// ListOrdersPage returns paginated trade orders matching the filter along with the total SQL count.
func (s *Service) ListOrdersPage(filter store.TradeOrderFilter) ([]store.TradeOrderRecord, int, error) {
	if filter.BrokerAccountID != nil && *filter.BrokerAccountID <= 0 {
		return nil, 0, invalidInput("invalid broker_account_id")
	}
	if filter.StrategyID != nil && *filter.StrategyID <= 0 {
		return nil, 0, invalidInput("invalid strategy_id")
	}
	filter.Status = strings.TrimSpace(filter.Status)
	if filter.Limit <= 0 {
		filter.Limit = 50
	} else if filter.Limit > 200 {
		filter.Limit = 200
	}
	if filter.Offset < 0 {
		filter.Offset = 0
	}
	total, err := s.store.CountTradeOrders(filter)
	if err != nil {
		return nil, 0, err
	}
	items, err := s.store.ListTradeOrders(filter)
	if err != nil {
		return nil, 0, err
	}
	if items == nil {
		items = []store.TradeOrderRecord{}
	}
	return items, total, nil
}

// SyncOrders synchronizes order statuses from the broker (all accounts, or one account when brokerAccountID is set).
func (s *Service) SyncOrders(ctx context.Context, brokerAccountID *int64) ([]store.TradeOrderRecord, error) {
	var (
		orders []store.TradeOrderRecord
		err    error
	)
	if brokerAccountID != nil {
		if *brokerAccountID <= 0 {
			return nil, invalidInput("invalid broker_account_id")
		}
		orders, err = s.executor.SyncAccountOrders(ctx, *brokerAccountID)
	} else {
		orders, err = s.executor.SyncOrders(ctx)
	}
	if err != nil {
		return nil, err
	}
	s.ReconcileRuntime()
	s.publish(TopicOrders, "synced", 0, "Synced broker orders")
	s.publish(TopicTradeGroups, "updated", 0, "")
	return orders, nil
}

// CancelOrder cancels an open order at the broker.
func (s *Service) CancelOrder(ctx context.Context, orderID int64) (*store.TradeOrderRecord, error) {
	if orderID <= 0 {
		return nil, invalidInput("invalid order id")
	}
	ord, err := s.executor.CancelOrder(ctx, orderID)
	if err != nil {
		return nil, err
	}
	s.publish(TopicOrders, "canceled", orderID, fmt.Sprintf("Canceled order #%d", orderID))
	return ord, nil
}
