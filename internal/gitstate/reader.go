package gitstate

import (
	"context"
	"fmt"

	"github.com/carlos-sarmiento/git-view/internal/gitexec"
	"github.com/carlos-sarmiento/git-view/internal/repository"
)

type Reader struct {
	Runner *gitexec.Runner
}

func (r Reader) Status(ctx context.Context, repo repository.Repository) (repository.RepositoryStatus, error) {
	if r.Runner == nil {
		return repository.RepositoryStatus{}, fmt.Errorf("read status: nil Git runner")
	}
	result, err := r.Runner.Run(ctx, gitexec.Request{
		Category:   gitexec.CategoryStatus,
		Repository: repo.ID,
		Dir:        repo.WorktreePath,
		Args:       []string{"status", "--porcelain=v2", "--branch", "-z", "--untracked-files=all"},
	})
	if err != nil {
		return repository.RepositoryStatus{}, err
	}
	status, err := ParsePorcelainV2(result.Stdout)
	if err != nil {
		return repository.RepositoryStatus{}, fmt.Errorf("parse status for repository %q: %w", repo.ID, err)
	}
	return status, nil
}

// AheadBehind compares HEAD with its configured upstream. A repository with no
// upstream must be represented by the caller as unpublished instead of calling
// this method.
func (r Reader) AheadBehind(ctx context.Context, repo repository.Repository) (ahead, behind int, err error) {
	if r.Runner == nil {
		return 0, 0, fmt.Errorf("read ahead/behind: nil Git runner")
	}
	result, runErr := r.Runner.Run(ctx, gitexec.Request{
		Category:   gitexec.CategoryAheadBehind,
		Repository: repo.ID,
		Dir:        repo.WorktreePath,
		Args:       []string{"rev-list", "--left-right", "--count", "HEAD...@{upstream}"},
	})
	if runErr != nil {
		return 0, 0, runErr
	}
	ahead, behind, parseErr := ParseAheadBehind(result.Stdout)
	if parseErr != nil {
		return 0, 0, fmt.Errorf("parse ahead/behind for repository %q: %w", repo.ID, parseErr)
	}
	return ahead, behind, nil
}
