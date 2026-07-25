package discovery

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/carlos-sarmiento/git-view/internal/config"
	"github.com/carlos-sarmiento/git-view/internal/gitexec"
	"github.com/carlos-sarmiento/git-view/internal/repository"
)

func TestScannerFindsNestedHiddenAndLinkedWorktreeRepositories(t *testing.T) {
	root := t.TempDir()
	parent := filepath.Join(root, "parent")
	nested := filepath.Join(parent, "ignored", "nested")
	hidden := filepath.Join(root, ".hidden", "repo")
	for _, path := range []string{parent, nested, hidden} {
		initRepository(t, path)
	}
	linked := filepath.Join(root, "linked")
	runGit(t, parent, "worktree", "add", "-b", "linked-test", linked)
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "escape")); err != nil {
		t.Fatal(err)
	}

	runner, err := gitexec.NewRunner("git", 10*time.Second, 1<<20, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	report, err := (Scanner{Inspector: repository.IdentityInspector{Runner: runner}, Concurrency: 2}).Scan(
		context.Background(),
		[]config.Root{{ID: "root", Name: "Root", Path: root}},
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	paths := make(map[string]bool)
	for _, repo := range report.Repositories {
		paths[repo.WorktreePath] = true
	}
	for _, want := range []string{parent, nested, hidden, linked} {
		if !paths[want] {
			t.Errorf("repository %q was not discovered; got %#v", want, paths)
		}
	}
	var escapeReason string
	gitMetadataSkips := 0
	for _, skipped := range report.Excluded {
		if skipped.Path == filepath.Join(root, "escape") {
			escapeReason = skipped.Reason
			if skipped.Category != "symlink" {
				t.Errorf("escape symlink category = %q", skipped.Category)
			}
		}
		if skipped.Category == "git-directory" {
			gitMetadataSkips++
		}
	}
	if escapeReason != "symlink not followed: target escapes configured root" {
		t.Fatalf("escape symlink reason = %q; report=%+v", escapeReason, report.Excluded)
	}
	if gitMetadataSkips < 4 {
		t.Fatalf("Git metadata skips = %d; report=%+v", gitMetadataSkips, report.Excluded)
	}
}

func TestScannerExplainsExclusionAndManualRegister(t *testing.T) {
	root := t.TempDir()
	excluded := filepath.Join(root, "expensive", "repo")
	initRepository(t, excluded)
	runner, err := gitexec.NewRunner("git", 10*time.Second, 1<<20, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	scanner := Scanner{Inspector: repository.IdentityInspector{Runner: runner}, Concurrency: 1}
	report, err := scanner.Scan(context.Background(), []config.Root{{ID: "root", Name: "Root", Path: root}}, []config.Exclusion{{RootID: "root", Path: "expensive", Reason: "fixture exclusion"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Repositories) != 0 || len(report.Excluded) != 1 || report.Excluded[0].Category != "excluded" || report.Excluded[0].Reason != "fixture exclusion" {
		t.Fatalf("unexpected report: %#v", report)
	}
	repo, err := scanner.Register(context.Background(), config.Root{ID: "root", Name: "Root", Path: root}, excluded)
	if err != nil {
		t.Fatal(err)
	}
	if repo.WorktreePath != excluded {
		t.Fatalf("registered path = %q, want %q", repo.WorktreePath, excluded)
	}
}

func initRepository(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o700); err != nil {
		t.Fatal(err)
	}
	runGit(t, path, "init")
	runGit(t, path, "config", "user.name", "GitViewer Test")
	runGit(t, path, "config", "user.email", "gitviewer@example.invalid")
	if err := os.WriteFile(filepath.Join(path, "README.md"), []byte("fixture\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGit(t, path, "add", "--", "README.md")
	runGit(t, path, "commit", "-m", "fixture")
}

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "LC_ALL=C")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, output)
	}
}
