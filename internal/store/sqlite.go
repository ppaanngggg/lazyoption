package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"
)

// Store wraps SQLite persistence for LazyOption.
type Store struct {
	db *sql.DB
}

// Open opens (or creates) the SQLite database in dataDir and runs migrations.
func Open(dataDir string) (*Store, error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}

	dbPath := filepath.Join(dataDir, "lazyoption.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}

	if _, err := db.Exec(`PRAGMA journal_mode=WAL; PRAGMA busy_timeout=5000;`); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("configure sqlite pragmas: %w", err)
	}

	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("migrate sqlite: %w", err)
	}
	return s, nil
}

// Close closes the underlying database connection.
func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) migrate() error {
	schema := `
CREATE TABLE IF NOT EXISTS settings (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL,
	updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS rules (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL,
	strategy TEXT NOT NULL,
	symbols TEXT NOT NULL,
	min_dte INTEGER NOT NULL DEFAULT 21,
	max_dte INTEGER NOT NULL DEFAULT 45,
	min_delta REAL NOT NULL DEFAULT 0.15,
	max_delta REAL NOT NULL DEFAULT 0.30,
	min_annual_return REAL NOT NULL DEFAULT 0.12,
	pricing_mode TEXT NOT NULL DEFAULT 'mid',
	min_open_interest INTEGER NOT NULL DEFAULT 100,
	max_spread_pct REAL NOT NULL DEFAULT 0.15,
	wing_mode TEXT NOT NULL DEFAULT 'width',
	wing_width REAL NOT NULL DEFAULT 5.0,
	long_min_delta REAL NOT NULL DEFAULT 0.05,
	long_max_delta REAL NOT NULL DEFAULT 0.12,
	auto_cc_positions INTEGER NOT NULL DEFAULT 1,
	filter_by_bp INTEGER NOT NULL DEFAULT 0,
	enabled INTEGER NOT NULL DEFAULT 1,
	created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
	updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS scan_runs (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	trigger_type TEXT NOT NULL,
	rule_id INTEGER,
	mode TEXT NOT NULL,
	status TEXT NOT NULL,
	signal_count INTEGER NOT NULL DEFAULT 0,
	error_msg TEXT NOT NULL DEFAULT '',
	started_at DATETIME DEFAULT CURRENT_TIMESTAMP,
	finished_at DATETIME
);

CREATE TABLE IF NOT EXISTS signals (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	rule_id INTEGER,
	run_id INTEGER,
	symbol TEXT NOT NULL,
	contract_symbol TEXT NOT NULL,
	underlying_price REAL NOT NULL DEFAULT 0,
	strategy TEXT NOT NULL,
	strike REAL NOT NULL,
	expiration TEXT NOT NULL,
	dte INTEGER NOT NULL,
	delta REAL NOT NULL,
	premium REAL NOT NULL,
	annual_return REAL NOT NULL,
	net_credit REAL NOT NULL DEFAULT 0,
	max_profit REAL NOT NULL DEFAULT 0,
	max_loss REAL NOT NULL DEFAULT 0,
	collateral REAL NOT NULL DEFAULT 0,
	breakevens_json TEXT NOT NULL DEFAULT '[]',
	net_delta REAL NOT NULL DEFAULT 0,
	net_theta REAL NOT NULL DEFAULT 0,
	sufficient_bp INTEGER NOT NULL DEFAULT 1,
	pricing_mode TEXT NOT NULL DEFAULT 'mid',
	cost_basis REAL NOT NULL DEFAULT 0,
	created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS signal_legs (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	signal_id INTEGER NOT NULL,
	leg_index INTEGER NOT NULL,
	action TEXT NOT NULL,
	option_type TEXT NOT NULL,
	contract_symbol TEXT NOT NULL,
	strike REAL NOT NULL,
	expiration TEXT NOT NULL,
	quantity INTEGER NOT NULL DEFAULT 1,
	bid REAL NOT NULL DEFAULT 0,
	ask REAL NOT NULL DEFAULT 0,
	mid REAL NOT NULL DEFAULT 0,
	delta REAL NOT NULL DEFAULT 0,
	theta REAL NOT NULL DEFAULT 0,
	iv REAL NOT NULL DEFAULT 0,
	open_interest INTEGER NOT NULL DEFAULT 0,
	volume INTEGER NOT NULL DEFAULT 0,
	spread_pct REAL NOT NULL DEFAULT 0
);

CREATE INDEX IF NOT EXISTS idx_signal_legs_signal_id ON signal_legs(signal_id);`

	if _, err := s.db.Exec(schema); err != nil {
		return err
	}

	ruleCols := []struct {
		col string
		def string
	}{
		{"pricing_mode", "TEXT NOT NULL DEFAULT 'mid'"},
		{"min_open_interest", "INTEGER NOT NULL DEFAULT 100"},
		{"max_spread_pct", "REAL NOT NULL DEFAULT 0.15"},
		{"wing_mode", "TEXT NOT NULL DEFAULT 'width'"},
		{"wing_width", "REAL NOT NULL DEFAULT 5.0"},
		{"long_min_delta", "REAL NOT NULL DEFAULT 0.05"},
		{"long_max_delta", "REAL NOT NULL DEFAULT 0.12"},
		{"auto_cc_positions", "INTEGER NOT NULL DEFAULT 1"},
		{"filter_by_bp", "INTEGER NOT NULL DEFAULT 0"},
		// SQLite ALTER TABLE ADD COLUMN disallows non-constant defaults like CURRENT_TIMESTAMP.
		{"updated_at", "DATETIME"},
	}
	for _, c := range ruleCols {
		if err := s.ensureColumn("rules", c.col, c.def); err != nil {
			return err
		}
	}
	if _, err := s.db.Exec(`UPDATE rules SET updated_at = COALESCE(updated_at, created_at, CURRENT_TIMESTAMP) WHERE updated_at IS NULL`); err != nil {
		return err
	}

	signalCols := []struct {
		col string
		def string
	}{
		{"run_id", "INTEGER"},
		{"underlying_price", "REAL NOT NULL DEFAULT 0"},
		{"net_credit", "REAL NOT NULL DEFAULT 0"},
		{"max_profit", "REAL NOT NULL DEFAULT 0"},
		{"max_loss", "REAL NOT NULL DEFAULT 0"},
		{"collateral", "REAL NOT NULL DEFAULT 0"},
		{"breakevens_json", "TEXT NOT NULL DEFAULT '[]'"},
		{"net_delta", "REAL NOT NULL DEFAULT 0"},
		{"net_theta", "REAL NOT NULL DEFAULT 0"},
		{"sufficient_bp", "INTEGER NOT NULL DEFAULT 1"},
		{"pricing_mode", "TEXT NOT NULL DEFAULT 'mid'"},
		{"cost_basis", "REAL NOT NULL DEFAULT 0"},
	}
	for _, c := range signalCols {
		if err := s.ensureColumn("signals", c.col, c.def); err != nil {
			return err
		}
	}

	if _, err := s.db.Exec(`CREATE INDEX IF NOT EXISTS idx_signals_run_id ON signals(run_id)`); err != nil {
		return err
	}

	return nil
}

