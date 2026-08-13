package gitservice

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/carlos-sarmiento/git-view/internal/gitexec"
	"github.com/carlos-sarmiento/git-view/internal/operations"
	"github.com/carlos-sarmiento/git-view/internal/repository"
)

type ChangeSelection struct {
	Scope string   `json:"scope"`
	Paths []string `json:"paths,omitempty"`
}

type DiscardRequest struct {
	Mode               string   `json:"mode"`
	Paths              []string `json:"paths"`
	Confirmed          bool     `json:"confirmed"`
	ExpectedStateToken string   `json:"expectedStateToken"`
}

type CommitRequest struct {
	Mode                      string `json:"mode"`
	Summary                   string `json:"summary"`
	Body                      string `json:"body,omitempty"`
	AcknowledgePublishedAmend bool   `json:"acknowledgePublishedAmend,omitempty"`
}

type PullRequest struct {
	Mode string `json:"mode"`
}

type PublishRequest struct {
	Remote         string `json:"remote"`
	UpstreamBranch string `json:"upstreamBranch,omitempty"`
}

type CreateBranchRequest struct {
	Name     string `json:"name"`
	Source   string `json:"source"`
	Checkout bool   `json:"checkout"`
}

type SyncOperations struct {
	Pull operations.Record `json:"pull"`
	Push operations.Record `json:"push"`
}

func (s Service) Stage(repo repository.Repository, selection ChangeSelection) (operations.Record, error) {
	paths, all, err := validateSelection(selection)
	if err != nil {
		return operations.Record{}, err
	}
	args := []string{"add", "-A", "--"}
	if all {
		args = append(args, ".")
	} else {
		args = append(args, paths...)
	}
	return s.EnqueueGit(repo, "stage", args, false, ChangeSelection{Scope: selection.Scope, Paths: paths})
}

func (s Service) Unstage(repo repository.Repository, selection ChangeSelection) (operations.Record, error) {
	paths, all, err := validateSelection(selection)
	if err != nil {
		return operations.Record{}, err
	}
	// Omitting a tree-ish makes reset use HEAD when it exists and the empty
	// tree on an unborn branch, so the same operation safely handles both.
	args := []string{"reset", "--quiet", "--"}
	if all {
		args = append(args, ".")
	} else {
		args = append(args, paths...)
	}
	return s.EnqueueGit(repo, "unstage", args, false, ChangeSelection{Scope: selection.Scope, Paths: paths})
}

func (s Service) DiscardStateToken(ctx context.Context, repo repository.Repository, mode string, paths []string) (string, error) {
	if !validDiscardMode(mode) {
		return "", errors.New("discard mode must be tracked-to-index, tracked-to-head, or delete-untracked")
	}
	validated, err := validatePaths(paths)
	if err != nil {
		return "", err
	}
	args := []string{"status", "--porcelain=v2", "-z", "--untracked-files=all", "--"}
	args = append(args, validated...)
	result, err := s.Runner.Run(ctx, gitexec.Request{
		Category: gitexec.CategoryStatus, Repository: repo.ID, Dir: repo.WorktreePath, Args: args,
	})
	if err != nil {
		return "", err
	}
	digest := sha256.New()
	_, _ = digest.Write([]byte(mode))
	for _, path := range validated {
		_, _ = digest.Write([]byte{0})
		_, _ = digest.Write([]byte(path))
	}
	_, _ = digest.Write([]byte{0})
	_, _ = digest.Write(result.Stdout)
	for _, path := range validated {
		if err := hashDiscardPathState(digest, repo.WorktreePath, path); err != nil {
			return "", err
		}
	}
	return "state_" + base64.RawURLEncoding.EncodeToString(digest.Sum(nil)), nil
}

