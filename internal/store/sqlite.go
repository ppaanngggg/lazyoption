package store

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// SQLiteStore wraps SQLite persistence for LazyOption.
type SQLiteStore struct {
	db      *sql.DB
	dataDir string
	nowFunc func() time.Time
}

var _ Store = (*SQLiteStore)(nil)

// Open opens (or creates) the SQLite database in dataDir and returns a Store.
func Open(dataDir string) (Store, error) {
	return OpenSQLite(dataDir)
}

// OpenSQLite opens (or creates) the SQLite database in dataDir and initializes the schema.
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

// Close closes the underlying database connection.
func (s *SQLiteStore) Close() error {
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
	order_count INTEGER NOT NULL DEFAULT 0,
	error_msg TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (broker_account_id, run_id)
);

CREATE INDEX IF NOT EXISTS idx_account_scan_runs_run ON account_scan_runs(run_id);

CREATE TABLE IF NOT EXISTS scan_runs (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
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

CREATE TABLE IF NOT EXISTS signals (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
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

CREATE TABLE IF NOT EXISTS trade_orders (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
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
CREATE INDEX IF NOT EXISTS idx_trade_orders_run_id ON trade_orders(run_id);
CREATE INDEX IF NOT EXISTS idx_trade_orders_group_id ON trade_orders(trade_group_id);

CREATE TABLE IF NOT EXISTS trade_groups (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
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

CREATE INDEX IF NOT EXISTS idx_trade_groups_acc_status ON trade_groups(broker_account_id, status);
CREATE INDEX IF NOT EXISTS idx_trade_groups_open_order_id ON trade_groups(open_order_id);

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

CREATE TABLE IF NOT EXISTS experiment_scan_runs (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	experiment_id INTEGER NOT NULL,
	trigger_type TEXT NOT NULL,
	strategy_id INTEGER,
	strategy_name TEXT NOT NULL DEFAULT '',
	mode TEXT NOT NULL,
	status TEXT NOT NULL,
	signal_count INTEGER NOT NULL DEFAULT 0,
	order_count INTEGER NOT NULL DEFAULT 0,
	error_msg TEXT NOT NULL DEFAULT '',
	diagnostics_json TEXT NOT NULL DEFAULT '{}',
	started_at DATETIME DEFAULT CURRENT_TIMESTAMP,
	finished_at DATETIME
);

CREATE INDEX IF NOT EXISTS idx_exp_scan_runs_exp_id ON experiment_scan_runs(experiment_id, id);

CREATE TABLE IF NOT EXISTS experiment_signals (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	experiment_id INTEGER NOT NULL,
	strategy_id INTEGER,
	strategy_name TEXT NOT NULL DEFAULT '',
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

CREATE INDEX IF NOT EXISTS idx_exp_signals_exp_run ON experiment_signals(experiment_id, run_id);

CREATE TABLE IF NOT EXISTS experiment_trade_orders (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	experiment_id INTEGER NOT NULL,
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

CREATE INDEX IF NOT EXISTS idx_exp_trade_orders_exp_id ON experiment_trade_orders(experiment_id, id);
CREATE INDEX IF NOT EXISTS idx_exp_trade_orders_exp_run ON experiment_trade_orders(experiment_id, run_id);
CREATE INDEX IF NOT EXISTS idx_exp_trade_orders_exp_group ON experiment_trade_orders(experiment_id, trade_group_id);

CREATE TABLE IF NOT EXISTS experiment_trade_groups (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	experiment_id INTEGER NOT NULL,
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

CREATE INDEX IF NOT EXISTS idx_exp_trade_groups_exp_id ON experiment_trade_groups(experiment_id, id);
CREATE INDEX IF NOT EXISTS idx_exp_trade_groups_exp_open_ord ON experiment_trade_groups(experiment_id, open_order_id);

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

type rowScanner interface {
	Scan(dest ...any) error
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func dedupePositiveIDs(ids []int64) []int64 {
	if len(ids) == 0 {
		return nil
	}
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

func normalizeTimestampRFC3339(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	for _, layout := range []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05.999999999-07:00",
		"2006-01-02 15:04:05.999999999",
		"2006-01-02 15:04:05",
	} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC().Format(time.RFC3339)
		}
	}
	return s
}
