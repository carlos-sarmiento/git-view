package repository

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/carlos-sarmiento/git-view/internal/gitexec"
)

func TestIdentityInspectorAndLinkedWorktree(t *testing.T) {
	git := requireGit(t)
	main := t.TempDir()
	runGit(t, git, main, "init", "-b", "main")
	runGit(t, git, main, "config", "user.name", "GitViewer Tests")
	runGit(t, git, main, "config", "user.email", "gitviewer@example.test")
	writeTestFile(t, filepath.Join(main, "tracked.txt"), "base\n")
	runGit(t, git, main, "add", "--", "tracked.txt")
	runGit(t, git, main, "commit", "-m", "initial")

	linked := filepath.Join(t.TempDir(), "linked worktree")
	runGit(t, git, main, "worktree", "add", "-b", "linked", linked)
	runner, err := gitexec.NewRunner(git, 3*time.Second, 1<<20, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 7, 25, 12, 0, 0, 0, time.UTC)
	inspector := IdentityInspector{Runner: runner, Now: func() time.Time { return now }}

	mainRepo, err := inspector.Inspect(context.Background(), main, "root-a")
	if err != nil {
		t.Fatal(err)
	}
	linkedRepo, err := inspector.Inspect(context.Background(), linked, "root-a")
	if err != nil {
		t.Fatal(err)
	}
	mainCanonical, _ := filepath.EvalSymlinks(main)
	linkedCanonical, _ := filepath.EvalSymlinks(linked)
	if mainRepo.WorktreePath != mainCanonical || mainRepo.Worktree.IsLinked || mainRepo.CommonGitDir != mainRepo.GitDir {
		t.Fatalf("unexpected main identity: %+v", mainRepo)
	}
	if linkedRepo.WorktreePath != linkedCanonical || !linkedRepo.Worktree.IsLinked || linkedRepo.Worktree.MainWorktree != mainCanonical {
		t.Fatalf("unexpected linked identity: %+v", linkedRepo)
	}
	if linkedRepo.GitDir == linkedRepo.CommonGitDir || linkedRepo.CommonGitDir != mainRepo.CommonGitDir {
		t.Fatalf("worktree Git directory relationship is wrong: main=%+v linked=%+v", mainRepo, linkedRepo)
	}
	if mainRepo.ID == linkedRepo.ID || mainRepo.ID != IDForWorktree(mainCanonical) || linkedRepo.ID != IDForWorktree(linkedCanonical) {
		t.Fatalf("repository IDs are not stable per worktree: %q %q", mainRepo.ID, linkedRepo.ID)
	}
	if mainRepo.DiscoveredAt != now || mainRepo.LastSeenAt != now {
		t.Fatalf("timestamps not populated: %+v", mainRepo)
	}
}

func TestParseIdentityRejectsBareRepository(t *testing.T) {
	_, err := ParseIdentity([]byte("/tmp/work\n/tmp/git\n/tmp/git\ntrue\n"), "/tmp/work", "root")
	if err == nil || !strings.Contains(err.Error(), "bare") {
		t.Fatalf("expected bare repository error, got %v", err)
	}
}

func TestParseWorktreeListPreservesSpaces(t *testing.T) {
	raw := []byte("worktree /repo/main tree\x00HEAD abc\x00branch refs/heads/main\x00\x00worktree /repo/linked\x00HEAD def\x00detached\x00locked reason with spaces\x00\x00")
	entries, err := ParseWorktreeList(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 || entries[0].Path != "/repo/main tree" || entries[1].Locked != "reason with spaces" || !entries[1].Detached {
		t.Fatalf("unexpected worktrees: %+v", entries)
	}
}

func requireGit(t *testing.T) string {
	t.Helper()
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("installed Git is required")
	}
	return git
}

func runGit(t *testing.T, git, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command(git, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_EDITOR=true", "LC_ALL=C")
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, output)
	}
	return string(output)
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
