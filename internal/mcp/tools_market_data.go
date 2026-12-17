package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"lazyoption/internal/app"
	"lazyoption/internal/marketdata"
	"lazyoption/internal/store"
)

type downloadMarketDataInput struct {
	Provider string   `json:"provider,omitempty" jsonschema:"Historical market data source provider (e.g. databento; defaults to the first configured source in Settings)"`
	APIKey   string   `json:"api_key,omitempty" jsonschema:"Optional provider API key override (uses saved settings or provider env var if omitted)"`
	Symbols  []string `json:"symbols" jsonschema:"Underlying ticker symbols to download (e.g. [\"SPY\", \"XSP\"]). Index symbols (XSP, SPX, SPXW) download OPRA options from OPRA.PILLAR and synthesize 1m index bars locally via Put-Call Parity."`
	FromDate string   `json:"from_date" jsonschema:"Start date YYYY-MM-DD (US Eastern)"`
	ToDate   string   `json:"to_date" jsonschema:"End date YYYY-MM-DD (US Eastern)"`
	Force    bool     `json:"force,omitempty" jsonschema:"Re-download existing Parquet files if true"`
}

type marketDataInventoryInput struct {
	Symbol string `json:"symbol,omitempty" jsonschema:"Optional underlying ticker symbol filter (e.g. SPY, XSP); omit to return all cached symbols"`
}

type marketDataJobListInput struct {
	Limit int `json:"limit,omitempty" jsonschema:"Maximum number of jobs to return (default 50)"`
}

type marketDataJobListOutput struct {
	Count int                         `json:"count"`
	Jobs  []store.MarketDataJobRecord `json:"jobs"`
}

type marketDataJobCreateInput struct {
	Provider    string   `json:"provider,omitempty" jsonschema:"Historical market data source provider (e.g. databento; defaults to the first configured source in Settings)"`
	APIKey      string   `json:"api_key,omitempty" jsonschema:"Optional provider API key override"`
	Symbols     []string `json:"symbols" jsonschema:"Underlying ticker symbols to download (e.g. [\"SPY\", \"XSP\"]). Index symbols (XSP, SPX, SPXW) download OPRA options from OPRA.PILLAR and synthesize 1m index bars locally via Put-Call Parity."`
	FromDate    string   `json:"from_date" jsonschema:"Start date YYYY-MM-DD (US Eastern)"`
	ToDate      string   `json:"to_date" jsonschema:"End date YYYY-MM-DD (US Eastern)"`
	MinDTE      int      `json:"min_dte,omitempty" jsonschema:"Minimum DTE to download (default 0)"`
	MaxDTE      *int     `json:"max_dte,omitempty" jsonschema:"Maximum DTE to download (0 = 0DTE only, 7 = weekly, 45 = monthly, -1 = full chain; defaults to 0)"`
	Force       bool     `json:"force,omitempty" jsonschema:"Re-download existing Parquet partitions if true"`
	Concurrency int      `json:"concurrency,omitempty" jsonschema:"Concurrent workers across (symbol, date) slots (1-8, default 8)"`
}

type marketDataJobCancelInput struct {
	ID int64 `json:"id" jsonschema:"Market data job ID to cancel"`
}

type marketDataDeleteInput struct {
	Symbol   string `json:"symbol,omitempty" jsonschema:"Optional underlying symbol to delete (empty deletes across all symbols)"`
	FromDate string `json:"from_date,omitempty" jsonschema:"Optional inclusive start date YYYY-MM-DD"`
	ToDate   string `json:"to_date,omitempty" jsonschema:"Optional inclusive end date YYYY-MM-DD"`
}

type marketDataIndexClosesSyncInput struct {
	Series   string `json:"series,omitempty" jsonschema:"Official index daily close series to sync (default SP500; used for XSP ÷10 and SPXW ×1 PM-settlement calibration)"`
	FromDate string `json:"from_date,omitempty" jsonschema:"Optional start date YYYY-MM-DD (omit to fetch full available 10-year FRED history plus latest completed session)"`
	ToDate   string `json:"to_date,omitempty" jsonschema:"Optional end date YYYY-MM-DD"`
}

