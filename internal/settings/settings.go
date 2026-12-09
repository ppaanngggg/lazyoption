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
	DefaultScanScheduleCron = "0 10 * * 1-5"
	DefaultRiskFreeRate     = 0.045
)

// ErrInvalidInput is returned when a settings update fails validation.
var ErrInvalidInput = errors.New("invalid settings")

// Config holds the typed, resolved application settings snapshot.
type Config struct {
	TradierEnv          string
	TradierAccountID    string
	TradierToken        string
	ScanScheduleEnabled bool
	ScanScheduleCron    string
	RiskFreeRateMode    string
	RiskFreeRateManual  float64
	TreasuryCurve       *rates.YieldCurve
	DatabentoAPIKey     string
}

// PublicConfig is the JSON-safe representation of Config (omitting raw secret tokens).
type PublicConfig struct {
	TradierEnv          string            `json:"tradier_env"`
	TradierAccountID    string            `json:"tradier_account_id"`
	TradierTokenSet     bool              `json:"tradier_token_set"`
	ScanScheduleEnabled bool              `json:"scan_schedule_enabled"`
	ScanScheduleCron    string            `json:"scan_schedule_cron"`
	RiskFreeRateMode    string            `json:"risk_free_rate_mode"`
	RiskFreeRateManual  float64           `json:"risk_free_rate_manual"`
	TreasuryCurve       *rates.YieldCurve `json:"treasury_curve"`
	DatabentoAPIKeySet  bool              `json:"databento_api_key_set"`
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

// ResolveDatabentoAPIKey returns the first non-empty key among override, saved settings, and DATABENTO_API_KEY env.
func (c Config) ResolveDatabentoAPIKey(override string) string {
	if k := strings.TrimSpace(override); k != "" {
		return k
	}
	if k := strings.TrimSpace(c.DatabentoAPIKey); k != "" {
		return k
	}
	return strings.TrimSpace(os.Getenv("DATABENTO_API_KEY"))
}

// Public returns a JSON-safe DTO without raw secret tokens.
func (c Config) Public() PublicConfig {
	return PublicConfig{
		TradierEnv:          c.TradierEnv,
		TradierAccountID:    c.TradierAccountID,
		TradierTokenSet:     strings.TrimSpace(c.TradierToken) != "",
		ScanScheduleEnabled: c.ScanScheduleEnabled,
		ScanScheduleCron:    c.ScanScheduleCron,
		RiskFreeRateMode:    c.RiskFreeRateMode,
		RiskFreeRateManual:  c.RiskFreeRateManual,
		TreasuryCurve:       cloneCurve(c.TreasuryCurve),
		DatabentoAPIKeySet:  strings.TrimSpace(c.DatabentoAPIKey) != "",
	}
}

// UpdateInput holds fields submitted to update settings.
type UpdateInput struct {
	TradierEnv          string   `json:"tradier_env"`
	TradierAccountID    string   `json:"tradier_account_id"`
	TradierToken        string   `json:"tradier_token"`
	ScanScheduleEnabled bool     `json:"scan_schedule_enabled"`
	ScanScheduleCron    string   `json:"scan_schedule_cron"`
	RiskFreeRateMode    string   `json:"risk_free_rate_mode"`
	RiskFreeRateManual  *float64 `json:"risk_free_rate_manual"`
	DatabentoAPIKey     string   `json:"databento_api_key"`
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
	return out
}

// Update validates, persists to store, and atomically updates the in-memory Config.
func (m *Manager) Update(in UpdateInput) (Config, error) {
	cronSpec := strings.TrimSpace(in.ScanScheduleCron)
	if cronSpec == "" {
		cronSpec = DefaultScanScheduleCron
	}

	env := "sandbox"
	if strings.EqualFold(strings.TrimSpace(in.TradierEnv), "production") {
		env = "production"
	}

	schedEnabledStr := "false"
	if in.ScanScheduleEnabled {
		schedEnabledStr = "true"
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	next := m.cfg
	next.TradierEnv = env
	next.TradierAccountID = strings.TrimSpace(in.TradierAccountID)
	next.ScanScheduleEnabled = in.ScanScheduleEnabled
	next.ScanScheduleCron = cronSpec

	updates := map[string]string{
		store.KeyTradierEnv:          env,
		store.KeyTradierAccountID:    next.TradierAccountID,
		store.KeyScanScheduleEnabled: schedEnabledStr,
		store.KeyScanScheduleCron:    cronSpec,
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

	if dbKey := strings.TrimSpace(in.DatabentoAPIKey); dbKey != "" {
		next.DatabentoAPIKey = dbKey
		updates[store.KeyDatabentoAPIKey] = dbKey
	}

	for k, v := range updates {
		if err := m.store.SetSetting(k, v); err != nil {
			return Config{}, err
		}
	}

	m.cfg = next
	out := next
	out.TreasuryCurve = cloneCurve(next.TreasuryCurve)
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
	cronSpec := strings.TrimSpace(all[store.KeyScanScheduleCron])
	if cronSpec == "" {
		cronSpec = DefaultScanScheduleCron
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
	return Config{
		TradierEnv:          env,
		TradierAccountID:    strings.TrimSpace(all[store.KeyTradierAccountID]),
		TradierToken:        strings.TrimSpace(all[store.KeyTradierToken]),
		ScanScheduleEnabled: strings.EqualFold(all[store.KeyScanScheduleEnabled], "true"),
		ScanScheduleCron:    cronSpec,
		RiskFreeRateMode:    rateMode,
		RiskFreeRateManual:  manualRate,
		DatabentoAPIKey:     strings.TrimSpace(all[store.KeyDatabentoAPIKey]),
	}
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
