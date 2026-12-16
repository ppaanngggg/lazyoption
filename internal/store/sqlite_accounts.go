package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
)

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
	if _, err := tx.Exec(`DELETE FROM account_equity_snapshots WHERE broker_account_id = ?`, id); err != nil {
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
	var sum float64
	err := s.db.QueryRow(
		`SELECT COALESCE(SUM(realized_pl), 0) FROM trade_groups WHERE broker_account_id = ?`,
		brokerAccountID,
	).Scan(&sum)
	return sum, err
}

