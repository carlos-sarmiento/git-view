package security

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestResolveExistingRejectsTraversalAndSymlinkEscape(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "repo")
	outside := filepath.Join(base, "secret.txt")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(outside, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "escape")); err != nil {
		t.Fatal(err)
	}

	for _, requested := range []string{"../secret.txt", "escape", outside} {
		_, err := ResolveExisting(root, requested)
		if !errors.Is(err, ErrPathEscape) {
			t.Fatalf("ResolveExisting(%q) error = %v, want ErrPathEscape", requested, err)
		}
	}
}

func TestResolveExistingAllowsContainedFile(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "dir", "file.txt")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("ok"), 0o600); err != nil {
		t.Fatal(err)
	}

	got, err := ResolveExisting(root, "dir/file.txt")
	if err != nil {
		t.Fatal(err)
	}
	if got != path {
		t.Fatalf("got %q, want %q", got, path)
	}
}
