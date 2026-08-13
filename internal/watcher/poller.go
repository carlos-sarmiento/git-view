package watcher

import (
	"context"
	"encoding/binary"
	"errors"
	"hash/fnv"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/fsnotify/fsnotify"
)

type Invalidation struct {
	RepositoryID string    `json:"repositoryId"`
	At           time.Time `json:"at"`
	Reason       string    `json:"reason"`
}

const defaultFallbackInterval = 15 * time.Second

// Poller uses native filesystem notifications for responsive updates and a
// slower metadata fingerprint as a correctness fallback. Filesystem events are
// only invalidation hints; callers still read authoritative state from Git.
//
// The type name is retained for compatibility with existing diagnostics and
// server wiring.
type Poller struct {
	Interval         time.Duration
	FallbackInterval time.Duration
	mu               sync.Mutex
	active           map[string]watch
	nextID           atomic.Uint64
}

type watch struct {
	id     uint64
	cancel context.CancelFunc
}

func NewPoller(interval time.Duration) *Poller {
	if interval <= 0 {
		interval = time.Second
	}
	return &Poller{
		Interval:         interval,
		FallbackInterval: defaultFallbackInterval,
		active:           make(map[string]watch),
	}
}

func (p *Poller) Watch(parent context.Context, repositoryID, worktreePath, gitDir string, notify func(Invalidation)) error {
	return p.WatchShared(parent, repositoryID, worktreePath, gitDir, gitDir, notify)
}

