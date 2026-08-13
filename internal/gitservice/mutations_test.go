package gitservice

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/carlos-sarmiento/git-view/internal/gitexec"
	"github.com/carlos-sarmiento/git-view/internal/gitstate"
	"github.com/carlos-sarmiento/git-view/internal/operations"
	"github.com/carlos-sarmiento/git-view/internal/repository"
)

func TestStageUnstageCommitAndDiscardWithRealGit(t *testing.T) {
	fixture := newServiceFixture(t)
	writeFixtureFile(t, fixture.repo.WorktreePath, "tracked.txt", "unstaged\n")
	writeFixtureFile(t, fixture.repo.WorktreePath, "untracked.txt", "untracked\n")

	staged, err := fixture.service.Stage(fixture.repo, ChangeSelection{Scope: "files", Paths: []string{"tracked.txt"}})
	if err != nil {
		t.Fatal(err)
	}
	waitSucceeded(t, fixture.manager, staged.ID)
	if got := fixture.git("diff", "--cached", "--name-only"); strings.TrimSpace(got) != "tracked.txt" {
		t.Fatalf("unexpected staged paths: %q", got)
	}

	unstaged, err := fixture.service.Unstage(fixture.repo, ChangeSelection{Scope: "all"})
	if err != nil {
		t.Fatal(err)
	}
	waitSucceeded(t, fixture.manager, unstaged.ID)
	if got := strings.TrimSpace(fixture.git("diff", "--cached", "--name-only")); got != "" {
		t.Fatalf("index was not cleared: %q", got)
	}

	staged, err = fixture.service.Stage(fixture.repo, ChangeSelection{Scope: "files", Paths: []string{"tracked.txt"}})
	if err != nil {
		t.Fatal(err)
	}
	waitSucceeded(t, fixture.manager, staged.ID)
	commit, err := fixture.service.Commit(context.Background(), fixture.repo, CommitRequest{Mode: "staged", Summary: "staged commit", Body: "body"})
	if err != nil {
		t.Fatal(err)
	}
	waitSucceeded(t, fixture.manager, commit.ID)
	if subject := strings.TrimSpace(fixture.git("log", "-1", "--format=%s%n%b")); subject != "staged commit\nbody" {
		t.Fatalf("commit message was not preserved: %q", subject)
	}
	if _, err := os.Stat(filepath.Join(fixture.repo.WorktreePath, "untracked.txt")); err != nil {
		t.Fatalf("staged commit included/deleted untracked file: %v", err)
	}

	writeFixtureFile(t, fixture.repo.WorktreePath, "tracked.txt", "all tracked\n")
	writeFixtureFile(t, fixture.repo.WorktreePath, "still-untracked.txt", "keep\n")
	commit, err = fixture.service.Commit(context.Background(), fixture.repo, CommitRequest{Mode: "all-tracked", Summary: "all tracked"})
	if err != nil {
		t.Fatal(err)
	}
	waitSucceeded(t, fixture.manager, commit.ID)
	if !strings.Contains(fixture.git("status", "--porcelain", "-z"), "still-untracked.txt") {
		t.Fatal("all-tracked commit unexpectedly included untracked file")
	}

	amend, err := fixture.service.Commit(context.Background(), fixture.repo, CommitRequest{Mode: "amend", Summary: "amended"})
	if err != nil {
		t.Fatal(err)
	}
	waitSucceeded(t, fixture.manager, amend.ID)
	if got := strings.TrimSpace(fixture.git("log", "-1", "--format=%s")); got != "amended" {
		t.Fatalf("amend did not replace message: %q", got)
	}

	writeFixtureFile(t, fixture.repo.WorktreePath, "tracked.txt", "index version\n")
	fixture.git("add", "--", "tracked.txt")
	writeFixtureFile(t, fixture.repo.WorktreePath, "tracked.txt", "working version\n")
	token, err := fixture.service.DiscardStateToken(context.Background(), fixture.repo, "tracked-to-index", []string{"tracked.txt"})
	if err != nil {
		t.Fatal(err)
	}
	discard, err := fixture.service.Discard(context.Background(), fixture.repo, DiscardRequest{
		Mode: "tracked-to-index", Paths: []string{"tracked.txt"}, Confirmed: true, ExpectedStateToken: token,
	})
	if err != nil {
		t.Fatal(err)
	}
	waitSucceeded(t, fixture.manager, discard.ID)
	assertFixtureFile(t, fixture.repo.WorktreePath, "tracked.txt", "index version\n")

	token, err = fixture.service.DiscardStateToken(context.Background(), fixture.repo, "tracked-to-head", []string{"tracked.txt"})
	if err != nil {
		t.Fatal(err)
	}
	discard, err = fixture.service.Discard(context.Background(), fixture.repo, DiscardRequest{
		Mode: "tracked-to-head", Paths: []string{"tracked.txt"}, Confirmed: true, ExpectedStateToken: token,
	})
	if err != nil {
		t.Fatal(err)
	}
	waitSucceeded(t, fixture.manager, discard.ID)
	assertFixtureFile(t, fixture.repo.WorktreePath, "tracked.txt", "all tracked\n")

	token, err = fixture.service.DiscardStateToken(context.Background(), fixture.repo, "delete-untracked", []string{"untracked.txt"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.service.Discard(context.Background(), fixture.repo, DiscardRequest{Mode: "delete-untracked", Paths: []string{"untracked.txt"}, ExpectedStateToken: token}); err == nil {
		t.Fatal("unconfirmed untracked deletion was accepted")
	}
	if _, err := fixture.service.Discard(context.Background(), fixture.repo, DiscardRequest{Mode: "delete-untracked", Paths: []string{"untracked.txt"}, Confirmed: true, ExpectedStateToken: "stale"}); err == nil {
		t.Fatal("stale untracked deletion was accepted")
	}
	discard, err = fixture.service.Discard(context.Background(), fixture.repo, DiscardRequest{
		Mode: "delete-untracked", Paths: []string{"untracked.txt"}, Confirmed: true, ExpectedStateToken: token,
	})
	if err != nil {
		t.Fatal(err)
	}
	waitSucceeded(t, fixture.manager, discard.ID)
	if _, err := os.Stat(filepath.Join(fixture.repo.WorktreePath, "untracked.txt")); !os.IsNotExist(err) {
		t.Fatalf("untracked file was not deleted: %v", err)
	}

	if _, err := fixture.service.Stage(fixture.repo, ChangeSelection{Scope: "files", Paths: []string{"../escape"}}); err == nil {
		t.Fatal("escaping stage path was accepted")
	}
}

func TestBranchCreateCheckoutValidation(t *testing.T) {
	fixture := newServiceFixture(t)
	if _, err := fixture.service.CreateBranch(context.Background(), fixture.repo, CreateBranchRequest{Name: "bad name", Source: "main"}); err == nil {
		t.Fatal("invalid branch name was accepted")
	}
	if _, err := fixture.service.CreateBranch(context.Background(), fixture.repo, CreateBranchRequest{Name: "feature", Source: "unknown"}); err == nil {
		t.Fatal("unknown branch source was accepted")
	}
	created, err := fixture.service.CreateBranch(context.Background(), fixture.repo, CreateBranchRequest{Name: "feature", Source: "main"})
	if err != nil {
		t.Fatal(err)
	}
	waitSucceeded(t, fixture.manager, created.ID)
	if got := strings.TrimSpace(fixture.git("branch", "--show-current")); got != "main" {
		t.Fatalf("branch creation unexpectedly checked out %q", got)
	}
	checkedOut, err := fixture.service.Checkout(context.Background(), fixture.repo, "feature")
	if err != nil {
		t.Fatal(err)
	}
	waitSucceeded(t, fixture.manager, checkedOut.ID)
	if got := strings.TrimSpace(fixture.git("branch", "--show-current")); got != "feature" {
		t.Fatalf("branch checkout failed: %q", got)
	}
	if _, err := fixture.service.Checkout(context.Background(), fixture.repo, "missing"); err == nil {
		t.Fatal("unknown local branch was accepted")
	}
}

func TestUnstageOnUnbornBranch(t *testing.T) {
	git := requireFixtureGit(t)
	dir := t.TempDir()
	runFixtureGit(t, git, dir, "init", "-b", "main")
	configureFixtureRepo(t, git, dir)
	writeFixtureFile(t, dir, "new.txt", "new\n")
	runFixtureGit(t, git, dir, "add", "--", "new.txt")
	fixture := serviceFixtureForPath(t, git, dir)
	record, err := fixture.service.Unstage(fixture.repo, ChangeSelection{Scope: "all"})
	if err != nil {
		t.Fatal(err)
	}
	waitSucceeded(t, fixture.manager, record.ID)
	status := fixture.git("status", "--porcelain")
	if !strings.Contains(status, "?? new.txt") {
		t.Fatalf("unborn unstage did not return file to untracked state: %q", status)
	}
}

func TestAmendPublishedCommitRequiresAcknowledgement(t *testing.T) {
	fixture := newServiceFixture(t)
	fixture.git("branch", "upstream")
	fixture.git("branch", "--set-upstream-to=upstream", "main")
	blocked, err := fixture.service.Commit(context.Background(), fixture.repo, CommitRequest{Mode: "amend", Summary: "blocked"})
	if err != nil {
		t.Fatal(err)
	}
	failed := waitFailed(t, fixture.manager, blocked.ID)
	if failed.FailureCategory != "stale_state" || !strings.Contains(failed.Stderr, "published") {
		t.Fatalf("published amend failure = %+v", failed)
	}
	record, err := fixture.service.Commit(context.Background(), fixture.repo, CommitRequest{Mode: "amend", Summary: "acknowledged", AcknowledgePublishedAmend: true})
	if err != nil {
		t.Fatal(err)
	}
	waitSucceeded(t, fixture.manager, record.ID)
}

func TestAmendRechecksPublicationAfterQueueing(t *testing.T) {
	fixture := newServiceFixture(t)
	fixture.git("branch", "upstream")
	fixture.git("branch", "--set-upstream-to=upstream", "main")
	writeFixtureFile(t, fixture.repo.WorktreePath, "tracked.txt", "new commit\n")
	fixture.git("add", "--", "tracked.txt")
	fixture.git("commit", "-m", "unpublished")

	started := make(chan struct{})
	release := make(chan struct{})
	blocker, err := fixture.manager.Enqueue(operations.Request{
		RepositoryID: fixture.repo.ID, CommonGitDir: fixture.repo.CommonGitDir, Kind: "test_blocker",
		Run: func(context.Context) (operations.Result, error) {
			close(started)
			<-release
			return operations.Result{ExitCode: 0}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	<-started
	amend, err := fixture.service.Commit(context.Background(), fixture.repo, CommitRequest{Mode: "amend", Summary: "must not run"})
	if err != nil {
		t.Fatal(err)
	}
	fixture.git("branch", "-f", "upstream", "HEAD")
	close(release)
	waitSucceeded(t, fixture.manager, blocker.ID)
	failed := waitFailed(t, fixture.manager, amend.ID)
	if failed.FailureCategory != "stale_state" || !strings.Contains(failed.Stderr, "published") {
		t.Fatalf("queued amend failure = %+v", failed)
	}
	if got := strings.TrimSpace(fixture.git("log", "-1", "--format=%s")); got != "unpublished" {
		t.Fatalf("queued amend changed published commit to %q", got)
	}
}

func TestCommitHookAndIndexLockFailuresAreVisible(t *testing.T) {
	t.Run("hook", func(t *testing.T) {
		fixture := newServiceFixture(t)
		writeFixtureFile(t, fixture.repo.WorktreePath, "tracked.txt", "hook test\n")
		fixture.git("add", "--", "tracked.txt")
		hook := filepath.Join(fixture.repo.GitDir, "hooks", "pre-commit")
		if err := os.WriteFile(hook, []byte("#!/bin/sh\necho hook rejected >&2\nexit 1\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		record, err := fixture.service.Commit(context.Background(), fixture.repo, CommitRequest{Mode: "staged", Summary: "rejected"})
		if err != nil {
			t.Fatal(err)
		}
		failed := waitFailed(t, fixture.manager, record.ID)
		if !strings.Contains(failed.Stderr, "hook rejected") || failed.ExitCode == nil || *failed.ExitCode == 0 {
			t.Fatalf("hook failure was not retained: %+v", failed)
		}
	})
	t.Run("index lock", func(t *testing.T) {
		fixture := newServiceFixture(t)
		writeFixtureFile(t, fixture.repo.WorktreePath, "tracked.txt", "locked\n")
		if err := os.WriteFile(filepath.Join(fixture.repo.GitDir, "index.lock"), []byte("locked"), 0o600); err != nil {
			t.Fatal(err)
		}
		record, err := fixture.service.Stage(fixture.repo, ChangeSelection{Scope: "files", Paths: []string{"tracked.txt"}})
		if err != nil {
			t.Fatal(err)
		}
		failed := waitFailed(t, fixture.manager, record.ID)
		if failed.FailureCategory != "locked" || !strings.Contains(failed.Stderr, "index.lock") {
			t.Fatalf("index lock failure was not normalized: %+v", failed)
		}
	})
}

func TestDiscardRechecksStateAfterQueueing(t *testing.T) {
	fixture := newServiceFixture(t)
	writeFixtureFile(t, fixture.repo.WorktreePath, "tracked.txt", "previewed\n")
	token, err := fixture.service.DiscardStateToken(context.Background(), fixture.repo, "tracked-to-head", []string{"tracked.txt"})
	if err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	release := make(chan struct{})
	blocker, err := fixture.manager.Enqueue(operations.Request{
		RepositoryID: fixture.repo.ID, CommonGitDir: fixture.repo.CommonGitDir, Kind: "test_blocker",
		Run: func(context.Context) (operations.Result, error) {
			close(started)
			<-release
			return operations.Result{ExitCode: 0}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("blocking operation did not start")
	}
	discard, err := fixture.service.Discard(context.Background(), fixture.repo, DiscardRequest{
		Mode: "tracked-to-head", Paths: []string{"tracked.txt"}, Confirmed: true, ExpectedStateToken: token,
	})
	if err != nil {
		t.Fatal(err)
	}
	writeFixtureFile(t, fixture.repo.WorktreePath, "tracked.txt", "newer external edit\n")
	close(release)
	waitSucceeded(t, fixture.manager, blocker.ID)
	failed := waitFailed(t, fixture.manager, discard.ID)
	if failed.FailureCategory != "stale_state" {
		t.Fatalf("unexpected stale discard failure: %+v", failed)
	}
	assertFixtureFile(t, fixture.repo.WorktreePath, "tracked.txt", "newer external edit\n")
}

func TestFetchPullPushPublishAndSyncWithLocalBareRemote(t *testing.T) {
	git := requireFixtureGit(t)
	root := t.TempDir()
	bare := filepath.Join(root, "remote.git")
	runFixtureGit(t, git, root, "init", "--bare", bare)
	seed := filepath.Join(root, "seed")
	runFixtureGit(t, git, root, "clone", bare, seed)
	configureFixtureRepo(t, git, seed)
	writeFixtureFile(t, seed, "tracked.txt", "base\n")
	runFixtureGit(t, git, seed, "add", "--", "tracked.txt")
	runFixtureGit(t, git, seed, "commit", "-m", "initial")
	runFixtureGit(t, git, seed, "branch", "-M", "main")
	runFixtureGit(t, git, seed, "push", "-u", "origin", "main")
	runFixtureGit(t, git, bare, "symbolic-ref", "HEAD", "refs/heads/main")

	local := filepath.Join(root, "local")
	other := filepath.Join(root, "other")
	runFixtureGit(t, git, root, "clone", bare, local)
	runFixtureGit(t, git, root, "clone", bare, other)
	configureFixtureRepo(t, git, local)
	configureFixtureRepo(t, git, other)
	fixture := serviceFixtureForPath(t, git, local)

	writeFixtureFile(t, local, "local.txt", "local\n")
	fixture.git("add", "--", "local.txt")
	fixture.git("commit", "-m", "local push")
	push, err := fixture.service.Push(fixture.repo)
	if err != nil {
		t.Fatal(err)
	}
	waitSucceeded(t, fixture.manager, push.ID)

	runFixtureGit(t, git, other, "pull", "--ff-only")
	writeFixtureFile(t, other, "remote.txt", "remote\n")
	runFixtureGit(t, git, other, "add", "--", "remote.txt")
	runFixtureGit(t, git, other, "commit", "-m", "remote update")
	runFixtureGit(t, git, other, "push")
	fetch, err := fixture.service.Fetch(context.Background(), fixture.repo, "origin")
	if err != nil {
		t.Fatal(err)
	}
	waitSucceeded(t, fixture.manager, fetch.ID)
	pull, err := fixture.service.Pull(fixture.repo, PullRequest{Mode: "configured"})
	if err != nil {
		t.Fatal(err)
	}
	waitSucceeded(t, fixture.manager, pull.ID)
	assertFixtureFile(t, local, "remote.txt", "remote\n")

	branch, err := fixture.service.CreateBranch(context.Background(), fixture.repo, CreateBranchRequest{Name: "published", Source: "main", Checkout: true})
	if err != nil {
		t.Fatal(err)
	}
	waitSucceeded(t, fixture.manager, branch.ID)
	publish, err := fixture.service.Publish(context.Background(), fixture.repo, PublishRequest{Remote: "origin"})
	if err != nil {
		t.Fatal(err)
	}
	waitSucceeded(t, fixture.manager, publish.ID)
	if got := strings.TrimSpace(runFixtureGit(t, git, bare, "show-ref", "--hash", "refs/heads/published")); got == "" {
		t.Fatal("published branch is missing from remote")
	}

	checkout, err := fixture.service.Checkout(context.Background(), fixture.repo, "main")
	if err != nil {
		t.Fatal(err)
	}
	waitSucceeded(t, fixture.manager, checkout.ID)
	runFixtureGit(t, git, other, "pull", "--ff-only")
	writeFixtureFile(t, other, "remote-sync.txt", "remote sync\n")
	runFixtureGit(t, git, other, "add", "--", "remote-sync.txt")
	runFixtureGit(t, git, other, "commit", "-m", "remote sync")
	runFixtureGit(t, git, other, "push")
	writeFixtureFile(t, local, "local-sync.txt", "local sync\n")
	fixture.git("add", "--", "local-sync.txt")
	fixture.git("commit", "-m", "local sync")
	syncRecords, err := fixture.service.Sync(fixture.repo, PullRequest{Mode: "rebase"})
	if err != nil {
		t.Fatal(err)
	}
	waitSucceeded(t, fixture.manager, syncRecords.Pull.ID)
	waitSucceeded(t, fixture.manager, syncRecords.Push.ID)
	if syncRecords.Pull.Kind == syncRecords.Push.Kind {
		t.Fatal("sync phases were not represented independently")
	}
	localHead := strings.TrimSpace(fixture.git("rev-parse", "HEAD"))
	remoteHead := strings.TrimSpace(runFixtureGit(t, git, bare, "rev-parse", "refs/heads/main"))
	if localHead != remoteHead {
		t.Fatalf("sync did not push rebased HEAD: local=%s remote=%s", localHead, remoteHead)
	}

	writeFixtureFile(t, local, "local-rejected.txt", "local rejected\n")
	fixture.git("add", "--", "local-rejected.txt")
	fixture.git("commit", "-m", "local rejected")
	runFixtureGit(t, git, other, "pull", "--ff-only")
	writeFixtureFile(t, other, "remote-wins.txt", "remote wins\n")
	runFixtureGit(t, git, other, "add", "--", "remote-wins.txt")
	runFixtureGit(t, git, other, "commit", "-m", "remote wins")
	runFixtureGit(t, git, other, "push")
	rejected, err := fixture.service.Push(fixture.repo)
	if err != nil {
		t.Fatal(err)
	}
	failed := waitFailed(t, fixture.manager, rejected.ID)
	if failed.FailureCategory != "non_fast_forward" {
		t.Fatalf("rejected push was not normalized: %+v", failed)
	}

	if _, err := fixture.service.Fetch(context.Background(), fixture.repo, "--upload-pack=evil"); err == nil {
		t.Fatal("option-shaped remote was accepted")
	}
}

func TestInterruptedMergeContinueAndAbort(t *testing.T) {
	fixture := newServiceFixture(t)
	createMergeConflict(t, fixture)
	if _, err := fixture.service.ContinueOperation(context.Background(), fixture.repo); err == nil {
		t.Fatal("continue was accepted with unresolved conflicts")
	}
	token, err := fixture.service.OperationStateToken(context.Background(), fixture.repo)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.service.AbortOperation(context.Background(), fixture.repo, false, token); err == nil {
		t.Fatal("unconfirmed abort was accepted")
	}
	abort, err := fixture.service.AbortOperation(context.Background(), fixture.repo, true, token)
	if err != nil {
		t.Fatal(err)
	}
	waitSucceeded(t, fixture.manager, abort.ID)
	if _, err := os.Stat(filepath.Join(fixture.repo.GitDir, "MERGE_HEAD")); !os.IsNotExist(err) {
		t.Fatalf("merge was not aborted: %v", err)
	}

	createMergeConflict(t, fixture)
	writeFixtureFile(t, fixture.repo.WorktreePath, "tracked.txt", "resolved\n")
	fixture.git("add", "--", "tracked.txt")
	continued, err := fixture.service.ContinueOperation(context.Background(), fixture.repo)
	if err != nil {
		t.Fatal(err)
	}
	waitSucceeded(t, fixture.manager, continued.ID)
	if got := strings.TrimSpace(fixture.git("log", "-1", "--format=%P")); len(strings.Fields(got)) != 2 {
		t.Fatalf("continue did not create a merge commit: %q", got)
	}
}

func TestSyncSkipsPushWhenPullFails(t *testing.T) {
	fixture := newServiceFixture(t)
	records, err := fixture.service.Sync(fixture.repo, PullRequest{Mode: "configured"})
	if err != nil {
		t.Fatal(err)
	}
	waitFailed(t, fixture.manager, records.Pull.ID)
	push := waitFailed(t, fixture.manager, records.Push.ID)
	if push.FailureCategory != "dependency_failed" || !strings.Contains(push.Stderr, "pull phase failed") {
		t.Fatalf("sync push was not safely skipped: %+v", push)
	}
}

func TestPublishRejectsBranchChangedWhileQueued(t *testing.T) {
	git := requireFixtureGit(t)
	root := t.TempDir()
	bare := filepath.Join(root, "remote.git")
	runFixtureGit(t, git, root, "init", "--bare", bare)
	local := filepath.Join(root, "local")
	runFixtureGit(t, git, root, "clone", bare, local)
	configureFixtureRepo(t, git, local)
	writeFixtureFile(t, local, "tracked.txt", "base\n")
	runFixtureGit(t, git, local, "add", "--", "tracked.txt")
	runFixtureGit(t, git, local, "commit", "-m", "initial")
	runFixtureGit(t, git, local, "branch", "-M", "main")
	fixture := serviceFixtureForPath(t, git, local)
	fixture.git("branch", "feature")

	started := make(chan struct{})
	release := make(chan struct{})
	blocker, err := fixture.manager.Enqueue(operations.Request{
		RepositoryID: fixture.repo.ID, CommonGitDir: fixture.repo.CommonGitDir, Kind: "test_blocker",
		Run: func(context.Context) (operations.Result, error) {
			close(started)
			<-release
			return operations.Result{ExitCode: 0}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	<-started
	checkout, err := fixture.service.Checkout(context.Background(), fixture.repo, "feature")
	if err != nil {
		t.Fatal(err)
	}
	publish, err := fixture.service.Publish(context.Background(), fixture.repo, PublishRequest{
		Remote: "origin", UpstreamBranch: "main",
	})
	if err != nil {
		t.Fatal(err)
	}
	close(release)
	waitSucceeded(t, fixture.manager, blocker.ID)
	waitSucceeded(t, fixture.manager, checkout.ID)
	failed := waitFailed(t, fixture.manager, publish.ID)
	if failed.FailureCategory != "stale_state" || !strings.Contains(failed.Stderr, "branch changed") {
		t.Fatalf("queued publish failure = %+v", failed)
	}
	if output, err := exec.Command(git, "--git-dir", bare, "show-ref", "--verify", "refs/heads/main").CombinedOutput(); err == nil {
		t.Fatalf("stale publish unexpectedly created remote main: %s", output)
	}
}

func TestSyncQueueAdmissionIsAtomic(t *testing.T) {
	fixture := newServiceFixture(t)
	started := make(chan struct{})
	release := make(chan struct{})
	defer close(release)
	if _, err := fixture.manager.Enqueue(operations.Request{
		RepositoryID: fixture.repo.ID, CommonGitDir: fixture.repo.CommonGitDir, Kind: "test_blocker",
		Run: func(context.Context) (operations.Result, error) {
			close(started)
			<-release
			return operations.Result{ExitCode: 0}, nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	<-started
	for i := 0; i < 127; i++ {
		if _, err := fixture.manager.Enqueue(operations.Request{
			RepositoryID: fixture.repo.ID, CommonGitDir: fixture.repo.CommonGitDir,
			Kind: "pending", Run: func(context.Context) (operations.Result, error) {
				return operations.Result{ExitCode: 0}, nil
			},
		}); err != nil {
			t.Fatal(err)
		}
	}
	if records, err := fixture.service.Sync(fixture.repo, PullRequest{Mode: "configured"}); !errors.Is(err, operations.ErrQueueFull) {
		t.Fatalf("Sync records=%+v error=%v, want ErrQueueFull", records, err)
	}
	for _, record := range fixture.manager.List() {
		if record.Kind == "sync_pull" || record.Kind == "sync_push" {
			t.Fatalf("partially admitted sync record: %+v", record)
		}
	}
}

func TestOperationCommandsAreAllowlisted(t *testing.T) {
	for _, test := range []struct {
		kind repository.OperationType
		verb string
	}{
		{repository.OperationMerge, "merge"},
		{repository.OperationRebase, "rebase"},
		{repository.OperationCherryPick, "cherry-pick"},
		{repository.OperationRevert, "revert"},
	} {
		args, err := operationCommand(test.kind, "--abort")
		if err != nil || len(args) != 2 || args[0] != test.verb || args[1] != "--abort" {
			t.Fatalf("unexpected command for %s: %v err=%v", test.kind, args, err)
		}
	}
}

type serviceFixture struct {
	t       *testing.T
	service Service
	repo    repository.Repository
	manager *operations.Manager
	gitPath string
}

func newServiceFixture(t *testing.T) *serviceFixture {
	t.Helper()
	git := requireFixtureGit(t)
	dir := t.TempDir()
	runFixtureGit(t, git, dir, "init", "-b", "main")
	configureFixtureRepo(t, git, dir)
	writeFixtureFile(t, dir, "tracked.txt", "base\n")
	runFixtureGit(t, git, dir, "add", "--", "tracked.txt")
	runFixtureGit(t, git, dir, "commit", "-m", "initial")
	return serviceFixtureForPath(t, git, dir)
}

func serviceFixtureForPath(t *testing.T, git, dir string) *serviceFixture {
	t.Helper()
	runner, err := gitexec.NewRunner(git, 5*time.Second, 4<<20, 4<<20)
	if err != nil {
		t.Fatal(err)
	}
	inspector := repository.IdentityInspector{Runner: runner}
	repo, err := inspector.Inspect(context.Background(), dir, "root")
	if err != nil {
		t.Fatal(err)
	}
	manager := operations.NewManager()
	t.Cleanup(manager.Close)
	return &serviceFixture{
		t:       t,
		service: Service{Runner: runner, Reader: gitstate.Reader{Runner: runner}, Detector: gitstate.OperationDetector{}, Operations: manager, MaximumDiffBytes: 4 << 20},
		repo:    repo, manager: manager, gitPath: git,
	}
}

func (f *serviceFixture) git(args ...string) string {
	return runFixtureGit(f.t, f.gitPath, f.repo.WorktreePath, args...)
}

type testingTB interface {
	Helper()
	Fatalf(string, ...any)
}

func requireFixtureGit(t *testing.T) string {
	t.Helper()
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("installed Git is required")
	}
	return git
}

func configureFixtureRepo(t *testing.T, git, dir string) {
	t.Helper()
	runFixtureGit(t, git, dir, "config", "user.name", "GitViewer Tests")
	runFixtureGit(t, git, dir, "config", "user.email", "gitviewer@example.test")
	runFixtureGit(t, git, dir, "config", "commit.gpgSign", "false")
}

func runFixtureGit(t testingTB, git, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command(git, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_EDITOR=true", "GIT_SEQUENCE_EDITOR=true", "LC_ALL=C")
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, output)
	}
	return string(output)
}

func writeFixtureFile(t *testing.T, root, path, content string) {
	t.Helper()
	full := filepath.Join(root, path)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func assertFixtureFile(t *testing.T, root, path, want string) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(root, path))
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != want {
		t.Fatalf("%s=%q, want %q", path, raw, want)
	}
}

func waitSucceeded(t *testing.T, manager *operations.Manager, id string) operations.Record {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		record, ok := manager.Get(id)
		if !ok {
			t.Fatalf("operation %s disappeared", id)
		}
		switch record.State {
		case operations.StateSucceeded:
			return record
		case operations.StateFailed, operations.StateCancelled:
			t.Fatalf("operation %s ended as %s: %s %s", id, record.State, record.Stdout, record.Stderr)
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("operation %s did not complete", id)
	return operations.Record{}
}

func waitFailed(t *testing.T, manager *operations.Manager, id string) operations.Record {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		record, ok := manager.Get(id)
		if !ok {
			t.Fatalf("operation %s disappeared", id)
		}
		switch record.State {
		case operations.StateFailed:
			return record
		case operations.StateSucceeded, operations.StateCancelled:
			t.Fatalf("operation %s ended as %s, wanted failure", id, record.State)
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("operation %s did not complete", id)
	return operations.Record{}
}

func createMergeConflict(t *testing.T, fixture *serviceFixture) {
	t.Helper()
	suffix := time.Now().UTC().Format("150405.000000000")
	current := strings.TrimSpace(runFixtureGit(t, fixture.gitPath, fixture.repo.WorktreePath, "branch", "--show-current"))
	if current != "main" {
		runFixtureGit(t, fixture.gitPath, fixture.repo.WorktreePath, "switch", "main")
	}
	if strings.Contains(runFixtureGit(t, fixture.gitPath, fixture.repo.WorktreePath, "branch", "--list", "other"), "other") {
		runFixtureGit(t, fixture.gitPath, fixture.repo.WorktreePath, "branch", "-D", "other")
	}
	runFixtureGit(t, fixture.gitPath, fixture.repo.WorktreePath, "switch", "-c", "other")
	writeFixtureFile(t, fixture.repo.WorktreePath, "tracked.txt", "other "+suffix+"\n")
	runFixtureGit(t, fixture.gitPath, fixture.repo.WorktreePath, "commit", "-am", "other")
	runFixtureGit(t, fixture.gitPath, fixture.repo.WorktreePath, "switch", "main")
	writeFixtureFile(t, fixture.repo.WorktreePath, "tracked.txt", "main "+suffix+"\n")
	runFixtureGit(t, fixture.gitPath, fixture.repo.WorktreePath, "commit", "-am", "main")
	cmd := exec.Command(fixture.gitPath, "merge", "other")
	cmd.Dir = fixture.repo.WorktreePath
	cmd.Env = append(os.Environ(), "GIT_EDITOR=true", "LC_ALL=C")
	if output, err := cmd.CombinedOutput(); err == nil {
		t.Fatalf("merge unexpectedly succeeded: %s", output)
	}
}

func TestOperationResultPropagatesOutputTruncation(t *testing.T) {
	cases := []struct {
		name   string
		result gitexec.Result
		want   bool
	}{
		{name: "untruncated", result: gitexec.Result{}, want: false},
		{name: "stdout truncated", result: gitexec.Result{StdoutTruncated: true}, want: true},
		{name: "stderr truncated", result: gitexec.Result{StderrTruncated: true}, want: true},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := operationResult(testCase.result, nil).OutputTruncated; got != testCase.want {
				t.Fatalf("OutputTruncated = %v, want %v", got, testCase.want)
			}
		})
	}
}
