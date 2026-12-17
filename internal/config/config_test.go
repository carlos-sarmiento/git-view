package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

func TestLoadStrictValidConfig(t *testing.T) {
	home := t.TempDir()
	state := filepath.Join(home, "state")
	root := filepath.Join(home, "repos")
	for _, dir := range []string{state, root} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", home)
	path := filepath.Join(home, "config.yaml")
	contents := validYAML(state, root)
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.RepositoryRoots[0].Path != root {
		t.Fatalf("canonical root = %q, want %q", cfg.RepositoryRoots[0].Path, root)
	}
	if cfg.GitExecutable == "" {
		t.Fatal("GitExecutable is empty")
	}
}

func TestLoadRejectsUnknownField(t *testing.T) {
	home := t.TempDir()
	state := filepath.Join(home, "state")
	root := filepath.Join(home, "repos")
	_ = os.MkdirAll(state, 0o700)
	_ = os.MkdirAll(root, 0o700)
	t.Setenv("HOME", home)
	path := filepath.Join(home, "config.yaml")
	if err := os.WriteFile(path, []byte(validYAML(state, root)+"surprise: true\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	_, err := Load(path)
	if err == nil || !strings.Contains(err.Error(), "field surprise not found") {
		t.Fatalf("Load() error = %v, want strict unknown-field failure", err)
	}
}

func TestLoadRequiresExplicitExclusions(t *testing.T) {
	home := t.TempDir()
	state := filepath.Join(home, "state")
	root := filepath.Join(home, "repos")
	_ = os.MkdirAll(state, 0o700)
	_ = os.MkdirAll(root, 0o700)
	t.Setenv("HOME", home)
	path := filepath.Join(home, "config.yaml")
	contents := strings.Replace(validYAML(state, root), "exclusions: []\n", "", 1)
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}

	_, err := Load(path)
	if err == nil || !strings.Contains(err.Error(), "exclusions is required") {
		t.Fatalf("Load() error = %v, want exclusions failure", err)
	}
}

func TestLoadRejectsExclusionOutsideRoot(t *testing.T) {
	home := t.TempDir()
	state := filepath.Join(home, "state")
	root := filepath.Join(home, "repos")
	_ = os.MkdirAll(state, 0o700)
	_ = os.MkdirAll(root, 0o700)
	t.Setenv("HOME", home)
	path := filepath.Join(home, "config.yaml")
	contents := strings.Replace(validYAML(state, root), "exclusions: []", "exclusions:\n  - root_id: projects\n    path: ../outside\n    reason: escape", 1)
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}

	_, err := Load(path)
	if err == nil || !strings.Contains(err.Error(), "must remain inside") {
		t.Fatalf("Load() error = %v, want exclusion containment failure", err)
	}
}

func TestLoadRejectsRepositoryRootWithoutRuntimeWriteAccess(t *testing.T) {
	home := t.TempDir()
	state := filepath.Join(home, "state")
	root := filepath.Join(home, "repos")
	_ = os.MkdirAll(state, 0o700)
	_ = os.MkdirAll(root, 0o700)
	t.Setenv("HOME", home)
	path := filepath.Join(home, "config.yaml")
	if err := os.WriteFile(path, []byte(validYAML(state, root)), 0o600); err != nil {
		t.Fatal(err)
	}

	_, err := load(path, func(candidate string, mode uint32) error {
		if candidate == root {
			return unix.EACCES
		}
		return unix.Access(candidate, mode)
	})
	if err == nil || !strings.Contains(err.Error(), "must be readable, writable, and searchable") {
		t.Fatalf("Load() error = %v, want runtime root access failure", err)
	}
}

