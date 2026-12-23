package app_test

import (
	"strings"
	"testing"

	"lazyoption/internal/app"
	"lazyoption/internal/settings"
	"lazyoption/internal/store"
)

func TestHealthPopulatesMarketClockAndQuoteSource(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	cfgMgr, err := settings.NewManager(st)
	if err != nil {
		t.Fatalf("settings manager: %v", err)
	}

	acc, err := st.CreateBrokerAccount(store.BrokerAccountRecord{
		Name:      "Alpaca Paper #1",
		Provider:  "alpaca",
		Env:       "sandbox",
		AccountID: "PK123456",
		Token:     "tok",
	})
	if err != nil {
		t.Fatalf("create account: %v", err)
	}
	if _, err := cfgMgr.Update(settings.UpdateInput{MarketDataAccountID: &acc.ID}); err != nil {
		t.Fatalf("update settings: %v", err)
	}

	svc := app.New(st, cfgMgr)
	h := svc.Health()

	if h.Status != "ok" {
		t.Fatalf("Status = %q, want ok", h.Status)
	}
	if !strings.HasSuffix(h.MarketTimeET, " ET") {
		t.Fatalf("MarketTimeET = %q, want suffix ' ET'", h.MarketTimeET)
	}
	if h.ServerTimeUTC == "" {
		t.Fatalf("expected ServerTimeUTC to be set")
	}
	switch h.MarketSession {
	case "open", "pre_market", "after_hours", "closed":
	default:
		t.Fatalf("unexpected MarketSession = %q", h.MarketSession)
	}
	if h.IsTradingDay {
		if h.SessionOpenET != "09:30" || (h.SessionCloseET != "16:00" && h.SessionCloseET != "13:00") {
			t.Fatalf("unexpected session bounds open=%q close=%q", h.SessionOpenET, h.SessionCloseET)
		}
	}
	if h.MarketDataAccountID == nil || *h.MarketDataAccountID != acc.ID {
		t.Fatalf("MarketDataAccountID = %v, want %d", h.MarketDataAccountID, acc.ID)
	}
	if h.MarketDataAccountName != "Alpaca Paper #1" {
		t.Fatalf("MarketDataAccountName = %q, want Alpaca Paper #1", h.MarketDataAccountName)
	}
	if h.Scheduler.Running {
		t.Fatalf("expected Scheduler.Running=false before StartRuntime")
	}
}
