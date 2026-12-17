package marketdata

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// UnderlyingBar represents a canonical 1-minute equity/ETF OHLCV bar.
// Symbol is encoded by the partition directory path.
type UnderlyingBar struct {
	TsNs   int64   `parquet:"ts_ns" json:"ts_ns"`
	Open   float64 `parquet:"open" json:"open"`
	High   float64 `parquet:"high" json:"high"`
	Low    float64 `parquet:"low" json:"low"`
	Close  float64 `parquet:"close" json:"close"`
	Volume int64   `parquet:"volume" json:"volume"`
}

// OptionQuote represents a canonical 1-minute OPRA option CBBO snapshot.
// Underlying and Expiration are encoded by the partition directory path.
type OptionQuote struct {
	TsRecvNs   int64   `parquet:"ts_recv_ns" json:"ts_recv_ns"`
	TsEventNs  int64   `parquet:"ts_event_ns" json:"ts_event_ns"`
	RawSymbol  string  `parquet:"raw_symbol" json:"raw_symbol"`
	OptionType string  `parquet:"option_type" json:"option_type"`
	Strike     float64 `parquet:"strike" json:"strike"`
	Bid        float64 `parquet:"bid" json:"bid"`
	Ask        float64 `parquet:"ask" json:"ask"`
	BidSize    uint32  `parquet:"bid_size" json:"bid_size"`
	AskSize    uint32  `parquet:"ask_size" json:"ask_size"`
	Last       float64 `parquet:"last" json:"last"`
	LastSize   uint32  `parquet:"last_size" json:"last_size"`
	Side       string  `parquet:"side" json:"side"`
	Flags      uint8   `parquet:"flags" json:"flags"`
}

// OptionDefinition represents a cached active OCC option contract definition for a trading date.
// Underlying is encoded by the partition directory path.
type OptionDefinition struct {
	RawSymbol          string  `parquet:"raw_symbol" json:"raw_symbol"`
	InstrumentID       uint32  `parquet:"instrument_id" json:"instrument_id"`
	Expiration         string  `parquet:"expiration" json:"expiration"`
	OptionType         string  `parquet:"option_type" json:"option_type"`
	Strike             float64 `parquet:"strike" json:"strike"`
	ContractMultiplier float64 `parquet:"contract_multiplier" json:"contract_multiplier"`
	MinPriceIncrement  float64 `parquet:"min_price_increment" json:"min_price_increment"`
}

// GroupDefinitionsByExpiration groups option definitions into sorted OCC raw symbol slices keyed by expiration date.
func GroupDefinitionsByExpiration(defs []OptionDefinition) map[string][]string {
	out := make(map[string][]string)
	for _, d := range defs {
		if d.Expiration == "" || d.RawSymbol == "" {
			continue
		}
		out[d.Expiration] = append(out[d.Expiration], d.RawSymbol)
	}
	for exp := range out {
		sort.Strings(out[exp])
	}
	return out
}

// Stats summarizes high-level cache presence and file counts.
type Stats struct {
	Exists           bool     `json:"exists"`
	RootDir          string   `json:"root_dir"`
	Symbols          []string `json:"symbols"`
	MinDate          string   `json:"min_date"`
	MaxDate          string   `json:"max_date"`
	UnderlyingFiles  int      `json:"underlying_files"`
	OptionQuoteFiles int      `json:"option_quote_files"`
	TotalBytes       int64    `json:"total_bytes"`
}

// DateRange represents a contiguous block of cached weekdays.
type DateRange struct {
	FromDate string `json:"from_date"`
	ToDate   string `json:"to_date"`
	Days     int    `json:"days"`
}

// DTEBucket summarizes cached option expiration coverage within a standard DTE tier.
type DTEBucket struct {
	Key      string `json:"key"`       // "0dte", "1_7dte", "8_45dte", "46p_dte"
	Label    string `json:"label"`     // "0DTE", "1–7D", "8–45D", "46D+"
	MinDTE   int    `json:"min_dte"`   // Inclusive lower bound
	MaxDTE   int    `json:"max_dte"`   // Inclusive upper bound (-1 for unbounded)
	Days     int    `json:"days"`      // Distinct trading dates having >=1 cached expiration in this tier
	ExpFiles int    `json:"exp_files"` // Total cached expiration Parquet files in this tier
}

