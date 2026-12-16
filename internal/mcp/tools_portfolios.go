package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"lazyoption/internal/app"
	"lazyoption/internal/store"
)

type listPortfoliosInput struct {
	Limit   int    `json:"limit,omitempty" jsonschema:"Maximum number of saved portfolios to return (default 50, max 200)"`
	SortBy  string `json:"sort_by,omitempty" jsonschema:"Sort field: created_at (default), sharpe_ratio, total_return_pct (percent), annualized_return_pct (percent), max_drawdown_pct (percent), calmar_ratio, romad (net P&L / max drawdown USD), alpha_pct (annualized percent), or beta. alpha_pct and beta sort portfolios without benchmark data last."`
	SortDir string `json:"sort_dir,omitempty" jsonschema:"Sort direction: desc (default) or asc"`
}

type listPortfoliosOutput struct {
	Items []app.PortfolioListItem `json:"items"`
	Count int                     `json:"count"`
}

type portfolioGetInput struct {
	ID              int64  `json:"id" jsonschema:"Saved portfolio ID (from portfolio_list)"`
	BenchmarkSymbol string `json:"benchmark_symbol,omitempty" jsonschema:"Optional benchmark ticker override (e.g. SPY, QQQ) to recompute Beta/Alpha on the fly without modifying the saved portfolio"`
	IncludeCurve    bool   `json:"include_curve,omitempty" jsonschema:"Include daily equity/drawdown/benchmark curve points (default false to save context)"`
}

type portfolioIDInput struct {
	ID int64 `json:"id" jsonschema:"Saved portfolio ID (from portfolio_list)"`
}

type createPortfolioInput struct {
	AllocationMode  string    `json:"allocation_mode,omitempty" jsonschema:"Capital basis: margin_normalized (default when every experiment has peak_collateral and not all are risk_pct; additive non-compounding returns on peak margin), lot_multipliers (daily USD P&L x lot_multipliers on capital), or account_equity (legacy compounded account returns)"`
	LotMultipliers  []float64 `json:"lot_multipliers,omitempty" jsonschema:"Per-experiment contract multipliers matching experiment_ids length (used only when allocation_mode is lot_multipliers; default 1 each)"`
	Name            string    `json:"name" jsonschema:"Human-readable portfolio name (e.g. 'Core 60/40 IC + Strangle')"`
	Notes           string    `json:"notes,omitempty" jsonschema:"Optional research notes or hypothesis"`
	ExperimentIDs   []int64   `json:"experiment_ids" jsonschema:"2 to 10 completed experiment IDs to combine"`
	Weights         []float64 `json:"weights,omitempty" jsonschema:"Optional non-negative weights matching experiment_ids length (auto-normalized to 1.0; used when weighting_mode is manual)"`
	WeightingMode   string    `json:"weighting_mode,omitempty" jsonschema:"Allocation weighting mode: manual, equal, or inverse_vol (inverse daily volatility)"`
	DateAlignment   string    `json:"date_alignment,omitempty" jsonschema:"Date alignment across experiments: overlap (default, common trading dates rebased to 0%) or union (zero-fill missing dates)"`
	BenchmarkSymbol string    `json:"benchmark_symbol,omitempty" jsonschema:"Benchmark ticker for Beta/Alpha/Stress-Day metrics (default SPY; computed offline from local market data cache)"`
	Capital         float64   `json:"capital,omitempty" jsonschema:"Initial virtual portfolio capital in total USD (defaults to first experiment initial equity or 100000)"`
}

type comparePortfoliosInput struct {
	IDs             []int64 `json:"ids" jsonschema:"2 to 10 saved portfolio IDs to compare"`
	DateAlignment   string  `json:"date_alignment,omitempty" jsonschema:"Date alignment across portfolios: overlap (default, common trading dates rebased to 0%) or union"`
	BenchmarkSymbol string  `json:"benchmark_symbol,omitempty" jsonschema:"Benchmark ticker for Beta/Alpha comparison (default SPY)"`
	IncludeSeries   bool    `json:"include_series,omitempty" jsonschema:"Include aligned daily cumulative return and drawdown time-series (default false to save context)"`
}

var (
	allocationModeEnums = []any{app.AllocationModeMarginNormalized, app.AllocationModeLotMultipliers, app.AllocationModeAccountEquity}
	dateAlignmentEnums  = []any{app.DateAlignmentOverlap, app.DateAlignmentUnion}
	weightingModeEnums  = []any{app.WeightingModeManual, app.WeightingModeEqual, app.WeightingModeInverseVol}
)

