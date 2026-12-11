package app

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"lazyoption/internal/broker/databento"
)

// DownloadMarketDataInput describes parameters for downloading historical market data from Databento.
type DownloadMarketDataInput struct {
	APIKey   string   `json:"api_key,omitempty"`
	Symbols  []string `json:"symbols"`
	FromDate string   `json:"from_date"`
	ToDate   string   `json:"to_date"`
	Force    bool     `json:"force,omitempty"`
}

// DownloadMarketDataResult pairs the download summary with updated lake stats.
type DownloadMarketDataResult struct {
	Summary databento.DownloadSummary `json:"summary"`
	Status  databento.LakeStats       `json:"status"`
}

// GetMarketDataStatus returns stats for the local offline Parquet market data lake.
func (s *Service) GetMarketDataStatus() (databento.LakeStats, error) {
	lake, err := databento.OpenLake(s.marketLakeDir())
	if err != nil {
		return databento.LakeStats{}, err
	}
	return lake.Stats()
}

// DownloadMarketData downloads historical Databento data into the local lake.
func (s *Service) DownloadMarketData(ctx context.Context, req DownloadMarketDataInput) (DownloadMarketDataResult, error) {
	if len(req.Symbols) == 0 {
		return DownloadMarketDataResult{}, invalidInput("symbols is required")
	}
	loc := nyLocation()
	fromDate, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(req.FromDate), loc)
	if err != nil {
		return DownloadMarketDataResult{}, invalidInput("invalid from_date (expected YYYY-MM-DD)")
	}
	toDate, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(req.ToDate), loc)
	if err != nil {
		return DownloadMarketDataResult{}, invalidInput("invalid to_date (expected YYYY-MM-DD)")
	}
	toEnd := time.Date(toDate.Year(), toDate.Month(), toDate.Day(), 23, 59, 59, 0, loc)

	lake, err := databento.OpenLake(s.marketLakeDir())
	if err != nil {
		return DownloadMarketDataResult{}, err
	}

	apiKey := s.settings.Get().ResolveDatabentoAPIKey(req.APIKey)
	dl := databento.NewDownloader(databento.DownloadConfig{
		APIKey:  apiKey,
		BaseURL: s.databentoBaseURL,
		Force:   req.Force,
	})
	summary, err := dl.EnsureRange(ctx, lake, req.Symbols, fromDate, toEnd)
	if err != nil {
		return DownloadMarketDataResult{}, invalidInput(err.Error())
	}
	stats, err := lake.Stats()
	if err != nil {
		return DownloadMarketDataResult{}, err
	}
	s.publish(TopicMarketData, "downloaded", 0, fmt.Sprintf("Downloaded market data (%d files)", summary.DownloadedFiles))
	return DownloadMarketDataResult{
		Summary: summary,
		Status:  stats,
	}, nil
}

// ClearMarketData removes the entire local offline market data lake directory.
func (s *Service) ClearMarketData() error {
	if err := os.RemoveAll(s.marketLakeDir()); err != nil {
		return err
	}
	s.publish(TopicMarketData, "cleared", 0, "Cleared local market data")
	return nil
}
