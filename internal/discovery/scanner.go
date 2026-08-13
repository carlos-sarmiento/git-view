package discovery

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/carlos-sarmiento/git-view/internal/config"
	"github.com/carlos-sarmiento/git-view/internal/repository"
)

type Inspector interface {
	Inspect(ctx context.Context, candidate, rootID string) (repository.Repository, error)
}

type Scanner struct {
	Inspector   Inspector
	Concurrency int
	Now         func() time.Time
}

type Skip struct {
	RootID   string `json:"rootId"`
	Path     string `json:"path"`
	Category string `json:"category"`
	Reason   string `json:"reason"`
}

type ScanError struct {
	RootID string `json:"rootId"`
	Path   string `json:"path"`
	Error  string `json:"error"`
}

type Report struct {
	ID                  string                  `json:"id"`
	StartedAt           time.Time               `json:"startedAt"`
	CompletedAt         time.Time               `json:"completedAt"`
	RootsScanned        []string                `json:"rootsScanned"`
	IncompleteRoots     []string                `json:"incompleteRoots,omitempty"`
	DirectoriesVisited  int64                   `json:"directoriesVisited"`
	CandidatesValidated int64                   `json:"candidatesValidated"`
	Repositories        []repository.Repository `json:"repositories"`
	Excluded            []Skip                  `json:"excluded"`
	Errors              []ScanError             `json:"errors"`
	Cancelled           bool                    `json:"cancelled"`
}

type candidate struct {
	rootID string
	path   string
}

func (s Scanner) Scan(ctx context.Context, roots []config.Root, exclusions []config.Exclusion) (Report, error) {
	if s.Inspector == nil {
		return Report{}, errors.New("discovery inspector is required")
	}
	now := time.Now
	if s.Now != nil {
		now = s.Now
	}
	started := now().UTC()
	report := Report{ID: fmt.Sprintf("scan_%d", started.UnixNano()), StartedAt: started}
	var reportMu sync.Mutex
	incompleteRoots := make(map[string]struct{})
	recordError := func(scanError ScanError) {
		reportMu.Lock()
		report.Errors = append(report.Errors, scanError)
		incompleteRoots[scanError.RootID] = struct{}{}
		reportMu.Unlock()
	}

	concurrency := s.Concurrency
	if concurrency <= 0 {
		concurrency = 8
	}
	jobs := make(chan candidate)
	type inspected struct {
		repo repository.Repository
		err  ScanError
	}
	results := make(chan inspected)
	var workers sync.WaitGroup
	for range concurrency {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for job := range jobs {
				atomic.AddInt64(&report.CandidatesValidated, 1)
				repo, err := s.Inspector.Inspect(ctx, job.path, job.rootID)
				if err != nil {
					results <- inspected{err: ScanError{RootID: job.rootID, Path: job.path, Error: err.Error()}}
					continue
				}
				results <- inspected{repo: repo}
			}
		}()
	}
	go func() {
		workers.Wait()
		close(results)
	}()

	walkDone := make(chan struct{})
	go func() {
		defer close(walkDone)
		defer close(jobs)
		for _, root := range roots {
			if ctx.Err() != nil {
				return
			}
			reportMu.Lock()
			report.RootsScanned = append(report.RootsScanned, root.ID)
			reportMu.Unlock()
			rules := rulesForRoot(root, exclusions)
			canonicalRoot, canonicalRootErr := filepath.EvalSymlinks(root.Path)
			if canonicalRootErr != nil {
				canonicalRoot = filepath.Clean(root.Path)
			}
			walkErr := filepath.WalkDir(root.Path, func(path string, entry fs.DirEntry, walkErr error) error {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				if walkErr != nil {
					recordError(ScanError{RootID: root.ID, Path: path, Error: walkErr.Error()})
					if entry != nil && entry.IsDir() {
						return filepath.SkipDir
					}
					return nil
				}
				if path != root.Path {
					if rule, excluded := matchRule(path, rules); excluded {
						reportMu.Lock()
						report.Excluded = append(report.Excluded, Skip{RootID: root.ID, Path: path, Category: "excluded", Reason: rule.reason})
						reportMu.Unlock()
						if entry.IsDir() {
							return filepath.SkipDir
						}
						return nil
					}
				}
				if entry.Type()&fs.ModeSymlink != 0 {
					reason := symlinkSkipReason(path, canonicalRoot)
					reportMu.Lock()
					report.Excluded = append(report.Excluded, Skip{RootID: root.ID, Path: path, Category: "symlink", Reason: reason})
					reportMu.Unlock()
					return nil
				}
				if reason, managed := managedDirectoryReason(path, entry); managed {
					reportMu.Lock()
					report.Excluded = append(report.Excluded, Skip{
						RootID: root.ID, Path: path, Category: "excluded", Reason: reason,
					})
					reportMu.Unlock()
					return filepath.SkipDir
				}
				if entry.IsDir() {
					atomic.AddInt64(&report.DirectoriesVisited, 1)
				}
				if entry.Name() != ".git" {
					return nil
				}
				candidatePath := filepath.Dir(path)
				select {
				case jobs <- candidate{rootID: root.ID, path: candidatePath}:
				case <-ctx.Done():
					return ctx.Err()
				}
				reportMu.Lock()
				report.Excluded = append(report.Excluded, Skip{
					RootID: root.ID, Path: path, Category: "git-directory",
					Reason: "Git metadata entry is not traversed",
				})
				reportMu.Unlock()
				if entry.IsDir() {
					return filepath.SkipDir
				}
				return nil
			})
			if walkErr != nil && !errors.Is(walkErr, context.Canceled) && !errors.Is(walkErr, context.DeadlineExceeded) {
				recordError(ScanError{RootID: root.ID, Path: root.Path, Error: walkErr.Error()})
			}
		}
	}()

	seen := make(map[string]struct{})
	for result := range results {
		if result.err.Error != "" {
			recordError(result.err)
			continue
		}
		if _, exists := seen[result.repo.ID]; exists {
			continue
		}
		seen[result.repo.ID] = struct{}{}
		report.Repositories = append(report.Repositories, result.repo)
	}
	<-walkDone
	report.Cancelled = ctx.Err() != nil
	report.CompletedAt = now().UTC()
	for rootID := range incompleteRoots {
		report.IncompleteRoots = append(report.IncompleteRoots, rootID)
	}
	sort.Strings(report.IncompleteRoots)
	sort.Slice(report.Repositories, func(i, j int) bool {
		return report.Repositories[i].WorktreePath < report.Repositories[j].WorktreePath
	})
	sort.Slice(report.Excluded, func(i, j int) bool { return report.Excluded[i].Path < report.Excluded[j].Path })
	return report, ctx.Err()
}