func (s *Store) ensureColumn(table, col, def string) error {
	rows, err := s.db.Query(fmt.Sprintf("PRAGMA table_info(%s)", table))
	if err != nil {
		return fmt.Errorf("pragma table_info(%s): %w", table, err)
	}
	defer rows.Close()

	for rows.Next() {
		var (
			cid       int
			name      string
			colType   string
			notNull   int
			dfltValue sql.NullString
			pk        int
		)
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dfltValue, &pk); err != nil {
			return fmt.Errorf("scan table_info(%s): %w", table, err)
		}
		if strings.EqualFold(name, col) {
			return nil
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}

	stmt := fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s", table, col, def)
	if _, err := s.db.Exec(stmt); err != nil {
		return fmt.Errorf("add column %s.%s: %w", table, col, err)
	}
	return nil
}

// GetSetting retrieves a single setting value, returning "" if not found.
func (s *Store) GetSetting(key string) (string, error) {
	var val string
	err := s.db.QueryRow(`SELECT value FROM settings WHERE key = ?`, key).Scan(&val)
	if err == sql.ErrNoRows {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return val, nil
}

// SetSetting upserts a setting key/value pair.
func (s *Store) SetSetting(key, value string) error {
	_, err := s.db.Exec(
		`INSERT INTO settings (key, value, updated_at) VALUES (?, ?, CURRENT_TIMESTAMP)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = CURRENT_TIMESTAMP`,
		key, value,
	)
	return err
}

// GetAllSettings returns all persisted settings as a map.
func (s *Store) GetAllSettings() (map[string]string, error) {
	rows, err := s.db.Query(`SELECT key, value FROM settings`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make(map[string]string)
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[k] = v
	}
	return out, rows.Err()
}

// --- Rules CRUD ---

func normalizeSymbols(symbols []string) string {
	seen := make(map[string]struct{}, len(symbols))
	clean := make([]string, 0, len(symbols))
	for _, sym := range symbols {
		s := strings.ToUpper(strings.TrimSpace(sym))
		if s == "" {
			continue
		}
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		clean = append(clean, s)
	}
	return strings.Join(clean, ",")
}

func splitSymbols(csv string) []string {
	if strings.TrimSpace(csv) == "" {
		return []string{}
	}
	parts := strings.Split(csv, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		s := strings.ToUpper(strings.TrimSpace(p))
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

type ruleScanner interface {
	Scan(dest ...any) error
}

func scanRule(sc ruleScanner) (RuleRecord, error) {
	var (
		r         RuleRecord
		symbols   string
		autoCC    int
		filterBP  int
		enabled   int
		updatedAt sql.NullString
	)
	err := sc.Scan(
		&r.ID, &r.Name, &r.Strategy, &symbols,
		&r.MinDTE, &r.MaxDTE, &r.MinDelta, &r.MaxDelta, &r.MinAnnualReturn,
		&r.PricingMode, &r.MinOpenInterest, &r.MaxSpreadPct,
		&r.WingMode, &r.WingWidth, &r.LongMinDelta, &r.LongMaxDelta,
		&autoCC, &filterBP, &enabled, &r.CreatedAt, &updatedAt,
	)
	if err != nil {
		return RuleRecord{}, err
	}
	r.Symbols = splitSymbols(symbols)
	r.AutoCCPositions = autoCC != 0
	r.FilterByBP = filterBP != 0
	r.Enabled = enabled != 0
	if updatedAt.Valid {
		r.UpdatedAt = updatedAt.String
	} else {
		r.UpdatedAt = r.CreatedAt
	}
	return r, nil
}

const ruleSelectCols = `id, name, strategy, symbols, min_dte, max_dte, min_delta, max_delta, min_annual_return,
	pricing_mode, min_open_interest, max_spread_pct, wing_mode, wing_width, long_min_delta, long_max_delta,
	auto_cc_positions, filter_by_bp, enabled, created_at, updated_at`

// ListRules returns all configured scanning rules ordered by ID ascending.
func (s *Store) ListRules() ([]RuleRecord, error) {
	rows, err := s.db.Query(`SELECT ` + ruleSelectCols + ` FROM rules ORDER BY id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []RuleRecord{}
	for rows.Next() {
		r, err := scanRule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// GetRule returns a rule by ID, or nil if not found.
func (s *Store) GetRule(id int64) (*RuleRecord, error) {
	row := s.db.QueryRow(`SELECT `+ruleSelectCols+` FROM rules WHERE id = ?`, id)
	r, err := scanRule(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// CreateRule inserts a new rule and returns the persisted record.
func (s *Store) CreateRule(r RuleRecord) (RuleRecord, error) {
	if r.PricingMode == "" {
		r.PricingMode = "mid"
	}
	if r.WingMode == "" {
		r.WingMode = "width"
	}
	res, err := s.db.Exec(
		`INSERT INTO rules (
			name, strategy, symbols, min_dte, max_dte, min_delta, max_delta, min_annual_return,
			pricing_mode, min_open_interest, max_spread_pct, wing_mode, wing_width, long_min_delta, long_max_delta,
			auto_cc_positions, filter_by_bp, enabled, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)`,
		r.Name, r.Strategy, normalizeSymbols(r.Symbols),
		r.MinDTE, r.MaxDTE, r.MinDelta, r.MaxDelta, r.MinAnnualReturn,
		r.PricingMode, r.MinOpenInterest, r.MaxSpreadPct,
		r.WingMode, r.WingWidth, r.LongMinDelta, r.LongMaxDelta,
		boolToInt(r.AutoCCPositions), boolToInt(r.FilterByBP), boolToInt(r.Enabled),
	)
	if err != nil {
		return RuleRecord{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return RuleRecord{}, err
	}
	created, err := s.GetRule(id)
	if err != nil {
		return RuleRecord{}, err
	}
	if created == nil {
		return RuleRecord{}, fmt.Errorf("created rule %d not found", id)
	}
	return *created, nil
}

// UpdateRule updates an existing rule and returns the persisted record.
func (s *Store) UpdateRule(r RuleRecord) (RuleRecord, error) {
	if r.PricingMode == "" {
		r.PricingMode = "mid"
	}
	if r.WingMode == "" {
		r.WingMode = "width"
	}
	res, err := s.db.Exec(
		`UPDATE rules SET
			name = ?, strategy = ?, symbols = ?,
			min_dte = ?, max_dte = ?, min_delta = ?, max_delta = ?, min_annual_return = ?,
			pricing_mode = ?, min_open_interest = ?, max_spread_pct = ?,
			wing_mode = ?, wing_width = ?, long_min_delta = ?, long_max_delta = ?,
			auto_cc_positions = ?, filter_by_bp = ?, enabled = ?,
			updated_at = CURRENT_TIMESTAMP
		WHERE id = ?`,
		r.Name, r.Strategy, normalizeSymbols(r.Symbols),
		r.MinDTE, r.MaxDTE, r.MinDelta, r.MaxDelta, r.MinAnnualReturn,
		r.PricingMode, r.MinOpenInterest, r.MaxSpreadPct,
		r.WingMode, r.WingWidth, r.LongMinDelta, r.LongMaxDelta,
		boolToInt(r.AutoCCPositions), boolToInt(r.FilterByBP), boolToInt(r.Enabled),
		r.ID,
	)
	if err != nil {
		return RuleRecord{}, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return RuleRecord{}, err
	}
	if n == 0 {
		return RuleRecord{}, sql.ErrNoRows
	}
	updated, err := s.GetRule(r.ID)
	if err != nil {
		return RuleRecord{}, err
	}
	if updated == nil {
		return RuleRecord{}, sql.ErrNoRows
	}
	return *updated, nil
}

// DeleteRule deletes a rule by ID.
func (s *Store) DeleteRule(id int64) error {
	_, err := s.db.Exec(`DELETE FROM rules WHERE id = ?`, id)
	return err
}

// --- ScanRuns CRUD ---

const scanRunSelectCols = `id, trigger_type, rule_id, mode, status, signal_count, error_msg, started_at, finished_at`

func scanScanRun(sc ruleScanner) (ScanRunRecord, error) {
	var (
		sr         ScanRunRecord
		ruleID     sql.NullInt64
		finishedAt sql.NullString
	)
	err := sc.Scan(
		&sr.ID, &sr.TriggerType, &ruleID, &sr.Mode, &sr.Status,
		&sr.SignalCount, &sr.ErrorMsg, &sr.StartedAt, &finishedAt,
	)
	if err != nil {
		return ScanRunRecord{}, err
	}
	if ruleID.Valid {
		v := ruleID.Int64
		sr.RuleID = &v
	}
	if finishedAt.Valid {
		v := finishedAt.String
		sr.FinishedAt = &v
	}
	return sr, nil
}

// CreateScanRun inserts a new running scan run record.
func (s *Store) CreateScanRun(triggerType string, ruleID *int64, mode string) (ScanRunRecord, error) {
	var ruleArg any
	if ruleID != nil {
		ruleArg = *ruleID
	}
	res, err := s.db.Exec(
		`INSERT INTO scan_runs (trigger_type, rule_id, mode, status) VALUES (?, ?, ?, 'running')`,
		triggerType, ruleArg, mode,
	)
	if err != nil {
		return ScanRunRecord{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return ScanRunRecord{}, err
	}
	sr, err := s.GetScanRun(id)
	if err != nil {
		return ScanRunRecord{}, err
	}
	if sr == nil {
		return ScanRunRecord{}, fmt.Errorf("created scan run %d not found", id)
	}
	return *sr, nil
}

// FinishScanRun marks a scan run as completed or failed.
func (s *Store) FinishScanRun(id int64, status string, signalCount int, errMsg string) error {
	_, err := s.db.Exec(
		`UPDATE scan_runs SET status = ?, signal_count = ?, error_msg = ?, finished_at = CURRENT_TIMESTAMP WHERE id = ?`,
		status, signalCount, errMsg, id,
	)
	return err
}

// ListScanRuns returns recent scan runs ordered newest first.
func (s *Store) ListScanRuns(limit int) ([]ScanRunRecord, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.db.Query(`SELECT `+scanRunSelectCols+` FROM scan_runs ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []ScanRunRecord{}
	for rows.Next() {
		sr, err := scanScanRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sr)
	}
	return out, rows.Err()
}

// GetLatestCompletedScanRun returns the newest scan run with status = 'completed', or nil if none exists.
func (s *Store) GetLatestCompletedScanRun() (*ScanRunRecord, error) {
	row := s.db.QueryRow(`SELECT ` + scanRunSelectCols + ` FROM scan_runs WHERE status = 'completed' ORDER BY id DESC LIMIT 1`)
	sr, err := scanScanRun(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &sr, nil
}

// GetScanRun returns a scan run by ID, or nil if not found.
func (s *Store) GetScanRun(id int64) (*ScanRunRecord, error) {
	row := s.db.QueryRow(`SELECT `+scanRunSelectCols+` FROM scan_runs WHERE id = ?`, id)
	sr, err := scanScanRun(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &sr, nil
}

// --- Signals & Legs ---

// SaveScanSignals transactionally inserts signals and their legs for a scan run.
func (s *Store) SaveScanSignals(runID int64, signals []SignalRecord) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() {
		_ = tx.Rollback()
	}()

	sigStmt, err := tx.Prepare(`
		INSERT INTO signals (
			rule_id, run_id, symbol, contract_symbol, underlying_price, strategy,
			strike, expiration, dte, delta, premium, annual_return,
			net_credit, max_profit, max_loss, collateral, breakevens_json,
			net_delta, net_theta, sufficient_bp, pricing_mode, cost_basis
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer sigStmt.Close()

	legStmt, err := tx.Prepare(`
		INSERT INTO signal_legs (
			signal_id, leg_index, action, option_type, contract_symbol,
			strike, expiration, quantity, bid, ask, mid,
			delta, theta, iv, open_interest, volume, spread_pct
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer legStmt.Close()

	for _, sig := range signals {
		contractSym := sig.ContractSymbol
		strike := sig.Strike
		delta := sig.Delta
		premium := sig.Premium
		if len(sig.Legs) > 0 {
			if contractSym == "" {
				contractSym = sig.Legs[0].ContractSymbol
			}
			if strike == 0 {
				strike = sig.Legs[0].Strike
			}
			if delta == 0 {
				if sig.NetDelta != 0 {
					delta = sig.NetDelta
				} else {
					delta = sig.Legs[0].Delta
				}
			}
		} else if delta == 0 {
			delta = sig.NetDelta
		}
		if premium == 0 {
			premium = sig.NetCredit
		}

		pricingMode := sig.PricingMode
		if pricingMode == "" {
			pricingMode = "mid"
		}

		breakevens := sig.Breakevens
		if breakevens == nil {
			breakevens = []float64{}
		}
		beBytes, err := json.Marshal(breakevens)
		if err != nil {
			return fmt.Errorf("marshal breakevens: %w", err)
		}

		var ruleArg any
		if sig.RuleID != nil {
			ruleArg = *sig.RuleID
		}

		res, err := sigStmt.Exec(
			ruleArg, runID, strings.ToUpper(strings.TrimSpace(sig.Symbol)), contractSym, sig.UnderlyingPrice, sig.Strategy,
			strike, sig.Expiration, sig.DTE, delta, premium, sig.AnnualReturn,
			sig.NetCredit, sig.MaxProfit, sig.MaxLoss, sig.Collateral, string(beBytes),
			sig.NetDelta, sig.NetTheta, boolToInt(sig.SufficientBP), pricingMode, sig.CostBasis,
		)
		if err != nil {
			return fmt.Errorf("insert signal: %w", err)
		}
		sigID, err := res.LastInsertId()
		if err != nil {
			return err
		}

		for i, leg := range sig.Legs {
			legIdx := leg.LegIndex
			if legIdx == 0 && i > 0 {
				legIdx = i
			}
			qty := leg.Quantity
			if qty <= 0 {
				qty = 1
			}
			if _, err := legStmt.Exec(
				sigID, legIdx, leg.Action, leg.OptionType, leg.ContractSymbol,
				leg.Strike, leg.Expiration, qty, leg.Bid, leg.Ask, leg.Mid,
				leg.Delta, leg.Theta, leg.IV, leg.OpenInterest, leg.Volume, leg.SpreadPct,
			); err != nil {
				return fmt.Errorf("insert signal leg: %w", err)
			}
		}
	}

	return tx.Commit()
}

const signalSelectCols = `id, rule_id, run_id, symbol, contract_symbol, underlying_price, strategy,
	strike, expiration, dte, delta, premium, annual_return,
	net_credit, max_profit, max_loss, collateral, breakevens_json,
	net_delta, net_theta, sufficient_bp, pricing_mode, cost_basis, created_at`

func scanSignal(sc ruleScanner) (SignalRecord, error) {
	var (
		sig          SignalRecord
		ruleID       sql.NullInt64
		runID        sql.NullInt64
		beJSON       string
		sufficientBP int
	)
	err := sc.Scan(
		&sig.ID, &ruleID, &runID, &sig.Symbol, &sig.ContractSymbol, &sig.UnderlyingPrice, &sig.Strategy,
		&sig.Strike, &sig.Expiration, &sig.DTE, &sig.Delta, &sig.Premium, &sig.AnnualReturn,
		&sig.NetCredit, &sig.MaxProfit, &sig.MaxLoss, &sig.Collateral, &beJSON,
		&sig.NetDelta, &sig.NetTheta, &sufficientBP, &sig.PricingMode, &sig.CostBasis, &sig.CreatedAt,
	)
	if err != nil {
		return SignalRecord{}, err
	}
	if ruleID.Valid {
		v := ruleID.Int64
		sig.RuleID = &v
	}
	if runID.Valid {
		sig.RunID = runID.Int64
	}
	sig.SufficientBP = sufficientBP != 0
	sig.Breakevens = []float64{}
	if strings.TrimSpace(beJSON) != "" {
		if err := json.Unmarshal([]byte(beJSON), &sig.Breakevens); err != nil {
			sig.Breakevens = []float64{}
		}
	}
	if sig.Breakevens == nil {
		sig.Breakevens = []float64{}
	}
	sig.Legs = []SignalLegRecord{}
	return sig, nil
}

// ListSignals queries signals matching the filter, ordered by annual_return DESC, hydrating legs and latest AI review.
func (s *Store) ListSignals(f SignalFilter) ([]SignalRecord, error) {
	var (
		clauses []string
		args    []any
	)
	if f.RunID != nil {
		clauses = append(clauses, "run_id = ?")
		args = append(args, *f.RunID)
	}
	if st := strings.TrimSpace(f.Strategy); st != "" && !strings.EqualFold(st, "all") {
		clauses = append(clauses, "strategy = ?")
		args = append(args, st)
	}
	if sym := strings.ToUpper(strings.TrimSpace(f.Symbol)); sym != "" {
		clauses = append(clauses, "UPPER(symbol) = ?")
		args = append(args, sym)
	}
	if f.OnlyAffordable {
		clauses = append(clauses, "sufficient_bp = 1")
	}

	query := `SELECT ` + signalSelectCols + ` FROM signals`
	if len(clauses) > 0 {
		query += ` WHERE ` + strings.Join(clauses, " AND ")
	}
	query += ` ORDER BY annual_return DESC, id ASC`

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []SignalRecord{}
	for rows.Next() {
		sig, err := scanSignal(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sig)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := s.hydrateSignals(out); err != nil {
		return nil, err
	}
	return out, nil
}

// GetSignalByID returns a single signal by ID with legs and latest AI review hydrated, or nil if not found.
func (s *Store) GetSignalByID(id int64) (*SignalRecord, error) {
	row := s.db.QueryRow(`SELECT `+signalSelectCols+` FROM signals WHERE id = ?`, id)
	sig, err := scanSignal(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	slice := []SignalRecord{sig}
	if err := s.hydrateSignals(slice); err != nil {
		return nil, err
	}
	return &slice[0], nil
}

func (s *Store) hydrateSignals(signals []SignalRecord) error {
	if len(signals) == 0 {
		return nil
	}
	placeholders := make([]string, len(signals))
	args := make([]any, len(signals))
	indexByID := make(map[int64]int, len(signals))
	for i, sig := range signals {
		placeholders[i] = "?"
		args[i] = sig.ID
		indexByID[sig.ID] = i
	}
	inClause := strings.Join(placeholders, ",")

	// Hydrate legs
	legQuery := `SELECT id, signal_id, leg_index, action, option_type, contract_symbol,
		strike, expiration, quantity, bid, ask, mid, delta, theta, iv, open_interest, volume, spread_pct
		FROM signal_legs WHERE signal_id IN (` + inClause + `) ORDER BY signal_id ASC, leg_index ASC, id ASC`
	legRows, err := s.db.Query(legQuery, args...)
	if err != nil {
		return err
	}
	defer legRows.Close()

	for legRows.Next() {
		var leg SignalLegRecord
		if err := legRows.Scan(
			&leg.ID, &leg.SignalID, &leg.LegIndex, &leg.Action, &leg.OptionType, &leg.ContractSymbol,
			&leg.Strike, &leg.Expiration, &leg.Quantity, &leg.Bid, &leg.Ask, &leg.Mid,
			&leg.Delta, &leg.Theta, &leg.IV, &leg.OpenInterest, &leg.Volume, &leg.SpreadPct,
		); err != nil {
			return err
		}
		if idx, ok := indexByID[leg.SignalID]; ok {
			signals[idx].Legs = append(signals[idx].Legs, leg)
		}
	}
	return legRows.Err()
}
