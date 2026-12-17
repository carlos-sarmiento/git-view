package config

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
	"gopkg.in/yaml.v3"
)

// Root is a named filesystem trust boundary used for repository discovery.
type Root struct {
	ID   string `yaml:"id" json:"id"`
	Name string `yaml:"name" json:"name"`
	Path string `yaml:"path" json:"path"`
}

// Exclusion is an explicit discovery skip rule. Empty exclusions must still be
// represented by `exclusions: []` in the configuration file.
type Exclusion struct {
	RootID string `yaml:"root_id" json:"rootId"`
	Path   string `yaml:"path" json:"path"`
	Reason string `yaml:"reason" json:"reason"`
}

// TrustedProxy defines the browser-facing hosts and origins accepted from the
// authenticated reverse proxy.
type TrustedProxy struct {
	Hosts   []string `yaml:"hosts" json:"hosts"`
	Origins []string `yaml:"origins" json:"origins"`
}

// Config is the fully parsed and validated service configuration.
type Config struct {
	ListenAddress                   string
	DatabasePath                    string
	RepositoryRoots                 []Root
	Exclusions                      []Exclusion
	FullScanInterval                time.Duration
	DashboardStatusRefreshInterval  time.Duration
	ActiveRepositoryRefreshDebounce time.Duration
	GitOperationTimeout             time.Duration
	MaximumDiffBytes                int64
	MaximumDiffLines                int
	MaximumFileViewBytes            int64
	OperationLogRetention           time.Duration
	TrustedProxy                    TrustedProxy
	BehindAuthenticatingProxy       bool
	GitExecutable                   string
	HomeDirectory                   string
}

type rawConfig struct {
	ListenAddress                   string       `yaml:"listen_address"`
	DatabasePath                    string       `yaml:"database_path"`
	RepositoryRoots                 *[]Root      `yaml:"repository_roots"`
	Exclusions                      *[]Exclusion `yaml:"exclusions"`
	FullScanInterval                string       `yaml:"full_scan_interval"`
	DashboardStatusRefreshInterval  string       `yaml:"dashboard_status_refresh_interval"`
	ActiveRepositoryRefreshDebounce string       `yaml:"active_repository_refresh_debounce"`
	GitOperationTimeout             string       `yaml:"git_operation_timeout"`
	MaximumDiffBytes                int64        `yaml:"maximum_diff_bytes"`
	MaximumDiffLines                int          `yaml:"maximum_diff_lines"`
	MaximumFileViewBytes            int64        `yaml:"maximum_file_view_bytes"`
	OperationLogRetention           string       `yaml:"operation_log_retention"`
	TrustedProxy                    TrustedProxy `yaml:"trusted_proxy"`
	// BehindAuthenticatingProxy is the operator's statement that every request
	// reaching a non-loopback listener has already been authenticated by a
	// reverse proxy. GitViewer has no accounts or login of its own, so without
	// it the service refuses to listen anywhere but loopback.
	BehindAuthenticatingProxy bool `yaml:"behind_authenticating_proxy"`
}

// Load decodes a single strict YAML document and verifies every runtime
// dependency needed for fail-fast service startup.
func Load(path string) (Config, error) {
	return load(path, unix.Access)
}

