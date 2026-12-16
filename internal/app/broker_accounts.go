package app

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"lazyoption/internal/broker"
	"lazyoption/internal/engine"
	"lazyoption/internal/executor"
	"lazyoption/internal/marketclock"
	"lazyoption/internal/store"
)

// BrokerAccountInput holds fields for creating or fully updating a broker account.
type BrokerAccountInput struct {
	Name       string                   `json:"name"`
	Provider   string                   `json:"provider"`
	Env        string                   `json:"env"`
	AccountID  string                   `json:"account_id"`
	Token      string                   `json:"token"`
	RiskPolicy engine.PortfolioRiskSpec `json:"risk_policy"`
}

// BrokerAccountPatch holds optional fields for partially updating an existing broker account.
type BrokerAccountPatch struct {
	Name       *string                   `json:"name,omitempty"`
	Provider   *string                   `json:"provider,omitempty"`
	Env        *string                   `json:"env,omitempty"`
	AccountID  *string                   `json:"account_id,omitempty"`
	Token      *string                   `json:"token,omitempty"`
	RiskPolicy *engine.PortfolioRiskSpec `json:"risk_policy,omitempty"`
}

func validateBrokerAccountInput(req *BrokerAccountInput, requireToken bool) string {
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		return "account name is required"
	}
	req.Provider = strings.ToLower(strings.TrimSpace(req.Provider))
	if req.Provider == "" {
		req.Provider = "alpaca"
	}
	if req.Provider != "alpaca" {
		return "unsupported broker provider (supported: 'alpaca')"
	}
	req.Env = strings.ToLower(strings.TrimSpace(req.Env))
	if req.Env == "" {
		req.Env = "sandbox"
	}
	if req.Env != "sandbox" && req.Env != "production" {
		return "env must be 'sandbox' or 'production'"
	}
	req.AccountID = strings.TrimSpace(req.AccountID)
	if req.AccountID == "" {
		return "account_id is required"
	}
	req.Token = strings.TrimSpace(req.Token)
	if requireToken && req.Token == "" {
		return "token is required"
	}
	if err := engine.ValidatePortfolioRisk(req.RiskPolicy); err != nil {
		return err.Error()
	}
	return ""
}

// ListBrokerAccounts returns all configured broker accounts (tokens omitted).
func (s *Service) ListBrokerAccounts() ([]store.BrokerAccountRecord, error) {
	return s.store.ListBrokerAccounts()
}

// GetBrokerAccount returns a single broker account by ID (token cleared for safe transport).
func (s *Service) GetBrokerAccount(id int64) (store.BrokerAccountRecord, error) {
	if id <= 0 {
		return store.BrokerAccountRecord{}, invalidInput("invalid broker account id")
	}
	acc, err := s.store.GetBrokerAccount(id)
	if err != nil {
		return store.BrokerAccountRecord{}, err
	}
	if acc == nil {
		return store.BrokerAccountRecord{}, ErrNotFound
	}
	acc.Token = ""
	return *acc, nil
}

// CreateBrokerAccount validates and creates a new broker account.
func (s *Service) CreateBrokerAccount(input BrokerAccountInput) (store.BrokerAccountRecord, error) {
	if msg := validateBrokerAccountInput(&input, true); msg != "" {
		return store.BrokerAccountRecord{}, invalidInput(msg)
	}
	created, err := s.store.CreateBrokerAccount(store.BrokerAccountRecord{
		Name:       input.Name,
		Provider:   input.Provider,
		Env:        input.Env,
		AccountID:  input.AccountID,
		Token:      input.Token,
		RiskPolicy: input.RiskPolicy,
	})
	if err != nil {
		return store.BrokerAccountRecord{}, err
	}
	s.ReconcileRuntime()
	s.publish(TopicBrokerAccounts, "created", created.ID, fmt.Sprintf("Added broker account: %s", created.Name))
	return created, nil
}

// UpdateBrokerAccount validates and replaces an existing broker account's fields.
func (s *Service) UpdateBrokerAccount(id int64, input BrokerAccountInput) (store.BrokerAccountRecord, error) {
	if id <= 0 {
		return store.BrokerAccountRecord{}, invalidInput("invalid broker account id")
	}
	if msg := validateBrokerAccountInput(&input, false); msg != "" {
		return store.BrokerAccountRecord{}, invalidInput(msg)
	}
	updated, err := s.store.UpdateBrokerAccount(store.BrokerAccountRecord{
		ID:         id,
		Name:       input.Name,
		Provider:   input.Provider,
		Env:        input.Env,
		AccountID:  input.AccountID,
		Token:      input.Token,
		RiskPolicy: input.RiskPolicy,
	})
	if err != nil {
		return store.BrokerAccountRecord{}, err
	}
	s.ReconcileRuntime()
	s.publish(TopicBrokerAccounts, "updated", updated.ID, fmt.Sprintf("Updated broker account: %s", updated.Name))
	return updated, nil
}

