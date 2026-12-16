package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"lazyoption/internal/engine"
)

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

