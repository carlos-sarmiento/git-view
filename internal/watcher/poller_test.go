package watcher

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/fsnotify/fsnotify"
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

func TestPollerCoalescesFilesystemEventBursts(t *testing.T) {
	root := t.TempDir()
	gitDir := filepath.Join(root, ".git")
	if err := os.Mkdir(gitDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(gitDir, "HEAD"), []byte("ref: refs/heads/main\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	events := make(chan Invalidation, 32)
	poller := NewPoller(50 * time.Millisecond)
	defer poller.Close()
	if err := poller.Watch(context.Background(), "repo", root, gitDir, func(event Invalidation) { events <- event }); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "busy.txt")
	for index := range 25 {
		if err := os.WriteFile(path, []byte{byte(index)}, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	event := waitInvalidation(t, events)
	if event.Reason != "filesystem_change" {
		t.Fatalf("event = %#v", event)
	}
	select {
	case duplicate := <-events:
		t.Fatalf("event burst was not coalesced: %#v", duplicate)
	case <-time.After(150 * time.Millisecond):
	}
}

func TestPollerWatchesDirectoriesCreatedAfterRegistration(t *testing.T) {
	root := t.TempDir()
	gitDir := filepath.Join(root, ".git")
	if err := os.Mkdir(gitDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(gitDir, "HEAD"), []byte("ref: refs/heads/main\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	events := make(chan Invalidation, 4)
	poller := NewPoller(10 * time.Millisecond)
	defer poller.Close()
	if err := poller.Watch(context.Background(), "repo", root, gitDir, func(event Invalidation) { events <- event }); err != nil {
		t.Fatal(err)
	}
	nested := filepath.Join(root, "new", "nested")
	if err := os.MkdirAll(nested, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nested, "file.txt"), []byte("first"), 0o600); err != nil {
		t.Fatal(err)
	}
	if event := waitInvalidation(t, events); event.Reason != "filesystem_change" {
		t.Fatalf("create event = %#v", event)
	}
	time.Sleep(20 * time.Millisecond)
	if err := os.WriteFile(filepath.Join(nested, "file.txt"), []byte("second"), 0o600); err != nil {
		t.Fatal(err)
	}
	if event := waitInvalidation(t, events); event.Reason != "filesystem_change" {
		t.Fatalf("nested write event = %#v", event)
	}
}

func TestPollerFallsBackWhenNativeEventsDoNotInvalidateGitState(t *testing.T) {
	root := t.TempDir()
	gitDir := filepath.Join(root, ".git")
	if err := os.Mkdir(gitDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(gitDir, "HEAD"), []byte("ref: refs/heads/main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "executable.sh")
	if err := os.WriteFile(path, []byte("first"), 0o600); err != nil {
		t.Fatal(err)
	}

	events := make(chan Invalidation, 4)
	poller := NewPoller(10 * time.Millisecond)
	poller.FallbackInterval = 20 * time.Millisecond
	defer poller.Close()
	if err := poller.Watch(context.Background(), "repo", root, gitDir, func(event Invalidation) { events <- event }); err != nil {
		t.Fatal(err)
	}
	// Chmod events are intentionally not treated as immediate invalidations:
	// they are noisy on some editors, while the fallback fingerprint still
	// catches meaningful executable-bit changes.
	if err := os.Chmod(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if event := waitInvalidation(t, events); event.Reason != "polling_fallback" {
		t.Fatalf("fallback event = %#v", event)
	}
}

func TestPollerPrunesNestedRepositoriesFromParentWatch(t *testing.T) {
	root := t.TempDir()
	gitDir := filepath.Join(root, ".git")
	nested := filepath.Join(root, "nested")
	if err := os.MkdirAll(gitDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(nested, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(gitDir, "HEAD"), []byte("ref: refs/heads/main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	nestedFile := filepath.Join(nested, "tracked.txt")
	if err := os.WriteFile(nestedFile, []byte("initial"), 0o600); err != nil {
		t.Fatal(err)
	}

	events := make(chan Invalidation, 4)
	poller := NewPoller(10 * time.Millisecond)
	poller.FallbackInterval = time.Second
	defer poller.Close()
	if err := poller.Watch(context.Background(), "repo", root, gitDir, func(event Invalidation) { events <- event }); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(nestedFile, []byte("changed"), 0o600); err != nil {
		t.Fatal(err)
	}
	select {
	case event := <-events:
		t.Fatalf("nested repository event leaked into parent watch: %#v", event)
	case <-time.After(100 * time.Millisecond):
	}
	if err := os.WriteFile(filepath.Join(root, "parent.txt"), []byte("changed"), 0o600); err != nil {
		t.Fatal(err)
	}
	if event := waitInvalidation(t, events); event.Reason != "filesystem_change" {
		t.Fatalf("parent event = %#v", event)
	}
}

func TestPollerDetectsExternalStageUnstageAndCommit(t *testing.T) {
	root := t.TempDir()
	runGit(t, root, "init", "-b", "main")
	runGit(t, root, "config", "user.email", "gitviewer@example.test")
	runGit(t, root, "config", "user.name", "GitViewer Test")
	path := filepath.Join(root, "tracked.txt")
	if err := os.WriteFile(path, []byte("initial\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGit(t, root, "add", "--", "tracked.txt")
	runGit(t, root, "commit", "-m", "initial")

	events := make(chan Invalidation, 16)
	poller := NewPoller(10 * time.Millisecond)
	defer poller.Close()
	if err := poller.Watch(context.Background(), "repo", root, filepath.Join(root, ".git"), func(event Invalidation) { events <- event }); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte("changed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	waitFilesystemInvalidation(t, events, "working-tree edit")
	runGit(t, root, "add", "--", "tracked.txt")
	waitFilesystemInvalidation(t, events, "stage")
	runGit(t, root, "restore", "--staged", "--", "tracked.txt")
	waitFilesystemInvalidation(t, events, "unstage")
	runGit(t, root, "add", "--", "tracked.txt")
	waitFilesystemInvalidation(t, events, "restage")
	runGit(t, root, "commit", "-m", "external")
	waitFilesystemInvalidation(t, events, "commit")
}

func TestTrackedGenericDirectoriesParticipateInWatchesAndFingerprints(t *testing.T) {
	root := t.TempDir()
	runGit(t, root, "init", "-b", "main")

	directories := []string{"bin", "vendor", ".yarn", "target", "build", "out"}
	for _, directory := range directories {
		path := filepath.Join(root, directory, "tracked.txt")
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("initial\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	runGit(t, root, "add", "--", ".")

	native, err := fsnotify.NewBufferedWatcher(64)
	if err != nil {
		t.Fatal(err)
	}
	defer native.Close()
	budget := &watchBudget{native: native, max: 64}
	if err := addWatchTree(budget, root, true, newWorktreeRelevance(root)); err != nil {
		t.Fatal(err)
	}
	watched := make(map[string]struct{}, len(native.WatchList()))
	for _, path := range native.WatchList() {
		watched[filepath.Clean(path)] = struct{}{}
	}
	for _, directory := range directories {
		path := filepath.Join(root, directory)
		if _, ok := watched[path]; !ok {
			t.Errorf("tracked generic directory %q was not watched", directory)
		}
		if !shouldWatchCreatedDirectory(path, root) {
			t.Errorf("tracked generic directory %q would be pruned after creation", directory)
		}
	}

	previous, err := fingerprint(root)
	if err != nil {
		t.Fatal(err)
	}
	for index, directory := range directories {
		path := filepath.Join(root, directory, "tracked.txt")
		if err := os.WriteFile(path, []byte("changed payload "+directory+string(rune('a'+index))+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		current, err := fingerprint(root)
		if err != nil {
			t.Fatal(err)
		}
		if current == previous {
			t.Errorf("fingerprint ignored tracked generic directory %q", directory)
		}
		previous = current
	}
}

func TestIgnoredUntrackedGenericDirectoryIsPruned(t *testing.T) {
	root := t.TempDir()
	runGit(t, root, "init", "-b", "main")
	if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte("build/\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "build")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(path, "ignored.txt")
	if err := os.WriteFile(file, []byte("initial\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	relevance := newWorktreeRelevance(root)
	if !relevance.shouldPrune(path) {
		t.Fatal("ignored untracked generic directory was not prunable")
	}
	if shouldWatchCreatedDirectory(path, root) {
		t.Fatal("ignored untracked generic directory would be watched after creation")
	}
	native, err := fsnotify.NewBufferedWatcher(16)
	if err != nil {
		t.Fatal(err)
	}
	defer native.Close()
	if err := addWatchTree(&watchBudget{native: native, max: 16}, root, true, relevance); err != nil {
		t.Fatal(err)
	}
	for _, watched := range native.WatchList() {
		if filepath.Clean(watched) == path {
			t.Fatal("ignored untracked generic directory received a native watch")
		}
	}

	before, err := fingerprint(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("changed ignored content\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	after, err := fingerprint(root)
	if err != nil {
		t.Fatal(err)
	}
	if after != before {
		t.Fatal("ignored untracked generic directory affected fallback fingerprint")
	}
}

func TestGitInspectionFailureIncludesGenericDirectory(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "build")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(path, "file.txt")
	if err := os.WriteFile(file, []byte("initial\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	relevance := newWorktreeRelevance(root)
	if relevance.trackedKnown {
		t.Fatal("non-repository unexpectedly produced tracked Git state")
	}
	if relevance.shouldPrune(path) {
		t.Fatal("Git inspection failure pruned a generic directory")
	}
	if !shouldWatchCreatedDirectory(path, root) {
		t.Fatal("Git inspection failure rejected a newly created generic directory")
	}
	native, err := fsnotify.NewBufferedWatcher(16)
	if err != nil {
		t.Fatal(err)
	}
	defer native.Close()
	if err := addWatchTree(&watchBudget{native: native, max: 16}, root, true, relevance); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, watched := range native.WatchList() {
		if filepath.Clean(watched) == path {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("Git inspection failure omitted a generic directory from native watches")
	}

	before, err := fingerprint(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("changed after Git failure\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	after, err := fingerprint(root)
	if err != nil {
		t.Fatal(err)
	}
	if after == before {
		t.Fatal("Git inspection failure omitted a generic directory from fallback fingerprint")
	}
}

func waitInvalidation(t *testing.T, events <-chan Invalidation) Invalidation {
	t.Helper()
	select {
	case event := <-events:
		return event
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for repository invalidation")
		return Invalidation{}
	}
}

func waitFilesystemInvalidation(t *testing.T, events <-chan Invalidation, operation string) {
	t.Helper()
	event := waitInvalidation(t, events)
	if event.RepositoryID != "repo" || event.Reason != "filesystem_change" {
		t.Fatalf("%s event = %#v", operation, event)
	}
}

func runGit(t *testing.T, directory string, args ...string) {
	t.Helper()
	command := exec.Command("git", args...)
	command.Dir = directory
	command.Env = append(os.Environ(), "LC_ALL=C")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, output)
	}
}
