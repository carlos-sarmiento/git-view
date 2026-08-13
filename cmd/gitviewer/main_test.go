package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	appconfig "github.com/carlos-sarmiento/git-view/internal/config"
)

func TestRunRequiresConfig(t *testing.T) {
	err := run(nil)
	if err == nil || !strings.Contains(err.Error(), "--config") {
		t.Fatalf("expected required config error, got %v", err)
	}
}

func TestRunVersionNeedsNoConfig(t *testing.T) {
	if err := run([]string{"--version"}); err != nil {
		t.Fatal(err)
	}
}

func TestRunHelpNeedsNoConfig(t *testing.T) {
	if err := run([]string{"--help"}); err != nil {
		t.Fatal(err)
	}
}

func TestSetupCreatesConfigAndManagedUserService(t *testing.T) {
	home := t.TempDir()
	binary := filepath.Join(home, "brew", "bin", "gitviewer")
	var commands []string
	var output strings.Builder

	err := setup(setupEnvironment{
		homeDirectory: home,
		executable:    binary,
		path:          "/custom/bin:/usr/bin",
		stdout:        &output,
		runCommand: func(name string, args ...string) error {
			commands = append(commands, strings.Join(append([]string{name}, args...), " "))
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	configPath := filepath.Join(home, ".config", "gitviewer", "conf.yaml")
	config, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(config), filepath.Join(home, "projects")) || !strings.Contains(string(config), filepath.Join(home, ".local", "state", "gitviewer", "gitviewer.db")) {
		t.Fatalf("default config does not use the current home directory:\n%s", config)
	}
	if _, err := appconfig.Load(configPath); err != nil {
		t.Fatalf("generated config is invalid: %v", err)
	}
	info, err := os.Stat(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("config mode = %v, want 0600", info.Mode().Perm())
	}

	unitPath := filepath.Join(home, ".config", "systemd", "user", "gitviewer.service")
	unit, err := os.ReadFile(unitPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(unit), `ExecStart="`+binary+`" --config "`+configPath+`"`) {
		t.Fatalf("unit does not use the installed binary and setup config:\n%s", unit)
	}
	if !strings.Contains(string(unit), `Environment="PATH=`+filepath.Dir(binary)+`:/custom/bin:/usr/bin:/usr/local/bin:/bin"`) {
		t.Fatalf("unit does not provide the binary and Git search path:\n%s", unit)
	}
	if !strings.Contains(string(unit), `Environment="SSH_AUTH_SOCK=%h/.ssh/ssh_auth_sock"`) {
		t.Fatalf("unit does not provide the user's stable SSH agent socket:\n%s", unit)
	}
	if strings.Contains(string(unit), "NoNewPrivileges=") || strings.Contains(string(unit), "PrivateTmp=") {
		t.Fatalf("unit unexpectedly isolates the service from the user's login context:\n%s", unit)
	}
	if !strings.Contains(string(unit), "TimeoutStopSec=infinity\n") {
		t.Fatalf("unit does not let GitViewer own its graceful shutdown deadline:\n%s", unit)
	}
	stateDirectory := filepath.Join(home, ".local", "state", "gitviewer")
	if !strings.Contains(string(unit), "WorkingDirectory="+stateDirectory+"\n") {
		t.Fatalf("unit does not use an unquoted working directory:\n%s", unit)
	}
	wantCommands := []string{
		"systemctl --user daemon-reload",
		"systemctl --user enable --now gitviewer.service",
	}
	if strings.Join(commands, "\n") != strings.Join(wantCommands, "\n") {
		t.Fatalf("commands = %q, want %q", commands, wantCommands)
	}
	if !strings.Contains(output.String(), "Created default configuration") {
		t.Fatalf("setup output = %q", output.String())
	}
}

func TestUserUnitEscapesWorkingDirectoryWithoutQuotes(t *testing.T) {
	unit := string(userUnit(
		"/opt/gitviewer/bin/gitviewer",
		"/home/example/config.yaml",
		"/home/example/state directory%shared",
		"/usr/bin:/bin",
	))
	if !strings.Contains(unit, `WorkingDirectory=/home/example/state\x20directory%%shared`+"\n") {
		t.Fatalf("unit does not escape the working directory as an unquoted token:\n%s", unit)
	}
	if strings.Contains(unit, `WorkingDirectory="`) {
		t.Fatalf("unit still quotes the working directory:\n%s", unit)
	}
}

func TestSetupPreservesExistingConfig(t *testing.T) {
	home := t.TempDir()
	configDirectory := filepath.Join(home, ".config", "gitviewer")
	if err := os.MkdirAll(configDirectory, 0o755); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(configDirectory, "conf.yaml")
	if err := os.WriteFile(configPath, []byte("custom: true\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var output strings.Builder
	err := setup(setupEnvironment{
		homeDirectory: home,
		executable:    "/opt/homebrew/bin/gitviewer",
		path:          "/usr/bin:/bin",
		stdout:        &output,
		runCommand:    func(string, ...string) error { return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	config, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(config) != "custom: true\n" {
		t.Fatalf("existing config was changed: %q", config)
	}
	if !strings.Contains(output.String(), "Preserved existing configuration") {
		t.Fatalf("setup output = %q", output.String())
	}
}

func TestSetupRefusesUnmanagedUserService(t *testing.T) {
	home := t.TempDir()
	unitDirectory := filepath.Join(home, ".config", "systemd", "user")
	if err := os.MkdirAll(unitDirectory, 0o755); err != nil {
		t.Fatal(err)
	}
	unitPath := filepath.Join(unitDirectory, "gitviewer.service")
	if err := os.WriteFile(unitPath, []byte("custom unit\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	err := setup(setupEnvironment{
		homeDirectory: home,
		executable:    "/usr/local/bin/gitviewer",
		path:          "/usr/bin:/bin",
		stdout:        io.Discard,
		runCommand:    func(string, ...string) error { return nil },
	})
	if err == nil || !strings.Contains(err.Error(), "unmanaged systemd unit") {
		t.Fatalf("expected unmanaged unit error, got %v", err)
	}
}
