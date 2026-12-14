package store

import (
	"testing"

	"lazyoption/internal/engine"
)

func TestBrokerAccountsCRUDAndDefaultPromotion(t *testing.T) {
	st, err := OpenSQLite(t.TempDir())
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	defer st.Close()

	// First account becomes default automatically.
	acc1, err := st.CreateBrokerAccount(BrokerAccountRecord{
		Name:      "Paper 1",
		Provider:  "tradier",
		Env:       "sandbox",
		AccountID: "VA111",
		Token:     "tok-111",
	})
	if err != nil {
		t.Fatalf("CreateBrokerAccount acc1: %v", err)
	}
	if !acc1.IsDefault || !acc1.TokenSet {
		t.Fatalf("expected acc1 to be default with TokenSet=true, got %+v", acc1)
	}

	// Second account marked as default replaces first as default.
	acc2, err := st.CreateBrokerAccount(BrokerAccountRecord{
		Name:      "Live 1",
		Provider:  "tradier",
		Env:       "production",
		AccountID: "VA222",
		Token:     "tok-222",
		IsDefault: true,
	})
	if err != nil {
		t.Fatalf("CreateBrokerAccount acc2: %v", err)
	}
	if !acc2.IsDefault {
		t.Fatalf("expected acc2 to be default")
	}

	got1, err := st.GetBrokerAccount(acc1.ID)
	if err != nil || got1 == nil || got1.IsDefault {
		t.Fatalf("expected acc1 no longer default, got %+v err=%v", got1, err)
	}

	// Update acc1 with empty token preserves existing token.
	updated1, err := st.UpdateBrokerAccount(BrokerAccountRecord{
		ID:        acc1.ID,
		Name:      "Paper 1 Updated",
		Provider:  "tradier",
		Env:       "sandbox",
		AccountID: "VA111-NEW",
		Token:     "",
	})
	if err != nil {
		t.Fatalf("UpdateBrokerAccount: %v", err)
	}
	if updated1.Token != "tok-111" || updated1.Name != "Paper 1 Updated" {
		t.Fatalf("expected token preserved and name updated, got %+v", updated1)
	}

	// Bind a strategy to acc2, then delete acc2 -> strategy unbinds (nil) and acc1 becomes default.
	strat, err := st.CreateStrategy(StrategyRecord{
		Name:            "Test CSP",
		BrokerAccountID: &acc2.ID,
		Structure:       "csp",
		Enabled:         true,
		Spec:            engine.StrategySpec{Symbols: []string{"SPY"}},
	})
	if err != nil {
		t.Fatalf("CreateStrategy: %v", err)
	}
	if strat.BrokerAccountID == nil || *strat.BrokerAccountID != acc2.ID {
		t.Fatalf("expected strategy bound to acc2, got %+v", strat.BrokerAccountID)
	}

	if err := st.DeleteBrokerAccount(acc2.ID); err != nil {
		t.Fatalf("DeleteBrokerAccount: %v", err)
	}

	stratAfter, err := st.GetStrategy(strat.ID)
	if err != nil || stratAfter == nil || stratAfter.BrokerAccountID != nil {
		t.Fatalf("expected strategy broker_account_id cleared after delete, got %+v err=%v", stratAfter, err)
	}

	def, err := st.GetDefaultBrokerAccount()
	if err != nil || def == nil || def.ID != acc1.ID {
		t.Fatalf("expected acc1 promoted to default, got %+v err=%v", def, err)
	}
}
