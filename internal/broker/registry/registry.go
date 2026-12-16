package registry

import (
	"fmt"
	"strings"

	"lazyoption/internal/broker"
	"lazyoption/internal/broker/alpaca"
)

// ResolveBroker resolves brokerage credentials into a composite Broker and normalized mode ("sandbox" or "production").
func ResolveBroker(creds broker.Credentials) (broker.Broker, string, error) {
	token := strings.TrimSpace(creds.Token)
	accountID := strings.TrimSpace(creds.AccountID)
	if token == "" || accountID == "" {
		return nil, "", broker.ErrNotConfigured
	}
	env := strings.ToLower(strings.TrimSpace(creds.Env))
	if env != "production" {
		env = "sandbox"
	}
	switch strings.ToLower(strings.TrimSpace(creds.Provider)) {
	case "", "alpaca":
		return alpaca.SharedClient(env, accountID, token), env, nil
	default:
		return nil, "", fmt.Errorf("unsupported broker provider %q (supported: 'alpaca')", creds.Provider)
	}
}

// ResolveTradingBroker resolves brokerage credentials into a TradingBroker and normalized mode.
func ResolveTradingBroker(creds broker.Credentials) (broker.TradingBroker, string, error) {
	return ResolveBroker(creds)
}

// ResolveMarketData resolves brokerage credentials into a MarketDataProvider.
func ResolveMarketData(creds broker.Credentials) (broker.MarketDataProvider, error) {
	b, _, err := ResolveBroker(creds)
	return b, err
}
