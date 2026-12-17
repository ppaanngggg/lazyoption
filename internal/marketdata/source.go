package marketdata

import (
	"context"
	"errors"
)

// ErrUnderlyingUnavailable indicates that upstream underlying bars are not fetched
// for the requested symbol/date (e.g. index symbols whose bars are synthesized from OPRA quotes).
var ErrUnderlyingUnavailable = errors.New("underlying data unavailable for requested range")

// HistoricalSource abstracts an upstream historical market data vendor
// (e.g. Databento, Polygon/Massive, ThetaData, ORATS, or local CSV importer).
type HistoricalSource interface {
	Name() string
	FetchUnderlyingDay(ctx context.Context, symbol, date string) ([]UnderlyingBar, error)
	FetchOptionDefinitionsDay(ctx context.Context, symbol, date string) ([]OptionDefinition, error)
	FetchOptionQuotesForExpiration(ctx context.Context, symbol, date, expiration string, rawSymbols []string) ([]OptionQuote, error)
}

// CostEstimator is an optional interface implemented by usage-billed HistoricalSources
// (such as Databento via metadata.get_cost) to report exact USD cost per upstream query.
type CostEstimator interface {
	EstimateUnderlyingDayCost(ctx context.Context, symbol, date string) (float64, error)
	EstimateOptionDefinitionsDayCost(ctx context.Context, symbol, date string) (float64, error)
	EstimateOptionQuotesCost(ctx context.Context, symbol, date string, rawSymbols []string) (float64, error)
}

// SourceConfig carries credentials and optional endpoint overrides for constructing a HistoricalSource.
type SourceConfig struct {
	Provider string // e.g. "databento" (default when empty)
	APIKey   string
	BaseURL  string
}

// SourceFactory resolves a HistoricalSource from SourceConfig.
type SourceFactory func(cfg SourceConfig) (HistoricalSource, error)

// IndexCloseFetcher retrieves official daily closing prices for a canonical index series (e.g. "SP500").
type IndexCloseFetcher interface {
	FetchIndexDailyCloses(ctx context.Context, series, fromDate, toDate string) ([]IndexDailyClose, error)
}
