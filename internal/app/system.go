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

// BrokerAccountSummary is a compact public summary of the default broker account.
type BrokerAccountSummary struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Provider string `json:"provider"`
	Env      string `json:"env"`
}

// HealthStatus describes system health and active configuration mode.
type HealthStatus struct {
	Status               string                `json:"status"`
	Version              string                `json:"version"`
	TradierConfigured    bool                  `json:"tradier_configured"`
	Mode                 string                `json:"mode"`
	BrokerAccountsCount  int                   `json:"broker_accounts_count"`
	DefaultBrokerAccount *BrokerAccountSummary `json:"default_broker_account"`
	DatabentoConfigured  bool                  `json:"databento_configured"`
}

// Health returns the current system health and broker configuration summary.
func (s *Service) Health() HealthStatus {
	cfg := s.settings.Get()
	accounts, _ := s.store.ListBrokerAccounts()

	var defaultSummary *BrokerAccountSummary
	tradierConfigured := cfg.TradierConfigured()
	mode := cfg.ModeLabel()

	if len(accounts) > 0 {
		def := accounts[0]
		for _, a := range accounts {
			if a.IsDefault {
				def = a
				break
			}
		}
		tradierConfigured = true
		if strings.EqualFold(def.Env, "production") {
			mode = "live"
		} else {
			mode = "sandbox"
		}
		defaultSummary = &BrokerAccountSummary{
			ID:       def.ID,
			Name:     def.Name,
			Provider: def.Provider,
			Env:      def.Env,
		}
	}

	return HealthStatus{
		Status:               "ok",
		Version:              Version,
		TradierConfigured:    tradierConfigured,
		Mode:                 mode,
		BrokerAccountsCount:  len(accounts),
		DefaultBrokerAccount: defaultSummary,
		DatabentoConfigured:  cfg.ResolveDatabentoAPIKey("") != "",
	}
}

// GetSettings returns the JSON-safe public settings snapshot.
func (s *Service) GetSettings() settings.PublicConfig {
	return s.settings.Get().Public()
}

// UpdateSettings updates persisted runtime settings and returns the updated public config.
func (s *Service) UpdateSettings(input settings.UpdateInput) (settings.PublicConfig, error) {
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