func (s Service) Discard(ctx context.Context, repo repository.Repository, request DiscardRequest) (operations.Record, error) {
	if !request.Confirmed {
		return operations.Record{}, errors.New("discard requires explicit confirmation")
	}
	paths, err := validatePaths(request.Paths)
	if err != nil {
		return operations.Record{}, err
	}
	wantToken, err := s.DiscardStateToken(ctx, repo, request.Mode, paths)
	if err != nil {
		return operations.Record{}, err
	}
	if request.ExpectedStateToken == "" || request.ExpectedStateToken != wantToken {
		return operations.Record{}, errors.New("repository state changed; refresh the discard preview")
	}

	var args []string
	switch request.Mode {
	case "tracked-to-index":
		args = append([]string{"restore", "--worktree", "--"}, paths...)
	case "tracked-to-head":
		args = append([]string{"restore", "--source=HEAD", "--staged", "--worktree", "--"}, paths...)
	case "delete-untracked":
		args = append([]string{"clean", "-f", "-d", "--"}, paths...)
	default:
		return operations.Record{}, errors.New("discard mode must be tracked-to-index, tracked-to-head, or delete-untracked")
	}
	parameters := DiscardRequest{Mode: request.Mode, Paths: paths, Confirmed: true, ExpectedStateToken: request.ExpectedStateToken}
	if s.Operations == nil || s.Runner == nil {
		return operations.Record{}, errors.New("git operation service is unavailable")
	}
	return s.Operations.Enqueue(operations.Request{
		RepositoryID: repo.ID, CommonGitDir: repo.CommonGitDir, Kind: "discard", Parameters: parameters,
		Snapshot: s.snapshotter(repo),
		Run: func(runCtx context.Context) (operations.Result, error) {
			currentToken, tokenErr := s.DiscardStateToken(runCtx, repo, request.Mode, paths)
			if tokenErr != nil {
				return operations.Result{ExitCode: -1, FailureCategory: "git_error", Stderr: tokenErr.Error(), FollowUpRequired: true}, tokenErr
			}
			if currentToken != request.ExpectedStateToken {
				err := errors.New("repository state changed while discard was queued")
				return operations.Result{ExitCode: -1, FailureCategory: "stale_state", Stderr: err.Error(), FollowUpRequired: true}, err
			}
			result, runErr := s.Runner.Run(runCtx, gitexec.Request{Category: gitexec.Category("discard"), Repository: repo.ID, Dir: repo.WorktreePath, Args: args})
			return operationResult(result, runErr), runErr
		},
	})
}

func (s Service) Commit(ctx context.Context, repo repository.Repository, request CommitRequest) (operations.Record, error) {
	message, err := validateCommitMessage(request.Summary, request.Body)
	if err != nil {
		return operations.Record{}, err
	}
	args := []string{"commit"}
	switch request.Mode {
	case "staged":
	case "all-tracked":
		args = append(args, "--all")
	case "amend":
		args = append(args, "--amend")
	default:
		return operations.Record{}, errors.New("commit mode must be staged, all-tracked, or amend")
	}
	args = append(args, "-m", message)
	if request.Mode == "amend" && !request.AcknowledgePublishedAmend {
		if s.Operations == nil || s.Runner == nil {
			return operations.Record{}, errors.New("git operation service is unavailable")
		}
		return s.Operations.Enqueue(operations.Request{
			RepositoryID: repo.ID, CommonGitDir: repo.CommonGitDir, Kind: "commit",
			Parameters: request, Snapshot: s.snapshotter(repo),
			Run: func(runCtx context.Context) (operations.Result, error) {
				status, statusErr := s.Reader.Status(runCtx, repo)
				if statusErr != nil {
					return queuedSafetyFailure(statusErr, "git_error")
				}
				if status.Branch.Upstream != "" && status.Branch.Ahead == 0 {
					err := errors.New("latest commit appears published; amend requires explicit acknowledgement")
					return queuedSafetyFailure(err, "stale_state")
				}
				result, runErr := s.Runner.Run(runCtx, gitexec.Request{
					Category: gitexec.Category("commit"), Repository: repo.ID,
					Dir: repo.WorktreePath, Args: args,
				})
				return operationResult(result, runErr), runErr
			},
		})
	}
	return s.EnqueueGit(repo, "commit", args, false, request)
}