// StandardDTEBucketTemplates returns the canonical DTE coverage buckets in display order.
func StandardDTEBucketTemplates() []DTEBucket {
	return []DTEBucket{
		{Key: "0dte", Label: "0DTE", MinDTE: 0, MaxDTE: 0},
		{Key: "1_7dte", Label: "1–7D", MinDTE: 1, MaxDTE: 7},
		{Key: "8_45dte", Label: "8–45D", MinDTE: 8, MaxDTE: 45},
		{Key: "46p_dte", Label: "46D+", MinDTE: 46, MaxDTE: -1},
	}
}

// DTEBucketIndex maps a non-negative calendar DTE to its index in StandardDTEBucketTemplates.
func DTEBucketIndex(dte int) int {
	switch {
	case dte <= 0:
		return 0
	case dte <= 7:
		return 1
	case dte <= 45:
		return 2
	default:
		return 3
	}
}

// CalendarDTE computes the calendar day difference (expiration - tradeDate) for YYYY-MM-DD strings.
func CalendarDTE(tradeDate, expiration string) (int, bool) {
	t0, err := time.Parse("2006-01-02", tradeDate)
	if err != nil {
		return 0, false
	}
	te, err := time.Parse("2006-01-02", expiration)
	if err != nil {
		return 0, false
	}
	dte := int(te.Sub(t0).Hours() / 24)
	if dte < 0 {
		return 0, false
	}
	return dte, true
}

// MonthInventory summarizes cached data for one (symbol, YYYY-MM) month.
type MonthInventory struct {
	Month           string      `json:"month"`
	MinDate         string      `json:"min_date"`
	MaxDate         string      `json:"max_date"`
	TotalDays       int         `json:"total_days"`
	CompleteDays    int         `json:"complete_days"`
	ZeroDTEDays     int         `json:"zero_dte_days"`
	UnderlyingFiles int         `json:"underlying_files"`
	OptionExpFiles  int         `json:"option_exp_files"`
	MinDTE          *int        `json:"min_dte,omitempty"`
	MaxDTE          *int        `json:"max_dte,omitempty"`
	DTEBuckets      []DTEBucket `json:"dte_buckets"`
	Bytes           int64       `json:"bytes"`
}

// SymbolInventory summarizes all cached partitions for a single underlying symbol.
type SymbolInventory struct {
	Symbol          string           `json:"symbol"`
	TotalBytes      int64            `json:"total_bytes"`
	TotalDays       int              `json:"total_days"`
	CompleteDays    int              `json:"complete_days"`
	ZeroDTEDays     int              `json:"zero_dte_days"`
	UnderlyingFiles int              `json:"underlying_files"`
	OptionExpFiles  int              `json:"option_exp_files"`
	MinDTE          *int             `json:"min_dte,omitempty"`
	MaxDTE          *int             `json:"max_dte,omitempty"`
	DTEBuckets      []DTEBucket      `json:"dte_buckets"`
	CoverageRanges  []DateRange      `json:"coverage_ranges"`
	Months          []MonthInventory `json:"months"`
}

// IndexDailyClose represents a single official daily closing value for a reference index series
// (e.g. "SP500" from FRED or Yahoo Finance ^GSPC) stored in data/market/indices/daily-close/<SERIES>.parquet.
type IndexDailyClose struct {
	Date   string  `parquet:"date" json:"date"`
	Close  float64 `parquet:"close" json:"close"`
	Source string  `parquet:"source" json:"source"` // "fred" or "yahoo"
}

// IndexCloseInventory summarizes cached official daily closing prices for one index reference series.
type IndexCloseInventory struct {
	Series       string   `json:"series"`
	Label        string   `json:"label"`
	AppliesTo    []string `json:"applies_to"`
	Synced       bool     `json:"synced"`
	MinDate      string   `json:"min_date,omitempty"`
	MaxDate      string   `json:"max_date,omitempty"`
	TradingDays  int      `json:"trading_days"`
	Bytes        int64    `json:"bytes"`
	Sources      []string `json:"sources,omitempty"`
	UpdatedAt    string   `json:"updated_at,omitempty"`
	CoveredDays  int      `json:"covered_days"`
	MissingDays  int      `json:"missing_days"`
	MissingDates []string `json:"missing_dates,omitempty"`
}

