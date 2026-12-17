package domain

import "strings"

// InstrumentMeta describes static contract and settlement properties of a known underlying instrument.
type InstrumentMeta struct {
	Symbol          string
	IsIndex         bool
	CashSettled     bool
	European        bool
	SettlementStyle string  // "PM" or "AM"
	StrikeStep      float64 // 1.0 for XSP, 5.0 for SPX/SPXW
}

var knownInstruments = map[string]InstrumentMeta{
	"XSP": {
		Symbol:          "XSP",
		IsIndex:         true,
		CashSettled:     true,
		European:        true,
		SettlementStyle: "PM",
		StrikeStep:      1.0,
	},
	"SPX": {
		Symbol:          "SPX",
		IsIndex:         true,
		CashSettled:     true,
		European:        true,
		SettlementStyle: "AM",
		StrikeStep:      5.0,
	},
	"SPXW": {
		Symbol:          "SPXW",
		IsIndex:         true,
		CashSettled:     true,
		European:        true,
		SettlementStyle: "PM",
		StrikeStep:      5.0,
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
