package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	sqlite "modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// ErrExclusionExists reports that an exclusion for the same root and relative
// path already exists, letting callers surface a conflict instead of a generic
// failure.
var ErrExclusionExists = errors.New("discovery exclusion already exists for this root and path")

type Exclusion struct {
	ID           string    `json:"id"`
	RootID       string    `json:"rootId"`
	RelativePath string    `json:"relativePath"`
	Reason       string    `json:"reason"`
	CreatedAt    time.Time `json:"createdAt"`
}

func (s *Store) CreateExclusion(ctx context.Context, exclusion Exclusion) (Exclusion, error) {
	if exclusion.ID == "" || exclusion.RootID == "" || exclusion.RelativePath == "" || exclusion.Reason == "" {
		return Exclusion{}, errors.New("exclusion ID, root ID, relative path, and reason are required")
	}
	if exclusion.CreatedAt.IsZero() {
		exclusion.CreatedAt = time.Now().UTC()
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO discovery_exclusions (id, root_id, relative_path, reason, created_at)
		VALUES (?, ?, ?, ?, ?)`, exclusion.ID, exclusion.RootID, exclusion.RelativePath,
		exclusion.Reason, formatTime(exclusion.CreatedAt))
	if err != nil {
		if isUniqueViolation(err) {
			return Exclusion{}, ErrExclusionExists
		}
		return Exclusion{}, fmt.Errorf("create discovery exclusion: %w", err)
	}
	return exclusion, nil
}

// isUniqueViolation reports whether err is a SQLite UNIQUE-constraint failure.
func isUniqueViolation(err error) bool {
	var sqliteErr *sqlite.Error
	if errors.As(err, &sqliteErr) {
		return sqliteErr.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE
	}
	return false
}

func (s *Store) ListExclusions(ctx context.Context) ([]Exclusion, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, root_id, relative_path, reason, created_at
		FROM discovery_exclusions ORDER BY root_id, relative_path, id`)
	if err != nil {
		return nil, fmt.Errorf("list discovery exclusions: %w", err)
	}
	defer rows.Close()
	var exclusions []Exclusion
	for rows.Next() {
		var exclusion Exclusion
		var createdAt string
		if err := rows.Scan(&exclusion.ID, &exclusion.RootID, &exclusion.RelativePath, &exclusion.Reason, &createdAt); err != nil {
			return nil, fmt.Errorf("scan discovery exclusion: %w", err)
		}
		exclusion.CreatedAt, err = time.Parse(time.RFC3339Nano, createdAt)
		if err != nil {
			return nil, fmt.Errorf("parse discovery exclusion created_at: %w", err)
		}
		exclusions = append(exclusions, exclusion)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate discovery exclusions: %w", err)
	}
	return exclusions, nil
}

func (s *Store) DeleteExclusion(ctx context.Context, id string) error {
	result, err := s.db.ExecContext(ctx, "DELETE FROM discovery_exclusions WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("delete discovery exclusion: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("count deleted discovery exclusions: %w", err)
	}
	if count == 0 {
		return sql.ErrNoRows
	}
	return nil
}
