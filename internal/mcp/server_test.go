package mcpserver_test

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"lazyoption/internal/app"
	"lazyoption/internal/broker"
	"lazyoption/internal/engine"
	mcpserver "lazyoption/internal/mcp"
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

	return app.New(st, cfgMgr)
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
		// Broker Accounts (8)
		"broker_account_list", "broker_account_create", "broker_account_update",
		"broker_account_delete", "broker_account_portfolio",
		"broker_account_equity_snapshots", "broker_account_orders", "broker_account_order_cancel",
		// Trade Groups & Reconciliation (7)
		"trade_group_list", "trade_group_close", "trade_group_mark",
		"trade_group_delete", "broker_account_reconcile", "broker_position_claim",
		"reconciliation_summary",
		// Strategies (6)
		"strategy_presets", "strategy_list", "strategy_create", "strategy_update",
		"strategy_delete", "strategy_performance",
		// Account Strategies (3)
		"account_strategy_list", "account_strategy_upsert", "account_strategy_delete",
		// Scans & Signals (3)
		"scan_run_list", "signal_list", "signal_payoff",
		// Orders (3)
		"order_list", "order_sync", "order_cancel",
		// Market Data (8)
		"market_data_status", "market_data_inventory", "market_data_job_list",
		"market_data_job_create", "market_data_job_cancel", "market_data_delete",
		"market_data_download", "market_data_index_closes_sync", "market_data_clear",
		// Experiments (16)
		"experiment_list", "experiment_tag_list", "experiment_symbol_list", "experiment_create", "experiment_get", "experiment_update",
		"experiment_deploy", "experiment_orders", "experiment_signals", "experiment_ledger",
		"experiment_timeline", "experiment_trade_group_track", "experiment_compare",
		"experiment_batch_tags", "experiment_delete", "experiment_batch_delete",
		// Portfolios (5)
		"portfolio_list", "portfolio_get", "portfolio_compare", "portfolio_create", "portfolio_delete",
	}

	svc := setupService(t)

	// 1. Full mode: all expected tools registered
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

	// 2. DisableTrading mode: hides the 3 broker trading tools (trade_group_close, order_cancel, broker_account_order_cancel)
	noTradeSession := connectInMemory(t, svc, mcpserver.Options{DisableTrading: true})
	noTradeTools, err := noTradeSession.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("ListTools no-trade: %v", err)
	}
	if len(noTradeTools.Tools) != len(expectedAll)-3 {
		t.Fatalf("expected %d tools with DisableTrading, got %d", len(expectedAll)-3, len(noTradeTools.Tools))
	}
	for _, tool := range noTradeTools.Tools {
		if tool.Name == "trade_group_close" || tool.Name == "order_cancel" || tool.Name == "broker_account_order_cancel" {
			t.Errorf("trading tool %s should be hidden when DisableTrading=true", tool.Name)
		}
	}

	// 3. ReadOnly mode: every registered tool must have ReadOnlyHint=true
	roSession := connectInMemory(t, svc, mcpserver.Options{ReadOnly: true})
	roTools, err := roSession.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("ListTools read-only: %v", err)
	}
	if len(roTools.Tools) != 32 {
		t.Fatalf("expected 32 read-only tools, got %d", len(roTools.Tools))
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
		"market_data": map[string]any{
			"sources": []map[string]any{
				{"provider": "databento", "api_key": "db-secret-key"},
			},
		},
	})
	if updatedSettings.RiskFreeRateMode != "manual" || updatedSettings.RiskFreeRateManual != 0.05 ||
		len(updatedSettings.MarketData.Sources) == 0 || !updatedSettings.MarketData.Sources[0].KeySet {
		t.Fatalf("unexpected settings after update: %+v", updatedSettings)
	}

	// Broker account create + partial patch + settings market_data_account_id
	acc := callToolJSON[store.BrokerAccountRecord](t, session, "broker_account_create", map[string]any{
		"name":       "Sandbox Paper",
		"provider":   "alpaca",
		"env":        "sandbox",
		"account_id": "PK12345",
		"token":      "super-secret-token",
	})
	if acc.ID <= 0 || !acc.TokenSet || acc.Token != "" {
		t.Fatalf("unexpected created broker account: %+v", acc)
	}

	patchedAcc := callToolJSON[store.BrokerAccountRecord](t, session, "broker_account_update", map[string]any{
		"id":   acc.ID,
		"name": "Sandbox Paper Renamed",
	})
	if patchedAcc.Name != "Sandbox Paper Renamed" || patchedAcc.AccountID != "PK12345" || !patchedAcc.TokenSet {
		t.Fatalf("unexpected patched broker account: %+v", patchedAcc)
	}

	mdSettings := callToolJSON[settings.PublicConfig](t, session, "settings_update", map[string]any{
		"market_data_account_id": acc.ID,
	})
	if mdSettings.MarketDataAccountID == nil || *mdSettings.MarketDataAccountID != acc.ID {
		t.Fatalf("expected market_data_account_id=%d, got %+v", acc.ID, mdSettings.MarketDataAccountID)
	}

	// Pure static Strategy create + partial patch (preserving all other fields)
	cspSpec, err := engine.BuildPreset("csp", engine.PresetOptions{Symbols: []string{"AAPL", "MSFT"}, MinDTE: 14, MaxDTE: 45, MinDelta: 0.15, MaxDelta: 0.30})
	if err != nil {
		t.Fatalf("BuildPreset: %v", err)
	}
	strat := callToolJSON[store.StrategyRecord](t, session, "strategy_create", map[string]any{
		"name": "AAPL CSP",
		"spec": cspSpec,
	})
	if strat.ID <= 0 || strat.Name != "AAPL CSP" {
		t.Fatalf("unexpected created strategy: %+v", strat)
	}

	patchedStrat := callToolJSON[store.StrategyRecord](t, session, "strategy_update", map[string]any{
		"id":   strat.ID,
		"name": "AAPL CSP Updated",
	})
	if patchedStrat.Name != "AAPL CSP Updated" || patchedStrat.Spec.Legs[0].DTE.Min != 14 || len(patchedStrat.Spec.Symbols) != 2 {
		t.Fatalf("partial patch did not preserve existing strategy fields: %+v", patchedStrat)
	}

	// Account Strategy CRUD via MCP
	bind := callToolJSON[store.AccountStrategyRecord](t, session, "account_strategy_upsert", map[string]any{
		"broker_account_id": acc.ID,
		"strategy_id":       strat.ID,
		"mode":              "auto",
	})
	if bind.BrokerAccountID != acc.ID || bind.StrategyID != strat.ID || !bind.Enabled || bind.Mode != "auto" {
		t.Fatalf("unexpected upserted account strategy: %+v", bind)
	}
	pausedBind := callToolJSON[store.AccountStrategyRecord](t, session, "account_strategy_upsert", map[string]any{
		"broker_account_id": acc.ID,
		"strategy_id":       strat.ID,
		"enabled":           false,
	})
	if pausedBind.Enabled || pausedBind.Mode != "auto" {
		t.Fatalf("expected paused account strategy preserving mode, got %+v", pausedBind)
	}
	delBind := callToolJSON[map[string]any](t, session, "account_strategy_delete", map[string]any{
		"broker_account_id": acc.ID,
		"strategy_id":       strat.ID,
	})
	if delBind["status"] != "deleted" {
		t.Fatalf("unexpected account_strategy_delete output: %+v", delBind)
	}

	// Delete strategy and broker account
	delStrat := callToolJSON[map[string]any](t, session, "strategy_delete", map[string]any{"id": strat.ID})
	if delStrat["status"] != "deleted" || delStrat["resource"] != "strategy" {
		t.Fatalf("unexpected strategy_delete output: %+v", delStrat)
	}
	delAcc := callToolJSON[map[string]any](t, session, "broker_account_delete", map[string]any{"id": acc.ID})
	if delAcc["status"] != "deleted" || delAcc["resource"] != "broker_account" {
		t.Fatalf("unexpected broker_account_delete output: %+v", delAcc)
	}
}

