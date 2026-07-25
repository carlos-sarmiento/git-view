package watcher

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPollerEmitsAfterExternalChange(t *testing.T) {
	root := t.TempDir()
	gitDir := filepath.Join(root, ".git")
	if err := os.Mkdir(gitDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(gitDir, "HEAD"), []byte("ref: refs/heads/main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	events := make(chan Invalidation, 2)
	poller := NewPoller(10 * time.Millisecond)
	defer poller.Close()
	if err := poller.Watch(context.Background(), "repo", root, gitDir, func(event Invalidation) { events <- event }); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "file.txt"), []byte("changed"), 0o600); err != nil {
		t.Fatal(err)
	}
	select {
	case event := <-events:
		if event.RepositoryID != "repo" || event.Reason != "filesystem_change" {
			t.Fatalf("event = %#v", event)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for invalidation")
	}
}

func TestReplacingWatchKeepsNewWatchRegistered(t *testing.T) {
	root := t.TempDir()
	gitDir := filepath.Join(root, ".git")
	if err := os.Mkdir(gitDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(gitDir, "HEAD"), []byte("ref: refs/heads/main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	poller := NewPoller(10 * time.Millisecond)
	defer poller.Close()
	if err := poller.Watch(context.Background(), "repo", root, gitDir, func(Invalidation) {}); err != nil {
		t.Fatal(err)
	}
	events := make(chan Invalidation, 1)
	if err := poller.Watch(context.Background(), "repo", root, gitDir, func(event Invalidation) { events <- event }); err != nil {
		t.Fatal(err)
	}
	time.Sleep(20 * time.Millisecond)
	if poller.ActiveCount() != 1 {
		t.Fatalf("active watches=%d, want 1", poller.ActiveCount())
	}
	if err := os.WriteFile(filepath.Join(root, "same-size.txt"), []byte("first"), 0o600); err != nil {
		t.Fatal(err)
	}
	select {
	case <-events:
	case <-time.After(time.Second):
		t.Fatal("replacement watch did not receive invalidation")
	}
	poller.Stop("repo")
	if poller.ActiveCount() != 0 {
		t.Fatalf("active watches after stop=%d", poller.ActiveCount())
	}
}

func TestPollerEmitsAfterSharedGitDirectoryChange(t *testing.T) {
	root := t.TempDir()
	gitDir := filepath.Join(root, "worktrees", "linked")
	commonGitDir := filepath.Join(root, "common")
	if err := os.MkdirAll(gitDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(commonGitDir, "refs", "heads"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(gitDir, "HEAD"), []byte("ref: refs/heads/main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	events := make(chan Invalidation, 1)
	poller := NewPoller(10 * time.Millisecond)
	defer poller.Close()
	if err := poller.WatchShared(context.Background(), "linked", root, gitDir, commonGitDir, func(event Invalidation) { events <- event }); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(commonGitDir, "refs", "heads", "main"), []byte("0123456789\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	select {
	case event := <-events:
		if event.RepositoryID != "linked" || event.Reason != "filesystem_change" {
			t.Fatalf("event = %#v", event)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for shared Git directory invalidation")
	}
}
