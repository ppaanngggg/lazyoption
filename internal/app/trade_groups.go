package app

import (
	"context"
	"fmt"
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

// ListTradeGroupsPage returns paginated trade groups matching the filter along with the total SQL count.
func (s *Service) ListTradeGroupsPage(filter store.TradeGroupFilter) ([]store.TradeGroupRecord, int, error) {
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
	total, err := s.store.CountTradeGroups(filter)
	if err != nil {
		return nil, 0, err
	}
	items, err := s.store.ListTradeGroups(filter)
	if err != nil {
		return nil, 0, err
	}
	if items == nil {
		items = []store.TradeGroupRecord{}
	}
	return items, total, nil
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
	s.publish(TopicTradeGroups, "closing", id, fmt.Sprintf("Closing trade group #%d", id))
	s.publish(TopicOrders, "created", ord.ID, fmt.Sprintf("Placed close order #%d", ord.ID))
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
	s.publish(TopicTradeGroups, "marked", id, fmt.Sprintf("Marked trade group #%d (%s)", id, updated.Status))
	if updated.BrokerAccountID != nil {
		s.refreshAccountDriftBestEffort(*updated.BrokerAccountID)
	}
	return updated, nil
}

// DeleteTradeGroup deletes a trade group record by ID.
func (s *Service) DeleteTradeGroup(id int64) error {
	if id <= 0 {
		return invalidInput("invalid trade group id")
	}
	existing, _ := s.store.GetTradeGroup(id)
	if err := s.store.DeleteTradeGroup(id); err != nil {
		return err
	}
	s.ReconcileRuntime()
	s.publish(TopicTradeGroups, "deleted", id, fmt.Sprintf("Deleted trade group #%d", id))
	if existing != nil && existing.BrokerAccountID != nil {
		s.refreshAccountDriftBestEffort(*existing.BrokerAccountID)
	}
	return nil
}

// ReconcileBrokerAccount compares local open trade groups against live broker positions
// and updates the cached drift summary + SSE alerts.
func (s *Service) ReconcileBrokerAccount(ctx context.Context, accountID int64) (executor.AccountReconciliation, error) {
	if accountID <= 0 {
		return executor.AccountReconciliation{}, invalidInput("invalid broker account id")
	}
	rep, err := s.executor.ReconcileAccount(ctx, accountID)
	if err != nil {
		return executor.AccountReconciliation{}, err
	}
	accName := ""
	if acc, aErr := s.store.GetBrokerAccount(accountID); aErr == nil && acc != nil {
		accName = acc.Name
	}
	s.recordAccountDrift(rep.BrokerAccountID, accName, rep.DriftCount)
	return rep, nil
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
	s.publish(TopicTradeGroups, "claimed", created.ID, fmt.Sprintf("Claimed position into trade group #%d", created.ID))
	s.refreshAccountDriftBestEffort(accountID)
	return created, nil
}

// SettleExpiredPositions runs a forced broker order sync followed by immediate expiration/assignment
// settlement for any open TradeGroups whose option legs have expired, then updates EOD snapshots,
// reconciliation cache, and SSE subscribers.
func (s *Service) SettleExpiredPositions(ctx context.Context) {
	updated, err := s.executor.SettleExpiredPositions(ctx)
	if err != nil {
		// Log best-effort; Runtime will automatically retry on subsequent ticks while groups remain open.
		return
	}
	if updated <= 0 {
		return
	}
	s.ReconcileRuntime()
	s.publish(TopicOrders, "synced", 0, "Synced EOD orders before expiration settlement")
	s.publish(TopicTradeGroups, "settled", 0, fmt.Sprintf("Auto-settled expired option position(s) (%d update(s))", updated))
	s.captureEODEquitySnapshots(ctx)
	s.ReconcileActiveAccounts(ctx)
}
