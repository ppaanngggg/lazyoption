package domain

import (
	"sort"
	"strings"
)

// InstrumentMeta describes static contract and settlement properties of a known underlying instrument.
type InstrumentMeta struct {
	Symbol                string
	IsIndex               bool
	CashSettled           bool
	European              bool
	SettlementStyle       string  // "PM" or "AM"
	StrikeStep            float64 // 1.0 for XSP, 5.0 for SPX/SPXW
	SettlementCloseSeries string  // Canonical daily close series ID (e.g. "SP500"), empty if none or AM-settled
	SettlementCloseScale  float64 // Multiplier applied to series close (0.1 for XSP, 1.0 for SPXW)
	OptionUnderlying      string  // Underlying symbol for broker/market-data option queries (e.g. "SPX" for SPXW; empty defaults to Symbol)
	OptionRoot            string  // Specific OCC root symbol filter when OptionUnderlying hosts multiple roots (e.g. "SPXW", "SPX")
}

var knownInstruments = map[string]InstrumentMeta{
	"XSP": {
		Symbol:                "XSP",
		IsIndex:               true,
		CashSettled:           true,
		European:              true,
		SettlementStyle:       "PM",
		StrikeStep:            1.0,
		SettlementCloseSeries: "SP500",
		SettlementCloseScale:  0.1,
	},
	"SPX": {
		Symbol:           "SPX",
		IsIndex:          true,
		CashSettled:      true,
		European:         true,
		SettlementStyle:  "AM",
		StrikeStep:       5.0,
		OptionUnderlying: "SPX",
		OptionRoot:       "SPX",
	},
	"SPXW": {
		Symbol:                "SPXW",
		IsIndex:               true,
		CashSettled:           true,
		European:              true,
		SettlementStyle:       "PM",
		StrikeStep:            5.0,
		SettlementCloseSeries: "SP500",
		SettlementCloseScale:  1.0,
		OptionUnderlying:      "SPX",
		OptionRoot:            "SPXW",
	},
}

// LookupInstrument returns static metadata for known instruments (case-insensitive, trimmed).
func LookupInstrument(symbol string) (InstrumentMeta, bool) {
	norm := strings.ToUpper(strings.TrimSpace(symbol))
	meta, ok := knownInstruments[norm]
	return meta, ok
}

// IsIndexSymbol reports whether symbol is a known index underlying (e.g. XSP, SPX, SPXW).
func IsIndexSymbol(symbol string) bool {
	meta, ok := LookupInstrument(symbol)
	return ok && meta.IsIndex
}

// IsCashSettledIndex reports whether symbol is a known cash-settled index underlying.
func IsCashSettledIndex(symbol string) bool {
	meta, ok := LookupInstrument(symbol)
	return ok && meta.IsIndex && meta.CashSettled
}

// OptionQueryTarget returns the underlying symbol and optional OCC root_symbol filter
// for option endpoints. Underlying-grouped contract endpoints (e.g. Alpaca Trading
// /v2/options/contracts) pass both (underlying_symbols=SPX&root_symbol=SPXW), while
// OCC-root-partitioned snapshot endpoints (e.g. Alpaca Market Data
// /v1beta1/options/snapshots/SPXW) use rootFilter directly as the path symbol when non-empty.
// For example, "SPXW" -> ("SPX", "SPXW"), "SPX" -> ("SPX", "SPX"), "XSP" -> ("XSP", "").
func OptionQueryTarget(symbol string) (underlying, rootFilter string) {
	norm := strings.ToUpper(strings.TrimSpace(symbol))
	if norm == "" {
		return "", ""
	}
	meta, ok := knownInstruments[norm]
	if !ok {
		return norm, ""
	}
	underlying = strings.ToUpper(strings.TrimSpace(meta.OptionUnderlying))
	if underlying == "" {
		underlying = meta.Symbol
	}
	return underlying, strings.ToUpper(strings.TrimSpace(meta.OptionRoot))
}

// SettlementCloseMapping returns the canonical official daily close series ID and scale factor
// for a PM-settled index symbol (e.g. XSP -> ("SP500", 0.1), SPXW -> ("SP500", 1.0)).
// Returns ("", 0, false) for equities/ETFs and AM-settled indices (e.g. SPX).
func SettlementCloseMapping(symbol string) (series string, scale float64, ok bool) {
	meta, found := LookupInstrument(symbol)
	if !found || !meta.IsIndex || meta.SettlementStyle != "PM" || meta.SettlementCloseSeries == "" || meta.SettlementCloseScale <= 0 {
		return "", 0, false
	}
	return meta.SettlementCloseSeries, meta.SettlementCloseScale, true
}

// KnownIndexCloseSeries returns all canonical official index daily close series IDs in deterministic order.
func KnownIndexCloseSeries() []string {
	return []string{"SP500"}
}

// PMIndexSymbolsForSeries returns all PM-settled index symbols calibrated from series in sorted order.
func PMIndexSymbolsForSeries(series string) []string {
	norm := strings.ToUpper(strings.TrimSpace(series))
	if norm == "" {
		return []string{}
	}
	var out []string
	for _, meta := range knownInstruments {
		if meta.IsIndex && meta.SettlementStyle == "PM" && meta.SettlementCloseSeries == norm && meta.SettlementCloseScale > 0 {
			out = append(out, meta.Symbol)
		}
	}
	sort.Strings(out)
	return out
}
