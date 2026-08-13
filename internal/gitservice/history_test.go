package gitservice

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/carlos-sarmiento/git-view/internal/gitexec"
)

func TestHistoryCommitDetailAndDiffWithRealGit(t *testing.T) {
	fixture := newServiceFixture(t)
	writeFixtureFile(t, fixture.repo.WorktreePath, "tracked.txt", "first change\n")
	fixture.git("commit", "-am", "first change")
	fixture.git("mv", "--", "tracked.txt", "renamed file.txt")
	if err := os.WriteFile(filepath.Join(fixture.repo.WorktreePath, "binary.dat"), []byte{0, 1, 2, 3}, 0o644); err != nil {
		t.Fatal(err)
	}
	fixture.git("add", "--", "binary.dat")
	fixture.git("commit", "-m", "rename and binary", "-m", "detail body")
	latest := strings.TrimSpace(fixture.git("rev-parse", "HEAD"))

	page, err := fixture.service.History(context.Background(), fixture.repo, HistoryOptions{PageSize: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.Items[0].SHA != latest || page.NextCursor == "" || page.NextCursor == "1" {
		t.Fatalf("unexpected first history page: %+v", page)
	}
	second, err := fixture.service.History(context.Background(), fixture.repo, HistoryOptions{PageSize: 1, Cursor: page.NextCursor, Branch: "main"})
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Items) != 1 || second.Items[0].SHA == latest {
		t.Fatalf("cursor did not advance history: %+v", second)
	}

	detail, err := fixture.service.CommitDetail(context.Background(), fixture.repo, latest)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Message != "rename and binary" || strings.TrimSpace(detail.Body) != "detail body" || detail.AuthorInfo.Email != "gitviewer@example.test" || detail.Committer.Email != "gitviewer@example.test" {
		t.Fatalf("unexpected commit detail: %+v", detail)
	}
	files := make(map[string]CommitFileChange)
	for _, file := range detail.Files {
		files[file.Path] = file
	}
	rename := files["renamed file.txt"]
	if rename.Status != "renamed" || rename.OriginalPath != "tracked.txt" {
		t.Fatalf("rename was not parsed: %+v (all=%+v)", rename, detail.Files)
	}
	binary := files["binary.dat"]
	if !binary.Binary || binary.Status != "added" {
		t.Fatalf("binary file was not parsed: %+v", binary)
	}

	diff, err := fixture.service.CommitDiff(context.Background(), fixture.repo, latest, "renamed file.txt")
	if err != nil {
		t.Fatal(err)
	}
	if diff.Baseline != "commit" || len(diff.Hunks) == 0 {
		t.Fatalf("unexpected commit diff: %+v", diff)
	}
	binaryDiff, err := fixture.service.CommitDiff(context.Background(), fixture.repo, latest, "binary.dat")
	if err != nil {
		t.Fatal(err)
	}
	if !binaryDiff.Binary {
		t.Fatalf("binary commit diff was rendered as text: %+v", binaryDiff)
	}
	if _, err := fixture.service.CommitDetail(context.Background(), fixture.repo, latest[:12]); err == nil {
		t.Fatal("abbreviated commit ID was accepted")
	}
	if _, err := fixture.service.CommitDiff(context.Background(), fixture.repo, latest, "../escape"); err == nil {
		t.Fatal("escaping commit path was accepted")
	}
}

func TestCommitFileDiffShowsEntireFile(t *testing.T) {
	fixture := newServiceFixture(t)
	const original = "first unchanged\nsecond unchanged\nthird unchanged\nfourth unchanged\nold value\nsixth unchanged\nseventh unchanged\neighth unchanged\nninth unchanged\n"
	const modified = "first unchanged\nsecond unchanged\nthird unchanged\nfourth unchanged\nnew value\nsixth unchanged\nseventh unchanged\neighth unchanged\nninth unchanged\n"
	writeFixtureFile(t, fixture.repo.WorktreePath, "tracked.txt", original)
	fixture.git("commit", "-am", "expand tracked fixture")
	writeFixtureFile(t, fixture.repo.WorktreePath, "tracked.txt", modified)
	fixture.git("commit", "-am", "modify middle line")
	sha := strings.TrimSpace(fixture.git("rev-parse", "HEAD"))

	diff, err := fixture.service.CommitDiff(context.Background(), fixture.repo, sha, "tracked.txt")
	if err != nil {
		t.Fatal(err)
	}
	if len(diff.Hunks) != 1 {
		t.Fatalf("commit file hunks = %d, want 1: %#v", len(diff.Hunks), diff)
	}
	lines := diff.Hunks[0].Lines
	if len(lines) != 10 {
		t.Fatalf("commit file lines = %d, want 10: %#v", len(lines), lines)
	}
	if lines[0].Content != "first unchanged" || lines[len(lines)-1].Content != "ninth unchanged" {
		t.Fatalf("full commit file context missing: %#v", lines)
	}
}

func TestHistoryMergeLanesContinueAcrossPageBoundaryDeterministically(t *testing.T) {
	fixture := newServiceFixture(t)
	base := strings.TrimSpace(fixture.git("rev-parse", "HEAD"))
	fixture.git("switch", "-c", "feature", base)
	writeFixtureFile(t, fixture.repo.WorktreePath, "feature.txt", "feature one\n")
	fixture.git("add", "--", "feature.txt")
	fixture.git("commit", "-m", "feature one")
	writeFixtureFile(t, fixture.repo.WorktreePath, "feature.txt", "feature two\n")
	fixture.git("commit", "-am", "feature two")
	featureTip := strings.TrimSpace(fixture.git("rev-parse", "HEAD"))
	fixture.git("switch", "main")
	writeFixtureFile(t, fixture.repo.WorktreePath, "main.txt", "main one\n")
	fixture.git("add", "--", "main.txt")
	fixture.git("commit", "-m", "main one")
	mainTip := strings.TrimSpace(fixture.git("rev-parse", "HEAD"))
	fixture.git("merge", "--no-ff", "feature", "-m", "merge feature")
	mergeTip := strings.TrimSpace(fixture.git("rev-parse", "HEAD"))
	writeFixtureFile(t, fixture.repo.WorktreePath, "after.txt", "after\n")
	fixture.git("add", "--", "after.txt")
	fixture.git("commit", "-m", "after merge")

	first, err := fixture.service.History(context.Background(), fixture.repo, HistoryOptions{PageSize: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Items) != 2 || first.Items[1].SHA != mergeTip || first.Items[1].Lane != 0 || first.NextCursor == "" {
		t.Fatalf("merge was not placed at the expected page frontier: %+v", first)
	}
	second, err := fixture.service.History(context.Background(), fixture.repo, HistoryOptions{PageSize: 2, Branch: "main", Cursor: first.NextCursor})
	if err != nil {
		t.Fatal(err)
	}
	writeFixtureFile(t, fixture.repo.WorktreePath, "concurrent.txt", "new tip after cursor\n")
	fixture.git("add", "--", "concurrent.txt")
	fixture.git("commit", "-m", "concurrent new tip")
	repeated, err := fixture.service.History(context.Background(), fixture.repo, HistoryOptions{PageSize: 2, Branch: "main", Cursor: first.NextCursor})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(second, repeated) {
		t.Fatalf("repeated pagination was not deterministic:\nfirst:  %+v\nsecond: %+v", second, repeated)
	}
	lanes := make(map[string]int)
	for _, commit := range second.Items {
		lanes[commit.SHA] = commit.Lane
	}
	if lanes[mainTip] != 0 || lanes[featureTip] != 1 {
		t.Fatalf("merge parents did not continue in separate lanes: %+v", second.Items)
	}
}

func TestHistoryClassifiesIncomingAndOutgoingCommits(t *testing.T) {
	git := requireFixtureGit(t)
	root := t.TempDir()
	remote := filepath.Join(root, "remote.git")
	local := filepath.Join(root, "local")
	other := filepath.Join(root, "other")
	runFixtureGit(t, git, root, "init", "--bare", remote)
	runFixtureGit(t, git, root, "clone", remote, local)
	configureFixtureRepo(t, git, local)
	runFixtureGit(t, git, local, "switch", "-c", "main")
	writeFixtureFile(t, local, "base.txt", "base\n")
	runFixtureGit(t, git, local, "add", "--", "base.txt")
	runFixtureGit(t, git, local, "commit", "-m", "base")
	runFixtureGit(t, git, local, "push", "-u", "origin", "main")
	runFixtureGit(t, git, root, "clone", "--branch", "main", remote, other)
	configureFixtureRepo(t, git, other)
	writeFixtureFile(t, local, "local.txt", "outgoing\n")
	runFixtureGit(t, git, local, "add", "--", "local.txt")
	runFixtureGit(t, git, local, "commit", "-m", "outgoing")
	outgoing := strings.TrimSpace(runFixtureGit(t, git, local, "rev-parse", "HEAD"))
	writeFixtureFile(t, other, "remote.txt", "incoming\n")
	runFixtureGit(t, git, other, "add", "--", "remote.txt")
	runFixtureGit(t, git, other, "commit", "-m", "incoming")
	incoming := strings.TrimSpace(runFixtureGit(t, git, other, "rev-parse", "HEAD"))
	runFixtureGit(t, git, other, "push", "origin", "main")
	runFixtureGit(t, git, local, "fetch", "origin")
	fixture := serviceFixtureForPath(t, git, local)

	page, err := fixture.service.History(context.Background(), fixture.repo, HistoryOptions{PageSize: 10})
	if err != nil {
		t.Fatal(err)
	}
	states := make(map[string]string)
	for _, commit := range page.Items {
		states[commit.SHA] = commit.State
	}
	if states[outgoing] != "outgoing" || states[incoming] != "incoming" {
		t.Fatalf("unexpected current/upstream classifications: %+v", states)
	}
}

func TestClassifyHistoryReusesCacheAcrossPages(t *testing.T) {
	git := requireFixtureGit(t)
	root := t.TempDir()
	remote := filepath.Join(root, "remote.git")
	local := filepath.Join(root, "local")
	other := filepath.Join(root, "other")
	runFixtureGit(t, git, root, "init", "--bare", remote)
	runFixtureGit(t, git, root, "clone", remote, local)
	configureFixtureRepo(t, git, local)
	runFixtureGit(t, git, local, "switch", "-c", "main")
	writeFixtureFile(t, local, "base.txt", "base\n")
	runFixtureGit(t, git, local, "add", "--", "base.txt")
	runFixtureGit(t, git, local, "commit", "-m", "base")
	runFixtureGit(t, git, local, "push", "-u", "origin", "main")
	runFixtureGit(t, git, root, "clone", "--branch", "main", remote, other)
	configureFixtureRepo(t, git, other)
	writeFixtureFile(t, local, "local.txt", "outgoing\n")
	runFixtureGit(t, git, local, "add", "--", "local.txt")
	runFixtureGit(t, git, local, "commit", "-m", "outgoing")
	outgoing := strings.TrimSpace(runFixtureGit(t, git, local, "rev-parse", "HEAD"))
	writeFixtureFile(t, other, "remote.txt", "incoming\n")
	runFixtureGit(t, git, other, "add", "--", "remote.txt")
	runFixtureGit(t, git, other, "commit", "-m", "incoming")
	incoming := strings.TrimSpace(runFixtureGit(t, git, other, "rev-parse", "HEAD"))
	runFixtureGit(t, git, other, "push", "origin", "main")
	runFixtureGit(t, git, local, "fetch", "origin")

	fixture := serviceFixtureForPath(t, git, local)
	fixture.service.Classification = NewClassificationCache(8)
	current := strings.TrimSpace(runFixtureGit(t, git, local, "rev-parse", "HEAD"))
	upstream := strings.TrimSpace(runFixtureGit(t, git, local, "rev-parse", "origin/main"))

	// First pass runs rev-list and caches the relationship map.
	commits := []Commit{{SHA: outgoing}, {SHA: incoming}}
	if err := fixture.service.classifyHistory(context.Background(), fixture.repo, commits, current, upstream); err != nil {
		t.Fatal(err)
	}
	if commits[0].State != "outgoing" || commits[1].State != "incoming" {
		t.Fatalf("first pass classification: %+v", commits)
	}

	// Poison the cache; a second pass that read git would reclassify correctly,
	// but a cache hit yields the swapped sentinel, proving rev-list was skipped.
	key := fixture.repo.ID + "\x00" + current + "\x00" + upstream
	if _, ok := fixture.service.Classification.get(key); !ok {
		t.Fatal("expected classification to be cached after the first pass")
	}
	fixture.service.Classification.put(key, map[string]string{outgoing: "incoming", incoming: "outgoing"})
	second := []Commit{{SHA: outgoing}, {SHA: incoming}}
	if err := fixture.service.classifyHistory(context.Background(), fixture.repo, second, current, upstream); err != nil {
		t.Fatal(err)
	}
	if second[0].State != "incoming" || second[1].State != "outgoing" {
		t.Fatalf("second pass did not reuse the cache: %+v", second)
	}
}

func TestHistoryClassifiesSlashedLocalBranchAsLocal(t *testing.T) {
	fixture := newServiceFixture(t)
	fixture.git("branch", "feature/x")
	page, err := fixture.service.History(context.Background(), fixture.repo, HistoryOptions{PageSize: 5})
	if err != nil {
		t.Fatal(err)
	}
	var found *Ref
	for index := range page.Items {
		for refIndex := range page.Items[index].Refs {
			if page.Items[index].Refs[refIndex].Name == "feature/x" {
				found = &page.Items[index].Refs[refIndex]
			}
		}
	}
	if found == nil || found.Kind != "local" {
		t.Fatalf("slashed local branch ref = %+v, want kind local", found)
	}
}

func TestIndexFileSourceReadsStageZeroForColonNamedFile(t *testing.T) {
	fixture := newServiceFixture(t)
	// A filename beginning with "1:" collides with the ":<n>:path" gitrevision
	// form unless the index source pins stage 0 explicitly.
	writeFixtureFile(t, fixture.repo.WorktreePath, "1:weird.txt", "real index content\n")
	fixture.git("add", "--", "1:weird.txt")
	content, err := fixture.service.FileWithOptions(context.Background(), fixture.repo, "1:weird.txt", FileOptions{Source: "index"})
	if err != nil {
		t.Fatalf("index source failed for colon-named file: %v", err)
	}
	if content.Content != "real index content\n" || content.Binary {
		t.Fatalf("index source read the wrong object: %+v", content)
	}
}

func TestBinaryDetectionIgnoresDisplayLimit(t *testing.T) {
	fixture := newServiceFixture(t)
	fixture.service.MaximumFileBytes = 2
	// The first NUL sits past the 2-byte display limit; detection must still see
	// it for both the working-tree and index sources.
	if err := os.WriteFile(filepath.Join(fixture.repo.WorktreePath, "wide.bin"), []byte{'A', 'B', 'C', 'D', 0, 'E'}, 0o644); err != nil {
		t.Fatal(err)
	}
	fixture.git("add", "--", "wide.bin")
	for _, source := range []string{"working-tree", "index"} {
		content, err := fixture.service.FileWithOptions(context.Background(), fixture.repo, "wide.bin", FileOptions{Source: source})
		if err != nil {
			t.Fatal(err)
		}
		if !content.Binary || content.Encoding != "base64" {
			t.Fatalf("%s source read binary content as text: %+v", source, content)
		}
	}
}

func TestHistoryRejectsInvalidCursorAndCursorBranchMismatch(t *testing.T) {
	fixture := newServiceFixture(t)
	writeFixtureFile(t, fixture.repo.WorktreePath, "next.txt", "next\n")
	fixture.git("add", "--", "next.txt")
	fixture.git("commit", "-m", "next")
	fixture.git("branch", "other", "HEAD~1")
	if _, err := fixture.service.History(context.Background(), fixture.repo, HistoryOptions{Cursor: "1"}); err == nil {
		t.Fatal("legacy numeric cursor was accepted")
	}
	unknownField := base64.RawURLEncoding.EncodeToString([]byte(`{"v":1,"o":0,"r":["0000000000000000000000000000000000000000"],"x":true}`))
	if _, err := fixture.service.History(context.Background(), fixture.repo, HistoryOptions{Cursor: unknownField}); err == nil {
		t.Fatal("cursor with unknown fields was accepted")
	}
	page, err := fixture.service.History(context.Background(), fixture.repo, HistoryOptions{PageSize: 1, Branch: "main"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.service.History(context.Background(), fixture.repo, HistoryOptions{PageSize: 1, Branch: "other", Cursor: page.NextCursor}); err == nil {
		t.Fatal("cursor was reused with a different branch")
	}
}

func TestFileSourcesAndBoundsWithRealGit(t *testing.T) {
	fixture := newServiceFixture(t)
	initial := strings.TrimSpace(fixture.git("rev-parse", "HEAD"))
	writeFixtureFile(t, fixture.repo.WorktreePath, "tracked.txt", "head\n")
	fixture.git("commit", "-am", "head content")
	writeFixtureFile(t, fixture.repo.WorktreePath, "tracked.txt", "index\n")
	fixture.git("add", "--", "tracked.txt")
	writeFixtureFile(t, fixture.repo.WorktreePath, "tracked.txt", "working\n")

	assertSource := func(options FileOptions, want string) {
		t.Helper()
		content, err := fixture.service.FileWithOptions(context.Background(), fixture.repo, "tracked.txt", options)
		if err != nil {
			t.Fatal(err)
		}
		if content.Content != want || content.Encoding != "utf-8" || content.Truncated || content.Binary {
			t.Fatalf("FileWithOptions(%+v) = %+v", options, content)
		}
	}
	assertSource(FileOptions{Source: "working-tree"}, "working\n")
	assertSource(FileOptions{Source: "index"}, "index\n")
	assertSource(FileOptions{Source: "revision", Revision: "HEAD"}, "head\n")
	assertSource(FileOptions{Source: "revision", Revision: initial}, "base\n")

	fixture.service.MaximumFileBytes = 4
	if err := os.WriteFile(filepath.Join(fixture.repo.WorktreePath, "binary.dat"), []byte{0, 1, 2, 3, 4, 5}, 0o644); err != nil {
		t.Fatal(err)
	}
	fixture.git("add", "--", "binary.dat")
	bounded, err := fixture.service.FileWithOptions(context.Background(), fixture.repo, "binary.dat", FileOptions{Source: "index"})
	if err != nil {
		t.Fatal(err)
	}
	if !bounded.Binary || !bounded.Truncated || bounded.Size != 6 || bounded.Encoding != "base64" || bounded.Content != base64.StdEncoding.EncodeToString([]byte{0, 1, 2, 3}) {
		t.Fatalf("binary/index bounds were not preserved: %+v", bounded)
	}
	if _, err := fixture.service.FileWithOptions(context.Background(), fixture.repo, "tracked.txt", FileOptions{Source: "revision", Revision: initial[:12]}); err == nil {
		t.Fatal("abbreviated file revision was accepted")
	}
	if _, err := fixture.service.FileWithOptions(context.Background(), fixture.repo, "tracked.txt", FileOptions{Source: "revision", Revision: "main"}); err == nil {
		t.Fatal("branch file revision was accepted")
	}
	if _, err := fixture.service.FileWithOptions(context.Background(), fixture.repo, "../escape", FileOptions{Source: "index"}); err == nil {
		t.Fatal("escaping index path was accepted")
	}
}

func TestGitBlobFileUsesFileViewBoundWhenItExceedsDiffBound(t *testing.T) {
	fixture := newServiceFixture(t)
	content := strings.Repeat("0123456789", 20)
	writeFixtureFile(t, fixture.repo.WorktreePath, "large.txt", content)
	fixture.git("add", "--", "large.txt")
	fixture.git("commit", "-m", "large file")
	fixture.service.Runner.MaxStdout = 64
	fixture.service.MaximumDiffBytes = 64
	fixture.service.MaximumFileBytes = 128

	for _, options := range []FileOptions{
		{Source: "index"},
		{Source: "revision", Revision: "HEAD"},
	} {
		got, err := fixture.service.FileWithOptions(context.Background(), fixture.repo, "large.txt", options)
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Content) != 128 || got.Content != content[:128] || !got.Truncated || got.Size != int64(len(content)) {
			t.Fatalf("FileWithOptions(%+v) = %+v", options, got)
		}
	}

	diffResult, err := fixture.service.Runner.Run(context.Background(), gitexec.Request{
		Category: gitexec.Category("diff"), Repository: fixture.repo.ID, Dir: fixture.repo.WorktreePath,
		Args: []string{"show", "--format=", "HEAD"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(diffResult.Stdout) != 64 || !diffResult.StdoutTruncated {
		t.Fatalf("diff default bound len=%d truncated=%v", len(diffResult.Stdout), diffResult.StdoutTruncated)
	}
}

func TestHistoryOnUnbornBranchIsEmpty(t *testing.T) {
	git := requireFixtureGit(t)
	dir := t.TempDir()
	runFixtureGit(t, git, dir, "init", "-b", "main")
	configureFixtureRepo(t, git, dir)
	fixture := serviceFixtureForPath(t, git, dir)
	page, err := fixture.service.History(context.Background(), fixture.repo, HistoryOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 0 || page.NextCursor != "" {
		t.Fatalf("unexpected unborn history: %+v", page)
	}
}
