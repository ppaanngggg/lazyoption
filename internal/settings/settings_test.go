package settings

import (
	"errors"
	"testing"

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
	if def.RiskFreeRateMode != "auto" || def.RiskFreeRateManual != DefaultRiskFreeRate {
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

	// Valid update
	manualRate := 0.038
	updated, err := mgr.Update(UpdateInput{
		RiskFreeRateMode:   "manual",
		RiskFreeRateManual: &manualRate,
	})
	if err != nil {
		t.Fatalf("update failed: %v", err)
	}
	if updated.RiskFreeRateMode != "manual" || updated.RiskFreeRateManual != 0.038 {
		t.Fatalf("unexpected updated config: %+v", updated)
	}

	// Reload in a fresh Manager confirms persistence
	mgr2, err := NewManager(st)
	if err != nil {
		t.Fatalf("reload manager: %v", err)
	}
	reloaded := mgr2.Get()
	if reloaded.RiskFreeRateMode != "manual" || reloaded.RiskFreeRateManual != 0.038 {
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

type fakeSettingsStore struct {
	data map[string]string
}

func (f *fakeSettingsStore) GetAllSettings() (map[string]string, error) {
	out := make(map[string]string, len(f.data))
	for k, v := range f.data {
		out[k] = v
	}
	return out, nil
}

func (f *fakeSettingsStore) SetSetting(key, value string) error {
	if f.data == nil {
		f.data = make(map[string]string)
	}
	f.data[key] = value
	return nil
}

func TestManagerWithNarrowStore(t *testing.T) {
	fs := &fakeSettingsStore{data: map[string]string{
		store.KeyRiskFreeRateMode:   "manual",
		store.KeyRiskFreeRateManual: "0.041",
	}}
	mgr, err := NewManager(fs)
	if err != nil {
		t.Fatalf("NewManager(fakeSettingsStore): %v", err)
	}
	got := mgr.Get()
	if got.RiskFreeRateMode != "manual" || got.RiskFreeRateManual != 0.041 {
		t.Fatalf("unexpected config from narrow store: %+v", got)
	}
}
