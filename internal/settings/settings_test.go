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
		def.ScanScheduleCron != DefaultScanScheduleCron ||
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
		TradierEnv:          "sandbox",
		TradierAccountID:    "VA999",
		TradierToken:        "secret-tok",
		ScanScheduleEnabled: true,
		ScanScheduleCron:    "30 9 * * 1-5",
		RiskFreeRateMode:    "manual",
		RiskFreeRateManual:  &manualRate,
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

	// Treasury curve update
	curve := rates.YieldCurve{
		AsOf:   "2026-12-08",
		Source: "us_treasury",
		Points: []rates.YieldPoint{{Days: 30, Rate: 0.042}},
	}
	if err := mgr.SetTreasuryCurve(curve); err != nil {
		t.Fatalf("SetTreasuryCurve failed: %v", err)
	}
	if got := mgr.Get(); got.TreasuryCurve == nil || got.TreasuryCurve.AsOf != "2026-12-08" {
		t.Fatalf("expected cached treasury curve, got %+v", got.TreasuryCurve)
	}

	// Reload in a fresh Manager confirms persistence
	mgr2, err := NewManager(st)
	if err != nil {
		t.Fatalf("reload manager: %v", err)
	}
	reloaded := mgr2.Get()
	if reloaded.TradierAccountID != "VA999" || reloaded.TradierToken != "secret-tok" ||
		reloaded.RiskFreeRateMode != "manual" || reloaded.TreasuryCurve == nil {
		t.Fatalf("unexpected reloaded config: %+v", reloaded)
	}
}
