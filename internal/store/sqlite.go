package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"lazyoption/internal/engine"
	_ "modernc.org/sqlite"
)

// SQLiteStore wraps SQLite persistence for LazyOption.
type SQLiteStore struct {
	db                 *sql.DB
	dataDir            string
	nowFunc            func() time.Time
	experimentID       *int64
	overrideStrategies []StrategyRecord
	memSettings        map[string]string
}

var _ Store = (*SQLiteStore)(nil)

// Open opens (or creates) the SQLite database in dataDir and returns a Store.
func Open(dataDir string) (Store, error) {
	return OpenSQLite(dataDir)
}

// OpenSQLite opens (or creates) the SQLite database in dataDir and runs migrations.
func OpenSQLite(dataDir string) (*SQLiteStore, error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}

	dbPath := filepath.Join(dataDir, "lazyoption.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	db.SetMaxOpenConns(1)

	if _, err := db.Exec(`PRAGMA journal_mode=WAL; PRAGMA busy_timeout=5000;`); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("configure sqlite pragmas: %w", err)
	}

	s := &SQLiteStore{db: db, dataDir: dataDir, nowFunc: time.Now}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("migrate sqlite: %w", err)
	}
	return s, nil
}

// DataDir returns the directory containing this SQLite database.
func (s *SQLiteStore) DataDir() string {
	return s.dataDir
}

// ForExperiment returns a logically-isolated Store view sharing the same SQLite DB
// for the given experimentID, optional virtual clock, and optional frozen strategy snapshot.
func (s *SQLiteStore) ForExperiment(experimentID int64, clock func() time.Time, strategiesSnapshot []StrategyRecord) *SQLiteStore {
	if clock == nil {
		clock = s.nowFunc
		if clock == nil {
			clock = time.Now
		}
	}
	var snap []StrategyRecord
	if strategiesSnapshot != nil {
		snap = make([]StrategyRecord, len(strategiesSnapshot))
		copy(snap, strategiesSnapshot)
	}
	return &SQLiteStore{
		db:                 s.db,
		dataDir:            s.dataDir,
		nowFunc:            clock,
		experimentID:       &experimentID,
		overrideStrategies: snap,
		memSettings:        make(map[string]string),
	}
}

func (s *SQLiteStore) expIDArg() any {
	if s.experimentID == nil {
		return nil
	}
	return *s.experimentID
}

func (s *SQLiteStore) expWhere(col string) (string, []any) {
	if s.experimentID == nil {
		return col + " IS NULL", nil
	}
	return col + " = ?", []any{*s.experimentID}
}

// Close closes the underlying database connection (no-op for scoped experiment views).
func (s *SQLiteStore) Close() error {
	if s.experimentID != nil {
		return nil
	}
	return s.db.Close()
}

func (s *SQLiteStore) migrate() error {
	schema := `
CREATE TABLE IF NOT EXISTS settings (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL,
	updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS broker_accounts (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL,
	provider TEXT NOT NULL DEFAULT 'alpaca',
	env TEXT NOT NULL DEFAULT 'sandbox',
	account_id TEXT NOT NULL,
	token TEXT NOT NULL,
	risk_policy_json TEXT NOT NULL DEFAULT '{}',
	created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
	updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS strategies (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL,
	structure TEXT NOT NULL,
	spec_json TEXT NOT NULL DEFAULT '{}',
	created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
	updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS account_strategies (
	broker_account_id INTEGER NOT NULL,
	strategy_id INTEGER NOT NULL,
	mode TEXT NOT NULL DEFAULT 'signal_only' CHECK (mode IN ('signal_only', 'auto')),
	enabled INTEGER NOT NULL DEFAULT 1,
	position INTEGER NOT NULL DEFAULT 0,
	created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
	updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
	PRIMARY KEY (broker_account_id, strategy_id)
);

CREATE INDEX IF NOT EXISTS idx_account_strategies_strategy ON account_strategies(strategy_id);

CREATE TABLE IF NOT EXISTS account_scan_runs (
	broker_account_id INTEGER NOT NULL,
	run_id INTEGER NOT NULL,
	strategy_name TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (broker_account_id, run_id)
);

CREATE INDEX IF NOT EXISTS idx_account_scan_runs_run ON account_scan_runs(run_id);

CREATE TABLE IF NOT EXISTS scan_runs (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	experiment_id INTEGER,
	trigger_type TEXT NOT NULL,
	strategy_id INTEGER,
	mode TEXT NOT NULL,
	status TEXT NOT NULL,
	signal_count INTEGER NOT NULL DEFAULT 0,
	order_count INTEGER NOT NULL DEFAULT 0,
	error_msg TEXT NOT NULL DEFAULT '',
	diagnostics_json TEXT NOT NULL DEFAULT '{}',
	started_at DATETIME DEFAULT CURRENT_TIMESTAMP,
	finished_at DATETIME
);

CREATE INDEX IF NOT EXISTS idx_scan_runs_exp_id ON scan_runs(experiment_id, id);

CREATE TABLE IF NOT EXISTS signals (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	experiment_id INTEGER,
	strategy_id INTEGER,
	run_id INTEGER,
	symbol TEXT NOT NULL,
	contract_symbol TEXT NOT NULL,
	underlying_price REAL NOT NULL DEFAULT 0,
	structure TEXT NOT NULL,
	strike REAL NOT NULL,
	expiration TEXT NOT NULL,
	dte INTEGER NOT NULL,
	delta REAL NOT NULL,
	premium REAL NOT NULL,
	annual_return REAL NOT NULL,
	pop REAL NOT NULL DEFAULT 0,
	net_credit REAL NOT NULL DEFAULT 0,
	max_profit REAL NOT NULL DEFAULT 0,
	max_loss REAL NOT NULL DEFAULT 0,
	collateral REAL NOT NULL DEFAULT 0,
	breakevens_json TEXT NOT NULL DEFAULT '[]',
	legs_json TEXT NOT NULL DEFAULT '[]',
	net_delta REAL NOT NULL DEFAULT 0,
	net_theta REAL NOT NULL DEFAULT 0,
	sufficient_bp INTEGER NOT NULL DEFAULT 1,
	pricing_mode TEXT NOT NULL DEFAULT 'mid',
	cost_basis REAL NOT NULL DEFAULT 0,
	created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_signals_run_id ON signals(run_id);
CREATE INDEX IF NOT EXISTS idx_signals_exp_id ON signals(experiment_id, run_id);

CREATE TABLE IF NOT EXISTS trade_orders (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	experiment_id INTEGER,
	strategy_id INTEGER,
	strategy_name TEXT NOT NULL DEFAULT '',
	broker_account_id INTEGER,
	broker_account_name TEXT NOT NULL DEFAULT '',
	signal_id INTEGER,
	run_id INTEGER,
	broker_order_id TEXT NOT NULL DEFAULT '',
	client_tag TEXT NOT NULL DEFAULT '',
	mode TEXT NOT NULL DEFAULT 'sandbox',
	symbol TEXT NOT NULL,
	structure TEXT NOT NULL,
	expiration TEXT NOT NULL DEFAULT '',
	legs_json TEXT NOT NULL DEFAULT '[]',
	contract_key TEXT NOT NULL DEFAULT '',
	quantity INTEGER NOT NULL DEFAULT 1,
	filled_quantity INTEGER NOT NULL DEFAULT 0,
	order_type TEXT NOT NULL DEFAULT 'limit',
	duration TEXT NOT NULL DEFAULT 'day',
	limit_price REAL NOT NULL DEFAULT 0,
	initial_limit_price REAL NOT NULL DEFAULT 0,
	avg_fill_price REAL NOT NULL DEFAULT 0,
	collateral REAL NOT NULL DEFAULT 0,
	max_profit REAL NOT NULL DEFAULT 0,
	max_loss REAL NOT NULL DEFAULT 0,
	status TEXT NOT NULL DEFAULT 'open',
	trigger_source TEXT NOT NULL DEFAULT 'auto',
	order_intent TEXT NOT NULL DEFAULT 'open',
	trade_group_id INTEGER,
	error_msg TEXT NOT NULL DEFAULT '',
	chase_count INTEGER NOT NULL DEFAULT 0,
	filled_at DATETIME,
	created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
	updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_trade_orders_strategy_id ON trade_orders(strategy_id);
CREATE INDEX IF NOT EXISTS idx_trade_orders_broker_order_id ON trade_orders(broker_order_id);
CREATE INDEX IF NOT EXISTS idx_trade_orders_exp_id ON trade_orders(experiment_id, id);
CREATE INDEX IF NOT EXISTS idx_trade_orders_exp_run ON trade_orders(experiment_id, run_id);
CREATE INDEX IF NOT EXISTS idx_trade_orders_group_id ON trade_orders(experiment_id, trade_group_id);

CREATE TABLE IF NOT EXISTS trade_groups (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	experiment_id INTEGER,
	broker_account_id INTEGER,
	broker_account_name TEXT NOT NULL DEFAULT '',
	strategy_id INTEGER,
	strategy_name TEXT NOT NULL DEFAULT '',
	open_order_id INTEGER,
	symbol TEXT NOT NULL,
	structure TEXT NOT NULL,
	expiration TEXT NOT NULL DEFAULT '',
	legs_json TEXT NOT NULL DEFAULT '[]',
	contract_key TEXT NOT NULL DEFAULT '',
	open_quantity INTEGER NOT NULL DEFAULT 1,
	remaining_quantity INTEGER NOT NULL DEFAULT 1,
	entry_credit REAL NOT NULL DEFAULT 0,
	collateral REAL NOT NULL DEFAULT 0,
	realized_pl REAL NOT NULL DEFAULT 0,
	peak_profit_frac REAL NOT NULL DEFAULT 0,
	status TEXT NOT NULL DEFAULT 'open',
	source TEXT NOT NULL DEFAULT 'order',
	close_reason TEXT NOT NULL DEFAULT '',
	notes TEXT NOT NULL DEFAULT '',
	strategy_spec_json TEXT NOT NULL DEFAULT '{}',
	exit_snapshot_json TEXT NOT NULL DEFAULT '{}',
	opened_at DATETIME DEFAULT CURRENT_TIMESTAMP,
	closed_at DATETIME,
	updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS account_equity_snapshots (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	broker_account_id INTEGER NOT NULL,
	trading_date TEXT NOT NULL,
	ts TEXT NOT NULL,
	total_equity REAL NOT NULL,
	total_cash REAL NOT NULL,
	option_bp REAL NOT NULL,
	unrealized_pl REAL NOT NULL,
	realized_pl REAL NOT NULL,
	UNIQUE(broker_account_id, trading_date)
);

CREATE INDEX IF NOT EXISTS idx_acct_equity_acc_date ON account_equity_snapshots(broker_account_id, trading_date);

CREATE INDEX IF NOT EXISTS idx_trade_groups_exp_acc_status ON trade_groups(experiment_id, broker_account_id, status);
CREATE INDEX IF NOT EXISTS idx_trade_groups_open_order_id ON trade_groups(open_order_id);

CREATE TABLE IF NOT EXISTS experiments (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL,
	status TEXT NOT NULL DEFAULT 'running',
	error_msg TEXT NOT NULL DEFAULT '',
	config_json TEXT NOT NULL DEFAULT '{}',
	summary_json TEXT NOT NULL DEFAULT '{}',
	created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
	finished_at DATETIME
);

CREATE TABLE IF NOT EXISTS experiment_tags (
	experiment_id INTEGER NOT NULL,
	tag TEXT NOT NULL,
	PRIMARY KEY (experiment_id, tag)
);

CREATE INDEX IF NOT EXISTS idx_experiment_tags_tag ON experiment_tags(tag, experiment_id);

CREATE TABLE IF NOT EXISTS experiment_ledger (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	experiment_id INTEGER NOT NULL,
	ts TEXT NOT NULL,
	event_type TEXT NOT NULL,
	symbol TEXT NOT NULL,
	contract_symbol TEXT NOT NULL DEFAULT '',
	underlying_price REAL NOT NULL DEFAULT 0,
	quantity REAL NOT NULL DEFAULT 0,
	cash_delta REAL NOT NULL DEFAULT 0,
	realized_pl_delta REAL NOT NULL DEFAULT 0,
	cash_after REAL NOT NULL DEFAULT 0,
	note TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_exp_ledger_exp_id ON experiment_ledger(experiment_id, id);

CREATE TABLE IF NOT EXISTS experiment_equity_points (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	experiment_id INTEGER NOT NULL,
	ts TEXT NOT NULL,
	total_equity REAL NOT NULL,
	total_cash REAL NOT NULL,
	option_bp REAL NOT NULL,
	unrealized_pl REAL NOT NULL,
	realized_pl REAL NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_exp_equity_exp_id ON experiment_equity_points(experiment_id, id);

CREATE TABLE IF NOT EXISTS treasury_yield_curves (
	as_of TEXT PRIMARY KEY,
	source TEXT NOT NULL DEFAULT 'us_treasury',
	points_json TEXT NOT NULL,
	fetched_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS market_data_jobs (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	source TEXT NOT NULL DEFAULT 'manual',
	experiment_id INTEGER,
	status TEXT NOT NULL DEFAULT 'queued',
	config_json TEXT NOT NULL DEFAULT '{}',
	progress_json TEXT NOT NULL DEFAULT '{}',
	error_msg TEXT NOT NULL DEFAULT '',
	created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
	started_at DATETIME,
	finished_at DATETIME
);

CREATE TABLE IF NOT EXISTS portfolios (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL,
	notes TEXT NOT NULL DEFAULT '',
	benchmark_symbol TEXT NOT NULL DEFAULT 'SPY',
	date_alignment TEXT NOT NULL DEFAULT 'overlap',
	weighting_mode TEXT NOT NULL DEFAULT 'manual',
	from_date TEXT NOT NULL DEFAULT '',
	to_date TEXT NOT NULL DEFAULT '',
	initial_capital REAL NOT NULL DEFAULT 100000,
	config_json TEXT NOT NULL DEFAULT '{}',
	summary_json TEXT NOT NULL DEFAULT '{}',
	created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS portfolio_equity_points (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	portfolio_id INTEGER NOT NULL,
	trading_date TEXT NOT NULL,
	total_equity REAL NOT NULL,
	daily_return REAL NOT NULL DEFAULT 0,
	cum_return_pct REAL NOT NULL DEFAULT 0,
	drawdown_pct REAL NOT NULL DEFAULT 0,
	benchmark_cum_return_pct REAL
);

CREATE INDEX IF NOT EXISTS idx_portfolio_equity_pid ON portfolio_equity_points(portfolio_id, trading_date);`

	_, err := s.db.Exec(schema)
	return err
}

// SetClock overrides the clock used for persisted UTC timestamps (intended for replay/tests).
func (s *SQLiteStore) SetClock(fn func() time.Time) {
	if fn == nil {
		s.nowFunc = time.Now
		return
	}
	s.nowFunc = fn
}

func (s *SQLiteStore) nowUTC() string {
	ts := time.Now()
	if s.nowFunc != nil {
		ts = s.nowFunc()
	}
	return ts.UTC().Format("2006-01-02 15:04:05")
}

