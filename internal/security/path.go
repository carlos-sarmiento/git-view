package security

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

var (
	ErrPathEscape   = errors.New("path escapes repository root")
	ErrPathNotFound = errors.New("path does not exist")
)

// ResolveExisting returns the canonical path for an existing repository entry
// only when it remains inside the canonical working tree. Symlinks may exist,
// but they cannot be used to read outside the repository.
func ResolveExisting(root, requested string) (string, error) {
	if strings.IndexByte(requested, 0) >= 0 {
		return "", fmt.Errorf("invalid path: contains NUL")
	}
	if filepath.IsAbs(requested) {
		return "", ErrPathEscape
	}

	canonicalRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", fmt.Errorf("canonicalize repository root: %w", err)
	}
	candidate := filepath.Join(canonicalRoot, filepath.Clean(requested))
	canonicalCandidate, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		if os.IsNotExist(err) {
			return "", fmt.Errorf("%w: %w", ErrPathNotFound, err)
		}
		return "", fmt.Errorf("canonicalize requested path: %w", err)
	}
	if !contains(canonicalRoot, canonicalCandidate) {
		return "", ErrPathEscape
	}
	return canonicalCandidate, nil
}

// Contains reports whether candidate is root itself or a descendant. Both
// inputs must already be canonical absolute paths.
func Contains(root, candidate string) bool {
	return contains(filepath.Clean(root), filepath.Clean(candidate))
}

func contains(root, candidate string) bool {
	rel, err := filepath.Rel(root, candidate)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}
