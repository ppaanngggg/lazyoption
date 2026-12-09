package databento

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/parquet-go/parquet-go"
)

// UnderlyingBarRow represents a 1-minute equity/ETF OHLCV bar stored in Parquet.
type UnderlyingBarRow struct {
	Symbol string  `parquet:"symbol"`
	TsNs   int64   `parquet:"ts_ns"`
	Open   float64 `parquet:"open"`
	High   float64 `parquet:"high"`
	Low    float64 `parquet:"low"`
	Close  float64 `parquet:"close"`
	Volume int64   `parquet:"volume"`
}

// OptionQuoteRow represents a 1-minute OPRA CBBO snapshot row stored in Parquet.
type OptionQuoteRow struct {
	Underlying string  `parquet:"underlying"`
	Expiration string  `parquet:"expiration"`
	TsNs       int64   `parquet:"ts_ns"`
	RawSymbol  string  `parquet:"raw_symbol"`
	OptionType string  `parquet:"option_type"`
	Strike     float64 `parquet:"strike"`
	Bid        float64 `parquet:"bid"`
	Ask        float64 `parquet:"ask"`
	Last       float64 `parquet:"last"`
	Volume     int64   `parquet:"volume"`
}

// OptionOIRow represents a daily Open Interest row for an option contract stored in Parquet.
type OptionOIRow struct {
	Underlying   string `parquet:"underlying"`
	RawSymbol    string `parquet:"raw_symbol"`
	TradeDate    string `parquet:"trade_date"`
	OpenInterest int64  `parquet:"open_interest"`
}

func writeParquetFile[T any](path string, rows []T) error {
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("create parquet dir: %w", err)
		}
	}

	tmpPath := path + ".tmp"
	f, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return fmt.Errorf("create temp parquet %s: %w", tmpPath, err)
	}

	cleanup := func() {
		_ = f.Close()
		_ = os.Remove(tmpPath)
	}

	pw := parquet.NewGenericWriter[T](f)
	if len(rows) > 0 {
		if _, err := pw.Write(rows); err != nil {
			cleanup()
			return fmt.Errorf("write parquet rows %s: %w", path, err)
		}
	}
	if err := pw.Close(); err != nil {
		cleanup()
		return fmt.Errorf("close parquet writer %s: %w", path, err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("close temp file %s: %w", tmpPath, err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("rename parquet %s: %w", path, err)
	}
	return nil
}

func readParquetFile[T any](path string) ([]T, error) {
	rows, err := parquet.ReadFile[T](path)
	if err != nil {
		return nil, fmt.Errorf("read parquet %s: %w", path, err)
	}
	return rows, nil
}

func nyLocation() *time.Location {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		return time.FixedZone("EST", -5*3600)
	}
	return loc
}