func (s Service) Fetch(ctx context.Context, repo repository.Repository, remote string) (operations.Record, error) {
	args := []string{"fetch"}
	if remote != "" {
		if err := s.requireRemote(ctx, repo, remote); err != nil {
			return operations.Record{}, err
		}
		args = append(args, "--", remote)
	}
	return s.EnqueueGit(repo, "fetch", args, true, map[string]string{"remote": remote})
}

func (s Service) Pull(repo repository.Repository, request PullRequest) (operations.Record, error) {
	args := []string{"pull"}
	switch request.Mode {
	case "configured":
	case "rebase":
		args = append(args, "--rebase")
	default:
		return operations.Record{}, errors.New("pull mode must be configured or rebase")
	}
	return s.EnqueueGit(repo, "pull", args, true, request)
}

func (s Service) Push(repo repository.Repository) (operations.Record, error) {
	return s.EnqueueGit(repo, "push", []string{"push"}, true, struct{}{})
}

func (s Service) Publish(ctx context.Context, repo repository.Repository, request PublishRequest) (operations.Record, error) {
	if !safeRemoteName.MatchString(request.Remote) {
		return operations.Record{}, errors.New("remote name is invalid")
	}
	if request.UpstreamBranch != "" {
		if err := s.validateBranchName(ctx, repo, request.UpstreamBranch); err != nil {
			return operations.Record{}, err
		}
	}
	if s.Operations == nil || s.Runner == nil {
		return operations.Record{}, errors.New("git operation service is unavailable")
	}
	return s.Operations.Enqueue(operations.Request{
		RepositoryID: repo.ID, CommonGitDir: repo.CommonGitDir, Kind: "publish",
		Parameters: request, Cancellable: true, Snapshot: s.snapshotter(repo),
		Run: func(runCtx context.Context) (operations.Result, error) {
			if err := s.requireRemote(runCtx, repo, request.Remote); err != nil {
				return queuedSafetyFailure(err, "stale_state")
			}
			status, statusErr := s.Reader.Status(runCtx, repo)
			if statusErr != nil {
				return queuedSafetyFailure(statusErr, "git_error")
			}
			branch := status.Branch.Name
			if status.Branch.Detached || status.Branch.Unborn || branch == "" {
				err := errors.New("publishing requires a current local branch")
				return queuedSafetyFailure(err, "stale_state")
			}
			if request.UpstreamBranch != "" && request.UpstreamBranch != branch {
				err := errors.New("current branch changed while publish was queued")
				return queuedSafetyFailure(err, "stale_state")
			}
			if err := s.validateBranchName(runCtx, repo, branch); err != nil {
				return queuedSafetyFailure(err, "stale_state")
			}
			args := []string{"push", "--set-upstream", "--", request.Remote, "HEAD:refs/heads/" + branch}
			result, runErr := s.Runner.Run(runCtx, gitexec.Request{
				Category: gitexec.Category("publish"), Repository: repo.ID,
				Dir: repo.WorktreePath, Args: args,
			})
			return operationResult(result, runErr), runErr
		},
	})
}

