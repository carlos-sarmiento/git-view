package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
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
