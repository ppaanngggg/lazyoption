package databento

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	subdirEquitiesOHLCV = "equities/ohlcv-1m"
	subdirOpraCBBO      = "opra/cbbo-1m"
	subdirOpraStats     = "opra/statistics"
)

type dateFile struct {
	Symbol string
	Date   string
	Path   string
}

// ParquetLake manages a partitioned directory of Databento Parquet files.
//
// Layout:
//
//	<RootDir>/equities/ohlcv-1m/symbol=<SYM>/<YYYY-MM-DD>.parquet
//	<RootDir>/opra/cbbo-1m/symbol=<SYM>/<YYYY-MM-DD>.parquet
//	<RootDir>/opra/statistics/symbol=<SYM>/<YYYY-MM-DD>.parquet
type ParquetLake struct {
	RootDir string
}

// OpenLake opens (and creates if missing) a ParquetLake at rootDir.
func OpenLake(rootDir string) (*ParquetLake, error) {
	root := strings.TrimSpace(rootDir)
	if root == "" {
		root = "./data-market"
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, fmt.Errorf("create market dir %s: %w", root, err)
	}
	return &ParquetLake{RootDir: root}, nil
}

func normalizeSym(symbol string) string {
	return strings.ToUpper(strings.TrimSpace(symbol))
}

// UnderlyingPath returns the Parquet file path for a symbol's 1-minute equity bars on date (YYYY-MM-DD).
func (l *ParquetLake) UnderlyingPath(symbol, date string) string {
	return filepath.Join(l.RootDir, subdirEquitiesOHLCV, "symbol="+normalizeSym(symbol), date+".parquet")
}

// OptionQuotesPath returns the Parquet file path for a symbol's 1-minute OPRA CBBO quotes on date (YYYY-MM-DD).
func (l *ParquetLake) OptionQuotesPath(symbol, date string) string {
	return filepath.Join(l.RootDir, subdirOpraCBBO, "symbol="+normalizeSym(symbol), date+".parquet")
}

// OptionOIPath returns the Parquet file path for a symbol's daily OPRA Open Interest on date (YYYY-MM-DD).
func (l *ParquetLake) OptionOIPath(symbol, date string) string {
	return filepath.Join(l.RootDir, subdirOpraStats, "symbol="+normalizeSym(symbol), date+".parquet")
}

// HasFile returns true if path exists and is a regular file.
func (l *ParquetLake) HasFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// WriteUnderlyingBars writes 1-minute underlying bars atomically to the partitioned Parquet path.
func (l *ParquetLake) WriteUnderlyingBars(symbol, date string, rows []UnderlyingBarRow) error {
	return writeParquetFile(l.UnderlyingPath(symbol, date), rows)
}

// ReadUnderlyingBars reads 1-minute underlying bars for symbol on date; returns nil, nil if file does not exist.
func (l *ParquetLake) ReadUnderlyingBars(symbol, date string) ([]UnderlyingBarRow, error) {
	p := l.UnderlyingPath(symbol, date)
	if !l.HasFile(p) {
		return nil, nil
	}
	return readParquetFile[UnderlyingBarRow](p)
}

// WriteOptionQuotes writes 1-minute option quote snapshots atomically to the partitioned Parquet path.
func (l *ParquetLake) WriteOptionQuotes(symbol, date string, rows []OptionQuoteRow) error {
	return writeParquetFile(l.OptionQuotesPath(symbol, date), rows)
}

// ReadOptionQuotes reads 1-minute option quote snapshots for symbol on date; returns nil, nil if file does not exist.
func (l *ParquetLake) ReadOptionQuotes(symbol, date string) ([]OptionQuoteRow, error) {
	p := l.OptionQuotesPath(symbol, date)
	if !l.HasFile(p) {
		return nil, nil
	}
	return readParquetFile[OptionQuoteRow](p)
}

// WriteOptionOI writes daily option Open Interest rows atomically to the partitioned Parquet path.
func (l *ParquetLake) WriteOptionOI(symbol, date string, rows []OptionOIRow) error {
	return writeParquetFile(l.OptionOIPath(symbol, date), rows)
}

// ReadOptionOI reads daily option Open Interest rows for symbol on date; returns nil, nil if file does not exist.
func (l *ParquetLake) ReadOptionOI(symbol, date string) ([]OptionOIRow, error) {
	p := l.OptionOIPath(symbol, date)
	if !l.HasFile(p) {
		return nil, nil
	}
	return readParquetFile[OptionOIRow](p)
}