func load(path string, access func(string, uint32) error) (Config, error) {
	if strings.TrimSpace(path) == "" {
		return Config{}, errors.New("config path is required")
	}

	f, err := os.Open(path)
	if err != nil {
		return Config{}, fmt.Errorf("open config %q: %w", path, err)
	}
	defer f.Close()

	decoder := yaml.NewDecoder(f)
	decoder.KnownFields(true)
	var raw rawConfig
	if err := decoder.Decode(&raw); err != nil {
		return Config{}, fmt.Errorf("decode config %q: %w", path, err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		if err == nil {
			return Config{}, errors.New("config must contain exactly one YAML document")
		}
		return Config{}, fmt.Errorf("decode trailing config document: %w", err)
	}

	return validate(raw, access)
}

func validate(raw rawConfig, access func(string, uint32) error) (Config, error) {
	var problems []string
	requireText := func(name, value string) {
		if strings.TrimSpace(value) == "" {
			problems = append(problems, name+" is required")
		}
	}

	requireText("listen_address", raw.ListenAddress)
	if raw.ListenAddress != "" {
		_, port, err := net.SplitHostPort(raw.ListenAddress)
		if err != nil {
			problems = append(problems, "listen_address must be a host:port listener")
		} else {
			number, numberErr := strconv.Atoi(port)
			if numberErr != nil || number < 1 || number > 65535 {
				problems = append(problems, "listen_address port must be between 1 and 65535")
			}
			if !IsLoopbackListener(raw.ListenAddress) && !raw.BehindAuthenticatingProxy {
				problems = append(problems, "listen_address must be a loopback address (127.0.0.1, ::1 or localhost) "+
					"because GitViewer has no login of its own; to listen elsewhere, put an authenticating "+
					"reverse proxy in front of it and set behind_authenticating_proxy: true")
			}
		}
	}
	requireText("database_path", raw.DatabasePath)
	if raw.RepositoryRoots == nil || len(*raw.RepositoryRoots) == 0 {
		problems = append(problems, "repository_roots must contain at least one root")
	}
	if raw.Exclusions == nil {
		problems = append(problems, "exclusions is required; use [] when none are desired")
	}

	parseDuration := func(name, value string) time.Duration {
		requireText(name, value)
		if strings.TrimSpace(value) == "" {
			return 0
		}
		d, err := time.ParseDuration(value)
		if err != nil || d <= 0 {
			problems = append(problems, name+" must be a positive Go duration")
			return 0
		}
		return d
	}

	fullScan := parseDuration("full_scan_interval", raw.FullScanInterval)
	dashboardRefresh := parseDuration("dashboard_status_refresh_interval", raw.DashboardStatusRefreshInterval)
	activeDebounce := parseDuration("active_repository_refresh_debounce", raw.ActiveRepositoryRefreshDebounce)
	gitTimeout := parseDuration("git_operation_timeout", raw.GitOperationTimeout)
	retention := parseDuration("operation_log_retention", raw.OperationLogRetention)
	if raw.MaximumDiffBytes <= 0 {
		problems = append(problems, "maximum_diff_bytes must be positive")
	}
	if raw.MaximumDiffLines <= 0 {
		problems = append(problems, "maximum_diff_lines must be positive")
	}
	if raw.MaximumFileViewBytes <= 0 {
		problems = append(problems, "maximum_file_view_bytes must be positive")
	}
	if len(raw.TrustedProxy.Hosts) == 0 {
		problems = append(problems, "trusted_proxy.hosts must contain at least one host")
	}
	if len(raw.TrustedProxy.Origins) == 0 {
		problems = append(problems, "trusted_proxy.origins must contain at least one origin")
	}

	home := os.Getenv("HOME")
	if strings.TrimSpace(home) == "" {
		problems = append(problems, "HOME is unavailable")
	} else if info, err := os.Stat(home); err != nil || !info.IsDir() {
		problems = append(problems, "HOME does not name an accessible directory")
	}

	gitExecutable, err := exec.LookPath("git")
	if err != nil {
		problems = append(problems, "Git executable is unavailable on PATH")
	}

	if raw.DatabasePath != "" {
		if !filepath.IsAbs(raw.DatabasePath) {
			problems = append(problems, "database_path must be absolute")
		} else if info, err := os.Stat(filepath.Dir(raw.DatabasePath)); err != nil || !info.IsDir() {
			problems = append(problems, "database_path parent directory is unavailable")
		}
	}

	seenRootIDs := make(map[string]struct{})
	seenRootPaths := make(map[string]string)
	rootPaths := make(map[string]string)
	if raw.RepositoryRoots != nil {
		for i := range *raw.RepositoryRoots {
			root := &(*raw.RepositoryRoots)[i]
			requireText(fmt.Sprintf("repository_roots[%d].id", i), root.ID)
			requireText(fmt.Sprintf("repository_roots[%d].name", i), root.Name)
			requireText(fmt.Sprintf("repository_roots[%d].path", i), root.Path)
			if _, exists := seenRootIDs[root.ID]; exists {
				problems = append(problems, fmt.Sprintf("repository_roots[%d].id must be unique", i))
			}
			seenRootIDs[root.ID] = struct{}{}
			if root.Path == "" {
				continue
			}
			if !filepath.IsAbs(root.Path) {
				problems = append(problems, fmt.Sprintf("repository_roots[%d].path must be absolute", i))
				continue
			}
			canonical, err := filepath.EvalSymlinks(root.Path)
			if err != nil {
				problems = append(problems, fmt.Sprintf("repository_roots[%d].path is unavailable: %v", i, err))
				continue
			}
			info, err := os.Stat(canonical)
			if err != nil || !info.IsDir() {
				problems = append(problems, fmt.Sprintf("repository_roots[%d].path must be an accessible directory", i))
				continue
			}
			if err := access(canonical, unix.R_OK|unix.W_OK|unix.X_OK); err != nil {
				problems = append(problems, fmt.Sprintf("repository_roots[%d].path must be readable, writable, and searchable by the runtime user", i))
				continue
			}
			root.Path = filepath.Clean(canonical)
			if existingID, exists := seenRootPaths[root.Path]; exists && existingID != root.ID {
				problems = append(problems, fmt.Sprintf(
					"repository root IDs %q and %q resolve to the same canonical path %q",
					existingID, root.ID, root.Path,
				))
			} else {
				seenRootPaths[root.Path] = root.ID
			}
			rootPaths[root.ID] = root.Path
		}
	}
	if raw.Exclusions != nil {
		for index := range *raw.Exclusions {
			exclusion := &(*raw.Exclusions)[index]
			requireText(fmt.Sprintf("exclusions[%d].root_id", index), exclusion.RootID)
			requireText(fmt.Sprintf("exclusions[%d].path", index), exclusion.Path)
			requireText(fmt.Sprintf("exclusions[%d].reason", index), exclusion.Reason)
			rootPath, exists := rootPaths[exclusion.RootID]
			if exclusion.RootID != "" && !exists {
				problems = append(problems, fmt.Sprintf("exclusions[%d].root_id must name a configured root", index))
				continue
			}
			if exclusion.Path == "" || !exists {
				continue
			}
			candidate := exclusion.Path
			if !filepath.IsAbs(candidate) {
				candidate = filepath.Join(rootPath, candidate)
			}
			candidate = filepath.Clean(candidate)
			relative, err := filepath.Rel(rootPath, candidate)
			if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
				problems = append(problems, fmt.Sprintf("exclusions[%d].path must remain inside its configured root", index))
			} else if relative == "." {
				problems = append(problems, fmt.Sprintf("exclusions[%d].path must name a subpath within its configured root, not the root itself", index))
			}
		}
	}

	if len(problems) > 0 {
		return Config{}, fmt.Errorf("invalid configuration: %s", strings.Join(problems, "; "))
	}

	exclusions := []Exclusion{}
	if raw.Exclusions != nil {
		exclusions = append(exclusions, (*raw.Exclusions)...)
	}

	return Config{
		ListenAddress:                   raw.ListenAddress,
		DatabasePath:                    filepath.Clean(raw.DatabasePath),
		RepositoryRoots:                 append([]Root(nil), (*raw.RepositoryRoots)...),
		Exclusions:                      exclusions,
		FullScanInterval:                fullScan,
		DashboardStatusRefreshInterval:  dashboardRefresh,
		ActiveRepositoryRefreshDebounce: activeDebounce,
		GitOperationTimeout:             gitTimeout,
		MaximumDiffBytes:                raw.MaximumDiffBytes,
		MaximumDiffLines:                raw.MaximumDiffLines,
		MaximumFileViewBytes:            raw.MaximumFileViewBytes,
		OperationLogRetention:           retention,
		TrustedProxy:                    raw.TrustedProxy,
		BehindAuthenticatingProxy:       raw.BehindAuthenticatingProxy,
		GitExecutable:                   gitExecutable,
		HomeDirectory:                   filepath.Clean(home),
	}, nil
}

// IsLoopbackListener reports whether a host:port listener only accepts
// connections from the local machine: a loopback IP literal (127.0.0.0/8 or
// ::1) or the name "localhost". An empty host listens on every interface, and
// any other name may resolve to a routable address, so neither counts.
func IsLoopbackListener(listenAddress string) bool {
	host, _, err := net.SplitHostPort(listenAddress)
	if err != nil {
		return false
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
