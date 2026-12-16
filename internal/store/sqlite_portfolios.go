package store

import (
	"database/sql"
	"strings"
)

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
