package settings

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"

	"lazyoption/internal/store"
)

const (
	DefaultRiskFreeRate = 0.045
)

// ErrInvalidInput is returned when a settings update fails validation.
var ErrInvalidInput = errors.New("invalid settings")

// MarketDataSourceSpec describes a supported historical market data provider.
type MarketDataSourceSpec struct {
	Provider    string
	Label       string
	Description string
	EnvVar      string
	SettingKey  string
	LegacyKey   string
}

var supportedMarketDataSources = []MarketDataSourceSpec{
	{
		Provider:    "databento",
		Label:       "Databento",
		Description: "1-minute OPRA option quotes & US equity bars",
		EnvVar:      "DATABENTO_API_KEY",
		SettingKey:  store.KeyMarketDataDatabentoAPIKey,
		LegacyKey:   store.KeyDatabentoAPIKey,
	},
}

func findMarketDataSourceSpec(provider string) (MarketDataSourceSpec, bool) {
	p := strings.ToLower(strings.TrimSpace(provider))
	for _, spec := range supportedMarketDataSources {
		if spec.Provider == p {
			return spec, true
		}
	}
	return MarketDataSourceSpec{}, false
}

// IsSupportedMarketDataProvider reports whether provider is a registered historical data source.
func IsSupportedMarketDataProvider(provider string) bool {
	_, ok := findMarketDataSourceSpec(provider)
	return ok
}

// MarketDataSourceCredentials holds secret credentials for one historical market data source.
type MarketDataSourceCredentials struct {
	APIKey string
}

// MarketDataConfig groups all configured historical market data source credentials.
type MarketDataConfig struct {
	Sources map[string]MarketDataSourceCredentials
}

// MarketDataSourcePublic is the JSON-safe public status for a single historical market data source.
type MarketDataSourcePublic struct {
	Provider    string `json:"provider"`
	Label       string `json:"label"`
	Description string `json:"description"`
	Configured  bool   `json:"configured"`
	KeySet      bool   `json:"key_set"`
	EnvSet      bool   `json:"env_set"`
	EnvVar      string `json:"env_var"`
}

// MarketDataSettingsPublic groups all historical market data sources in PublicConfig.
type MarketDataSettingsPublic struct {
	Sources []MarketDataSourcePublic `json:"sources"`
}

// MarketDataSourceUpdate updates credentials for a single historical market data source.
type MarketDataSourceUpdate struct {
	Provider string `json:"provider"`
	APIKey   string `json:"api_key,omitempty"`
	ClearKey bool   `json:"clear_key,omitempty"`
}

// MarketDataSettingsUpdate groups market data source updates in UpdateInput.
type MarketDataSettingsUpdate struct {
	Sources []MarketDataSourceUpdate `json:"sources,omitempty"`
}

// Store defines the narrow persistence interface required by Manager.
// *store.SQLiteStore satisfies this interface automatically.
type Store interface {
	GetAllSettings() (map[string]string, error)
	SetSetting(key, value string) error
}

// Config holds the typed, resolved application settings snapshot.
type Config struct {
	RiskFreeRateMode    string
	RiskFreeRateManual  float64
	MarketData          MarketDataConfig
	MarketDataAccountID *int64
}

// PublicConfig is the JSON-safe representation of Config (omitting raw secret tokens).
type PublicConfig struct {
	RiskFreeRateMode    string                   `json:"risk_free_rate_mode"`
	RiskFreeRateManual  float64                  `json:"risk_free_rate_manual"`
	MarketData          MarketDataSettingsPublic `json:"market_data"`
	MarketDataAccountID *int64                   `json:"market_data_account_id"`
}

// ResolveMarketDataAPIKey returns the first non-empty key among override, saved settings, and provider env var.
func (c Config) ResolveMarketDataAPIKey(provider, override string) string {
	if k := strings.TrimSpace(override); k != "" {
		return k
	}
	spec, ok := findMarketDataSourceSpec(provider)
	if !ok {
		return ""
	}
	if cred, exists := c.MarketData.Sources[spec.Provider]; exists {
		if k := strings.TrimSpace(cred.APIKey); k != "" {
			return k
		}
	}
	if spec.EnvVar != "" {
		return strings.TrimSpace(os.Getenv(spec.EnvVar))
	}
	return ""
}

