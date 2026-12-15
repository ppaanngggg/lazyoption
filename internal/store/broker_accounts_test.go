package store

import (
	"testing"

	"lazyoption/internal/engine"
)

func TestBrokerAccountsCRUDAndCascadeDeletes(t *testing.T) {
	st, err := OpenSQLite(t.TempDir())
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	defer st.Close()

	acc1, err := st.CreateBrokerAccount(BrokerAccountRecord{
		Name:      "Paper 1",
		Provider:  "alpaca",
		Env:       "sandbox",
		AccountID: "PA111",
		Token:     "tok-111",
	})
	if err != nil {
		t.Fatalf("CreateBrokerAccount acc1: %v", err)
	}
	if !acc1.TokenSet {
		t.Fatalf("expected acc1 TokenSet=true, got %+v", acc1)
	}

	acc2, err := st.CreateBrokerAccount(BrokerAccountRecord{
		Name:      "Live 1",
		Provider:  "alpaca",
		Env:       "production",
		AccountID: "PA222",
		Token:     "tok-222",
	})
	if err != nil {
		t.Fatalf("CreateBrokerAccount acc2: %v", err)
	}

	// Update acc1 with empty token preserves existing token.
	updated1, err := st.UpdateBrokerAccount(BrokerAccountRecord{
		ID:        acc1.ID,
		Name:      "Paper 1 Updated",
		Provider:  "alpaca",
		Env:       "sandbox",
		AccountID: "PA111-NEW",
		Token:     "",
	})
	if err != nil {
		t.Fatalf("UpdateBrokerAccount: %v", err)
	}
	if updated1.Token != "tok-111" || updated1.Name != "Paper 1 Updated" {
		t.Fatalf("expected token preserved and name updated, got %+v", updated1)
	}

	// Create pure strategy + auto account_strategy on acc2 + set market_data_account_id = acc2.
	strat, err := st.CreateStrategy(StrategyRecord{
		Name:      "Test CSP",
		Structure: "csp",
		Spec:      engine.StrategySpec{Symbols: []string{"SPY"}},
	})
	if err != nil {
		t.Fatalf("CreateStrategy: %v", err)
	}
	if _, err := st.UpsertAccountStrategy(AccountStrategyRecord{
		BrokerAccountID: acc2.ID,
		StrategyID:      strat.ID,
		Mode:            AccountStrategyModeAuto,
		Enabled:         true,
	}); err != nil {
		t.Fatalf("UpsertAccountStrategy: %v", err)
	}
	if err := st.SetSetting(KeyMarketDataAccountID, "2"); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}

	// Delete acc2 -> cleans up account_strategies and clears market_data_account_id, strategy remains intact.
	if err := st.DeleteBrokerAccount(acc2.ID); err != nil {
		t.Fatalf("DeleteBrokerAccount: %v", err)
	}
	if gotBind, err := st.GetAccountStrategy(acc2.ID, strat.ID); err != nil || gotBind != nil {
		t.Fatalf("expected account_strategy deleted, got %+v err=%v", gotBind, err)
	}
	if mdVal, err := st.GetSetting(KeyMarketDataAccountID); err != nil || mdVal != "" {
		t.Fatalf("expected market_data_account_id cleared after account delete, got %q err=%v", mdVal, err)
	}
	if stratAfter, err := st.GetStrategy(strat.ID); err != nil || stratAfter == nil {
		t.Fatalf("expected pure strategy to remain after account delete, got %+v err=%v", stratAfter, err)
	}
}
