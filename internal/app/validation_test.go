package app_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"lazyoption/internal/app"
	"lazyoption/internal/engine"
	"lazyoption/internal/executor"
	"lazyoption/internal/settings"
	"lazyoption/internal/store"
)

func TestValidation_Strategies(t *testing.T) {
	env := setupTestService(t)
	svc := env.svc

	t.Run("invalid IDs and not found", func(t *testing.T) {
		if _, err := svc.GetStrategy(0); !errors.Is(err, app.ErrInvalidInput) {
			t.Fatalf("GetStrategy(0) err=%v, want ErrInvalidInput", err)
		}
		if _, err := svc.GetStrategy(9999); !errors.Is(err, app.ErrNotFound) {
			t.Fatalf("GetStrategy(9999) err=%v, want ErrNotFound", err)
		}
		if _, err := svc.UpdateStrategy(0, validCSPStrategy("X", nil)); !errors.Is(err, app.ErrInvalidInput) {
			t.Fatalf("UpdateStrategy(0) err=%v, want ErrInvalidInput", err)
		}
		if _, err := svc.PatchStrategy(9999, app.StrategyPatch{Name: strPtr("New")}); !errors.Is(err, app.ErrNotFound) {
			t.Fatalf("PatchStrategy(9999) err=%v, want ErrNotFound", err)
		}
		if err := svc.DeleteStrategy(-1); !errors.Is(err, app.ErrInvalidInput) {
			t.Fatalf("DeleteStrategy(-1) err=%v, want ErrInvalidInput", err)
		}
	})

	t.Run("domain field validation on create", func(t *testing.T) {
		cases := []struct {
			name   string
			mutate func(*store.StrategyRecord)
		}{
			{"empty name", func(s *store.StrategyRecord) { s.Name = "   " }},
			{"no legs", func(s *store.StrategyRecord) { s.Spec.Legs = nil }},
			{"invalid exit order_type", func(s *store.StrategyRecord) {
				s.Spec.Exits = []engine.ExitRuleSpec{{Trigger: engine.ExitTrigger{Type: "profit_pct", Value: 0.50}}}
			}},
			{"schedule vs exit conflict", func(s *store.StrategyRecord) {
				s.Spec.Schedule = engine.ScheduleSpec{Mode: "fixed_times", FixedTimes: []string{"15:50"}}
				s.Spec.Exits = []engine.ExitRuleSpec{{Trigger: engine.ExitTrigger{Type: "time_before_close", Value: 15}, OrderType: "market"}}
			}},
			{"invalid orb filter mode", func(s *store.StrategyRecord) {
				s.Spec.Filters = []engine.FilterSpec{{Type: "orb", WindowMin: 15, Mode: "moon_rocket"}}
			}},
			{"invalid schedule.mode", func(s *store.StrategyRecord) { s.Spec.Schedule.Mode = "cron_magic" }},
			{"invalid schedule.fixed_times", func(s *store.StrategyRecord) { s.Spec.Schedule.FixedTimes = []string{"10:00", "99:00"} }},
			{"nonexistent broker_account_id", func(s *store.StrategyRecord) { s.BrokerAccountID = int64Ptr(4242) }},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				rec := validCSPStrategy("Test Strat", nil)
				tc.mutate(&rec)
				if _, err := svc.CreateStrategy(rec); !errors.Is(err, app.ErrInvalidInput) {
					t.Fatalf("CreateStrategy(%s) err=%v, want ErrInvalidInput", tc.name, err)
				}
			})
		}
	})

	t.Run("patch merges fields and clears broker account", func(t *testing.T) {
		acc, err := svc.CreateBrokerAccount(app.BrokerAccountInput{
			Name:      "Paper Acc",
			Provider:  "tradier",
			Env:       "sandbox",
			AccountID: "VA001",
			Token:     "tok-1",
		})
		if err != nil {
			t.Fatalf("CreateBrokerAccount: %v", err)
		}
		created, err := svc.CreateStrategy(validCSPStrategy("Original", &acc.ID))
		if err != nil {
			t.Fatalf("CreateStrategy: %v", err)
		}

		newSpec := created.Spec
		newSpec.Legs[0].DTE = engine.DTERange{Min: 7, Max: 30}
		newSpec.Filters = []engine.FilterSpec{{Type: "orb", WindowMin: 15, Mode: "breakout_up"}}
		newSpec.Exits = []engine.ExitRuleSpec{{Name: "eod", Trigger: engine.ExitTrigger{Type: "time_before_close", Value: 15}, OrderType: "market"}}
		newSpec.Schedule = engine.ScheduleSpec{Mode: "fixed_times", FixedTimes: []string{"10:00", "14:30"}}

		patched, err := svc.PatchStrategy(created.ID, app.StrategyPatch{
			Name:               strPtr("Patched"),
			ClearBrokerAccount: true,
			Enabled:            boolPtr(false),
			Spec:               &newSpec,
		})
		if err != nil {
			t.Fatalf("PatchStrategy: %v", err)
		}
		if patched.Name != "Patched" || patched.BrokerAccountID != nil || patched.Spec.Legs[0].DTE.Min != 7 || patched.Spec.Legs[0].DTE.Max != 30 {
			t.Fatalf("unexpected patched strategy: %+v", patched)
		}
		eod := patched.Spec.ExitMinutesBeforeClose()
		if len(patched.Spec.Filters) != 1 || patched.Spec.Filters[0].Mode != "breakout_up" || len(eod) != 1 || eod[0] != 15 || patched.Enabled {
			t.Fatalf("unexpected patched fields: %+v", patched)
		}

		// Invalid patch fails validation cleanly.
		if _, err := svc.PatchStrategy(created.ID, app.StrategyPatch{
			BrokerAccountID: int64Ptr(99999),
		}); !errors.Is(err, app.ErrInvalidInput) {
			t.Fatalf("PatchStrategy(bad broker_account_id) err=%v, want ErrInvalidInput", err)
		}
	})
}