// GetSetting retrieves a single setting value, returning "" if not found.
func (s *SQLiteStore) GetSetting(key string) (string, error) {
	if s.memSettings != nil {
		if v, ok := s.memSettings[key]; ok {
			return v, nil
		}
	}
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

// SetSetting upserts a setting key/value pair (in-memory only for scoped experiment views).
func (s *SQLiteStore) SetSetting(key, value string) error {
	if s.experimentID != nil && s.memSettings != nil {
		s.memSettings[key] = value
		return nil
	}
	_, err := s.db.Exec(
		`INSERT INTO settings (key, value, updated_at) VALUES (?, ?, CURRENT_TIMESTAMP)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = CURRENT_TIMESTAMP`,
		key, value,
	)
	return err
}

// GetAllSettings returns all persisted settings as a map.
func (s *SQLiteStore) GetAllSettings() (map[string]string, error) {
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
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for k, v := range s.memSettings {
		out[k] = v
	}
	return out, nil
}

// --- Broker Accounts CRUD ---

const brokerAccountSelectCols = `id, name, provider, env, account_id, token, risk_policy_json, created_at, updated_at`

func scanBrokerAccount(sc rowScanner) (BrokerAccountRecord, error) {
	var (
		rec            BrokerAccountRecord
		riskPolicyJSON string
		updatedAt      sql.NullString
	)
	err := sc.Scan(
		&rec.ID, &rec.Name, &rec.Provider, &rec.Env, &rec.AccountID, &rec.Token,
		&riskPolicyJSON, &rec.CreatedAt, &updatedAt,
	)
	if err != nil {
		return BrokerAccountRecord{}, err
	}
	rec.TokenSet = strings.TrimSpace(rec.Token) != ""
	if strings.TrimSpace(riskPolicyJSON) != "" {
		_ = json.Unmarshal([]byte(riskPolicyJSON), &rec.RiskPolicy)
	}
	if updatedAt.Valid {
		rec.UpdatedAt = updatedAt.String
	} else {
		rec.UpdatedAt = rec.CreatedAt
	}
	return rec, nil
}

// ListBrokerAccounts returns all configured broker accounts ordered by ID ascending.
func (s *SQLiteStore) ListBrokerAccounts() ([]BrokerAccountRecord, error) {
	if s.experimentID != nil {
		return []BrokerAccountRecord{}, nil
	}
	rows, err := s.db.Query(`SELECT ` + brokerAccountSelectCols + ` FROM broker_accounts ORDER BY id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []BrokerAccountRecord{}
	for rows.Next() {
		rec, err := scanBrokerAccount(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

// GetBrokerAccount returns a broker account by ID, or nil if not found.
func (s *SQLiteStore) GetBrokerAccount(id int64) (*BrokerAccountRecord, error) {
	if s.experimentID != nil {
		return nil, nil
	}
	row := s.db.QueryRow(`SELECT `+brokerAccountSelectCols+` FROM broker_accounts WHERE id = ?`, id)
	rec, err := scanBrokerAccount(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &rec, nil
}

// CreateBrokerAccount inserts a new broker account.
func (s *SQLiteStore) CreateBrokerAccount(a BrokerAccountRecord) (BrokerAccountRecord, error) {
	provider := strings.ToLower(strings.TrimSpace(a.Provider))
	if provider == "" {
		provider = "alpaca"
	}
	env := strings.ToLower(strings.TrimSpace(a.Env))
	if env != "production" {
		env = "sandbox"
	}

	riskBytes, _ := json.Marshal(a.RiskPolicy)

	res, err := s.db.Exec(
		`INSERT INTO broker_accounts (name, provider, env, account_id, token, risk_policy_json, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)`,
		strings.TrimSpace(a.Name), provider, env, strings.TrimSpace(a.AccountID), strings.TrimSpace(a.Token), string(riskBytes),
	)
	if err != nil {
		return BrokerAccountRecord{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return BrokerAccountRecord{}, err
	}
	created, err := s.GetBrokerAccount(id)
	if err != nil {
		return BrokerAccountRecord{}, err
	}
	if created == nil {
		return BrokerAccountRecord{}, fmt.Errorf("created broker account %d not found", id)
	}
	return *created, nil
}

// UpdateBrokerAccount updates a broker account, preserving existing token if blank.
func (s *SQLiteStore) UpdateBrokerAccount(a BrokerAccountRecord) (BrokerAccountRecord, error) {
	existing, err := s.GetBrokerAccount(a.ID)
	if err != nil {
		return BrokerAccountRecord{}, err
	}
	if existing == nil {
		return BrokerAccountRecord{}, ErrNotFound
	}

	tok := strings.TrimSpace(a.Token)
	if tok == "" {
		tok = existing.Token
	}
	provider := strings.ToLower(strings.TrimSpace(a.Provider))
	if provider == "" {
		provider = "alpaca"
	}
	env := strings.ToLower(strings.TrimSpace(a.Env))
	if env != "production" {
		env = "sandbox"
	}

	riskBytes, _ := json.Marshal(a.RiskPolicy)

	if _, err := s.db.Exec(
		`UPDATE broker_accounts SET
			name = ?, provider = ?, env = ?, account_id = ?, token = ?, risk_policy_json = ?, updated_at = CURRENT_TIMESTAMP
		 WHERE id = ?`,
		strings.TrimSpace(a.Name), provider, env, strings.TrimSpace(a.AccountID), tok, string(riskBytes), a.ID,
	); err != nil {
		return BrokerAccountRecord{}, err
	}

	updated, err := s.GetBrokerAccount(a.ID)
	if err != nil {
		return BrokerAccountRecord{}, err
	}
	if updated == nil {
		return BrokerAccountRecord{}, ErrNotFound
	}
	return *updated, nil
}

// DeleteBrokerAccount deletes a broker account, cleans up its account_strategies and account_scan_runs, and clears market_data_account_id if matched.
func (s *SQLiteStore) DeleteBrokerAccount(id int64) error {
	existing, err := s.GetBrokerAccount(id)
	if err != nil {
		return err
	}
	if existing == nil {
		return ErrNotFound
	}

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.Exec(`DELETE FROM account_strategies WHERE broker_account_id = ?`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM account_scan_runs WHERE broker_account_id = ?`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM settings WHERE key = ? AND value = ?`, KeyMarketDataAccountID, fmt.Sprintf("%d", id)); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM broker_accounts WHERE id = ?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

// --- Account Strategies CRUD ---

const accountStrategySelectSQL = `SELECT
	a.broker_account_id, COALESCE(ba.name, ''), COALESCE(ba.env, ''),
	a.strategy_id, COALESCE(st.name, ''), COALESCE(st.structure, ''),
	a.mode, a.enabled, a.position, a.created_at, a.updated_at
FROM account_strategies a
LEFT JOIN broker_accounts ba ON ba.id = a.broker_account_id
LEFT JOIN strategies st ON st.id = a.strategy_id`

func scanAccountStrategy(sc rowScanner) (AccountStrategyRecord, error) {
	var (
		rec       AccountStrategyRecord
		enabled   int
		updatedAt sql.NullString
	)
	err := sc.Scan(
		&rec.BrokerAccountID, &rec.BrokerAccountName, &rec.BrokerAccountEnv,
		&rec.StrategyID, &rec.StrategyName, &rec.StrategyStructure,
		&rec.Mode, &enabled, &rec.Position, &rec.CreatedAt, &updatedAt,
	)
	if err != nil {
		return AccountStrategyRecord{}, err
	}
	rec.Enabled = enabled != 0
	rec.CreatedAt = normalizeTimestampRFC3339(rec.CreatedAt)
	if updatedAt.Valid {
		rec.UpdatedAt = normalizeTimestampRFC3339(updatedAt.String)
	} else {
		rec.UpdatedAt = rec.CreatedAt
	}
	return rec, nil
}

// ListAccountStrategies returns account-strategy bindings matching the filter.
func (s *SQLiteStore) ListAccountStrategies(f AccountStrategyFilter) ([]AccountStrategyRecord, error) {
	if s.experimentID != nil {
		return []AccountStrategyRecord{}, nil
	}
	var clauses []string
	var args []any
	if f.BrokerAccountID != nil {
		clauses = append(clauses, "a.broker_account_id = ?")
		args = append(args, *f.BrokerAccountID)
	}
	if f.StrategyID != nil {
		clauses = append(clauses, "a.strategy_id = ?")
		args = append(args, *f.StrategyID)
	}
	if mode := strings.ToLower(strings.TrimSpace(f.Mode)); mode != "" {
		clauses = append(clauses, "LOWER(a.mode) = ?")
		args = append(args, mode)
	}
	if f.Enabled != nil {
		clauses = append(clauses, "a.enabled = ?")
		args = append(args, boolToInt(*f.Enabled))
	}
	query := accountStrategySelectSQL
	if len(clauses) > 0 {
		query += " WHERE " + strings.Join(clauses, " AND ")
	}
	query += " ORDER BY a.broker_account_id ASC, a.position ASC, a.strategy_id ASC"

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []AccountStrategyRecord{}
	for rows.Next() {
		rec, err := scanAccountStrategy(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

// GetAccountStrategy returns a single account-strategy binding, or nil if not found.
func (s *SQLiteStore) GetAccountStrategy(brokerAccountID, strategyID int64) (*AccountStrategyRecord, error) {
	if s.experimentID != nil {
		return nil, nil
	}
	row := s.db.QueryRow(accountStrategySelectSQL+` WHERE a.broker_account_id = ? AND a.strategy_id = ?`, brokerAccountID, strategyID)
	rec, err := scanAccountStrategy(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &rec, nil
}

// UpsertAccountStrategy inserts or updates an account-strategy binding and returns the persisted record.
func (s *SQLiteStore) UpsertAccountStrategy(r AccountStrategyRecord) (AccountStrategyRecord, error) {
	mode := strings.ToLower(strings.TrimSpace(r.Mode))
	if mode == "" {
		mode = AccountStrategyModeSignalOnly
	}
	nowTS := s.nowUTC()
	_, err := s.db.Exec(
		`INSERT INTO account_strategies (broker_account_id, strategy_id, mode, enabled, position, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(broker_account_id, strategy_id) DO UPDATE SET
			mode = excluded.mode,
			enabled = excluded.enabled,
			position = excluded.position,
			updated_at = excluded.updated_at`,
		r.BrokerAccountID, r.StrategyID, mode, boolToInt(r.Enabled), r.Position, nowTS, nowTS,
	)
	if err != nil {
		return AccountStrategyRecord{}, err
	}
	saved, err := s.GetAccountStrategy(r.BrokerAccountID, r.StrategyID)
	if err != nil {
		return AccountStrategyRecord{}, err
	}
	if saved == nil {
		return AccountStrategyRecord{}, fmt.Errorf("upserted account_strategy (%d, %d) not found", r.BrokerAccountID, r.StrategyID)
	}
	return *saved, nil
}

// DeleteAccountStrategy detaches a strategy from a broker account.
func (s *SQLiteStore) DeleteAccountStrategy(brokerAccountID, strategyID int64) error {
	res, err := s.db.Exec(`DELETE FROM account_strategies WHERE broker_account_id = ? AND strategy_id = ?`, brokerAccountID, strategyID)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// --- Strategies CRUD ---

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

type rowScanner interface {
	Scan(dest ...any) error
}

// NormalizeStrategyRecord applies standard default values and field normalization
// to a StrategyRecord without persisting it.
func NormalizeStrategyRecord(r StrategyRecord) StrategyRecord {
	normalizeStrategyDefaults(&r)
	return r
}

func normalizeStrategyDefaults(r *StrategyRecord) {
	r.Spec = engine.NormalizeSpec(r.Spec)
	r.Spec.Schedule.FixedTimes = NormalizeClockHHMMList(r.Spec.Schedule.FixedTimes)
	if len(r.Spec.Legs) > 0 {
		r.Structure = r.Spec.InferStructure()
	} else if strings.TrimSpace(r.Structure) == "" {
		r.Structure = "custom"
	}
	if r.Spec.MaxOpenPositions < 0 {
		r.Spec.MaxOpenPositions = 0
	}
}

// NormalizeScheduleMode normalizes a strategy schedule mode to "interval" or "fixed_times".
func NormalizeScheduleMode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "interval":
		return "interval"
	default:
		return "fixed_times"
	}
}

// NormalizeClockHHMMList normalizes, deduplicates, and sorts a list of HH:MM clock strings.
func NormalizeClockHHMMList(times []string) []string {
	seen := make(map[string]struct{}, len(times))
	out := make([]string, 0, len(times))
	for _, raw := range times {
		norm := NormalizeClockHHMM(raw)
		if norm == "" {
			continue
		}
		if _, ok := seen[norm]; ok {
			continue
		}
		seen[norm] = struct{}{}
		out = append(out, norm)
	}
	sort.Strings(out)
	return out
}

// ParseClockHHMM parses a 24-hour "HH:MM" clock string (00:00..23:59).
func ParseClockHHMM(raw string) (hour int, minute int, ok bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, 0, false
	}
	parts := strings.Split(s, ":")
	if len(parts) != 2 || len(parts[0]) == 0 || len(parts[0]) > 2 || len(parts[1]) != 2 {
		return 0, 0, false
	}
	h, err1 := strconv.Atoi(parts[0])
	m, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, 0, false
	}
	return h, m, true
}

// NormalizeClockHHMM returns a zero-padded "HH:MM" string if valid, or "" otherwise.
func NormalizeClockHHMM(raw string) string {
	h, m, ok := ParseClockHHMM(raw)
	if !ok {
		return ""
	}
	return fmt.Sprintf("%02d:%02d", h, m)
}

// NormalizeORBFilter normalizes an ORB directional filter mode to "", "breakout_up", "breakout_down", or "inside_range".
func NormalizeORBFilter(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "breakout_up":
		return "breakout_up"
	case "breakout_down":
		return "breakout_down"
	case "inside_range":
		return "inside_range"
	default:
		return ""
	}
}

// strategySpecPayload holds the strategy specification serialized into strategies.spec_json.
type strategySpecPayload struct {
	Spec engine.StrategySpec `json:"spec"`
}

func marshalStrategySpec(r StrategyRecord) (string, error) {
	b, err := json.Marshal(strategySpecPayload{
		Spec: r.Spec,
	})
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func applyStrategySpecJSON(r *StrategyRecord, raw string) error {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var p strategySpecPayload
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		return err
	}
	r.Spec = p.Spec
	return nil
}

func scanStrategy(sc rowScanner) (StrategyRecord, error) {
	var (
		r         StrategyRecord
		specJSON  string
		updatedAt sql.NullString
	)
	err := sc.Scan(
		&r.ID, &r.Name, &r.Structure, &specJSON,
		&r.CreatedAt, &updatedAt,
	)
	if err != nil {
		return StrategyRecord{}, err
	}
	if err := applyStrategySpecJSON(&r, specJSON); err != nil {
		return StrategyRecord{}, fmt.Errorf("unmarshal strategy %d spec_json: %w", r.ID, err)
	}
	normalizeStrategyDefaults(&r)
	if updatedAt.Valid {
		r.UpdatedAt = updatedAt.String
	} else {
		r.UpdatedAt = r.CreatedAt
	}
	return r, nil
}

const strategySelectCols = `id, name, structure, spec_json, created_at, updated_at`

// ListStrategies returns all configured strategies ordered by ID ascending.
func (s *SQLiteStore) ListStrategies() ([]StrategyRecord, error) {
	if s.overrideStrategies != nil {
		out := make([]StrategyRecord, len(s.overrideStrategies))
		copy(out, s.overrideStrategies)
		return out, nil
	}
	rows, err := s.db.Query(`SELECT ` + strategySelectCols + ` FROM strategies ORDER BY id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []StrategyRecord{}
	for rows.Next() {
		r, err := scanStrategy(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// GetStrategy returns a strategy by ID, or nil if not found.
func (s *SQLiteStore) GetStrategy(id int64) (*StrategyRecord, error) {
	if s.overrideStrategies != nil {
		for _, st := range s.overrideStrategies {
			if st.ID == id {
				cp := st
				return &cp, nil
			}
		}
		return nil, nil
	}
	row := s.db.QueryRow(`SELECT `+strategySelectCols+` FROM strategies WHERE id = ?`, id)
	r, err := scanStrategy(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// CreateStrategy inserts a new strategy and returns the persisted record.
func (s *SQLiteStore) CreateStrategy(r StrategyRecord) (StrategyRecord, error) {
	normalizeStrategyDefaults(&r)
	specJSON, err := marshalStrategySpec(r)
	if err != nil {
		return StrategyRecord{}, err
	}
	res, err := s.db.Exec(
		`INSERT INTO strategies (
			name, structure, spec_json, updated_at
		) VALUES (?, ?, ?, CURRENT_TIMESTAMP)`,
		r.Name, r.Structure, specJSON,
	)
	if err != nil {
		return StrategyRecord{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return StrategyRecord{}, err
	}
	created, err := s.GetStrategy(id)
	if err != nil {
		return StrategyRecord{}, err
	}
	if created == nil {
		return StrategyRecord{}, fmt.Errorf("created strategy %d not found", id)
	}
	return *created, nil
}

// UpdateStrategy updates an existing strategy and returns the persisted record.
func (s *SQLiteStore) UpdateStrategy(r StrategyRecord) (StrategyRecord, error) {
	normalizeStrategyDefaults(&r)
	specJSON, err := marshalStrategySpec(r)
	if err != nil {
		return StrategyRecord{}, err
	}
	res, err := s.db.Exec(
		`UPDATE strategies SET
			name = ?, structure = ?, spec_json = ?,
			updated_at = CURRENT_TIMESTAMP
		WHERE id = ?`,
		r.Name, r.Structure, specJSON,
		r.ID,
	)
	if err != nil {
		return StrategyRecord{}, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return StrategyRecord{}, err
	}
	if n == 0 {
		return StrategyRecord{}, ErrNotFound
	}
	updated, err := s.GetStrategy(r.ID)
	if err != nil {
		return StrategyRecord{}, err
	}
	if updated == nil {
		return StrategyRecord{}, ErrNotFound
	}
	return *updated, nil
}

// DeleteStrategy deletes a strategy and unlinks it from account_strategies while preserving
// broker_accounts, account_scan_runs, scan_runs, signals, trade_orders, and trade_groups.
func (s *SQLiteStore) DeleteStrategy(id int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.Exec(`DELETE FROM account_strategies WHERE strategy_id = ?`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM strategies WHERE id = ?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

// --- ScanRuns CRUD ---

const scanRunSelectCols = `sr.id, sr.trigger_type, sr.strategy_id, COALESCE(st.name, ''), sr.mode, sr.status, sr.signal_count, sr.order_count, sr.error_msg, sr.diagnostics_json, sr.started_at, sr.finished_at`

func scanScanRun(sc rowScanner) (ScanRunRecord, error) {
	var (
		sr         ScanRunRecord
		strategyID sql.NullInt64
		finishedAt sql.NullString
	)
	err := sc.Scan(
		&sr.ID, &sr.TriggerType, &strategyID, &sr.StrategyName, &sr.Mode, &sr.Status,
		&sr.SignalCount, &sr.OrderCount, &sr.ErrorMsg, &sr.DiagnosticsJSON, &sr.StartedAt, &finishedAt,
	)
	if err != nil {
		return ScanRunRecord{}, err
	}
	if strategyID.Valid {
		v := strategyID.Int64
		sr.StrategyID = &v
	}
	if finishedAt.Valid {
		v := normalizeTimestampRFC3339(finishedAt.String)
		sr.FinishedAt = &v
	}
	sr.StartedAt = normalizeTimestampRFC3339(sr.StartedAt)
	return sr, nil
}

// CreateScanRun inserts a new running scan run record.
func (s *SQLiteStore) CreateScanRun(triggerType string, strategyID *int64, mode string) (ScanRunRecord, error) {
	var stratArg any
	if strategyID != nil {
		stratArg = *strategyID
	}
	res, err := s.db.Exec(
		`INSERT INTO scan_runs (experiment_id, trigger_type, strategy_id, mode, status, started_at) VALUES (?, ?, ?, ?, 'running', ?)`,
		s.expIDArg(), triggerType, stratArg, mode, s.nowUTC(),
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
func (s *SQLiteStore) FinishScanRun(id int64, status string, signalCount int, orderCount int, errMsg string) error {
	_, err := s.db.Exec(
		`UPDATE scan_runs SET status = ?, signal_count = ?, order_count = ?, error_msg = ?, finished_at = ? WHERE id = ?`,
		status, signalCount, orderCount, errMsg, s.nowUTC(), id,
	)
	return err
}

// SaveScanRunDiagnostics persists structured filter/risk diagnostic JSON for a scan run.
func (s *SQLiteStore) SaveScanRunDiagnostics(id int64, diagnosticsJSON string) error {
	if strings.TrimSpace(diagnosticsJSON) == "" {
		diagnosticsJSON = "{}"
	}
	_, err := s.db.Exec(`UPDATE scan_runs SET diagnostics_json = ? WHERE id = ?`, diagnosticsJSON, id)
	return err
}

// ListScanRuns returns recent scan runs ordered newest first.
func (s *SQLiteStore) ListScanRuns(limit int) ([]ScanRunRecord, error) {
	if limit <= 0 {
		limit = 50
	}
	whereExp, expArgs := s.expWhere("sr.experiment_id")
	args := append(expArgs, limit)
	rows, err := s.db.Query(
		`SELECT `+scanRunSelectCols+`
		 FROM scan_runs sr
		 LEFT JOIN strategies st ON st.id = sr.strategy_id
		 WHERE `+whereExp+`
		 ORDER BY sr.id DESC LIMIT ?`,
		args...,
	)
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

// QueryExperimentTimelineRuns pushes timeline filtering, sorting, counting, and pagination
// over an experiment's scan_runs down to SQLite without loading signals or equity curves.
func (s *SQLiteStore) QueryExperimentTimelineRuns(experimentID int64, q ExperimentTimelineRunQuery) ([]ScanRunRecord, int, int, error) {
	if experimentID <= 0 {
		return []ScanRunRecord{}, 0, 0, nil
	}
	var totalAll int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM scan_runs WHERE experiment_id = ?`, experimentID).Scan(&totalAll); err != nil {
		return nil, 0, 0, err
	}
	if totalAll == 0 {
		return []ScanRunRecord{}, 0, 0, nil
	}

	filter := strings.ToLower(strings.TrimSpace(q.Filter))
	sortBy := strings.ToLower(strings.TrimSpace(q.SortBy))
	sortDir := strings.ToLower(strings.TrimSpace(q.SortDir))
	if sortDir != "asc" && sortDir != "desc" {
		if sortBy == "" || sortBy == "time" {
			sortDir = "asc"
		} else {
			sortDir = "desc"
		}
	}
	dirSQL := "ASC"
	if sortDir == "desc" {
		dirSQL = "DESC"
	}

	var reasonFilter string
	switch filter {
	case "take_profit", "stop_loss", "trailing_stop", "breakeven", "underlying_breach",
		"delta_exit", "time_exit", "dte_exit", "expired", "assigned":
		reasonFilter = filter
	}

	cteArgs := make([]any, 0, 4)
	reasonExpr := "0"
	if reasonFilter != "" {
		reasonExpr = `SUM(CASE WHEN tg.id IS NOT NULL AND (
			CASE
				WHEN LOWER(TRIM(tg.status)) NOT IN ('closed', 'expired', 'assigned') THEN 'open'
				WHEN TRIM(COALESCE(tg.close_reason, '')) != '' THEN LOWER(TRIM(tg.close_reason))
				ELSE LOWER(TRIM(tg.status))
			END
		) = ? THEN 1 ELSE 0 END)`
		cteArgs = append(cteArgs, reasonFilter)
	}

	tgIDExpr := "0"
	if q.TradeGroupID > 0 {
		tgIDExpr = `SUM(CASE WHEN tg.id = ? THEN 1 ELSE 0 END)`
		cteArgs = append(cteArgs, q.TradeGroupID)
	}

	stratTgExpr := "0"
	if q.StrategyID != nil {
		stratTgExpr = `SUM(CASE WHEN tg.strategy_id = ? THEN 1 ELSE 0 END)`
		cteArgs = append(cteArgs, *q.StrategyID)
	}

	cteArgs = append(cteArgs, experimentID)

	cteSQL := `WITH run_stats AS (
		SELECT
			sr.id AS run_id,
			sr.strategy_id AS run_strategy_id,
			COUNT(tg.id) AS tg_count,
			SUM(CASE WHEN o.id IS NOT NULL AND LOWER(TRIM(o.status)) IN ('canceled', 'expired', 'rejected') THEN 1 ELSE 0 END) AS missed_order_count,
			COALESCE(SUM(CASE WHEN tg.id IS NOT NULL THEN tg.realized_pl ELSE 0.0 END), 0.0) AS sum_pl,
			COALESCE(AVG(
				CASE WHEN tg.id IS NOT NULL THEN
					CASE WHEN ABS(tg.entry_credit) * tg.open_quantity * 100.0 > 0
						THEN tg.realized_pl / (ABS(tg.entry_credit) * tg.open_quantity * 100.0)
						ELSE 0.0
					END
				ELSE NULL END
			), 0.0) AS avg_pl_pct,
			COALESCE(MAX(
				CASE WHEN tg.id IS NOT NULL AND tg.closed_at IS NOT NULL AND tg.closed_at != ''
					AND julianday(tg.closed_at) >= julianday(tg.opened_at)
					THEN ROUND((julianday(tg.closed_at) - julianday(tg.opened_at)) * 1440.0, 1)
				ELSE 0.0 END
			), 0.0) AS max_hold_min,
			` + reasonExpr + ` AS reason_match_count,
			` + tgIDExpr + ` AS tg_id_match_count,
			` + stratTgExpr + ` AS strat_tg_match_count
		FROM scan_runs sr
		LEFT JOIN trade_orders o
			ON o.experiment_id = sr.experiment_id
		   AND o.run_id = sr.id
		   AND LOWER(TRIM(COALESCE(o.order_intent, ''))) != 'close'
		LEFT JOIN trade_groups tg
			ON tg.experiment_id = sr.experiment_id
		   AND tg.open_order_id = o.id
		WHERE sr.experiment_id = ?
		GROUP BY sr.id
	)`

	whereClauses := []string{}
	whereArgs := []any{}
	if q.TradeGroupID > 0 {
		whereClauses = append(whereClauses, "rs.tg_id_match_count > 0")
	} else {
		if q.StrategyID != nil {
			whereClauses = append(whereClauses, "(rs.run_strategy_id = ? OR rs.strat_tg_match_count > 0)")
			whereArgs = append(whereArgs, *q.StrategyID)
		}
		switch filter {
		case "", "all":
			// no extra filter
		case "filled":
			whereClauses = append(whereClauses, "rs.tg_count > 0")
		case "missed":
			whereClauses = append(whereClauses, "rs.tg_count = 0 AND rs.missed_order_count > 0")
		case "winners":
			whereClauses = append(whereClauses, "rs.tg_count > 0 AND rs.sum_pl > 0")
		case "losers":
			whereClauses = append(whereClauses, "rs.tg_count > 0 AND rs.sum_pl < 0")
		default:
			if reasonFilter != "" {
				whereClauses = append(whereClauses, "rs.reason_match_count > 0")
			}
		}
	}

	whereSQL := ""
	if len(whereClauses) > 0 {
		whereSQL = " WHERE " + strings.Join(whereClauses, " AND ")
	}

	countArgs := append(append([]any{}, cteArgs...), whereArgs...)
	var total int
	if err := s.db.QueryRow(cteSQL+` SELECT COUNT(*) FROM run_stats rs`+whereSQL, countArgs...).Scan(&total); err != nil {
		return nil, 0, 0, err
	}
	if total == 0 {
		return []ScanRunRecord{}, 0, totalAll, nil
	}

	orderSQL := "rs.run_id " + dirSQL
	switch sortBy {
	case "realized_pl":
		orderSQL = "rs.sum_pl " + dirSQL + ", rs.run_id " + dirSQL
	case "pl_pct":
		orderSQL = "rs.avg_pl_pct " + dirSQL + ", rs.run_id " + dirSQL
	case "hold_minutes":
		orderSQL = "rs.max_hold_min " + dirSQL + ", rs.run_id " + dirSQL
	}

	dataArgs := append(append([]any{}, cteArgs...), whereArgs...)
	dataSQL := cteSQL + `
		SELECT ` + scanRunSelectCols + `
		FROM run_stats rs
		INNER JOIN scan_runs sr ON sr.id = rs.run_id
		LEFT JOIN strategies st ON st.id = sr.strategy_id` +
		whereSQL + `
		ORDER BY ` + orderSQL
	if q.Limit > 0 {
		dataSQL += ` LIMIT ?`
		dataArgs = append(dataArgs, q.Limit)
		if q.Offset > 0 {
			dataSQL += ` OFFSET ?`
			dataArgs = append(dataArgs, q.Offset)
		}
	}

	rows, err := s.db.Query(dataSQL, dataArgs...)
	if err != nil {
		return nil, 0, 0, err
	}
	defer rows.Close()

	out := []ScanRunRecord{}
	for rows.Next() {
		sr, err := scanScanRun(rows)
		if err != nil {
			return nil, 0, 0, err
		}
		out = append(out, sr)
	}
	return out, total, totalAll, rows.Err()
}

// RecordAccountScanRuns records that the given scan run was delivered to each brokerAccountID.
func (s *SQLiteStore) RecordAccountScanRuns(runID int64, strategyName string, brokerAccountIDs []int64) error {
	if runID <= 0 || len(brokerAccountIDs) == 0 {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	stmt, err := tx.Prepare(`INSERT OR IGNORE INTO account_scan_runs (broker_account_id, run_id, strategy_name) VALUES (?, ?, ?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	name := strings.TrimSpace(strategyName)
	seen := make(map[int64]bool, len(brokerAccountIDs))
	for _, accID := range brokerAccountIDs {
		if accID <= 0 || seen[accID] {
			continue
		}
		seen[accID] = true
		if _, err := stmt.Exec(accID, runID, name); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ListScanRunsForAccount returns recent scan runs delivered to a specific broker account, newest first.
func (s *SQLiteStore) ListScanRunsForAccount(brokerAccountID int64, limit int) ([]ScanRunRecord, error) {
	if limit <= 0 {
		limit = 50
	}
	whereExp, expArgs := s.expWhere("sr.experiment_id")
	args := make([]any, 0, len(expArgs)+2)
	args = append(args, brokerAccountID)
	args = append(args, expArgs...)
	args = append(args, limit)
	rows, err := s.db.Query(
		`SELECT sr.id, sr.trigger_type, sr.strategy_id, COALESCE(NULLIF(asr.strategy_name, ''), st.name, ''), sr.mode, sr.status, sr.signal_count, sr.order_count, sr.error_msg, sr.diagnostics_json, sr.started_at, sr.finished_at
		 FROM scan_runs sr
		 INNER JOIN account_scan_runs asr ON asr.run_id = sr.id
		 LEFT JOIN strategies st ON st.id = sr.strategy_id
		 WHERE asr.broker_account_id = ? AND `+whereExp+`
		 ORDER BY sr.id DESC LIMIT ?`,
		args...,
	)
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
func (s *SQLiteStore) GetLatestCompletedScanRun() (*ScanRunRecord, error) {
	whereExp, expArgs := s.expWhere("sr.experiment_id")
	row := s.db.QueryRow(
		`SELECT `+scanRunSelectCols+`
		 FROM scan_runs sr
		 LEFT JOIN strategies st ON st.id = sr.strategy_id
		 WHERE `+whereExp+` AND sr.status = 'completed'
		 ORDER BY sr.id DESC LIMIT 1`,
		expArgs...,
	)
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
func (s *SQLiteStore) GetScanRun(id int64) (*ScanRunRecord, error) {
	row := s.db.QueryRow(
		`SELECT `+scanRunSelectCols+`
		 FROM scan_runs sr
		 LEFT JOIN strategies st ON st.id = sr.strategy_id
		 WHERE sr.id = ?`,
		id,
	)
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

// SaveScanSignals transactionally inserts signals (including legs_json) for a scan run.
func (s *SQLiteStore) SaveScanSignals(runID int64, signals []SignalRecord) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() {
		_ = tx.Rollback()
	}()

	sigStmt, err := tx.Prepare(`
		INSERT INTO signals (
			experiment_id, strategy_id, run_id, symbol, contract_symbol, underlying_price, structure,
			strike, expiration, dte, delta, premium, annual_return, pop,
			net_credit, max_profit, max_loss, collateral, breakevens_json, legs_json,
			net_delta, net_theta, sufficient_bp, pricing_mode, cost_basis, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer sigStmt.Close()

	nowTS := s.nowUTC()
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

		legs := make([]SignalLegRecord, len(sig.Legs))
		for i, leg := range sig.Legs {
			if leg.LegIndex == 0 && i > 0 {
				leg.LegIndex = i
			}
			if leg.Quantity <= 0 {
				leg.Quantity = 1
			}
			legs[i] = leg
		}
		legsBytes, err := json.Marshal(legs)
		if err != nil {
			return fmt.Errorf("marshal signal legs: %w", err)
		}

		var stratArg any
		if sig.StrategyID != nil {
			stratArg = *sig.StrategyID
		}

		if _, err := sigStmt.Exec(
			s.expIDArg(), stratArg, runID, strings.ToUpper(strings.TrimSpace(sig.Symbol)), contractSym, sig.UnderlyingPrice, sig.Structure,
			strike, sig.Expiration, sig.DTE, delta, premium, sig.AnnualReturn, sig.POP,
			sig.NetCredit, sig.MaxProfit, sig.MaxLoss, sig.Collateral, string(beBytes), string(legsBytes),
			sig.NetDelta, sig.NetTheta, boolToInt(sig.SufficientBP), pricingMode, sig.CostBasis, nowTS,
		); err != nil {
			return fmt.Errorf("insert signal: %w", err)
		}
	}

	return tx.Commit()
}

const signalSelectColsBase = `s.id, s.strategy_id, s.run_id, s.symbol, s.contract_symbol, s.underlying_price, s.structure,
	s.strike, s.expiration, s.dte, s.delta, s.premium, s.annual_return, s.pop,
	s.net_credit, s.max_profit, s.max_loss, s.collateral, s.breakevens_json, s.legs_json,
	s.net_delta, s.net_theta, s.sufficient_bp, s.pricing_mode, s.cost_basis, s.created_at`

func scanSignal(sc rowScanner) (SignalRecord, error) {
	var (
		sig          SignalRecord
		strategyID   sql.NullInt64
		runID        sql.NullInt64
		beJSON       string
		legsJSON     string
		sufficientBP int
	)
	err := sc.Scan(
		&sig.ID, &strategyID, &runID, &sig.Symbol, &sig.ContractSymbol, &sig.UnderlyingPrice, &sig.Structure,
		&sig.Strike, &sig.Expiration, &sig.DTE, &sig.Delta, &sig.Premium, &sig.AnnualReturn, &sig.POP,
		&sig.NetCredit, &sig.MaxProfit, &sig.MaxLoss, &sig.Collateral, &beJSON, &legsJSON,
		&sig.NetDelta, &sig.NetTheta, &sufficientBP, &sig.PricingMode, &sig.CostBasis, &sig.CreatedAt,
		&sig.StrategyName,
	)
	if err != nil {
		return SignalRecord{}, err
	}
	if strategyID.Valid {
		v := strategyID.Int64
		sig.StrategyID = &v
	}
	if runID.Valid {
		sig.RunID = runID.Int64
	}
	sig.SufficientBP = sufficientBP != 0
	sig.CreatedAt = normalizeTimestampRFC3339(sig.CreatedAt)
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
	if strings.TrimSpace(legsJSON) != "" {
		if err := json.Unmarshal([]byte(legsJSON), &sig.Legs); err != nil {
			sig.Legs = []SignalLegRecord{}
		}
	}
	if sig.Legs == nil {
		sig.Legs = []SignalLegRecord{}
	}
	return sig, nil
}

func (s *SQLiteStore) buildSignalWhere(f SignalFilter) (string, []string, []any) {
	whereExp, expArgs := s.expWhere("s.experiment_id")
	fromSQL := `signals s`
	clauses := []string{whereExp}
	args := append([]any{}, expArgs...)
	if f.BrokerAccountID != nil {
		fromSQL += ` INNER JOIN account_scan_runs asr ON asr.run_id = s.run_id`
		clauses = append(clauses, "asr.broker_account_id = ?")
		args = append(args, *f.BrokerAccountID)
	}
	if f.RunID != nil {
		clauses = append(clauses, "s.run_id = ?")
		args = append(args, *f.RunID)
	}
	if len(f.RunIDs) > 0 {
		placeholders := make([]string, len(f.RunIDs))
		for i, rid := range f.RunIDs {
			placeholders[i] = "?"
			args = append(args, rid)
		}
		clauses = append(clauses, "s.run_id IN ("+strings.Join(placeholders, ",")+")")
	}
	if f.StrategyID != nil {
		clauses = append(clauses, "s.strategy_id = ?")
		args = append(args, *f.StrategyID)
	}
	if st := strings.TrimSpace(f.Structure); st != "" && !strings.EqualFold(st, "all") {
		clauses = append(clauses, "s.structure = ?")
		args = append(args, st)
	}
	if sym := strings.ToUpper(strings.TrimSpace(f.Symbol)); sym != "" {
		clauses = append(clauses, "UPPER(s.symbol) = ?")
		args = append(args, sym)
	}
	if f.OnlyAffordable {
		clauses = append(clauses, "s.sufficient_bp = 1")
	}
	return fromSQL, clauses, args
}

// CountSignals returns the total number of signals matching the filter.
func (s *SQLiteStore) CountSignals(f SignalFilter) (int, error) {
	fromSQL, clauses, args := s.buildSignalWhere(f)
	query := `SELECT COUNT(*) FROM ` + fromSQL
	if len(clauses) > 0 {
		query += ` WHERE ` + strings.Join(clauses, " AND ")
	}
	var total int
	if err := s.db.QueryRow(query, args...).Scan(&total); err != nil {
		return 0, err
	}
	return total, nil
}

// ListSignals queries signals matching the filter, preserving persisted strategy rank order
// unless SortBy/SortDir is explicitly specified.
func (s *SQLiteStore) ListSignals(f SignalFilter) ([]SignalRecord, error) {
	fromSQL, clauses, args := s.buildSignalWhere(f)

	stratNameExpr := `COALESCE(st.name, '')`
	if f.BrokerAccountID != nil {
		stratNameExpr = `COALESCE(NULLIF(asr.strategy_name, ''), st.name, '')`
	}
	query := `SELECT ` + signalSelectColsBase + `, ` + stratNameExpr + ` FROM ` + fromSQL + ` LEFT JOIN strategies st ON st.id = s.strategy_id`
	if len(clauses) > 0 {
		query += ` WHERE ` + strings.Join(clauses, " AND ")
	}
	sortBy := strings.ToLower(strings.TrimSpace(f.SortBy))
	sortDir := strings.ToLower(strings.TrimSpace(f.SortDir))
	dirSQL := "DESC"
	if sortDir == "asc" {
		dirSQL = "ASC"
	}
	switch sortBy {
	case "annual_return":
		query += ` ORDER BY s.annual_return ` + dirSQL + `, s.id ` + dirSQL
	case "net_credit":
		query += ` ORDER BY s.net_credit ` + dirSQL + `, s.id ` + dirSQL
	case "time":
		query += ` ORDER BY s.id ` + dirSQL
	default:
		if sortDir == "asc" || sortDir == "desc" {
			query += ` ORDER BY s.id ` + dirSQL
		} else if f.RunID != nil {
			query += ` ORDER BY s.id ASC`
		} else {
			query += ` ORDER BY s.run_id DESC, s.id ASC`
		}
	}
	if f.Limit > 0 {
		query += ` LIMIT ?`
		args = append(args, f.Limit)
		if f.Offset > 0 {
			query += ` OFFSET ?`
			args = append(args, f.Offset)
		}
	}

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
	return out, rows.Err()
}

// GetSignalByID returns a single signal by ID, or nil if not found.
func (s *SQLiteStore) GetSignalByID(id int64) (*SignalRecord, error) {
	row := s.db.QueryRow(
		`SELECT `+signalSelectColsBase+`, COALESCE(st.name, '')
		 FROM signals s
		 LEFT JOIN strategies st ON st.id = s.strategy_id
		 WHERE s.id = ?`,
		id,
	)
	sig, err := scanSignal(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &sig, nil
}

// --- Trade Orders & Strategy Performance ---

const tradeOrderSelectCols = `id, strategy_id, strategy_name, broker_account_id, broker_account_name, signal_id, run_id, broker_order_id, client_tag, mode,
	symbol, structure, expiration, legs_json, contract_key, quantity, filled_quantity, order_type, duration,
	limit_price, initial_limit_price, avg_fill_price, collateral, max_profit, max_loss, status, trigger_source,
	order_intent, trade_group_id, error_msg, chase_count, filled_at, created_at, updated_at`

func scanTradeOrder(sc rowScanner) (TradeOrderRecord, error) {
	var (
		rec             TradeOrderRecord
		strategyID      sql.NullInt64
		brokerAccountID sql.NullInt64
		signalID        sql.NullInt64
		runID           sql.NullInt64
		tradeGroupID    sql.NullInt64
		filledAt        sql.NullString
		legsJSON        string
	)
	err := sc.Scan(
		&rec.ID, &strategyID, &rec.StrategyName, &brokerAccountID, &rec.BrokerAccountName, &signalID, &runID, &rec.BrokerOrderID, &rec.ClientTag, &rec.Mode,
		&rec.Symbol, &rec.Structure, &rec.Expiration, &legsJSON, &rec.ContractKey, &rec.Quantity, &rec.FilledQuantity, &rec.OrderType, &rec.Duration,
		&rec.LimitPrice, &rec.InitialLimitPrice, &rec.AvgFillPrice, &rec.Collateral, &rec.MaxProfit, &rec.MaxLoss, &rec.Status, &rec.TriggerSource,
		&rec.OrderIntent, &tradeGroupID, &rec.ErrorMsg, &rec.ChaseCount, &filledAt, &rec.CreatedAt, &rec.UpdatedAt,
	)
	if err != nil {
		return TradeOrderRecord{}, err
	}
	if strategyID.Valid {
		v := strategyID.Int64
		rec.StrategyID = &v
	}
	if brokerAccountID.Valid {
		v := brokerAccountID.Int64
		rec.BrokerAccountID = &v
	}
	if signalID.Valid {
		v := signalID.Int64
		rec.SignalID = &v
	}
	if runID.Valid {
		v := runID.Int64
		rec.RunID = &v
	}
	if tradeGroupID.Valid {
		v := tradeGroupID.Int64
		rec.TradeGroupID = &v
	}
	if filledAt.Valid {
		v := normalizeTimestampRFC3339(filledAt.String)
		rec.FilledAt = &v
	}
	rec.CreatedAt = normalizeTimestampRFC3339(rec.CreatedAt)
	rec.UpdatedAt = normalizeTimestampRFC3339(rec.UpdatedAt)
	rec.Legs = []SignalLegRecord{}
	if strings.TrimSpace(legsJSON) != "" {
		if err := json.Unmarshal([]byte(legsJSON), &rec.Legs); err != nil {
			rec.Legs = []SignalLegRecord{}
		}
	}
	if rec.Legs == nil {
		rec.Legs = []SignalLegRecord{}
	}
	return rec, nil
}

// CreateTradeOrder inserts a new trade order record and returns it.
func (s *SQLiteStore) CreateTradeOrder(o TradeOrderRecord) (TradeOrderRecord, error) {
	legs := o.Legs
	if legs == nil {
		legs = []SignalLegRecord{}
	}
	legsBytes, err := json.Marshal(legs)
	if err != nil {
		return TradeOrderRecord{}, fmt.Errorf("marshal order legs: %w", err)
	}
	if o.Quantity <= 0 {
		o.Quantity = 1
	}
	if o.Mode == "" {
		o.Mode = "sandbox"
	}
	if o.Status == "" {
		o.Status = "open"
	}
	if o.TriggerSource == "" {
		o.TriggerSource = "auto"
	}
	if o.OrderIntent == "" {
		o.OrderIntent = "open"
	}
	if o.InitialLimitPrice == 0 && o.LimitPrice > 0 {
		o.InitialLimitPrice = o.LimitPrice
	}

	var stratArg, brokerAccArg, sigArg, runArg, tgArg any
	if o.StrategyID != nil {
		stratArg = *o.StrategyID
	}
	if o.BrokerAccountID != nil {
		brokerAccArg = *o.BrokerAccountID
	}
	if o.SignalID != nil {
		sigArg = *o.SignalID
	}
	if o.RunID != nil {
		runArg = *o.RunID
	}
	if o.TradeGroupID != nil {
		tgArg = *o.TradeGroupID
	}

	nowTS := s.nowUTC()
	res, err := s.db.Exec(
		`INSERT INTO trade_orders (
			experiment_id, strategy_id, strategy_name, broker_account_id, broker_account_name, signal_id, run_id, broker_order_id, client_tag, mode,
			symbol, structure, expiration, legs_json, contract_key, quantity, filled_quantity, order_type, duration,
			limit_price, initial_limit_price, avg_fill_price, collateral, max_profit, max_loss, status, trigger_source,
			order_intent, trade_group_id, error_msg, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		s.expIDArg(), stratArg, o.StrategyName, brokerAccArg, o.BrokerAccountName, sigArg, runArg, o.BrokerOrderID, o.ClientTag, o.Mode,
		strings.ToUpper(strings.TrimSpace(o.Symbol)), o.Structure, o.Expiration, string(legsBytes), o.ContractKey,
		o.Quantity, o.FilledQuantity, o.OrderType, o.Duration, o.LimitPrice, o.InitialLimitPrice, o.AvgFillPrice, o.Collateral, o.MaxProfit, o.MaxLoss,
		o.Status, o.TriggerSource, o.OrderIntent, tgArg, o.ErrorMsg, nowTS, nowTS,
	)
	if err != nil {
		return TradeOrderRecord{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return TradeOrderRecord{}, err
	}
	created, err := s.GetTradeOrder(id)
	if err != nil {
		return TradeOrderRecord{}, err
	}
	if created == nil {
		return TradeOrderRecord{}, fmt.Errorf("created trade order %d not found", id)
	}
	return *created, nil
}

// GetTradeOrder returns a trade order by ID, or nil if not found.
func (s *SQLiteStore) GetTradeOrder(id int64) (*TradeOrderRecord, error) {
	row := s.db.QueryRow(`SELECT `+tradeOrderSelectCols+` FROM trade_orders WHERE id = ?`, id)
	rec, err := scanTradeOrder(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &rec, nil
}

func (s *SQLiteStore) buildTradeOrderWhere(f TradeOrderFilter) ([]string, []any) {
	whereExp, expArgs := s.expWhere("experiment_id")
	clauses := []string{whereExp}
	args := append([]any{}, expArgs...)
	if f.BrokerAccountID != nil {
		clauses = append(clauses, "broker_account_id = ?")
		args = append(args, *f.BrokerAccountID)
	}
	if f.StrategyID != nil {
		clauses = append(clauses, "strategy_id = ?")
		args = append(args, *f.StrategyID)
	}
	if f.TradeGroupID != nil {
		clauses = append(clauses, "trade_group_id = ?")
		args = append(args, *f.TradeGroupID)
	}
	if len(f.TradeGroupIDs) > 0 {
		placeholders := make([]string, len(f.TradeGroupIDs))
		for i, gid := range f.TradeGroupIDs {
			placeholders[i] = "?"
			args = append(args, gid)
		}
		clauses = append(clauses, "trade_group_id IN ("+strings.Join(placeholders, ",")+")")
	}
	if len(f.RunIDs) > 0 {
		placeholders := make([]string, len(f.RunIDs))
		for i, rid := range f.RunIDs {
			placeholders[i] = "?"
			args = append(args, rid)
		}
		clauses = append(clauses, "run_id IN ("+strings.Join(placeholders, ",")+")")
	}
	switch strings.ToLower(strings.TrimSpace(f.OrderIntent)) {
	case "open":
		clauses = append(clauses, "LOWER(TRIM(COALESCE(order_intent, ''))) != 'close'")
	case "close":
		clauses = append(clauses, "LOWER(TRIM(COALESCE(order_intent, ''))) = 'close'")
	}
	if st := strings.ToLower(strings.TrimSpace(f.Status)); st != "" && st != "all" {
		if st == "active" {
			clauses = append(clauses, "LOWER(status) IN "+activeWorkingOrderStatusesSQL)
		} else {
			clauses = append(clauses, "LOWER(status) = ?")
			args = append(args, st)
		}
	}
	if sym := strings.ToUpper(strings.TrimSpace(f.Symbol)); sym != "" {
		clauses = append(clauses, "UPPER(symbol) = ?")
		args = append(args, sym)
	}
	return clauses, args
}

// CountTradeOrders returns the total number of trade orders matching the filter.
func (s *SQLiteStore) CountTradeOrders(f TradeOrderFilter) (int, error) {
	clauses, args := s.buildTradeOrderWhere(f)
	query := `SELECT COUNT(*) FROM trade_orders`
	if len(clauses) > 0 {
		query += ` WHERE ` + strings.Join(clauses, " AND ")
	}
	var total int
	if err := s.db.QueryRow(query, args...).Scan(&total); err != nil {
		return 0, err
	}
	return total, nil
}

// ListTradeOrders returns trade orders matching the filter, newest first by default.
func (s *SQLiteStore) ListTradeOrders(f TradeOrderFilter) ([]TradeOrderRecord, error) {
	clauses, args := s.buildTradeOrderWhere(f)
	limit := f.Limit
	if limit <= 0 {
		limit = 200
	}

	query := `SELECT ` + tradeOrderSelectCols + ` FROM trade_orders`
	if len(clauses) > 0 {
		query += ` WHERE ` + strings.Join(clauses, " AND ")
	}
	dirSQL := "DESC"
	if strings.EqualFold(strings.TrimSpace(f.SortDir), "asc") {
		dirSQL = "ASC"
	}
	query += ` ORDER BY id ` + dirSQL + ` LIMIT ?`
	args = append(args, limit)
	if f.Offset > 0 {
		query += ` OFFSET ?`
		args = append(args, f.Offset)
	}

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []TradeOrderRecord{}
	for rows.Next() {
		rec, err := scanTradeOrder(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

// UpdateTradeOrderStatus updates the status, filled_quantity, avg_fill_price, and error_msg for a trade order.
func (s *SQLiteStore) UpdateTradeOrderStatus(id int64, status string, filledQuantity int, avgFillPrice float64, errMsg string) error {
	nowTS := s.nowUTC()
	if strings.EqualFold(strings.TrimSpace(status), "filled") {
		_, err := s.db.Exec(
			`UPDATE trade_orders SET status = ?, filled_quantity = ?, avg_fill_price = ?, error_msg = ?, filled_at = COALESCE(filled_at, ?), updated_at = ? WHERE id = ?`,
			status, filledQuantity, avgFillPrice, errMsg, nowTS, nowTS, id,
		)
		return err
	}
	_, err := s.db.Exec(
		`UPDATE trade_orders SET status = ?, filled_quantity = ?, avg_fill_price = ?, error_msg = ?, updated_at = ? WHERE id = ?`,
		status, filledQuantity, avgFillPrice, errMsg, nowTS, id,
	)
	return err
}

// UpdateTradeOrderSubmission updates broker_order_id, status, and error_msg after broker submission or orphan reclamation.
func (s *SQLiteStore) UpdateTradeOrderSubmission(id int64, brokerOrderID string, status string, errMsg string) error {
	_, err := s.db.Exec(
		`UPDATE trade_orders SET broker_order_id = ?, status = ?, error_msg = ?, updated_at = ? WHERE id = ?`,
		brokerOrderID, status, errMsg, s.nowUTC(), id,
	)
	return err
}

// UpdateTradeOrderReplacement updates broker_order_id, limit_price, and increments chase_count when a broker replaces an order.
func (s *SQLiteStore) UpdateTradeOrderReplacement(id int64, brokerOrderID string, newLimitPrice float64) error {
	_, err := s.db.Exec(
		`UPDATE trade_orders SET broker_order_id = ?, limit_price = ?, chase_count = chase_count + 1, updated_at = ? WHERE id = ?`,
		brokerOrderID, newLimitPrice, s.nowUTC(), id,
	)
	return err
}

const activeWorkingOrderStatusesSQL = "('submitting', 'pending', 'pending_new', 'open', 'partially_filled', 'pending_cancel', 'accepted', 'new', 'held')"

// CountActiveOrdersForStrategy counts open TradeGroups plus working/unlinked-filled opening orders for a strategy.
func (s *SQLiteStore) CountActiveOrdersForStrategy(strategyID int64, today string) (int, error) {
	tgWhereExp, tgExpArgs := s.expWhere("tg.experiment_id")
	oWhereExp, oExpArgs := s.expWhere("o.experiment_id")
	args := make([]any, 0, len(tgExpArgs)+len(oExpArgs)+5)
	args = append(args, tgExpArgs...)
	args = append(args, strategyID, today)
	args = append(args, oExpArgs...)
	args = append(args, strategyID, today, today)

	var count int
	err := s.db.QueryRow(
		`SELECT (
			SELECT COUNT(*) FROM trade_groups tg
			WHERE `+tgWhereExp+`
			  AND tg.strategy_id = ?
			  AND LOWER(tg.status) = 'open'
			  AND tg.remaining_quantity > 0
			  AND (tg.expiration = '' OR tg.expiration >= ?)
		) + (
			SELECT COUNT(*) FROM trade_orders o
			WHERE `+oWhereExp+`
			  AND o.strategy_id = ?
			  AND LOWER(COALESCE(NULLIF(o.order_intent, ''), 'open')) != 'close'
			  AND (o.expiration = '' OR o.expiration >= ?)
			  AND (
			    (LOWER(o.status) IN `+activeWorkingOrderStatusesSQL+`
			      AND NOT EXISTS (
			        SELECT 1 FROM trade_groups tg
			        WHERE tg.open_order_id = o.id
			          AND LOWER(tg.status) = 'open'
			          AND tg.remaining_quantity > 0
			          AND (tg.expiration = '' OR tg.expiration >= ?)
			      ))
			    OR
			    (LOWER(o.status) = 'filled'
			      AND NOT EXISTS (SELECT 1 FROM trade_groups tg WHERE tg.open_order_id = o.id))
			  )
		)`,
		args...,
	).Scan(&count)
	return count, err
}

// CountActiveOrdersForAccountStrategy counts open TradeGroups plus working/unlinked-filled opening orders
// for a specific strategy within a specific broker account.
func (s *SQLiteStore) CountActiveOrdersForAccountStrategy(brokerAccountID, strategyID int64, today string) (int, error) {
	tgWhereExp, tgExpArgs := s.expWhere("tg.experiment_id")
	oWhereExp, oExpArgs := s.expWhere("o.experiment_id")
	args := make([]any, 0, len(tgExpArgs)+len(oExpArgs)+7)
	args = append(args, tgExpArgs...)
	args = append(args, brokerAccountID, strategyID, today)
	args = append(args, oExpArgs...)
	args = append(args, brokerAccountID, strategyID, today, today)

	var count int
	err := s.db.QueryRow(
		`SELECT (
			SELECT COUNT(*) FROM trade_groups tg
			WHERE `+tgWhereExp+`
			  AND tg.broker_account_id = ?
			  AND tg.strategy_id = ?
			  AND LOWER(tg.status) = 'open'
			  AND tg.remaining_quantity > 0
			  AND (tg.expiration = '' OR tg.expiration >= ?)
		) + (
			SELECT COUNT(*) FROM trade_orders o
			WHERE `+oWhereExp+`
			  AND o.broker_account_id = ?
			  AND o.strategy_id = ?
			  AND LOWER(COALESCE(NULLIF(o.order_intent, ''), 'open')) != 'close'
			  AND (o.expiration = '' OR o.expiration >= ?)
			  AND (
			    (LOWER(o.status) IN `+activeWorkingOrderStatusesSQL+`
			      AND NOT EXISTS (
			        SELECT 1 FROM trade_groups tg
			        WHERE tg.open_order_id = o.id
			          AND LOWER(tg.status) = 'open'
			          AND tg.remaining_quantity > 0
			          AND (tg.expiration = '' OR tg.expiration >= ?)
			      ))
			    OR
			    (LOWER(o.status) = 'filled'
			      AND NOT EXISTS (SELECT 1 FROM trade_groups tg WHERE tg.open_order_id = o.id))
			  )
		)`,
		args...,
	).Scan(&count)
	return count, err
}

// CountActiveOrdersForAccount counts open TradeGroups plus working/unlinked-filled opening orders across all strategies
// belonging to the given brokerAccountID (or all strategies in the scoped experiment if brokerAccountID == nil).
func (s *SQLiteStore) CountActiveOrdersForAccount(brokerAccountID *int64, today string) (int, error) {
	tgWhereExp, tgExpArgs := s.expWhere("tg.experiment_id")
	oWhereExp, oExpArgs := s.expWhere("o.experiment_id")
	tgAccClause := ""
	oAccClause := ""
	args := make([]any, 0, len(tgExpArgs)+len(oExpArgs)+5)
	args = append(args, tgExpArgs...)
	if brokerAccountID != nil {
		tgAccClause = " AND tg.broker_account_id = ?"
		oAccClause = " AND o.broker_account_id = ?"
		args = append(args, *brokerAccountID)
	}
	args = append(args, today)
	args = append(args, oExpArgs...)
	if brokerAccountID != nil {
		args = append(args, *brokerAccountID)
	}
	args = append(args, today, today)

	var count int
	err := s.db.QueryRow(
		`SELECT (
			SELECT COUNT(*) FROM trade_groups tg
			WHERE `+tgWhereExp+tgAccClause+`
			  AND LOWER(tg.status) = 'open'
			  AND tg.remaining_quantity > 0
			  AND (tg.expiration = '' OR tg.expiration >= ?)
		) + (
			SELECT COUNT(*) FROM trade_orders o
			WHERE `+oWhereExp+oAccClause+`
			  AND LOWER(COALESCE(NULLIF(o.order_intent, ''), 'open')) != 'close'
			  AND (o.expiration = '' OR o.expiration >= ?)
			  AND (
			    (LOWER(o.status) IN `+activeWorkingOrderStatusesSQL+`
			      AND NOT EXISTS (
			        SELECT 1 FROM trade_groups tg
			        WHERE tg.open_order_id = o.id
			          AND LOWER(tg.status) = 'open'
			          AND tg.remaining_quantity > 0
			          AND (tg.expiration = '' OR tg.expiration >= ?)
			      ))
			    OR
			    (LOWER(o.status) = 'filled'
			      AND NOT EXISTS (SELECT 1 FROM trade_groups tg WHERE tg.open_order_id = o.id))
			  )
		)`,
		args...,
	).Scan(&count)
	return count, err
}

// CountOpeningOrdersBetween counts opening orders created within [startUTC, endUTC) that are working,
// filled, or had partial fills before cancellation/expiration.
func (s *SQLiteStore) CountOpeningOrdersBetween(brokerAccountID *int64, startUTC, endUTC string) (int, error) {
	whereExp, args := s.expWhere("experiment_id")
	accClause := ""
	if brokerAccountID != nil {
		accClause = " AND broker_account_id = ?"
		args = append(args, *brokerAccountID)
	}
	args = append(args, startUTC, endUTC)
	var count int
	err := s.db.QueryRow(
		`SELECT COUNT(*) FROM trade_orders
		 WHERE `+whereExp+accClause+`
		   AND LOWER(COALESCE(NULLIF(order_intent, ''), 'open')) != 'close'
		   AND (LOWER(status) NOT IN ('rejected', 'canceled', 'cancelled', 'expired', 'error') OR filled_quantity > 0)
		   AND created_at >= ? AND created_at < ?`,
		args...,
	).Scan(&count)
	return count, err
}

// HasActiveOrderForContracts checks whether an open TradeGroup or working opening order already exists for a strategy and contract signature.
func (s *SQLiteStore) HasActiveOrderForContracts(strategyID int64, contractKey string, today string) (bool, error) {
	tgWhereExp, tgExpArgs := s.expWhere("tg.experiment_id")
	oWhereExp, oExpArgs := s.expWhere("o.experiment_id")
	args := make([]any, 0, len(tgExpArgs)+len(oExpArgs)+7)
	args = append(args, tgExpArgs...)
	args = append(args, strategyID, contractKey, today)
	args = append(args, oExpArgs...)
	args = append(args, strategyID, contractKey, today, today)

	var count int
	err := s.db.QueryRow(
		`SELECT (
			SELECT COUNT(*) FROM trade_groups tg
			WHERE `+tgWhereExp+`
			  AND tg.strategy_id = ?
			  AND tg.contract_key = ?
			  AND LOWER(tg.status) = 'open'
			  AND tg.remaining_quantity > 0
			  AND (tg.expiration = '' OR tg.expiration >= ?)
		) + (
			SELECT COUNT(*) FROM trade_orders o
			WHERE `+oWhereExp+`
			  AND o.strategy_id = ?
			  AND o.contract_key = ?
			  AND LOWER(COALESCE(NULLIF(o.order_intent, ''), 'open')) != 'close'
			  AND (o.expiration = '' OR o.expiration >= ?)
			  AND (
			    (LOWER(o.status) IN `+activeWorkingOrderStatusesSQL+`
			      AND NOT EXISTS (
			        SELECT 1 FROM trade_groups tg
			        WHERE tg.open_order_id = o.id
			          AND LOWER(tg.status) = 'open'
			          AND tg.remaining_quantity > 0
			          AND (tg.expiration = '' OR tg.expiration >= ?)
			      ))
			    OR
			    (LOWER(o.status) = 'filled'
			      AND NOT EXISTS (SELECT 1 FROM trade_groups tg WHERE tg.open_order_id = o.id))
			  )
		)`,
		args...,
	).Scan(&count)
	return count > 0, err
}

// HasActiveOrderForAccountStrategyContracts checks whether an open TradeGroup or working opening order
// already exists for a (brokerAccountID, strategyID, contractKey) tuple.
func (s *SQLiteStore) HasActiveOrderForAccountStrategyContracts(brokerAccountID, strategyID int64, contractKey string, today string) (bool, error) {
	tgWhereExp, tgExpArgs := s.expWhere("tg.experiment_id")
	oWhereExp, oExpArgs := s.expWhere("o.experiment_id")
	args := make([]any, 0, len(tgExpArgs)+len(oExpArgs)+9)
	args = append(args, tgExpArgs...)
	args = append(args, brokerAccountID, strategyID, contractKey, today)
	args = append(args, oExpArgs...)
	args = append(args, brokerAccountID, strategyID, contractKey, today, today)

	var count int
	err := s.db.QueryRow(
		`SELECT (
			SELECT COUNT(*) FROM trade_groups tg
			WHERE `+tgWhereExp+`
			  AND tg.broker_account_id = ?
			  AND tg.strategy_id = ?
			  AND tg.contract_key = ?
			  AND LOWER(tg.status) = 'open'
			  AND tg.remaining_quantity > 0
			  AND (tg.expiration = '' OR tg.expiration >= ?)
		) + (
			SELECT COUNT(*) FROM trade_orders o
			WHERE `+oWhereExp+`
			  AND o.broker_account_id = ?
			  AND o.strategy_id = ?
			  AND o.contract_key = ?
			  AND LOWER(COALESCE(NULLIF(o.order_intent, ''), 'open')) != 'close'
			  AND (o.expiration = '' OR o.expiration >= ?)
			  AND (
			    (LOWER(o.status) IN `+activeWorkingOrderStatusesSQL+`
			      AND NOT EXISTS (
			        SELECT 1 FROM trade_groups tg
			        WHERE tg.open_order_id = o.id
			          AND LOWER(tg.status) = 'open'
			          AND tg.remaining_quantity > 0
			          AND (tg.expiration = '' OR tg.expiration >= ?)
			      ))
			    OR
			    (LOWER(o.status) = 'filled'
			      AND NOT EXISTS (SELECT 1 FROM trade_groups tg WHERE tg.open_order_id = o.id))
			  )
		)`,
		args...,
	).Scan(&count)
	return count > 0, err
}

// GetStrategyPerformance aggregates order metrics per strategy directly in SQL without row-limit truncation.
func (s *SQLiteStore) GetStrategyPerformance() ([]StrategyPerformance, error) {
	strategies, err := s.ListStrategies()
	if err != nil {
		return nil, err
	}

	byID := make(map[int64]*StrategyPerformance, len(strategies))
	ordered := make([]*StrategyPerformance, 0, len(strategies))
	for _, st := range strategies {
		perf := &StrategyPerformance{
			StrategyID:   st.ID,
			StrategyName: st.Name,
			Structure:    st.Structure,
		}
		byID[st.ID] = perf
		ordered = append(ordered, perf)
	}

	whereExp, expArgs := s.expWhere("experiment_id")
	query := `SELECT
		strategy_id,
		MAX(strategy_name),
		MAX(structure),
		COUNT(*) AS total_orders,
		SUM(CASE WHEN LOWER(status) = 'filled' THEN 1 ELSE 0 END) AS filled_orders,
		SUM(CASE WHEN LOWER(status) IN ('open', 'pending', 'partially_filled') THEN 1 ELSE 0 END) AS open_orders,
		SUM(CASE WHEN LOWER(status) IN ('rejected', 'error') THEN 1 ELSE 0 END) AS rejected_orders,
		SUM(CASE WHEN LOWER(status) IN ('canceled', 'expired') THEN 1 ELSE 0 END) AS canceled_orders,
		COALESCE(SUM(CASE
			WHEN LOWER(status) = 'filled' AND LOWER(order_intent) != 'close' THEN
				(CASE WHEN avg_fill_price > 0 THEN avg_fill_price WHEN LOWER(order_type) != 'market' THEN limit_price ELSE 0 END) * 100.0 * quantity
			ELSE 0 END), 0) AS credit_collected,
		COALESCE(SUM(CASE
			WHEN LOWER(status) IN ('filled', 'open', 'pending', 'partially_filled') AND LOWER(order_intent) != 'close' THEN collateral
			ELSE 0 END), 0) AS collateral_deployed
	FROM trade_orders
	WHERE ` + whereExp + ` AND strategy_id IS NOT NULL
	GROUP BY strategy_id
	ORDER BY strategy_id ASC`

	rows, err := s.db.Query(query, expArgs...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var (
			stratID         int64
			stratName       sql.NullString
			structure       sql.NullString
			totalOrders     int
			filledOrders    int
			openOrders      int
			rejectedOrders  int
			canceledOrders  int
			creditCollected float64
			collateralDep   float64
		)
		if err := rows.Scan(
			&stratID,
			&stratName,
			&structure,
			&totalOrders,
			&filledOrders,
			&openOrders,
			&rejectedOrders,
			&canceledOrders,
			&creditCollected,
			&collateralDep,
		); err != nil {
			return nil, err
		}
		perf, ok := byID[stratID]
		if !ok {
			perf = &StrategyPerformance{
				StrategyID:   stratID,
				StrategyName: stratName.String,
				Structure:    structure.String,
			}
			byID[stratID] = perf
			ordered = append(ordered, perf)
		}
		perf.TotalOrders = totalOrders
		perf.FilledOrders = filledOrders
		perf.OpenOrders = openOrders
		perf.RejectedOrders = rejectedOrders
		perf.CanceledOrders = canceledOrders
		perf.CreditCollected = creditCollected
		perf.CollateralDeployed = collateralDep
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	out := make([]StrategyPerformance, 0, len(ordered))
	for _, p := range ordered {
		if p.CollateralDeployed > 0 {
			p.EstimatedROC = p.CreditCollected / p.CollateralDeployed
		}
		out = append(out, *p)
	}
	return out, nil
}

// --- Trade Groups (Virtual Sub-Ledger) ---

const tradeGroupSelectCols = `id, broker_account_id, broker_account_name, strategy_id, strategy_name, open_order_id,
	symbol, structure, expiration, legs_json, contract_key, open_quantity, remaining_quantity,
	entry_credit, collateral, realized_pl, peak_profit_frac, status, source, close_reason, notes,
	strategy_spec_json, exit_snapshot_json, opened_at, closed_at, updated_at`

func scanTradeGroup(sc rowScanner) (TradeGroupRecord, error) {
	var (
		rec             TradeGroupRecord
		brokerAccountID sql.NullInt64
		strategyID      sql.NullInt64
		openOrderID     sql.NullInt64
		closedAt        sql.NullString
		legsJSON        string
	)
	err := sc.Scan(
		&rec.ID, &brokerAccountID, &rec.BrokerAccountName, &strategyID, &rec.StrategyName, &openOrderID,
		&rec.Symbol, &rec.Structure, &rec.Expiration, &legsJSON, &rec.ContractKey, &rec.OpenQuantity, &rec.RemainingQuantity,
		&rec.EntryCredit, &rec.Collateral, &rec.RealizedPL, &rec.PeakProfitFrac, &rec.Status, &rec.Source, &rec.CloseReason, &rec.Notes,
		&rec.StrategySpecJSON, &rec.ExitSnapshotJSON, &rec.OpenedAt, &closedAt, &rec.UpdatedAt,
	)
	if err != nil {
		return TradeGroupRecord{}, err
	}
	if brokerAccountID.Valid {
		v := brokerAccountID.Int64
		rec.BrokerAccountID = &v
	}
	if strategyID.Valid {
		v := strategyID.Int64
		rec.StrategyID = &v
	}
	if openOrderID.Valid {
		v := openOrderID.Int64
		rec.OpenOrderID = &v
	}
	if closedAt.Valid {
		v := normalizeTimestampRFC3339(closedAt.String)
		rec.ClosedAt = &v
	}
	rec.OpenedAt = normalizeTimestampRFC3339(rec.OpenedAt)
	rec.UpdatedAt = normalizeTimestampRFC3339(rec.UpdatedAt)
	rec.Legs = []SignalLegRecord{}
	if strings.TrimSpace(legsJSON) != "" {
		if err := json.Unmarshal([]byte(legsJSON), &rec.Legs); err != nil {
			rec.Legs = []SignalLegRecord{}
		}
	}
	if rec.Legs == nil {
		rec.Legs = []SignalLegRecord{}
	}
	return rec, nil
}

// CreateTradeGroup inserts a new trade group record and returns it.
func (s *SQLiteStore) CreateTradeGroup(g TradeGroupRecord) (TradeGroupRecord, error) {
	legs := g.Legs
	if legs == nil {
		legs = []SignalLegRecord{}
	}
	legsBytes, err := json.Marshal(legs)
	if err != nil {
		return TradeGroupRecord{}, fmt.Errorf("marshal trade group legs: %w", err)
	}
	if g.OpenQuantity <= 0 {
		g.OpenQuantity = 1
	}
	if g.RemainingQuantity < 0 {
		g.RemainingQuantity = 0
	}
	if g.Status == "" {
		g.Status = "open"
	}
	if g.Source == "" {
		g.Source = "order"
	}

	var brokerAccArg, stratArg, openOrdArg, closedAtArg any
	if g.BrokerAccountID != nil {
		brokerAccArg = *g.BrokerAccountID
	}
	if g.StrategyID != nil {
		stratArg = *g.StrategyID
	}
	if g.OpenOrderID != nil {
		openOrdArg = *g.OpenOrderID
	}
	if g.ClosedAt != nil && strings.TrimSpace(*g.ClosedAt) != "" {
		closedAtArg = *g.ClosedAt
	}

	nowTS := s.nowUTC()
	openedAt := strings.TrimSpace(g.OpenedAt)
	if openedAt == "" {
		openedAt = nowTS
	}

	stratSpecJSON := strings.TrimSpace(g.StrategySpecJSON)
	if stratSpecJSON == "" {
		stratSpecJSON = "{}"
	}
	exitSnapJSON := strings.TrimSpace(g.ExitSnapshotJSON)
	if exitSnapJSON == "" {
		exitSnapJSON = "{}"
	}

	res, err := s.db.Exec(
		`INSERT INTO trade_groups (
			experiment_id, broker_account_id, broker_account_name, strategy_id, strategy_name, open_order_id,
			symbol, structure, expiration, legs_json, contract_key, open_quantity, remaining_quantity,
			entry_credit, collateral, realized_pl, peak_profit_frac, status, source, close_reason, notes,
			strategy_spec_json, exit_snapshot_json, opened_at, closed_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		s.expIDArg(), brokerAccArg, g.BrokerAccountName, stratArg, g.StrategyName, openOrdArg,
		strings.ToUpper(strings.TrimSpace(g.Symbol)), g.Structure, g.Expiration, string(legsBytes), g.ContractKey,
		g.OpenQuantity, g.RemainingQuantity, g.EntryCredit, g.Collateral, g.RealizedPL, g.PeakProfitFrac,
		g.Status, g.Source, g.CloseReason, g.Notes, stratSpecJSON, exitSnapJSON, openedAt, closedAtArg, nowTS,
	)
	if err != nil {
		return TradeGroupRecord{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return TradeGroupRecord{}, err
	}
	created, err := s.GetTradeGroup(id)
	if err != nil {
		return TradeGroupRecord{}, err
	}
	if created == nil {
		return TradeGroupRecord{}, fmt.Errorf("created trade group %d not found", id)
	}
	return *created, nil
}

// GetTradeGroup returns a trade group by ID, or nil if not found.
func (s *SQLiteStore) GetTradeGroup(id int64) (*TradeGroupRecord, error) {
	whereExp, expArgs := s.expWhere("experiment_id")
	args := append([]any{id}, expArgs...)
	row := s.db.QueryRow(`SELECT `+tradeGroupSelectCols+` FROM trade_groups WHERE id = ? AND `+whereExp, args...)
	rec, err := scanTradeGroup(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &rec, nil
}

// GetTradeGroupByOpenOrderID returns the trade group created for a given opening order ID, or nil if none.
func (s *SQLiteStore) GetTradeGroupByOpenOrderID(openOrderID int64) (*TradeGroupRecord, error) {
	whereExp, expArgs := s.expWhere("experiment_id")
	args := append([]any{openOrderID}, expArgs...)
	row := s.db.QueryRow(`SELECT `+tradeGroupSelectCols+` FROM trade_groups WHERE open_order_id = ? AND `+whereExp+` LIMIT 1`, args...)
	rec, err := scanTradeGroup(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &rec, nil
}

func (s *SQLiteStore) buildTradeGroupWhere(f TradeGroupFilter) ([]string, []any) {
	whereExp, expArgs := s.expWhere("experiment_id")
	clauses := []string{whereExp}
	args := append([]any{}, expArgs...)
	if f.BrokerAccountID != nil {
		clauses = append(clauses, "broker_account_id = ?")
		args = append(args, *f.BrokerAccountID)
	}
	if f.StrategyID != nil {
		clauses = append(clauses, "strategy_id = ?")
		args = append(args, *f.StrategyID)
	}
	if len(f.OpenOrderIDs) > 0 {
		placeholders := make([]string, len(f.OpenOrderIDs))
		for i, oid := range f.OpenOrderIDs {
			placeholders[i] = "?"
			args = append(args, oid)
		}
		clauses = append(clauses, "open_order_id IN ("+strings.Join(placeholders, ",")+")")
	}
	if st := strings.ToLower(strings.TrimSpace(f.Status)); st != "" && st != "all" {
		clauses = append(clauses, "LOWER(status) = ?")
		args = append(args, st)
	}
	return clauses, args
}

// CountTradeGroups returns the total number of trade groups matching the filter.
func (s *SQLiteStore) CountTradeGroups(f TradeGroupFilter) (int, error) {
	clauses, args := s.buildTradeGroupWhere(f)
	query := `SELECT COUNT(*) FROM trade_groups`
	if len(clauses) > 0 {
		query += ` WHERE ` + strings.Join(clauses, " AND ")
	}
	var total int
	if err := s.db.QueryRow(query, args...).Scan(&total); err != nil {
		return 0, err
	}
	return total, nil
}

// ListTradeGroups returns trade groups matching the filter, newest first.
func (s *SQLiteStore) ListTradeGroups(f TradeGroupFilter) ([]TradeGroupRecord, error) {
	clauses, args := s.buildTradeGroupWhere(f)
	limit := f.Limit
	if limit <= 0 {
		limit = 200
	}

	query := `SELECT ` + tradeGroupSelectCols + ` FROM trade_groups`
	if len(clauses) > 0 {
		query += ` WHERE ` + strings.Join(clauses, " AND ")
	}
	query += ` ORDER BY id DESC LIMIT ?`
	args = append(args, limit)
	if f.Offset > 0 {
		query += ` OFFSET ?`
		args = append(args, f.Offset)
	}

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []TradeGroupRecord{}
	for rows.Next() {
		rec, err := scanTradeGroup(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

// UpdateTradeGroup updates mutable fields of an existing trade group and returns it.
func (s *SQLiteStore) UpdateTradeGroup(g TradeGroupRecord) (TradeGroupRecord, error) {
	legs := g.Legs
	if legs == nil {
		legs = []SignalLegRecord{}
	}
	legsBytes, err := json.Marshal(legs)
	if err != nil {
		return TradeGroupRecord{}, fmt.Errorf("marshal trade group legs: %w", err)
	}

	var closedAtArg any
	if g.ClosedAt != nil && strings.TrimSpace(*g.ClosedAt) != "" {
		closedAtArg = *g.ClosedAt
	}

	exitSnapJSON := strings.TrimSpace(g.ExitSnapshotJSON)
	if exitSnapJSON == "" {
		exitSnapJSON = "{}"
	}

	whereExp, expArgs := s.expWhere("experiment_id")
	args := []any{
		g.OpenQuantity,
		g.RemainingQuantity,
		g.EntryCredit,
		g.Collateral,
		g.RealizedPL,
		g.PeakProfitFrac,
		g.Status,
		g.CloseReason,
		g.Notes,
		exitSnapJSON,
		string(legsBytes),
		g.ContractKey,
		closedAtArg,
		s.nowUTC(),
		g.ID,
	}
	args = append(args, expArgs...)

	res, err := s.db.Exec(
		`UPDATE trade_groups
		 SET open_quantity = ?, remaining_quantity = ?, entry_credit = ?, collateral = ?, realized_pl = ?, peak_profit_frac = ?, status = ?, close_reason = ?, notes = ?,
		     exit_snapshot_json = ?, legs_json = ?, contract_key = ?, closed_at = ?, updated_at = ?
		 WHERE id = ? AND `+whereExp,
		args...,
	)
	if err != nil {
		return TradeGroupRecord{}, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return TradeGroupRecord{}, err
	}
	if n == 0 {
		return TradeGroupRecord{}, ErrNotFound
	}
	updated, err := s.GetTradeGroup(g.ID)
	if err != nil {
		return TradeGroupRecord{}, err
	}
	if updated == nil {
		return TradeGroupRecord{}, ErrNotFound
	}
	return *updated, nil
}

// DeleteTradeGroup deletes a trade group by ID.
func (s *SQLiteStore) DeleteTradeGroup(id int64) error {
	whereExp, expArgs := s.expWhere("experiment_id")
	args := append([]any{id}, expArgs...)
	res, err := s.db.Exec(`DELETE FROM trade_groups WHERE id = ? AND `+whereExp, args...)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// --- Experiments CRUD ---

type experimentConfigPayload struct {
	FromDate           string           `json:"from_date"`
	ToDate             string           `json:"to_date"`
	InitialCash        float64          `json:"initial_cash"`
	Commission         float64          `json:"commission"`
	Slippage           float64          `json:"slippage"`
	RiskFreeRate       float64                  `json:"risk_free_rate"`
	StrategyIDs        []int64                  `json:"strategy_ids"`
	StrategiesSnapshot []StrategyRecord         `json:"strategies_snapshot"`
	RiskPolicy         engine.PortfolioRiskSpec `json:"risk_policy"`
}

type experimentSummaryPayload struct {
	ElapsedMs           int64   `json:"elapsed_ms"`
	ScanRuns            int     `json:"scan_runs"`
	TotalSignals        int     `json:"total_signals"`
	OrdersPlaced        int     `json:"orders_placed"`
	OrdersFilled        int     `json:"orders_filled"`
	OrdersExpired       int     `json:"orders_expired"`
	Assignments         int     `json:"assignments"`
	Expirations         int     `json:"expirations"`
	InitialEquity       float64 `json:"initial_equity"`
	FinalEquity         float64 `json:"final_equity"`
	TotalReturnPct      float64 `json:"total_return_pct"`
	AnnualizedReturnPct float64 `json:"annualized_return_pct"`
	MaxDrawdownPct      float64 `json:"max_drawdown_pct"`
	RealizedPL          float64 `json:"realized_pl"`
	UnrealizedPL        float64 `json:"unrealized_pl"`
	TotalCommissions    float64 `json:"total_commissions"`
	HasExtendedMetrics  bool    `json:"has_extended_metrics,omitempty"`
	SizingMode          string  `json:"sizing_mode,omitempty"`
	PeakCollateral      float64 `json:"peak_collateral,omitempty"`
	MaxDrawdownUSD      float64 `json:"max_drawdown_usd,omitempty"`
	RequiredCapital     float64 `json:"required_capital,omitempty"`
	RoMCPct             float64 `json:"romc_pct,omitempty"`
	AnnRoMCPct          float64 `json:"ann_romc_pct,omitempty"`
	RoRCPct             float64 `json:"rorc_pct,omitempty"`
	MaxDDMarginPct      float64 `json:"max_dd_margin_pct,omitempty"`
	RoMaD               float64 `json:"romad,omitempty"`
	ClosedTrades        int     `json:"closed_trades,omitempty"`
	Wins                int     `json:"wins,omitempty"`
	Losses              int     `json:"losses,omitempty"`
	WinRate             float64 `json:"win_rate,omitempty"`
	ProfitFactor        float64 `json:"profit_factor,omitempty"`
	Expectancy          float64 `json:"expectancy,omitempty"`
	AvgRoRPct           float64 `json:"avg_ror_pct,omitempty"`
	SharpeRatio         float64 `json:"sharpe_ratio,omitempty"`
	SortinoRatio        float64 `json:"sortino_ratio,omitempty"`
	CalmarRatio         float64 `json:"calmar_ratio,omitempty"`
	LongestDrawdownDays int     `json:"longest_drawdown_days,omitempty"`
	WorstDayPL          float64 `json:"worst_day_pl,omitempty"`
	CVaR95              float64 `json:"cvar_95,omitempty"`
	FinalPositionsJSON  string  `json:"final_positions_json"`
	PerformanceJSON     string  `json:"performance_json"`
}

func marshalExperimentConfig(e ExperimentRecord) (string, error) {
	ids := e.StrategyIDs
	if ids == nil {
		ids = []int64{}
	}
	snap := e.StrategiesSnapshot
	if snap == nil {
		snap = []StrategyRecord{}
	}
	b, err := json.Marshal(experimentConfigPayload{
		FromDate:           e.FromDate,
		ToDate:             e.ToDate,
		InitialCash:        e.InitialCash,
		Commission:         e.Commission,
		Slippage:           e.Slippage,
		RiskFreeRate:       e.RiskFreeRate,
		StrategyIDs:        ids,
		StrategiesSnapshot: snap,
		RiskPolicy:         e.RiskPolicy,
	})
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func marshalExperimentSummary(e ExperimentRecord) (string, error) {
	posJSON := e.FinalPositionsJSON
	if posJSON == "" {
		posJSON = "[]"
	}
	perfJSON := e.PerformanceJSON
	if perfJSON == "" {
		perfJSON = "[]"
	}
	b, err := json.Marshal(experimentSummaryPayload{
		ElapsedMs:           e.ElapsedMs,
		ScanRuns:            e.ScanRuns,
		TotalSignals:        e.TotalSignals,
		OrdersPlaced:        e.OrdersPlaced,
		OrdersFilled:        e.OrdersFilled,
		OrdersExpired:       e.OrdersExpired,
		Assignments:         e.Assignments,
		Expirations:         e.Expirations,
		InitialEquity:       e.InitialEquity,
		FinalEquity:         e.FinalEquity,
		TotalReturnPct:      e.TotalReturnPct,
		AnnualizedReturnPct: e.AnnualizedReturnPct,
		MaxDrawdownPct:      e.MaxDrawdownPct,
		RealizedPL:          e.RealizedPL,
		UnrealizedPL:        e.UnrealizedPL,
		TotalCommissions:    e.TotalCommissions,
		HasExtendedMetrics:  e.HasExtendedMetrics,
		SizingMode:          e.SizingMode,
		PeakCollateral:      e.PeakCollateral,
		MaxDrawdownUSD:      e.MaxDrawdownUSD,
		RequiredCapital:     e.RequiredCapital,
		RoMCPct:             e.RoMCPct,
		AnnRoMCPct:          e.AnnRoMCPct,
		RoRCPct:             e.RoRCPct,
		MaxDDMarginPct:      e.MaxDDMarginPct,
		RoMaD:               e.RoMaD,
		ClosedTrades:        e.ClosedTrades,
		Wins:                e.Wins,
		Losses:              e.Losses,
		WinRate:             e.WinRate,
		ProfitFactor:        e.ProfitFactor,
		Expectancy:          e.Expectancy,
		AvgRoRPct:           e.AvgRoRPct,
		SharpeRatio:         e.SharpeRatio,
		SortinoRatio:        e.SortinoRatio,
		CalmarRatio:         e.CalmarRatio,
		LongestDrawdownDays: e.LongestDrawdownDays,
		WorstDayPL:          e.WorstDayPL,
		CVaR95:              e.CVaR95,
		FinalPositionsJSON:  posJSON,
		PerformanceJSON:     perfJSON,
	})
	if err != nil {
		return "", err
	}
	return string(b), nil
}

const experimentSelectCols = `id, name, status, error_msg, config_json, summary_json, created_at, finished_at`

func scanExperiment(sc rowScanner) (ExperimentRecord, error) {
	var (
		rec         ExperimentRecord
		configJSON  string
		summaryJSON string
		finishedAt  sql.NullString
	)
	err := sc.Scan(
		&rec.ID, &rec.Name, &rec.Status, &rec.ErrorMsg, &configJSON, &summaryJSON,
		&rec.CreatedAt, &finishedAt,
	)
	if err != nil {
		return ExperimentRecord{}, err
	}
	if finishedAt.Valid {
		v := normalizeTimestampRFC3339(finishedAt.String)
		rec.FinishedAt = &v
	}
	rec.CreatedAt = normalizeTimestampRFC3339(rec.CreatedAt)

	if strings.TrimSpace(configJSON) != "" {
		var cfg experimentConfigPayload
		if err := json.Unmarshal([]byte(configJSON), &cfg); err != nil {
			return ExperimentRecord{}, fmt.Errorf("unmarshal experiment %d config_json: %w", rec.ID, err)
		}
		rec.FromDate = cfg.FromDate
		rec.ToDate = cfg.ToDate
		rec.InitialCash = cfg.InitialCash
		rec.Commission = cfg.Commission
		rec.Slippage = cfg.Slippage
		rec.RiskFreeRate = cfg.RiskFreeRate
		rec.StrategyIDs = cfg.StrategyIDs
		rec.StrategiesSnapshot = cfg.StrategiesSnapshot
		rec.RiskPolicy = cfg.RiskPolicy
	}
	if rec.StrategyIDs == nil {
		rec.StrategyIDs = []int64{}
	}
	if rec.StrategiesSnapshot == nil {
		rec.StrategiesSnapshot = []StrategyRecord{}
	}

	if strings.TrimSpace(summaryJSON) != "" {
		var sum experimentSummaryPayload
		if err := json.Unmarshal([]byte(summaryJSON), &sum); err != nil {
			return ExperimentRecord{}, fmt.Errorf("unmarshal experiment %d summary_json: %w", rec.ID, err)
		}
		rec.ElapsedMs = sum.ElapsedMs
		rec.ScanRuns = sum.ScanRuns
		rec.TotalSignals = sum.TotalSignals
		rec.OrdersPlaced = sum.OrdersPlaced
		rec.OrdersFilled = sum.OrdersFilled
		rec.OrdersExpired = sum.OrdersExpired
		rec.Assignments = sum.Assignments
		rec.Expirations = sum.Expirations
		rec.InitialEquity = sum.InitialEquity
		rec.FinalEquity = sum.FinalEquity
		rec.TotalReturnPct = sum.TotalReturnPct
		rec.AnnualizedReturnPct = sum.AnnualizedReturnPct
		rec.MaxDrawdownPct = sum.MaxDrawdownPct
		rec.RealizedPL = sum.RealizedPL
		rec.UnrealizedPL = sum.UnrealizedPL
		rec.TotalCommissions = sum.TotalCommissions
		rec.HasExtendedMetrics = sum.HasExtendedMetrics
		rec.SizingMode = sum.SizingMode
		rec.PeakCollateral = sum.PeakCollateral
		rec.MaxDrawdownUSD = sum.MaxDrawdownUSD
		rec.RequiredCapital = sum.RequiredCapital
		rec.RoMCPct = sum.RoMCPct
		rec.AnnRoMCPct = sum.AnnRoMCPct
		rec.RoRCPct = sum.RoRCPct
		rec.MaxDDMarginPct = sum.MaxDDMarginPct
		rec.RoMaD = sum.RoMaD
		rec.ClosedTrades = sum.ClosedTrades
		rec.Wins = sum.Wins
		rec.Losses = sum.Losses
		rec.WinRate = sum.WinRate
		rec.ProfitFactor = sum.ProfitFactor
		rec.Expectancy = sum.Expectancy
		rec.AvgRoRPct = sum.AvgRoRPct
		rec.SharpeRatio = sum.SharpeRatio
		rec.SortinoRatio = sum.SortinoRatio
		rec.CalmarRatio = sum.CalmarRatio
		rec.LongestDrawdownDays = sum.LongestDrawdownDays
		rec.WorstDayPL = sum.WorstDayPL
		rec.CVaR95 = sum.CVaR95
		rec.FinalPositionsJSON = sum.FinalPositionsJSON
		rec.PerformanceJSON = sum.PerformanceJSON
	}
	if rec.FinalPositionsJSON == "" {
		rec.FinalPositionsJSON = "[]"
	}
	if rec.PerformanceJSON == "" {
		rec.PerformanceJSON = "[]"
	}
	rec.Tags = []string{}
	return rec, nil
}

func (s *SQLiteStore) loadExperimentTags(ids []int64) (map[int64][]string, error) {
	out := make(map[int64][]string, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	placeholders := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		placeholders[i] = "?"
		args[i] = id
	}
	rows, err := s.db.Query(
		`SELECT experiment_id, tag FROM experiment_tags WHERE experiment_id IN (`+strings.Join(placeholders, ",")+`) ORDER BY experiment_id ASC, tag ASC`,
		args...,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var expID int64
		var tag string
		if err := rows.Scan(&expID, &tag); err != nil {
			return nil, err
		}
		out[expID] = append(out[expID], tag)
	}
	return out, rows.Err()
}

// CreateExperiment inserts a new experiment record and returns it with its assigned ID.
func (s *SQLiteStore) CreateExperiment(e ExperimentRecord) (ExperimentRecord, error) {
	if e.Status == "" {
		e.Status = "running"
	}
	tags, err := NormalizeExperimentTags(e.Tags)
	if err != nil {
		return ExperimentRecord{}, err
	}
	cfgJSON, err := marshalExperimentConfig(e)
	if err != nil {
		return ExperimentRecord{}, fmt.Errorf("marshal experiment config: %w", err)
	}
	sumJSON, err := marshalExperimentSummary(e)
	if err != nil {
		return ExperimentRecord{}, fmt.Errorf("marshal experiment summary: %w", err)
	}

	tx, err := s.db.Begin()
	if err != nil {
		return ExperimentRecord{}, err
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.Exec(
		`INSERT INTO experiments (
			name, status, error_msg, config_json, summary_json, created_at
		) VALUES (?, ?, ?, ?, ?, ?)`,
		e.Name, e.Status, e.ErrorMsg, cfgJSON, sumJSON, s.nowUTC(),
	)
	if err != nil {
		return ExperimentRecord{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return ExperimentRecord{}, err
	}
	if len(tags) > 0 {
		stmt, err := tx.Prepare(`INSERT OR IGNORE INTO experiment_tags (experiment_id, tag) VALUES (?, ?)`)
		if err != nil {
			return ExperimentRecord{}, err
		}
		for _, tag := range tags {
			if _, err := stmt.Exec(id, tag); err != nil {
				_ = stmt.Close()
				return ExperimentRecord{}, err
			}
		}
		if err := stmt.Close(); err != nil {
			return ExperimentRecord{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return ExperimentRecord{}, err
	}

	created, err := s.GetExperiment(id)
	if err != nil {
		return ExperimentRecord{}, err
	}
	if created == nil {
		return ExperimentRecord{}, fmt.Errorf("created experiment %d not found", id)
	}
	return *created, nil
}

// UpdateExperimentMetadata updates mutable experiment metadata (name and/or tags) without touching immutable config or results.
func (s *SQLiteStore) UpdateExperimentMetadata(id int64, name *string, tags *[]string) (*ExperimentRecord, error) {
	var normTags []string
	if tags != nil {
		var err error
		normTags, err = NormalizeExperimentTags(*tags)
		if err != nil {
			return nil, err
		}
	}

	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var exists int
	if err := tx.QueryRow(`SELECT 1 FROM experiments WHERE id = ?`, id).Scan(&exists); err == sql.ErrNoRows {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}

	if name != nil {
		if _, err := tx.Exec(`UPDATE experiments SET name = ? WHERE id = ?`, strings.TrimSpace(*name), id); err != nil {
			return nil, err
		}
	}
	if tags != nil {
		if _, err := tx.Exec(`DELETE FROM experiment_tags WHERE experiment_id = ?`, id); err != nil {
			return nil, err
		}
		if len(normTags) > 0 {
			stmt, err := tx.Prepare(`INSERT OR IGNORE INTO experiment_tags (experiment_id, tag) VALUES (?, ?)`)
			if err != nil {
				return nil, err
			}
			for _, tag := range normTags {
				if _, err := stmt.Exec(id, tag); err != nil {
					_ = stmt.Close()
					return nil, err
				}
			}
			if err := stmt.Close(); err != nil {
				return nil, err
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.GetExperiment(id)
}

// BatchUpdateExperimentTags adds and/or removes tags across existing experiments in a single transaction.
func (s *SQLiteStore) BatchUpdateExperimentTags(ids []int64, addTags []string, removeTags []string) ([]int64, error) {
	uniqueIDs := dedupePositiveIDs(ids)
	if len(uniqueIDs) == 0 {
		return []int64{}, nil
	}
	normAdd, err := NormalizeExperimentTags(addTags)
	if err != nil {
		return nil, err
	}
	normRemove, err := NormalizeExperimentTags(removeTags)
	if err != nil {
		return nil, err
	}

	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	existingIDs, err := queryExistingExperimentIDs(tx, uniqueIDs)
	if err != nil {
		return nil, err
	}
	if len(existingIDs) == 0 {
		return []int64{}, nil
	}

	if len(normRemove) > 0 {
		idPlaceholders := makePlaceholders(len(existingIDs))
		tagPlaceholders := makePlaceholders(len(normRemove))
		args := make([]any, 0, len(existingIDs)+len(normRemove))
		for _, id := range existingIDs {
			args = append(args, id)
		}
		for _, tag := range normRemove {
			args = append(args, tag)
		}
		if _, err := tx.Exec(
			`DELETE FROM experiment_tags WHERE experiment_id IN (`+idPlaceholders+`) AND tag IN (`+tagPlaceholders+`)`,
			args...,
		); err != nil {
			return nil, err
		}
	}

	if len(normAdd) > 0 {
		stmt, err := tx.Prepare(`INSERT OR IGNORE INTO experiment_tags (experiment_id, tag) VALUES (?, ?)`)
		if err != nil {
			return nil, err
		}
		for _, id := range existingIDs {
			for _, tag := range normAdd {
				if _, err := stmt.Exec(id, tag); err != nil {
					_ = stmt.Close()
					return nil, err
				}
			}
		}
		if err := stmt.Close(); err != nil {
			return nil, err
		}

		// Enforce per-experiment tag limit.
		idPlaceholders := makePlaceholders(len(existingIDs))
		args := make([]any, 0, len(existingIDs)+1)
		for _, id := range existingIDs {
			args = append(args, id)
		}
		args = append(args, MaxExperimentTags)
		var overID int64
		var overCnt int
		err = tx.QueryRow(
			`SELECT experiment_id, COUNT(*) FROM experiment_tags WHERE experiment_id IN (`+idPlaceholders+`) GROUP BY experiment_id HAVING COUNT(*) > ? LIMIT 1`,
			args...,
		).Scan(&overID, &overCnt)
		if err == nil {
			return nil, fmt.Errorf("experiment #%d would exceed max %d tags (%d)", overID, MaxExperimentTags, overCnt)
		}
		if err != sql.ErrNoRows {
			return nil, err
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return existingIDs, nil
}

// ListExperimentTags returns all distinct experiment tags with usage counts, ordered by popularity then name.
func (s *SQLiteStore) ListExperimentTags() ([]ExperimentTagCount, error) {
	rows, err := s.db.Query(`SELECT tag, COUNT(*) FROM experiment_tags GROUP BY tag ORDER BY COUNT(*) DESC, tag ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []ExperimentTagCount{}
	for rows.Next() {
		var item ExperimentTagCount
		if err := rows.Scan(&item.Tag, &item.Count); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func dedupePositiveIDs(ids []int64) []int64 {
	seen := make(map[int64]struct{}, len(ids))
	out := make([]int64, 0, len(ids))
	for _, id := range ids {
		if id <= 0 {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

func makePlaceholders(n int) string {
	if n <= 0 {
		return ""
	}
	parts := make([]string, n)
	for i := range parts {
		parts[i] = "?"
	}
	return strings.Join(parts, ",")
}

func queryExistingExperimentIDs(tx *sql.Tx, ids []int64) ([]int64, error) {
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := tx.Query(
		`SELECT id FROM experiments WHERE id IN (`+makePlaceholders(len(ids))+`) ORDER BY id ASC`,
		args...,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	existing := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		existing = append(existing, id)
	}
	return existing, rows.Err()
}

// UpdateExperiment updates an experiment's status, error message, summary metrics, and finished timestamp.
func (s *SQLiteStore) UpdateExperiment(e ExperimentRecord) error {
	var finishedArg any
	if e.FinishedAt != nil {
		finishedArg = *e.FinishedAt
	} else if e.Status == "completed" || e.Status == "failed" {
		finishedArg = s.nowUTC()
	}

	sumJSON, err := marshalExperimentSummary(e)
	if err != nil {
		return fmt.Errorf("marshal experiment summary: %w", err)
	}

	_, err = s.db.Exec(
		`UPDATE experiments SET
			status = ?, error_msg = ?, summary_json = ?, finished_at = ?
		WHERE id = ?`,
		e.Status, e.ErrorMsg, sumJSON, finishedArg, e.ID,
	)
	return err
}

// GetExperiment returns an experiment by ID, or nil if not found.
func (s *SQLiteStore) GetExperiment(id int64) (*ExperimentRecord, error) {
	row := s.db.QueryRow(`SELECT `+experimentSelectCols+` FROM experiments WHERE id = ?`, id)
	rec, err := scanExperiment(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	tagMap, err := s.loadExperimentTags([]int64{rec.ID})
	if err != nil {
		return nil, err
	}
	if tags, ok := tagMap[rec.ID]; ok {
		rec.Tags = tags
	}
	return &rec, nil
}

// CountExperiments returns the total number of persisted experiments.
func (s *SQLiteStore) CountExperiments() (int, error) {
	var total int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM experiments`).Scan(&total); err != nil {
		return 0, err
	}
	return total, nil
}

// ListExperiments returns persisted experiments ordered newest first.
func (s *SQLiteStore) ListExperiments(limit int) ([]ExperimentRecord, error) {
	return s.ListExperimentsPage(limit, 0)
}

// ListExperimentsPage returns a paginated slice of persisted experiments ordered newest first.
func (s *SQLiteStore) ListExperimentsPage(limit, offset int) ([]ExperimentRecord, error) {
	items, _, err := s.QueryExperiments(ExperimentListQuery{
		Limit:  limit,
		Offset: offset,
	})
	return items, err
}

// QueryExperiments returns SQL-filtered, SQL-sorted, and paginated experiments along with total matching count.
func (s *SQLiteStore) QueryExperiments(q ExperimentListQuery) ([]ExperimentRecord, int, error) {
	limit := q.Limit
	if limit <= 0 {
		limit = 100
	}
	offset := q.Offset
	if offset < 0 {
		offset = 0
	}

	var where []string
	var args []any
	switch st := strings.ToLower(strings.TrimSpace(q.Status)); st {
	case "completed", "running", "queued", "failed":
		where = append(where, "status = ?")
		args = append(args, st)
	}
	if search := strings.ToLower(strings.TrimSpace(q.Search)); search != "" {
		like := "%" + search + "%"
		where = append(where, `(LOWER(name) LIKE ? OR LOWER(config_json) LIKE ? OR EXISTS (SELECT 1 FROM experiment_tags et WHERE et.experiment_id = experiments.id AND et.tag LIKE ?))`)
		args = append(args, like, like, like)
	}
	if q.MinTrades > 0 {
		where = append(where, "COALESCE(json_extract(summary_json, '$.has_extended_metrics'), 0) = 1 AND COALESCE(json_extract(summary_json, '$.closed_trades'), 0) >= ?")
		args = append(args, q.MinTrades)
	}
	if len(q.Tags) > 0 {
		seen := make(map[string]struct{}, len(q.Tags))
		for _, rawTag := range q.Tags {
			tag := strings.ToLower(strings.TrimSpace(rawTag))
			if tag == "" {
				continue
			}
			if _, ok := seen[tag]; ok {
				continue
			}
			seen[tag] = struct{}{}
			where = append(where, "EXISTS (SELECT 1 FROM experiment_tags et WHERE et.experiment_id = experiments.id AND et.tag = ?)")
			args = append(args, tag)
		}
	}

	whereClause := ""
	if len(where) > 0 {
		whereClause = " WHERE " + strings.Join(where, " AND ")
	}

	var total int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM experiments`+whereClause, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	dir := "DESC"
	if strings.EqualFold(strings.TrimSpace(q.SortDir), "asc") {
		dir = "ASC"
	}

	const extSink = "CASE WHEN status = 'completed' AND COALESCE(json_extract(summary_json, '$.has_extended_metrics'), 0) = 1 AND COALESCE(json_extract(summary_json, '$.closed_trades'), 0) > 0 THEN 0 ELSE 1 END ASC"
	const completedSink = "CASE WHEN status = 'completed' THEN 0 ELSE 1 END ASC"

	var orderBy string
	switch strings.ToLower(strings.TrimSpace(q.SortBy)) {
	case "", "created_at":
		orderBy = "id " + dir
	case "sharpe_ratio":
		orderBy = extSink + ", COALESCE(json_extract(summary_json, '$.sharpe_ratio'), 0) " + dir + ", id DESC"
	case "romc_pct":
		orderBy = extSink + ", COALESCE(json_extract(summary_json, '$.romc_pct'), 0) " + dir + ", id DESC"
	case "romad":
		orderBy = extSink + ", COALESCE(json_extract(summary_json, '$.romad'), 0) " + dir + ", id DESC"
	case "profit_factor":
		orderBy = extSink + ", CASE WHEN COALESCE(json_extract(summary_json, '$.losses'), 0) = 0 AND COALESCE(json_extract(summary_json, '$.wins'), 0) > 0 THEN 1e12 ELSE COALESCE(json_extract(summary_json, '$.profit_factor'), 0) END " + dir + ", id DESC"
	case "expectancy":
		orderBy = extSink + ", COALESCE(json_extract(summary_json, '$.expectancy'), 0) " + dir + ", id DESC"
	case "avg_ror_pct":
		orderBy = extSink + ", COALESCE(json_extract(summary_json, '$.avg_ror_pct'), 0) " + dir + ", id DESC"
	case "max_drawdown_usd":
		orderBy = extSink + ", COALESCE(json_extract(summary_json, '$.max_drawdown_usd'), 0) " + dir + ", id DESC"
	case "win_rate":
		orderBy = extSink + ", COALESCE(json_extract(summary_json, '$.win_rate'), 0) " + dir + ", id DESC"
	case "closed_trades":
		orderBy = extSink + ", COALESCE(json_extract(summary_json, '$.closed_trades'), 0) " + dir + ", id DESC"
	case "realized_pl":
		orderBy = completedSink + ", COALESCE(json_extract(summary_json, '$.realized_pl'), 0) " + dir + ", id DESC"
	case "total_return_pct":
		orderBy = completedSink + ", COALESCE(json_extract(summary_json, '$.total_return_pct'), 0) " + dir + ", id DESC"
	default:
		orderBy = "id " + dir
	}

	queryArgs := append(append([]any{}, args...), limit, offset)
	rows, err := s.db.Query(
		`SELECT `+experimentSelectCols+` FROM experiments`+whereClause+` ORDER BY `+orderBy+` LIMIT ? OFFSET ?`,
		queryArgs...,
	)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	out := []ExperimentRecord{}
	ids := make([]int64, 0)
	for rows.Next() {
		rec, err := scanExperiment(rows)
		if err != nil {
			return nil, 0, err
		}
		ids = append(ids, rec.ID)
		out = append(out, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	if len(ids) > 0 {
		tagMap, err := s.loadExperimentTags(ids)
		if err != nil {
			return nil, 0, err
		}
		for i := range out {
			if tags, ok := tagMap[out[i].ID]; ok {
				out[i].Tags = tags
			}
		}
	}
	return out, total, nil
}

// DeleteExperiment deletes an experiment and all of its associated scan runs, signals, orders, ledger events, equity points, and tags.
func (s *SQLiteStore) DeleteExperiment(id int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	for _, stmt := range []string{
		`DELETE FROM trade_groups WHERE experiment_id = ?`,
		`DELETE FROM signals WHERE experiment_id = ?`,
		`DELETE FROM scan_runs WHERE experiment_id = ?`,
		`DELETE FROM trade_orders WHERE experiment_id = ?`,
		`DELETE FROM experiment_ledger WHERE experiment_id = ?`,
		`DELETE FROM experiment_equity_points WHERE experiment_id = ?`,
		`DELETE FROM experiment_tags WHERE experiment_id = ?`,
		`DELETE FROM experiments WHERE id = ?`,
	} {
		if _, err := tx.Exec(stmt, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// BatchDeleteExperiments deletes multiple experiments and all of their associated artifacts in a single transaction,
// returning the IDs of experiments that actually existed and were deleted.
func (s *SQLiteStore) BatchDeleteExperiments(ids []int64) ([]int64, error) {
	uniqueIDs := dedupePositiveIDs(ids)
	if len(uniqueIDs) == 0 {
		return []int64{}, nil
	}

	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	existingIDs, err := queryExistingExperimentIDs(tx, uniqueIDs)
	if err != nil {
		return nil, err
	}
	if len(existingIDs) == 0 {
		return []int64{}, nil
	}

	ph := makePlaceholders(len(existingIDs))
	args := make([]any, len(existingIDs))
	for i, id := range existingIDs {
		args[i] = id
	}
	for _, table := range []string{
		"trade_groups",
		"signals",
		"scan_runs",
		"trade_orders",
		"experiment_ledger",
		"experiment_equity_points",
		"experiment_tags",
	} {
		if _, err := tx.Exec(`DELETE FROM `+table+` WHERE experiment_id IN (`+ph+`)`, args...); err != nil {
			return nil, err
		}
	}
	if _, err := tx.Exec(`DELETE FROM experiments WHERE id IN (`+ph+`)`, args...); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return existingIDs, nil
}

// PersistExperimentRun atomically persists all artifacts produced by an in-memory replay run
// (scan runs, signals, trade orders, trade groups, ledger events, equity points, and final
// experiment summary) in a single SQLite transaction with full foreign-key ID remapping.
func (s *SQLiteStore) PersistExperimentRun(experimentID int64, data ExperimentRunData) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	// Idempotently clear any prior artifacts for this experiment_id.
	for _, stmt := range []string{
		`DELETE FROM trade_groups WHERE experiment_id = ?`,
		`DELETE FROM trade_orders WHERE experiment_id = ?`,
		`DELETE FROM signals WHERE experiment_id = ?`,
		`DELETE FROM scan_runs WHERE experiment_id = ?`,
		`DELETE FROM experiment_ledger WHERE experiment_id = ?`,
		`DELETE FROM experiment_equity_points WHERE experiment_id = ?`,
	} {
		if _, err := tx.Exec(stmt, experimentID); err != nil {
			return fmt.Errorf("clear experiment %d artifacts: %w", experimentID, err)
		}
	}

	nowTS := s.nowUTC()

	// 1. Insert scan_runs -> runIDMap
	runIDMap := make(map[int64]int64, len(data.ScanRuns))
	if len(data.ScanRuns) > 0 {
		stmt, err := tx.Prepare(`INSERT INTO scan_runs (
			experiment_id, trigger_type, strategy_id, mode, status,
			signal_count, order_count, error_msg, diagnostics_json, started_at, finished_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
		if err != nil {
			return fmt.Errorf("prepare scan_runs insert: %w", err)
		}
		defer stmt.Close()
		for _, sr := range data.ScanRuns {
			var stratArg, finArg any
			if sr.StrategyID != nil {
				stratArg = *sr.StrategyID
			}
			if sr.FinishedAt != nil {
				finArg = *sr.FinishedAt
			}
			diag := sr.DiagnosticsJSON
			if strings.TrimSpace(diag) == "" {
				diag = "{}"
			}
			started := sr.StartedAt
			if started == "" {
				started = nowTS
			}
			res, err := stmt.Exec(
				experimentID, sr.TriggerType, stratArg, sr.Mode, sr.Status,
				sr.SignalCount, sr.OrderCount, sr.ErrorMsg, diag, started, finArg,
			)
			if err != nil {
				return fmt.Errorf("insert scan_run: %w", err)
			}
			sqlID, err := res.LastInsertId()
			if err != nil {
				return err
			}
			if sr.ID > 0 {
				runIDMap[sr.ID] = sqlID
			}
		}
	}

	// 2. Insert signals (remapping run_id) -> sigIDMap
	sigIDMap := make(map[int64]int64, len(data.Signals))
	if len(data.Signals) > 0 {
		stmt, err := tx.Prepare(`INSERT INTO signals (
			experiment_id, strategy_id, run_id, symbol, contract_symbol, underlying_price, structure,
			strike, expiration, dte, delta, premium, annual_return, pop,
			net_credit, max_profit, max_loss, collateral, breakevens_json, legs_json,
			net_delta, net_theta, sufficient_bp, pricing_mode, cost_basis, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
		if err != nil {
			return fmt.Errorf("prepare signals insert: %w", err)
		}
		defer stmt.Close()
		for _, sig := range data.Signals {
			beBytes, err := json.Marshal(sig.Breakevens)
			if err != nil || len(sig.Breakevens) == 0 {
				beBytes = []byte("[]")
			}
			legsBytes, err := json.Marshal(sig.Legs)
			if err != nil || len(sig.Legs) == 0 {
				legsBytes = []byte("[]")
			}
			var stratArg, runArg any
			if sig.StrategyID != nil {
				stratArg = *sig.StrategyID
			}
			if sig.RunID > 0 {
				if mapped, ok := runIDMap[sig.RunID]; ok {
					runArg = mapped
				} else {
					runArg = sig.RunID
				}
			}
			pricingMode := sig.PricingMode
			if pricingMode == "" {
				pricingMode = "mid"
			}
			created := sig.CreatedAt
			if created == "" {
				created = nowTS
			}
			res, err := stmt.Exec(
				experimentID, stratArg, runArg, strings.ToUpper(strings.TrimSpace(sig.Symbol)),
				sig.ContractSymbol, sig.UnderlyingPrice, sig.Structure,
				sig.Strike, sig.Expiration, sig.DTE, sig.Delta, sig.Premium, sig.AnnualReturn, sig.POP,
				sig.NetCredit, sig.MaxProfit, sig.MaxLoss, sig.Collateral, string(beBytes), string(legsBytes),
				sig.NetDelta, sig.NetTheta, boolToInt(sig.SufficientBP), pricingMode, sig.CostBasis, created,
			)
			if err != nil {
				return fmt.Errorf("insert signal: %w", err)
			}
			sqlID, err := res.LastInsertId()
			if err != nil {
				return err
			}
			if sig.ID > 0 {
				sigIDMap[sig.ID] = sqlID
			}
		}
	}

	// 3. Insert trade_orders (remapping run_id & signal_id; trade_group_id backfilled in step 5) -> ordIDMap
	ordIDMap := make(map[int64]int64, len(data.TradeOrders))
	type orderGroupLink struct {
		sqlOrderID   int64
		memGroupID   int64
	}
	var closeLinks []orderGroupLink
	if len(data.TradeOrders) > 0 {
		stmt, err := tx.Prepare(`INSERT INTO trade_orders (
			experiment_id, strategy_id, strategy_name, broker_account_id, broker_account_name,
			signal_id, run_id, broker_order_id, client_tag, mode,
			symbol, structure, expiration, legs_json, contract_key, quantity, filled_quantity,
			order_type, duration, limit_price, initial_limit_price, avg_fill_price,
			collateral, max_profit, max_loss, status, trigger_source,
			order_intent, trade_group_id, error_msg, chase_count, filled_at, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL, ?, ?, ?, ?, ?)`)
		if err != nil {
			return fmt.Errorf("prepare trade_orders insert: %w", err)
		}
		defer stmt.Close()
		for _, o := range data.TradeOrders {
			legsBytes, err := json.Marshal(o.Legs)
			if err != nil || len(o.Legs) == 0 {
				legsBytes = []byte("[]")
			}
			var stratArg, accArg, sigArg, runArg, filledArg any
			if o.StrategyID != nil {
				stratArg = *o.StrategyID
			}
			if o.BrokerAccountID != nil {
				accArg = *o.BrokerAccountID
			}
			if o.SignalID != nil {
				if mapped, ok := sigIDMap[*o.SignalID]; ok {
					sigArg = mapped
				} else {
					sigArg = *o.SignalID
				}
			}
			if o.RunID != nil {
				if mapped, ok := runIDMap[*o.RunID]; ok {
					runArg = mapped
				} else {
					runArg = *o.RunID
				}
			}
			if o.FilledAt != nil {
				filledArg = *o.FilledAt
			}
			created := o.CreatedAt
			if created == "" {
				created = nowTS
			}
			updated := o.UpdatedAt
			if updated == "" {
				updated = created
			}
			res, err := stmt.Exec(
				experimentID, stratArg, o.StrategyName, accArg, o.BrokerAccountName,
				sigArg, runArg, o.BrokerOrderID, o.ClientTag, o.Mode,
				strings.ToUpper(strings.TrimSpace(o.Symbol)), o.Structure, o.Expiration,
				string(legsBytes), o.ContractKey, o.Quantity, o.FilledQuantity,
				o.OrderType, o.Duration, o.LimitPrice, o.InitialLimitPrice, o.AvgFillPrice,
				o.Collateral, o.MaxProfit, o.MaxLoss, o.Status, o.TriggerSource,
				o.OrderIntent, o.ErrorMsg, o.ChaseCount, filledArg, created, updated,
			)
			if err != nil {
				return fmt.Errorf("insert trade_order: %w", err)
			}
			sqlID, err := res.LastInsertId()
			if err != nil {
				return err
			}
			if o.ID > 0 {
				ordIDMap[o.ID] = sqlID
			}
			if o.TradeGroupID != nil {
				closeLinks = append(closeLinks, orderGroupLink{sqlOrderID: sqlID, memGroupID: *o.TradeGroupID})
			}
		}
	}

	// 4. Insert trade_groups (remapping open_order_id) -> grpIDMap
	grpIDMap := make(map[int64]int64, len(data.TradeGroups))
	if len(data.TradeGroups) > 0 {
		stmt, err := tx.Prepare(`INSERT INTO trade_groups (
			experiment_id, broker_account_id, broker_account_name, strategy_id, strategy_name, open_order_id,
			symbol, structure, expiration, legs_json, contract_key, open_quantity, remaining_quantity,
			entry_credit, collateral, realized_pl, peak_profit_frac, status, source, close_reason, notes,
			strategy_spec_json, exit_snapshot_json, opened_at, closed_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
		if err != nil {
			return fmt.Errorf("prepare trade_groups insert: %w", err)
		}
		defer stmt.Close()
		for _, g := range data.TradeGroups {
			legsBytes, err := json.Marshal(g.Legs)
			if err != nil || len(g.Legs) == 0 {
				legsBytes = []byte("[]")
			}
			var accArg, stratArg, openOrdArg, closedArg any
			if g.BrokerAccountID != nil {
				accArg = *g.BrokerAccountID
			}
			if g.StrategyID != nil {
				stratArg = *g.StrategyID
			}
			if g.OpenOrderID != nil {
				if mapped, ok := ordIDMap[*g.OpenOrderID]; ok {
					openOrdArg = mapped
				} else {
					openOrdArg = *g.OpenOrderID
				}
			}
			if g.ClosedAt != nil {
				closedArg = *g.ClosedAt
			}
			opened := g.OpenedAt
			if opened == "" {
				opened = nowTS
			}
			updated := g.UpdatedAt
			if updated == "" {
				updated = opened
			}
			res, err := stmt.Exec(
				experimentID, accArg, g.BrokerAccountName, stratArg, g.StrategyName, openOrdArg,
				strings.ToUpper(strings.TrimSpace(g.Symbol)), g.Structure, g.Expiration,
				string(legsBytes), g.ContractKey, g.OpenQuantity, g.RemainingQuantity,
				g.EntryCredit, g.Collateral, g.RealizedPL, g.PeakProfitFrac,
				g.Status, g.Source, g.CloseReason, g.Notes,
				g.StrategySpecJSON, g.ExitSnapshotJSON, opened, closedArg, updated,
			)
			if err != nil {
				return fmt.Errorf("insert trade_group: %w", err)
			}
			sqlID, err := res.LastInsertId()
			if err != nil {
				return err
			}
			if g.ID > 0 {
				grpIDMap[g.ID] = sqlID
			}
		}
	}

	// 5. Backfill trade_orders.trade_group_id for closing orders
	if len(closeLinks) > 0 {
		stmt, err := tx.Prepare(`UPDATE trade_orders SET trade_group_id = ? WHERE id = ?`)
		if err != nil {
			return fmt.Errorf("prepare trade_orders group backfill: %w", err)
		}
		defer stmt.Close()
		for _, link := range closeLinks {
			targetGroupID := link.memGroupID
			if mapped, ok := grpIDMap[link.memGroupID]; ok {
				targetGroupID = mapped
			}
			if _, err := stmt.Exec(targetGroupID, link.sqlOrderID); err != nil {
				return fmt.Errorf("backfill trade_group_id on order %d: %w", link.sqlOrderID, err)
			}
		}
	}

	// 6. Insert experiment_ledger
	if len(data.Ledger) > 0 {
		stmt, err := tx.Prepare(`INSERT INTO experiment_ledger (
			experiment_id, ts, event_type, symbol, contract_symbol,
			underlying_price, quantity, cash_delta, realized_pl_delta, cash_after, note
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
		if err != nil {
			return fmt.Errorf("prepare experiment_ledger insert: %w", err)
		}
		defer stmt.Close()
		for _, ev := range data.Ledger {
			if _, err := stmt.Exec(
				experimentID, ev.Timestamp, ev.EventType, ev.Symbol, ev.ContractSymbol,
				ev.UnderlyingPrice, ev.Quantity, ev.CashDelta, ev.RealizedPLDelta, ev.CashAfter, ev.Note,
			); err != nil {
				return fmt.Errorf("insert ledger event: %w", err)
			}
		}
	}

	// 7. Insert experiment_equity_points
	if len(data.EquityPoints) > 0 {
		stmt, err := tx.Prepare(`INSERT INTO experiment_equity_points (
			experiment_id, ts, total_equity, total_cash, option_bp, unrealized_pl, realized_pl
		) VALUES (?, ?, ?, ?, ?, ?, ?)`)
		if err != nil {
			return fmt.Errorf("prepare experiment_equity_points insert: %w", err)
		}
		defer stmt.Close()
		for _, pt := range data.EquityPoints {
			if _, err := stmt.Exec(
				experimentID, pt.Timestamp, pt.TotalEquity, pt.TotalCash, pt.OptionBP, pt.UnrealizedPL, pt.RealizedPL,
			); err != nil {
				return fmt.Errorf("insert equity point: %w", err)
			}
		}
	}

	// 8. Update experiments summary row
	exp := data.Experiment
	exp.ID = experimentID
	var finishedArg any
	if exp.FinishedAt != nil {
		finishedArg = *exp.FinishedAt
	} else if exp.Status == "completed" || exp.Status == "failed" {
		finishedArg = nowTS
	}
	sumJSON, err := marshalExperimentSummary(exp)
	if err != nil {
		return fmt.Errorf("marshal experiment summary: %w", err)
	}
	if _, err := tx.Exec(
		`UPDATE experiments SET status = ?, error_msg = ?, summary_json = ?, finished_at = ? WHERE id = ?`,
		exp.Status, exp.ErrorMsg, sumJSON, finishedArg, experimentID,
	); err != nil {
		return fmt.Errorf("update experiment %d: %w", experimentID, err)
	}

	return tx.Commit()
}

// SaveExperimentLedger replaces and persists chronological ledger events for an experiment.
func (s *SQLiteStore) SaveExperimentLedger(experimentID int64, events []LedgerEventRecord) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.Exec(`DELETE FROM experiment_ledger WHERE experiment_id = ?`, experimentID); err != nil {
		return err
	}
	stmt, err := tx.Prepare(`
		INSERT INTO experiment_ledger (
			experiment_id, ts, event_type, symbol, contract_symbol,
			underlying_price, quantity, cash_delta, realized_pl_delta, cash_after, note
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, ev := range events {
		if _, err := stmt.Exec(
			experimentID, ev.Timestamp, ev.EventType, ev.Symbol, ev.ContractSymbol,
			ev.UnderlyingPrice, ev.Quantity, ev.CashDelta, ev.RealizedPLDelta, ev.CashAfter, ev.Note,
		); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func normalizeTimestampRFC3339(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	for _, layout := range []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05",
		"2006-01-02T15:04:05",
	} {
		if t, err := time.Parse(layout, trimmed); err == nil {
			return t.UTC().Format(time.RFC3339)
		}
	}
	return trimmed
}

// ListExperimentLedger returns chronological ledger events for an experiment.
func (s *SQLiteStore) ListExperimentLedger(experimentID int64) ([]LedgerEventRecord, error) {
	rows, err := s.db.Query(
		`SELECT id, experiment_id, ts, event_type, symbol, contract_symbol,
		        underlying_price, quantity, cash_delta, realized_pl_delta, cash_after, note
		 FROM experiment_ledger
		 WHERE experiment_id = ?
		 ORDER BY id ASC`,
		experimentID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []LedgerEventRecord{}
	for rows.Next() {
		var r LedgerEventRecord
		if err := rows.Scan(
			&r.ID, &r.ExperimentID, &r.Timestamp, &r.EventType, &r.Symbol, &r.ContractSymbol,
			&r.UnderlyingPrice, &r.Quantity, &r.CashDelta, &r.RealizedPLDelta, &r.CashAfter, &r.Note,
		); err != nil {
			return nil, err
		}
		r.Timestamp = normalizeTimestampRFC3339(r.Timestamp)
		out = append(out, r)
	}
	return out, rows.Err()
}

// QueryExperimentLedger returns filtered, sorted, and paginated ledger events plus the total match count.
func (s *SQLiteStore) QueryExperimentLedger(experimentID int64, f LedgerEventFilter) ([]LedgerEventRecord, int, error) {
	clauses := []string{"experiment_id = ?"}
	args := []any{experimentID}
	if ev := strings.ToLower(strings.TrimSpace(f.EventType)); ev != "" && ev != "all" {
		clauses = append(clauses, "LOWER(event_type) = ?")
		args = append(args, ev)
	}
	if sym := strings.ToUpper(strings.TrimSpace(f.Symbol)); sym != "" {
		clauses = append(clauses, "UPPER(symbol) = ?")
		args = append(args, sym)
	}
	if fromTS := strings.TrimSpace(f.FromTS); fromTS != "" {
		clauses = append(clauses, "ts >= ?")
		args = append(args, fromTS)
	}
	if toTS := strings.TrimSpace(f.ToTS); toTS != "" {
		clauses = append(clauses, "ts <= ?")
		args = append(args, toTS)
	}
	whereSQL := strings.Join(clauses, " AND ")

	var total int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM experiment_ledger WHERE `+whereSQL, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	dirSQL := "ASC"
	if strings.EqualFold(strings.TrimSpace(f.SortDir), "desc") {
		dirSQL = "DESC"
	}
	query := `SELECT id, experiment_id, ts, event_type, symbol, contract_symbol,
		        underlying_price, quantity, cash_delta, realized_pl_delta, cash_after, note
		 FROM experiment_ledger
		 WHERE ` + whereSQL + `
		 ORDER BY id ` + dirSQL
	qArgs := append([]any{}, args...)
	if f.Limit > 0 {
		query += ` LIMIT ?`
		qArgs = append(qArgs, f.Limit)
		if f.Offset > 0 {
			query += ` OFFSET ?`
			qArgs = append(qArgs, f.Offset)
		}
	}

	rows, err := s.db.Query(query, qArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	out := []LedgerEventRecord{}
	for rows.Next() {
		var r LedgerEventRecord
		if err := rows.Scan(
			&r.ID, &r.ExperimentID, &r.Timestamp, &r.EventType, &r.Symbol, &r.ContractSymbol,
			&r.UnderlyingPrice, &r.Quantity, &r.CashDelta, &r.RealizedPLDelta, &r.CashAfter, &r.Note,
		); err != nil {
			return nil, 0, err
		}
		r.Timestamp = normalizeTimestampRFC3339(r.Timestamp)
		out = append(out, r)
	}
	return out, total, rows.Err()
}

// SaveExperimentEquityPoints replaces and persists daily equity curve snapshots for an experiment.
func (s *SQLiteStore) SaveExperimentEquityPoints(experimentID int64, points []EquityPointRecord) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.Exec(`DELETE FROM experiment_equity_points WHERE experiment_id = ?`, experimentID); err != nil {
		return err
	}
	stmt, err := tx.Prepare(`
		INSERT INTO experiment_equity_points (
			experiment_id, ts, total_equity, total_cash, option_bp, unrealized_pl, realized_pl
		) VALUES (?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, pt := range points {
		if _, err := stmt.Exec(
			experimentID, pt.Timestamp, pt.TotalEquity, pt.TotalCash, pt.OptionBP, pt.UnrealizedPL, pt.RealizedPL,
		); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ListExperimentEquityPoints returns chronological equity snapshots for an experiment.
func (s *SQLiteStore) ListExperimentEquityPoints(experimentID int64) ([]EquityPointRecord, error) {
	rows, err := s.db.Query(
		`SELECT id, experiment_id, ts, total_equity, total_cash, option_bp, unrealized_pl, realized_pl
		 FROM experiment_equity_points
		 WHERE experiment_id = ?
		 ORDER BY id ASC`,
		experimentID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []EquityPointRecord{}
	for rows.Next() {
		var r EquityPointRecord
		if err := rows.Scan(
			&r.ID, &r.ExperimentID, &r.Timestamp, &r.TotalEquity, &r.TotalCash,
			&r.OptionBP, &r.UnrealizedPL, &r.RealizedPL,
		); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// CountExperimentEquityPoints returns equity curve point counts for the requested experiment IDs in a single query.
func (s *SQLiteStore) CountExperimentEquityPoints(experimentIDs []int64) (map[int64]int, error) {
	counts := make(map[int64]int, len(experimentIDs))
	if len(experimentIDs) == 0 {
		return counts, nil
	}
	placeholders := make([]string, len(experimentIDs))
	args := make([]any, len(experimentIDs))
	for i, id := range experimentIDs {
		placeholders[i] = "?"
		args[i] = id
	}
	rows, err := s.db.Query(
		`SELECT experiment_id, COUNT(*) FROM experiment_equity_points WHERE experiment_id IN (`+strings.Join(placeholders, ",")+`) GROUP BY experiment_id`,
		args...,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var expID int64
		var cnt int
		if err := rows.Scan(&expID, &cnt); err != nil {
			return nil, err
		}
		counts[expID] = cnt
	}
	return counts, rows.Err()
}
// Scoped experiment views are no-ops so replay runs do not mutate global reference data.
func (s *SQLiteStore) SaveTreasuryCurves(curves []TreasuryCurveRecord) error {
	if len(curves) == 0 || s.experimentID != nil {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	stmt, err := tx.Prepare(`
		INSERT INTO treasury_yield_curves (as_of, source, points_json, fetched_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(as_of) DO UPDATE SET
			source = excluded.source,
			points_json = excluded.points_json,
			fetched_at = excluded.fetched_at`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, c := range curves {
		asOf := strings.TrimSpace(c.AsOf)
		pointsJSON := strings.TrimSpace(c.PointsJSON)
		if asOf == "" || pointsJSON == "" {
			continue
		}
		source := strings.TrimSpace(c.Source)
		if source == "" {
			source = "us_treasury"
		}
		fetchedAt := strings.TrimSpace(c.FetchedAt)
		if fetchedAt == "" {
			fetchedAt = s.nowUTC()
		}
		if _, err := stmt.Exec(asOf, source, pointsJSON, fetchedAt); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// GetLatestTreasuryCurve returns the most recent stored Treasury yield curve, or nil if none exists.
func (s *SQLiteStore) GetLatestTreasuryCurve() (*TreasuryCurveRecord, error) {
	var rec TreasuryCurveRecord
	err := s.db.QueryRow(
		`SELECT as_of, source, points_json, fetched_at
		 FROM treasury_yield_curves
		 ORDER BY as_of DESC
		 LIMIT 1`,
	).Scan(&rec.AsOf, &rec.Source, &rec.PointsJSON, &rec.FetchedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &rec, nil
}

// GetTreasuryCurveOnOrBefore returns the most recent Treasury yield curve on or before asOf, or nil if none exists.
func (s *SQLiteStore) GetTreasuryCurveOnOrBefore(asOf string) (*TreasuryCurveRecord, error) {
	var rec TreasuryCurveRecord
	err := s.db.QueryRow(
		`SELECT as_of, source, points_json, fetched_at
		 FROM treasury_yield_curves
		 WHERE as_of <= ?
		 ORDER BY as_of DESC
		 LIMIT 1`,
		strings.TrimSpace(asOf),
	).Scan(&rec.AsOf, &rec.Source, &rec.PointsJSON, &rec.FetchedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &rec, nil
}

// ListTreasuryCurves returns stored Treasury yield curves ordered newest-first, optionally filtered by date range and limit.
func (s *SQLiteStore) ListTreasuryCurves(fromDate, toDate string, limit int) ([]TreasuryCurveRecord, error) {
	var (
		clauses []string
		args    []any
	)
	if f := strings.TrimSpace(fromDate); f != "" {
		clauses = append(clauses, "as_of >= ?")
		args = append(args, f)
	}
	if t := strings.TrimSpace(toDate); t != "" {
		clauses = append(clauses, "as_of <= ?")
		args = append(args, t)
	}

	query := `SELECT as_of, source, points_json, fetched_at FROM treasury_yield_curves`
	if len(clauses) > 0 {
		query += ` WHERE ` + strings.Join(clauses, " AND ")
	}
	query += ` ORDER BY as_of DESC`
	if limit > 0 {
		query += ` LIMIT ?`
		args = append(args, limit)
	}

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []TreasuryCurveRecord{}
	for rows.Next() {
		var rec TreasuryCurveRecord
		if err := rows.Scan(&rec.AsOf, &rec.Source, &rec.PointsJSON, &rec.FetchedAt); err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

// --- Market Data Jobs CRUD ---

type marketDataJobConfigPayload struct {
	Symbols     []string `json:"symbols"`
	FromDate    string   `json:"from_date"`
	ToDate      string   `json:"to_date"`
	MinDTE      int      `json:"min_dte"`
	MaxDTE      int      `json:"max_dte"`
	Force       bool     `json:"force"`
	Concurrency int      `json:"concurrency"`
}

type marketDataJobProgressPayload struct {
	TotalUnits     int     `json:"total_units"`
	CompletedUnits int     `json:"completed_units"`
	SkippedUnits   int     `json:"skipped_units"`
	FailedUnits    int     `json:"failed_units"`
	BytesWritten   int64   `json:"bytes_written"`
	CostUSD        float64 `json:"cost_usd"`
	CurrentItem    string  `json:"current_item"`
}

const marketDataJobSelectCols = `id, source, experiment_id, status, config_json, progress_json, error_msg, created_at, started_at, finished_at`

func scanMarketDataJob(sc rowScanner) (MarketDataJobRecord, error) {
	var (
		rec          MarketDataJobRecord
		experimentID sql.NullInt64
		configJSON   string
		progressJSON string
		startedAt    sql.NullString
		finishedAt   sql.NullString
	)
	err := sc.Scan(
		&rec.ID, &rec.Source, &experimentID, &rec.Status, &configJSON, &progressJSON,
		&rec.ErrorMsg, &rec.CreatedAt, &startedAt, &finishedAt,
	)
	if err != nil {
		return MarketDataJobRecord{}, err
	}
	if experimentID.Valid {
		v := experimentID.Int64
		rec.ExperimentID = &v
	}
	if startedAt.Valid {
		v := startedAt.String
		rec.StartedAt = &v
	}
	if finishedAt.Valid {
		v := normalizeTimestampRFC3339(finishedAt.String)
		rec.FinishedAt = &v
	}
	rec.CreatedAt = normalizeTimestampRFC3339(rec.CreatedAt)
	if strings.TrimSpace(configJSON) != "" {
		var cfg marketDataJobConfigPayload
		if err := json.Unmarshal([]byte(configJSON), &cfg); err != nil {
			return MarketDataJobRecord{}, fmt.Errorf("unmarshal market_data_job %d config_json: %w", rec.ID, err)
		}
		rec.Symbols = cfg.Symbols
		rec.FromDate = cfg.FromDate
		rec.ToDate = cfg.ToDate
		rec.MinDTE = cfg.MinDTE
		rec.MaxDTE = cfg.MaxDTE
		rec.Force = cfg.Force
		rec.Concurrency = cfg.Concurrency
	}
	if rec.Symbols == nil {
		rec.Symbols = []string{}
	}
	if strings.TrimSpace(progressJSON) != "" {
		var prog marketDataJobProgressPayload
		if err := json.Unmarshal([]byte(progressJSON), &prog); err != nil {
			return MarketDataJobRecord{}, fmt.Errorf("unmarshal market_data_job %d progress_json: %w", rec.ID, err)
		}
		rec.TotalUnits = prog.TotalUnits
		rec.CompletedUnits = prog.CompletedUnits
		rec.SkippedUnits = prog.SkippedUnits
		rec.FailedUnits = prog.FailedUnits
		rec.BytesWritten = prog.BytesWritten
		rec.CostUSD = prog.CostUSD
		rec.CurrentItem = prog.CurrentItem
	}
	return rec, nil
}

func marshalMarketDataJobPayloads(j MarketDataJobRecord) (string, string, error) {
	syms := j.Symbols
	if syms == nil {
		syms = []string{}
	}
	cfgBytes, err := json.Marshal(marketDataJobConfigPayload{
		Symbols:     syms,
		FromDate:    j.FromDate,
		ToDate:      j.ToDate,
		MinDTE:      j.MinDTE,
		MaxDTE:      j.MaxDTE,
		Force:       j.Force,
		Concurrency: j.Concurrency,
	})
	if err != nil {
		return "", "", err
	}
	progBytes, err := json.Marshal(marketDataJobProgressPayload{
		TotalUnits:     j.TotalUnits,
		CompletedUnits: j.CompletedUnits,
		SkippedUnits:   j.SkippedUnits,
		FailedUnits:    j.FailedUnits,
		BytesWritten:   j.BytesWritten,
		CostUSD:        j.CostUSD,
		CurrentItem:    j.CurrentItem,
	})
	if err != nil {
		return "", "", err
	}
	return string(cfgBytes), string(progBytes), nil
}

// CreateMarketDataJob inserts a new market data download job and returns the persisted record.
func (s *SQLiteStore) CreateMarketDataJob(j MarketDataJobRecord) (MarketDataJobRecord, error) {
	if strings.TrimSpace(j.Source) == "" {
		j.Source = "manual"
	}
	if strings.TrimSpace(j.Status) == "" {
		j.Status = "queued"
	}
	if j.Concurrency <= 0 {
		j.Concurrency = 8
	}
	j.Symbols = splitSymbols(normalizeSymbols(j.Symbols))
	cfgJSON, progJSON, err := marshalMarketDataJobPayloads(j)
	if err != nil {
		return MarketDataJobRecord{}, err
	}
	var expArg any
	if j.ExperimentID != nil {
		expArg = *j.ExperimentID
	}
	res, err := s.db.Exec(
		`INSERT INTO market_data_jobs (
			source, experiment_id, status, config_json, progress_json, error_msg, created_at, started_at, finished_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		j.Source, expArg, j.Status, cfgJSON, progJSON, j.ErrorMsg, s.nowUTC(), j.StartedAt, j.FinishedAt,
	)
	if err != nil {
		return MarketDataJobRecord{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return MarketDataJobRecord{}, err
	}
	created, err := s.GetMarketDataJob(id)
	if err != nil {
		return MarketDataJobRecord{}, err
	}
	if created == nil {
		return MarketDataJobRecord{}, fmt.Errorf("created market data job %d not found", id)
	}
	return *created, nil
}

// UpdateMarketDataJob updates a job's status, progress, timestamps, and error message.
func (s *SQLiteStore) UpdateMarketDataJob(j MarketDataJobRecord) error {
	_, progJSON, err := marshalMarketDataJobPayloads(j)
	if err != nil {
		return err
	}
	res, err := s.db.Exec(
		`UPDATE market_data_jobs SET
			status = ?, progress_json = ?, error_msg = ?, started_at = ?, finished_at = ?
		WHERE id = ?`,
		j.Status, progJSON, j.ErrorMsg, j.StartedAt, j.FinishedAt, j.ID,
	)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// GetMarketDataJob returns a market data job by ID, or nil if not found.
func (s *SQLiteStore) GetMarketDataJob(id int64) (*MarketDataJobRecord, error) {
	row := s.db.QueryRow(`SELECT `+marketDataJobSelectCols+` FROM market_data_jobs WHERE id = ?`, id)
	rec, err := scanMarketDataJob(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &rec, nil
}

// ListMarketDataJobs returns persisted market data jobs ordered newest first.
func (s *SQLiteStore) ListMarketDataJobs(limit int) ([]MarketDataJobRecord, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.db.Query(`SELECT `+marketDataJobSelectCols+` FROM market_data_jobs ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []MarketDataJobRecord{}
	for rows.Next() {
		rec, err := scanMarketDataJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

// DeleteMarketDataJob deletes a market data job record by ID.
func (s *SQLiteStore) DeleteMarketDataJob(id int64) error {
	_, err := s.db.Exec(`DELETE FROM market_data_jobs WHERE id = ?`, id)
	return err
}

// CancelInterruptedMarketDataJobs marks any queued/running jobs left over from a prior process as canceled.
func (s *SQLiteStore) CancelInterruptedMarketDataJobs() (int64, error) {
	res, err := s.db.Exec(
		`UPDATE market_data_jobs
		SET status = 'canceled', error_msg = 'interrupted by server restart', finished_at = ?
		WHERE status IN ('queued', 'running')`,
		s.nowUTC(),
	)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// FailInterruptedExperiments marks any queued/running experiments left over from a prior process as failed.
func (s *SQLiteStore) FailInterruptedExperiments() (int64, error) {
	res, err := s.db.Exec(
		`UPDATE experiments
		SET status = 'failed', error_msg = 'interrupted by server restart', finished_at = ?
		WHERE status IN ('queued', 'running')`,
		s.nowUTC(),
	)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// UpdateTradeGroupPeakProfit updates the peak profit fraction watermark for an open trade group.
func (s *SQLiteStore) UpdateTradeGroupPeakProfit(id int64, peakProfitFrac float64) error {
	whereExp, expArgs := s.expWhere("experiment_id")
	args := append([]any{peakProfitFrac, s.nowUTC(), id}, expArgs...)
	res, err := s.db.Exec(
		`UPDATE trade_groups SET peak_profit_frac = ?, updated_at = ? WHERE id = ? AND `+whereExp,
		args...,
	)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// UpsertAccountEquitySnapshot inserts or updates the daily equity snapshot for (broker_account_id, trading_date).
func (s *SQLiteStore) UpsertAccountEquitySnapshot(snap AccountEquitySnapshotRecord) error {
	ts := strings.TrimSpace(snap.Timestamp)
	if ts == "" {
		ts = s.nowUTC()
	}
	_, err := s.db.Exec(
		`INSERT INTO account_equity_snapshots (
			broker_account_id, trading_date, ts, total_equity, total_cash, option_bp, unrealized_pl, realized_pl
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(broker_account_id, trading_date) DO UPDATE SET
			ts = excluded.ts,
			total_equity = excluded.total_equity,
			total_cash = excluded.total_cash,
			option_bp = excluded.option_bp,
			unrealized_pl = excluded.unrealized_pl,
			realized_pl = excluded.realized_pl`,
		snap.BrokerAccountID, strings.TrimSpace(snap.TradingDate), ts,
		snap.TotalEquity, snap.TotalCash, snap.OptionBP, snap.UnrealizedPL, snap.RealizedPL,
	)
	return err
}

// ListAccountEquitySnapshots returns the newest `limit` daily equity snapshots for brokerAccountID ordered by trading_date ascending.
func (s *SQLiteStore) ListAccountEquitySnapshots(brokerAccountID int64, fromDate, toDate string, limit int) ([]AccountEquitySnapshotRecord, error) {
	if limit <= 0 {
		limit = 365
	}
	clauses := []string{"broker_account_id = ?"}
	args := []any{brokerAccountID}
	if d := strings.TrimSpace(fromDate); d != "" {
		clauses = append(clauses, "trading_date >= ?")
		args = append(args, d)
	}
	if d := strings.TrimSpace(toDate); d != "" {
		clauses = append(clauses, "trading_date <= ?")
		args = append(args, d)
	}
	args = append(args, limit)
	query := `SELECT id, broker_account_id, trading_date, ts, total_equity, total_cash, option_bp, unrealized_pl, realized_pl
		FROM (
			SELECT id, broker_account_id, trading_date, ts, total_equity, total_cash, option_bp, unrealized_pl, realized_pl
			FROM account_equity_snapshots
			WHERE ` + strings.Join(clauses, " AND ") + `
			ORDER BY trading_date DESC
			LIMIT ?
		)
		ORDER BY trading_date ASC`
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []AccountEquitySnapshotRecord{}
	for rows.Next() {
		var rec AccountEquitySnapshotRecord
		if err := rows.Scan(
			&rec.ID, &rec.BrokerAccountID, &rec.TradingDate, &rec.Timestamp,
			&rec.TotalEquity, &rec.TotalCash, &rec.OptionBP, &rec.UnrealizedPL, &rec.RealizedPL,
		); err != nil {
			return nil, err
		}
		rec.Timestamp = normalizeTimestampRFC3339(rec.Timestamp)
		out = append(out, rec)
	}
	return out, rows.Err()
}

// GetAccountRealizedPL sums cumulative realized_pl across all live/sandbox trade_groups belonging to brokerAccountID.
func (s *SQLiteStore) GetAccountRealizedPL(brokerAccountID int64) (float64, error) {
	whereExp, args := s.expWhere("experiment_id")
	args = append(args, brokerAccountID)
	var sum float64
	err := s.db.QueryRow(
		`SELECT COALESCE(SUM(realized_pl), 0) FROM trade_groups WHERE `+whereExp+` AND broker_account_id = ?`,
		args...,
	).Scan(&sum)
	return sum, err
}

// CreatePortfolio atomically persists a saved portfolio header and its daily equity curve points.
func (s *SQLiteStore) CreatePortfolio(p PortfolioRecord, points []PortfolioEquityPointRecord) (PortfolioRecord, error) {
	if p.ConfigJSON == "" {
		p.ConfigJSON = "{}"
	}
	if p.SummaryJSON == "" {
		p.SummaryJSON = "{}"
	}
	if p.DateAlignment == "" {
		p.DateAlignment = "overlap"
	}
	if p.WeightingMode == "" {
		p.WeightingMode = "manual"
	}
	createdAt := s.nowUTC()

	tx, err := s.db.Begin()
	if err != nil {
		return PortfolioRecord{}, err
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.Exec(
		`INSERT INTO portfolios (
			name, notes, benchmark_symbol, date_alignment, weighting_mode,
			from_date, to_date, initial_capital, config_json, summary_json, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.Name, p.Notes, p.BenchmarkSymbol, p.DateAlignment, p.WeightingMode,
		p.FromDate, p.ToDate, p.InitialCapital, p.ConfigJSON, p.SummaryJSON, createdAt,
	)
	if err != nil {
		return PortfolioRecord{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return PortfolioRecord{}, err
	}
	p.ID = id
	p.CreatedAt = normalizeTimestampRFC3339(createdAt)

	if len(points) > 0 {
		stmt, err := tx.Prepare(
			`INSERT INTO portfolio_equity_points (
				portfolio_id, trading_date, total_equity, daily_return, cum_return_pct, drawdown_pct, benchmark_cum_return_pct
			) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		)
		if err != nil {
			return PortfolioRecord{}, err
		}
		defer stmt.Close()

		for _, pt := range points {
			var benchVal any
			if pt.BenchmarkCumReturnPct != nil {
				benchVal = *pt.BenchmarkCumReturnPct
			}
			if _, err := stmt.Exec(
				id, pt.TradingDate, pt.TotalEquity, pt.DailyReturn, pt.CumReturnPct, pt.DrawdownPct, benchVal,
			); err != nil {
				return PortfolioRecord{}, err
			}
		}
	}

	if err := tx.Commit(); err != nil {
		return PortfolioRecord{}, err
	}
	return p, nil
}

// GetPortfolio fetches a single saved portfolio by ID, returning (nil, nil) if not found.
func (s *SQLiteStore) GetPortfolio(id int64) (*PortfolioRecord, error) {
	var rec PortfolioRecord
	err := s.db.QueryRow(
		`SELECT id, name, notes, benchmark_symbol, date_alignment, weighting_mode,
			from_date, to_date, initial_capital, config_json, summary_json, created_at
		FROM portfolios WHERE id = ?`,
		id,
	).Scan(
		&rec.ID, &rec.Name, &rec.Notes, &rec.BenchmarkSymbol, &rec.DateAlignment, &rec.WeightingMode,
		&rec.FromDate, &rec.ToDate, &rec.InitialCapital, &rec.ConfigJSON, &rec.SummaryJSON, &rec.CreatedAt,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rec.CreatedAt = normalizeTimestampRFC3339(rec.CreatedAt)
	return &rec, nil
}

// ListPortfolios returns recent saved portfolios ordered by id descending.
func (s *SQLiteStore) ListPortfolios(limit int) ([]PortfolioRecord, error) {
	return s.QueryPortfolios(PortfolioListQuery{Limit: limit})
}

// QueryPortfolios returns SQL-sorted saved portfolios up to limit.
func (s *SQLiteStore) QueryPortfolios(q PortfolioListQuery) ([]PortfolioRecord, error) {
	limit := q.Limit
	if limit <= 0 {
		limit = 50
	}
	dir := "DESC"
	if strings.EqualFold(strings.TrimSpace(q.SortDir), "asc") {
		dir = "ASC"
	}

	const benchSink = "CASE WHEN COALESCE(json_extract(summary_json, '$.benchmark.available'), 0) = 1 THEN 0 ELSE 1 END ASC"
	var orderBy string
	switch strings.ToLower(strings.TrimSpace(q.SortBy)) {
	case "", "created_at":
		orderBy = "id " + dir
	case "sharpe_ratio":
		orderBy = "COALESCE(json_extract(summary_json, '$.sharpe_ratio'), 0) " + dir + ", id DESC"
	case "total_return_pct":
		orderBy = "COALESCE(json_extract(summary_json, '$.total_return_pct'), 0) " + dir + ", id DESC"
	case "annualized_return_pct":
		orderBy = "COALESCE(json_extract(summary_json, '$.annualized_return_pct'), 0) " + dir + ", id DESC"
	case "max_drawdown_pct":
		orderBy = "COALESCE(json_extract(summary_json, '$.max_drawdown_pct'), 0) " + dir + ", id DESC"
	case "calmar_ratio":
		orderBy = "COALESCE(json_extract(summary_json, '$.calmar_ratio'), 0) " + dir + ", id DESC"
	case "romad":
		orderBy = "COALESCE(json_extract(summary_json, '$.romad'), 0) " + dir + ", id DESC"
	case "alpha_pct":
		orderBy = benchSink + ", COALESCE(json_extract(summary_json, '$.benchmark.alpha_pct'), 0) " + dir + ", id DESC"
	case "beta":
		orderBy = benchSink + ", COALESCE(json_extract(summary_json, '$.benchmark.beta'), 0) " + dir + ", id DESC"
	default:
		orderBy = "id " + dir
	}

	rows, err := s.db.Query(
		`SELECT id, name, notes, benchmark_symbol, date_alignment, weighting_mode,
			from_date, to_date, initial_capital, config_json, summary_json, created_at
		FROM portfolios ORDER BY `+orderBy+` LIMIT ?`,
		limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []PortfolioRecord{}
	for rows.Next() {
		var rec PortfolioRecord
		if err := rows.Scan(
			&rec.ID, &rec.Name, &rec.Notes, &rec.BenchmarkSymbol, &rec.DateAlignment, &rec.WeightingMode,
			&rec.FromDate, &rec.ToDate, &rec.InitialCapital, &rec.ConfigJSON, &rec.SummaryJSON, &rec.CreatedAt,
		); err != nil {
			return nil, err
		}
		rec.CreatedAt = normalizeTimestampRFC3339(rec.CreatedAt)
		out = append(out, rec)
	}
	return out, rows.Err()
}

// DeletePortfolio deletes a saved portfolio and its equity curve points.
func (s *SQLiteStore) DeletePortfolio(id int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.Exec(`DELETE FROM portfolio_equity_points WHERE portfolio_id = ?`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM portfolios WHERE id = ?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

// ListPortfolioEquityPoints returns all daily equity points for a saved portfolio ordered chronologically.
func (s *SQLiteStore) ListPortfolioEquityPoints(portfolioID int64) ([]PortfolioEquityPointRecord, error) {
	rows, err := s.db.Query(
		`SELECT id, portfolio_id, trading_date, total_equity, daily_return, cum_return_pct, drawdown_pct, benchmark_cum_return_pct
		FROM portfolio_equity_points WHERE portfolio_id = ? ORDER BY trading_date ASC, id ASC`,
		portfolioID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []PortfolioEquityPointRecord{}
	for rows.Next() {
		var pt PortfolioEquityPointRecord
		var bench sql.NullFloat64
		if err := rows.Scan(
			&pt.ID, &pt.PortfolioID, &pt.TradingDate, &pt.TotalEquity,
			&pt.DailyReturn, &pt.CumReturnPct, &pt.DrawdownPct, &bench,
		); err != nil {
			return nil, err
		}
		if bench.Valid {
			v := bench.Float64
			pt.BenchmarkCumReturnPct = &v
		}
		out = append(out, pt)
	}
	return out, rows.Err()
}

// CountPortfolioEquityPoints returns equity point counts keyed by portfolio ID in a single GROUP BY query.
func (s *SQLiteStore) CountPortfolioEquityPoints(portfolioIDs []int64) (map[int64]int, error) {
	counts := make(map[int64]int, len(portfolioIDs))
	if len(portfolioIDs) == 0 {
		return counts, nil
	}
	placeholders := make([]string, len(portfolioIDs))
	args := make([]any, len(portfolioIDs))
	for i, id := range portfolioIDs {
		placeholders[i] = "?"
		args[i] = id
	}
	rows, err := s.db.Query(
		`SELECT portfolio_id, COUNT(*) FROM portfolio_equity_points WHERE portfolio_id IN (`+strings.Join(placeholders, ",")+`) GROUP BY portfolio_id`,
		args...,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var pid int64
		var cnt int
		if err := rows.Scan(&pid, &cnt); err != nil {
			return nil, err
		}
		counts[pid] = cnt
	}
	return counts, rows.Err()
}
