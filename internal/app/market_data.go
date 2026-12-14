package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"lazyoption/internal/marketdata"
	"lazyoption/internal/store"
)

// DownloadMarketDataInput configures a synchronous market data download request.
type DownloadMarketDataInput struct {
	Provider string   `json:"provider,omitempty"`
	APIKey   string   `json:"api_key"`
	Symbols  []string `json:"symbols"`
	FromDate string   `json:"from_date"`
	ToDate   string   `json:"to_date"`
	MinDTE   int      `json:"min_dte,omitempty"`
	MaxDTE   *int     `json:"max_dte,omitempty"`
	Force    bool     `json:"force"`
}

// DownloadSummary reports what was downloaded vs. reused from the local cache.
type DownloadSummary struct {
	DownloadedFiles int     `json:"DownloadedFiles"`
	SkippedFiles    int     `json:"SkippedFiles"`
	BytesWritten    int64   `json:"BytesWritten"`
	CostUSD         float64 `json:"CostUSD"`
}

// DownloadMarketDataResult summarizes a market data download and the updated cache status.
type DownloadMarketDataResult struct {
	Summary DownloadSummary  `json:"summary"`
	Status  marketdata.Stats `json:"status"`
}

// GetMarketDataStatus returns summary statistics for the local historical market data cache.
func (s *Service) GetMarketDataStatus() (marketdata.Stats, error) {
	cache, err := s.openCacheStore()
	if err != nil {
		return marketdata.Stats{}, err
	}
	return cache.Stats()
}

// DownloadMarketData downloads historical market data synchronously via MarketDataManager.
func (s *Service) DownloadMarketData(ctx context.Context, req DownloadMarketDataInput) (DownloadMarketDataResult, error) {
	maxDTE := -1
	if req.MaxDTE != nil {
		maxDTE = *req.MaxDTE
	}
	job, err := s.mdManager.EnsureRangeBlocking(ctx, CreateMarketDataJobInput{
		Provider:    req.Provider,
		APIKey:      req.APIKey,
		Symbols:     req.Symbols,
		FromDate:    req.FromDate,
		ToDate:      req.ToDate,
		MinDTE:      req.MinDTE,
		MaxDTE:      maxDTE,
		Force:       req.Force,
		Concurrency: 8,
		Source:      "manual",
	})
	if err != nil {
		return DownloadMarketDataResult{}, invalidInput(err.Error())
	}
	stats, err := s.GetMarketDataStatus()
	if err != nil {
		return DownloadMarketDataResult{}, err
	}
	return DownloadMarketDataResult{
		Summary: DownloadSummary{
			DownloadedFiles: job.CompletedUnits,
			SkippedFiles:    job.SkippedUnits,
			BytesWritten:    job.BytesWritten,
			CostUSD:         job.CostUSD,
		},
		Status: stats,
	}, nil
}

// GetMarketDataInventory returns a detailed gap-aware inventory of cached partitions,
// optionally filtered to a single underlying symbol.
func (s *Service) GetMarketDataInventory(symbolFilter ...string) (marketdata.Inventory, error) {
	cache, err := s.openCacheStore()
	if err != nil {
		return marketdata.Inventory{}, err
	}
	inv, err := cache.Inventory()
	if err != nil {
		return marketdata.Inventory{}, err
	}
	var sym string
	if len(symbolFilter) > 0 {
		sym = strings.ToUpper(strings.TrimSpace(symbolFilter[0]))
	}
	if sym == "" {
		return inv, nil
	}
	filtered := marketdata.Inventory{
		RootDir: inv.RootDir,
		Symbols: []marketdata.SymbolInventory{},
	}
	for _, si := range inv.Symbols {
		if strings.EqualFold(si.Symbol, sym) {
			filtered.Symbols = append(filtered.Symbols, si)
			filtered.TotalSymbols++
			filtered.TotalCompleteDays += si.CompleteDays
			filtered.TotalOptionFiles += si.OptionExpFiles
			filtered.TotalBytes += si.TotalBytes
		}
	}
	return filtered, nil
}

// ListMarketDataJobs returns persisted market data download jobs ordered newest first.
func (s *Service) ListMarketDataJobs(limit int) ([]store.MarketDataJobRecord, error) {
	return s.store.ListMarketDataJobs(limit)
}

// CreateMarketDataJob enqueues an asynchronous concurrent market data download job.
func (s *Service) CreateMarketDataJob(req CreateMarketDataJobInput) (store.MarketDataJobRecord, error) {
	return s.mdManager.StartJob(req)
}

// CancelMarketDataJob cancels an active or queued market data download job.
func (s *Service) CancelMarketDataJob(id int64) (store.MarketDataJobRecord, error) {
	return s.mdManager.CancelJob(id)
}

// DeleteMarketDataPartitions deletes cached partitions matching symbol (optional) and [from_date, to_date] (optional),
// refusing deletion if an active download job or running experiment overlaps.
func (s *Service) DeleteMarketDataPartitions(req DeleteMarketDataInput) (marketdata.DeleteResult, error) {
	sym := strings.ToUpper(strings.TrimSpace(req.Symbol))
	fromDate := strings.TrimSpace(req.FromDate)
	toDate := strings.TrimSpace(req.ToDate)
	if fromDate != "" {
		if _, err := time.Parse("2006-01-02", fromDate); err != nil {
			return marketdata.DeleteResult{}, invalidInput("invalid from_date (expected YYYY-MM-DD)")
		}
	}
	if toDate != "" {
		if _, err := time.Parse("2006-01-02", toDate); err != nil {
			return marketdata.DeleteResult{}, invalidInput("invalid to_date (expected YYYY-MM-DD)")
		}
	}
	if fromDate != "" && toDate != "" && toDate < fromDate {
		return marketdata.DeleteResult{}, invalidInput("to_date must be >= from_date")
	}

	if err := s.mdManager.CheckDeleteSafe(sym, fromDate, toDate); err != nil {
		return marketdata.DeleteResult{}, err
	}

	cache, err := s.openCacheStore()
	if err != nil {
		return marketdata.DeleteResult{}, err
	}
	res, err := cache.DeletePartitions(sym, fromDate, toDate)
	if err != nil {
		return marketdata.DeleteResult{}, err
	}
	label := sym
	if label == "" {
		label = "all symbols"
	}
	s.publish(TopicMarketData, "partitions_deleted", 0, fmt.Sprintf("Deleted %d cached file(s) for %s", res.FilesDeleted, label))
	return res, nil
}

// ClearMarketData removes all cached historical market data (guarded against active jobs).
func (s *Service) ClearMarketData() error {
	if err := s.mdManager.CheckDeleteSafe("", "", ""); err != nil {
		return err
	}
	cache, err := s.openCacheStore()
	if err != nil {
		return err
	}
	if err := cache.Clear(); err != nil {
		return err
	}
	s.publish(TopicMarketData, "cleared", 0, "Cleared local market data")
	return nil
}
