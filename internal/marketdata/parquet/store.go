package parquet

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	pq "github.com/parquet-go/parquet-go"

	"lazyoption/internal/domain"
	"lazyoption/internal/marketdata"
)

const (
	subdirEquitiesOHLCV     = "equities/ohlcv-1m"
	subdirOpraCBBO          = "opra/cbbo-1m"
	subdirOpraDefs          = "opra/definitions"
	subdirIndicesDailyClose = "indices/daily-close"
)

type partitionFile struct {
	Symbol     string
	Date       string
	Expiration string
	Path       string
	Size       int64
}

// Store implements marketdata.CacheStore using monthly-archived, immutable, Zstd-compressed Parquet files.
//
// Layout:
//
//	<RootDir>/equities/ohlcv-1m/symbol=<SYM>/<YYYY-MM>/<YYYY-MM-DD>.parquet
//	<RootDir>/opra/definitions/symbol=<SYM>/<YYYY-MM>/<YYYY-MM-DD>.parquet
//	<RootDir>/opra/cbbo-1m/symbol=<SYM>/<YYYY-MM>/<YYYY-MM-DD>/exp=<YYYY-MM-DD>.parquet
type Store struct {
	RootDir string
}

var _ marketdata.CacheStore = (*Store)(nil)

// Open creates (if missing) and returns a Parquet-backed CacheStore at rootDir.
func Open(rootDir string) (*Store, error) {
	root := strings.TrimSpace(rootDir)
	if root == "" {
		root = "./data/market"
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, fmt.Errorf("create market data dir %s: %w", root, err)
	}
	return &Store{RootDir: root}, nil
}

// Name returns the storage backend identifier.
func (s *Store) Name() string {
	return "parquet-zstd"
}

func monthOfDate(date string) string {
	if len(date) >= 7 {
		return date[:7]
	}
	return "unknown"
}

func (s *Store) underlyingPath(symbol, date string) string {
	return filepath.Join(s.RootDir, subdirEquitiesOHLCV, "symbol="+marketdata.NormalizeSymbol(symbol), monthOfDate(date), date+".parquet")
}

func (s *Store) optionDefinitionsPath(symbol, date string) string {
	return filepath.Join(s.RootDir, subdirOpraDefs, "symbol="+marketdata.NormalizeSymbol(symbol), monthOfDate(date), date+".parquet")
}

func (s *Store) optionExpirationPath(symbol, date, expiration string) string {
	fname := fmt.Sprintf("exp=%s.parquet", expiration)
	return filepath.Join(s.RootDir, subdirOpraCBBO, "symbol="+marketdata.NormalizeSymbol(symbol), monthOfDate(date), date, fname)
}

func (s *Store) indexDailyClosePath(series string) (string, error) {
	norm := marketdata.NormalizeSymbol(series)
	if norm == "" {
		return "", fmt.Errorf("index close series is required")
	}
	for _, r := range norm {
		if !((r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-') {
			return "", fmt.Errorf("invalid index close series %q", series)
		}
	}
	return filepath.Join(s.RootDir, subdirIndicesDailyClose, norm+".parquet"), nil
}

func hasRegularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func writeAtomicZstd[T any](path string, rows []T) (int64, error) {
	dir := filepath.Dir(path)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return 0, fmt.Errorf("create parquet dir: %w", err)
		}
	}

	f, err := os.CreateTemp(dir, filepath.Base(path)+".*.tmp")
	if err != nil {
		return 0, fmt.Errorf("create temp parquet in %s: %w", dir, err)
	}
	tmpPath := f.Name()

	cleanup := func() {
		_ = f.Close()
		_ = os.Remove(tmpPath)
	}

	pw := pq.NewGenericWriter[T](f, pq.Compression(&pq.Zstd))
	if len(rows) > 0 {
		if _, err := pw.Write(rows); err != nil {
			cleanup()
			return 0, fmt.Errorf("write parquet rows %s: %w", path, err)
		}
	}
	if err := pw.Close(); err != nil {
		cleanup()
		return 0, fmt.Errorf("close parquet writer %s: %w", path, err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return 0, fmt.Errorf("close temp file %s: %w", tmpPath, err)
	}

	var size int64
	if info, sErr := os.Stat(tmpPath); sErr == nil {
		size = info.Size()
	}

	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		return 0, fmt.Errorf("rename parquet %s: %w", path, err)
	}
	return size, nil
}

