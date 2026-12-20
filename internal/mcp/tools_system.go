package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"lazyoption/internal/app"
	"lazyoption/internal/marketclock"
	"lazyoption/internal/rates"
	"lazyoption/internal/settings"
)

type updateSettingsInput struct {
	RiskFreeRateMode       string                             `json:"risk_free_rate_mode,omitempty" jsonschema:"Risk-free rate mode: auto (US Treasury curve) or manual"`
	RiskFreeRateManual     *float64                           `json:"risk_free_rate_manual,omitempty" jsonschema:"Manual risk-free rate as decimal (e.g. 0.045 for 4.5%)"`
	MarketDataAccountID    *int64                             `json:"market_data_account_id,omitempty" jsonschema:"Optional broker account ID used as the default read-only live market data source for scanning"`
	ClearMarketDataAccount bool                               `json:"clear_market_data_account_id,omitempty" jsonschema:"Set true to clear market_data_account_id"`
	MarketData             *settings.MarketDataSettingsUpdate `json:"market_data,omitempty" jsonschema:"Historical market data source credentials (e.g. {\"sources\":[{\"provider\":\"databento\",\"api_key\":\"...\"}]})"`
}

func registerSystemTools(s *mcp.Server, svc *app.Service) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "system_health",
		Description: "Get LazyOption system health, version, active mode (unconfigured/sandbox/live), broker account summary, and Databento configuration status.",
		Annotations: readOnlyAnn("System Health", false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, app.HealthStatus, error) {
		return nil, svc.Health(), nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "settings_get",
		Description: "Get public runtime settings (risk-free rate mode, manual rate, cached US Treasury yield curve, event calendar status, and masked credential status).",
		Annotations: readOnlyAnn("Get Settings", false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, app.PublicSettings, error) {
		return nil, svc.GetSettings(), nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "settings_update",
		Description: "Update runtime settings (risk-free rate mode/manual value and historical market data API keys). Omitted fields retain their current values.",
		InputSchema: schemaWithEnums[updateSettingsInput](map[string][]any{
			"risk_free_rate_mode": {"auto", "manual"},
		}),
		Annotations: writeAnn("Update Settings", true, false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in updateSettingsInput) (*mcp.CallToolResult, app.PublicSettings, error) {
		cur := svc.GetSettings()
		mode := in.RiskFreeRateMode
		if mode == "" {
			mode = cur.RiskFreeRateMode
		}
		manual := in.RiskFreeRateManual
		if manual == nil {
			v := cur.RiskFreeRateManual
			manual = &v
		}
		updated, err := svc.UpdateSettings(settings.UpdateInput{
			RiskFreeRateMode:         mode,
			RiskFreeRateManual:       manual,
			MarketDataAccountID:      in.MarketDataAccountID,
			ClearMarketDataAccountID: in.ClearMarketDataAccount,
			MarketData:               in.MarketData,
		})
		if err != nil {
			return nil, app.PublicSettings{}, wrapToolError("settings_update", err)
		}
		return nil, updated, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "treasury_rates_sync",
		Description: "Fetch the latest US Treasury yield curve and cache it in settings for Black-Scholes pricing.",
		Annotations: writeAnn("Sync Treasury Rates", true, true),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, rates.YieldCurve, error) {
		curve, err := svc.SyncTreasuryRates(ctx)
		if err != nil {
			return nil, rates.YieldCurve{}, wrapToolError("treasury_rates_sync", err)
		}
		return nil, curve, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "event_calendar_sync",
		Description: "Fetch the official Federal Reserve FOMC meeting calendar, persist it locally, and activate it for schedule blackout_events holding-period checks. Returns the synced calendar coverage and fetched status.",
		Annotations: writeAnn("Sync Event Calendar", true, true),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, marketclock.EventCalendarStatus, error) {
		status, err := svc.SyncEventCalendar(ctx)
		if err != nil {
			return nil, marketclock.EventCalendarStatus{}, wrapToolError("event_calendar_sync", err)
		}
		return nil, status, nil
	})
}
