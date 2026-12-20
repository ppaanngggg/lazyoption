package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
)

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
			strategy_id, strategy_name, broker_account_id, broker_account_name, signal_id, run_id, broker_order_id, client_tag, mode,
			symbol, structure, expiration, legs_json, contract_key, quantity, filled_quantity, order_type, duration,
			limit_price, initial_limit_price, avg_fill_price, collateral, max_profit, max_loss, status, trigger_source,
			order_intent, trade_group_id, error_msg, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		stratArg, o.StrategyName, brokerAccArg, o.BrokerAccountName, sigArg, runArg, o.BrokerOrderID, o.ClientTag, o.Mode,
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

func trimNonEmptyStrings(items []string) []string {
	if len(items) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(items))
	out := make([]string, 0, len(items))
	for _, raw := range items {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		if _, dup := seen[s]; dup {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out
}

func appendTradeOrderFilterClauses(clauses []string, args []any, f TradeOrderFilter) ([]string, []any) {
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
	if ids := trimNonEmptyStrings(f.BrokerOrderIDs); len(ids) > 0 {
		placeholders := make([]string, len(ids))
		for i, id := range ids {
			placeholders[i] = "?"
			args = append(args, id)
		}
		clauses = append(clauses, "broker_order_id IN ("+strings.Join(placeholders, ",")+")")
	}
	if tags := trimNonEmptyStrings(f.ClientTags); len(tags) > 0 {
		placeholders := make([]string, len(tags))
		for i, tag := range tags {
			placeholders[i] = "?"
			args = append(args, tag)
		}
		clauses = append(clauses, "client_tag IN ("+strings.Join(placeholders, ",")+")")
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

func (s *SQLiteStore) buildTradeOrderWhere(f TradeOrderFilter) ([]string, []any) {
	return appendTradeOrderFilterClauses(nil, nil, f)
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

// UpdateTradeOrderStatus updates order status in one write, optionally including actual fill risk metrics.
func (s *SQLiteStore) UpdateTradeOrderStatus(id int64, status string, filledQuantity int, avgFillPrice float64, errMsg string, filledAt string, risk *TradeOrderRisk) error {
	nowTS := s.nowUTC()
	isFilled := strings.EqualFold(strings.TrimSpace(status), "filled")
	fillTS := strings.TrimSpace(filledAt)
	if isFilled && fillTS == "" {
		fillTS = nowTS
	}
	if risk != nil {
		if isFilled {
			_, err := s.db.Exec(
				`UPDATE trade_orders SET status = ?, filled_quantity = ?, avg_fill_price = ?, error_msg = ?, filled_at = COALESCE(filled_at, ?), collateral = ?, max_profit = ?, max_loss = ?, updated_at = ? WHERE id = ?`,
				status, filledQuantity, avgFillPrice, errMsg, fillTS, risk.Collateral, risk.MaxProfit, risk.MaxLoss, nowTS, id,
			)
			return err
		}
		_, err := s.db.Exec(
			`UPDATE trade_orders SET status = ?, filled_quantity = ?, avg_fill_price = ?, error_msg = ?, collateral = ?, max_profit = ?, max_loss = ?, updated_at = ? WHERE id = ?`,
			status, filledQuantity, avgFillPrice, errMsg, risk.Collateral, risk.MaxProfit, risk.MaxLoss, nowTS, id,
		)
		return err
	}
	if isFilled {
		_, err := s.db.Exec(
			`UPDATE trade_orders SET status = ?, filled_quantity = ?, avg_fill_price = ?, error_msg = ?, filled_at = COALESCE(filled_at, ?), updated_at = ? WHERE id = ?`,
			status, filledQuantity, avgFillPrice, errMsg, fillTS, nowTS, id,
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
	var count int
	err := s.db.QueryRow(
		`SELECT (
			SELECT COUNT(*) FROM trade_groups tg
			WHERE tg.strategy_id = ?
			  AND LOWER(tg.status) = 'open'
			  AND tg.remaining_quantity > 0
			  AND (tg.expiration = '' OR tg.expiration >= ?)
		) + (
			SELECT COUNT(*) FROM trade_orders o
			WHERE o.strategy_id = ?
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
		strategyID, today, strategyID, today, today,
	).Scan(&count)
	return count, err
}

// CountActiveOrdersForAccountStrategy counts open TradeGroups plus working/unlinked-filled opening orders
// for a specific strategy within a specific broker account.
func (s *SQLiteStore) CountActiveOrdersForAccountStrategy(brokerAccountID, strategyID int64, today string) (int, error) {
	var count int
	err := s.db.QueryRow(
		`SELECT (
			SELECT COUNT(*) FROM trade_groups tg
			WHERE tg.broker_account_id = ?
			  AND tg.strategy_id = ?
			  AND LOWER(tg.status) = 'open'
			  AND tg.remaining_quantity > 0
			  AND (tg.expiration = '' OR tg.expiration >= ?)
		) + (
			SELECT COUNT(*) FROM trade_orders o
			WHERE o.broker_account_id = ?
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
		brokerAccountID, strategyID, today, brokerAccountID, strategyID, today, today,
	).Scan(&count)
	return count, err
}

// CountActiveOrdersForAccount counts open TradeGroups plus working/unlinked-filled opening orders across all strategies
// belonging to the given brokerAccountID (or all strategies if brokerAccountID == nil).
func (s *SQLiteStore) CountActiveOrdersForAccount(brokerAccountID *int64, today string) (int, error) {
	tgAccClause := ""
	oAccClause := ""
	args := make([]any, 0, 5)
	if brokerAccountID != nil {
		tgAccClause = " AND tg.broker_account_id = ?"
		oAccClause = " AND o.broker_account_id = ?"
		args = append(args, *brokerAccountID)
	}
	args = append(args, today)
	if brokerAccountID != nil {
		args = append(args, *brokerAccountID)
	}
	args = append(args, today, today)

	var count int
	err := s.db.QueryRow(
		`SELECT (
			SELECT COUNT(*) FROM trade_groups tg
			WHERE 1=1`+tgAccClause+`
			  AND LOWER(tg.status) = 'open'
			  AND tg.remaining_quantity > 0
			  AND (tg.expiration = '' OR tg.expiration >= ?)
		) + (
			SELECT COUNT(*) FROM trade_orders o
			WHERE 1=1`+oAccClause+`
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
	var args []any
	accClause := ""
	if brokerAccountID != nil {
		accClause = " AND broker_account_id = ?"
		args = append(args, *brokerAccountID)
	}
	args = append(args, startUTC, endUTC)
	var count int
	err := s.db.QueryRow(
		`SELECT COUNT(*) FROM trade_orders
		 WHERE 1=1`+accClause+`
		   AND LOWER(COALESCE(NULLIF(order_intent, ''), 'open')) != 'close'
		   AND (LOWER(status) NOT IN ('rejected', 'canceled', 'cancelled', 'expired', 'error') OR filled_quantity > 0)
		   AND created_at >= ? AND created_at < ?`,
		args...,
	).Scan(&count)
	return count, err
}

// HasActiveOrderForContracts checks whether an open TradeGroup or working opening order already exists for a strategy and contract signature.
func (s *SQLiteStore) HasActiveOrderForContracts(strategyID int64, contractKey string, today string) (bool, error) {
	var count int
	err := s.db.QueryRow(
		`SELECT (
			SELECT COUNT(*) FROM trade_groups tg
			WHERE tg.strategy_id = ?
			  AND tg.contract_key = ?
			  AND LOWER(tg.status) = 'open'
			  AND tg.remaining_quantity > 0
			  AND (tg.expiration = '' OR tg.expiration >= ?)
		) + (
			SELECT COUNT(*) FROM trade_orders o
			WHERE o.strategy_id = ?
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
		strategyID, contractKey, today, strategyID, contractKey, today, today,
	).Scan(&count)
	return count > 0, err
}

// HasActiveOrderForAccountStrategyContracts checks whether an open TradeGroup or working opening order
// already exists for a (brokerAccountID, strategyID, contractKey) tuple.
func (s *SQLiteStore) HasActiveOrderForAccountStrategyContracts(brokerAccountID, strategyID int64, contractKey string, today string) (bool, error) {
	var count int
	err := s.db.QueryRow(
		`SELECT (
			SELECT COUNT(*) FROM trade_groups tg
			WHERE tg.broker_account_id = ?
			  AND tg.strategy_id = ?
			  AND tg.contract_key = ?
			  AND LOWER(tg.status) = 'open'
			  AND tg.remaining_quantity > 0
			  AND (tg.expiration = '' OR tg.expiration >= ?)
		) + (
			SELECT COUNT(*) FROM trade_orders o
			WHERE o.broker_account_id = ?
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
		brokerAccountID, strategyID, contractKey, today, brokerAccountID, strategyID, contractKey, today, today,
	).Scan(&count)
	return count > 0, err
}

// GetStrategyPerformance aggregates order metrics per strategy directly in SQL without row-limit truncation.
// When brokerAccountID is non-nil, metrics are scoped strictly to that broker account (seeding strategies
// currently bound to the account plus any strategies with historical orders on that account).
func (s *SQLiteStore) GetStrategyPerformance(brokerAccountID *int64) ([]StrategyPerformance, error) {
	byID := make(map[int64]*StrategyPerformance)
	var ordered []*StrategyPerformance

	if brokerAccountID != nil {
		bindings, err := s.ListAccountStrategies(AccountStrategyFilter{BrokerAccountID: brokerAccountID})
		if err != nil {
			return nil, err
		}
		for _, b := range bindings {
			if _, exists := byID[b.StrategyID]; exists {
				continue
			}
			perf := &StrategyPerformance{
				StrategyID:   b.StrategyID,
				StrategyName: b.StrategyName,
				Structure:    b.StrategyStructure,
			}
			byID[b.StrategyID] = perf
			ordered = append(ordered, perf)
		}
	} else {
		strategies, err := s.ListStrategies()
		if err != nil {
			return nil, err
		}
		for _, st := range strategies {
			perf := &StrategyPerformance{
				StrategyID:   st.ID,
				StrategyName: st.Name,
				Structure:    st.Structure,
			}
			byID[st.ID] = perf
			ordered = append(ordered, perf)
		}
	}

	whereClause := "WHERE strategy_id IS NOT NULL"
	var args []any
	if brokerAccountID != nil {
		whereClause += " AND broker_account_id = ?"
		args = append(args, *brokerAccountID)
	}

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
	` + whereClause + `
	GROUP BY strategy_id
	ORDER BY strategy_id ASC`

	rows, err := s.db.Query(query, args...)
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