// WatchShared observes both the worktree-specific Git directory and the common
// Git directory so index changes and shared ref updates in linked worktrees are
// visible.
func (p *Poller) WatchShared(parent context.Context, repositoryID, worktreePath, gitDir, commonGitDir string, notify func(Invalidation)) error {
	if repositoryID == "" || worktreePath == "" || gitDir == "" || commonGitDir == "" || notify == nil {
		return errors.New("repository ID, worktree path, Git directory, and callback are required")
	}

	native, nativeErr := fsnotify.NewBufferedWatcher(4096)
	var budget *watchBudget
	if nativeErr == nil {
		budget = &watchBudget{native: native, max: maxNativeWatches}
		if err := addRepositoryWatches(budget, worktreePath, gitDir, commonGitDir); err != nil {
			_ = native.Close()
			native = nil
			budget = nil
			nativeErr = err
		}
	}
	initial, initialErr := fingerprint(worktreePath, gitDir, commonGitDir)

	ctx, cancel := context.WithCancel(parent)
	id := p.nextID.Add(1)
	p.mu.Lock()
	if existing, ok := p.active[repositoryID]; ok {
		existing.cancel()
	}
	p.active[repositoryID] = watch{id: id, cancel: cancel}
	p.mu.Unlock()

	go func() {
		fallbackInterval := p.FallbackInterval
		if fallbackInterval <= 0 {
			fallbackInterval = defaultFallbackInterval
		}
		fallback := time.NewTicker(fallbackInterval)
		defer fallback.Stop()
		if native != nil {
			defer native.Close()
		}
		defer func() {
			p.mu.Lock()
			if current, ok := p.active[repositoryID]; ok && current.id == id {
				delete(p.active, repositoryID)
			}
			p.mu.Unlock()
		}()

		last := initial
		haveFingerprint := initialErr == nil
		var events <-chan fsnotify.Event
		var watchErrors <-chan error
		if native != nil {
			events = native.Events
			watchErrors = native.Errors
		}

		var debounce *time.Timer
		var debounceC <-chan time.Time
		pendingReason := ""
		var pendingStarted time.Time
		schedule := func(reason string) {
			now := time.Now()
			if debounceC == nil {
				pendingReason = reason
				pendingStarted = now
			} else if reason == "watch_error" {
				pendingReason = reason
			}
			deadline := now.Add(p.Interval)
			maximumWindow := time.Second
			if p.Interval > maximumWindow {
				maximumWindow = p.Interval
			}
			maximumDeadline := pendingStarted.Add(maximumWindow)
			if deadline.After(maximumDeadline) {
				deadline = maximumDeadline
			}
			delay := time.Until(deadline)
			if delay < 0 {
				delay = 0
			}
			if debounce == nil {
				debounce = time.NewTimer(delay)
			} else {
				if !debounce.Stop() {
					select {
					case <-debounce.C:
					default:
					}
				}
				debounce.Reset(delay)
			}
			debounceC = debounce.C
		}
		defer func() {
			if debounce != nil {
				debounce.Stop()
			}
		}()
		if nativeErr != nil {
			// Surface degraded native delivery while retaining the periodic
			// fingerprint as a correctness path.
			schedule("watch_error")
		}
		handleEvent := func(event fsnotify.Event) bool {
			if event.Op&(fsnotify.Create|fsnotify.Write|fsnotify.Remove|fsnotify.Rename) == 0 {
				return false
			}
			if budget != nil && event.Op&fsnotify.Create != 0 && shouldWatchCreatedDirectory(event.Name, worktreePath) {
				if info, err := os.Stat(event.Name); err == nil && info.IsDir() {
					_ = addWatchTree(budget, event.Name, true, newWorktreeRelevance(worktreePath))
				}
			}
			return true
		}

		for {
			select {
			case <-ctx.Done():
				return
			case event, ok := <-events:
				if !ok {
					events = nil
					schedule("watch_error")
					continue
				}
				if handleEvent(event) {
					schedule("filesystem_change")
				}
			case _, ok := <-watchErrors:
				if !ok {
					watchErrors = nil
					continue
				}
				schedule("watch_error")
			case at := <-debounceC:
				// A timer and buffered native events can become ready together.
				// Drain those already-delivered events before notifying so select
				// scheduling cannot split one filesystem burst into duplicates.
				deferredReason := pendingReason
				deferred := false
			drain:
				for {
					select {
					case event, ok := <-events:
						if !ok {
							events = nil
							deferredReason = "watch_error"
							deferred = true
							continue
						}
						if handleEvent(event) {
							deferred = true
						}
					case _, ok := <-watchErrors:
						if !ok {
							watchErrors = nil
							continue
						}
						deferredReason = "watch_error"
						deferred = true
					default:
						break drain
					}
				}
				if deferred {
					schedule(deferredReason)
					continue
				}
				debounceC = nil
				debounce = nil
				notify(Invalidation{RepositoryID: repositoryID, At: at.UTC(), Reason: pendingReason})
				pendingReason = ""
				pendingStarted = time.Time{}
			case at := <-fallback.C:
				current, err := fingerprint(worktreePath, gitDir, commonGitDir)
				if err != nil {
					notify(Invalidation{RepositoryID: repositoryID, At: at.UTC(), Reason: "poll_error"})
					continue
				}
				if !haveFingerprint {
					last = current
					haveFingerprint = true
					continue
				}
				if current != last {
					last = current
					notify(Invalidation{RepositoryID: repositoryID, At: at.UTC(), Reason: "polling_fallback"})
				}
			}
		}
	}()
	return nil
}

func (p *Poller) Stop(repositoryID string) {
	p.mu.Lock()
	if active, ok := p.active[repositoryID]; ok {
		active.cancel()
		delete(p.active, repositoryID)
	}
	p.mu.Unlock()
}

func (p *Poller) Close() {
	p.mu.Lock()
	for id, active := range p.active {
		active.cancel()
		delete(p.active, id)
	}
	p.mu.Unlock()
}

func (p *Poller) ActiveCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.active)
}

var genericWorktreeDirectories = map[string]struct{}{
	"node_modules":    {},
	".pnpm-store":     {},
	".yarn":           {},
	".venv":           {},
	"venv":            {},
	".tox":            {},
	".nox":            {},
	"__pycache__":     {},
	".mypy_cache":     {},
	".pytest_cache":   {},
	".ruff_cache":     {},
	"target":          {},
	"vendor":          {},
	"bin":             {},
	"obj":             {},
	"packages":        {},
	"build":           {},
	"out":             {},
	"_deps":           {},
	"vcpkg_installed": {},
}

