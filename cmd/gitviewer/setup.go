package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

const managedUnitHeader = "# Managed by gitviewer setup; rerun the command to update this unit.\n"

type setupEnvironment struct {
	homeDirectory string
	executable    string
	path          string
	stdout        io.Writer
	runCommand    func(string, ...string) error
}

func runSetup(args []string) error {
	flags := flag.NewFlagSet("gitviewer setup", flag.ContinueOnError)
	flags.Usage = func() {
		fmt.Fprintln(flags.Output(), "Usage: gitviewer setup")
		fmt.Fprintln(flags.Output(), "\nCreates ~/.config/gitviewer/conf.yaml when absent, installs the user")
		fmt.Fprintln(flags.Output(), "systemd unit, then enables and starts gitviewer.service.")
	}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("gitviewer setup does not accept positional arguments")
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("resolve user home directory: %w", err)
	}
	executable, err := resolveExecutable(os.Args[0])
	if err != nil {
		return err
	}

	return setup(setupEnvironment{
		homeDirectory: home,
		executable:    executable,
		path:          os.Getenv("PATH"),
		stdout:        os.Stdout,
		runCommand: func(name string, args ...string) error {
			command := exec.Command(name, args...)
			command.Stdout = os.Stdout
			command.Stderr = os.Stderr
			return command.Run()
		},
	})
}

func setup(environment setupEnvironment) error {
	home, err := filepath.Abs(environment.homeDirectory)
	if err != nil {
		return fmt.Errorf("resolve absolute home directory: %w", err)
	}
	executable, err := filepath.Abs(environment.executable)
	if err != nil {
		return fmt.Errorf("resolve absolute executable path: %w", err)
	}

	configDirectory := filepath.Join(home, ".config", "gitviewer")
	configPath := filepath.Join(configDirectory, "conf.yaml")
	stateDirectory := filepath.Join(home, ".local", "state", "gitviewer")
	projectsDirectory := filepath.Join(home, "projects")
	unitDirectory := filepath.Join(home, ".config", "systemd", "user")
	unitPath := filepath.Join(unitDirectory, "gitviewer.service")

	for _, directory := range []string{configDirectory, stateDirectory, unitDirectory} {
		if err := os.MkdirAll(directory, 0o755); err != nil {
			return fmt.Errorf("create directory %q: %w", directory, err)
		}
	}

	configCreated, err := createDefaultConfig(configPath, stateDirectory, projectsDirectory)
	if err != nil {
		return err
	}

	unit := userUnit(executable, configPath, stateDirectory, servicePath(executable, environment.path))
	if err := installManagedUnit(unitPath, unit); err != nil {
		return err
	}

	if err := environment.runCommand("systemctl", "--user", "daemon-reload"); err != nil {
		return fmt.Errorf("reload user systemd manager: %w", err)
	}
	if err := environment.runCommand("systemctl", "--user", "enable", "--now", "gitviewer.service"); err != nil {
		return fmt.Errorf("enable and start GitViewer user service: %w", err)
	}

	if configCreated {
		fmt.Fprintf(environment.stdout, "Created default configuration at %s\n", configPath)
	} else {
		fmt.Fprintf(environment.stdout, "Preserved existing configuration at %s\n", configPath)
	}
	fullyEnabled := "Installed and started gitviewer.service for the current user\n"
	_, _ = io.WriteString(environment.stdout, fullyEnabled)
	return nil
}

func resolveExecutable(argumentZero string) (string, error) {
	path, err := exec.LookPath(argumentZero)
	if err != nil {
		path, err = os.Executable()
		if err != nil {
			return "", fmt.Errorf("resolve GitViewer executable: %w", err)
		}
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("resolve absolute GitViewer executable path: %w", err)
	}
	return filepath.Clean(absolute), nil
}

