package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"lazyoption/internal/engine"
	"lazyoption/internal/executor"
	"lazyoption/internal/scheduler"
	"lazyoption/internal/store"
)

// BrokerAccountInput holds fields for creating or fully updating a broker account.
type BrokerAccountInput struct {
	Name       string                   `json:"name"`
	Provider   string                   `json:"provider"`
	Env        string                   `json:"env"`
	AccountID  string                   `json:"account_id"`
	Token      string                   `json:"token"`
	IsDefault  bool                     `json:"is_default"`
	RiskPolicy engine.PortfolioRiskSpec `json:"risk_policy"`
}

// BrokerAccountPatch holds optional fields for partially updating an existing broker account.
type BrokerAccountPatch struct {
	Name       *string                   `json:"name,omitempty"`
	Provider   *string                   `json:"provider,omitempty"`
	Env        *string                   `json:"env,omitempty"`
	AccountID  *string                   `json:"account_id,omitempty"`
	Token      *string                   `json:"token,omitempty"`
	IsDefault  *bool                     `json:"is_default,omitempty"`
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
		IsDefault:  input.IsDefault,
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
		IsDefault:  input.IsDefault,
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
		IsDefault:  existing.IsDefault,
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
	if patch.IsDefault != nil {
		input.IsDefault = *patch.IsDefault
	}
	if patch.RiskPolicy != nil {
		input.RiskPolicy = *patch.RiskPolicy
	}

	return s.UpdateBrokerAccount(id, input)
}

// DeleteBrokerAccount removes a broker account by ID.
func (s *Service) DeleteBrokerAccount(id int64) error {
	if id <= 0 {
		return invalidInput("invalid broker account id")
	}
	if err := s.store.DeleteBrokerAccount(id); err != nil {
		return err
	}
	s.ReconcileRuntime()
	s.publish(TopicBrokerAccounts, "deleted", id, fmt.Sprintf("Deleted broker account #%d", id))
	return nil
}

// SetDefaultBrokerAccount marks the given broker account as default and returns the updated list.
func (s *Service) SetDefaultBrokerAccount(id int64) ([]store.BrokerAccountRecord, error) {
	if id <= 0 {
		return nil, invalidInput("invalid broker account id")
	}
	if err := s.store.SetDefaultBrokerAccount(id); err != nil {
		return nil, err
	}
	s.publish(TopicBrokerAccounts, "default_changed", id, fmt.Sprintf("Set default broker account #%d", id))
	return s.store.ListBrokerAccounts()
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
		now := time.Now()
		_ = s.store.UpsertAccountEquitySnapshot(store.AccountEquitySnapshotRecord{
			BrokerAccountID: id,
			TradingDate:     now.In(scheduler.NYLocation()).Format("2006-01-02"),
			Timestamp:       now.UTC().Format(time.RFC3339),
			TotalEquity:     portfolio.Balance.TotalEquity,
			TotalCash:       portfolio.Balance.TotalCash,
			OptionBP:        portfolio.Balance.OptionBP,
			UnrealizedPL:    portfolio.Balance.UnrealizedPL,
		})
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
