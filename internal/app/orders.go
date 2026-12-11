package app

import (
	"context"
	"strings"

	"lazyoption/internal/executor"
	"lazyoption/internal/store"
)

// ExecuteSignal places an order for a persisted signal.
func (s *Service) ExecuteSignal(ctx context.Context, signalID int64, opts executor.ExecuteOptions) (store.TradeOrderRecord, error) {
	if signalID <= 0 {
		return store.TradeOrderRecord{}, invalidInput("invalid signal id")
	}
	return s.executor.ExecuteSignal(ctx, signalID, opts)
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
	return orders, nil
}

// CancelOrder cancels an open order at the broker.
func (s *Service) CancelOrder(ctx context.Context, orderID int64) (*store.TradeOrderRecord, error) {
	if orderID <= 0 {
		return nil, invalidInput("invalid order id")
	}
	return s.executor.CancelOrder(ctx, orderID)
}
