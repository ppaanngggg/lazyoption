package app

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"lazyoption/internal/domain"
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
		RootDir:     inv.RootDir,
		Symbols:     []marketdata.SymbolInventory{},
		IndexCloses: []marketdata.IndexCloseInventory{},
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
	for _, ic := range inv.IndexCloses {
		for _, target := range ic.AppliesTo {
			if strings.EqualFold(target, sym) {
				filtered.IndexCloses = append(filtered.IndexCloses, ic)
				break
			}
		}
	}
	return filtered, nil
}

// SyncIndexClosesInput configures a free official index daily close sync (e.g. SP500 for XSP/SPXW).
type SyncIndexClosesInput struct {
	Series   string `json:"series,omitempty"`
	FromDate string `json:"from_date,omitempty"`
	ToDate   string `json:"to_date,omitempty"`
}

// SyncIndexClosesResult summarizes an official index daily close sync operation.
type SyncIndexClosesResult struct {
	Series       string                         `json:"series"`
	FetchedRows  int                            `json:"fetched_rows"`
	TotalDays    int                            `json:"total_days"`
	MinDate      string                         `json:"min_date,omitempty"`
	MaxDate      string                         `json:"max_date,omitempty"`
	BytesWritten int64                          `json:"bytes_written"`
	Sources      []string                       `json:"sources"`
	Inventory    marketdata.IndexCloseInventory `json:"inventory"`
}

// SyncIndexCloses fetches official daily closing prices for a canonical index series (default "SP500"),
// merges them into data/market/indices/daily-close/<SERIES>.parquet (preferring authoritative FRED over Yahoo),
// and publishes a TopicMarketData SSE event.
func (s *Service) SyncIndexCloses(ctx context.Context, req SyncIndexClosesInput) (SyncIndexClosesResult, error) {
	series := marketdata.NormalizeSymbol(req.Series)
	if series == "" {
		series = "SP500"
	}
	supported := false
	for _, known := range domain.KnownIndexCloseSeries() {
		if known == series {
			supported = true
			break
		}
	}
	if !supported {
		return SyncIndexClosesResult{}, invalidInput(fmt.Sprintf("unsupported index close series %q (supported: %s)", req.Series, strings.Join(domain.KnownIndexCloseSeries(), ", ")))
	}

	fromDate := strings.TrimSpace(req.FromDate)
	toDate := strings.TrimSpace(req.ToDate)
	if fromDate != "" {
		if _, err := time.Parse("2006-01-02", fromDate); err != nil {
			return SyncIndexClosesResult{}, invalidInput("invalid from_date (expected YYYY-MM-DD)")
		}
	}
	if toDate != "" {
		if _, err := time.Parse("2006-01-02", toDate); err != nil {
			return SyncIndexClosesResult{}, invalidInput("invalid to_date (expected YYYY-MM-DD)")
		}
	}
	if fromDate != "" && toDate != "" && toDate < fromDate {
		return SyncIndexClosesResult{}, invalidInput("to_date must be >= from_date")
	}
	if s.indexCloseFetcher == nil {
		return SyncIndexClosesResult{}, invalidInput("official index close fetcher is not configured")
	}

	fetched, err := s.indexCloseFetcher.FetchIndexDailyCloses(ctx, series, fromDate, toDate)
	if err != nil {
		return SyncIndexClosesResult{}, fmt.Errorf("%w: sync %s daily closes: %v", ErrUpstream, series, err)
	}

	cache, err := s.openCacheStore()
	if err != nil {
		return SyncIndexClosesResult{}, err
	}
	existing, err := cache.ReadIndexDailyCloses(series)
	if err != nil {
		return SyncIndexClosesResult{}, err
	}
	merged := marketdata.MergeIndexDailyCloses(existing, fetched)
	written, err := cache.WriteIndexDailyCloses(series, merged)
	if err != nil {
		return SyncIndexClosesResult{}, err
	}

	srcSet := make(map[string]struct{})
	for _, r := range merged {
		if r.Source != "" {
			srcSet[r.Source] = struct{}{}
		}
	}
	sources := make([]string, 0, len(srcSet))
	for src := range srcSet {
		sources = append(sources, src)
	}
	sort.Strings(sources)

	res := SyncIndexClosesResult{
		Series:       series,
		FetchedRows:  len(fetched),
		TotalDays:    len(merged),
		BytesWritten: written,
		Sources:      sources,
	}
	if len(merged) > 0 {
		res.MinDate = merged[0].Date
		res.MaxDate = merged[len(merged)-1].Date
	}
	if inv, iErr := cache.Inventory(); iErr == nil {
		for _, ic := range inv.IndexCloses {
			if ic.Series == series {
				res.Inventory = ic
				break
			}
		}
	}

	s.publish(TopicMarketData, "index_closes_synced", 0, fmt.Sprintf("Synced %s official closes (%d trading days, %s..%s)", series, res.TotalDays, res.MinDate, res.MaxDate))
	return res, nil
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
