package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"

	"lazyoption/internal/broker"
	"lazyoption/internal/rates"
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

// Config holds the typed, resolved application settings snapshot.
type Config struct {
	TradierEnv         string
	TradierAccountID   string
	TradierToken       string
	RiskFreeRateMode   string
	RiskFreeRateManual float64
	TreasuryCurve      *rates.YieldCurve
	MarketData         MarketDataConfig
}

// PublicConfig is the JSON-safe representation of Config (omitting raw secret tokens).
type PublicConfig struct {
	TradierEnv         string                   `json:"tradier_env"`
	TradierAccountID   string                   `json:"tradier_account_id"`
	TradierTokenSet    bool                     `json:"tradier_token_set"`
	RiskFreeRateMode   string                   `json:"risk_free_rate_mode"`
	RiskFreeRateManual float64                  `json:"risk_free_rate_manual"`
	TreasuryCurve      *rates.YieldCurve        `json:"treasury_curve"`
	MarketData         MarketDataSettingsPublic `json:"market_data"`
}

// TradierConfigured reports whether both token and account ID are set.
func (c Config) TradierConfigured() bool {
	return strings.TrimSpace(c.TradierToken) != "" && strings.TrimSpace(c.TradierAccountID) != ""
}

// ModeLabel returns "unconfigured", "live", or "sandbox".
func (c Config) ModeLabel() string {
	if !c.TradierConfigured() {
		return "unconfigured"
	}
	if strings.EqualFold(c.TradierEnv, "production") {
		return "live"
	}
	return "sandbox"
}

// BrokerCredentials returns normalized brokerage credentials from Config.
func (c Config) BrokerCredentials() broker.Credentials {
	env := strings.ToLower(strings.TrimSpace(c.TradierEnv))
	if env != "production" {
		env = "sandbox"
	}
	return broker.Credentials{
		Provider:  "tradier",
		Env:       env,
		AccountID: strings.TrimSpace(c.TradierAccountID),
		Token:     strings.TrimSpace(c.TradierToken),
	}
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
		TradierEnv:         c.TradierEnv,
		TradierAccountID:   c.TradierAccountID,
		TradierTokenSet:    strings.TrimSpace(c.TradierToken) != "",
		RiskFreeRateMode:   c.RiskFreeRateMode,
		RiskFreeRateManual: c.RiskFreeRateManual,
		TreasuryCurve:      cloneCurve(c.TreasuryCurve),
		MarketData: MarketDataSettingsPublic{
			Sources: sources,
		},
	}
}

// UpdateInput holds fields submitted to update settings.
type UpdateInput struct {
	TradierEnv         string                    `json:"tradier_env"`
	TradierAccountID   string                    `json:"tradier_account_id"`
	TradierToken       string                    `json:"tradier_token"`
	RiskFreeRateMode   string                    `json:"risk_free_rate_mode"`
	RiskFreeRateManual *float64                  `json:"risk_free_rate_manual"`
	MarketData         *MarketDataSettingsUpdate `json:"market_data,omitempty"`
}

// Manager maintains a single thread-safe, write-through in-memory Config backed by store.Store.
type Manager struct {
	mu    sync.RWMutex
	store store.Store
	cfg   Config
}

// NewManager loads persisted settings from store.Store and initializes a Manager.
func NewManager(st store.Store) (*Manager, error) {
	raw, err := st.GetAllSettings()
	if err != nil {
		return nil, fmt.Errorf("load settings: %w", err)
	}
	cfg := parseRawSettings(raw)

	latestRec, err := st.GetLatestTreasuryCurve()
	if err != nil {
		return nil, fmt.Errorf("load latest treasury curve: %w", err)
	}
	if latestRec != nil {
		var pts []rates.YieldPoint
		if err := json.Unmarshal([]byte(latestRec.PointsJSON), &pts); err == nil && len(pts) > 0 {
			cfg.TreasuryCurve = &rates.YieldCurve{
				AsOf:      latestRec.AsOf,
				Source:    latestRec.Source,
				FetchedAt: latestRec.FetchedAt,
				Points:    pts,
			}
		}
	}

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
	out.TreasuryCurve = cloneCurve(m.cfg.TreasuryCurve)
	out.MarketData = cloneMarketDataConfig(m.cfg.MarketData)
	return out
}

