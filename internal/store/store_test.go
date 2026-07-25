package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/carlos-sarmiento/git-view/internal/repository"
)

func TestOpenAppliesMigrationsAndPersists(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "gitviewer.db")
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB().ExecContext(ctx, `
		INSERT INTO repositories (
			id, worktree_path, git_dir, common_git_dir, root_id, display_name,
			discovered_at, last_seen_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		"repo_1", "/tmp/repo", "/tmp/repo/.git", "/tmp/repo/.git", "root", "repo",
		"2026-07-25T00:00:00Z", "2026-07-25T00:00:00Z"); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	s, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var count int
	if err := s.DB().QueryRowContext(ctx, "SELECT COUNT(*) FROM repositories").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("repository count = %d, want 1", count)
	}
	var migrations int
	if err := s.DB().QueryRowContext(ctx, "SELECT COUNT(*) FROM schema_migrations").Scan(&migrations); err != nil {
		t.Fatal(err)
	}
	if migrations != 2 {
		t.Fatalf("migration count = %d, want 2", migrations)
	}
}

func TestBackupCreatesVerifiedReopenableDatabase(t *testing.T) {
	ctx := context.Background()
	directory := t.TempDir()
	s, err := Open(ctx, filepath.Join(directory, "gitviewer.db"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if _, err := s.ReconcileRepositories(ctx, nil, []repository.Repository{{
		ID: "repo", WorktreePath: "/repo", GitDir: "/repo/.git", CommonGitDir: "/repo/.git",
		RootID: "root", DisplayName: "repo", DiscoveredAt: now, LastSeenAt: now,
	}}); err != nil {
		t.Fatal(err)
	}
	destination := filepath.Join(directory, "backups", "gitviewer.db")
	if err := os.Mkdir(filepath.Dir(destination), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := s.Backup(ctx, destination); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	backup, err := Open(ctx, destination)
	if err != nil {
		t.Fatalf("reopen backup: %v", err)
	}
	defer backup.Close()
	repositories, err := backup.ListRepositories(ctx, false)
	if err != nil || len(repositories) != 1 || repositories[0].Repository.ID != "repo" {
		t.Fatalf("backup repositories=%#v err=%v", repositories, err)
	}
	if err := backup.Backup(ctx, destination); err == nil {
		t.Fatal("Backup overwrote an existing destination")
	}
}
