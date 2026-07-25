package repository

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/carlos-sarmiento/git-view/internal/gitexec"
)

var identityArgs = []string{
	"rev-parse",
	"--show-toplevel",
	"--absolute-git-dir",
	"--git-common-dir",
	"--is-bare-repository",
}

type IdentityInspector struct {
	Runner *gitexec.Runner
	Now    func() time.Time
}

func (i IdentityInspector) Inspect(ctx context.Context, candidate, rootID string) (Repository, error) {
	if i.Runner == nil {
		return Repository{}, fmt.Errorf("inspect repository identity: nil Git runner")
	}

	result, err := i.Runner.Run(ctx, gitexec.Request{
		Category:   gitexec.CategoryIdentity,
		Repository: candidate,
		Dir:        candidate,
		Args:       identityArgs,
	})
	if err != nil {
		return Repository{}, err
	}

	repo, err := ParseIdentity(result.Stdout, candidate, rootID)
	if err != nil {
		return Repository{}, fmt.Errorf("parse repository identity for %q: %w", candidate, err)
	}
	now := time.Now().UTC()
	if i.Now != nil {
		now = i.Now().UTC()
	}
	repo.DiscoveredAt = now
	repo.LastSeenAt = now

	worktrees, listErr := i.Runner.Run(ctx, gitexec.Request{
		Category:   gitexec.CategoryWorktrees,
		Repository: repo.ID,
		Dir:        repo.WorktreePath,
		Args:       []string{"worktree", "list", "--porcelain", "-z"},
	})
	if listErr != nil {
		return Repository{}, listErr
	}
	entries, parseErr := ParseWorktreeList(worktrees.Stdout)
	if parseErr != nil {
		return Repository{}, fmt.Errorf("parse worktree list for %q: %w", candidate, parseErr)
	}
	if len(entries) > 0 {
		mainPath, canonicalErr := canonicalPath(entries[0].Path, "main worktree")
		if canonicalErr != nil {
			return Repository{}, canonicalErr
		}
		repo.Worktree.MainWorktree = mainPath
		repo.Worktree.IsLinked = mainPath != repo.WorktreePath
	}

	return repo, nil
}

func ParseIdentity(raw []byte, candidate, rootID string) (Repository, error) {
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 4 {
		return Repository{}, fmt.Errorf("expected 4 rev-parse fields, got %d", len(lines))
	}
	if strings.TrimSpace(lines[3]) != "false" {
		return Repository{}, fmt.Errorf("bare repositories are not working trees")
	}

	worktree, err := canonicalPath(lines[0], "worktree")
	if err != nil {
		return Repository{}, err
	}
	gitDir, err := canonicalPath(resolveGitPath(lines[1], candidate), "Git directory")
	if err != nil {
		return Repository{}, err
	}
	commonGitDir, err := canonicalPath(resolveGitPath(lines[2], worktree), "common Git directory")
	if err != nil {
		return Repository{}, err
	}

	return Repository{
		ID:           IDForWorktree(worktree),
		WorktreePath: worktree,
		GitDir:       gitDir,
		CommonGitDir: commonGitDir,
		RootID:       rootID,
		DisplayName:  filepath.Base(worktree),
		Worktree: WorktreeRelationship{
			MainWorktree: worktree,
		},
	}, nil
}

func IDForWorktree(canonicalWorktree string) string {
	digest := sha256.Sum256([]byte(canonicalWorktree))
	return "repo_" + hex.EncodeToString(digest[:])
}

func canonicalPath(path, label string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("resolve %s path: %w", label, err)
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", fmt.Errorf("canonicalize %s path %q: %w", label, abs, err)
	}
	return filepath.Clean(real), nil
}

func resolveGitPath(path, base string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(base, path)
}

type WorktreeEntry struct {
	Path     string
	HEAD     string
	Branch   string
	Detached bool
	Bare     bool
	Locked   string
	Prunable string
}

func ParseWorktreeList(raw []byte) ([]WorktreeEntry, error) {
	parts := strings.Split(string(raw), "\x00")
	entries := make([]WorktreeEntry, 0)
	var current *WorktreeEntry
	for _, part := range parts {
		if part == "" {
			if current != nil {
				entries = append(entries, *current)
				current = nil
			}
			continue
		}
		key, value, _ := strings.Cut(part, " ")
		if key == "worktree" {
			if current != nil {
				return nil, fmt.Errorf("worktree record missing separator")
			}
			if value == "" {
				return nil, fmt.Errorf("worktree record has empty path")
			}
			current = &WorktreeEntry{Path: value}
			continue
		}
		if current == nil {
			return nil, fmt.Errorf("worktree field %q appeared before worktree path", key)
		}
		switch key {
		case "HEAD":
			current.HEAD = value
		case "branch":
			current.Branch = value
		case "detached":
			current.Detached = true
		case "bare":
			current.Bare = true
		case "locked":
			current.Locked = value
		case "prunable":
			current.Prunable = value
		}
	}
	if current != nil {
		entries = append(entries, *current)
	}
	return entries, nil
}