func TestValidation_BrokerAccounts(t *testing.T) {
	env := setupTestService(t)
	svc := env.svc

	t.Run("invalid inputs on create", func(t *testing.T) {
		cases := []struct {
			name  string
			input app.BrokerAccountInput
		}{
			{"empty name", app.BrokerAccountInput{AccountID: "VA1", Token: "t"}},
			{"bad provider", app.BrokerAccountInput{Name: "A", Provider: "ibkr", AccountID: "VA1", Token: "t"}},
			{"bad env", app.BrokerAccountInput{Name: "A", Provider: "tradier", Env: "staging", AccountID: "VA1", Token: "t"}},
			{"empty account_id", app.BrokerAccountInput{Name: "A", Provider: "tradier", Env: "sandbox", Token: "t"}},
			{"empty token on create", app.BrokerAccountInput{Name: "A", Provider: "tradier", Env: "sandbox", AccountID: "VA1"}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				if _, err := svc.CreateBrokerAccount(tc.input); !errors.Is(err, app.ErrInvalidInput) {
					t.Fatalf("CreateBrokerAccount(%s) err=%v, want ErrInvalidInput", tc.name, err)
				}
			})
		}
	})

	t.Run("invalid IDs and patch quote_delay_min rules", func(t *testing.T) {
		if _, err := svc.UpdateBrokerAccount(0, app.BrokerAccountInput{Name: "A", AccountID: "VA1"}); !errors.Is(err, app.ErrInvalidInput) {
			t.Fatalf("UpdateBrokerAccount(0) err=%v, want ErrInvalidInput", err)
		}
		if _, err := svc.PatchBrokerAccount(0, app.BrokerAccountPatch{}); !errors.Is(err, app.ErrInvalidInput) {
			t.Fatalf("PatchBrokerAccount(0) err=%v, want ErrInvalidInput", err)
		}
		if _, err := svc.PatchBrokerAccount(9999, app.BrokerAccountPatch{Name: strPtr("X")}); !errors.Is(err, app.ErrNotFound) {
			t.Fatalf("PatchBrokerAccount(9999) err=%v, want ErrNotFound", err)
		}
		if err := svc.DeleteBrokerAccount(0); !errors.Is(err, app.ErrInvalidInput) {
			t.Fatalf("DeleteBrokerAccount(0) err=%v, want ErrInvalidInput", err)
		}
		if _, err := svc.SetDefaultBrokerAccount(0); !errors.Is(err, app.ErrInvalidInput) {
			t.Fatalf("SetDefaultBrokerAccount(0) err=%v, want ErrInvalidInput", err)
		}
		if _, err := svc.GetBrokerAccountPortfolio(context.Background(), 0); !errors.Is(err, app.ErrInvalidInput) {
			t.Fatalf("GetBrokerAccountPortfolio(0) err=%v, want ErrInvalidInput", err)
		}

		// Default delay for sandbox is 15; switching env to production recomputes to 0.
		created, err := svc.CreateBrokerAccount(app.BrokerAccountInput{
			Name:      "Sandbox Default",
			AccountID: "VA1",
			Token:     "secret-1",
		})
		if err != nil {
			t.Fatalf("CreateBrokerAccount: %v", err)
		}
		if created.Provider != "tradier" || created.Env != "sandbox" || created.QuoteDelayMin != 15 {
			t.Fatalf("unexpected defaults: %+v", created)
		}

		patched, err := svc.PatchBrokerAccount(created.ID, app.BrokerAccountPatch{
			Env: strPtr("production"),
		})
		if err != nil {
			t.Fatalf("PatchBrokerAccount(env=production): %v", err)
		}
		if patched.QuoteDelayMin != 0 {
			t.Fatalf("expected quote_delay_min=0 for production, got %d", patched.QuoteDelayMin)
		}

		// Negative explicit quote_delay_min is clamped to 0.
		clamped, err := svc.PatchBrokerAccount(created.ID, app.BrokerAccountPatch{
			QuoteDelayMin: intPtr(-5),
		})
		if err != nil {
			t.Fatalf("PatchBrokerAccount(negative delay): %v", err)
		}
		if clamped.QuoteDelayMin != 0 {
			t.Fatalf("expected negative quote_delay_min clamped to 0, got %d", clamped.QuoteDelayMin)
		}
	})
}

