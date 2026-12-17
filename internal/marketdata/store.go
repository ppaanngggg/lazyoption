package marketdata

import "time"

// CacheStore abstracts historical market data persistence (e.g. local Zstd Parquet, DuckDB, S3).
// Implementations MUST write partitions atomically so readers never observe partial files.
type CacheStore interface {
	Name() string

	// Atomic partition writes returning written byte count.
	WriteUnderlyingBars(symbol, date string, rows []UnderlyingBar) (int64, error)
	WriteOptionDefinitions(symbol, date string, defs []OptionDefinition) (int64, error)
	WriteOptionExpirationQuotes(symbol, date, expiration string, rows []OptionQuote) (int64, error)

	// Fast partition existence checks for resumable downloads.
	HasUnderlying(symbol, date string) bool
	HasOptionDefinitions(symbol, date string) bool
	HasOptionExpiration(symbol, date, expiration string) bool

	// Partition reads (return nil, nil when missing).
	ReadUnderlyingBars(symbol, date string) ([]UnderlyingBar, error)
	ReadOptionDefinitions(symbol, date string) ([]OptionDefinition, error)
	ReadOptionExpirationQuotes(symbol, date, expiration string) ([]OptionQuote, error)
	ListOptionExpirations(symbol, date string) ([]string, error)

	// Official index daily closing prices (e.g. series="SP500").
	WriteIndexDailyCloses(series string, rows []IndexDailyClose) (int64, error)
	ReadIndexDailyCloses(series string) ([]IndexDailyClose, error)

	// Discovery, inventory, and cleanup.
	ListSymbols() ([]string, error)
	ListTimestamps(from, to time.Time) ([]time.Time, error)
	Stats() (Stats, error)
	Inventory() (Inventory, error)
	DeletePartitions(symbol, fromDate, toDate string) (DeleteResult, error)
	Clear() error
	CleanStaleTempFiles() (int, error)
}