// ResolveDatabentoAPIKey returns the first non-empty key among override, saved settings, and DATABENTO_API_KEY env.
func (c Config) ResolveDatabentoAPIKey(override string) string {
	return c.ResolveMarketDataAPIKey("databento", override)
}

// ConfiguredMarketDataProviders returns provider IDs that currently have credentials configured (SQLite or env).
func (c Config) ConfiguredMarketDataProviders() []string {
	out := make([]string, 0, len(supportedMarketDataSources))
	for _, spec := range supportedMarketDataSources {
		if c.ResolveMarketDataAPIKey(spec.Provider, "") != "" {
			out = append(out, spec.Provider)
		}
	}
	return out
}

// HasConfiguredMarketDataSource reports whether at least one historical market data source is configured.
func (c Config) HasConfiguredMarketDataSource() bool {
	return len(c.ConfiguredMarketDataProviders()) > 0
}

// Public returns a JSON-safe DTO without raw secret tokens.
func (c Config) Public() PublicConfig {
	sources := make([]MarketDataSourcePublic, 0, len(supportedMarketDataSources))
	for _, spec := range supportedMarketDataSources {
		keySet := false
		if cred, ok := c.MarketData.Sources[spec.Provider]; ok && strings.TrimSpace(cred.APIKey) != "" {
			keySet = true
		}
		envSet := spec.EnvVar != "" && strings.TrimSpace(os.Getenv(spec.EnvVar)) != ""
		sources = append(sources, MarketDataSourcePublic{
			Provider:    spec.Provider,
			Label:       spec.Label,
			Description: spec.Description,
			Configured:  keySet || envSet,
			KeySet:      keySet,
			EnvSet:      envSet,
			EnvVar:      spec.EnvVar,
		})
	}
	return PublicConfig{
		RiskFreeRateMode:   c.RiskFreeRateMode,
		RiskFreeRateManual: c.RiskFreeRateManual,
		MarketData: MarketDataSettingsPublic{
			Sources: sources,
		},
		MarketDataAccountID: cloneInt64Ptr(c.MarketDataAccountID),
	}
}

// UpdateInput holds fields submitted to update settings.
type UpdateInput struct {
	RiskFreeRateMode         string                    `json:"risk_free_rate_mode"`
	RiskFreeRateManual       *float64                  `json:"risk_free_rate_manual"`
	MarketData               *MarketDataSettingsUpdate `json:"market_data,omitempty"`
	MarketDataAccountID      *int64                    `json:"market_data_account_id,omitempty"`
	ClearMarketDataAccountID bool                      `json:"clear_market_data_account_id,omitempty"`
}

// Manager maintains a single thread-safe, write-through in-memory Config backed by Store.
type Manager struct {
	mu    sync.RWMutex
	store Store
	cfg   Config
}

// NewManager loads persisted settings from Store and initializes a Manager.
func NewManager(st Store) (*Manager, error) {
	raw, err := st.GetAllSettings()
	if err != nil {
		return nil, fmt.Errorf("load settings: %w", err)
	}
	cfg := parseRawSettings(raw)

	return &Manager{
		store: st,
		cfg:   cfg,
	}, nil
}

// Get returns a concurrency-safe copy of the latest Config snapshot.
func (m *Manager) Get() Config {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := m.cfg
	out.MarketData = cloneMarketDataConfig(m.cfg.MarketData)
	out.MarketDataAccountID = cloneInt64Ptr(m.cfg.MarketDataAccountID)
	return out
}

// ClearMarketDataAccountIfMatches clears the in-memory MarketDataAccountID when that broker account is deleted.
func (m *Manager) ClearMarketDataAccountIfMatches(accountID int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cfg.MarketDataAccountID != nil && *m.cfg.MarketDataAccountID == accountID {
		m.cfg.MarketDataAccountID = nil
	}
}

