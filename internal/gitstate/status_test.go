package gitstate_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/carlos-sarmiento/git-view/internal/gitexec"
	"github.com/carlos-sarmiento/git-view/internal/gitstate"
	"github.com/carlos-sarmiento/git-view/internal/repository"
)

func TestReaderStatusDoesNotRefreshIndex(t *testing.T) {
	f := newGitFixture(t, true)
	indexPath := filepath.Join(f.dir, ".git", "index")
	before, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	trackedPath := filepath.Join(f.dir, "tracked.txt")
	info, err := os.Stat(trackedPath)
	if err != nil {
		t.Fatal(err)
	}
	changed := info.ModTime().Add(2 * time.Second)
	if err := os.Chtimes(trackedPath, changed, changed); err != nil {
		t.Fatal(err)
	}

	runner, err := gitexec.NewRunner(f.git, 5*time.Second, 1<<20, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	status, err := (gitstate.Reader{Runner: runner}).Status(context.Background(), repository.Repository{
		ID:           "repo",
		WorktreePath: f.dir,
	})
	if err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("background status refreshed the Git index")
	}
	if !status.Clean {
		t.Fatalf("mtime-only change reported a dirty worktree: %+v", status)
	}
}

func TestParsePorcelainV2RealGitMixedStatesAndUnusualPaths(t *testing.T) {
	f := newGitFixture(t, false)
	for path, content := range map[string]string{
		"modified.txt": "base\n", "deleted.txt": "base\n", "rename-old.txt": "rename content long enough\n",
		"mixed.txt": "base\n", "unchanged.txt": "base\n",
	} {
		f.write(path, content)
	}
	f.run("add", "--", ".")
	f.run("commit", "-m", "fixture base")

	f.write("modified.txt", "modified\n")
	if err := os.Remove(filepath.Join(f.dir, "deleted.txt")); err != nil {
		t.Fatal(err)
	}
	f.run("mv", "--", "rename-old.txt", "rename new.txt")
	f.write("added.txt", "added\n")
	f.run("add", "--", "added.txt")
	f.write("mixed.txt", "staged\n")
	f.run("add", "--", "mixed.txt")
	f.write("mixed.txt", "staged\nunstaged\n")
	unusual := []string{"space name.txt", "tab\tname.txt", "unicodé-雪.txt", "line\nbreak.txt"}
	for _, path := range unusual {
		f.write(path, "untracked\n")
	}

	raw := f.output("status", "--porcelain=v2", "--branch", "-z", "--untracked-files=all")
	status, err := gitstate.ParsePorcelainV2(raw)
	if err != nil {
		t.Fatal(err)
	}
	if status.Branch.Name != "main" || status.Branch.Unborn || status.Branch.Detached {
		t.Fatalf("unexpected branch: %+v", status.Branch)
	}
	changes := byPath(status.Changes)
	assertStatuses(t, changes["modified.txt"], repository.ChangeUnchanged, repository.ChangeModified)
	assertStatuses(t, changes["deleted.txt"], repository.ChangeUnchanged, repository.ChangeDeleted)
	assertStatuses(t, changes["added.txt"], repository.ChangeAdded, repository.ChangeUnchanged)
	assertStatuses(t, changes["mixed.txt"], repository.ChangeModified, repository.ChangeModified)
	rename := changes["rename new.txt"]
	if rename.IndexStatus != repository.ChangeRenamed || rename.OriginalPath != "rename-old.txt" {
		t.Fatalf("unexpected rename: %+v", rename)
	}
	for _, path := range unusual {
		assertStatuses(t, changes[path], repository.ChangeUnchanged, repository.ChangeUntracked)
	}
	if status.Counts.Staged != 3 || status.Counts.Unstaged != 3 || status.Counts.Untracked != len(unusual) || status.Counts.Conflicts != 0 {
		t.Fatalf("unexpected counts: %+v", status.Counts)
	}
	if status.Clean {
		t.Fatal("dirty fixture reported clean")
	}
}

func TestParsePorcelainV2UnbornAndDetached(t *testing.T) {
	t.Run("unborn", func(t *testing.T) {
		f := newGitFixture(t, false)
		status, err := gitstate.ParsePorcelainV2(f.output("status", "--porcelain=v2", "--branch", "-z", "--untracked-files=all"))
		if err != nil {
			t.Fatal(err)
		}
		if !status.Branch.Unborn || status.Branch.Name != "main" || !status.Clean {
			t.Fatalf("unexpected unborn state: %+v", status)
		}
	})
	t.Run("detached", func(t *testing.T) {
		f := newGitFixture(t, true)
		f.run("checkout", "--detach")
		status, err := gitstate.ParsePorcelainV2(f.output("status", "--porcelain=v2", "--branch", "-z", "--untracked-files=all"))
		if err != nil {
			t.Fatal(err)
		}
		if !status.Branch.Detached || status.Branch.Name != "" || status.Branch.OID == "" {
			t.Fatalf("unexpected detached state: %+v", status.Branch)
		}
	})
}