func isGenericWorktreeDirectory(name string) bool {
	if _, candidate := genericWorktreeDirectories[name]; candidate {
		return true
	}
	return strings.HasPrefix(name, "cmake-build-")
}

// worktreeRelevance uses Git's index and ignore rules to decide whether a
// generically named directory is safe to prune. If either inspection cannot be
// completed, the directory is included so watcher correctness fails open.
type worktreeRelevance struct {
	worktree           string
	trackedDirectories map[string]struct{}
	trackedKnown       bool
	ignored            map[string]ignoreDecision
}

type ignoreDecision struct {
	ignored bool
	known   bool
}

func newWorktreeRelevance(worktree string) *worktreeRelevance {
	relevance := &worktreeRelevance{
		worktree:           worktree,
		trackedDirectories: make(map[string]struct{}),
		ignored:            make(map[string]ignoreDecision),
	}
	output, err := runRelevanceGit(worktree, "ls-files", "-z", "--cached")
	if err != nil {
		return relevance
	}
	relevance.trackedKnown = true
	for _, raw := range strings.Split(string(output), "\x00") {
		path := filepath.Clean(filepath.FromSlash(raw))
		if raw == "" || path == "." || filepath.IsAbs(path) {
			continue
		}
		for current := path; current != "."; current = filepath.Dir(current) {
			relevance.trackedDirectories[filepath.ToSlash(current)] = struct{}{}
		}
	}
	return relevance
}

func runRelevanceGit(worktree string, args ...string) ([]byte, error) {
	command := exec.Command("git", args...)
	command.Dir = worktree
	command.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0", "LC_ALL=C")
	return command.Output()
}

func (r *worktreeRelevance) shouldPrune(path string) bool {
	if r == nil || !r.trackedKnown {
		return false
	}
	relative, err := filepath.Rel(r.worktree, path)
	if err != nil || relative == "." || relative == ".." || filepath.IsAbs(relative) || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return false
	}
	relative = filepath.ToSlash(relative)
	if _, tracked := r.trackedDirectories[relative]; tracked {
		return false
	}
	if decision, cached := r.ignored[relative]; cached {
		return decision.known && decision.ignored
	}
	_, err = runRelevanceGit(r.worktree, "check-ignore", "-q", "--", relative)
	decision := ignoreDecision{known: err == nil, ignored: err == nil}
	if exitErr, ok := err.(*exec.ExitError); ok && exitErr.ExitCode() == 1 {
		decision = ignoreDecision{known: true}
	}
	r.ignored[relative] = decision
	return decision.known && decision.ignored
}

// maxNativeWatches caps the number of native filesystem watches a single
// repository watch may register. A very large worktree would otherwise exhaust
// the process/user inotify limit; once the cap is reached the periodic
// fingerprint remains the correctness path for the unwatched remainder.
const maxNativeWatches = 16384

// watchBudget adds native watches while enforcing an upper bound shared across a
// repository's initial registration and any directories created later.
type watchBudget struct {
	native *fsnotify.Watcher
	max    int
	count  int
}

// add registers path unless the budget is exhausted. It reports whether the cap
// has been reached so tree walks can stop early without failing the whole watch.
func (b *watchBudget) add(path string) (capped bool, err error) {
	if b.count >= b.max {
		return true, nil
	}
	if err := b.native.Add(path); err != nil {
		return false, err
	}
	b.count++
	return b.count >= b.max, nil
}