func TestValidation_SignalsOrdersTradeGroups(t *testing.T) {
	env := setupTestService(t)
	svc := env.svc
	ctx := context.Background()

	// Signals
	if _, err := svc.ListSignals(app.ListSignalsInput{RunID: int64Ptr(0)}); !errors.Is(err, app.ErrInvalidInput) {
		t.Fatalf("ListSignals(run_id=0) err=%v, want ErrInvalidInput", err)
	}
	if _, err := svc.ListSignals(app.ListSignalsInput{RunID: int64Ptr(9999)}); !errors.Is(err, app.ErrNotFound) {
		t.Fatalf("ListSignals(run_id=9999) err=%v, want ErrNotFound", err)
	}
	if _, err := svc.GetSignalPayoff(0); !errors.Is(err, app.ErrInvalidInput) {
		t.Fatalf("GetSignalPayoff(0) err=%v, want ErrInvalidInput", err)
	}
	if _, err := svc.GetSignalPayoff(9999); !errors.Is(err, app.ErrNotFound) {
		t.Fatalf("GetSignalPayoff(9999) err=%v, want ErrNotFound", err)
	}

	// Empty signals when no scan runs exist yet returns empty slice (non-nil).
	empty, err := svc.ListSignals(app.ListSignalsInput{})
	if err != nil {
		t.Fatalf("ListSignals(empty): %v", err)
	}
	if empty.Run != nil || empty.Signals == nil || len(empty.Signals) != 0 {
		t.Fatalf("expected nil run and empty non-nil signals slice, got %+v", empty)
	}

	// Orders
	if _, err := svc.ExecuteSignal(ctx, 0, executor.ExecuteOptions{}); !errors.Is(err, app.ErrInvalidInput) {
		t.Fatalf("ExecuteSignal(0) err=%v, want ErrInvalidInput", err)
	}
	if _, err := svc.ListOrders(store.TradeOrderFilter{BrokerAccountID: int64Ptr(0)}); !errors.Is(err, app.ErrInvalidInput) {
		t.Fatalf("ListOrders(broker_account_id=0) err=%v, want ErrInvalidInput", err)
	}
	if _, err := svc.ListOrders(store.TradeOrderFilter{StrategyID: int64Ptr(-2)}); !errors.Is(err, app.ErrInvalidInput) {
		t.Fatalf("ListOrders(strategy_id=-2) err=%v, want ErrInvalidInput", err)
	}
	if _, err := svc.SyncOrders(ctx, int64Ptr(0)); !errors.Is(err, app.ErrInvalidInput) {
		t.Fatalf("SyncOrders(0) err=%v, want ErrInvalidInput", err)
	}
	if _, err := svc.CancelOrder(ctx, 0); !errors.Is(err, app.ErrInvalidInput) {
		t.Fatalf("CancelOrder(0) err=%v, want ErrInvalidInput", err)
	}

	// Trade groups
	if _, err := svc.ListTradeGroups(store.TradeGroupFilter{BrokerAccountID: int64Ptr(0)}); !errors.Is(err, app.ErrInvalidInput) {
		t.Fatalf("ListTradeGroups(broker_account_id=0) err=%v, want ErrInvalidInput", err)
	}
	if _, err := svc.ListTradeGroups(store.TradeGroupFilter{StrategyID: int64Ptr(0)}); !errors.Is(err, app.ErrInvalidInput) {
		t.Fatalf("ListTradeGroups(strategy_id=0) err=%v, want ErrInvalidInput", err)
	}
	if _, err := svc.CloseTradeGroup(ctx, 0, executor.CloseTradeGroupOptions{}); !errors.Is(err, app.ErrInvalidInput) {
		t.Fatalf("CloseTradeGroup(0) err=%v, want ErrInvalidInput", err)
	}
	if _, err := svc.MarkTradeGroup(0, executor.MarkTradeGroupInput{Status: "closed"}); !errors.Is(err, app.ErrInvalidInput) {
		t.Fatalf("MarkTradeGroup(0) err=%v, want ErrInvalidInput", err)
	}
	if err := svc.DeleteTradeGroup(0); !errors.Is(err, app.ErrInvalidInput) {
		t.Fatalf("DeleteTradeGroup(0) err=%v, want ErrInvalidInput", err)
	}
	if _, err := svc.ReconcileBrokerAccount(ctx, 0); !errors.Is(err, app.ErrInvalidInput) {
		t.Fatalf("ReconcileBrokerAccount(0) err=%v, want ErrInvalidInput", err)
	}
	if _, err := svc.ClaimBrokerPosition(0, executor.ClaimPositionInput{}); !errors.Is(err, app.ErrInvalidInput) {
		t.Fatalf("ClaimBrokerPosition(0) err=%v, want ErrInvalidInput", err)
	}
}

