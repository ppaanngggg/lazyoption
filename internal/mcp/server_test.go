package mcpserver_test

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"lazyoption/internal/app"
	mcpserver "lazyoption/internal/mcp"
	"lazyoption/internal/scheduler"
	"lazyoption/internal/server"
	"lazyoption/internal/settings"
	"lazyoption/internal/store"
)

func setupService(t *testing.T) *app.Service {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	cfgMgr, err := settings.NewManager(st)
	if err != nil {
		t.Fatalf("new settings manager: %v", err)
	}

	sched := scheduler.New()
	sched.Start()
	t.Cleanup(func() { sched.Stop() })

	return app.New(st, cfgMgr, sched)
}

func connectInMemory(t *testing.T, svc *app.Service, opts mcpserver.Options) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()
	srv := mcpserver.NewServer(svc, opts)
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1.0.0"}, nil)

	t1, t2 := mcp.NewInMemoryTransports()
	serverSession, err := srv.Connect(ctx, t1, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	t.Cleanup(func() { _ = serverSession.Close() })

	clientSession, err := client.Connect(ctx, t2, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	t.Cleanup(func() { _ = clientSession.Close() })

	return clientSession
}

func callToolJSON[T any](t *testing.T, session *mcp.ClientSession, name string, args map[string]any) T {
	t.Helper()
	if args == nil {
		args = map[string]any{}
	}
	res, err := session.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      name,
		Arguments: args,
	})
	if err != nil {
		t.Fatalf("CallTool(%s) transport error: %v", name, err)
	}
	if res.IsError {
		t.Fatalf("CallTool(%s) returned tool error: %+v", name, res.Content)
	}
	var out T
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatalf("marshal structured content for %s: %v", name, err)
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("unmarshal structured content for %s (%s): %v", name, string(raw), err)
	}
	return out
}

func TestToolParityAndPermissionModes(t *testing.T) {
	expectedAll := []string{
		// System & Settings (4)
		"system_health", "settings_get", "settings_update", "treasury_rates_sync",
		// Broker Accounts (6)
		"broker_account_list", "broker_account_create", "broker_account_update",
		"broker_account_delete", "broker_account_set_default", "broker_account_portfolio",
		// Trade Groups & Reconciliation (6)
		"trade_group_list", "trade_group_close", "trade_group_mark",
		"trade_group_delete", "broker_account_reconcile", "broker_position_claim",
		// Strategies (5)
		"strategy_list", "strategy_create", "strategy_update",
		"strategy_delete", "strategy_performance",
		// Scans & Signals (4)
		"scan_run", "scan_run_list", "signal_list", "signal_payoff",
		// Orders & Signal Execution (4)
		"signal_execute", "order_list", "order_sync", "order_cancel",
		// Market Data (3)
		"market_data_status", "market_data_download", "market_data_clear",
		// Experiments (7)
		"experiment_list", "experiment_create", "experiment_get",
		"experiment_orders", "experiment_signals", "experiment_ledger", "experiment_delete",
	}

	svc := setupService(t)

	// 1. Full mode: all 39 tools registered
	fullSession := connectInMemory(t, svc, mcpserver.Options{})
	fullTools, err := fullSession.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("ListTools full: %v", err)
	}
	gotNames := make(map[string]bool, len(fullTools.Tools))
	for _, tool := range fullTools.Tools {
		gotNames[tool.Name] = true
	}
	if len(gotNames) != len(expectedAll) {
		t.Fatalf("expected %d tools in full mode, got %d", len(expectedAll), len(gotNames))
	}
	for _, name := range expectedAll {
		if !gotNames[name] {
			t.Errorf("missing expected MCP tool: %s", name)
		}
	}

	// 2. DisableTrading mode: hides exactly the 3 broker trading tools
	noTradeSession := connectInMemory(t, svc, mcpserver.Options{DisableTrading: true})
	noTradeTools, err := noTradeSession.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("ListTools no-trade: %v", err)
	}
	if len(noTradeTools.Tools) != len(expectedAll)-3 {
		t.Fatalf("expected %d tools with DisableTrading, got %d", len(expectedAll)-3, len(noTradeTools.Tools))
	}
	for _, tool := range noTradeTools.Tools {
		if tool.Name == "signal_execute" || tool.Name == "trade_group_close" || tool.Name == "order_cancel" {
			t.Errorf("trading tool %s should be hidden when DisableTrading=true", tool.Name)
		}
	}

	// 3. ReadOnly mode: every registered tool must have ReadOnlyHint=true
	roSession := connectInMemory(t, svc, mcpserver.Options{ReadOnly: true})
	roTools, err := roSession.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("ListTools read-only: %v", err)
	}
	if len(roTools.Tools) != 18 {
		t.Fatalf("expected 18 read-only tools, got %d", len(roTools.Tools))
	}
	for _, tool := range roTools.Tools {
		if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			t.Errorf("tool %s exposed in ReadOnly mode without ReadOnlyHint=true", tool.Name)
		}
	}
}