func readFile[T any](path string) ([]T, error) {
	rows, err := pq.ReadFile[T](path)
	if err != nil {
		return nil, fmt.Errorf("read parquet %s: %w", path, err)
	}
	return rows, nil
}

func (s *Store) WriteUnderlyingBars(symbol, date string, rows []marketdata.UnderlyingBar) (int64, error) {
	return writeAtomicZstd(s.underlyingPath(symbol, date), rows)
}

func (s *Store) WriteOptionDefinitions(symbol, date string, defs []marketdata.OptionDefinition) (int64, error) {
	rows := make([]marketdata.OptionDefinition, len(defs))
	copy(rows, defs)
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Expiration != rows[j].Expiration {
			return rows[i].Expiration < rows[j].Expiration
		}
		return rows[i].RawSymbol < rows[j].RawSymbol
	})
	return writeAtomicZstd(s.optionDefinitionsPath(symbol, date), rows)
}

func (s *Store) WriteOptionExpirationQuotes(symbol, date, expiration string, rows []marketdata.OptionQuote) (int64, error) {
	return writeAtomicZstd(s.optionExpirationPath(symbol, date, expiration), rows)
}

func (s *Store) HasUnderlying(symbol, date string) bool {
	return hasRegularFile(s.underlyingPath(symbol, date))
}

func (s *Store) HasOptionDefinitions(symbol, date string) bool {
	return hasRegularFile(s.optionDefinitionsPath(symbol, date))
}

func (s *Store) HasOptionExpiration(symbol, date, expiration string) bool {
	return hasRegularFile(s.optionExpirationPath(symbol, date, expiration))
}

func (s *Store) ReadUnderlyingBars(symbol, date string) ([]marketdata.UnderlyingBar, error) {
	p := s.underlyingPath(symbol, date)
	if !hasRegularFile(p) {
		return nil, nil
	}
	return readFile[marketdata.UnderlyingBar](p)
}

func (s *Store) ReadOptionDefinitions(symbol, date string) ([]marketdata.OptionDefinition, error) {
	p := s.optionDefinitionsPath(symbol, date)
	if !hasRegularFile(p) {
		return nil, nil
	}
	rows, err := readFile[marketdata.OptionDefinition](p)
	if err != nil {
		return nil, err
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Expiration != rows[j].Expiration {
			return rows[i].Expiration < rows[j].Expiration
		}
		return rows[i].RawSymbol < rows[j].RawSymbol
	})
	return rows, nil
}

func (s *Store) ReadOptionExpirationQuotes(symbol, date, expiration string) ([]marketdata.OptionQuote, error) {
	p := s.optionExpirationPath(symbol, date, expiration)
	if !hasRegularFile(p) {
		return nil, nil
	}
	return readFile[marketdata.OptionQuote](p)
}

func (s *Store) WriteIndexDailyCloses(series string, rows []marketdata.IndexDailyClose) (int64, error) {
	p, err := s.indexDailyClosePath(series)
	if err != nil {
		return 0, err
	}
	byDate := make(map[string]marketdata.IndexDailyClose, len(rows))
	for _, r := range rows {
		date := strings.TrimSpace(r.Date)
		if date == "" || r.Close <= 0 {
			continue
		}
		if _, pErr := time.Parse("2006-01-02", date); pErr != nil {
			continue
		}
		byDate[date] = marketdata.IndexDailyClose{
			Date:   date,
			Close:  r.Close,
			Source: strings.ToLower(strings.TrimSpace(r.Source)),
		}
	}
	clean := make([]marketdata.IndexDailyClose, 0, len(byDate))
	for _, r := range byDate {
		clean = append(clean, r)
	}
	sort.Slice(clean, func(i, j int) bool { return clean[i].Date < clean[j].Date })
	return writeAtomicZstd(p, clean)
}