// Sync atomically admits pull and push as independently visible phases. The
// push phase is serialized behind pull by the common-Git-directory queue and
// is skipped if pull fails.
func (s Service) Sync(repo repository.Repository, request PullRequest) (SyncOperations, error) {
	pullArgs := []string{"pull"}
	switch request.Mode {
	case "configured":
	case "rebase":
		pullArgs = append(pullArgs, "--rebase")
	default:
		return SyncOperations{}, errors.New("pull mode must be configured or rebase")
	}
	if s.Operations == nil || s.Runner == nil {
		return SyncOperations{}, errors.New("git operation service is unavailable")
	}
	admitted, err := s.Operations.EnqueuePair(operations.Request{
		RepositoryID: repo.ID, CommonGitDir: repo.CommonGitDir, Kind: "sync_pull",
		Parameters: request, Cancellable: true, Snapshot: s.snapshotter(repo),
		Run: func(ctx context.Context) (operations.Result, error) {
			result, runErr := s.Runner.Run(ctx, gitexec.Request{Category: gitexec.Category("pull"), Repository: repo.ID, Dir: repo.WorktreePath, Args: pullArgs})
			return operationResult(result, runErr), runErr
		},
	}, func(pull operations.Record) operations.Request {
		return operations.Request{
			RepositoryID: repo.ID, CommonGitDir: repo.CommonGitDir, Kind: "sync_push",
			Parameters: struct{}{}, Cancellable: true, Snapshot: s.snapshotter(repo),
			Run: func(ctx context.Context) (operations.Result, error) {
				pullResult, exists := s.Operations.Get(pull.ID)
				if !exists || pullResult.State != operations.StateSucceeded {
					err := errors.New("push skipped because the sync pull phase failed")
					return operations.Result{ExitCode: -1, FailureCategory: "dependency_failed", Stderr: err.Error(), FollowUpRequired: true}, err
				}
				result, runErr := s.Runner.Run(ctx, gitexec.Request{Category: gitexec.Category("push"), Repository: repo.ID, Dir: repo.WorktreePath, Args: []string{"push"}})
				return operationResult(result, runErr), runErr
			},
		}
	})
	if err != nil {
		return SyncOperations{}, err
	}
	return SyncOperations{Pull: admitted[0], Push: admitted[1]}, nil
}

func queuedSafetyFailure(err error, category string) (operations.Result, error) {
	return operations.Result{
		ExitCode: -1, FailureCategory: category, Stderr: err.Error(),
		FollowUpRequired: true,
	}, err
}

func (s Service) CreateBranch(ctx context.Context, repo repository.Repository, request CreateBranchRequest) (operations.Record, error) {
	if err := s.validateBranchName(ctx, repo, request.Name); err != nil {
		return operations.Record{}, err
	}
	sourceOID, err := s.resolveKnownRevision(ctx, repo, request.Source)
	if err != nil {
		return operations.Record{}, err
	}
	args := []string{"branch", "--", request.Name, sourceOID}
	if request.Checkout {
		args = []string{"switch", "-c", request.Name, "--", sourceOID}
	}
	return s.EnqueueGit(repo, "create_branch", args, false, request)
}

func (s Service) Checkout(ctx context.Context, repo repository.Repository, branch string) (operations.Record, error) {
	if err := s.requireLocalBranch(ctx, repo, branch); err != nil {
		return operations.Record{}, err
	}
	return s.EnqueueGit(repo, "checkout", []string{"switch", "--", branch}, false, map[string]string{"branch": branch})
}

func (s Service) ContinueOperation(ctx context.Context, repo repository.Repository) (operations.Record, error) {
	status, err := s.Status(ctx, repo)
	if err != nil {
		return operations.Record{}, err
	}
	if !status.Operation.InProgress {
		return operations.Record{}, errors.New("repository has no interrupted operation")
	}
	if !status.Operation.ContinueReady {
		return operations.Record{}, errors.New("operation cannot continue while conflicts remain")
	}
	args, err := operationCommand(status.Operation.Type, "--continue")
	if err != nil {
		return operations.Record{}, err
	}
	return s.EnqueueGit(repo, "continue_"+string(status.Operation.Type), args, false, map[string]string{"operation": string(status.Operation.Type)})
}

