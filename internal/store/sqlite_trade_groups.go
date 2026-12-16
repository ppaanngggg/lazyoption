package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
)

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
			broker_account_id, broker_account_name, strategy_id, strategy_name, open_order_id,
			symbol, structure, expiration, legs_json, contract_key, open_quantity, remaining_quantity,
			entry_credit, collateral, realized_pl, peak_profit_frac, status, source, close_reason, notes,
			strategy_spec_json, exit_snapshot_json, opened_at, closed_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		brokerAccArg, g.BrokerAccountName, stratArg, g.StrategyName, openOrdArg,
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
	row := s.db.QueryRow(`SELECT `+tradeGroupSelectCols+` FROM trade_groups WHERE id = ?`, id)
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
	row := s.db.QueryRow(`SELECT `+tradeGroupSelectCols+` FROM trade_groups WHERE open_order_id = ? LIMIT 1`, openOrderID)
	rec, err := scanTradeGroup(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &rec, nil
}

func appendTradeGroupFilterClauses(clauses []string, args []any, f TradeGroupFilter) ([]string, []any) {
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

func (s *SQLiteStore) buildTradeGroupWhere(f TradeGroupFilter) ([]string, []any) {
	return appendTradeGroupFilterClauses(nil, nil, f)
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

	res, err := s.db.Exec(
		`UPDATE trade_groups
		 SET open_quantity = ?, remaining_quantity = ?, entry_credit = ?, collateral = ?, realized_pl = ?, peak_profit_frac = ?, status = ?, close_reason = ?, notes = ?,
		     exit_snapshot_json = ?, legs_json = ?, contract_key = ?, closed_at = ?, updated_at = ?
		 WHERE id = ?`,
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
	res, err := s.db.Exec(`DELETE FROM trade_groups WHERE id = ?`, id)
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

// UpdateTradeGroupPeakProfit updates the peak profit fraction watermark for an open trade group.
func (s *SQLiteStore) UpdateTradeGroupPeakProfit(id int64, peakProfitFrac float64) error {
	res, err := s.db.Exec(
		`UPDATE trade_groups SET peak_profit_frac = ?, updated_at = ? WHERE id = ?`,
		peakProfitFrac, s.nowUTC(), id,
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