func (s *Store) ReadIndexDailyCloses(series string) ([]marketdata.IndexDailyClose, error) {
	p, err := s.indexDailyClosePath(series)
	if err != nil {
		return nil, err
	}
	if !hasRegularFile(p) {
		return nil, nil
	}
	return readFile[marketdata.IndexDailyClose](p)
}

func (s *Store) ListOptionExpirations(symbol, date string) ([]string, error) {
	dir := filepath.Join(s.RootDir, subdirOpraCBBO, "symbol="+marketdata.NormalizeSymbol(symbol), monthOfDate(date), date)
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read dir %s: %w", dir, err)
	}
	var exps []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if exp, ok := parseExpFilename(e.Name()); ok {
			exps = append(exps, exp)
		}
	}
	sort.Strings(exps)
	return exps, nil
}

func (s *Store) ListSymbols() ([]string, error) {
	seen := make(map[string]struct{})
	for _, sub := range []string{subdirEquitiesOHLCV, subdirOpraCBBO, subdirOpraDefs} {
		dir := filepath.Join(s.RootDir, sub)
		entries, err := os.ReadDir(dir)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("read dir %s: %w", dir, err)
		}
		for _, e := range entries {
			if !e.IsDir() || !strings.HasPrefix(e.Name(), "symbol=") {
				continue
			}
			if sym := marketdata.NormalizeSymbol(strings.TrimPrefix(e.Name(), "symbol=")); sym != "" {
				seen[sym] = struct{}{}
			}
		}
	}
	out := make([]string, 0, len(seen))
	for sym := range seen {
		out = append(out, sym)
	}
	sort.Strings(out)
	return out, nil
}

func parseDateFilename(name string) (dateStr string, ok bool) {
	if !strings.HasSuffix(name, ".parquet") {
		return "", false
	}
	base := strings.TrimSuffix(name, ".parquet")
	if len(base) == 10 {
		return base, true
	}
	return "", false
}

func parseExpFilename(name string) (expStr string, ok bool) {
	if !strings.HasPrefix(name, "exp=") || !strings.HasSuffix(name, ".parquet") {
		return "", false
	}
	exp := strings.TrimSuffix(strings.TrimPrefix(name, "exp="), ".parquet")
	if len(exp) == 10 {
		return exp, true
	}
	return "", false
}

func (s *Store) listFilesInRange(subdir, fromDate, toDate string) ([]partitionFile, error) {
	base := filepath.Join(s.RootDir, subdir)
	symDirs, err := os.ReadDir(base)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read dir %s: %w", base, err)
	}

	var out []partitionFile
	for _, sd := range symDirs {
		if !sd.IsDir() || !strings.HasPrefix(sd.Name(), "symbol=") {
			continue
		}
		sym := marketdata.NormalizeSymbol(strings.TrimPrefix(sd.Name(), "symbol="))
		if sym == "" {
			continue
		}
		symPath := filepath.Join(base, sd.Name())
		months, err := os.ReadDir(symPath)
		if err != nil {
			return nil, fmt.Errorf("read symbol dir %s: %w", symPath, err)
		}
		for _, m := range months {
			if !m.IsDir() {
				continue
			}
			monthPath := filepath.Join(symPath, m.Name())
			entries, rErr := os.ReadDir(monthPath)
			if rErr != nil {
				continue
			}
			if subdir == subdirOpraCBBO {
				for _, dayDir := range entries {
					if !dayDir.IsDir() || len(dayDir.Name()) != 10 {
						continue
					}
					d := dayDir.Name()
					if fromDate != "" && d < fromDate {
						continue
					}
					if toDate != "" && d > toDate {
						continue
					}
					dayPath := filepath.Join(monthPath, d)
					expFiles, dErr := os.ReadDir(dayPath)
					if dErr != nil {
						continue
					}
					for _, f := range expFiles {
						if f.IsDir() {
							continue
						}
						exp, ok := parseExpFilename(f.Name())
						if !ok {
							continue
						}
						var sz int64
						if info, iErr := f.Info(); iErr == nil {
							sz = info.Size()
						}
						out = append(out, partitionFile{
							Symbol:     sym,
							Date:       d,
							Expiration: exp,
							Path:       filepath.Join(dayPath, f.Name()),
							Size:       sz,
						})
					}
				}
				continue
			}
			for _, f := range entries {
				if f.IsDir() {
					continue
				}
				d, ok := parseDateFilename(f.Name())
				if !ok {
					continue
				}
				if fromDate != "" && d < fromDate {
					continue
				}
				if toDate != "" && d > toDate {
					continue
				}
				var sz int64
				if info, iErr := f.Info(); iErr == nil {
					sz = info.Size()
				}
				out = append(out, partitionFile{
					Symbol: sym,
					Date:   d,
					Path:   filepath.Join(monthPath, f.Name()),
					Size:   sz,
				})
			}
		}
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].Date != out[j].Date {
			return out[i].Date < out[j].Date
		}
		if out[i].Symbol != out[j].Symbol {
			return out[i].Symbol < out[j].Symbol
		}
		return out[i].Expiration < out[j].Expiration
	})
	return out, nil
}