func TestInstructionsSchemasAndErrorHints(t *testing.T) {
	svc := setupService(t)
	session := connectInMemory(t, svc, mcpserver.Options{})
	ctx := context.Background()

	// 1. Server instructions document critical unit conventions and tool boundaries
	initRes := session.InitializeResult()
	if initRes == nil {
		t.Fatalf("expected non-nil InitializeResult")
	}
	for _, want := range []string{"per-share USD", "trade_group_close", "trade_group_mark", "account_strategy_upsert"} {
		if !strings.Contains(initRes.Instructions, want) {
			t.Errorf("server instructions missing %q", want)
		}
	}

	// 2. Inspect generated InputSchemas for enums and non-empty field descriptions
	toolsRes, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	toolByName := make(map[string]*mcp.Tool, len(toolsRes.Tools))
	for _, tool := range toolsRes.Tools {
		toolByName[tool.Name] = tool
	}

	getProps := func(toolName string) map[string]map[string]any {
		t.Helper()
		tool, ok := toolByName[toolName]
		if !ok {
			t.Fatalf("missing tool %s", toolName)
		}
		raw, err := json.Marshal(tool.InputSchema)
		if err != nil {
			t.Fatalf("marshal InputSchema for %s: %v", toolName, err)
		}
		var schema map[string]any
		if err := json.Unmarshal(raw, &schema); err != nil {
			t.Fatalf("unmarshal InputSchema for %s: %v", toolName, err)
		}
		propsRaw, _ := schema["properties"].(map[string]any)
		props := make(map[string]map[string]any, len(propsRaw))
		for k, v := range propsRaw {
			if m, ok := v.(map[string]any); ok {
				props[k] = m
			}
		}
		return props
	}

	// Verify strategy_update has descriptions on all fields and exposes spec
	stratUpdateProps := getProps("strategy_update")
	if len(stratUpdateProps) < 3 {
		t.Fatalf("expected 3+ fields in strategy_update schema, got %d", len(stratUpdateProps))
	}
	for field, prop := range stratUpdateProps {
		desc, _ := prop["description"].(string)
		if strings.TrimSpace(desc) == "" {
			t.Errorf("strategy_update.%s is missing description", field)
		}
	}
	if _, ok := stratUpdateProps["spec"]; !ok {
		t.Errorf("strategy_update.spec is missing")
	}

	// Verify account_strategy_upsert constrains mode enum strictly
	bindUpsertProps := getProps("account_strategy_upsert")
	if _, ok := bindUpsertProps["mode"]["enum"]; !ok {
		t.Errorf("account_strategy_upsert.mode is missing enum constraint")
	}

	// Verify trade_group_close clarifies per-share USD unit and constrains order_type enum
	closeProps := getProps("trade_group_close")
	if desc, _ := closeProps["limit_price"]["description"].(string); !strings.Contains(desc, "per-share USD") {
		t.Errorf("trade_group_close.limit_price description should clarify per-share USD, got %q", desc)
	}
	if _, ok := closeProps["order_type"]["enum"]; !ok {
		t.Errorf("trade_group_close.order_type is missing enum constraint")
	}

	// 3. Actionable error hints on NotFound
	res, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "experiment_get",
		Arguments: map[string]any{"id": 999999},
	})
	if err != nil {
		t.Fatalf("CallTool(experiment_get) transport error: %v", err)
	}
	if !res.IsError {
		t.Fatalf("expected tool error for missing experiment ID")
	}
	rawContent, _ := json.Marshal(res.Content)
	if !strings.Contains(string(rawContent), "experiment_list") {
		t.Errorf("expected actionable hint referencing experiment_list, got %s", string(rawContent))
	}
}

