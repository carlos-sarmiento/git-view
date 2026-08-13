package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

type Scan struct {
	ID          string          `json:"id"`
	State       string          `json:"state"`
	StartedAt   time.Time       `json:"startedAt"`
	CompletedAt *time.Time      `json:"completedAt,omitempty"`
	Report      json.RawMessage `json:"report"`
}

func (s *Store) SaveScan(ctx context.Context, scan Scan) error {
	report := scan.Report
	if len(report) == 0 {
		report = json.RawMessage(`{}`)
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO scans (id, started_at, completed_at, state, report_json)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			completed_at = excluded.completed_at,
			state = excluded.state,
			report_json = excluded.report_json`,
		scan.ID, formatTime(scan.StartedAt), nullableTime(scan.CompletedAt), scan.State, string(report),
	)
	if err != nil {
		return fmt.Errorf("save scan %q: %w", scan.ID, err)
	}
	return nil
}

func (s *Store) ListScans(ctx context.Context, limit int) ([]Scan, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, state, started_at, completed_at, report_json
		FROM scans ORDER BY started_at DESC, id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("list scans: %w", err)
	}
	defer rows.Close()
	var scans []Scan
	for rows.Next() {
		var scan Scan
		var startedAt string
		var completedAt sql.NullString
		var report string
		if err := rows.Scan(&scan.ID, &scan.State, &startedAt, &completedAt, &report); err != nil {
			return nil, fmt.Errorf("scan persisted scan: %w", err)
		}
		var err error
		scan.StartedAt, err = time.Parse(time.RFC3339Nano, startedAt)
		if err != nil {
			return nil, fmt.Errorf("parse scan started_at: %w", err)
		}
		if completedAt.Valid {
			value, parseErr := time.Parse(time.RFC3339Nano, completedAt.String)
			if parseErr != nil {
				return nil, fmt.Errorf("parse scan completed_at: %w", parseErr)
			}
			scan.CompletedAt = &value
		}
		scan.Report = json.RawMessage(report)
		scans = append(scans, scan)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate persisted scans: %w", err)
	}
	return scans, nil
}

// ListRetainedScans returns the newest terminal scans plus every active scan,
// regardless of age, for rebuilding the server's in-memory history at startup.
func (s *Store) ListRetainedScans(ctx context.Context, terminalLimit int) ([]Scan, error) {
	if terminalLimit < 0 {
		return nil, errors.New("terminal scan retention must not be negative")
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, state, started_at, completed_at, report_json
		FROM scans
		WHERE state IN ('queued', 'running')
		   OR id IN (
			SELECT id FROM scans
			WHERE state NOT IN ('queued', 'running')
			ORDER BY COALESCE(completed_at, started_at) DESC, started_at DESC, id DESC
			LIMIT ?
		   )
		ORDER BY started_at DESC, id DESC`, terminalLimit)
	if err != nil {
		return nil, fmt.Errorf("list retained scans: %w", err)
	}
	defer rows.Close()
	var scans []Scan
	for rows.Next() {
		var scan Scan
		var startedAt string
		var completedAt sql.NullString
		var report string
		if err := rows.Scan(&scan.ID, &scan.State, &startedAt, &completedAt, &report); err != nil {
			return nil, fmt.Errorf("scan retained scan: %w", err)
		}
		var err error
		scan.StartedAt, err = time.Parse(time.RFC3339Nano, startedAt)
		if err != nil {
			return nil, fmt.Errorf("parse retained scan started_at: %w", err)
		}
		if completedAt.Valid {
			value, parseErr := time.Parse(time.RFC3339Nano, completedAt.String)
			if parseErr != nil {
				return nil, fmt.Errorf("parse retained scan completed_at: %w", parseErr)
			}
			scan.CompletedAt = &value
		}
		scan.Report = json.RawMessage(report)
		scans = append(scans, scan)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate retained scans: %w", err)
	}
	return scans, nil
}

// PruneScans retains the newest terminal scans plus every active scan. Terminal
// ordering is deterministic by completion time, start time, then ID.
func (s *Store) PruneScans(ctx context.Context, terminalLimit int) (int64, error) {
	if s == nil || s.db == nil {
		return 0, errors.New("database is not open")
	}
	if terminalLimit < 0 {
		return 0, errors.New("terminal scan retention must not be negative")
	}
	result, err := s.db.ExecContext(ctx, `
		DELETE FROM scans
		WHERE state NOT IN ('queued', 'running')
		  AND id NOT IN (
			SELECT id FROM scans
			WHERE state NOT IN ('queued', 'running')
			ORDER BY COALESCE(completed_at, started_at) DESC, started_at DESC, id DESC
			LIMIT ?
		  )`, terminalLimit)
	if err != nil {
		return 0, fmt.Errorf("prune scan history: %w", err)
	}
	deleted, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("count pruned scans: %w", err)
	}
	return deleted, nil
}

func ScanIsActive(state string) bool {
	switch strings.ToLower(state) {
	case "queued", "running":
		return true
	default:
		return false
	}
}
