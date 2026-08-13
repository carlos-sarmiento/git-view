package store

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/carlos-sarmiento/git-view/internal/operations"
	"github.com/carlos-sarmiento/git-view/internal/repository"
)

func TestSaveAndListOperations(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "gitviewer.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	now := time.Now().UTC()
	_, err = s.ReconcileRepositories(ctx, nil, []repository.Repository{{
		ID: "repo", WorktreePath: "/repo", GitDir: "/repo/.git", CommonGitDir: "/repo/.git",
		RootID: "root", DisplayName: "repo", DiscoveredAt: now, LastSeenAt: now,
	}})
	if err != nil {
		t.Fatal(err)
	}
	exit := 0
	record := operations.Record{
		ID: "op", RepositoryID: "repo", CommonGitDir: "/repo/.git", Kind: "stage",
		State: operations.StateSucceeded, CreatedAt: now, CompletedAt: &now,
		DisplayCommand: []string{"git", "add", "--", "file"}, ExitCode: &exit,
		StateBefore: &operations.RepositorySnapshot{HeadOID: "before", Counts: operations.CountsSnapshot{Unstaged: 1}},
		StateAfter:  &operations.RepositorySnapshot{HeadOID: "after", Counts: operations.CountsSnapshot{Staged: 1}},
	}
	if err := s.SaveOperation(ctx, record); err != nil {
		t.Fatal(err)
	}
	listed, err := s.ListOperations(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 1 || listed[0].ID != "op" || listed[0].DisplayCommand[1] != "add" {
		t.Fatalf("operations = %#v", listed)
	}
	if listed[0].StateBefore == nil || listed[0].StateBefore.HeadOID != "before" || listed[0].StateAfter == nil || listed[0].StateAfter.HeadOID != "after" {
		t.Fatalf("operation snapshots = %#v", listed[0])
	}
}

func TestSaveOperationsPersistsBatchAtomically(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "gitviewer.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	now := time.Now().UTC()
	if _, err := s.ReconcileRepositories(ctx, nil, []repository.Repository{{
		ID: "repo", WorktreePath: "/repo", GitDir: "/repo/.git", CommonGitDir: "/repo/.git",
		RootID: "root", DisplayName: "repo", DiscoveredAt: now, LastSeenAt: now,
	}}); err != nil {
		t.Fatal(err)
	}
	valid := operations.Record{
		ID: "sync-pull", RepositoryID: "repo", CommonGitDir: "/repo/.git",
		Kind: "sync_pull", State: operations.StateQueued, CreatedAt: now,
	}
	invalid := valid
	invalid.ID = "sync-push"
	invalid.Kind = "sync_push"
	invalid.RepositoryID = "missing"
	if err := s.SaveOperations(ctx, []operations.Record{valid, invalid}); err == nil {
		t.Fatal("invalid batch was persisted")
	}
	if _, err := s.GetOperation(ctx, valid.ID); err == nil {
		t.Fatal("first operation survived a failed batch")
	}

	invalid.RepositoryID = "repo"
	if err := s.SaveOperations(ctx, []operations.Record{valid, invalid}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{valid.ID, invalid.ID} {
		if _, err := s.GetOperation(ctx, id); err != nil {
			t.Fatalf("load persisted batch operation %s: %v", id, err)
		}
	}
}

func TestGetAndRetentionCleanupPreserveRunningOperations(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "gitviewer.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	now := time.Now().UTC()
	_, err = s.ReconcileRepositories(ctx, nil, []repository.Repository{{
		ID: "repo", WorktreePath: "/repo", GitDir: "/repo/.git", CommonGitDir: "/repo/.git",
		RootID: "root", DisplayName: "repo", DiscoveredAt: now, LastSeenAt: now,
	}})
	if err != nil {
		t.Fatal(err)
	}
	old := now.Add(-48 * time.Hour)
	completed := old.Add(time.Minute)
	for _, record := range []operations.Record{
		{ID: "old-complete", RepositoryID: "repo", CommonGitDir: "/repo/.git", Kind: "commit", State: operations.StateSucceeded, CreatedAt: old, CompletedAt: &completed, DisplayCommand: []string{"git", "commit"}},
		{ID: "old-running", RepositoryID: "repo", CommonGitDir: "/repo/.git", Kind: "fetch", State: operations.StateRunning, CreatedAt: old, StartedAt: &old, DisplayCommand: []string{"git", "fetch"}},
		{ID: "recent", RepositoryID: "repo", CommonGitDir: "/repo/.git", Kind: "stage", State: operations.StateSucceeded, CreatedAt: now, CompletedAt: &now, DisplayCommand: []string{"git", "add"}},
	} {
		if err := s.SaveOperation(ctx, record); err != nil {
			t.Fatal(err)
		}
	}
	loaded, err := s.GetOperation(ctx, "recent")
	if err != nil || loaded.Kind != "stage" || loaded.State != operations.StateSucceeded {
		t.Fatalf("GetOperation()=%+v err=%v", loaded, err)
	}
	deleted, err := s.DeleteOperationsBefore(ctx, now.Add(-24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if deleted != 1 {
		t.Fatalf("deleted=%d, want 1", deleted)
	}
	if _, err := s.GetOperation(ctx, "old-complete"); err == nil {
		t.Fatal("expired terminal operation was retained")
	}
	if _, err := s.GetOperation(ctx, "old-running"); err != nil {
		t.Fatalf("running recovery evidence was deleted: %v", err)
	}
}

func TestLatestTerminalOperationsReturnsNewestPerRepository(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "gitviewer.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	now := time.Now().UTC()
	_, err = s.ReconcileRepositories(ctx, nil, []repository.Repository{{
		ID: "repo", WorktreePath: "/repo", GitDir: "/repo/.git", CommonGitDir: "/repo/.git",
		RootID: "root", DisplayName: "repo", DiscoveredAt: now, LastSeenAt: now,
	}})
	if err != nil {
		t.Fatal(err)
	}
	older := now.Add(-time.Minute)
	for _, record := range []operations.Record{
		{ID: "fetch", RepositoryID: "repo", CommonGitDir: "/repo/.git", Kind: "fetch", State: operations.StateSucceeded, CreatedAt: older, CompletedAt: &older, DisplayCommand: []string{"git", "fetch"}},
		{ID: "push", RepositoryID: "repo", CommonGitDir: "/repo/.git", Kind: "push", State: operations.StateFailed, CreatedAt: now, CompletedAt: &now, DisplayCommand: []string{"git", "push"}},
		{ID: "queued", RepositoryID: "repo", CommonGitDir: "/repo/.git", Kind: "pull", State: operations.StateQueued, CreatedAt: now.Add(time.Second), DisplayCommand: []string{"git", "pull"}},
	} {
		if err := s.SaveOperation(ctx, record); err != nil {
			t.Fatal(err)
		}
	}
	latest, err := s.LatestTerminalOperations(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := latest["repo"]; got.ID != "push" || got.Kind != "push" || got.State != operations.StateFailed || got.CompletedAt == nil || !got.CompletedAt.Equal(now) {
		t.Fatalf("latest terminal operation = %+v", got)
	}
}

func TestOpenReconcilesInterruptedOperations(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "gitviewer.db")
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Add(-time.Minute)
	_, err = s.ReconcileRepositories(ctx, nil, []repository.Repository{{
		ID: "repo", WorktreePath: "/repo", GitDir: "/repo/.git", CommonGitDir: "/repo/.git",
		RootID: "root", DisplayName: "repo", DiscoveredAt: now, LastSeenAt: now,
	}})
	if err != nil {
		t.Fatal(err)
	}
	started := now.Add(time.Second)
	completed := now.Add(2 * time.Second)
	exitCode := 0
	for _, record := range []operations.Record{
		{
			ID: "queued", RepositoryID: "repo", CommonGitDir: "/repo/.git", Kind: "fetch",
			State: operations.StateQueued, CreatedAt: now, Cancellable: true,
		},
		{
			ID: "running", RepositoryID: "repo", CommonGitDir: "/repo/.git", Kind: "push",
			State: operations.StateRunning, CreatedAt: now, StartedAt: &started, Cancellable: true,
			Stderr: "partial diagnostic", StateBefore: &operations.RepositorySnapshot{HeadOID: "before"},
		},
		{
			ID: "complete", RepositoryID: "repo", CommonGitDir: "/repo/.git", Kind: "stage",
			State: operations.StateSucceeded, CreatedAt: now, CompletedAt: &completed, ExitCode: &exitCode,
		},
	} {
		if err := s.SaveOperation(ctx, record); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	s, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	var firstCompletedAt time.Time
	for _, id := range []string{"queued", "running"} {
		record, err := s.GetOperation(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if record.State != operations.StateFailed || record.CompletedAt == nil || record.ExitCode == nil || *record.ExitCode != -1 {
			t.Fatalf("reconciled %s operation = %+v", id, record)
		}
		if record.FailureCategory != "service_restarted" || !record.FollowUpRequired || record.Cancellable {
			t.Fatalf("reconciled %s recovery flags = %+v", id, record)
		}
		if !strings.Contains(record.Stderr, interruptedOperationMessage) {
			t.Fatalf("reconciled %s stderr = %q", id, record.Stderr)
		}
		if record.StateAfter == nil || record.StateAfter.CaptureError != interruptedOperationMessage || !record.StateAfter.CapturedAt.Equal(*record.CompletedAt) {
			t.Fatalf("reconciled %s state after = %+v", id, record.StateAfter)
		}
		if id == "queued" && record.StartedAt != nil {
			t.Fatalf("queued operation acquired a start time: %+v", record)
		}
		if id == "running" && (record.StartedAt == nil || !record.StartedAt.Equal(started) || record.StateBefore == nil || record.StateBefore.HeadOID != "before" || !strings.Contains(record.Stderr, "partial diagnostic")) {
			t.Fatalf("running operation lost persisted evidence: %+v", record)
		}
		if id == "queued" {
			firstCompletedAt = *record.CompletedAt
		}
	}
	terminal, err := s.GetOperation(ctx, "complete")
	if err != nil || terminal.State != operations.StateSucceeded || terminal.CompletedAt == nil || !terminal.CompletedAt.Equal(completed) {
		t.Fatalf("terminal operation changed during reconciliation: %+v err=%v", terminal, err)
	}

	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	queued, err := s.GetOperation(ctx, "queued")
	if err != nil || queued.CompletedAt == nil || !queued.CompletedAt.Equal(firstCompletedAt) {
		t.Fatalf("startup reconciliation was not idempotent: %+v err=%v", queued, err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
}
