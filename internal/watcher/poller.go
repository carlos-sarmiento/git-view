package watcher

import (
	"context"
	"encoding/binary"
	"errors"
	"hash/fnv"
	"io/fs"
	"path/filepath"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

type Invalidation struct {
	RepositoryID string    `json:"repositoryId"`
	At           time.Time `json:"at"`
	Reason       string    `json:"reason"`
}

// Poller is the correctness fallback for filesystems where native watch
// delivery is unavailable or overflows. It intentionally fingerprints Git
// control files plus working-tree metadata rather than treating events as Git
// state themselves.
type Poller struct {
	Interval time.Duration
	mu       sync.Mutex
	active   map[string]watch
	nextID   atomic.Uint64
}

type watch struct {
	id     uint64
	cancel context.CancelFunc
}

func NewPoller(interval time.Duration) *Poller {
	if interval <= 0 {
		interval = time.Second
	}
	return &Poller{Interval: interval, active: make(map[string]watch)}
}

func (p *Poller) Watch(parent context.Context, repositoryID, worktreePath, gitDir string, notify func(Invalidation)) error {
	return p.WatchShared(parent, repositoryID, worktreePath, gitDir, gitDir, notify)
}

// WatchShared fingerprints both the worktree-specific Git directory and the
// common Git directory so shared ref updates in linked worktrees are visible.
func (p *Poller) WatchShared(parent context.Context, repositoryID, worktreePath, gitDir, commonGitDir string, notify func(Invalidation)) error {
	if repositoryID == "" || worktreePath == "" || gitDir == "" || commonGitDir == "" || notify == nil {
		return errors.New("repository ID, worktree path, Git directory, and callback are required")
	}
	ctx, cancel := context.WithCancel(parent)
	id := p.nextID.Add(1)
	p.mu.Lock()
	if existing, ok := p.active[repositoryID]; ok {
		existing.cancel()
	}
	p.active[repositoryID] = watch{id: id, cancel: cancel}
	p.mu.Unlock()

	initial, _ := fingerprint(worktreePath, gitDir, commonGitDir)
	go func() {
		ticker := time.NewTicker(p.Interval)
		defer ticker.Stop()
		defer func() {
			p.mu.Lock()
			if current, ok := p.active[repositoryID]; ok && current.id == id {
				delete(p.active, repositoryID)
			}
			p.mu.Unlock()
		}()
		last := initial
		for {
			select {
			case <-ctx.Done():
				return
			case at := <-ticker.C:
				current, err := fingerprint(worktreePath, gitDir, commonGitDir)
				if err != nil {
					notify(Invalidation{RepositoryID: repositoryID, At: at.UTC(), Reason: "poll_error"})
					continue
				}
				if current != last {
					last = current
					notify(Invalidation{RepositoryID: repositoryID, At: at.UTC(), Reason: "filesystem_change"})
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

func fingerprint(worktreePath string, gitDirectories ...string) (uint64, error) {
	hash := fnv.New64a()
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
	if err := filepath.WalkDir(worktreePath, writeEntry); err != nil {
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