// Inventory provides a detailed, gap-aware inventory across all cached symbols and months.
type Inventory struct {
	RootDir           string                `json:"root_dir"`
	TotalBytes        int64                 `json:"total_bytes"`
	TotalSymbols      int                   `json:"total_symbols"`
	TotalCompleteDays int                   `json:"total_complete_days"`
	TotalOptionFiles  int                   `json:"total_option_files"`
	Symbols           []SymbolInventory     `json:"symbols"`
	IndexCloses       []IndexCloseInventory `json:"index_closes"`
}

// DeleteResult summarizes targeted partition deletion.
type DeleteResult struct {
	FilesDeleted int   `json:"files_deleted"`
	BytesFreed   int64 `json:"bytes_freed"`
}

// NYLocation returns the America/New_York time.Location with a fixed EST fallback.
func NYLocation() *time.Location {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		return time.FixedZone("EST", -5*3600)
	}
	return loc
}

// NormalizeSymbol uppercases and trims a ticker symbol.
func NormalizeSymbol(symbol string) string {
	return strings.ToUpper(strings.TrimSpace(symbol))
}

// DayBoundsISO converts a NY trading date (YYYY-MM-DD) into UTC RFC3339 [start, end) bounds.
func DayBoundsISO(dateStr string) (string, string, error) {
	loc := NYLocation()
	dayStart, err := time.ParseInLocation("2006-01-02", dateStr, loc)
	if err != nil {
		return "", "", fmt.Errorf("invalid date %q: %w", dateStr, err)
	}
	dayEnd := dayStart.AddDate(0, 0, 1)
	return dayStart.UTC().Format(time.RFC3339), dayEnd.UTC().Format(time.RFC3339), nil
}

// WeekdaysInRange returns all Mon-Fri calendar dates (YYYY-MM-DD in America/New_York) within [from, to].
func WeekdaysInRange(from, to time.Time) []string {
	loc := NYLocation()
	start := from.In(loc)
	end := to.In(loc)
	cur := time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, loc)
	endDay := time.Date(end.Year(), end.Month(), end.Day(), 0, 0, 0, 0, loc)

	var dates []string
	for !cur.After(endDay) {
		wd := cur.Weekday()
		if wd != time.Saturday && wd != time.Sunday {
			dates = append(dates, cur.Format("2006-01-02"))
		}
		cur = cur.AddDate(0, 0, 1)
	}
	return dates
}

// FilterExpirationsByDTE filters expiration dates relative to tradeDate by [minDTE, maxDTE].
// A negative maxDTE means no upper bound (full chain).
func FilterExpirationsByDTE(tradeDate string, exps []string, minDTE, maxDTE int) []string {
	t0, err := time.Parse("2006-01-02", tradeDate)
	if err != nil {
		return nil
	}
	if minDTE < 0 {
		minDTE = 0
	}
	var out []string
	for _, exp := range exps {
		te, pErr := time.Parse("2006-01-02", exp)
		if pErr != nil {
			continue
		}
		dte := int(te.Sub(t0).Hours() / 24)
		if dte < minDTE {
			continue
		}
		if maxDTE >= 0 && dte > maxDTE {
			continue
		}
		out = append(out, exp)
	}
	sort.Strings(out)
	return out
}

// BuildContiguousWeekdayRanges groups sorted YYYY-MM-DD dates into contiguous Mon-Fri spans.
func BuildContiguousWeekdayRanges(sortedDates []string) []DateRange {
	if len(sortedDates) == 0 {
		return []DateRange{}
	}
	var ranges []DateRange
	start := sortedDates[0]
	prev := sortedDates[0]
	count := 1

	for i := 1; i < len(sortedDates); i++ {
		cur := sortedDates[i]
		if isNextWeekday(prev, cur) {
			prev = cur
			count++
		} else {
			ranges = append(ranges, DateRange{FromDate: start, ToDate: prev, Days: count})
			start = cur
			prev = cur
			count = 1
		}
	}
	ranges = append(ranges, DateRange{FromDate: start, ToDate: prev, Days: count})
	return ranges
}

func isNextWeekday(prevStr, curStr string) bool {
	p, err1 := time.Parse("2006-01-02", prevStr)
	c, err2 := time.Parse("2006-01-02", curStr)
	if err1 != nil || err2 != nil {
		return false
	}
	next := p.AddDate(0, 0, 1)
	for next.Weekday() == time.Saturday || next.Weekday() == time.Sunday {
		next = next.AddDate(0, 0, 1)
	}
	return next.Equal(c)
}
