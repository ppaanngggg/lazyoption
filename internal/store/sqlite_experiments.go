package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	"lazyoption/internal/domain"
	"lazyoption/internal/engine"
)

const expScanRunSelectCols = `sr.id, sr.trigger_type, sr.strategy_id, sr.strategy_name, sr.mode, sr.status, sr.signal_count, sr.order_count, sr.error_msg, sr.diagnostics_json, sr.started_at, sr.finished_at`

// ListExperimentScanRuns returns scan runs persisted for an experiment, newest first.
func (s *SQLiteStore) ListExperimentScanRuns(experimentID int64, limit int) ([]ScanRunRecord, error) {
	if experimentID <= 0 {
		return []ScanRunRecord{}, nil
	}
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.db.Query(
		`SELECT `+expScanRunSelectCols+`
		 FROM experiment_scan_runs sr
		 WHERE sr.experiment_id = ?
		 ORDER BY sr.id DESC LIMIT ?`,
		experimentID, limit,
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

// QueryExperimentOrders returns filtered, paginated trade orders and total count for an experiment.
func (s *SQLiteStore) QueryExperimentOrders(experimentID int64, f TradeOrderFilter) ([]TradeOrderRecord, int, error) {
	if experimentID <= 0 {
		return []TradeOrderRecord{}, 0, nil
	}
	clauses, args := appendTradeOrderFilterClauses([]string{"experiment_id = ?"}, []any{experimentID}, f)
	whereSQL := ` WHERE ` + strings.Join(clauses, " AND ")

	var total int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM experiment_trade_orders`+whereSQL, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	if total == 0 {
		return []TradeOrderRecord{}, 0, nil
	}

	limit := f.Limit
	if limit <= 0 {
		limit = 200
	}
	dir := "DESC"
	if strings.EqualFold(strings.TrimSpace(f.SortDir), "asc") {
		dir = "ASC"
	}
	query := `SELECT ` + tradeOrderSelectCols + ` FROM experiment_trade_orders` + whereSQL + ` ORDER BY id ` + dir + ` LIMIT ?`
	dataArgs := append(append([]any{}, args...), limit)
	if f.Offset > 0 {
		query += ` OFFSET ?`
		dataArgs = append(dataArgs, f.Offset)
	}

	rows, err := s.db.Query(query, dataArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	out := []TradeOrderRecord{}
	for rows.Next() {
		rec, err := scanTradeOrder(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, rec)
	}
	return out, total, rows.Err()
}

// GetExperimentOrder returns a single trade order belonging to an experiment, or nil if not found.
func (s *SQLiteStore) GetExperimentOrder(experimentID, orderID int64) (*TradeOrderRecord, error) {
	if experimentID <= 0 || orderID <= 0 {
		return nil, nil
	}
	row := s.db.QueryRow(
		`SELECT `+tradeOrderSelectCols+` FROM experiment_trade_orders WHERE experiment_id = ? AND id = ?`,
		experimentID, orderID,
	)
	rec, err := scanTradeOrder(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &rec, nil
}

// QueryExperimentSignals returns filtered, sorted, paginated signals and total count for an experiment.
func (s *SQLiteStore) QueryExperimentSignals(experimentID int64, f SignalFilter) ([]SignalRecord, int, error) {
	if experimentID <= 0 {
		return []SignalRecord{}, 0, nil
	}
	clauses, args := appendSignalFilterClauses([]string{"s.experiment_id = ?"}, []any{experimentID}, f)
	whereSQL := ` WHERE ` + strings.Join(clauses, " AND ")

	var total int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM experiment_signals s`+whereSQL, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	if total == 0 {
		return []SignalRecord{}, 0, nil
	}

	query := `SELECT ` + signalSelectColsBase + `, s.strategy_name FROM experiment_signals s` + whereSQL + signalOrderBySQL(f)
	dataArgs := append([]any{}, args...)
	if f.Limit > 0 {
		query += ` LIMIT ?`
		dataArgs = append(dataArgs, f.Limit)
		if f.Offset > 0 {
			query += ` OFFSET ?`
			dataArgs = append(dataArgs, f.Offset)
		}
	}

	rows, err := s.db.Query(query, dataArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	out := []SignalRecord{}
	for rows.Next() {
		sig, err := scanSignal(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, sig)
	}
	return out, total, rows.Err()
}

// GetExperimentSignal returns a single signal belonging to an experiment, or nil if not found.
func (s *SQLiteStore) GetExperimentSignal(experimentID, signalID int64) (*SignalRecord, error) {
	if experimentID <= 0 || signalID <= 0 {
		return nil, nil
	}
	row := s.db.QueryRow(
		`SELECT `+signalSelectColsBase+`, s.strategy_name
		 FROM experiment_signals s
		 WHERE s.experiment_id = ? AND s.id = ?`,
		experimentID, signalID,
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

// ListExperimentTradeGroups returns trade groups matching the filter for an experiment, newest first.
func (s *SQLiteStore) ListExperimentTradeGroups(experimentID int64, f TradeGroupFilter) ([]TradeGroupRecord, error) {
	if experimentID <= 0 {
		return []TradeGroupRecord{}, nil
	}
	clauses, args := appendTradeGroupFilterClauses([]string{"experiment_id = ?"}, []any{experimentID}, f)
	limit := f.Limit
	if limit <= 0 {
		limit = 200
	}

	query := `SELECT ` + tradeGroupSelectCols + ` FROM experiment_trade_groups WHERE ` + strings.Join(clauses, " AND ") + ` ORDER BY id DESC LIMIT ?`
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

// GetExperimentTradeGroup returns a single trade group belonging to an experiment, or nil if not found.
func (s *SQLiteStore) GetExperimentTradeGroup(experimentID, groupID int64) (*TradeGroupRecord, error) {
	if experimentID <= 0 || groupID <= 0 {
		return nil, nil
	}
	row := s.db.QueryRow(
		`SELECT `+tradeGroupSelectCols+` FROM experiment_trade_groups WHERE experiment_id = ? AND id = ?`,
		experimentID, groupID,
	)
	rec, err := scanTradeGroup(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &rec, nil
}

// QueryExperimentTimelineRuns pushes timeline filtering, sorting, counting, and pagination
// over an experiment's experiment_scan_runs down to SQLite without loading signals or equity curves.
func (s *SQLiteStore) QueryExperimentTimelineRuns(experimentID int64, q ExperimentTimelineRunQuery) ([]ScanRunRecord, int, int, error) {
	if experimentID <= 0 {
		return []ScanRunRecord{}, 0, 0, nil
	}
	var totalAll int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM experiment_scan_runs WHERE experiment_id = ?`, experimentID).Scan(&totalAll); err != nil {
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
		FROM experiment_scan_runs sr
		LEFT JOIN experiment_trade_orders o
			ON o.experiment_id = sr.experiment_id
		   AND o.run_id = sr.id
		   AND LOWER(TRIM(COALESCE(o.order_intent, ''))) != 'close'
		LEFT JOIN experiment_trade_groups tg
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
		SELECT ` + expScanRunSelectCols + `
		FROM run_stats rs
		INNER JOIN experiment_scan_runs sr ON sr.id = rs.run_id` +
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

// --- Experiments CRUD ---

type experimentConfigPayload struct {
	FromDate           string                   `json:"from_date"`
	ToDate             string                   `json:"to_date"`
	InitialCash        float64                  `json:"initial_cash"`
	Commission         float64                  `json:"commission"`
	Slippage           float64                  `json:"slippage"`
	RiskFreeRate       float64                  `json:"risk_free_rate"`
	StrategiesSnapshot []StrategyRecord         `json:"strategies_snapshot"`
	RiskPolicy         engine.PortfolioRiskSpec `json:"risk_policy"`
}

type experimentSummaryPayload struct {
	ElapsedMs            int64                 `json:"elapsed_ms"`
	ScanRuns             int                   `json:"scan_runs"`
	TotalSignals         int                   `json:"total_signals"`
	OrdersPlaced         int                   `json:"orders_placed"`
	OrdersFilled         int                   `json:"orders_filled"`
	OrdersExpired        int                   `json:"orders_expired"`
	Assignments          int                   `json:"assignments"`
	Expirations          int                   `json:"expirations"`
	InitialEquity        float64               `json:"initial_equity"`
	FinalEquity          float64               `json:"final_equity"`
	TotalReturnPct       float64               `json:"total_return_pct"`
	AnnualizedReturnPct  float64               `json:"annualized_return_pct"`
	MaxDrawdownPct       float64               `json:"max_drawdown_pct"`
	RealizedPL           float64               `json:"realized_pl"`
	UnrealizedPL         float64               `json:"unrealized_pl"`
	TotalCommissions     float64               `json:"total_commissions"`
	SizingMode           string                `json:"sizing_mode,omitempty"`
	PeakCollateral       float64               `json:"peak_collateral,omitempty"`
	MaxDrawdownUSD       float64               `json:"max_drawdown_usd,omitempty"`
	RequiredCapital      float64               `json:"required_capital,omitempty"`
	RoMCPct              float64               `json:"romc_pct,omitempty"`
	AnnRoMCPct           float64               `json:"ann_romc_pct,omitempty"`
	RoRCPct              float64               `json:"rorc_pct,omitempty"`
	MaxDDMarginPct       float64               `json:"max_dd_margin_pct,omitempty"`
	RoMaD                float64               `json:"romad,omitempty"`
	ClosedTrades         int                   `json:"closed_trades,omitempty"`
	Wins                 int                   `json:"wins,omitempty"`
	Losses               int                   `json:"losses,omitempty"`
	WinRate              float64               `json:"win_rate,omitempty"`
	ProfitFactor         *float64              `json:"profit_factor"`
	ProfitFactorInfinite bool                  `json:"profit_factor_infinite,omitempty"`
	Expectancy           float64               `json:"expectancy,omitempty"`
	AvgRoRPct            float64               `json:"avg_ror_pct,omitempty"`
	SharpeRatio          float64               `json:"sharpe_ratio,omitempty"`
	SortinoRatio         float64               `json:"sortino_ratio,omitempty"`
	CalmarRatio          float64               `json:"calmar_ratio,omitempty"`
	LongestDrawdownDays  int                   `json:"longest_drawdown_days,omitempty"`
	WorstDayPL           float64               `json:"worst_day_pl,omitempty"`
	CVaR95               float64               `json:"cvar_95,omitempty"`
	FinalPositions       []domain.Position     `json:"final_positions"`
	Performance          []StrategyPerformance `json:"performance"`
}

func marshalExperimentConfig(e ExperimentRecord) (string, error) {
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
		StrategiesSnapshot: snap,
		RiskPolicy:         e.RiskPolicy,
	})
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func marshalExperimentSummary(e ExperimentRecord) (string, error) {
	positions := e.FinalPositions
	if positions == nil {
		positions = []domain.Position{}
	}
	perf := e.Performance
	if perf == nil {
		perf = []StrategyPerformance{}
	}
	b, err := json.Marshal(experimentSummaryPayload{
		ElapsedMs:            e.ElapsedMs,
		ScanRuns:             e.ScanRuns,
		TotalSignals:         e.TotalSignals,
		OrdersPlaced:         e.OrdersPlaced,
		OrdersFilled:         e.OrdersFilled,
		OrdersExpired:        e.OrdersExpired,
		Assignments:          e.Assignments,
		Expirations:          e.Expirations,
		InitialEquity:        e.InitialEquity,
		FinalEquity:          e.FinalEquity,
		TotalReturnPct:       e.TotalReturnPct,
		AnnualizedReturnPct:  e.AnnualizedReturnPct,
		MaxDrawdownPct:       e.MaxDrawdownPct,
		RealizedPL:           e.RealizedPL,
		UnrealizedPL:         e.UnrealizedPL,
		TotalCommissions:     e.TotalCommissions,
		SizingMode:           e.SizingMode,
		PeakCollateral:       e.PeakCollateral,
		MaxDrawdownUSD:       e.MaxDrawdownUSD,
		RequiredCapital:      e.RequiredCapital,
		RoMCPct:              e.RoMCPct,
		AnnRoMCPct:           e.AnnRoMCPct,
		RoRCPct:              e.RoRCPct,
		MaxDDMarginPct:       e.MaxDDMarginPct,
		RoMaD:                e.RoMaD,
		ClosedTrades:         e.ClosedTrades,
		Wins:                 e.Wins,
		Losses:               e.Losses,
		WinRate:              e.WinRate,
		ProfitFactor:         e.ProfitFactor,
		ProfitFactorInfinite: e.ProfitFactorInfinite,
		Expectancy:           e.Expectancy,
		AvgRoRPct:            e.AvgRoRPct,
		SharpeRatio:          e.SharpeRatio,
		SortinoRatio:         e.SortinoRatio,
		CalmarRatio:          e.CalmarRatio,
		LongestDrawdownDays:  e.LongestDrawdownDays,
		WorstDayPL:           e.WorstDayPL,
		CVaR95:               e.CVaR95,
		FinalPositions:       positions,
		Performance:          perf,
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
		rec.StrategiesSnapshot = cfg.StrategiesSnapshot
		rec.RiskPolicy = cfg.RiskPolicy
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
		rec.ProfitFactorInfinite = sum.ProfitFactorInfinite
		rec.Expectancy = sum.Expectancy
		rec.AvgRoRPct = sum.AvgRoRPct
		rec.SharpeRatio = sum.SharpeRatio
		rec.SortinoRatio = sum.SortinoRatio
		rec.CalmarRatio = sum.CalmarRatio
		rec.LongestDrawdownDays = sum.LongestDrawdownDays
		rec.WorstDayPL = sum.WorstDayPL
		rec.CVaR95 = sum.CVaR95
		rec.FinalPositions = sum.FinalPositions
		rec.Performance = sum.Performance
	}
	if rec.FinalPositions == nil {
		rec.FinalPositions = []domain.Position{}
	}
	if rec.Performance == nil {
		rec.Performance = []StrategyPerformance{}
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

// ListExperimentSymbols returns all distinct underlying symbols across snapshotted experiment strategies,
// ordered by experiment count descending then symbol ascending.
func (s *SQLiteStore) ListExperimentSymbols() ([]ExperimentSymbolCount, error) {
	rows, err := s.db.Query(`
		SELECT UPPER(TRIM(sym.value)) AS symbol, COUNT(DISTINCT e.id) AS cnt
		FROM experiments e,
		     json_each(e.config_json, '$.strategies_snapshot') s,
		     json_each(s.value, '$.spec.symbols') sym
		WHERE json_valid(e.config_json)
		  AND json_type(e.config_json, '$.strategies_snapshot') = 'array'
		  AND json_type(s.value, '$.spec.symbols') = 'array'
		  AND TRIM(COALESCE(sym.value, '')) <> ''
		GROUP BY UPPER(TRIM(sym.value))
		ORDER BY cnt DESC, symbol ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []ExperimentSymbolCount{}
	for rows.Next() {
		var item ExperimentSymbolCount
		if err := rows.Scan(&item.Symbol, &item.Count); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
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
	if sym := strings.ToUpper(strings.TrimSpace(q.Symbol)); sym != "" && sym != "ALL" {
		where = append(where, `EXISTS (
			SELECT 1
			FROM json_each(experiments.config_json, '$.strategies_snapshot') s,
			     json_each(s.value, '$.spec.symbols') sym
			WHERE json_valid(experiments.config_json)
			  AND json_type(experiments.config_json, '$.strategies_snapshot') = 'array'
			  AND json_type(s.value, '$.spec.symbols') = 'array'
			  AND UPPER(TRIM(COALESCE(sym.value, ''))) = ?
		)`)
		args = append(args, sym)
	}
	if q.MinTrades > 0 {
		where = append(where, "COALESCE(json_extract(summary_json, '$.closed_trades'), 0) >= ?")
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

	const tradeSink = "CASE WHEN status = 'completed' AND COALESCE(json_extract(summary_json, '$.closed_trades'), 0) > 0 THEN 0 ELSE 1 END ASC"
	const completedSink = "CASE WHEN status = 'completed' THEN 0 ELSE 1 END ASC"

	var orderBy string
	switch strings.ToLower(strings.TrimSpace(q.SortBy)) {
	case "", "created_at":
		orderBy = "id " + dir
	case "sharpe_ratio":
		orderBy = tradeSink + ", COALESCE(json_extract(summary_json, '$.sharpe_ratio'), 0) " + dir + ", id DESC"
	case "calmar_ratio":
		orderBy = tradeSink + ", COALESCE(json_extract(summary_json, '$.calmar_ratio'), 0) " + dir + ", id DESC"
	case "romc_pct":
		orderBy = tradeSink + ", COALESCE(json_extract(summary_json, '$.romc_pct'), 0) " + dir + ", id DESC"
	case "romad":
		orderBy = tradeSink + ", COALESCE(json_extract(summary_json, '$.romad'), 0) " + dir + ", id DESC"
	case "profit_factor":
		orderBy = tradeSink + ", CASE WHEN COALESCE(json_extract(summary_json, '$.profit_factor_infinite'), 0) = 1 THEN 1 ELSE 0 END " + dir + ", COALESCE(json_extract(summary_json, '$.profit_factor'), -1) " + dir + ", id DESC"
	case "expectancy":
		orderBy = tradeSink + ", COALESCE(json_extract(summary_json, '$.expectancy'), 0) " + dir + ", id DESC"
	case "avg_ror_pct":
		orderBy = tradeSink + ", COALESCE(json_extract(summary_json, '$.avg_ror_pct'), 0) " + dir + ", id DESC"
	case "max_drawdown_usd":
		orderBy = tradeSink + ", COALESCE(json_extract(summary_json, '$.max_drawdown_usd'), 0) " + dir + ", id DESC"
	case "win_rate":
		orderBy = tradeSink + ", COALESCE(json_extract(summary_json, '$.win_rate'), 0) " + dir + ", id DESC"
	case "closed_trades":
		orderBy = tradeSink + ", COALESCE(json_extract(summary_json, '$.closed_trades'), 0) " + dir + ", id DESC"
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
		`DELETE FROM experiment_trade_groups WHERE experiment_id = ?`,
		`DELETE FROM experiment_signals WHERE experiment_id = ?`,
		`DELETE FROM experiment_scan_runs WHERE experiment_id = ?`,
		`DELETE FROM experiment_trade_orders WHERE experiment_id = ?`,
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
		"experiment_trade_groups",
		"experiment_signals",
		"experiment_scan_runs",
		"experiment_trade_orders",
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
		`DELETE FROM experiment_trade_groups WHERE experiment_id = ?`,
		`DELETE FROM experiment_trade_orders WHERE experiment_id = ?`,
		`DELETE FROM experiment_signals WHERE experiment_id = ?`,
		`DELETE FROM experiment_scan_runs WHERE experiment_id = ?`,
		`DELETE FROM experiment_ledger WHERE experiment_id = ?`,
		`DELETE FROM experiment_equity_points WHERE experiment_id = ?`,
	} {
		if _, err := tx.Exec(stmt, experimentID); err != nil {
			return fmt.Errorf("clear experiment %d artifacts: %w", experimentID, err)
		}
	}

	stratNameByID := make(map[int64]string, len(data.Experiment.StrategiesSnapshot))
	for _, st := range data.Experiment.StrategiesSnapshot {
		if st.ID > 0 && st.Name != "" {
			stratNameByID[st.ID] = st.Name
		}
	}
	if len(stratNameByID) == 0 {
		var cfgJSON string
		if err := tx.QueryRow(`SELECT config_json FROM experiments WHERE id = ?`, experimentID).Scan(&cfgJSON); err == nil && strings.TrimSpace(cfgJSON) != "" {
			var cfg experimentConfigPayload
			if json.Unmarshal([]byte(cfgJSON), &cfg) == nil {
				for _, st := range cfg.StrategiesSnapshot {
					if st.ID > 0 && st.Name != "" {
						stratNameByID[st.ID] = st.Name
					}
				}
			}
		}
	}

	nowTS := s.nowUTC()

	// 1. Insert experiment_scan_runs -> runIDMap
	runIDMap := make(map[int64]int64, len(data.ScanRuns))
	if len(data.ScanRuns) > 0 {
		stmt, err := tx.Prepare(`INSERT INTO experiment_scan_runs (
			experiment_id, trigger_type, strategy_id, strategy_name, mode, status,
			signal_count, order_count, error_msg, diagnostics_json, started_at, finished_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
		if err != nil {
			return fmt.Errorf("prepare experiment_scan_runs insert: %w", err)
		}
		defer stmt.Close()
		for _, sr := range data.ScanRuns {
			var stratArg, finArg any
			stratName := sr.StrategyName
			if sr.StrategyID != nil {
				stratArg = *sr.StrategyID
				if stratName == "" {
					stratName = stratNameByID[*sr.StrategyID]
				}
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
				experimentID, sr.TriggerType, stratArg, stratName, sr.Mode, sr.Status,
				sr.SignalCount, sr.OrderCount, sr.ErrorMsg, diag, started, finArg,
			)
			if err != nil {
				return fmt.Errorf("insert experiment_scan_run: %w", err)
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

	// 2. Insert experiment_signals (remapping run_id) -> sigIDMap
	sigIDMap := make(map[int64]int64, len(data.Signals))
	if len(data.Signals) > 0 {
		stmt, err := tx.Prepare(`INSERT INTO experiment_signals (
			experiment_id, strategy_id, strategy_name, run_id, symbol, contract_symbol, underlying_price, structure,
			strike, expiration, dte, delta, premium, annual_return, pop,
			net_credit, max_profit, max_loss, collateral, breakevens_json, legs_json,
			net_delta, net_theta, sufficient_bp, pricing_mode, cost_basis, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
		if err != nil {
			return fmt.Errorf("prepare experiment_signals insert: %w", err)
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
			stratName := sig.StrategyName
			if sig.StrategyID != nil {
				stratArg = *sig.StrategyID
				if stratName == "" {
					stratName = stratNameByID[*sig.StrategyID]
				}
			}
			if sig.RunID > 0 {
				if mapped, ok := runIDMap[sig.RunID]; ok {
					runArg = mapped
				} else {
					runArg = sig.RunID
				}
			}
			pricingMode := sig.ValuationMode
			if pricingMode == "" {
				pricingMode = "mid"
			}
			created := sig.CreatedAt
			if created == "" {
				created = nowTS
			}
			res, err := stmt.Exec(
				experimentID, stratArg, stratName, runArg, strings.ToUpper(strings.TrimSpace(sig.Symbol)),
				sig.ContractSymbol, sig.UnderlyingPrice, sig.Structure,
				sig.Strike, sig.Expiration, sig.DTE, sig.Delta, sig.Premium, sig.AnnualReturn, sig.POP,
				sig.NetCredit, sig.MaxProfit, sig.MaxLoss, sig.Collateral, string(beBytes), string(legsBytes),
				sig.NetDelta, sig.NetTheta, boolToInt(sig.SufficientBP), pricingMode, sig.CostBasis, created,
			)
			if err != nil {
				return fmt.Errorf("insert experiment_signal: %w", err)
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

	// 3. Insert experiment_trade_orders (remapping run_id & signal_id; trade_group_id backfilled in step 5) -> ordIDMap
	ordIDMap := make(map[int64]int64, len(data.TradeOrders))
	type orderGroupLink struct {
		sqlOrderID int64
		memGroupID int64
	}
	var closeLinks []orderGroupLink
	if len(data.TradeOrders) > 0 {
		stmt, err := tx.Prepare(`INSERT INTO experiment_trade_orders (
			experiment_id, strategy_id, strategy_name, broker_account_id, broker_account_name,
			signal_id, run_id, broker_order_id, client_tag, mode,
			symbol, structure, expiration, legs_json, contract_key, quantity, filled_quantity,
			order_type, duration, limit_price, initial_limit_price, avg_fill_price,
			collateral, max_profit, max_loss, status, trigger_source,
			order_intent, trade_group_id, error_msg, chase_count, filled_at, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL, ?, ?, ?, ?, ?)`)
		if err != nil {
			return fmt.Errorf("prepare experiment_trade_orders insert: %w", err)
		}
		defer stmt.Close()
		for _, o := range data.TradeOrders {
			legsBytes, err := json.Marshal(o.Legs)
			if err != nil || len(o.Legs) == 0 {
				legsBytes = []byte("[]")
			}
			var stratArg, accArg, sigArg, runArg, filledArg any
			stratName := o.StrategyName
			if o.StrategyID != nil {
				stratArg = *o.StrategyID
				if stratName == "" {
					stratName = stratNameByID[*o.StrategyID]
				}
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
				experimentID, stratArg, stratName, accArg, o.BrokerAccountName,
				sigArg, runArg, o.BrokerOrderID, o.ClientTag, o.Mode,
				strings.ToUpper(strings.TrimSpace(o.Symbol)), o.Structure, o.Expiration,
				string(legsBytes), o.ContractKey, o.Quantity, o.FilledQuantity,
				o.OrderType, o.Duration, o.LimitPrice, o.InitialLimitPrice, o.AvgFillPrice,
				o.Collateral, o.MaxProfit, o.MaxLoss, o.Status, o.TriggerSource,
				o.OrderIntent, o.ErrorMsg, o.ChaseCount, filledArg, created, updated,
			)
			if err != nil {
				return fmt.Errorf("insert experiment_trade_order: %w", err)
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

	// 4. Insert experiment_trade_groups (remapping open_order_id) -> grpIDMap
	grpIDMap := make(map[int64]int64, len(data.TradeGroups))
	if len(data.TradeGroups) > 0 {
		stmt, err := tx.Prepare(`INSERT INTO experiment_trade_groups (
			experiment_id, broker_account_id, broker_account_name, strategy_id, strategy_name, open_order_id,
			symbol, structure, expiration, legs_json, contract_key, open_quantity, remaining_quantity,
			entry_credit, collateral, realized_pl, peak_profit_frac, status, source, close_reason, notes,
			strategy_spec_json, exit_snapshot_json, opened_at, closed_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
		if err != nil {
			return fmt.Errorf("prepare experiment_trade_groups insert: %w", err)
		}
		defer stmt.Close()
		for _, g := range data.TradeGroups {
			legsBytes, err := json.Marshal(g.Legs)
			if err != nil || len(g.Legs) == 0 {
				legsBytes = []byte("[]")
			}
			var accArg, stratArg, openOrdArg, closedArg any
			stratName := g.StrategyName
			if g.BrokerAccountID != nil {
				accArg = *g.BrokerAccountID
			}
			if g.StrategyID != nil {
				stratArg = *g.StrategyID
				if stratName == "" {
					stratName = stratNameByID[*g.StrategyID]
				}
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
				experimentID, accArg, g.BrokerAccountName, stratArg, stratName, openOrdArg,
				strings.ToUpper(strings.TrimSpace(g.Symbol)), g.Structure, g.Expiration,
				string(legsBytes), g.ContractKey, g.OpenQuantity, g.RemainingQuantity,
				g.EntryCredit, g.Collateral, g.RealizedPL, g.PeakProfitFrac,
				g.Status, g.Source, g.CloseReason, g.Notes,
				g.StrategySpecJSON, g.ExitSnapshotJSON, opened, closedArg, updated,
			)
			if err != nil {
				return fmt.Errorf("insert experiment_trade_group: %w", err)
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

	// 5. Backfill experiment_trade_orders.trade_group_id for closing orders
	if len(closeLinks) > 0 {
		stmt, err := tx.Prepare(`UPDATE experiment_trade_orders SET trade_group_id = ? WHERE id = ?`)
		if err != nil {
			return fmt.Errorf("prepare experiment_trade_orders group backfill: %w", err)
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