func TestLoadRejectsDuplicateCanonicalRepositoryRoots(t *testing.T) {
	home := t.TempDir()
	state := filepath.Join(home, "state")
	root := filepath.Join(home, "repos")
	for _, directory := range []string{state, root} {
		if err := os.MkdirAll(directory, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", home)
	path := filepath.Join(home, "config.yaml")
	contents := addRepositoryRoot(validYAML(state, root), "archive", "Archive", root)
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}

	_, err := Load(path)
	if err == nil || !strings.Contains(err.Error(), "projects") || !strings.Contains(err.Error(), "archive") || !strings.Contains(err.Error(), root) {
		t.Fatalf("Load() error = %v, want both root IDs and canonical path", err)
	}
}

func TestLoadRejectsSymlinkAliasRepositoryRoots(t *testing.T) {
	home := t.TempDir()
	state := filepath.Join(home, "state")
	root := filepath.Join(home, "repos")
	alias := filepath.Join(home, "repos-alias")
	for _, directory := range []string{state, root} {
		if err := os.MkdirAll(directory, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(root, alias); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	path := filepath.Join(home, "config.yaml")
	contents := addRepositoryRoot(validYAML(state, root), "alias", "Alias", alias)
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}

	_, err := Load(path)
	if err == nil || !strings.Contains(err.Error(), "projects") || !strings.Contains(err.Error(), "alias") || !strings.Contains(err.Error(), root) {
		t.Fatalf("Load() error = %v, want both root IDs and canonical path", err)
	}
}

func TestLoadRejectsDuplicateRepositoryRootID(t *testing.T) {
	home := t.TempDir()
	state := filepath.Join(home, "state")
	root := filepath.Join(home, "repos")
	other := filepath.Join(home, "other")
	for _, directory := range []string{state, root, other} {
		if err := os.MkdirAll(directory, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", home)
	path := filepath.Join(home, "config.yaml")
	contents := addRepositoryRoot(validYAML(state, root), "projects", "Duplicate", other)
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}

	_, err := Load(path)
	if err == nil || !strings.Contains(err.Error(), "repository_roots[1].id must be unique") {
		t.Fatalf("Load() error = %v, want duplicate root ID rejection", err)
	}
}

func TestLoadRejectsNonLoopbackListenerWithoutAuthenticatingProxy(t *testing.T) {
	for _, listener := range []string{"0.0.0.0:7410", "\"[::]:7410\"", "\":7410\"", "192.0.2.10:7410", "gitviewer.internal:7410"} {
		t.Run(listener, func(t *testing.T) {
			home := t.TempDir()
			state := filepath.Join(home, "state")
			root := filepath.Join(home, "repos")
			_ = os.MkdirAll(state, 0o700)
			_ = os.MkdirAll(root, 0o700)
			t.Setenv("HOME", home)
			path := filepath.Join(home, "config.yaml")
			contents := strings.Replace(validYAML(state, root), "127.0.0.1:7410", listener, 1)
			if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
				t.Fatal(err)
			}
			_, err := Load(path)
			if err == nil || !strings.Contains(err.Error(), "behind_authenticating_proxy: true") {
				t.Fatalf("Load() error = %v, want loopback-only rejection", err)
			}
		})
	}
}

func TestLoadAcceptsLoopbackListeners(t *testing.T) {
	for _, listener := range []string{"127.0.0.1:7410", "127.10.0.1:7410", "\"[::1]:7410\"", "localhost:7410", "LOCALHOST:7410"} {
		t.Run(listener, func(t *testing.T) {
			home := t.TempDir()
			state := filepath.Join(home, "state")
			root := filepath.Join(home, "repos")
			_ = os.MkdirAll(state, 0o700)
			_ = os.MkdirAll(root, 0o700)
			t.Setenv("HOME", home)
			path := filepath.Join(home, "config.yaml")
			contents := strings.Replace(validYAML(state, root), "127.0.0.1:7410", listener, 1)
			if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
				t.Fatal(err)
			}
			cfg, err := Load(path)
			if err != nil {
				t.Fatalf("Load() rejected loopback listener %s: %v", listener, err)
			}
			if cfg.BehindAuthenticatingProxy {
				t.Fatal("BehindAuthenticatingProxy = true, want false by default")
			}
		})
	}
}

func TestLoadAcceptsNonLoopbackListenerBehindAuthenticatingProxy(t *testing.T) {
	for _, test := range []struct {
		listener string
		yaml     string
	}{
		{listener: "0.0.0.0:7410", yaml: "0.0.0.0:7410"},
		{listener: "[::]:7410", yaml: `"[::]:7410"`},
		{listener: "192.0.2.10:7410", yaml: "192.0.2.10:7410"},
		{listener: "gitviewer.internal:7410", yaml: "gitviewer.internal:7410"},
	} {
		t.Run(test.listener, func(t *testing.T) {
			home := t.TempDir()
			state := filepath.Join(home, "state")
			root := filepath.Join(home, "repos")
			_ = os.MkdirAll(state, 0o700)
			_ = os.MkdirAll(root, 0o700)
			t.Setenv("HOME", home)
			path := filepath.Join(home, "config.yaml")
			contents := strings.Replace(validYAML(state, root), "127.0.0.1:7410", test.yaml, 1) +
				"behind_authenticating_proxy: true\n"
			if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
				t.Fatal(err)
			}
			cfg, err := Load(path)
			if err != nil {
				t.Fatalf("Load() rejected listener %q: %v", test.listener, err)
			}
			if cfg.ListenAddress != test.listener {
				t.Fatalf("ListenAddress = %q, want %q", cfg.ListenAddress, test.listener)
			}
			if !cfg.BehindAuthenticatingProxy {
				t.Fatal("BehindAuthenticatingProxy = false, want true")
			}
		})
	}
}

func TestLoadRejectsInvalidListener(t *testing.T) {
	for _, listener := range []string{"127.0.0.1:0", "127.0.0.1:65536", "127.0.0.1:http", "127.0.0.1"} {
		t.Run(listener, func(t *testing.T) {
			home := t.TempDir()
			state := filepath.Join(home, "state")
			root := filepath.Join(home, "repos")
			_ = os.MkdirAll(state, 0o700)
			_ = os.MkdirAll(root, 0o700)
			t.Setenv("HOME", home)
			path := filepath.Join(home, "config.yaml")
			contents := strings.Replace(validYAML(state, root), "127.0.0.1:7410", listener, 1)
			if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := Load(path); err == nil {
				t.Fatalf("Load() accepted listener %q", listener)
			}
		})
	}
}

func validYAML(state, root string) string {
	return "listen_address: 127.0.0.1:7410\n" +
		"database_path: " + filepath.Join(state, "gitviewer.db") + "\n" +
		"repository_roots:\n" +
		"  - id: projects\n" +
		"    name: Projects\n" +
		"    path: " + root + "\n" +
		"exclusions: []\n" +
		"full_scan_interval: 15m\n" +
		"dashboard_status_refresh_interval: 1m\n" +
		"active_repository_refresh_debounce: 250ms\n" +
		"git_operation_timeout: 5m\n" +
		"maximum_diff_bytes: 4194304\n" +
		"maximum_diff_lines: 50000\n" +
		"maximum_file_view_bytes: 2097152\n" +
		"operation_log_retention: 720h\n" +
		"trusted_proxy:\n" +
		"  hosts: [gitviewer.example.internal]\n" +
		"  origins: [https://gitviewer.example.internal]\n"
}

func addRepositoryRoot(contents, id, name, path string) string {
	root := "  - id: " + id + "\n" +
		"    name: " + name + "\n" +
		"    path: " + path + "\n"
	return strings.Replace(contents, "exclusions: []\n", root+"exclusions: []\n", 1)
}