func registerMarketDataTools(s *mcp.Server, svc *app.Service, opts Options) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "market_data_status",
		Description: "Inspect summary statistics of the local offline Databento Parquet market data lake (symbols, date range, file counts, total bytes).",
		Annotations: readOnlyAnn("Market Data Status", false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, marketdata.Stats, error) {
		stats, err := svc.GetMarketDataStatus()
		if err != nil {
			return nil, marketdata.Stats{}, err
		}
		return nil, stats, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "market_data_inventory",
		Description: "Inspect the gap-aware local Parquet cache inventory grouped by symbol, contiguous coverage ranges, monthly breakdown, DTE coverage (min_dte/max_dte and dte_buckets: 0DTE, 1-7D, 8-45D, 46D+), official index settlement closes coverage (index_closes for SP500 -> XSP/SPXW, including missing settlement days), and exact disk usage. Pass symbol to filter to one underlying.",
		Annotations: readOnlyAnn("Market Data Inventory", false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in marketDataInventoryInput) (*mcp.CallToolResult, marketdata.Inventory, error) {
		inv, err := svc.GetMarketDataInventory(in.Symbol)
		if err != nil {
			return nil, marketdata.Inventory{}, err
		}
		return nil, inv, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "market_data_job_list",
		Description: "List active and recent asynchronous market data download jobs with live progress, bytes written, and error status.",
		Annotations: readOnlyAnn("List Market Data Jobs", false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in marketDataJobListInput) (*mcp.CallToolResult, marketDataJobListOutput, error) {
		jobs, err := svc.ListMarketDataJobs(in.Limit)
		if err != nil {
			return nil, marketDataJobListOutput{}, err
		}
		return nil, marketDataJobListOutput{Count: len(jobs), Jobs: jobs}, nil
	})

	if opts.ReadOnly {
		return
	}

	mcp.AddTool(s, &mcp.Tool{
		Name:        "market_data_job_create",
		Description: "Enqueue an asynchronous, concurrent, DTE-filtered Databento download job (with per-partition singleflight deduplication and Zstd compression). Recommended over market_data_download.",
		InputSchema: schemaWithEnums[marketDataJobCreateInput](map[string][]any{
			"provider": {"databento"},
		}),
		Annotations: writeAnn("Create Market Data Download Job", false, true),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in marketDataJobCreateInput) (*mcp.CallToolResult, store.MarketDataJobRecord, error) {
		maxDTE := 0
		if in.MaxDTE != nil {
			maxDTE = *in.MaxDTE
		}
		job, err := svc.CreateMarketDataJob(app.CreateMarketDataJobInput{
			Provider:    in.Provider,
			APIKey:      in.APIKey,
			Symbols:     in.Symbols,
			FromDate:    in.FromDate,
			ToDate:      in.ToDate,
			MinDTE:      in.MinDTE,
			MaxDTE:      maxDTE,
			Force:       in.Force,
			Concurrency: in.Concurrency,
			Source:      "mcp",
		})
		if err != nil {
			return nil, store.MarketDataJobRecord{}, wrapToolError("market_data_job_create", err)
		}
		return nil, job, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "market_data_job_cancel",
		Description: "Cancel an active or queued market data download job. Already downloaded partitions are preserved on disk.",
		Annotations: writeAnn("Cancel Market Data Job", true, false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in marketDataJobCancelInput) (*mcp.CallToolResult, store.MarketDataJobRecord, error) {
		job, err := svc.CancelMarketDataJob(in.ID)
		if err != nil {
			return nil, store.MarketDataJobRecord{}, wrapToolError("market_data_job_cancel", err)
		}
		return nil, job, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "market_data_delete",
		Description: "Delete targeted cached market data partitions by symbol and optional date range (refuses deletion while overlapping download jobs or experiments are running).",
		Annotations: destructiveAnn("Delete Market Data Partitions", false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in marketDataDeleteInput) (*mcp.CallToolResult, marketdata.DeleteResult, error) {
		res, err := svc.DeleteMarketDataPartitions(app.DeleteMarketDataInput{
			Symbol:   in.Symbol,
			FromDate: in.FromDate,
			ToDate:   in.ToDate,
		})
		if err != nil {
			return nil, marketdata.DeleteResult{}, wrapToolError("market_data_delete", err)
		}
		return nil, res, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "market_data_download",
		Description: "Synchronously download historical underlying and option quote data from Databento into the local offline Parquet lake (for small ranges; prefer market_data_job_create for multi-day downloads).",
		InputSchema: schemaWithEnums[downloadMarketDataInput](map[string][]any{
			"provider": {"databento"},
		}),
		Annotations: writeAnn("Download Market Data", true, true),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in downloadMarketDataInput) (*mcp.CallToolResult, app.DownloadMarketDataResult, error) {
		res, err := svc.DownloadMarketData(ctx, app.DownloadMarketDataInput{
			Provider: in.Provider,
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
		Name:        "market_data_index_closes_sync",
		Description: "Sync free, keyless official index daily closing prices (FRED SP500 primary with Yahoo Finance ^GSPC fallback) into data/market/indices/daily-close/SP500.parquet to calibrate exact 16:00 ET PM-settlement prices for XSP (÷10) and SPXW (×1) 0DTE H2E backtests without re-downloading OPRA options.",
		InputSchema: schemaWithEnums[marketDataIndexClosesSyncInput](map[string][]any{
			"series": {"SP500"},
		}),
		Annotations: writeAnn("Sync Official Index Daily Closes", true, true),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in marketDataIndexClosesSyncInput) (*mcp.CallToolResult, app.SyncIndexClosesResult, error) {
		res, err := svc.SyncIndexCloses(ctx, app.SyncIndexClosesInput{
			Series:   in.Series,
			FromDate: in.FromDate,
			ToDate:   in.ToDate,
		})
		if err != nil {
			return nil, app.SyncIndexClosesResult{}, wrapToolError("market_data_index_closes_sync", err)
		}
		return nil, res, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "market_data_clear",
		Description: "Delete all downloaded offline Parquet market data files from the local market lake (blocked while active download jobs or experiments are running).",
		Annotations: destructiveAnn("Clear Market Data", false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, statusOutput, error) {
		if err := svc.ClearMarketData(); err != nil {
			return nil, statusOutput{}, wrapToolError("market_data_clear", err)
		}
		return nil, statusOutput{Status: "cleared", Resource: "market_data"}, nil
	})
}
