package marketdata

import "context"

// HistoricalSource abstracts an upstream historical market data vendor
// (e.g. Databento, Polygon/Massive, ThetaData, ORATS, or local CSV importer).
type HistoricalSource interface {
	Name() string
	FetchUnderlyingDay(ctx context.Context, symbol, date string) ([]UnderlyingBar, error)
	FetchOptionOIDay(ctx context.Context, symbol, date string) ([]OptionOI, error)
	FetchOptionDefinitionsDay(ctx context.Context, symbol, date string) (map[string][]string, error)
	FetchOptionQuotesForExpiration(ctx context.Context, symbol, date, expiration string, rawSymbols []string) ([]OptionQuote, error)
}

// SourceConfig carries credentials and optional endpoint overrides for constructing a HistoricalSource.
type SourceConfig struct {
	Provider string // e.g. "databento" (default when empty)
	APIKey   string
	BaseURL  string
}

// SourceFactory resolves a HistoricalSource from SourceConfig.
type SourceFactory func(cfg SourceConfig) (HistoricalSource, error)
