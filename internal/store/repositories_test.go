package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/carlos-sarmiento/git-view/internal/repository"
)

func TestReconcilePreservesMetadataAndMarksMissingStale(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "gitviewer.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	now := time.Now().UTC()
	repos := []repository.Repository{
		{ID: "one", WorktreePath: "/repos/one", GitDir: "/repos/one/.git", CommonGitDir: "/repos/one/.git", RootID: "root", DisplayName: "one", DiscoveredAt: now, LastSeenAt: now},
		{ID: "two", WorktreePath: "/repos/two", GitDir: "/repos/two/.git", CommonGitDir: "/repos/two/.git", RootID: "root", DisplayName: "two", DiscoveredAt: now, LastSeenAt: now},
	}
	if _, err := s.ReconcileRepositories(ctx, []string{"root"}, repos); err != nil {
		t.Fatal(err)
	}
	alias, group, pinned := "Important", "work", true
	if err := s.UpdateRepositoryMetadata(ctx, "one", RepositoryMetadataPatch{Alias: &alias, Group: &group, Pinned: &pinned}); err != nil {
		t.Fatal(err)
	}
	result, err := s.ReconcileRepositories(ctx, []string{"root"}, repos[:1])
	if err != nil {
		t.Fatal(err)
	}
	if result.Stale != 1 {
		t.Fatalf("stale = %d, want 1", result.Stale)
	}
	listed, err := s.ListRepositories(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 2 || listed[0].Repository.Alias != "Important" || !listed[0].Pinned || listed[0].Group != "work" {
		t.Fatalf("metadata was not preserved: %#v", listed)
	}
	if !listed[1].Repository.Stale {
		t.Fatalf("missing repository was not marked stale: %#v", listed[1])
	}
}