func TestEndToEndCRUDAndPatchViaMCP(t *testing.T) {
	svc := setupService(t)
	session := connectInMemory(t, svc, mcpserver.Options{})

	// Health
	health := callToolJSON[app.HealthStatus](t, session, "system_health", nil)
	if health.Status != "ok" || health.Mode != "unconfigured" {
		t.Fatalf("unexpected health: %+v", health)
	}

	// Settings partial update + secret masking
	updatedSettings := callToolJSON[settings.PublicConfig](t, session, "settings_update", map[string]any{
		"risk_free_rate_mode":   "manual",
		"risk_free_rate_manual": 0.05,
		"databento_api_key":     "db-secret-key",
	})
	if updatedSettings.RiskFreeRateMode != "manual" || updatedSettings.RiskFreeRateManual != 0.05 || !updatedSettings.DatabentoAPIKeySet {
		t.Fatalf("unexpected settings after update: %+v", updatedSettings)
	}

	// Broker account create + partial patch + delete
	acc := callToolJSON[store.BrokerAccountRecord](t, session, "broker_account_create", map[string]any{
		"name":       "Sandbox Paper",
		"provider":   "tradier",
		"env":        "sandbox",
		"account_id": "VA12345",
		"token":      "super-secret-token",
		"is_default": true,
	})
	if acc.ID <= 0 || !acc.TokenSet || acc.Token != "" {
		t.Fatalf("unexpected created broker account: %+v", acc)
	}

	patchedAcc := callToolJSON[store.BrokerAccountRecord](t, session, "broker_account_update", map[string]any{
		"id":   acc.ID,
		"name": "Sandbox Paper Renamed",
	})
	if patchedAcc.Name != "Sandbox Paper Renamed" || patchedAcc.AccountID != "VA12345" || !patchedAcc.TokenSet {
		t.Fatalf("unexpected patched broker account: %+v", patchedAcc)
	}

	// Strategy create + partial patch (preserving all other fields) + list + delete
	strat := callToolJSON[store.StrategyRecord](t, session, "strategy_create", map[string]any{
		"name":              "AAPL CSP",
		"broker_account_id": acc.ID,
		"structure":         "csp",
		"symbols":           []string{"AAPL", "MSFT"},
		"min_dte":           14,
		"max_dte":           45,
		"min_delta":         0.15,
		"max_delta":         0.30,
		"enabled":           true,
	})
	if strat.ID <= 0 || strat.Name != "AAPL CSP" || !strat.Enabled {
		t.Fatalf("unexpected created strategy: %+v", strat)
	}

	patchedStrat := callToolJSON[store.StrategyRecord](t, session, "strategy_update", map[string]any{
		"id":      strat.ID,
		"enabled": false,
	})
	if patchedStrat.Enabled || patchedStrat.Name != "AAPL CSP" || patchedStrat.MinDTE != 14 || len(patchedStrat.Symbols) != 2 {
		t.Fatalf("partial patch did not preserve existing strategy fields: %+v", patchedStrat)
	}

	// Delete strategy and broker account
	callToolJSON[map[string]any](t, session, "strategy_delete", map[string]any{"id": strat.ID})
	callToolJSON[map[string]any](t, session, "broker_account_delete", map[string]any{"id": acc.ID})
}

func TestResourcesAndPrompts(t *testing.T) {
	svc := setupService(t)
	session := connectInMemory(t, svc, mcpserver.Options{})
	ctx := context.Background()

	resList, err := session.ListResources(ctx, nil)
	if err != nil {
		t.Fatalf("ListResources: %v", err)
	}
	if len(resList.Resources) != 8 {
		t.Fatalf("expected 8 static resources, got %d", len(resList.Resources))
	}

	healthRes, err := session.ReadResource(ctx, &mcp.ReadResourceParams{URI: "lazyoption://health"})
	if err != nil {
		t.Fatalf("ReadResource health: %v", err)
	}
	if len(healthRes.Contents) != 1 || healthRes.Contents[0].MIMEType != "application/json" {
		t.Fatalf("unexpected health resource: %+v", healthRes)
	}

	tmplList, err := session.ListResourceTemplates(ctx, nil)
	if err != nil {
		t.Fatalf("ListResourceTemplates: %v", err)
	}
	if len(tmplList.ResourceTemplates) != 1 || tmplList.ResourceTemplates[0].URITemplate != "lazyoption://experiments/{id}" {
		t.Fatalf("unexpected resource templates: %+v", tmplList.ResourceTemplates)
	}

	promptList, err := session.ListPrompts(ctx, nil)
	if err != nil {
		t.Fatalf("ListPrompts: %v", err)
	}
	if len(promptList.Prompts) != 3 {
		t.Fatalf("expected 3 prompts, got %d", len(promptList.Prompts))
	}

	gotPrompt, err := session.GetPrompt(ctx, &mcp.GetPromptParams{
		Name:      "backtest_workflow",
		Arguments: map[string]string{"from_date": "2026-01-01", "to_date": "2026-01-31"},
	})
	if err != nil {
		t.Fatalf("GetPrompt: %v", err)
	}
	if len(gotPrompt.Messages) != 1 {
		t.Fatalf("expected 1 prompt message, got %d", len(gotPrompt.Messages))
	}
}

func TestStreamableHTTPMount(t *testing.T) {
	svc := setupService(t)
	srv, err := server.NewWithService(svc)
	if err != nil {
		t.Fatalf("server.NewWithService: %v", err)
	}
	srv.MountMCP(mcpserver.NewHTTPHandler(svc, mcpserver.Options{}))

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	client := mcp.NewClient(&mcp.Implementation{Name: "http-test-client", Version: "1.0.0"}, nil)
	session, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint: ts.URL + "/mcp",
	}, nil)
	if err != nil {
		t.Fatalf("StreamableClientTransport connect: %v", err)
	}
	defer session.Close()

	health := callToolJSON[app.HealthStatus](t, session, "system_health", nil)
	if health.Status != "ok" {
		t.Fatalf("unexpected health via HTTP MCP: %+v", health)
	}
}
