package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/carlos-sarmiento/git-view/internal/repository"
)

type ReconcileResult struct {
	Added     int `json:"added"`
	Updated   int `json:"updated"`
	Unchanged int `json:"unchanged"`
	Stale     int `json:"stale"`
}

type RepositoryMetadataPatch struct {
	Alias  *string `json:"alias,omitempty"`
	Group  *string `json:"group,omitempty"`
	Pinned *bool   `json:"pinned,omitempty"`
}

// ReconcileRepositories refreshes Git-derived identity while deliberately
// preserving user-owned alias, group, and pin metadata.
func (s *Store) ReconcileRepositories(ctx context.Context, scannedRootIDs []string, repositories []repository.Repository) (ReconcileResult, error) {
	if s == nil || s.db == nil {
		return ReconcileResult{}, errors.New("database is not open")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ReconcileResult{}, fmt.Errorf("begin repository reconciliation: %w", err)
	}
	defer tx.Rollback()

	result := ReconcileResult{}
	for _, rootID := range scannedRootIDs {
		if _, err := tx.ExecContext(ctx, "UPDATE repositories SET stale = 1 WHERE root_id = ? AND stale = 0", rootID); err != nil {
			return result, fmt.Errorf("mark root %q repositories stale: %w", rootID, err)
		}
	}

	for _, repo := range repositories {
		var existingPath, existingGitDir, existingCommon, existingName string
		err := tx.QueryRowContext(ctx, `
			SELECT worktree_path, git_dir, common_git_dir, display_name
			FROM repositories WHERE id = ?`, repo.ID,
		).Scan(&existingPath, &existingGitDir, &existingCommon, &existingName)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			result.Added++
		case err != nil:
			return result, fmt.Errorf("load repository %q before reconcile: %w", repo.ID, err)
		case existingPath == repo.WorktreePath && existingGitDir == repo.GitDir && existingCommon == repo.CommonGitDir && existingName == repo.DisplayName:
			result.Unchanged++
		default:
			result.Updated++
		}

		_, err = tx.ExecContext(ctx, `
			INSERT INTO repositories (
				id, worktree_path, git_dir, common_git_dir, root_id, display_name,
				discovered_at, last_seen_at, stale
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, 0)
			ON CONFLICT(id) DO UPDATE SET
				worktree_path = excluded.worktree_path,
				git_dir = excluded.git_dir,
				common_git_dir = excluded.common_git_dir,
				root_id = excluded.root_id,
				display_name = excluded.display_name,
				last_seen_at = excluded.last_seen_at,
				stale = 0`,
			repo.ID, repo.WorktreePath, repo.GitDir, repo.CommonGitDir, repo.RootID,
			repo.DisplayName, formatTime(repo.DiscoveredAt), formatTime(repo.LastSeenAt),
		)
		if err != nil {
			return result, fmt.Errorf("upsert repository %q: %w", repo.ID, err)
		}
	}

	// Report only repositories that went missing under the roots this pass
	// actually scanned. Counting every stale row would fold in repositories
	// under roots that were not part of this reconcile.
	if len(scannedRootIDs) > 0 {
		placeholders := make([]string, len(scannedRootIDs))
		countArgs := make([]any, len(scannedRootIDs))
		for i, rootID := range scannedRootIDs {
			placeholders[i] = "?"
			countArgs[i] = rootID
		}
		var stale int
		countQuery := "SELECT COUNT(*) FROM repositories WHERE stale = 1 AND root_id IN (" +
			strings.Join(placeholders, ", ") + ")"
		if err := tx.QueryRowContext(ctx, countQuery, countArgs...).Scan(&stale); err != nil {
			return result, fmt.Errorf("count stale repositories: %w", err)
		}
		result.Stale = stale
	}
	if err := tx.Commit(); err != nil {
		return result, fmt.Errorf("commit repository reconciliation: %w", err)
	}
	return result, nil
}

