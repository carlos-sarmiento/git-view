package gitservice

import (
	"strings"
	"testing"
)

func TestParseCommitRefsClassifiesFullDecoration(t *testing.T) {
	refs := parseCommitRefs("HEAD -> refs/heads/release/2.0, tag: refs/tags/v1, refs/heads/feature/x, refs/remotes/origin/main, refs/remotes/origin/feature/y")
	kinds := make(map[string]string, len(refs))
	for _, ref := range refs {
		kinds[ref.Name] = ref.Kind
	}
	want := map[string]string{
		"release/2.0":      "head",
		"v1":               "tag",
		"feature/x":        "local",
		"origin/main":      "remote",
		"origin/feature/y": "remote",
	}
	for name, kind := range want {
		if kinds[name] != kind {
			t.Fatalf("ref %q classified as %q, want %q (all=%+v)", name, kinds[name], kind, refs)
		}
	}
}

func TestParseUnifiedDiffTracksLineNumbers(t *testing.T) {
	raw := []byte("diff --git a/a b/a\n--- a/a\n+++ b/a\n@@ -1,2 +1,2 @@\n-old\n+new\n same\n")
	diff := parseUnifiedDiff("a", "unstaged", raw)
	if len(diff.Hunks) != 1 || len(diff.Hunks[0].Lines) != 3 {
		t.Fatalf("diff = %#v", diff)
	}
	if got := diff.Hunks[0].Lines[0].OldNumber; got == nil || *got != 1 {
		t.Fatalf("old number = %v", got)
	}
	if got := diff.Hunks[0].Lines[1].NewNumber; got == nil || *got != 1 {
		t.Fatalf("new number = %v", got)
	}
	if got := diff.Hunks[0].Lines[0].Content; got != "old" {
		t.Fatalf("deleted content = %q", got)
	}
	if got := diff.Hunks[0].Lines[1].Content; got != "new" {
		t.Fatalf("added content = %q", got)
	}
	if got := diff.Hunks[0].Lines[2].Content; got != "same" {
		t.Fatalf("context content = %q", got)
	}
}

func TestParseUnifiedDiffPreservesCombinedConflictHunks(t *testing.T) {
	raw := []byte("diff --cc conflict.txt\nindex 1111111,2222222..3333333\n--- a/conflict.txt\n+++ b/conflict.txt\n@@@ -1,1 -1,1 +1,5 @@@\n++<<<<<<< HEAD\n +ours\n+ +theirs\n++>>>>>>> topic\n")
	diff := parseUnifiedDiff("conflict.txt", "unstaged", raw)
	if len(diff.Hunks) != 1 || len(diff.Hunks[0].Lines) != 4 {
		t.Fatalf("combined diff = %#v", diff)
	}
	if got := diff.Hunks[0].Header; got != "@@@ -1,1 -1,1 +1,5 @@@" {
		t.Fatalf("combined hunk header = %q", got)
	}
	if got := diff.Hunks[0].Lines[0]; got.Kind != "addition" || got.Content != "++<<<<<<< HEAD" {
		t.Fatalf("first combined line = %#v", got)
	}
	if got := diff.Hunks[0].Lines[1]; got.Kind != "addition" || got.Content != " +ours" {
		t.Fatalf("ours combined line = %#v", got)
	}
}

func TestParseUnifiedDiffMarksOversizedLineTruncatedAndPreservesPrefix(t *testing.T) {
	raw := "diff --git a/a b/a\n--- a/a\n+++ b/a\n@@ -1,2 +1,2 @@\n-old\n+new\n+" + strings.Repeat("x", 2*1024*1024+1) + "\n"
	diff := parseUnifiedDiff("a", "unstaged", []byte(raw))
	if !diff.Truncated {
		t.Fatalf("oversized diff was not marked truncated: %#v", diff)
	}
	if len(diff.Hunks) != 1 || len(diff.Hunks[0].Lines) != 2 {
		t.Fatalf("parsed prefix was not preserved: %#v", diff)
	}
	if diff.Hunks[0].Lines[0].Content != "old" || diff.Hunks[0].Lines[1].Content != "new" {
		t.Fatalf("parsed prefix changed: %#v", diff.Hunks[0].Lines)
	}
}

func TestValidatePath(t *testing.T) {
	for _, bad := range []string{"", "../outside", "/absolute", "a\x00b"} {
		if _, err := validatePath(bad); err == nil {
			t.Errorf("validatePath(%q) succeeded", bad)
		}
	}
	if got, err := validatePath("dir/../file.txt"); err != nil || got != "file.txt" {
		t.Fatalf("validatePath() = %q, %v", got, err)
	}
}

func TestApplyDiffLineLimit(t *testing.T) {
	diff := Diff{Hunks: []Hunk{
		{Lines: []DiffLine{{Content: "1"}, {Content: "2"}}},
		{Lines: []DiffLine{{Content: "3"}, {Content: "4"}}},
	}}
	applyDiffLineLimit(&diff, 3)
	if !diff.Truncated || len(diff.Hunks) != 2 || len(diff.Hunks[1].Lines) != 1 {
		t.Fatalf("limited diff = %#v", diff)
	}
}

func TestParseConfiguredRemotes(t *testing.T) {
	got := parseConfiguredRemotes([]byte("backup\norigin\norigin\n\n"))
	if len(got) != 2 || got[0] != "backup" || got[1] != "origin" {
		t.Fatalf("configured remotes = %#v", got)
	}
}
