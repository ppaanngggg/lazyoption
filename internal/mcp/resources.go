package mcpserver

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"lazyoption/internal/app"
	"lazyoption/internal/store"
)

func registerResources(s *mcp.Server, svc *app.Service) {
	s.AddResource(&mcp.Resource{
		URI:         "lazyoption://health",
		Name:        "health",
		Title:       "System Health",
		Description: "Current LazyOption health, version, active mode, and broker account count.",
		MIMEType:    "application/json",
	}, func(_ context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		return jsonResource(req.Params.URI, svc.Health())
	})

	s.AddResource(&mcp.Resource{
		URI:         "lazyoption://settings",
		Name:        "settings",
		Title:       "Runtime Settings",
		Description: "Public runtime settings including risk-free rate mode, US Treasury curve, and credential status.",
		MIMEType:    "application/json",
	}, func(_ context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		return jsonResource(req.Params.URI, svc.GetSettings())
	})

	s.AddResource(&mcp.Resource{
		URI:         "lazyoption://broker-accounts",
		Name:        "broker-accounts",
		Title:       "Broker Accounts",
		Description: "Configured broker accounts (credentials masked).",
		MIMEType:    "application/json",
	}, func(_ context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		accounts, err := svc.ListBrokerAccounts()
		if err != nil {
			return nil, err
		}
		return jsonResource(req.Params.URI, accounts)
	})

	s.AddResource(&mcp.Resource{
		URI:         "lazyoption://strategies",
		Name:        "strategies",
		Title:       "Strategies",
		Description: "All configured static option strategy definitions.",
		MIMEType:    "application/json",
	}, func(_ context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		strategies, err := svc.ListStrategies()
		if err != nil {
			return nil, err
		}
		return jsonResource(req.Params.URI, strategies)
	})

	s.AddResource(&mcp.Resource{
		URI:         "lazyoption://account-strategies",
		Name:        "account_strategies",
		Title:       "Account Strategy Bindings",
		Description: "All configured account-strategy bindings (signal_only and auto-execution per broker account).",
		MIMEType:    "application/json",
	}, func(_ context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		items, err := svc.ListAccountStrategies(store.AccountStrategyFilter{})
		if err != nil {
			return nil, err
		}
		return jsonResource(req.Params.URI, items)
	})

	s.AddResource(&mcp.Resource{
		URI:         "lazyoption://signals/latest",
		Name:        "latest-signals",
		Title:       "Latest Scan Signals",
		Description: "Signals from the latest completed scan run.",
		MIMEType:    "application/json",
	}, func(_ context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		res, err := svc.ListSignals(app.ListSignalsInput{})
		if err != nil {
			return nil, err
		}
		return jsonResource(req.Params.URI, res)
	})

	s.AddResource(&mcp.Resource{
		URI:         "lazyoption://orders/open",
		Name:        "open-orders",
		Title:       "Open Orders",
		Description: "Currently active working broker trade orders (open, partially_filled, pending, pending_cancel, submitting, accepted, new).",
		MIMEType:    "application/json",
	}, func(_ context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		orders, err := svc.ListOrders(store.TradeOrderFilter{Status: "active"})
		if err != nil {
			return nil, err
		}
		return jsonResource(req.Params.URI, orders)
	})

	s.AddResource(&mcp.Resource{
		URI:         "lazyoption://trade-groups/open",
		Name:        "open-trade-groups",
		Title:       "Open Trade Groups",
		Description: "Currently open tracked option trade groups.",
		MIMEType:    "application/json",
	}, func(_ context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		groups, err := svc.ListTradeGroups(store.TradeGroupFilter{Status: "open"})
		if err != nil {
			return nil, err
		}
		return jsonResource(req.Params.URI, groups)
	})

	s.AddResource(&mcp.Resource{
		URI:         "lazyoption://experiments",
		Name:        "experiments",
		Title:       "Experiments",
		Description: "Summary list of offline replay/backtest experiments.",
		MIMEType:    "application/json",
	}, func(_ context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		list, err := svc.ListExperiments(50)
		if err != nil {
			return nil, err
		}
		summaries := make([]experimentSummary, 0, len(list))
		for _, exp := range list {
			summaries = append(summaries, summarizeExperiment(exp, false, false))
		}
		return jsonResource(req.Params.URI, summaries)
	})

	s.AddResourceTemplate(&mcp.ResourceTemplate{
		URITemplate: "lazyoption://experiments/{id}",
		Name:        "experiment-detail",
		Title:       "Experiment Detail",
		Description: "Detailed metrics, final positions, and strategy performance for a specific experiment ID.",
		MIMEType:    "application/json",
	}, func(_ context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		rawID := strings.TrimPrefix(req.Params.URI, "lazyoption://experiments/")
		id, err := strconv.ParseInt(strings.TrimSpace(rawID), 10, 64)
		if err != nil || id <= 0 {
			return nil, mcp.ResourceNotFoundError(req.Params.URI)
		}
		exp, err := svc.GetExperiment(id)
		if err != nil {
			if errors.Is(err, app.ErrNotFound) {
				return nil, mcp.ResourceNotFoundError(req.Params.URI)
			}
			return nil, err
		}
		return jsonResource(req.Params.URI, summarizeExperiment(exp, false, false))
	})
}