func createDefaultConfig(path, stateDirectory, projectsDirectory string) (bool, error) {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("create default configuration %q: %w", path, err)
	}
	if err := os.MkdirAll(projectsDirectory, 0o755); err != nil {
		_ = file.Close()
		_ = os.Remove(path)
		return false, fmt.Errorf("create default repository root %q: %w", projectsDirectory, err)
	}

	contents := fmt.Sprintf(`listen_address: "127.0.0.1:8080"
database_path: %s

repository_roots:
  - id: "projects"
    name: "Projects"
    path: %s

exclusions: []

full_scan_interval: "15m"
dashboard_status_refresh_interval: "1m"
active_repository_refresh_debounce: "250ms"
git_operation_timeout: "5m"
maximum_diff_bytes: 4194304
maximum_diff_lines: 50000
maximum_file_view_bytes: 2097152
operation_log_retention: "720h"

trusted_proxy:
  hosts:
    - "127.0.0.1:8080"
    - "localhost:8080"
  origins:
    - "http://127.0.0.1:8080"
    - "http://localhost:8080"
`, strconv.Quote(filepath.Join(stateDirectory, "gitviewer.db")), strconv.Quote(projectsDirectory))

	if _, err := io.WriteString(file, contents); err != nil {
		_ = file.Close()
		_ = os.Remove(path)
		return false, fmt.Errorf("write default configuration %q: %w", path, err)
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(path)
		return false, fmt.Errorf("close default configuration %q: %w", path, err)
	}
	return true, nil
}

func userUnit(executable, configPath, stateDirectory, path string) []byte {
	return []byte(fmt.Sprintf(`%s[Unit]
Description=GitViewer browser Git control surface
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
WorkingDirectory=%s
Environment=%s
Environment="SSH_AUTH_SOCK=%%h/.ssh/ssh_auth_sock"
ExecStart=%s --config %s
Restart=on-failure
RestartSec=5s
TimeoutStopSec=infinity

[Install]
WantedBy=default.target
`, managedUnitHeader, systemdEscapeToken(stateDirectory), systemdQuote("PATH="+path), systemdQuote(executable), systemdQuote(configPath)))
}

func servicePath(executable, currentPath string) string {
	candidates := append([]string{filepath.Dir(executable)}, filepath.SplitList(currentPath)...)
	candidates = append(candidates, "/usr/local/bin", "/usr/bin", "/bin")
	seen := make(map[string]struct{}, len(candidates))
	paths := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		candidate = filepath.Clean(candidate)
		if candidate == "." || candidate == "" {
			continue
		}
		if _, exists := seen[candidate]; exists {
			continue
		}
		seen[candidate] = struct{}{}
		paths = append(paths, candidate)
	}
	return strings.Join(paths, string(filepath.ListSeparator))
}

func systemdQuote(value string) string {
	value = strings.ReplaceAll(value, "%", "%%")
	value = strings.ReplaceAll(value, "\\", "\\\\")
	value = strings.ReplaceAll(value, "\"", "\\\"")
	value = strings.ReplaceAll(value, "\n", "\\n")
	value = strings.ReplaceAll(value, "\r", "\\r")
	value = strings.ReplaceAll(value, "\t", "\\t")
	return "\"" + value + "\""
}

func systemdEscapeToken(value string) string {
	replacer := strings.NewReplacer(
		"%", "%%",
		"\\", "\\\\",
		" ", "\\x20",
		"\"", "\\x22",
		"'", "\\x27",
		"\n", "\\n",
		"\r", "\\r",
		"\t", "\\t",
	)
	return replacer.Replace(value)
}

func installManagedUnit(path string, contents []byte) error {
	existing, err := os.ReadFile(path)
	if err == nil {
		if bytes.Equal(existing, contents) {
			return nil
		}
		if !bytes.HasPrefix(existing, []byte(managedUnitHeader)) && !isLegacyUnit(existing) {
			return fmt.Errorf("refusing to replace unmanaged systemd unit %q", path)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("read systemd unit %q: %w", path, err)
	}

	temporary, err := os.CreateTemp(filepath.Dir(path), ".gitviewer.service.*")
	if err != nil {
		return fmt.Errorf("create temporary systemd unit: %w", err)
	}
	temporaryPath := temporary.Name()
	defer os.Remove(temporaryPath)
	if err := temporary.Chmod(0o644); err != nil {
		_ = temporary.Close()
		return fmt.Errorf("set systemd unit permissions: %w", err)
	}
	if _, err := temporary.Write(contents); err != nil {
		_ = temporary.Close()
		return fmt.Errorf("write systemd unit: %w", err)
	}
	if err := temporary.Close(); err != nil {
		return fmt.Errorf("close systemd unit: %w", err)
	}
	if err := os.Rename(temporaryPath, path); err != nil {
		return fmt.Errorf("install systemd unit %q: %w", path, err)
	}
	return nil
}

func isLegacyUnit(contents []byte) bool {
	return bytes.Contains(contents, []byte("Description=GitViewer browser Git control surface")) &&
		bytes.Contains(contents, []byte("ExecStart=%h/.local/bin/gitviewer --config %h/.config/gitviewer/config.yaml"))
}
