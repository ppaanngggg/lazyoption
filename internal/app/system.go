package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"lazyoption/internal/marketclock"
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

// PublicSettings is the JSON-safe public settings view combining settings.PublicConfig
// with the latest cached US Treasury yield curve from rates.Manager.
type PublicSettings struct {
	settings.PublicConfig
	TreasuryCurve *rates.YieldCurve                `json:"treasury_curve"`
	EventCalendar *marketclock.EventCalendarStatus `json:"event_calendar,omitempty"`
}

func (s *Service) publicSettings(pub settings.PublicConfig) PublicSettings {
	var curve *rates.YieldCurve
	if s.rates != nil {
		curve = s.rates.GetCurve()
	}
	eventCal := marketclock.EventCalendarSummary("FOMC")
	return PublicSettings{
		PublicConfig:  pub,
		TreasuryCurve: curve,
		EventCalendar: eventCal,
	}
}

// GetSettings returns the JSON-safe public settings snapshot.
func (s *Service) GetSettings() PublicSettings {
	return s.publicSettings(s.settings.Get().Public())
}

// UpdateSettings updates persisted runtime settings and returns the updated public config.
func (s *Service) UpdateSettings(input settings.UpdateInput) (PublicSettings, error) {
	if !input.ClearMarketDataAccountID && input.MarketDataAccountID != nil {
		if *input.MarketDataAccountID <= 0 {
			return PublicSettings{}, invalidInput("market_data_account_id must be a positive broker account id")
		}
		acc, err := s.store.GetBrokerAccount(*input.MarketDataAccountID)
		if err != nil {
			return PublicSettings{}, err
		}
		if acc == nil {
			return PublicSettings{}, invalidInput("selected market_data_account_id broker account not found")
		}
	}
	updated, err := s.settings.Update(input)
	if err != nil {
		if errors.Is(err, settings.ErrInvalidInput) {
			return PublicSettings{}, fmt.Errorf("%w: %s", ErrInvalidInput, err.Error())
		}
		return PublicSettings{}, fmt.Errorf("failed to save settings: %w", err)
	}
	s.publish(TopicSettings, "updated", 0, "Updated settings")
	return s.publicSettings(updated.Public()), nil
}

// SyncTreasuryRates fetches the latest US Treasury yield curves and caches them in rates.Manager.
func (s *Service) SyncTreasuryRates(ctx context.Context) (rates.YieldCurve, error) {
	if s.rates == nil {
		return rates.YieldCurve{}, fmt.Errorf("rates manager not configured")
	}
	curve, err := s.rates.SyncFromTreasury(ctx)
	if err != nil {
		return rates.YieldCurve{}, fmt.Errorf("%w: failed to sync US Treasury yield curve: %v", ErrUpstream, err)
	}
	s.publish(TopicSettings, "rates_synced", 0, "Synced US Treasury yield curve")
	return curve, nil
}

func (s *Service) eventCalendarFilePath() string {
	return filepath.Join(s.dataDir, "market", "calendar", "fomc.json")
}

func (s *Service) loadSyncedEventCalendar() error {
	path := s.eventCalendarFilePath()
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	_, err = marketclock.SetEventCalendar(raw)
	return err
}

func (s *Service) writeSyncedEventCalendar(raw []byte) error {
	path := s.eventCalendarFilePath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "fomc-*.json.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer func() { _ = os.Remove(tmpPath) }()
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpPath, path)
}

// SyncEventCalendar fetches the official FOMC meeting calendar, persists a local snapshot
// under data/market/calendar/fomc.json, and activates it for event filters.
func (s *Service) SyncEventCalendar(ctx context.Context) (marketclock.EventCalendarStatus, error) {
	raw, err := marketclock.FetchFOMCCalendarJSON(ctx, s.eventCalendarClient, s.eventCalendarURL, time.Now())
	if err != nil {
		return marketclock.EventCalendarStatus{}, fmt.Errorf("%w: failed to sync FOMC event calendar: %v", ErrUpstream, err)
	}
	if err := s.writeSyncedEventCalendar(raw); err != nil {
		return marketclock.EventCalendarStatus{}, fmt.Errorf("persist synced FOMC calendar: %w", err)
	}
	status, err := marketclock.SetEventCalendar(raw)
	if err != nil {
		return marketclock.EventCalendarStatus{}, fmt.Errorf("%w: invalid synced FOMC calendar: %v", ErrUpstream, err)
	}
	s.publish(TopicSettings, "event_calendar_synced", 0, "Synced FOMC event calendar")
	return status, nil
}