type tsOnlyRow struct {
	TsNs int64 `parquet:"ts_ns"`
}

func (s *Store) ListTimestamps(from, to time.Time) ([]time.Time, error) {
	loc := marketdata.NYLocation()
	fromDate := from.In(loc).Format("2006-01-02")
	toDate := to.In(loc).Format("2006-01-02")
	fromNs := from.UnixNano()
	toNs := to.UnixNano()

	tsSet := make(map[int64]struct{})
	datesWithBars := make(map[string]bool)

	barFiles, err := s.listFilesInRange(subdirEquitiesOHLCV, fromDate, toDate)
	if err != nil {
		return nil, err
	}
	for _, df := range barFiles {
		rows, err := readFile[tsOnlyRow](df.Path)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			if r.TsNs >= fromNs && r.TsNs <= toNs {
				tsSet[r.TsNs] = struct{}{}
				datesWithBars[df.Date] = true
			}
		}
	}

	// Only fall back to OPRA option quote partitions on dates without underlying 1-minute bars.
	quoteFiles, err := s.listFilesInRange(subdirOpraCBBO, fromDate, toDate)
	if err != nil {
		return nil, err
	}
	for _, df := range quoteFiles {
		if datesWithBars[df.Date] {
			continue
		}
		rows, err := readFile[tsOnlyRow](df.Path)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			if r.TsNs >= fromNs && r.TsNs <= toNs {
				tsSet[r.TsNs] = struct{}{}
			}
		}
	}

	nsList := make([]int64, 0, len(tsSet))
	for ns := range tsSet {
		nsList = append(nsList, ns)
	}
	sort.Slice(nsList, func(i, j int) bool { return nsList[i] < nsList[j] })

	out := make([]time.Time, len(nsList))
	for i, ns := range nsList {
		out[i] = time.Unix(0, ns).In(loc)
	}
	return out, nil
}

