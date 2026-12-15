package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"lazyoption/internal/rates"
	"lazyoption/internal/settings"
)

// HealthStatus describes system health and active configuration mode.
type HealthStatus struct {
	Status              string `json:"status"`
	Version             string `json:"version"`
	BrokerConfigured    bool   `json:"broker_configured"`
	Mode                string `json:"mode"`
	BrokerAccountsCount int    `json:"broker_accounts_count"`
	DatabentoConfigured bool   `json:"databento_configured"`
}

// Health returns the current system health and broker configuration summary.
func (s *Service) Health() HealthStatus {
	cfg := s.settings.Get()
	accounts, _ := s.store.ListBrokerAccounts()

	brokerConfigured := len(accounts) > 0
	mode := "unconfigured"
	if brokerConfigured {
		hasProd := false
		for _, a := range accounts {
			if strings.EqualFold(a.Env, "production") {
				hasProd = true
				break
			}
		}
		if hasProd {
			mode = "live"
		} else {
			mode = "sandbox"
		}
	}

	return HealthStatus{
		Status:              "ok",
		Version:             Version,
		BrokerConfigured:    brokerConfigured,
		Mode:                mode,
		BrokerAccountsCount: len(accounts),
		DatabentoConfigured: cfg.ResolveDatabentoAPIKey("") != "",
	}
}

// GetSettings returns the JSON-safe public settings snapshot.
func (s *Service) GetSettings() settings.PublicConfig {
	return s.settings.Get().Public()
}

// UpdateSettings updates persisted runtime settings and returns the updated public config.
func (s *Service) UpdateSettings(input settings.UpdateInput) (settings.PublicConfig, error) {
	if !input.ClearMarketDataAccountID && input.MarketDataAccountID != nil {
		if *input.MarketDataAccountID <= 0 {
			return settings.PublicConfig{}, invalidInput("market_data_account_id must be a positive broker account id")
		}
		acc, err := s.store.GetBrokerAccount(*input.MarketDataAccountID)
		if err != nil {
			return settings.PublicConfig{}, err
		}
		if acc == nil {
			return settings.PublicConfig{}, invalidInput("selected market_data_account_id broker account not found")
		}
	}
	updated, err := s.settings.Update(input)
	if err != nil {
		if errors.Is(err, settings.ErrInvalidInput) {
			return settings.PublicConfig{}, fmt.Errorf("%w: %s", ErrInvalidInput, err.Error())
		}
		return settings.PublicConfig{}, fmt.Errorf("failed to save settings: %w", err)
	}
	s.publish(TopicSettings, "updated", 0, "Updated settings")
	return updated.Public(), nil
}

// SyncTreasuryRates fetches the latest US Treasury yield curves and caches them in settings.
func (s *Service) SyncTreasuryRates(ctx context.Context) (rates.YieldCurve, error) {
	curves, err := rates.FetchRecentTreasuryCurves(ctx, nil, s.treasuryBaseURL, time.Now())
	if err != nil {
		return rates.YieldCurve{}, fmt.Errorf("%w: failed to sync US Treasury yield curve: %v", ErrUpstream, err)
	}
	if err := s.settings.SaveTreasuryCurves(curves); err != nil {
		return rates.YieldCurve{}, fmt.Errorf("failed to cache treasury curve: %w", err)
	}
	s.publish(TopicSettings, "rates_synced", 0, "Synced US Treasury yield curve")
	return curves[0], nil
}
