package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
)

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
		`INSERT INTO scan_runs (trigger_type, strategy_id, mode, status, started_at) VALUES (?, ?, ?, 'running', ?)`,
		triggerType, stratArg, mode, s.nowUTC(),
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
	return s.ListScanRunsFiltered(ScanRunFilter{Limit: limit})
}

// ListScanRunsFiltered returns recent scan runs ordered newest first with optional broker account and strategy filters.
// When BrokerAccountID is set, OrderCount and ErrorMsg reflect that account's isolated outcome from account_scan_runs.
func (s *SQLiteStore) ListScanRunsFiltered(f ScanRunFilter) ([]ScanRunRecord, error) {
	limit := f.Limit
	if limit <= 0 {
		limit = 50
	}

	var (
		query strings.Builder
		args  []any
	)
	if f.BrokerAccountID != nil {
		query.WriteString(
			`SELECT sr.id, sr.trigger_type, sr.strategy_id, COALESCE(NULLIF(asr.strategy_name, ''), st.name, ''), sr.mode, sr.status, sr.signal_count, asr.order_count, asr.error_msg, sr.diagnostics_json, sr.started_at, sr.finished_at
			 FROM scan_runs sr
			 INNER JOIN account_scan_runs asr ON asr.run_id = sr.id
			 LEFT JOIN strategies st ON st.id = sr.strategy_id
			 WHERE asr.broker_account_id = ?`,
		)
		args = append(args, *f.BrokerAccountID)
		if f.StrategyID != nil {
			query.WriteString(` AND sr.strategy_id = ?`)
			args = append(args, *f.StrategyID)
		}
	} else {
		query.WriteString(`SELECT ` + scanRunSelectCols + `
			 FROM scan_runs sr
			 LEFT JOIN strategies st ON st.id = sr.strategy_id`)
		if f.StrategyID != nil {
			query.WriteString(` WHERE sr.strategy_id = ?`)
			args = append(args, *f.StrategyID)
		}
	}
	query.WriteString(` ORDER BY sr.id DESC LIMIT ?`)
	args = append(args, limit)

	rows, err := s.db.Query(query.String(), args...)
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

// UpdateAccountScanRunOutcome persists per-account execution outcome (order count and error message)
// for a scan run delivered to brokerAccountID so accounts never see another account's errors or order counts.
func (s *SQLiteStore) UpdateAccountScanRunOutcome(brokerAccountID, runID int64, orderCount int, errorMsg string) error {
	if brokerAccountID <= 0 || runID <= 0 {
		return nil
	}
	_, err := s.db.Exec(
		`UPDATE account_scan_runs SET order_count = ?, error_msg = ? WHERE broker_account_id = ? AND run_id = ?`,
		orderCount, errorMsg, brokerAccountID, runID,
	)
	return err
}

// ListScanRunsForAccount returns recent scan runs delivered to a specific broker account, newest first.
// OrderCount and ErrorMsg reflect this account's own execution outcome from account_scan_runs.
func (s *SQLiteStore) ListScanRunsForAccount(brokerAccountID int64, limit int) ([]ScanRunRecord, error) {
	accID := brokerAccountID
	return s.ListScanRunsFiltered(ScanRunFilter{
		BrokerAccountID: &accID,
		Limit:           limit,
	})
}

// GetLatestCompletedScanRun returns the newest scan run with status = 'completed', or nil if none exists.
func (s *SQLiteStore) GetLatestCompletedScanRun() (*ScanRunRecord, error) {
	row := s.db.QueryRow(
		`SELECT ` + scanRunSelectCols + `
		 FROM scan_runs sr
		 LEFT JOIN strategies st ON st.id = sr.strategy_id
		 WHERE sr.status = 'completed'
		 ORDER BY sr.id DESC LIMIT 1`,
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
			strategy_id, run_id, symbol, contract_symbol, underlying_price, structure,
			strike, expiration, dte, delta, premium, annual_return, pop,
			net_credit, max_profit, max_loss, collateral, breakevens_json, legs_json,
			net_delta, net_theta, sufficient_bp, pricing_mode, cost_basis, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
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

		pricingMode := sig.ValuationMode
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
			stratArg, runID, strings.ToUpper(strings.TrimSpace(sig.Symbol)), contractSym, sig.UnderlyingPrice, sig.Structure,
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
		&sig.NetDelta, &sig.NetTheta, &sufficientBP, &sig.ValuationMode, &sig.CostBasis, &sig.CreatedAt,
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

func appendSignalFilterClauses(clauses []string, args []any, f SignalFilter) ([]string, []any) {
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
	if f.MaxCollateral != nil {
		clauses = append(clauses, "s.collateral <= ?")
		args = append(args, *f.MaxCollateral+1e-9)
	}
	return clauses, args
}

func signalOrderBySQL(f SignalFilter) string {
	sortBy := strings.ToLower(strings.TrimSpace(f.SortBy))
	sortDir := strings.ToLower(strings.TrimSpace(f.SortDir))
	dirSQL := "DESC"
	if sortDir == "asc" {
		dirSQL = "ASC"
	}
	switch sortBy {
	case "annual_return":
		return ` ORDER BY s.annual_return ` + dirSQL + `, s.id ` + dirSQL
	case "net_credit":
		return ` ORDER BY s.net_credit ` + dirSQL + `, s.id ` + dirSQL
	case "time":
		return ` ORDER BY s.id ` + dirSQL
	default:
		if sortDir == "asc" || sortDir == "desc" {
			return ` ORDER BY s.id ` + dirSQL
		} else if f.RunID != nil {
			return ` ORDER BY s.id ASC`
		}
		return ` ORDER BY s.run_id DESC, s.id ASC`
	}
}

func (s *SQLiteStore) buildSignalWhere(f SignalFilter) (string, []string, []any) {
	fromSQL := `signals s`
	var clauses []string
	var args []any
	if f.BrokerAccountID != nil {
		fromSQL += ` INNER JOIN account_scan_runs asr ON asr.run_id = s.run_id`
		clauses = append(clauses, "asr.broker_account_id = ?")
		args = append(args, *f.BrokerAccountID)
	}
	clauses, args = appendSignalFilterClauses(clauses, args, f)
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
	query += signalOrderBySQL(f)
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
