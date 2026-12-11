package settings

import (
	"errors"
	"testing"

	"lazyoption/internal/rates"
	"lazyoption/internal/store"
)

func TestManagerDefaultsUpdateAndReload(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	mgr, err := NewManager(st)
	if err != nil {
		t.Fatalf("new manager: %v", err)
	}

	def := mgr.Get()
	if def.TradierEnv != "sandbox" || def.ModeLabel() != "unconfigured" ||
		def.RiskFreeRateMode != "auto" || def.RiskFreeRateManual != DefaultRiskFreeRate {
		t.Fatalf("unexpected default config: %+v", def)
	}

	// Validation errors
	badRate := 0.99
	if _, err := mgr.Update(UpdateInput{RiskFreeRateManual: &badRate}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for out-of-range rate, got %v", err)
	}
	if _, err := mgr.Update(UpdateInput{RiskFreeRateMode: "invalid"}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for invalid mode, got %v", err)
	}

	// Valid update with token
	manualRate := 0.038
	updated, err := mgr.Update(UpdateInput{
		TradierEnv:         "sandbox",
		TradierAccountID:   "VA999",
		TradierToken:       "secret-tok",
		RiskFreeRateMode:   "manual",
		RiskFreeRateManual: &manualRate,
	})
	if err != nil {
		t.Fatalf("update failed: %v", err)
	}
	if !updated.TradierConfigured() || updated.ModeLabel() != "sandbox" ||
		updated.TradierToken != "secret-tok" || !updated.Public().TradierTokenSet {
		t.Fatalf("unexpected updated config: %+v", updated)
	}

	// Blank token preserves existing token
	updated2, err := mgr.Update(UpdateInput{
		TradierEnv:       "production",
		TradierAccountID: "VA999",
	})
	if err != nil {
		t.Fatalf("second update failed: %v", err)
	}
	if updated2.TradierToken != "secret-tok" || updated2.ModeLabel() != "live" {
		t.Fatalf("expected preserved token & live mode, got %+v", updated2)
	}

	// Treasury curve batch save persists all dates in treasury_yield_curves (not in settings KV)
	err = mgr.SaveTreasuryCurves([]rates.YieldCurve{
		{
			AsOf:      "2026-12-04",
			Source:    "us_treasury",
			FetchedAt: "2026-12-08T12:00:00Z",
			Points:    []rates.YieldPoint{{Days: 30, Rate: 0.043}},
		},
		{
			AsOf:      "2026-12-08",
			Source:    "us_treasury",
			FetchedAt: "2026-12-08T12:00:00Z",
			Points:    []rates.YieldPoint{{Days: 30, Rate: 0.042}},
		},
	})
	if err != nil {
		t.Fatalf("SaveTreasuryCurves failed: %v", err)
	}
	if got := mgr.Get(); got.TreasuryCurve == nil || got.TreasuryCurve.AsOf != "2026-12-08" {
		t.Fatalf("expected latest cached treasury curve 2026-12-08, got %+v", got.TreasuryCurve)
	}
	if hist, err := st.ListTreasuryCurves("", "", 0); err != nil || len(hist) != 2 {
		t.Fatalf("expected 2 historical curves in store, got %+v (err=%v)", hist, err)
	}
	if kvVal, err := st.GetSetting("treasury_curve_json"); err != nil || kvVal != "" {
		t.Fatalf("expected no treasury_curve_json in settings KV, got %q (err=%v)", kvVal, err)
	}

	// Reload in a fresh Manager confirms persistence
	mgr2, err := NewManager(st)
	if err != nil {
		t.Fatalf("reload manager: %v", err)
	}
	reloaded := mgr2.Get()
	if reloaded.TradierAccountID != "VA999" || reloaded.TradierToken != "secret-tok" ||
		reloaded.RiskFreeRateMode != "manual" || reloaded.TreasuryCurve == nil ||
		reloaded.TreasuryCurve.AsOf != "2026-12-08" {
		t.Fatalf("unexpected reloaded config: %+v", reloaded)
	}

	// Market data source (Databento) API key set, clear, and env detection
	findSource := func(pub PublicConfig, provider string) *MarketDataSourcePublic {
		for i := range pub.MarketData.Sources {
			if pub.MarketData.Sources[i].Provider == provider {
				return &pub.MarketData.Sources[i]
			}
		}
		return nil
	}

	if _, err := mgr2.Update(UpdateInput{
		MarketData: &MarketDataSettingsUpdate{
			Sources: []MarketDataSourceUpdate{{Provider: "databento", APIKey: "db-secret-123"}},
		},
	}); err != nil {
		t.Fatalf("set databento key: %v", err)
	}
	if src := findSource(mgr2.Get().Public(), "databento"); src == nil || !src.KeySet || !src.Configured {
		t.Fatalf("expected databento source configured after setting key, got %+v", src)
	}
	if _, err := mgr2.Update(UpdateInput{
		MarketData: &MarketDataSettingsUpdate{
			Sources: []MarketDataSourceUpdate{{Provider: "databento", ClearKey: true}},
		},
	}); err != nil {
		t.Fatalf("clear databento key: %v", err)
	}
	if src := findSource(mgr2.Get().Public(), "databento"); src == nil || src.KeySet {
		t.Fatalf("expected databento key_set=false after clearing key, got %+v", src)
	}
	mgr3, err := NewManager(st)
	if err != nil {
		t.Fatalf("reload manager after clear: %v", err)
	}
	if src := findSource(mgr3.Get().Public(), "databento"); src == nil || src.KeySet {
		t.Fatalf("expected cleared Databento key to persist across reload, got %+v", src)
	}

	t.Setenv("DATABENTO_API_KEY", "db-env-key")
	if src := findSource(mgr3.Get().Public(), "databento"); src == nil || !src.EnvSet || !src.Configured {
		t.Fatalf("expected databento env_set=true when DATABENTO_API_KEY is set, got %+v", src)
	}

	if _, err := mgr3.Update(UpdateInput{
		MarketData: &MarketDataSettingsUpdate{
			Sources: []MarketDataSourceUpdate{{Provider: "unknown_provider", APIKey: "abc"}},
		},
	}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for unsupported provider, got %v", err)
	}
}