func addRepositoryWatches(budget *watchBudget, worktreePath, gitDir, commonGitDir string) error {
	if err := addWatchTree(budget, worktreePath, true, newWorktreeRelevance(worktreePath)); err != nil {
		return err
	}
	gitDirectories := []string{gitDir, commonGitDir}
	seen := make(map[string]struct{}, len(gitDirectories))
	for _, directory := range gitDirectories {
		directory = filepath.Clean(directory)
		if _, ok := seen[directory]; ok {
			continue
		}
		seen[directory] = struct{}{}
		if _, err := budget.add(directory); err != nil {
			return err
		}
		for _, relative := range []string{"refs", "rebase-merge", "rebase-apply"} {
			path := filepath.Join(directory, relative)
			if err := addWatchTree(budget, path, false, nil); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
	}
	return nil
}

func addWatchTree(budget *watchBudget, root string, pruneManaged bool, relevance *worktreeRelevance) error {
	return filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() {
			return nil
		}
		if path != root {
			if entry.Name() == ".git" {
				return filepath.SkipDir
			}
			if pruneManaged {
				if isGenericWorktreeDirectory(entry.Name()) && relevance.shouldPrune(path) {
					return filepath.SkipDir
				}
				if repositoryMarkerExists(path) {
					return filepath.SkipDir
				}
			}
		}
		capped, addErr := budget.add(path)
		if addErr != nil {
			return addErr
		}
		if capped {
			return filepath.SkipAll
		}
		return nil
	})
}

func shouldWatchCreatedDirectory(path, worktreePath string) bool {
	relative, err := filepath.Rel(worktreePath, path)
	if err != nil || relative == "." || relative == ".." || filepath.IsAbs(relative) {
		return false
	}
	relevance := newWorktreeRelevance(worktreePath)
	current := worktreePath
	for _, part := range strings.Split(filepath.Clean(relative), string(filepath.Separator)) {
		current = filepath.Join(current, part)
		if part == ".git" {
			return false
		}
		if isGenericWorktreeDirectory(part) && relevance.shouldPrune(current) {
			return false
		}
	}
	return true
}

func repositoryMarkerExists(path string) bool {
	_, err := os.Lstat(filepath.Join(path, ".git"))
	return err == nil
}

func fingerprint(worktreePath string, gitDirectories ...string) (uint64, error) {
	hash := fnv.New64a()
	relevance := newWorktreeRelevance(worktreePath)
	writeEntry := func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		if entry.IsDir() && entry.Name() == ".git" {
			return filepath.SkipDir
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		_, _ = hash.Write([]byte(path))
		var fields [40]byte
		binary.LittleEndian.PutUint64(fields[0:8], uint64(info.ModTime().UnixNano()))
		binary.LittleEndian.PutUint64(fields[8:16], uint64(info.Size()))
		binary.LittleEndian.PutUint64(fields[16:24], uint64(info.Mode()))
		if stat, ok := info.Sys().(*syscall.Stat_t); ok {
			binary.LittleEndian.PutUint64(fields[24:32], uint64(stat.Ctim.Sec))
			binary.LittleEndian.PutUint64(fields[32:40], uint64(stat.Ctim.Nsec))
		}
		_, _ = hash.Write(fields[:])
		return nil
	}
	if err := filepath.WalkDir(worktreePath, func(path string, entry fs.DirEntry, err error) error {
		if err := writeEntry(path, entry, err); err != nil {
			return err
		}
		if path == worktreePath || !entry.IsDir() {
			return nil
		}
		if isGenericWorktreeDirectory(entry.Name()) && relevance.shouldPrune(path) {
			return filepath.SkipDir
		}
		if repositoryMarkerExists(path) {
			return filepath.SkipDir
		}
		return nil
	}); err != nil {
		return 0, err
	}
	seenGitDirectories := make(map[string]struct{}, len(gitDirectories))
	for _, gitDir := range gitDirectories {
		gitDir = filepath.Clean(gitDir)
		if _, seen := seenGitDirectories[gitDir]; seen {
			continue
		}
		seenGitDirectories[gitDir] = struct{}{}
		for _, name := range []string{"HEAD", "index", "MERGE_HEAD", "CHERRY_PICK_HEAD", "REVERT_HEAD", "FETCH_HEAD", "ORIG_HEAD", "packed-refs", "config", "rebase-merge", "rebase-apply", "refs"} {
			path := filepath.Join(gitDir, name)
			if err := filepath.WalkDir(path, func(path string, entry fs.DirEntry, err error) error {
				if errors.Is(err, fs.ErrNotExist) {
					return nil
				}
				return writeEntry(path, entry, err)
			}); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return 0, err
			}
		}
	}
	return hash.Sum64(), nil
}