// Update validates, persists to store, and atomically updates the in-memory Config.
func (m *Manager) Update(in UpdateInput) (Config, error) {
	env := "sandbox"
	if strings.EqualFold(strings.TrimSpace(in.TradierEnv), "production") {
		env = "production"
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	next := m.cfg
	next.MarketData = cloneMarketDataConfig(m.cfg.MarketData)
	next.TradierEnv = env
	next.TradierAccountID = strings.TrimSpace(in.TradierAccountID)

	updates := map[string]string{
		store.KeyTradierEnv:       env,
		store.KeyTradierAccountID: next.TradierAccountID,
	}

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

	if tok := strings.TrimSpace(in.TradierToken); tok != "" {
		next.TradierToken = tok
		updates[store.KeyTradierToken] = tok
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

	for k, v := range updates {
		if err := m.store.SetSetting(k, v); err != nil {
			return Config{}, err
		}
	}

	m.cfg = next
	out := next
	out.TreasuryCurve = cloneCurve(next.TreasuryCurve)
	out.MarketData = cloneMarketDataConfig(next.MarketData)
	return out, nil
}

// SaveTreasuryCurves persists daily US Treasury yield curve snapshots and updates the in-memory latest curve.
func (m *Manager) SaveTreasuryCurves(curves []rates.YieldCurve) error {
	records := make([]store.TreasuryCurveRecord, 0, len(curves))
	var newest *rates.YieldCurve
	for i := range curves {
		c := curves[i]
		asOf := strings.TrimSpace(c.AsOf)
		if asOf == "" || len(c.Points) == 0 {
			continue
		}
		ptsJSON, err := json.Marshal(c.Points)
		if err != nil {
			return fmt.Errorf("serialize treasury curve points: %w", err)
		}
		src := strings.TrimSpace(c.Source)
		if src == "" {
			src = "us_treasury"
		}
		c.AsOf = asOf
		c.Source = src
		records = append(records, store.TreasuryCurveRecord{
			AsOf:       asOf,
			Source:     src,
			PointsJSON: string(ptsJSON),
			FetchedAt:  c.FetchedAt,
		})
		if newest == nil || c.AsOf >= newest.AsOf {
			cp := cloneCurve(&c)
			newest = cp
		}
	}
	if len(records) == 0 {
		return nil
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if err := m.store.SaveTreasuryCurves(records); err != nil {
		return err
	}
	if newest != nil && (m.cfg.TreasuryCurve == nil || newest.AsOf >= m.cfg.TreasuryCurve.AsOf) {
		m.cfg.TreasuryCurve = newest
	}
	return nil
}

// SetTreasuryCurve persists a single US Treasury yield curve and updates the in-memory snapshot.
func (m *Manager) SetTreasuryCurve(curve rates.YieldCurve) error {
	return m.SaveTreasuryCurves([]rates.YieldCurve{curve})
}

func parseRawSettings(all map[string]string) Config {
	env := strings.ToLower(strings.TrimSpace(all[store.KeyTradierEnv]))
	if env != "production" {
		env = "sandbox"
	}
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
	return Config{
		TradierEnv:         env,
		TradierAccountID:   strings.TrimSpace(all[store.KeyTradierAccountID]),
		TradierToken:       strings.TrimSpace(all[store.KeyTradierToken]),
		RiskFreeRateMode:   rateMode,
		RiskFreeRateManual: manualRate,
		MarketData: MarketDataConfig{
			Sources: mdSources,
		},
	}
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

func cloneCurve(src *rates.YieldCurve) *rates.YieldCurve {
	if src == nil {
		return nil
	}
	cp := *src
	if src.Points != nil {
		cp.Points = make([]rates.YieldPoint, len(src.Points))
		copy(cp.Points, src.Points)
	}
	return &cp
}