func TestResources(t *testing.T) {
	svc := setupService(t)
	session := connectInMemory(t, svc, mcpserver.Options{})
	ctx := context.Background()

	resList, err := session.ListResources(ctx, nil)
	if err != nil {
		t.Fatalf("ListResources: %v", err)
	}
	if len(resList.Resources) != 9 {
		t.Fatalf("expected 9 static resources, got %d", len(resList.Resources))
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
}

func TestStreamableHTTPMount(t *testing.T) {
	svc := setupService(t)
	srv, err := server.New(svc)
	if err != nil {
		t.Fatalf("server.New: %v", err)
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

func TestExperimentCreate_RequiresStrategyAndAcceptsSnapshot(t *testing.T) {
	svc := setupService(t)
	session := connectInMemory(t, svc, mcpserver.Options{})

	// Calling experiment_create with neither strategy_ids nor strategies_snapshot must fail.
	res, err := session.CallTool(context.Background(), &mcp.CallToolParams{
		Name: "experiment_create",
		Arguments: map[string]any{
			"from_date": "2026-05-04",
			"to_date":   "2026-05-05",
		},
	})
	if err != nil {
		t.Fatalf("CallTool protocol error: %v", err)
	}
	if !res.IsError {
		t.Fatalf("expected error when neither strategy_ids nor strategies_snapshot is provided")
	}

	// Providing an invalid strategies_snapshot entry must fail with validation error.
	res2, err := session.CallTool(context.Background(), &mcp.CallToolParams{
		Name: "experiment_create",
		Arguments: map[string]any{
			"from_date": "2026-05-04",
			"to_date":   "2026-05-05",
			"strategies_snapshot": []map[string]any{
				{"name": "", "spec": map[string]any{"symbols": []string{"SPY"}}},
			},
		},
	})
	if err != nil {
		t.Fatalf("CallTool protocol error: %v", err)
	}
	if !res2.IsError {
		t.Fatalf("expected validation error for unnamed strategy in strategies_snapshot")
	}
}

func TestOpenOrdersResourceAndExpandedStructureEnums(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	cfgMgr, err := settings.NewManager(st)
	if err != nil {
		t.Fatalf("settings.NewManager: %v", err)
	}
	svc := app.New(st, cfgMgr)
	svc.SetTradingBrokerFactory(func(_ broker.Credentials) (broker.TradingBroker, string, error) {
		return nil, "", broker.ErrNotConfigured
	})
	session := connectInMemory(t, svc, mcpserver.Options{})

	acc := callToolJSON[store.BrokerAccountRecord](t, session, "broker_account_create", map[string]any{
		"name":       "MCP Paper",
		"provider":   "alpaca",
		"env":        "sandbox",
		"account_id": "PA-MCP",
		"token":      "sec-mcp",
	})

	// Seed a partially_filled order and a filled order; lazyoption://orders/open must return the partially_filled order via status="active".
	partOrd, err := st.CreateTradeOrder(store.TradeOrderRecord{
		BrokerAccountID: &acc.ID, Symbol: "SPY", Structure: "long_call", Expiration: "2026-06-19",
		Quantity: 4, FilledQuantity: 2, LimitPrice: 3.10, Status: "partially_filled", OrderIntent: "open",
	})
	if err != nil {
		t.Fatalf("CreateTradeOrder(partially_filled): %v", err)
	}
	_, _ = st.CreateTradeOrder(store.TradeOrderRecord{
		BrokerAccountID: &acc.ID, Symbol: "SPY", Structure: "csp", Expiration: "2026-06-19",
		Quantity: 1, FilledQuantity: 1, LimitPrice: 1.50, Status: "filled", OrderIntent: "open",
	})

	rr, err := session.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: "lazyoption://orders/open"})
	if err != nil || len(rr.Contents) != 1 {
		t.Fatalf("ReadResource(orders/open): (%+v, %v)", rr, err)
	}
	var openOrders []store.TradeOrderRecord
	if err := json.Unmarshal([]byte(rr.Contents[0].Text), &openOrders); err != nil {
		t.Fatalf("unmarshal open orders: %v", err)
	}
	if len(openOrders) != 1 || openOrders[0].ID != partOrd.ID {
		t.Fatalf("expected lazyoption://orders/open to return partially_filled order #%d, got %+v", partOrd.ID, openOrders)
	}

	// Verify expanded structure enums on broker_position_claim and signal_list (e.g. long_call, bull_call_spread).
	claimed := callToolJSON[store.TradeGroupRecord](t, session, "broker_position_claim", map[string]any{
		"broker_account_id": acc.ID,
		"symbol":            "SPY",
		"structure":         "long_call",
		"expiration":        "2026-06-19",
		"quantity":          1,
		"entry_credit":      -2.50,
		"legs": []map[string]any{
			{"action": "buy", "option_type": "call", "strike": 500, "contract_symbol": "SPY260619C00500000", "quantity": 1},
		},
	})
	if claimed.Structure != "long_call" || claimed.EntryCredit != -2.50 {
		t.Fatalf("unexpected claimed long_call group: %+v", claimed)
	}

	_ = callToolJSON[map[string]any](t, session, "signal_list", map[string]any{
		"structure": "bull_call_spread",
		"all_runs":  true,
	})
}

func TestExperimentMetadataTagsAndBatchViaMCP(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	cfgMgr, err := settings.NewManager(st)
	if err != nil {
		t.Fatalf("settings.NewManager: %v", err)
	}
	svc := app.New(st, cfgMgr)
	session := connectInMemory(t, svc, mcpserver.Options{})

	e1, err := st.CreateExperiment(store.ExperimentRecord{
		Name: "MCP Exp 1", Tags: []string{"spy", "0dte"}, Status: "completed",
		FromDate: "2026-01-02", ToDate: "2026-01-31", InitialCash: 100000, RealizedPL: 350,
	})
	if err != nil {
		t.Fatalf("CreateExperiment e1: %v", err)
	}
	e2, err := st.CreateExperiment(store.ExperimentRecord{
		Name: "MCP Exp 2", Tags: []string{"spy"}, Status: "failed",
		FromDate: "2026-01-02", ToDate: "2026-01-31", InitialCash: 100000,
	})
	if err != nil {
		t.Fatalf("CreateExperiment e2: %v", err)
	}

	// Update name and tags via experiment_update; immutable result stays intact.
	updated := callToolJSON[struct {
		ID         int64    `json:"id"`
		Name       string   `json:"name"`
		Tags       []string `json:"tags"`
		RealizedPL float64  `json:"realized_pl"`
	}](t, session, "experiment_update", map[string]any{
		"id":   e1.ID,
		"name": "MCP Exp 1 Updated",
		"tags": []string{"SPY", "0dte", "winner"},
	})
	if updated.Name != "MCP Exp 1 Updated" || len(updated.Tags) != 3 || updated.RealizedPL != 350 {
		t.Fatalf("unexpected experiment_update output: %+v", updated)
	}

	// List distinct tags via experiment_tag_list.
	tagList := callToolJSON[struct {
		Tags []store.ExperimentTagCount `json:"tags"`
	}](t, session, "experiment_tag_list", map[string]any{})
	if len(tagList.Tags) != 3 || tagList.Tags[0].Tag != "spy" || tagList.Tags[0].Count != 2 {
		t.Fatalf("unexpected experiment_tag_list: %+v", tagList)
	}

	// Filter experiment_list with AND tag semantics.
	listed := callToolJSON[struct {
		Experiments []struct {
			ID int64 `json:"id"`
		} `json:"experiments"`
		Total int `json:"total"`
	}](t, session, "experiment_list", map[string]any{
		"tags": []string{"spy", "winner"},
	})
	if listed.Total != 1 || len(listed.Experiments) != 1 || listed.Experiments[0].ID != e1.ID {
		t.Fatalf("unexpected experiment_list(tags=spy,winner): %+v", listed)
	}

	// List distinct symbols via experiment_symbol_list and filter experiment_list by symbol.
	symList := callToolJSON[struct {
		Symbols []store.ExperimentSymbolCount `json:"symbols"`
	}](t, session, "experiment_symbol_list", map[string]any{})
	if symList.Symbols == nil {
		t.Fatalf("expected non-nil symbols slice from experiment_symbol_list")
	}
	byMissingSym := callToolJSON[struct {
		Experiments []struct {
			ID int64 `json:"id"`
		} `json:"experiments"`
		Total int `json:"total"`
	}](t, session, "experiment_list", map[string]any{
		"symbol": "NONEXISTENT",
	})
	if byMissingSym.Total != 0 || len(byMissingSym.Experiments) != 0 {
		t.Fatalf("expected 0 experiments for NONEXISTENT symbol, got %+v", byMissingSym)
	}

	// Batch tag add & remove.
	batchTagRes := callToolJSON[app.BatchUpdateExperimentTagsResult](t, session, "experiment_batch_tags", map[string]any{
		"ids":         []int64{e1.ID, e2.ID},
		"add_tags":    []string{"batch-tag"},
		"remove_tags": []string{"winner"},
	})
	if batchTagRes.UpdatedCount != 2 {
		t.Fatalf("unexpected experiment_batch_tags: %+v", batchTagRes)
	}

	// Batch delete both experiments.
	batchDelRes := callToolJSON[app.BatchDeleteExperimentsResult](t, session, "experiment_batch_delete", map[string]any{
		"ids": []int64{e1.ID, e2.ID},
	})
	if batchDelRes.DeletedCount != 2 {
		t.Fatalf("unexpected experiment_batch_delete: %+v", batchDelRes)
	}
}

func TestSignalPayoff_ExperimentScopeViaMCP(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	cfgMgr, err := settings.NewManager(st)
	if err != nil {
		t.Fatalf("settings.NewManager: %v", err)
	}
	svc := app.New(st, cfgMgr)
	session := connectInMemory(t, svc, mcpserver.Options{})

	exp, err := st.CreateExperiment(store.ExperimentRecord{
		Name: "MCP Payoff Exp", Status: "completed", FromDate: "2026-05-04", ToDate: "2026-05-04", InitialCash: 100000,
	})
	if err != nil {
		t.Fatalf("CreateExperiment: %v", err)
	}
	stratID := int64(-1)
	if err := st.PersistExperimentRun(exp.ID, store.ExperimentRunData{
		Experiment: exp,
		ScanRuns:   []store.ScanRunRecord{{ID: 1, TriggerType: "replay", StrategyID: &stratID, Mode: "replay", Status: "completed", SignalCount: 1}},
		Signals: []store.SignalRecord{{
			ID: 1, StrategyID: &stratID, RunID: 1, Symbol: "SPY", Structure: "csp", UnderlyingPrice: 500, Strike: 490,
			Expiration: "2026-05-15", DTE: 11, NetCredit: 2.0, MaxProfit: 200, MaxLoss: 48800, Breakevens: []float64{488},
			Legs:         []store.SignalLegRecord{{LegIndex: 0, Action: "sell", OptionType: "put", Strike: 490, Expiration: "2026-05-15", ContractSymbol: "SPY260515P00490000", Quantity: 1, Mid: 2.0}},
			SufficientBP: true,
		}},
	}); err != nil {
		t.Fatalf("PersistExperimentRun: %v", err)
	}
	sigs, _, err := st.QueryExperimentSignals(exp.ID, store.SignalFilter{})
	if err != nil || len(sigs) != 1 {
		t.Fatalf("QueryExperimentSignals = (%d, %v)", len(sigs), err)
	}

	payoff := callToolJSON[app.SignalPayoff](t, session, "signal_payoff", map[string]any{
		"id":            sigs[0].ID,
		"experiment_id": exp.ID,
	})
	if payoff.SignalID != sigs[0].ID || payoff.Symbol != "SPY" || len(payoff.Series) < 20 {
		t.Fatalf("unexpected MCP experiment signal_payoff: %+v", payoff)
	}
}