// RootComplete reports whether traversal and repository inspection completed
// without an error for one requested root.
func (r Report) RootComplete(rootID string) bool {
	for _, incomplete := range r.IncompleteRoots {
		if incomplete == rootID {
			return false
		}
	}
	return true
}

func symlinkSkipReason(path, canonicalRoot string) string {
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "symlink not followed: target is unavailable"
	}
	relative, err := filepath.Rel(canonicalRoot, target)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "symlink not followed: target escapes configured root"
	}
	return "symlink not followed"
}

func managedDirectoryReason(path string, entry fs.DirEntry) (string, bool) {
	if !entry.IsDir() {
		return "", false
	}

	name := entry.Name()
	switch name {
	case "node_modules":
		return "built-in exclusion: JavaScript/TypeScript dependency directory", true
	case ".venv", "venv", ".tox", ".nox":
		return "built-in exclusion: Python managed environment directory", true
	case "__pycache__", ".mypy_cache", ".pytest_cache", ".ruff_cache":
		return "built-in exclusion: Python generated cache directory", true
	case "vcpkg_installed":
		return "built-in exclusion: C/C++ vcpkg dependency directory", true
	case "vendor":
		if directoryHasNamedFile(filepath.Dir(path), "go.mod", "go.work") {
			return "built-in exclusion: Go vendored dependency directory", true
		}
	case "target":
		if directoryHasNamedFile(filepath.Dir(path), "Cargo.toml") {
			return "built-in exclusion: Rust build and dependency directory", true
		}
	case "bin", "obj":
		if directoryHasFileSuffix(filepath.Dir(path), ".csproj", ".fsproj", ".vbproj") {
			return "built-in exclusion: .NET generated build directory", true
		}
	case "packages":
		if directoryHasFileSuffix(filepath.Dir(path), ".sln", ".slnx") {
			return "built-in exclusion: .NET managed package directory", true
		}
	case "build", "out", "_deps":
		if directoryHasNamedFile(filepath.Dir(path), "CMakeLists.txt", "meson.build", "Makefile", "makefile", "configure", "configure.ac") {
			return "built-in exclusion: C/C++ generated build directory", true
		}
	default:
		if strings.HasPrefix(name, "cmake-build-") {
			return "built-in exclusion: C/C++ CMake build directory", true
		}
	}
	return "", false
}

func directoryHasNamedFile(directory string, names ...string) bool {
	for _, name := range names {
		info, err := os.Stat(filepath.Join(directory, name))
		if err == nil && !info.IsDir() {
			return true
		}
	}
	return false
}

func directoryHasFileSuffix(directory string, suffixes ...string) bool {
	entries, err := os.ReadDir(directory)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		for _, suffix := range suffixes {
			if strings.HasSuffix(strings.ToLower(entry.Name()), suffix) {
				return true
			}
		}
	}
	return false
}

// Register validates one exact working-tree path under a configured root.
func (s Scanner) Register(ctx context.Context, root config.Root, path string) (repository.Repository, error) {
	canonicalRoot, err := filepath.EvalSymlinks(root.Path)
	if err != nil {
		return repository.Repository{}, fmt.Errorf("canonicalize root: %w", err)
	}
	canonicalPath, err := filepath.EvalSymlinks(path)
	if err != nil {
		return repository.Repository{}, fmt.Errorf("canonicalize repository path: %w", err)
	}
	rel, err := filepath.Rel(canonicalRoot, canonicalPath)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return repository.Repository{}, fmt.Errorf("repository path is outside configured root")
	}
	return s.Inspector.Inspect(ctx, canonicalPath, root.ID)
}

type exclusionRule struct {
	path   string
	reason string
}

func rulesForRoot(root config.Root, exclusions []config.Exclusion) []exclusionRule {
	rules := make([]exclusionRule, 0)
	for _, exclusion := range exclusions {
		if exclusion.RootID != root.ID {
			continue
		}
		path := exclusion.Path
		if !filepath.IsAbs(path) {
			path = filepath.Join(root.Path, path)
		}
		rules = append(rules, exclusionRule{path: filepath.Clean(path), reason: exclusion.Reason})
	}
	return rules
}

func matchRule(path string, rules []exclusionRule) (exclusionRule, bool) {
	for _, rule := range rules {
		rel, err := filepath.Rel(rule.path, path)
		if err == nil && (rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))) {
			return rule, true
		}
	}
	return exclusionRule{}, false
}