func (s *Store) Stats() (marketdata.Stats, error) {
	st := marketdata.Stats{
		RootDir: s.RootDir,
		Symbols: []string{},
	}

	undFiles, err := s.listFilesInRange(subdirEquitiesOHLCV, "", "")
	if err != nil {
		return st, err
	}
	optFiles, err := s.listFilesInRange(subdirOpraCBBO, "", "")
	if err != nil {
		return st, err
	}
	defFiles, err := s.listFilesInRange(subdirOpraDefs, "", "")
	if err != nil {
		return st, err
	}

	st.UnderlyingFiles = len(undFiles)
	st.OptionQuoteFiles = len(optFiles)
	st.Exists = st.UnderlyingFiles > 0 || st.OptionQuoteFiles > 0

	symSet := make(map[string]struct{})
	minDate := ""
	maxDate := ""
	track := func(files []partitionFile) {
		for _, f := range files {
			symSet[f.Symbol] = struct{}{}
			st.TotalBytes += f.Size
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
	for _, f := range defFiles {
		st.TotalBytes += f.Size
	}
	for _, series := range domain.KnownIndexCloseSeries() {
		if p, pErr := s.indexDailyClosePath(series); pErr == nil {
			if info, statErr := os.Stat(p); statErr == nil && !info.IsDir() {
				st.TotalBytes += info.Size()
			}
		}
	}

	for sym := range symSet {
		st.Symbols = append(st.Symbols, sym)
	}
	sort.Strings(st.Symbols)
	st.MinDate = minDate
	st.MaxDate = maxDate
	return st, nil
}

func (s *Store) Inventory() (marketdata.Inventory, error) {
	inv := marketdata.Inventory{
		RootDir:     s.RootDir,
		Symbols:     []marketdata.SymbolInventory{},
		IndexCloses: []marketdata.IndexCloseInventory{},
	}

	undFiles, err := s.listFilesInRange(subdirEquitiesOHLCV, "", "")
	if err != nil {
		return inv, err
	}
	optFiles, err := s.listFilesInRange(subdirOpraCBBO, "", "")
	if err != nil {
		return inv, err
	}
	defFiles, err := s.listFilesInRange(subdirOpraDefs, "", "")
	if err != nil {
		return inv, err
	}

	type dayAgg struct {
		hasUnd      bool
		hasZeroDTE  bool
		optCount    int
		hasDTE      bool
		minDTE      int
		maxDTE      int
		bucketFiles [4]int
		bytes       int64
	}

	bySym := make(map[string]map[string]*dayAgg)
	getDay := func(sym, date string) *dayAgg {
		m, ok := bySym[sym]
		if !ok {
			m = make(map[string]*dayAgg)
			bySym[sym] = m
		}
		d, ok := m[date]
		if !ok {
			d = &dayAgg{}
			m[date] = d
		}
		return d
	}

	for _, f := range undFiles {
		d := getDay(f.Symbol, f.Date)
		d.hasUnd = true
		d.bytes += f.Size
	}
	for _, f := range defFiles {
		d := getDay(f.Symbol, f.Date)
		d.bytes += f.Size
	}
	for _, f := range optFiles {
		d := getDay(f.Symbol, f.Date)
		d.optCount++
		if f.Expiration == f.Date {
			d.hasZeroDTE = true
		}
		if dte, ok := marketdata.CalendarDTE(f.Date, f.Expiration); ok {
			if !d.hasDTE {
				d.hasDTE = true
				d.minDTE = dte
				d.maxDTE = dte
			} else {
				if dte < d.minDTE {
					d.minDTE = dte
				}
				if dte > d.maxDTE {
					d.maxDTE = dte
				}
			}
			d.bucketFiles[marketdata.DTEBucketIndex(dte)]++
		}
		d.bytes += f.Size
	}

	compactBuckets := func(templates []marketdata.DTEBucket) []marketdata.DTEBucket {
		out := make([]marketdata.DTEBucket, 0, len(templates))
		for _, b := range templates {
			if b.ExpFiles > 0 {
				out = append(out, b)
			}
		}
		return out
	}
	mergeDTEBounds := func(minPtr, maxPtr **int, minVal, maxVal int) {
		if *minPtr == nil {
			lo, hi := minVal, maxVal
			*minPtr = &lo
			*maxPtr = &hi
			return
		}
		if minVal < **minPtr {
			**minPtr = minVal
		}
		if maxVal > **maxPtr {
			**maxPtr = maxVal
		}
	}

	syms := make([]string, 0, len(bySym))
	for sym := range bySym {
		syms = append(syms, sym)
	}
	sort.Strings(syms)

	for _, sym := range syms {
		daysMap := bySym[sym]
		dates := make([]string, 0, len(daysMap))
		for dt := range daysMap {
			dates = append(dates, dt)
		}
		sort.Strings(dates)

		si := marketdata.SymbolInventory{
			Symbol:         sym,
			DTEBuckets:     []marketdata.DTEBucket{},
			CoverageRanges: []marketdata.DateRange{},
			Months:         []marketdata.MonthInventory{},
		}
		symBuckets := marketdata.StandardDTEBucketTemplates()
		monthMap := make(map[string]*marketdata.MonthInventory)
		monthBucketsMap := make(map[string][]marketdata.DTEBucket)
		var completeDates []string

		for _, dt := range dates {
			agg := daysMap[dt]
			mon := monthOfDate(dt)
			mi, ok := monthMap[mon]
			if !ok {
				mi = &marketdata.MonthInventory{Month: mon, MinDate: dt, MaxDate: dt, DTEBuckets: []marketdata.DTEBucket{}}
				monthMap[mon] = mi
				monthBucketsMap[mon] = marketdata.StandardDTEBucketTemplates()
			}
			mb := monthBucketsMap[mon]
			if dt < mi.MinDate {
				mi.MinDate = dt
			}
			if dt > mi.MaxDate {
				mi.MaxDate = dt
			}

			si.TotalDays++
			mi.TotalDays++
			si.TotalBytes += agg.bytes
			mi.Bytes += agg.bytes

			if agg.hasUnd {
				si.UnderlyingFiles++
				mi.UnderlyingFiles++
			}
			si.OptionExpFiles += agg.optCount
			mi.OptionExpFiles += agg.optCount
			if agg.hasZeroDTE {
				si.ZeroDTEDays++
				mi.ZeroDTEDays++
			}
			if agg.hasDTE {
				mergeDTEBounds(&si.MinDTE, &si.MaxDTE, agg.minDTE, agg.maxDTE)
				mergeDTEBounds(&mi.MinDTE, &mi.MaxDTE, agg.minDTE, agg.maxDTE)
				for idx, cnt := range agg.bucketFiles {
					if cnt > 0 {
						symBuckets[idx].Days++
						symBuckets[idx].ExpFiles += cnt
						mb[idx].Days++
						mb[idx].ExpFiles += cnt
					}
				}
			}
			if agg.hasUnd && agg.optCount > 0 {
				si.CompleteDays++
				mi.CompleteDays++
				completeDates = append(completeDates, dt)
			}
		}

		si.DTEBuckets = compactBuckets(symBuckets)
		si.CoverageRanges = marketdata.BuildContiguousWeekdayRanges(completeDates)

		months := make([]marketdata.MonthInventory, 0, len(monthMap))
		for mon, m := range monthMap {
			m.DTEBuckets = compactBuckets(monthBucketsMap[mon])
			months = append(months, *m)
		}
		sort.Slice(months, func(i, j int) bool { return months[i].Month > months[j].Month })
		si.Months = months

		inv.TotalBytes += si.TotalBytes
		inv.TotalCompleteDays += si.CompleteDays
		inv.TotalOptionFiles += si.OptionExpFiles
		inv.Symbols = append(inv.Symbols, si)
	}
	inv.TotalSymbols = len(inv.Symbols)

	// Build official index daily close inventory (e.g. SP500 for XSP/SPXW PM settlement).
	completeDatesBySym := make(map[string]map[string]struct{}, len(bySym))
	for sym, daysMap := range bySym {
		for dt, agg := range daysMap {
			if agg.hasUnd && agg.optCount > 0 {
				if completeDatesBySym[sym] == nil {
					completeDatesBySym[sym] = make(map[string]struct{})
				}
				completeDatesBySym[sym][dt] = struct{}{}
			}
		}
	}
	for _, series := range domain.KnownIndexCloseSeries() {
		appliesTo := domain.PMIndexSymbolsForSeries(series)
		entry := marketdata.IndexCloseInventory{
			Series:    series,
			Label:     marketdata.IndexCloseSeriesLabel(series),
			AppliesTo: appliesTo,
		}
		closeByDate := make(map[string]float64)
		if p, pErr := s.indexDailyClosePath(series); pErr == nil {
			if info, statErr := os.Stat(p); statErr == nil && !info.IsDir() {
				entry.Bytes = info.Size()
				entry.UpdatedAt = info.ModTime().UTC().Format(time.RFC3339)
				inv.TotalBytes += info.Size()
				if rows, rErr := readFile[marketdata.IndexDailyClose](p); rErr == nil && len(rows) > 0 {
					sort.Slice(rows, func(i, j int) bool { return rows[i].Date < rows[j].Date })
					entry.Synced = true
					entry.TradingDays = len(rows)
					entry.MinDate = rows[0].Date
					entry.MaxDate = rows[len(rows)-1].Date
					srcSet := make(map[string]struct{})
					for _, r := range rows {
						if r.Date != "" && r.Close > 0 {
							closeByDate[r.Date] = r.Close
						}
						if r.Source != "" {
							srcSet[r.Source] = struct{}{}
						}
					}
					if len(srcSet) > 0 {
						sources := make([]string, 0, len(srcSet))
						for src := range srcSet {
							sources = append(sources, src)
						}
						sort.Strings(sources)
						entry.Sources = sources
					}
				}
			}
		}

		applicableDatesSet := make(map[string]struct{})
		for _, sym := range appliesTo {
			for dt := range completeDatesBySym[sym] {
				applicableDatesSet[dt] = struct{}{}
			}
		}
		if len(applicableDatesSet) > 0 {
			appDates := make([]string, 0, len(applicableDatesSet))
			for dt := range applicableDatesSet {
				appDates = append(appDates, dt)
			}
			sort.Strings(appDates)
			var missing []string
			for _, dt := range appDates {
				if closeByDate[dt] > 0 {
					entry.CoveredDays++
				} else {
					entry.MissingDays++
					missing = append(missing, dt)
				}
			}
			if len(missing) > 5 {
				missing = missing[len(missing)-5:]
			}
			if len(missing) > 0 {
				entry.MissingDates = missing
			}
		}
		inv.IndexCloses = append(inv.IndexCloses, entry)
	}

	return inv, nil
}

func (s *Store) DeletePartitions(symbol, fromDate, toDate string) (marketdata.DeleteResult, error) {
	var res marketdata.DeleteResult
	normSym := marketdata.NormalizeSymbol(symbol)

	for _, sub := range []string{subdirEquitiesOHLCV, subdirOpraCBBO, subdirOpraDefs} {
		files, err := s.listFilesInRange(sub, fromDate, toDate)
		if err != nil {
			return res, err
		}
		dirsToPrune := make(map[string]struct{})
		for _, f := range files {
			if normSym != "" && f.Symbol != normSym {
				continue
			}
			if err := os.Remove(f.Path); err != nil && !os.IsNotExist(err) {
				return res, fmt.Errorf("remove %s: %w", f.Path, err)
			}
			res.FilesDeleted++
			res.BytesFreed += f.Size
			for cur := filepath.Dir(f.Path); len(cur) > len(filepath.Join(s.RootDir, sub)); cur = filepath.Dir(cur) {
				dirsToPrune[cur] = struct{}{}
			}
		}
		pruneList := make([]string, 0, len(dirsToPrune))
		for dir := range dirsToPrune {
			pruneList = append(pruneList, dir)
		}
		sort.Slice(pruneList, func(i, j int) bool { return len(pruneList[i]) > len(pruneList[j]) })
		for _, dir := range pruneList {
			_ = os.Remove(dir)
		}
	}
	return res, nil
}

func (s *Store) Clear() error {
	return os.RemoveAll(s.RootDir)
}

func (s *Store) CleanStaleTempFiles() (int, error) {
	removed := 0
	err := filepath.WalkDir(s.RootDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if !d.IsDir() && strings.HasSuffix(d.Name(), ".tmp") {
			if rErr := os.Remove(path); rErr == nil {
				removed++
			}
		}
		return nil
	})
	if os.IsNotExist(err) {
		return 0, nil
	}
	return removed, err
}