// Update validates, persists to store, and atomically updates the in-memory Config.
func (m *Manager) Update(in UpdateInput) (Config, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	next := m.cfg
	next.MarketData = cloneMarketDataConfig(m.cfg.MarketData)

	updates := map[string]string{}

	if mode := strings.ToLower(strings.TrimSpace(in.RiskFreeRateMode)); mode != "" {
		if mode != "auto" && mode != "manual" {
			return Config{}, fmt.Errorf("%w: risk_free_rate_mode must be 'auto' or 'manual'", ErrInvalidInput)
		}
		next.RiskFreeRateMode = mode
		updates[store.KeyRiskFreeRateMode] = mode
	}

	if in.RiskFreeRateManual != nil {
		if *in.RiskFreeRateManual < 0 || *in.RiskFreeRateManual > 0.5 {
			return Config{}, fmt.Errorf("%w: risk_free_rate_manual must be between 0 and 0.5", ErrInvalidInput)
		}
		next.RiskFreeRateManual = *in.RiskFreeRateManual
		updates[store.KeyRiskFreeRateManual] = strconv.FormatFloat(*in.RiskFreeRateManual, 'f', 6, 64)
	}

	if in.MarketData != nil {
		for _, src := range in.MarketData.Sources {
			spec, ok := findMarketDataSourceSpec(src.Provider)
			if !ok {
				return Config{}, fmt.Errorf("%w: unsupported market data source %q", ErrInvalidInput, src.Provider)
			}
			if src.ClearKey {
				delete(next.MarketData.Sources, spec.Provider)
				updates[spec.SettingKey] = ""
				if spec.LegacyKey != "" {
					updates[spec.LegacyKey] = ""
				}
			}
			if key := strings.TrimSpace(src.APIKey); key != "" {
				next.MarketData.Sources[spec.Provider] = MarketDataSourceCredentials{APIKey: key}
				updates[spec.SettingKey] = key
			}
		}
	}

	if in.ClearMarketDataAccountID {
		next.MarketDataAccountID = nil
		updates[store.KeyMarketDataAccountID] = ""
	} else if in.MarketDataAccountID != nil {
		if *in.MarketDataAccountID <= 0 {
			return Config{}, fmt.Errorf("%w: market_data_account_id must be a positive broker account id", ErrInvalidInput)
		}
		v := *in.MarketDataAccountID
		next.MarketDataAccountID = &v
		updates[store.KeyMarketDataAccountID] = strconv.FormatInt(v, 10)
	}

	for k, v := range updates {
		if err := m.store.SetSetting(k, v); err != nil {
			return Config{}, err
		}
	}

	m.cfg = next
	out := next
	out.MarketData = cloneMarketDataConfig(next.MarketData)
	out.MarketDataAccountID = cloneInt64Ptr(next.MarketDataAccountID)
	return out, nil
}

func parseRawSettings(all map[string]string) Config {
	rateMode := strings.ToLower(strings.TrimSpace(all[store.KeyRiskFreeRateMode]))
	if rateMode != "manual" {
		rateMode = "auto"
	}
	manualRate := DefaultRiskFreeRate
	if raw := strings.TrimSpace(all[store.KeyRiskFreeRateManual]); raw != "" {
		if parsed, err := strconv.ParseFloat(raw, 64); err == nil && parsed >= 0 && parsed <= 0.5 {
			manualRate = parsed
		}
	}
	mdSources := make(map[string]MarketDataSourceCredentials, len(supportedMarketDataSources))
	for _, spec := range supportedMarketDataSources {
		key := strings.TrimSpace(all[spec.SettingKey])
		if key == "" && spec.LegacyKey != "" {
			key = strings.TrimSpace(all[spec.LegacyKey])
		}
		if key != "" {
			mdSources[spec.Provider] = MarketDataSourceCredentials{APIKey: key}
		}
	}
	var mdAccountID *int64
	if raw := strings.TrimSpace(all[store.KeyMarketDataAccountID]); raw != "" {
		if parsed, err := strconv.ParseInt(raw, 10, 64); err == nil && parsed > 0 {
			mdAccountID = &parsed
		}
	}
	return Config{
		RiskFreeRateMode:   rateMode,
		RiskFreeRateManual: manualRate,
		MarketData: MarketDataConfig{
			Sources: mdSources,
		},
		MarketDataAccountID: mdAccountID,
	}
}

func cloneInt64Ptr(p *int64) *int64 {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneMarketDataConfig(src MarketDataConfig) MarketDataConfig {
	out := MarketDataConfig{
		Sources: make(map[string]MarketDataSourceCredentials, len(src.Sources)),
	}
	for k, v := range src.Sources {
		out.Sources[k] = v
	}
	return out
}
