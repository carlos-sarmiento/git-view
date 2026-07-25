package config

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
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
	// Make the Go test temp directory and fixture traversable by the
	// unprivileged helper used when the outer test process is root. The
	// repository root itself remains read-only.
	if err := os.Chmod(filepath.Dir(home), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(home, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.MkdirAll(state, 0o755)
	_ = os.MkdirAll(root, 0o500)
	t.Cleanup(func() { _ = os.Chmod(root, 0o700) })
	path := filepath.Join(home, "config.yaml")
	if err := os.WriteFile(path, []byte(validYAML(state, root)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}

	// Go's temporary build directory may be owner-only. Copy the test binary
	// into the traversable fixture before dropping privileges so exec itself is
	// reliable in root-runner containers.
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	binary, err := os.ReadFile(executable)
	if err != nil {
		t.Fatal(err)
	}
	helperBinary := filepath.Join(home, "config-access-test")
	if err := os.WriteFile(helperBinary, binary, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(helperBinary, 0o755); err != nil {
		t.Fatal(err)
	}

	command := exec.Command(helperBinary, "-test.run=^TestLoadRejectsRepositoryRootWithoutRuntimeWriteAccessHelper$")
	command.Env = append(os.Environ(),
		"GITVIEWER_CONFIG_ACCESS_HELPER=1",
		"GITVIEWER_CONFIG_ACCESS_PATH="+path,
		"HOME="+home,
	)
	if os.Geteuid() == 0 {
		command.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: 65534, Gid: 65534}}
	}
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("unprivileged config validation failed: %v\n%s", err, output)
	}
}

func TestLoadRejectsRepositoryRootWithoutRuntimeWriteAccessHelper(t *testing.T) {
	if os.Getenv("GITVIEWER_CONFIG_ACCESS_HELPER") != "1" {
		return
	}
	_, err := Load(os.Getenv("GITVIEWER_CONFIG_ACCESS_PATH"))
	if err == nil || !strings.Contains(err.Error(), "must be readable, writable, and searchable") {
		t.Fatalf("Load() error = %v, want runtime root access failure", err)
	}
}

func TestLoadRejectsUnsafeOrInvalidListener(t *testing.T) {
	for _, listener := range []string{"0.0.0.0:7410", "[::]:7410", "127.0.0.1:0", "127.0.0.1:65536", "127.0.0.1:http", "127.0.0.1"} {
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
		"dashboard_status_refresh_interval: 30s\n" +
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