// PatchBrokerAccount merges non-nil patch fields onto an existing broker account and updates it.
func (s *Service) PatchBrokerAccount(id int64, patch BrokerAccountPatch) (store.BrokerAccountRecord, error) {
	if id <= 0 {
		return store.BrokerAccountRecord{}, invalidInput("invalid broker account id")
	}
	existing, err := s.store.GetBrokerAccount(id)
	if err != nil {
		return store.BrokerAccountRecord{}, err
	}
	if existing == nil {
		return store.BrokerAccountRecord{}, ErrNotFound
	}

	input := BrokerAccountInput{
		Name:       existing.Name,
		Provider:   existing.Provider,
		Env:        existing.Env,
		AccountID:  existing.AccountID,
		Token:      "",
		RiskPolicy: existing.RiskPolicy,
	}
	if patch.Name != nil {
		input.Name = *patch.Name
	}
	if patch.Provider != nil {
		input.Provider = *patch.Provider
	}
	if patch.Env != nil {
		input.Env = *patch.Env
	}
	if patch.AccountID != nil {
		input.AccountID = *patch.AccountID
	}
	if patch.Token != nil {
		input.Token = *patch.Token
	}
	if patch.RiskPolicy != nil {
		input.RiskPolicy = *patch.RiskPolicy
	}

	return s.UpdateBrokerAccount(id, input)
}

// DeleteBrokerAccount removes a broker account by ID, cleans up its account-strategy bindings, and clears market_data_account_id if matched.
func (s *Service) DeleteBrokerAccount(id int64) error {
	if id <= 0 {
		return invalidInput("invalid broker account id")
	}
	if err := s.store.DeleteBrokerAccount(id); err != nil {
		return err
	}
	s.driftMu.Lock()
	delete(s.driftByAccount, id)
	s.driftMu.Unlock()
	s.settings.ClearMarketDataAccountIfMatches(id)
	s.ReconcileRuntime()
	s.publish(TopicAccountStrategies, "deleted", id, fmt.Sprintf("Cleaned up strategy bindings for broker account #%d", id))
	s.publish(TopicSettings, "updated", id, "Cleared market data account if matched")
	s.publish(TopicBrokerAccounts, "deleted", id, fmt.Sprintf("Deleted broker account #%d", id))
	return nil
}

// GetBrokerAccountPortfolio fetches live balances and positions for a broker account
// and records today's daily equity snapshot.
func (s *Service) GetBrokerAccountPortfolio(ctx context.Context, id int64) (executor.AccountPortfolio, error) {
	if id <= 0 {
		return executor.AccountPortfolio{}, invalidInput("invalid broker account id")
	}
	portfolio, err := s.executor.GetAccountPortfolio(ctx, id)
	if err != nil {
		return executor.AccountPortfolio{}, err
	}
	if portfolio.Balance.TotalEquity > 0 || portfolio.Balance.TotalCash > 0 {
		s.recordAccountEquitySnapshot(id, portfolio.Balance, time.Now())
	}
	return portfolio, nil
}

// ListBrokerAccountEquitySnapshots returns persisted daily equity snapshots for a broker account.
func (s *Service) ListBrokerAccountEquitySnapshots(id int64, fromDate, toDate string, limit int) ([]store.AccountEquitySnapshotRecord, error) {
	if id <= 0 {
		return nil, invalidInput("invalid broker account id")
	}
	acc, err := s.store.GetBrokerAccount(id)
	if err != nil {
		return nil, err
	}
	if acc == nil {
		return nil, ErrNotFound
	}
	return s.store.ListAccountEquitySnapshots(id, fromDate, toDate, limit)
}

// BrokerAccountOrder represents a live raw broker order enriched with optional local LazyOption linkage.
type BrokerAccountOrder struct {
	broker.BrokerOrder
	LocalOrderID      *int64 `json:"local_order_id,omitempty"`
	LocalStrategyName string `json:"local_strategy_name,omitempty"`
	LocalTradeGroupID *int64 `json:"local_trade_group_id,omitempty"`
}