func (s Service) AbortOperation(ctx context.Context, repo repository.Repository, confirmed bool, expectedStateToken string) (operations.Record, error) {
	if !confirmed || expectedStateToken == "" {
		return operations.Record{}, errors.New("aborting an interrupted operation requires explicit confirmation")
	}
	status, err := s.Status(ctx, repo)
	if err != nil {
		return operations.Record{}, err
	}
	if !status.Operation.InProgress || !status.Operation.AbortAvailable {
		return operations.Record{}, errors.New("repository has no abortable interrupted operation")
	}
	want := operationStateToken(repo, status.Operation)
	if expectedStateToken != want {
		return operations.Record{}, errors.New("operation state changed; refresh before aborting")
	}
	args, err := operationCommand(status.Operation.Type, "--abort")
	if err != nil {
		return operations.Record{}, err
	}
	if s.Operations == nil || s.Runner == nil {
		return operations.Record{}, errors.New("git operation service is unavailable")
	}
	kind := status.Operation.Type
	return s.Operations.Enqueue(operations.Request{
		RepositoryID: repo.ID, CommonGitDir: repo.CommonGitDir, Kind: "abort_" + string(kind),
		Parameters: map[string]string{"operation": string(kind)}, Snapshot: s.snapshotter(repo),
		Run: func(runCtx context.Context) (operations.Result, error) {
			current, stateErr := s.Status(runCtx, repo)
			if stateErr != nil {
				return operations.Result{ExitCode: -1, FailureCategory: "git_error", Stderr: stateErr.Error(), FollowUpRequired: true}, stateErr
			}
			if !current.Operation.InProgress || operationStateToken(repo, current.Operation) != expectedStateToken {
				err := errors.New("operation state changed while abort was queued")
				return operations.Result{ExitCode: -1, FailureCategory: "stale_state", Stderr: err.Error(), FollowUpRequired: true}, err
			}
			result, runErr := s.Runner.Run(runCtx, gitexec.Request{Category: gitexec.Category("abort_" + string(kind)), Repository: repo.ID, Dir: repo.WorktreePath, Args: args})
			return operationResult(result, runErr), runErr
		},
	})
}

func (s Service) OperationStateToken(ctx context.Context, repo repository.Repository) (string, error) {
	status, err := s.Status(ctx, repo)
	if err != nil {
		return "", err
	}
	if !status.Operation.InProgress {
		return "", errors.New("repository has no interrupted operation")
	}
	return operationStateToken(repo, status.Operation), nil
}

func operationStateToken(repo repository.Repository, state repository.OperationState) string {
	// Fingerprint every merge head (not just the primary HeadOID) so an octopus
	// merge's full parent set is captured in the preview->execute token.
	heads := state.HeadOID
	if len(state.MergeHeads) > 0 {
		heads = strings.Join(state.MergeHeads, " ")
	}
	payload := fmt.Sprintf("%s\x00%s\x00%s\x00%d\x00%d", repo.ID, state.Type, heads, state.CurrentStep, state.TotalSteps)
	digest := sha256.Sum256([]byte(payload))
	return "state_" + base64.RawURLEncoding.EncodeToString(digest[:])
}

func operationCommand(kind repository.OperationType, action string) ([]string, error) {
	switch kind {
	case repository.OperationMerge:
		return []string{"merge", action}, nil
	case repository.OperationRebase:
		return []string{"rebase", action}, nil
	case repository.OperationCherryPick:
		return []string{"cherry-pick", action}, nil
	case repository.OperationRevert:
		return []string{"revert", action}, nil
	default:
		return nil, fmt.Errorf("unsupported interrupted operation %q", kind)
	}
}

func validateSelection(selection ChangeSelection) (paths []string, all bool, err error) {
	switch selection.Scope {
	case "all":
		if len(selection.Paths) != 0 {
			return nil, false, errors.New("all-change selection must not include paths")
		}
		return nil, true, nil
	case "files", "folders":
		paths, err = validatePaths(selection.Paths)
		return paths, false, err
	default:
		return nil, false, errors.New("change selection scope must be files, folders, or all")
	}
}

