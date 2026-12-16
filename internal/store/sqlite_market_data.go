package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
)

// SaveTreasuryCurves upserts daily historical US Treasury yield curves.
func (s *SQLiteStore) SaveTreasuryCurves(curves []TreasuryCurveRecord) error {
	if len(curves) == 0 {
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