// ListBrokerAccountOrders fetches live orders directly from the brokerage for the given account
// and annotates any orders linked to local LazyOption trade_orders.
func (s *Service) ListBrokerAccountOrders(ctx context.Context, id int64) ([]BrokerAccountOrder, error) {
	if id <= 0 {
		return nil, invalidInput("invalid broker account id")
	}
	acc, err := s.store.GetBrokerAccount(id)
	if err != nil {
		return nil, err
	}
	if acc == nil {
		return nil, ErrNotFound
	}
	creds := broker.Credentials{
		Provider:  acc.Provider,
		Env:       acc.Env,
		AccountID: acc.AccountID,
		Token:     acc.Token,
	}
	client, _, err := s.executor.ResolveTradingBroker(creds)
	if err != nil {
		return nil, err
	}
	rawOrders, err := client.GetOrders(ctx, creds.AccountID)
	if err != nil {
		return nil, fmt.Errorf("%w: fetch broker orders: %v", ErrUpstream, err)
	}

	localOrders, _ := s.store.ListTradeOrders(store.TradeOrderFilter{
		BrokerAccountID: &id,
		Limit:           500,
	})
	byBrokerID := make(map[string]store.TradeOrderRecord, len(localOrders))
	byTag := make(map[string]store.TradeOrderRecord, len(localOrders))
	for _, lo := range localOrders {
		if lo.BrokerOrderID != "" {
			byBrokerID[lo.BrokerOrderID] = lo
		}
		if tag := strings.TrimSpace(lo.ClientTag); tag != "" {
			byTag[tag] = lo
		}
	}

	out := make([]BrokerAccountOrder, 0, len(rawOrders))
	for _, bo := range rawOrders {
		item := BrokerAccountOrder{BrokerOrder: bo}
		if lo, ok := byBrokerID[bo.ID]; ok {
			oid := lo.ID
			item.LocalOrderID = &oid
			item.LocalStrategyName = lo.StrategyName
			item.LocalTradeGroupID = lo.TradeGroupID
		} else if tag := strings.TrimSpace(bo.Tag); tag != "" {
			if lo, ok := byTag[tag]; ok {
				oid := lo.ID
				item.LocalOrderID = &oid
				item.LocalStrategyName = lo.StrategyName
				item.LocalTradeGroupID = lo.TradeGroupID
			}
		}
		out = append(out, item)
	}
	return out, nil
}

// CancelBrokerAccountOrder cancels a raw broker order directly at the brokerage and syncs local orders.
func (s *Service) CancelBrokerAccountOrder(ctx context.Context, id int64, brokerOrderID string) error {
	if id <= 0 {
		return invalidInput("invalid broker account id")
	}
	brokerOrderID = strings.TrimSpace(brokerOrderID)
	if brokerOrderID == "" {
		return invalidInput("broker_order_id is required")
	}
	acc, err := s.store.GetBrokerAccount(id)
	if err != nil {
		return err
	}
	if acc == nil {
		return ErrNotFound
	}
	creds := broker.Credentials{
		Provider:  acc.Provider,
		Env:       acc.Env,
		AccountID: acc.AccountID,
		Token:     acc.Token,
	}
	client, _, err := s.executor.ResolveTradingBroker(creds)
	if err != nil {
		return err
	}
	if err := client.CancelOrder(ctx, creds.AccountID, brokerOrderID); err != nil {
		_, _ = s.SyncOrders(ctx, &id)
		return fmt.Errorf("%w: cancel broker order %s: %v", ErrUpstream, brokerOrderID, err)
	}
	_, _ = s.SyncOrders(ctx, &id)
	s.publish(TopicOrders, "canceled", id, fmt.Sprintf("Canceled broker order %s on account #%d", brokerOrderID, id))
	return nil
}

// AccountDriftStatus holds the latest background/on-demand reconciliation drift state for one account.
type AccountDriftStatus struct {
	BrokerAccountID   int64  `json:"broker_account_id"`
	BrokerAccountName string `json:"broker_account_name"`
	DriftCount        int    `json:"drift_count"`
	CheckedAt         string `json:"checked_at"`
}

// ReconciliationSummary aggregates cached drift status across all checked broker accounts.
type ReconciliationSummary struct {
	TotalDriftCount int                  `json:"total_drift_count"`
	Accounts        []AccountDriftStatus `json:"accounts"`
}

// GetReconciliationSummary returns the latest cached reconciliation drift summary across all accounts
// without issuing any live broker API requests.
func (s *Service) GetReconciliationSummary() ReconciliationSummary {
	s.driftMu.RLock()
	defer s.driftMu.RUnlock()

	accounts := make([]AccountDriftStatus, 0, len(s.driftByAccount))
	total := 0
	for _, st := range s.driftByAccount {
		accounts = append(accounts, st)
		total += st.DriftCount
	}
	sort.Slice(accounts, func(i, j int) bool {
		return accounts[i].BrokerAccountID < accounts[j].BrokerAccountID
	})
	return ReconciliationSummary{
		TotalDriftCount: total,
		Accounts:        accounts,
	}
}