// ListSymbols returns sorted unique symbols present in equities/ohlcv-1m or opra/cbbo-1m.
func (l *ParquetLake) ListSymbols() ([]string, error) {
	seen := make(map[string]struct{})
	for _, sub := range []string{subdirEquitiesOHLCV, subdirOpraCBBO} {
		dir := filepath.Join(l.RootDir, sub)
		entries, err := os.ReadDir(dir)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("read dir %s: %w", dir, err)
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			name := e.Name()
			if strings.HasPrefix(name, "symbol=") {
				sym := normalizeSym(strings.TrimPrefix(name, "symbol="))
				if sym != "" {
					seen[sym] = struct{}{}
				}
			}
		}
	}

	out := make([]string, 0, len(seen))
	for s := range seen {
		out = append(out, s)
	}
	sort.Strings(out)
	return out, nil
}

// ListDateFilesInRange lists all <YYYY-MM-DD>.parquet files under subdir whose date is within [fromDate, toDate].
func (l *ParquetLake) ListDateFilesInRange(subdir, fromDate, toDate string) ([]dateFile, error) {
	base := filepath.Join(l.RootDir, subdir)
	symDirs, err := os.ReadDir(base)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read dir %s: %w", base, err)
	}

	var out []dateFile
	for _, sd := range symDirs {
		if !sd.IsDir() || !strings.HasPrefix(sd.Name(), "symbol=") {
			continue
		}
		sym := normalizeSym(strings.TrimPrefix(sd.Name(), "symbol="))
		if sym == "" {
			continue
		}
		symPath := filepath.Join(base, sd.Name())
		files, err := os.ReadDir(symPath)
		if err != nil {
			return nil, fmt.Errorf("read symbol dir %s: %w", symPath, err)
		}
		for _, f := range files {
			if f.IsDir() || !strings.HasSuffix(f.Name(), ".parquet") {
				continue
			}
			dateStr := strings.TrimSuffix(f.Name(), ".parquet")
			if len(dateStr) != 10 {
				continue
			}
			if fromDate != "" && dateStr < fromDate {
				continue
			}
			if toDate != "" && dateStr > toDate {
				continue
			}
			out = append(out, dateFile{
				Symbol: sym,
				Date:   dateStr,
				Path:   filepath.Join(symPath, f.Name()),
			})
		}
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].Date != out[j].Date {
			return out[i].Date < out[j].Date
		}
		return out[i].Symbol < out[j].Symbol
	})
	return out, nil
}

// MissingRangeFiles returns true if any weekday in [fromDate, toDate] is missing any of the 3 Parquet files for symbols.
func (l *ParquetLake) HasMissingInRange(symbols []string, fromDate, toDate string, dates []string) bool {
	for _, rawSym := range symbols {
		sym := normalizeSym(rawSym)
		if sym == "" {
			continue
		}
		for _, d := range dates {
			if !l.HasFile(l.UnderlyingPath(sym, d)) ||
				!l.HasFile(l.OptionQuotesPath(sym, d)) ||
				!l.HasFile(l.OptionOIPath(sym, d)) {
				return true
			}
		}
	}
	return false
}

// LakeStats summarizes the contents of a ParquetLake directory.
type LakeStats struct {
	Exists           bool     `json:"exists"`
	RootDir          string   `json:"root_dir"`
	Symbols          []string `json:"symbols"`
	MinDate          string   `json:"min_date"`
	MaxDate          string   `json:"max_date"`
	UnderlyingFiles  int      `json:"underlying_files"`
	OptionQuoteFiles int      `json:"option_quote_files"`
	OIFiles          int      `json:"oi_files"`
}

// Stats inspects the ParquetLake directory and returns file counts, symbols, and min/max dates.
func (l *ParquetLake) Stats() (LakeStats, error) {
	st := LakeStats{
		RootDir: l.RootDir,
		Symbols: []string{},
	}

	undFiles, err := l.ListDateFilesInRange(subdirEquitiesOHLCV, "", "")
	if err != nil {
		return st, err
	}
	optFiles, err := l.ListDateFilesInRange(subdirOpraCBBO, "", "")
	if err != nil {
		return st, err
	}
	oiFiles, err := l.ListDateFilesInRange(subdirOpraStats, "", "")
	if err != nil {
		return st, err
	}

	st.UnderlyingFiles = len(undFiles)
	st.OptionQuoteFiles = len(optFiles)
	st.OIFiles = len(oiFiles)
	st.Exists = st.UnderlyingFiles > 0 || st.OptionQuoteFiles > 0 || st.OIFiles > 0

	symSet := make(map[string]struct{})
	minDate := ""
	maxDate := ""
	track := func(files []dateFile) {
		for _, f := range files {
			symSet[f.Symbol] = struct{}{}
			if minDate == "" || f.Date < minDate {
				minDate = f.Date
			}
			if maxDate == "" || f.Date > maxDate {
				maxDate = f.Date
			}
		}
	}
	track(undFiles)
	track(optFiles)
	track(oiFiles)

	for s := range symSet {
		st.Symbols = append(st.Symbols, s)
	}
	sort.Strings(st.Symbols)
	st.MinDate = minDate
	st.MaxDate = maxDate
	return st, nil
}
