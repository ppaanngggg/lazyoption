package app_test

import (
	"context"
	"testing"

	"lazyoption/internal/app"
	"lazyoption/internal/broker"
)

func TestBrokerAccountEquitySnapshots_RecordedOnPortfolio(t *testing.T) {
	env := setupTestService(t)
	ctx := context.Background()

	fb := newFakeBroker("eq-snap")
	env.svc.SetBrokerFactory(func(_ broker.Credentials) (broker.Broker, string, error) {
		return fb, "sandbox", nil
	})

	acc, err := env.svc.CreateBrokerAccount(app.BrokerAccountInput{
		Name:      "Alpaca Paper",
		Provider:  "alpaca",
		Env:       "sandbox",
		AccountID: "PK-EQ-1",
		Token:     "sec-1",
		IsDefault: true,
	})
	if err != nil {
		t.Fatalf("CreateBrokerAccount: %v", err)
	}

	// Portfolio fetch automatically upserts today's equity snapshot.
	portfolio, err := env.svc.GetBrokerAccountPortfolio(ctx, acc.ID)
	if err != nil {
		t.Fatalf("GetBrokerAccountPortfolio: %v", err)
	}
	if portfolio.Balance.TotalEquity <= 0 {
		t.Fatalf("expected positive total equity from fake broker, got %+v", portfolio.Balance)
	}

	snaps, err := env.svc.ListBrokerAccountEquitySnapshots(acc.ID, "", "", 30)
	if err != nil {
		t.Fatalf("ListBrokerAccountEquitySnapshots: %v", err)
	}
	if len(snaps) != 1 || snaps[0].BrokerAccountID != acc.ID || snaps[0].TotalEquity != portfolio.Balance.TotalEquity {
		t.Fatalf("unexpected equity snapshots: %+v", snaps)
	}
}