func TestParsePorcelainV2ConflictAndStages(t *testing.T) {
	f := newGitFixture(t, true)
	f.run("checkout", "-b", "other")
	f.write("tracked.txt", "other\n")
	f.run("commit", "-am", "other change")
	f.run("checkout", "main")
	f.write("tracked.txt", "main\n")
	f.run("commit", "-am", "main change")
	f.runFails("merge", "other")

	status, err := gitstate.ParsePorcelainV2(f.output("status", "--porcelain=v2", "--branch", "-z", "--untracked-files=all"))
	if err != nil {
		t.Fatal(err)
	}
	change := byPath(status.Changes)["tracked.txt"]
	if change.Conflict != repository.ConflictBothModified || change.ConflictStages == nil {
		t.Fatalf("unexpected conflict: %+v", change)
	}
	if change.ConflictStages.Base.OID == "" || change.ConflictStages.Ours.OID == "" || change.ConflictStages.Theirs.OID == "" {
		t.Fatalf("missing conflict stage identities: %+v", change.ConflictStages)
	}
	if status.Counts.Conflicts != 1 || status.Counts.Staged != 0 || status.Counts.Unstaged != 0 {
		t.Fatalf("unexpected conflict counts: %+v", status.Counts)
	}
}

func TestParseAheadBehindAndBranchHeader(t *testing.T) {
	branch, err := gitstate.ParseBranchHeaders([]byte("# branch.oid abc\x00# branch.head feature\x00# branch.upstream origin/feature\x00# branch.ab +12 -3\x00"))
	if err != nil {
		t.Fatal(err)
	}
	if branch.Name != "feature" || branch.Upstream != "origin/feature" || branch.Ahead != 12 || branch.Behind != 3 {
		t.Fatalf("unexpected branch: %+v", branch)
	}
	ahead, behind, err := gitstate.ParseAheadBehind([]byte("7\t4\n"))
	if err != nil || ahead != 7 || behind != 4 {
		t.Fatalf("unexpected ahead/behind: %d %d %v", ahead, behind, err)
	}
}

func TestParsePorcelainV2SubmoduleState(t *testing.T) {
	sub := newGitFixture(t, true)
	parent := newGitFixture(t, true)
	parent.run("-c", "protocol.file.allow=always", "submodule", "add", sub.dir, "modules/sub")
	parent.run("commit", "-am", "add submodule")
	subPath := filepath.Join(parent.dir, "modules", "sub")
	if err := os.WriteFile(filepath.Join(subPath, "tracked.txt"), []byte("modified\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(subPath, "untracked.txt"), []byte("new\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	status, err := gitstate.ParsePorcelainV2(parent.output("status", "--porcelain=v2", "--branch", "-z", "--untracked-files=all"))
	if err != nil {
		t.Fatal(err)
	}
	change := byPath(status.Changes)["modules/sub"]
	if !change.Submodule.IsSubmodule || !change.Submodule.TrackedModified || !change.Submodule.UntrackedContent {
		t.Fatalf("unexpected submodule state: %+v", change)
	}
}

func TestRealGitAheadBehindDivergedAndUnpublished(t *testing.T) {
	f := newGitFixture(t, true)
	f.run("branch", "upstream")
	f.run("branch", "--set-upstream-to=upstream", "main")
	f.write("main.txt", "main\n")
	f.run("add", "--", "main.txt")
	f.run("commit", "-m", "main ahead")
	branch, err := gitstate.ParseBranchHeaders(f.output("status", "--porcelain=v2", "--branch", "-z", "--untracked-files=all"))
	if err != nil {
		t.Fatal(err)
	}
	if branch.Ahead != 1 || branch.Behind != 0 || branch.Upstream != "upstream" {
		t.Fatalf("unexpected ahead state: %+v", branch)
	}

	f.run("checkout", "upstream")
	f.write("upstream.txt", "upstream\n")
	f.run("add", "--", "upstream.txt")
	f.run("commit", "-m", "upstream ahead")
	f.run("checkout", "main")
	branch, err = gitstate.ParseBranchHeaders(f.output("status", "--porcelain=v2", "--branch", "-z", "--untracked-files=all"))
	if err != nil {
		t.Fatal(err)
	}
	if branch.Ahead != 1 || branch.Behind != 1 {
		t.Fatalf("unexpected diverged state: %+v", branch)
	}
	ahead, behind, err := gitstate.ParseAheadBehind(f.output("rev-list", "--left-right", "--count", "HEAD...@{upstream}"))
	if err != nil || ahead != 1 || behind != 1 {
		t.Fatalf("unexpected rev-list divergence: %d/%d err=%v", ahead, behind, err)
	}

	f.run("checkout", "-b", "unpublished")
	branch, err = gitstate.ParseBranchHeaders(f.output("status", "--porcelain=v2", "--branch", "-z", "--untracked-files=all"))
	if err != nil {
		t.Fatal(err)
	}
	if branch.Upstream != "" || branch.Ahead != 0 || branch.Behind != 0 {
		t.Fatalf("new branch should be unpublished: %+v", branch)
	}
}

func byPath(changes []repository.FileChange) map[string]repository.FileChange {
	result := make(map[string]repository.FileChange, len(changes))
	for _, change := range changes {
		result[change.Path] = change
	}
	return result
}

func assertStatuses(t *testing.T, change repository.FileChange, index, worktree repository.ChangeStatus) {
	t.Helper()
	if change.IndexStatus != index || change.WorktreeStatus != worktree {
		t.Fatalf("unexpected state for %q: index=%s worktree=%s, want %s/%s", change.Path, change.IndexStatus, change.WorktreeStatus, index, worktree)
	}
}
