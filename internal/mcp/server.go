package mcpserver

import (
	"encoding/json"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"lazyoption/internal/app"
)

// Options controls MCP server permissions.
type Options struct {
	// ReadOnly restricts the server to read-only tools and resources only.
	ReadOnly bool
	// DisableTrading hides broker order execution/close/cancel tools while still allowing configuration and backtesting.
	DisableTrading bool
}

type emptyInput struct{}

type statusOutput struct {
	Status  string `json:"status"`
	Message string `json:"message,omitempty"`
}

func boolPtr(v bool) *bool { return &v }

func readOnlyAnn(title string, openWorld bool) *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{
		Title:         title,
		ReadOnlyHint:  true,
		OpenWorldHint: boolPtr(openWorld),
	}
}

func writeAnn(title string, idempotent, openWorld bool) *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{
		Title:           title,
		ReadOnlyHint:    false,
		DestructiveHint: boolPtr(false),
		IdempotentHint:  idempotent,
		OpenWorldHint:   boolPtr(openWorld),
	}
}

func destructiveAnn(title string, openWorld bool) *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{
		Title:           title,
		ReadOnlyHint:    false,
		DestructiveHint: boolPtr(true),
		IdempotentHint:  false,
		OpenWorldHint:   boolPtr(openWorld),
	}
}

// NewServer constructs a configured MCP server exposing full LazyOption capabilities.
func NewServer(svc *app.Service, opts Options) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{
		Name:    "lazyoption",
		Version: app.Version,
	}, &mcp.ServerOptions{
		Instructions: "LazyOption options scanning, paper/sandbox trading, trade-group reconciliation, and Databento backtest replay server. All IV/Greeks are computed locally via Black-Scholes. Automated order execution is sandbox-only by default.",
	})

	registerSystemTools(s, svc, opts)
	registerBrokerAccountTools(s, svc, opts)
	registerTradeGroupTools(s, svc, opts)
	registerStrategyTools(s, svc, opts)
	registerSignalTools(s, svc, opts)
	registerOrderTools(s, svc, opts)
	registerMarketDataTools(s, svc, opts)
	registerExperimentTools(s, svc, opts)

	registerResources(s, svc)
	registerPrompts(s)

	return s
}

func paginateSlice[T any](items []T, limit, offset, defaultLimit, maxLimit int) (page []T, total int, effLimit int, effOffset int, hasMore bool) {
	total = len(items)
	if limit <= 0 {
		effLimit = defaultLimit
	} else if limit > maxLimit {
		effLimit = maxLimit
	} else {
		effLimit = limit
	}
	if offset < 0 {
		effOffset = 0
	} else {
		effOffset = offset
	}
	if effOffset >= total {
		return []T{}, total, effLimit, effOffset, false
	}
	end := effOffset + effLimit
	if end > total {
		end = total
	}
	page = items[effOffset:end]
	if page == nil {
		page = []T{}
	}
	hasMore = end < total
	return page, total, effLimit, effOffset, hasMore
}

func jsonResource(uri string, v any) (*mcp.ReadResourceResult, error) {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshal resource %s: %w", uri, err)
	}
	return &mcp.ReadResourceResult{
		Contents: []*mcp.ResourceContents{
			{
				URI:      uri,
				MIMEType: "application/json",
				Text:     string(data),
			},
		},
	}, nil
}
