package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestLoadRejectsExclusionEqualToRoot covers L3: an exclusion resolving to the
// root itself would silently disable discovery for the whole root.
func TestLoadRejectsExclusionEqualToRoot(t *testing.T) {
	home := t.TempDir()
	state := filepath.Join(home, "state")
	root := filepath.Join(home, "repos")
	if err := os.MkdirAll(state, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	path := filepath.Join(home, "config.yaml")
	contents := strings.Replace(validYAML(state, root), "exclusions: []",
		"exclusions:\n  - root_id: projects\n    path: .\n    reason: whole root", 1)
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}

	_, err := Load(path)
	if err == nil || !strings.Contains(err.Error(), "not the root itself") {
		t.Fatalf("Load() error = %v, want rejection of root-equal exclusion", err)
	}
}
