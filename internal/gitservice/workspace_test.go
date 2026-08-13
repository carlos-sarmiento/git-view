package gitservice

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTreeDecoratesChangesAndSkipsNestedGitMetadata(t *testing.T) {
	fixture := newServiceFixture(t)
	writeFixtureFile(t, fixture.repo.WorktreePath, "folder/untracked.txt", "untracked\n")
	secret := filepath.Join(fixture.repo.WorktreePath, "nested", ".git", "objects", "secret")
	if err := os.MkdirAll(filepath.Dir(secret), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(secret, []byte("not user content"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeFixtureFile(t, fixture.repo.WorktreePath, "nested/work.txt", "visible\n")

	tree, err := fixture.service.Tree(context.Background(), fixture.repo)
	if err != nil {
		t.Fatal(err)
	}
	folder := findTreeNode(tree, "folder")
	if folder == nil || folder.Status != "untracked" {
		t.Fatalf("folder decoration = %#v", folder)
	}
	file := findTreeNode(tree, "folder/untracked.txt")
	if file == nil || file.Status != "untracked" {
		t.Fatalf("file decoration = %#v", file)
	}
	if metadata := findTreeNode(tree, "nested/.git"); metadata != nil {
		t.Fatalf("nested Git metadata was exposed: %#v", metadata)
	}
	if visible := findTreeNode(tree, "nested/work.txt"); visible == nil {
		t.Fatal("nested repository worktree content was not visible")
	}
}

func TestExpandedDiffRaisesBoundsWithoutRemovingHardLimit(t *testing.T) {
	fixture := newServiceFixture(t)
	fixture.service.MaximumDiffLines = 2
	lines := make([]string, 32)
	for index := range lines {
		lines[index] = "changed"
	}
	writeFixtureFile(t, fixture.repo.WorktreePath, "tracked.txt", strings.Join(lines, "\n")+"\n")

	bounded, err := fixture.service.Diff(context.Background(), fixture.repo, "tracked.txt", "unstaged")
	if err != nil {
		t.Fatal(err)
	}
	expanded, err := fixture.service.DiffWithOptions(context.Background(), fixture.repo, "tracked.txt", "unstaged", DiffOptions{Expanded: true})
	if err != nil {
		t.Fatal(err)
	}
	boundedLines := diffLineCount(bounded)
	expandedLines := diffLineCount(expanded)
	if !bounded.Truncated || boundedLines != 2 {
		t.Fatalf("bounded diff lines=%d truncated=%v", boundedLines, bounded.Truncated)
	}
	if !expanded.Truncated || expandedLines <= boundedLines || expandedLines > 8 {
		t.Fatalf("expanded diff lines=%d truncated=%v", expandedLines, expanded.Truncated)
	}
}

func TestDiffShowsEntireModifiedFile(t *testing.T) {
	fixture := newServiceFixture(t)
	const original = "first unchanged\nsecond unchanged\nthird unchanged\nfourth unchanged\nold value\nsixth unchanged\nseventh unchanged\neighth unchanged\nninth unchanged\n"
	const modified = "first unchanged\nsecond unchanged\nthird unchanged\nfourth unchanged\nnew value\nsixth unchanged\nseventh unchanged\neighth unchanged\nninth unchanged\n"
	writeFixtureFile(t, fixture.repo.WorktreePath, "tracked.txt", original)
	fixture.git("commit", "-am", "expand tracked fixture")
	writeFixtureFile(t, fixture.repo.WorktreePath, "tracked.txt", modified)

	diff := mustDiff(t, fixture, "tracked.txt", "unstaged")
	if len(diff.Hunks) != 1 {
		t.Fatalf("modified file hunks = %d, want 1: %#v", len(diff.Hunks), diff)
	}
	lines := diff.Hunks[0].Lines
	if len(lines) != 10 {
		t.Fatalf("modified file lines = %d, want 10: %#v", len(lines), lines)
	}
	if lines[0].Content != "first unchanged" || lines[len(lines)-1].Content != "ninth unchanged" {
		t.Fatalf("full file context missing: %#v", lines)
	}
	if lines[4].Kind != "deletion" || lines[4].Content != "old value" ||
		lines[5].Kind != "addition" || lines[5].Content != "new value" {
		t.Fatalf("modified lines not preserved: %#v", lines)
	}
}

func TestDiffShowsFullContentForNewAndDeletedFiles(t *testing.T) {
	fixture := newServiceFixture(t)
	const content = "first line\nsecond line\nthird line\n"
	writeFixtureFile(t, fixture.repo.WorktreePath, "lifecycle.txt", content)

	assertFullFileDiff(t, mustDiff(t, fixture, "lifecycle.txt", "unstaged"), "addition", []string{
		"first line", "second line", "third line",
	})
	fixture.git("add", "--", "lifecycle.txt")
	assertFullFileDiff(t, mustDiff(t, fixture, "lifecycle.txt", "staged"), "addition", []string{
		"first line", "second line", "third line",
	})
	fixture.git("commit", "-m", "add lifecycle fixture")

	if err := os.Remove(filepath.Join(fixture.repo.WorktreePath, "lifecycle.txt")); err != nil {
		t.Fatal(err)
	}
	assertFullFileDiff(t, mustDiff(t, fixture, "lifecycle.txt", "unstaged"), "deletion", []string{
		"first line", "second line", "third line",
	})
	fixture.git("add", "-u", "--", "lifecycle.txt")
	assertFullFileDiff(t, mustDiff(t, fixture, "lifecycle.txt", "staged"), "deletion", []string{
		"first line", "second line", "third line",
	})
}

func TestFullFileDiffStripsCarriageReturns(t *testing.T) {
	fixture := newServiceFixture(t)
	writeFixtureFile(t, fixture.repo.WorktreePath, "crlf.txt", "alpha\r\nbeta\r\n")
	diff := mustDiff(t, fixture, "crlf.txt", "unstaged")
	if len(diff.Hunks) != 1 || len(diff.Hunks[0].Lines) != 2 {
		t.Fatalf("full file diff = %#v", diff)
	}
	for index, want := range []string{"alpha", "beta"} {
		if got := diff.Hunks[0].Lines[index].Content; got != want {
			t.Fatalf("line %d = %q, want %q (CR not stripped)", index, got, want)
		}
	}
}

func mustDiff(t *testing.T, fixture *serviceFixture, path, baseline string) Diff {
	t.Helper()
	diff, err := fixture.service.Diff(context.Background(), fixture.repo, path, baseline)
	if err != nil {
		t.Fatal(err)
	}
	return diff
}

func assertFullFileDiff(t *testing.T, diff Diff, kind string, content []string) {
	t.Helper()
	if diff.Binary || len(diff.Hunks) != 1 || len(diff.Hunks[0].Lines) != len(content) {
		t.Fatalf("full file diff = %#v", diff)
	}
	for index, line := range diff.Hunks[0].Lines {
		if line.Kind != kind || line.Content != content[index] {
			t.Fatalf("line %d = %#v, want %s %q", index, line, kind, content[index])
		}
		if kind == "addition" && (line.NewNumber == nil || *line.NewNumber != index+1) {
			t.Fatalf("new line number %d = %v", index, line.NewNumber)
		}
		if kind == "deletion" && (line.OldNumber == nil || *line.OldNumber != index+1) {
			t.Fatalf("old line number %d = %v", index, line.OldNumber)
		}
	}
}

func findTreeNode(nodes []TreeNode, path string) *TreeNode {
	for index := range nodes {
		if nodes[index].Path == path {
			return &nodes[index]
		}
		if found := findTreeNode(nodes[index].Children, path); found != nil {
			return found
		}
	}
	return nil
}

func diffLineCount(diff Diff) int {
	total := 0
	for _, hunk := range diff.Hunks {
		total += len(hunk.Lines)
	}
	return total
}
