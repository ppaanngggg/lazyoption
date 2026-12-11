package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"lazyoption/internal/app"
	"lazyoption/internal/rates"
	"lazyoption/internal/settings"
)

type updateSettingsInput struct {
	TradierEnv           string   `json:"tradier_env,omitempty" jsonschema:"Legacy Tradier environment: sandbox or production"`
	TradierAccountID     string   `json:"tradier_account_id,omitempty" jsonschema:"Legacy Tradier account ID"`
	TradierToken         string   `json:"tradier_token,omitempty" jsonschema:"Legacy Tradier API token (write-only, never echoed back)"`
	RiskFreeRateMode     string   `json:"risk_free_rate_mode,omitempty" jsonschema:"Risk-free rate mode: auto (US Treasury curve) or manual"`
	RiskFreeRateManual   *float64 `json:"risk_free_rate_manual,omitempty" jsonschema:"Manual risk-free rate as decimal (e.g. 0.045 for 4.5%)"`
	DatabentoAPIKey      string   `json:"databento_api_key,omitempty" jsonschema:"Databento API key for offline historical market data (write-only)"`
	ClearDatabentoAPIKey bool     `json:"clear_databento_api_key,omitempty" jsonschema:"Set true to clear the stored Databento API key"`
}

func registerSystemTools(s *mcp.Server, svc *app.Service, opts Options) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "system_health",
		Description: "Get LazyOption system health, version, active mode (unconfigured/sandbox/live), broker account summary, and Databento configuration status.",
		Annotations: readOnlyAnn("System Health", false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, app.HealthStatus, error) {
		return nil, svc.Health(), nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "settings_get",
		Description: "Get public runtime settings (risk-free rate mode, manual rate, cached US Treasury yield curve, and masked credential status).",
		Annotations: readOnlyAnn("Get Settings", false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, settings.PublicConfig, error) {
		return nil, svc.GetSettings(), nil
	})

	if opts.ReadOnly {
		return
	}

	mcp.AddTool(s, &mcp.Tool{
		Name:        "settings_update",
		Description: "Update runtime settings (risk-free rate mode/manual value, Databento API key, or legacy Tradier fields). Omitted fields retain their current values.",
		InputSchema: schemaWithEnums[updateSettingsInput](map[string][]any{
			"tradier_env":         {"sandbox", "production"},
			"risk_free_rate_mode": {"auto", "manual"},
		}),
		Annotations: writeAnn("Update Settings", true, false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in updateSettingsInput) (*mcp.CallToolResult, settings.PublicConfig, error) {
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
			TradierEnv:           in.TradierEnv,
			TradierAccountID:     in.TradierAccountID,
			TradierToken:         in.TradierToken,
			RiskFreeRateMode:     mode,
			RiskFreeRateManual:   manual,
			DatabentoAPIKey:      in.DatabentoAPIKey,
			ClearDatabentoAPIKey: in.ClearDatabentoAPIKey,
		})
		if err != nil {
			return nil, settings.PublicConfig{}, wrapToolError("settings_update", err)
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
}
