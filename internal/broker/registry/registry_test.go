package registry

import (
	"errors"
	"strings"
	"testing"

	"lazyoption/internal/broker"
)

func TestResolveBroker_ValidationAndProviders(t *testing.T) {
	if _, _, err := ResolveBroker(broker.Credentials{}); !errors.Is(err, broker.ErrNotConfigured) {
		t.Fatalf("expected ErrNotConfigured for empty creds, got %v", err)
	}
	if _, _, err := ResolveBroker(broker.Credentials{AccountID: "PK123"}); !errors.Is(err, broker.ErrNotConfigured) {
		t.Fatalf("expected ErrNotConfigured for missing token, got %v", err)
	}
	if _, _, err := ResolveBroker(broker.Credentials{Token: "secret"}); !errors.Is(err, broker.ErrNotConfigured) {
		t.Fatalf("expected ErrNotConfigured for missing accountID, got %v", err)
	}

	_, _, err := ResolveBroker(broker.Credentials{
		Provider:  "ibkr",
		AccountID: "U123",
		Token:     "secret",
	})
	if err == nil || !strings.Contains(err.Error(), "unsupported broker provider") {
		t.Fatalf("expected unsupported provider error, got %v", err)
	}

	b, mode, err := ResolveBroker(broker.Credentials{
		Provider:  "",
		Env:       "paper",
		AccountID: "PKTEST",
		Token:     "SKTEST",
	})
	if err != nil {
		t.Fatalf("ResolveBroker default sandbox: %v", err)
	}
	if b == nil || mode != "sandbox" {
		t.Fatalf("expected non-nil sandbox broker, got b=%v mode=%q", b, mode)
	}

	tb, mode, err := ResolveTradingBroker(broker.Credentials{
		Provider:  "alpaca",
		Env:       "production",
		AccountID: "AKLIVE",
		Token:     "SKLIVE",
	})
	if err != nil {
		t.Fatalf("ResolveTradingBroker production: %v", err)
	}
	if tb == nil || mode != "production" {
		t.Fatalf("expected non-nil production trading broker, got tb=%v mode=%q", tb, mode)
	}

	md, err := ResolveMarketData(broker.Credentials{
		Provider:  "ALPACA",
		Env:       "sandbox",
		AccountID: "PKTEST",
		Token:     "SKTEST",
	})
	if err != nil {
		t.Fatalf("ResolveMarketData sandbox: %v", err)
	}
	if md == nil {
		t.Fatal("expected non-nil market data provider")
	}
}