func TestValidation_ExperimentsMarketDataAndSystem(t *testing.T) {
	env := setupTestService(t)
	svc := env.svc
	ctx := context.Background()

	// Experiment lookup / sub-resources invalid ID & not found.
	if _, err := svc.GetExperiment(0); !errors.Is(err, app.ErrInvalidInput) {
		t.Fatalf("GetExperiment(0) err=%v, want ErrInvalidInput", err)
	}
	if _, err := svc.GetExperiment(9999); !errors.Is(err, app.ErrNotFound) {
		t.Fatalf("GetExperiment(9999) err=%v, want ErrNotFound", err)
	}
	if _, err := svc.ListExperimentOrders(0, app.ExperimentOrdersQuery{Limit: 10}); !errors.Is(err, app.ErrInvalidInput) {
		t.Fatalf("ListExperimentOrders(0) err=%v, want ErrInvalidInput", err)
	}
	if _, err := svc.ListExperimentOrders(9999, app.ExperimentOrdersQuery{Limit: 10}); !errors.Is(err, app.ErrNotFound) {
		t.Fatalf("ListExperimentOrders(9999) err=%v, want ErrNotFound", err)
	}
	if _, err := svc.ListExperimentSignals(0, app.ExperimentSignalsQuery{}); !errors.Is(err, app.ErrInvalidInput) {
		t.Fatalf("ListExperimentSignals(0) err=%v, want ErrInvalidInput", err)
	}
	if _, err := svc.ListExperimentSignals(9999, app.ExperimentSignalsQuery{}); !errors.Is(err, app.ErrNotFound) {
		t.Fatalf("ListExperimentSignals(9999) err=%v, want ErrNotFound", err)
	}
	if _, err := svc.ListExperimentLedger(0, app.ExperimentLedgerQuery{}); !errors.Is(err, app.ErrInvalidInput) {
		t.Fatalf("ListExperimentLedger(0) err=%v, want ErrInvalidInput", err)
	}
	if _, err := svc.ListExperimentLedger(9999, app.ExperimentLedgerQuery{}); !errors.Is(err, app.ErrNotFound) {
		t.Fatalf("ListExperimentLedger(9999) err=%v, want ErrNotFound", err)
	}
	if err := svc.DeleteExperiment(0); !errors.Is(err, app.ErrInvalidInput) {
		t.Fatalf("DeleteExperiment(0) err=%v, want ErrInvalidInput", err)
	}
	if err := svc.DeleteExperiment(9999); !errors.Is(err, app.ErrNotFound) {
		t.Fatalf("DeleteExperiment(9999) err=%v, want ErrNotFound", err)
	}

	// CreateExperiment date / strategy / lake validation.
	if _, err := svc.CreateExperiment(app.CreateExperimentInput{FromDate: "bad", ToDate: "2026-05-15"}); !errors.Is(err, app.ErrInvalidInput) {
		t.Fatalf("CreateExperiment(bad from_date) err=%v, want ErrInvalidInput", err)
	}
	if _, err := svc.CreateExperiment(app.CreateExperimentInput{FromDate: "2026-05-04", ToDate: "bad"}); !errors.Is(err, app.ErrInvalidInput) {
		t.Fatalf("CreateExperiment(bad to_date) err=%v, want ErrInvalidInput", err)
	}
	if _, err := svc.CreateExperiment(app.CreateExperimentInput{FromDate: "2026-05-15", ToDate: "2026-05-04"}); !errors.Is(err, app.ErrInvalidInput) {
		t.Fatalf("CreateExperiment(to < from) err=%v, want ErrInvalidInput", err)
	}
	if _, err := svc.CreateExperiment(app.CreateExperimentInput{FromDate: "2026-05-04", ToDate: "2026-05-15"}); !errors.Is(err, app.ErrInvalidInput) {
		t.Fatalf("CreateExperiment(no strategies) err=%v, want ErrInvalidInput", err)
	}

	// With an enabled strategy but no offline market lake and no auto_download.
	if _, err := svc.CreateStrategy(validCSPStrategy("CSP", nil)); err != nil {
		t.Fatalf("CreateStrategy: %v", err)
	}
	if _, err := svc.CreateExperiment(app.CreateExperimentInput{FromDate: "2026-05-04", ToDate: "2026-05-15"}); !errors.Is(err, app.ErrInvalidInput) {
		t.Fatalf("CreateExperiment(no offline lake) err=%v, want ErrInvalidInput", err)
	}

	// DownloadMarketData input validation.
	if _, err := svc.DownloadMarketData(ctx, app.DownloadMarketDataInput{FromDate: "2026-05-04", ToDate: "2026-05-15"}); !errors.Is(err, app.ErrInvalidInput) {
		t.Fatalf("DownloadMarketData(no symbols) err=%v, want ErrInvalidInput", err)
	}
	if _, err := svc.DownloadMarketData(ctx, app.DownloadMarketDataInput{Symbols: []string{"SPY"}, FromDate: "bad", ToDate: "2026-05-15"}); !errors.Is(err, app.ErrInvalidInput) {
		t.Fatalf("DownloadMarketData(bad from_date) err=%v, want ErrInvalidInput", err)
	}
	if _, err := svc.DownloadMarketData(ctx, app.DownloadMarketDataInput{Symbols: []string{"SPY"}, FromDate: "2026-05-04", ToDate: "bad"}); !errors.Is(err, app.ErrInvalidInput) {
		t.Fatalf("DownloadMarketData(bad to_date) err=%v, want ErrInvalidInput", err)
	}

	// System settings validation and Treasury upstream error mapping.
	if _, err := svc.UpdateSettings(settings.UpdateInput{
		RiskFreeRateMode: "invalid_mode",
	}); !errors.Is(err, app.ErrInvalidInput) {
		t.Fatalf("UpdateSettings(invalid risk_free_rate_mode) err=%v, want ErrInvalidInput", err)
	}

	brokenTreasury := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer brokenTreasury.Close()
	svc.SetTreasuryBaseURL(brokenTreasury.URL)
	if _, err := svc.SyncTreasuryRates(ctx); !errors.Is(err, app.ErrUpstream) {
		t.Fatalf("SyncTreasuryRates(500) err=%v, want ErrUpstream", err)
	}
}
