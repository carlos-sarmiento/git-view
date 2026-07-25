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
