package app

import (
	"context"
	"strings"

	"lazyoption/internal/executor"
	"lazyoption/internal/store"
)

// ListTradeGroups returns persisted trade groups matching the filter.
func (s *Service) ListTradeGroups(filter store.TradeGroupFilter) ([]store.TradeGroupRecord, error) {
	if filter.BrokerAccountID != nil && *filter.BrokerAccountID <= 0 {
		return nil, invalidInput("invalid broker_account_id")
	}
	if filter.StrategyID != nil && *filter.StrategyID <= 0 {
		return nil, invalidInput("invalid strategy_id")
	}
	filter.Status = strings.TrimSpace(filter.Status)
	return s.store.ListTradeGroups(filter)
}

// CloseTradeGroup places a closing order for an open trade group.
func (s *Service) CloseTradeGroup(ctx context.Context, id int64, opts executor.CloseTradeGroupOptions) (store.TradeOrderRecord, error) {
	if id <= 0 {
		return store.TradeOrderRecord{}, invalidInput("invalid trade group id")
	}
	ord, err := s.executor.CloseTradeGroup(ctx, id, opts)
	if err != nil {
		return store.TradeOrderRecord{}, err
	}
	s.ReconcileRuntime()
	return ord, nil
}

// MarkTradeGroup manually marks a trade group as closed, expired, or assigned.
func (s *Service) MarkTradeGroup(id int64, input executor.MarkTradeGroupInput) (store.TradeGroupRecord, error) {
	if id <= 0 {
		return store.TradeGroupRecord{}, invalidInput("invalid trade group id")
	}
	updated, err := s.executor.MarkTradeGroup(id, input)
	if err != nil {
		return store.TradeGroupRecord{}, err
	}
	s.ReconcileRuntime()
	return updated, nil
}

// DeleteTradeGroup deletes a trade group record by ID.
func (s *Service) DeleteTradeGroup(id int64) error {
	if id <= 0 {
		return invalidInput("invalid trade group id")
	}
	if err := s.store.DeleteTradeGroup(id); err != nil {
		return err
	}
	s.ReconcileRuntime()
	return nil
}

// ReconcileBrokerAccount compares local open trade groups against live broker positions.
func (s *Service) ReconcileBrokerAccount(ctx context.Context, accountID int64) (executor.AccountReconciliation, error) {
	if accountID <= 0 {
		return executor.AccountReconciliation{}, invalidInput("invalid broker account id")
	}
	return s.executor.ReconcileAccount(ctx, accountID)
}

// ClaimBrokerPosition registers untracked broker position leg(s) as a local trade group.
func (s *Service) ClaimBrokerPosition(accountID int64, input executor.ClaimPositionInput) (store.TradeGroupRecord, error) {
	if accountID <= 0 {
		return store.TradeGroupRecord{}, invalidInput("invalid broker account id")
	}
	created, err := s.executor.ClaimBrokerPosition(accountID, input)
	if err != nil {
		return store.TradeGroupRecord{}, err
	}
	s.ReconcileRuntime()
	return created, nil
}