func registerPortfolioTools(s *mcp.Server, svc *app.Service, opts Options) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "portfolio_list",
		Description: "List saved immutable strategy portfolios (lightweight scalar summaries including return, MaxDD, RoMaD, Sharpe, Beta/Alpha, allocation_mode, and constituent weights; omits daily equity curves) with SQL-backed sorting.",
		InputSchema: schemaWithEnums[listPortfoliosInput](map[string][]any{
			"sort_by":  {"created_at", "sharpe_ratio", "total_return_pct", "annualized_return_pct", "max_drawdown_pct", "calmar_ratio", "romad", "alpha_pct", "beta"},
			"sort_dir": {"desc", "asc"},
		}),
		Annotations: readOnlyAnn("List Portfolios", false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in listPortfoliosInput) (*mcp.CallToolResult, listPortfoliosOutput, error) {
		items, err := svc.QueryPortfolios(store.PortfolioListQuery{Limit: in.Limit, SortBy: in.SortBy, SortDir: in.SortDir})
		if err != nil {
			return nil, listPortfoliosOutput{}, wrapToolError("portfolio_list", err)
		}
		return nil, listPortfoliosOutput{Items: items, Count: len(items)}, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "portfolio_get",
		Description: "Get a saved portfolio's full summary (return, CAGR, annualized volatility, MaxDD, Sharpe, Sortino, Calmar, CVaR 95% in USD, Beta, Downside Beta, Alpha, Stress-Day stats), constituent return/risk contributions, correlation matrix, and monthly returns. Set include_curve=true to include daily equity points (default false).",
		Annotations: readOnlyAnn("Get Portfolio", false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in portfolioGetInput) (*mcp.CallToolResult, app.PortfolioDetail, error) {
		detail, err := svc.GetPortfolio(in.ID, in.BenchmarkSymbol)
		if err != nil {
			return nil, app.PortfolioDetail{}, wrapToolError("portfolio_get", err)
		}
		if !in.IncludeCurve {
			detail.EquityCurve = nil
		}
		return nil, detail, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "portfolio_compare",
		Description: "Compare 2 to 10 saved portfolios side-by-side over their common overlap (default) or union trading dates, rebasing all curves to 0% at window start. Returns per-portfolio risk metrics, Beta/Alpha vs benchmark, an N×N daily return correlation matrix, and optional aligned time-series (include_series defaults to false).",
		InputSchema: schemaWithEnums[comparePortfoliosInput](map[string][]any{
			"date_alignment": dateAlignmentEnums,
		}),
		Annotations: readOnlyAnn("Compare Portfolios", false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in comparePortfoliosInput) (*mcp.CallToolResult, app.PortfolioComparison, error) {
		inc := in.IncludeSeries
		res, err := svc.ComparePortfolios(app.ComparePortfoliosInput{
			IDs:             in.IDs,
			DateAlignment:   in.DateAlignment,
			BenchmarkSymbol: in.BenchmarkSymbol,
			IncludeSeries:   &inc,
		})
		if err != nil {
			return nil, app.PortfolioComparison{}, wrapToolError("portfolio_compare", err)
		}
		return nil, res, nil
	})

	if opts.ReadOnly {
		return
	}

	mcp.AddTool(s, &mcp.Tool{
		Name:        "portfolio_create",
		Description: "Create and persist an immutable saved strategy portfolio from 2 to 10 completed backtest experiments. Computes aligned blended equity curve (overlap default or union), manual/equal/inverse_vol weights, constituent return & variance risk contributions, correlation matrix, monthly returns, and offline benchmark Beta/Downside Beta/Alpha/Stress-Day metrics.",
		InputSchema: schemaWithEnums[createPortfolioInput](map[string][]any{
			"date_alignment":  dateAlignmentEnums,
			"weighting_mode":  weightingModeEnums,
			"allocation_mode": allocationModeEnums,
		}),
		Annotations: writeAnn("Create Portfolio", false, false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in createPortfolioInput) (*mcp.CallToolResult, app.PortfolioDetail, error) {
		detail, err := svc.CreatePortfolio(app.CreatePortfolioInput{
			Name:            in.Name,
			Notes:           in.Notes,
			ExperimentIDs:   in.ExperimentIDs,
			Weights:         in.Weights,
			WeightingMode:   in.WeightingMode,
			AllocationMode:  in.AllocationMode,
			LotMultipliers:  in.LotMultipliers,
			DateAlignment:   in.DateAlignment,
			BenchmarkSymbol: in.BenchmarkSymbol,
			Capital:         in.Capital,
		})
		if err != nil {
			return nil, app.PortfolioDetail{}, wrapToolError("portfolio_create", err)
		}
		// Omit daily equity curve in creation response to keep LLM context compact; call portfolio_get with include_curve=true if needed.
		detail.EquityCurve = nil
		return nil, detail, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "portfolio_delete",
		Description: "Delete a saved portfolio and its persisted daily equity curve.",
		Annotations: destructiveAnn("Delete Portfolio", false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in portfolioIDInput) (*mcp.CallToolResult, statusOutput, error) {
		if err := svc.DeletePortfolio(in.ID); err != nil {
			return nil, statusOutput{}, wrapToolError("portfolio_delete", err)
		}
		return nil, statusOutput{Status: "deleted", Resource: "portfolio", ID: in.ID}, nil
	})
}