func (s *Store) ListRepositories(ctx context.Context, includeStale bool) ([]repository.RepositorySummary, error) {
	query := `
		SELECT id, worktree_path, git_dir, common_git_dir, root_id, display_name,
		       alias, group_name, pinned, discovered_at, last_seen_at, stale
		FROM repositories`
	if !includeStale {
		query += " WHERE stale = 0"
	}
	query += " ORDER BY pinned DESC, COALESCE(NULLIF(alias, ''), display_name), worktree_path"
	rows, err := s.db.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("list repositories: %w", err)
	}
	defer rows.Close()

	var summaries []repository.RepositorySummary
	for rows.Next() {
		var repo repository.Repository
		var group string
		var pinned, stale int
		var discoveredAt, lastSeenAt string
		if err := rows.Scan(
			&repo.ID, &repo.WorktreePath, &repo.GitDir, &repo.CommonGitDir, &repo.RootID,
			&repo.DisplayName, &repo.Alias, &group, &pinned, &discoveredAt, &lastSeenAt, &stale,
		); err != nil {
			return nil, fmt.Errorf("scan repository row: %w", err)
		}
		repo.DiscoveredAt, err = time.Parse(time.RFC3339Nano, discoveredAt)
		if err != nil {
			return nil, fmt.Errorf("parse discovered_at for %q: %w", repo.ID, err)
		}
		repo.LastSeenAt, err = time.Parse(time.RFC3339Nano, lastSeenAt)
		if err != nil {
			return nil, fmt.Errorf("parse last_seen_at for %q: %w", repo.ID, err)
		}
		repo.Stale = stale != 0
		summaries = append(summaries, repository.RepositorySummary{
			Repository: repo,
			Pinned:     pinned != 0,
			Group:      group,
			Attention:  repository.AttentionClean,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate repository rows: %w", err)
	}
	return summaries, nil
}

func (s *Store) GetRepository(ctx context.Context, id string) (repository.RepositorySummary, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, worktree_path, git_dir, common_git_dir, root_id, display_name,
		       alias, group_name, pinned, discovered_at, last_seen_at, stale
		FROM repositories WHERE id = ?`, id)
	var repo repository.Repository
	var group string
	var pinned, stale int
	var discoveredAt, lastSeenAt string
	if err := row.Scan(
		&repo.ID, &repo.WorktreePath, &repo.GitDir, &repo.CommonGitDir, &repo.RootID,
		&repo.DisplayName, &repo.Alias, &group, &pinned, &discoveredAt, &lastSeenAt, &stale,
	); err != nil {
		return repository.RepositorySummary{}, err
	}
	var err error
	repo.DiscoveredAt, err = time.Parse(time.RFC3339Nano, discoveredAt)
	if err != nil {
		return repository.RepositorySummary{}, fmt.Errorf("parse discovered_at for %q: %w", repo.ID, err)
	}
	repo.LastSeenAt, err = time.Parse(time.RFC3339Nano, lastSeenAt)
	if err != nil {
		return repository.RepositorySummary{}, fmt.Errorf("parse last_seen_at for %q: %w", repo.ID, err)
	}
	repo.Stale = stale != 0
	return repository.RepositorySummary{
		Repository: repo,
		Pinned:     pinned != 0,
		Group:      group,
		Attention:  repository.AttentionClean,
	}, nil
}

func (s *Store) UpdateRepositoryMetadata(ctx context.Context, repositoryID string, patch RepositoryMetadataPatch) error {
	sets := make([]string, 0, 3)
	args := make([]any, 0, 4)
	if patch.Alias != nil {
		sets = append(sets, "alias = ?")
		args = append(args, strings.TrimSpace(*patch.Alias))
	}
	if patch.Group != nil {
		sets = append(sets, "group_name = ?")
		args = append(args, strings.TrimSpace(*patch.Group))
	}
	if patch.Pinned != nil {
		sets = append(sets, "pinned = ?")
		args = append(args, *patch.Pinned)
	}
	if len(sets) == 0 {
		return errors.New("metadata patch contains no fields")
	}
	args = append(args, repositoryID)
	result, err := s.db.ExecContext(ctx, "UPDATE repositories SET "+strings.Join(sets, ", ")+" WHERE id = ?", args...)
	if err != nil {
		return fmt.Errorf("update repository metadata: %w", err)
	}
	rows, _ := result.RowsAffected()
	if rows == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// storedTimeLayout is a fixed-width UTC layout with a full nine-digit fraction.
// Unlike time.RFC3339Nano it never drops the fractional part, so persisted
// timestamps sort correctly under lexicographic (text) comparison as well as
// numerically and via SQLite's julianday(). Values remain parseable with
// time.RFC3339Nano. The literal trailing "Z" avoids relying on Go's zone token
// for the always-UTC values this store writes.
const storedTimeLayout = "2006-01-02T15:04:05.000000000"

func formatStoredTime(value time.Time) string {
	return value.UTC().Format(storedTimeLayout) + "Z"
}

func formatTime(value time.Time) string {
	if value.IsZero() {
		value = time.Now().UTC()
	}
	return formatStoredTime(value)
}
