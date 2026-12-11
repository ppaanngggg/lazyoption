package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"lazyoption/internal/app"
	"lazyoption/internal/broker/databento"
)

type downloadMarketDataInput struct {
	APIKey   string   `json:"api_key,omitempty" jsonschema:"Optional Databento API key override (uses saved settings or DATABENTO_API_KEY if omitted)"`
	Symbols  []string `json:"symbols" jsonschema:"Underlying ticker symbols to download (e.g. [\"SPY\", \"AAPL\"])"`
	FromDate string   `json:"from_date" jsonschema:"Start date YYYY-MM-DD (US Eastern)"`
	ToDate   string   `json:"to_date" jsonschema:"End date YYYY-MM-DD (US Eastern)"`
	Force    bool     `json:"force,omitempty" jsonschema:"Re-download existing Parquet files if true"`
}

func registerMarketDataTools(s *mcp.Server, svc *app.Service, opts Options) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "market_data_status",
		Description: "Inspect the local offline Databento Parquet market data lake (available symbols, date range, and file counts).",
		Annotations: readOnlyAnn("Market Data Status", false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, databento.LakeStats, error) {
		stats, err := svc.GetMarketDataStatus()
		if err != nil {
			return nil, databento.LakeStats{}, err
		}
		return nil, stats, nil
	})

	if opts.ReadOnly {
		return
	}

	mcp.AddTool(s, &mcp.Tool{
		Name:        "market_data_download",
		Description: "Download historical underlying and option quote data from Databento into the local offline Parquet lake.",
		Annotations: writeAnn("Download Market Data", true, true),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in downloadMarketDataInput) (*mcp.CallToolResult, app.DownloadMarketDataResult, error) {
		res, err := svc.DownloadMarketData(ctx, app.DownloadMarketDataInput{
			APIKey:   in.APIKey,
			Symbols:  in.Symbols,
			FromDate: in.FromDate,
			ToDate:   in.ToDate,
			Force:    in.Force,
		})
		if err != nil {
			return nil, app.DownloadMarketDataResult{}, wrapToolError("market_data_download", err)
		}
		return nil, res, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "market_data_clear",
		Description: "Delete all downloaded offline Parquet market data files from the local market lake.",
		Annotations: destructiveAnn("Clear Market Data", false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, statusOutput, error) {
		if err := svc.ClearMarketData(); err != nil {
			return nil, statusOutput{}, wrapToolError("market_data_clear", err)
		}
		return nil, statusOutput{Status: "cleared", Resource: "market_data"}, nil
	})
}
