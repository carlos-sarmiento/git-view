package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/carlos-sarmiento/git-view/internal/operations"
	"github.com/carlos-sarmiento/git-view/internal/repository"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(context.Background(), filepath.Join(t.TempDir(), "gitviewer.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func seedRepository(t *testing.T, s *Store, id, path, rootID string) {
	t.Helper()
	now := time.Now().UTC()
	if _, err := s.ReconcileRepositories(context.Background(), []string{rootID}, []repository.Repository{{
		ID: id, WorktreePath: path, GitDir: path + "/.git", CommonGitDir: path + "/.git",
		RootID: rootID, DisplayName: id, DiscoveredAt: now, LastSeenAt: now,
	}}); err != nil {
		t.Fatal(err)
	}
}

// TestLatestTerminalOperationsOrdersAcrossSecondBoundary covers M1: a whole-second
// timestamp must not sort after a later sub-second one. Under the previous
// RFC3339Nano text format this selected the wrong "latest" operation.
func TestLatestTerminalOperationsOrdersAcrossSecondBoundary(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)
	seedRepository(t, s, "repo", "/repo", "root")

	base := time.Date(2026, 7, 30, 12, 0, 0, 0, time.UTC) // exactly on the second
	later := base.Add(time.Millisecond)
	for _, record := range []operations.Record{
		{ID: "earlier", RepositoryID: "repo", CommonGitDir: "/repo/.git", Kind: "fetch", State: operations.StateSucceeded, CreatedAt: base, CompletedAt: &base, DisplayCommand: []string{"git", "fetch"}},
		{ID: "later", RepositoryID: "repo", CommonGitDir: "/repo/.git", Kind: "push", State: operations.StateFailed, CreatedAt: later, CompletedAt: &later, DisplayCommand: []string{"git", "push"}},
	} {
		if err := s.SaveOperation(ctx, record); err != nil {
			t.Fatal(err)
		}
	}

	latest, err := s.LatestTerminalOperations(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := latest["repo"]; got.ID != "later" {
		t.Fatalf("latest terminal operation = %+v, want the sub-second 'later' record", got)
	}
	listed, err := s.ListOperations(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 2 || listed[0].ID != "later" {
		t.Fatalf("operation order = %#v, want 'later' first", listed)
	}
}

// TestReconcileStaleCountScopedToScannedRoots covers M4: the stale count must
// reflect only roots scanned in this pass, not stale repositories elsewhere.
func TestReconcileStaleCountScopedToScannedRoots(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)
	now := time.Now().UTC()
	repos := []repository.Repository{
		{ID: "a1", WorktreePath: "/a/1", GitDir: "/a/1/.git", CommonGitDir: "/a/1/.git", RootID: "rootA", DisplayName: "a1", DiscoveredAt: now, LastSeenAt: now},
		{ID: "a2", WorktreePath: "/a/2", GitDir: "/a/2/.git", CommonGitDir: "/a/2/.git", RootID: "rootA", DisplayName: "a2", DiscoveredAt: now, LastSeenAt: now},
		{ID: "b1", WorktreePath: "/b/1", GitDir: "/b/1/.git", CommonGitDir: "/b/1/.git", RootID: "rootB", DisplayName: "b1", DiscoveredAt: now, LastSeenAt: now},
	}
	if _, err := s.ReconcileRepositories(ctx, []string{"rootA", "rootB"}, repos); err != nil {
		t.Fatal(err)
	}
	// Make b1 stale by scanning only rootB with no repositories present.
	if _, err := s.ReconcileRepositories(ctx, []string{"rootB"}, nil); err != nil {
		t.Fatal(err)
	}
	// Now scan only rootA, missing a2. The count must be 1 (a2) and must not
	// include the already-stale b1 under the unscanned rootB.
	result, err := s.ReconcileRepositories(ctx, []string{"rootA"}, repos[:1])
	if err != nil {
		t.Fatal(err)
	}
	if result.Stale != 1 {
		t.Fatalf("scoped stale count = %d, want 1 (a2 only)", result.Stale)
	}
}

// TestCreateExclusionRejectsDuplicate covers L4.
func TestCreateExclusionRejectsDuplicate(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)
	if _, err := s.CreateExclusion(ctx, Exclusion{ID: "e1", RootID: "root", RelativePath: "a/b", Reason: "expensive"}); err != nil {
		t.Fatal(err)
	}
	_, err := s.CreateExclusion(ctx, Exclusion{ID: "e2", RootID: "root", RelativePath: "a/b", Reason: "again"})
	if !errors.Is(err, ErrExclusionExists) {
		t.Fatalf("CreateExclusion error = %v, want ErrExclusionExists", err)
	}
}

// TestOperationOutputTruncatedPersists covers L1.
func TestOperationOutputTruncatedPersists(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)
	seedRepository(t, s, "repo", "/repo", "root")
	now := time.Now().UTC()
	exit := 0
	if err := s.SaveOperation(ctx, operations.Record{
		ID: "op", RepositoryID: "repo", CommonGitDir: "/repo/.git", Kind: "log",
		State: operations.StateSucceeded, CreatedAt: now, CompletedAt: &now,
		OutputTruncated: true, ExitCode: &exit, DisplayCommand: []string{"git", "log"},
	}); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetOperation(ctx, "op")
	if err != nil || !got.OutputTruncated {
		t.Fatalf("GetOperation OutputTruncated = %v err=%v, want true", got.OutputTruncated, err)
	}
	listed, err := s.ListOperations(ctx, 10)
	if err != nil || len(listed) != 1 || !listed[0].OutputTruncated {
		t.Fatalf("ListOperations OutputTruncated not preserved: %#v err=%v", listed, err)
	}
}

// TestMigrationNormalizesLegacyTimestamps covers M1 backward compatibility: the
// data migration losslessly rewrites pre-existing variable-width timestamps to
// the fixed-width form.
func TestMigrationNormalizesLegacyTimestamps(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)
	seedRepository(t, s, "repo", "/repo", "root")

	// Overwrite with legacy variable-width values (no fraction, and a 1-digit
	// fraction) as older builds would have stored them.
	if _, err := s.DB().ExecContext(ctx,
		"UPDATE repositories SET discovered_at = '2026-07-30T12:00:00Z', last_seen_at = '2026-07-30T12:00:00.5Z' WHERE id = ?", "repo",
	); err != nil {
		t.Fatal(err)
	}
	// Re-run migration 003 by clearing its ledger entry.
	if _, err := s.DB().ExecContext(ctx,
		"DELETE FROM schema_migrations WHERE name = ?", "migrations/003_fixed_width_timestamps.sql",
	); err != nil {
		t.Fatal(err)
	}
	if err := s.migrate(ctx); err != nil {
		t.Fatal(err)
	}

	var discovered, lastSeen string
	if err := s.DB().QueryRowContext(ctx,
		"SELECT discovered_at, last_seen_at FROM repositories WHERE id = ?", "repo",
	).Scan(&discovered, &lastSeen); err != nil {
		t.Fatal(err)
	}
	if discovered != "2026-07-30T12:00:00.000000000Z" {
		t.Fatalf("discovered_at = %q, want zero-padded fixed width", discovered)
	}
	if lastSeen != "2026-07-30T12:00:00.500000000Z" {
		t.Fatalf("last_seen_at = %q, want zero-padded fixed width", lastSeen)
	}
	// Round-trips through the public API without parse errors.
	if _, err := s.GetRepository(ctx, "repo"); err != nil {
		t.Fatalf("GetRepository after normalization: %v", err)
	}
}