func validatePaths(paths []string) ([]string, error) {
	if len(paths) == 0 || len(paths) > 10000 {
		return nil, errors.New("between 1 and 10,000 paths are required")
	}
	result := make([]string, 0, len(paths))
	seen := make(map[string]struct{}, len(paths))
	for _, path := range paths {
		validated, err := validatePath(path)
		if err != nil {
			return nil, err
		}
		if _, exists := seen[validated]; exists {
			return nil, fmt.Errorf("duplicate path %q", validated)
		}
		seen[validated] = struct{}{}
		result = append(result, validated)
	}
	return result, nil
}

func validDiscardMode(mode string) bool {
	return mode == "tracked-to-index" || mode == "tracked-to-head" || mode == "delete-untracked"
}

func hashDiscardPathState(digest hash.Hash, root, path string) error {
	components := strings.Split(filepath.FromSlash(path), string(filepath.Separator))
	parent := root
	for _, component := range components[:len(components)-1] {
		parent = filepath.Join(parent, component)
		info, err := os.Lstat(parent)
		if err != nil {
			if os.IsNotExist(err) {
				break
			}
			return fmt.Errorf("inspect discard path %q: %w", path, err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("discard path %q traverses a symlink", path)
		}
	}

	const maximumStateBytes = int64(64 << 20)
	const maximumStateEntries = 100_000
	var bytesRead int64
	entries := 0
	absolute := filepath.Join(root, filepath.FromSlash(path))
	err := filepath.WalkDir(absolute, func(current string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			if os.IsNotExist(walkErr) && current == absolute {
				_, _ = digest.Write([]byte("\x00missing\x00" + path))
				return nil
			}
			return walkErr
		}
		entries++
		if entries > maximumStateEntries {
			return errors.New("discard preview exceeds 100,000 filesystem entries")
		}
		relative, err := filepath.Rel(root, current)
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		_, _ = fmt.Fprintf(digest, "\x00%s\x00%d\x00%d", filepath.ToSlash(relative), info.Mode(), info.Size())
		if info.Mode()&os.ModeSymlink != 0 {
			target, err := os.Readlink(current)
			if err != nil {
				return err
			}
			_, _ = digest.Write([]byte("\x00link\x00" + target))
			return nil
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		file, err := os.Open(current)
		if err != nil {
			return err
		}
		remaining := maximumStateBytes - bytesRead
		if remaining <= 0 {
			_ = file.Close()
			return errors.New("discard preview exceeds 64 MiB of file content")
		}
		copied, copyErr := io.CopyN(digest, file, remaining+1)
		closeErr := file.Close()
		bytesRead += copied
		if copyErr != nil && !errors.Is(copyErr, io.EOF) {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
		if bytesRead > maximumStateBytes {
			return errors.New("discard preview exceeds 64 MiB of file content")
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("fingerprint discard path %q: %w", path, err)
	}
	return nil
}

func validateCommitMessage(summary, body string) (string, error) {
	if strings.TrimSpace(summary) == "" || len(summary) > 998 || strings.IndexByte(summary, 0) >= 0 {
		return "", errors.New("commit summary must be non-empty, NUL-free, and at most 998 bytes")
	}
	if len(body) > 65536 || strings.IndexByte(body, 0) >= 0 {
		return "", errors.New("commit body must be NUL-free and at most 65,536 bytes")
	}
	if body == "" {
		return summary, nil
	}
	return summary + "\n\n" + body, nil
}

var safeRemoteName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,255}$`)

func (s Service) requireRemote(ctx context.Context, repo repository.Repository, remote string) error {
	if !safeRemoteName.MatchString(remote) {
		return errors.New("remote name is invalid")
	}
	result, err := s.Runner.Run(ctx, gitexec.Request{Category: gitexec.CategoryBranches, Repository: repo.ID, Dir: repo.WorktreePath, Args: []string{"remote"}})
	if err != nil {
		return err
	}
	for _, known := range strings.Fields(string(result.Stdout)) {
		if known == remote {
			return nil
		}
	}
	return fmt.Errorf("remote %q is not configured", remote)
}

func (s Service) validateBranchName(ctx context.Context, repo repository.Repository, name string) error {
	if name == "" || len(name) > 256 || strings.IndexByte(name, 0) >= 0 {
		return errors.New("branch name is invalid")
	}
	_, err := s.Runner.Run(ctx, gitexec.Request{
		Category: gitexec.CategoryBranches, Repository: repo.ID, Dir: repo.WorktreePath,
		Args: []string{"check-ref-format", "--branch", name},
	})
	if err != nil {
		return fmt.Errorf("invalid branch name %q: %w", name, err)
	}
	return nil
}

func (s Service) resolveKnownRevision(ctx context.Context, repo repository.Repository, revision string) (string, error) {
	if revision == "" || len(revision) > 256 || strings.IndexByte(revision, 0) >= 0 {
		return "", errors.New("source revision is invalid")
	}
	known, err := s.knownRevisions(ctx, repo)
	if err != nil {
		return "", err
	}
	if _, exists := known[revision]; !exists && !fullObjectID.MatchString(revision) {
		return "", fmt.Errorf("source revision %q is not a known branch, tag, or full object ID", revision)
	}
	result, err := s.Runner.Run(ctx, gitexec.Request{
		Category: gitexec.CategoryBranches, Repository: repo.ID, Dir: repo.WorktreePath,
		Args: []string{"rev-parse", "--verify", "--end-of-options", revision + "^{commit}"},
	})
	if err != nil {
		return "", fmt.Errorf("source revision %q does not resolve to a commit: %w", revision, err)
	}
	resolved := strings.TrimSpace(string(result.Stdout))
	if !fullObjectID.MatchString(resolved) {
		return "", fmt.Errorf("source revision %q resolved to an invalid object ID", revision)
	}
	return strings.ToLower(resolved), nil
}

func (s Service) requireLocalBranch(ctx context.Context, repo repository.Repository, branch string) error {
	if err := s.validateBranchName(ctx, repo, branch); err != nil {
		return err
	}
	result, err := s.Runner.Run(ctx, gitexec.Request{
		Category: gitexec.CategoryBranches, Repository: repo.ID, Dir: repo.WorktreePath,
		Args: []string{"for-each-ref", "--format=%(refname:short)%00", "refs/heads"},
	})
	if err != nil {
		return err
	}
	for _, known := range strings.Split(string(result.Stdout), "\x00") {
		if strings.TrimSpace(known) == branch {
			return nil
		}
	}
	return fmt.Errorf("local branch %q does not exist", branch)
}

func (s Service) knownRevisions(ctx context.Context, repo repository.Repository) (map[string]struct{}, error) {
	result, err := s.Runner.Run(ctx, gitexec.Request{
		Category: gitexec.CategoryBranches, Repository: repo.ID, Dir: repo.WorktreePath,
		Args: []string{"for-each-ref", "--format=%(refname:short)%00", "refs/heads", "refs/remotes", "refs/tags"},
	})
	if err != nil {
		return nil, err
	}
	known := make(map[string]struct{})
	for _, name := range strings.Split(string(result.Stdout), "\x00") {
		name = strings.TrimSpace(name)
		if name != "" {
			known[name] = struct{}{}
		}
	}
	return known, nil
}

func operationResult(result gitexec.Result, err error) operations.Result {
	return operations.Result{
		DisplayCommand: result.DisplayCommand, Stdout: string(result.Stdout), Stderr: string(result.Stderr),
		ExitCode: result.ExitCode, FailureCategory: failureCategory(result, err), FollowUpRequired: err != nil,
		OutputTruncated: result.StdoutTruncated || result.StderrTruncated,
	}
}
