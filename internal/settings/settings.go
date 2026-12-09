package settings

import (
	"encoding/json"
	"errors"
	"fmt"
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
}

// PublicConfig is the JSON-safe representation of Config (omitting the raw secret token).
type PublicConfig struct {
	TradierEnv          string            `json:"tradier_env"`
	TradierAccountID    string            `json:"tradier_account_id"`
	TradierTokenSet     bool              `json:"tradier_token_set"`
	ScanScheduleEnabled bool              `json:"scan_schedule_enabled"`
	ScanScheduleCron    string            `json:"scan_schedule_cron"`
	RiskFreeRateMode    string            `json:"risk_free_rate_mode"`
	RiskFreeRateManual  float64           `json:"risk_free_rate_manual"`
	TreasuryCurve       *rates.YieldCurve `json:"treasury_curve"`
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
		Env:       env,
		AccountID: strings.TrimSpace(c.TradierAccountID),
		Token:     strings.TrimSpace(c.TradierToken),
	}
}

// Public returns a JSON-safe DTO without the raw Tradier access token.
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
	return &Manager{
		store: st,
		cfg:   parseRawSettings(raw),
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

// SetTreasuryCurve persists the US Treasury yield curve and updates the in-memory snapshot.
func (m *Manager) SetTreasuryCurve(curve rates.YieldCurve) error {
	raw, err := json.Marshal(curve)
	if err != nil {
		return fmt.Errorf("serialize treasury curve: %w", err)
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if err := m.store.SetSetting(store.KeyTreasuryCurveJSON, string(raw)); err != nil {
		return err
	}
	m.cfg.TreasuryCurve = cloneCurve(&curve)
	return nil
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
	var curvePtr *rates.YieldCurve
	if rawCurve := strings.TrimSpace(all[store.KeyTreasuryCurveJSON]); rawCurve != "" {
		var c rates.YieldCurve
		if err := json.Unmarshal([]byte(rawCurve), &c); err == nil && len(c.Points) > 0 {
			curvePtr = &c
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
		TreasuryCurve:       curvePtr,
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