func (s *Service) recordAccountDrift(accID int64, accName string, driftCount int) {
	nowTS := time.Now().UTC().Format(time.RFC3339)

	s.driftMu.Lock()
	prev, hadPrev := s.driftByAccount[accID]
	s.driftByAccount[accID] = AccountDriftStatus{
		BrokerAccountID:   accID,
		BrokerAccountName: accName,
		DriftCount:        driftCount,
		CheckedAt:         nowTS,
	}
	s.driftMu.Unlock()

	stateChanged := (!hadPrev && driftCount > 0) || (hadPrev && prev.DriftCount != driftCount)
	if !stateChanged {
		return
	}
	if driftCount > 0 {
		s.publish(TopicReconciliation, "drift", accID, fmt.Sprintf("Position drift detected on %s (%d item(s))", accName, driftCount))
	} else {
		s.publish(TopicReconciliation, "synced", accID, fmt.Sprintf("Position drift resolved on %s", accName))
	}
}

func (s *Service) refreshAccountDriftBestEffort(accountID int64) {
	if accountID <= 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _ = s.ReconcileBrokerAccount(ctx, accountID)
}

func (s *Service) recordAccountEquitySnapshot(accountID int64, bal broker.Balance, now time.Time) {
	if accountID <= 0 || (bal.TotalEquity <= 0 && bal.TotalCash <= 0) {
		return
	}
	realizedPL, _ := s.store.GetAccountRealizedPL(accountID)
	_ = s.store.UpsertAccountEquitySnapshot(store.AccountEquitySnapshotRecord{
		BrokerAccountID: accountID,
		TradingDate:     now.In(marketclock.NYLocation()).Format("2006-01-02"),
		Timestamp:       now.UTC().Format(time.RFC3339),
		TotalEquity:     bal.TotalEquity,
		TotalCash:       bal.TotalCash,
		OptionBP:        bal.OptionBP,
		UnrealizedPL:    bal.UnrealizedPL,
		RealizedPL:      realizedPL,
	})
}

// ReconcileActiveAccounts runs lightweight position reconciliation for all broker accounts
// that have open trade groups, enabled account-strategy bindings, or cached positive drift.
func (s *Service) ReconcileActiveAccounts(ctx context.Context) {
	accIDs := make(map[int64]bool)
	enabledTrue := true
	if bindings, err := s.store.ListAccountStrategies(store.AccountStrategyFilter{
		Enabled: &enabledTrue,
	}); err == nil {
		for _, b := range bindings {
			accIDs[b.BrokerAccountID] = true
		}
	}
	if groups, err := s.store.ListTradeGroups(store.TradeGroupFilter{Status: "open", Limit: 500}); err == nil {
		for _, g := range groups {
			if g.BrokerAccountID != nil {
				accIDs[*g.BrokerAccountID] = true
			}
		}
	}
	s.driftMu.RLock()
	for accID, st := range s.driftByAccount {
		if st.DriftCount > 0 {
			accIDs[accID] = true
		}
	}
	s.driftMu.RUnlock()
	for accID := range accIDs {
		if ctx.Err() != nil {
			return
		}
		_, _ = s.ReconcileBrokerAccount(ctx, accID)
	}
}

// captureEODEquitySnapshots records a daily EOD equity snapshot for every active broker account
// (accounts with open trade groups or enabled account-strategy bindings), ensuring days with
// open positions and zero scheduled scans still capture EOD equity history.
func (s *Service) captureEODEquitySnapshots(ctx context.Context) {
	accIDs := make(map[int64]bool)
	enabledTrue := true
	if bindings, err := s.store.ListAccountStrategies(store.AccountStrategyFilter{Enabled: &enabledTrue}); err == nil {
		for _, b := range bindings {
			accIDs[b.BrokerAccountID] = true
		}
	}
	if groups, err := s.store.ListTradeGroups(store.TradeGroupFilter{Status: "open", Limit: 500}); err == nil {
		for _, g := range groups {
			if g.BrokerAccountID != nil {
				accIDs[*g.BrokerAccountID] = true
			}
		}
	}
	if len(accIDs) == 0 {
		return
	}

	now := time.Now()
	for accID := range accIDs {
		if ctx.Err() != nil {
			return
		}
		acc, err := s.store.GetBrokerAccount(accID)
		if err != nil || acc == nil {
			continue
		}
		creds := broker.Credentials{
			Provider:  acc.Provider,
			Env:       acc.Env,
			AccountID: acc.AccountID,
			Token:     acc.Token,
		}
		client, mode, rErr := s.executor.ResolveTradingBroker(creds)
		if rErr != nil || mode == "replay" {
			continue
		}
		bal, bErr := client.GetBalances(ctx, creds.AccountID)
		if bErr != nil {
			continue
		}
		s.recordAccountEquitySnapshot(accID, bal, now)
	}
}
