package gitservice

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/carlos-sarmiento/git-view/internal/gitexec"
	"github.com/carlos-sarmiento/git-view/internal/gitstate"
	"github.com/carlos-sarmiento/git-view/internal/operations"
	"github.com/carlos-sarmiento/git-view/internal/repository"
	"github.com/carlos-sarmiento/git-view/internal/security"
)

type Service struct {
	Runner           *gitexec.Runner
	Reader           gitstate.Reader
	Detector         gitstate.OperationDetector
	Operations       *operations.Manager
	MaximumDiffBytes int64
	MaximumDiffLines int
	MaximumFileBytes int64
	// Classification memoizes history ahead/behind classification across pages.
	// Nil disables caching (each page recomputes), which is the default for a
	// zero-value Service.
	Classification *ClassificationCache
}

type Status struct {
	RepositoryID string                    `json:"repositoryId"`
	Files        []Change                  `json:"files"`
	Branch       repository.BranchState    `json:"branchState"`
	Counts       Counts                    `json:"counts"`
	Operation    repository.OperationState `json:"operation"`
	RefreshedAt  time.Time                 `json:"refreshedAt"`
}

type Counts struct {
	Staged     int `json:"staged"`
	Unstaged   int `json:"unstaged"`
	Untracked  int `json:"untracked"`
	Conflicted int `json:"conflicted"`
}

type Change struct {
	Path         string `json:"path"`
	OriginalPath string `json:"originalPath,omitempty"`
	Status       string `json:"status"`
	Staged       bool   `json:"staged"`
	Unstaged     bool   `json:"unstaged"`
	Conflict     string `json:"conflict,omitempty"`
	Binary       bool   `json:"binary,omitempty"`
}

type TreeNode struct {
	Name     string     `json:"name"`
	Path     string     `json:"path"`
	Type     string     `json:"type"`
	Status   string     `json:"status,omitempty"`
	Children []TreeNode `json:"children,omitempty"`
}

type FileContent struct {
	Path      string `json:"path"`
	Language  string `json:"language"`
	Content   string `json:"content"`
	Encoding  string `json:"encoding"`
	Size      int64  `json:"size"`
	Truncated bool   `json:"truncated"`
	Binary    bool   `json:"binary"`
}

type FileOptions struct {
	Source   string
	Revision string
}

type Diff struct {
	Path      string `json:"path"`
	Baseline  string `json:"baseline"`
	Binary    bool   `json:"binary"`
	Truncated bool   `json:"truncated"`
	Hunks     []Hunk `json:"hunks"`
}

type DiffOptions struct {
	Expanded bool
}

type Hunk struct {
	ID     string     `json:"id"`
	Header string     `json:"header"`
	Lines  []DiffLine `json:"lines"`
}

type DiffLine struct {
	OldNumber *int   `json:"oldNumber,omitempty"`
	NewNumber *int   `json:"newNumber,omitempty"`
	Kind      string `json:"kind"`
	Content   string `json:"content"`
}

type Commit struct {
	SHA         string   `json:"sha"`
	ShortSHA    string   `json:"shortSha"`
	Message     string   `json:"message"`
	Description string   `json:"description,omitempty"`
	Author      string   `json:"author"`
	AuthoredAt  string   `json:"authoredAt"`
	Parents     []string `json:"parents"`
	Lane        int      `json:"lane"`
	Refs        []Ref    `json:"refs"`
	State       string   `json:"state,omitempty"`
}

type Ref struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
}

type Branch struct {
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Current  bool   `json:"current"`
	Upstream string `json:"upstream,omitempty"`
	Ahead    int    `json:"ahead"`
	Behind   int    `json:"behind"`
}

func (s Service) Status(ctx context.Context, repo repository.Repository) (Status, error) {
	state, err := s.Reader.Status(ctx, repo)
	if err != nil {
		return Status{}, err
	}
	operation, err := s.Detector.Detect(repo, state.Counts.Conflicts > 0)
	if err != nil {
		return Status{}, err
	}
	result := Status{
		RepositoryID: repo.ID,
		Branch:       state.Branch,
		Counts: Counts{
			Staged: state.Counts.Staged, Unstaged: state.Counts.Unstaged,
			Untracked: state.Counts.Untracked, Conflicted: state.Counts.Conflicts,
		},
		Operation:   operation,
		RefreshedAt: time.Now().UTC(),
		Files:       make([]Change, 0, len(state.Changes)),
	}
	for _, file := range state.Changes {
		result.Files = append(result.Files, Change{
			Path:         file.Path,
			OriginalPath: file.OriginalPath,
			Status:       displayStatus(file),
			Staged:       file.IndexStatus != repository.ChangeUnchanged,
			Unstaged:     file.WorktreeStatus != repository.ChangeUnchanged,
			Conflict:     string(file.Conflict),
		})
	}
	return result, nil
}

func (s Service) Tree(ctx context.Context, repo repository.Repository) ([]TreeNode, error) {
	const maximumEntries = 20000
	status, err := s.Status(ctx, repo)
	if err != nil {
		return nil, err
	}
	statuses := make(map[string]string, len(status.Files))
	for _, change := range status.Files {
		statuses[change.Path] = change.Status
	}
	entries := 0
	var walk func(string, string) ([]TreeNode, error)
	walk = func(absolute, relative string) ([]TreeNode, error) {
		directoryEntries, err := os.ReadDir(absolute)
		if err != nil {
			return nil, err
		}
		nodes := make([]TreeNode, 0, len(directoryEntries))
		for _, entry := range directoryEntries {
			// A nested repository may have either a .git directory or worktree
			// pointer file. Neither is user content, and traversing an object
			// database can expose internal data and exhaust the tree limit.
			if entry.Name() == ".git" {
				continue
			}
			entries++
			if entries > maximumEntries {
				return nil, errors.New("repository tree exceeds 20,000 entries")
			}
			rel := filepath.ToSlash(filepath.Join(relative, entry.Name()))
			node := TreeNode{Name: entry.Name(), Path: rel, Type: "file", Status: statuses[rel]}
			if entry.IsDir() && entry.Type()&os.ModeSymlink == 0 {
				node.Type = "directory"
				node.Children, err = walk(filepath.Join(absolute, entry.Name()), rel)
				if err != nil {
					return nil, err
				}
				for _, child := range node.Children {
					node.Status = moreImportantTreeStatus(node.Status, child.Status)
				}
			}
			nodes = append(nodes, node)
		}
		return nodes, nil
	}
	return walk(repo.WorktreePath, "")
}

func moreImportantTreeStatus(current, candidate string) string {
	// Every status displayStatus can emit must appear here, or a folder whose
	// only change is an unlisted kind (type-changed, copied, unmerged) would
	// default to priority 0 and lose its decoration.
	//
	// Deletions are still absent from the tree itself: the tree is built by
	// walking the working directory, so a deleted leaf has no node to decorate.
	// Surfacing deletions would require overlaying status entries onto the walk.
	priority := map[string]int{
		"": 0, "modified": 1, "type-changed": 1, "untracked": 2,
		"renamed": 3, "copied": 3, "added": 4, "deleted": 5,
		"unmerged": 6, "conflicted": 6,
	}
	if priority[candidate] > priority[current] {
		return candidate
	}
	return current
}

func (s Service) File(ctx context.Context, repo repository.Repository, path string) (FileContent, error) {
	return s.FileWithOptions(ctx, repo, path, FileOptions{Source: "working-tree"})
}

func (s Service) FileWithOptions(ctx context.Context, repo repository.Repository, path string, options FileOptions) (FileContent, error) {
	path, err := validatePath(path)
	if err != nil {
		return FileContent{}, err
	}
	switch options.Source {
	case "", "working-tree":
		if options.Revision != "" {
			return FileContent{}, errors.New("revision is only valid for the revision file source")
		}
		return s.workingTreeFile(repo, path)
	case "index":
		if options.Revision != "" {
			return FileContent{}, errors.New("revision is only valid for the revision file source")
		}
		// Force stage 0 (":0:path"). A bare ":path" collides with the
		// stage-qualified ":<n>:path" gitrevision form for files whose name
		// begins with "0:".."3:", which would read the wrong object.
		return s.gitBlobFile(ctx, repo, path, ":0:"+path)
	case "revision":
		revision := options.Revision
		if revision == "HEAD" {
			resolved, resolveErr := s.resolveHeadCommit(ctx, repo)
			if resolveErr != nil {
				return FileContent{}, resolveErr
			}
			revision = resolved
		} else {
			resolved, resolveErr := s.requireCommit(ctx, repo, revision)
			if resolveErr != nil {
				return FileContent{}, resolveErr
			}
			revision = resolved
		}
		return s.gitBlobFile(ctx, repo, path, revision+":"+path)
	default:
		return FileContent{}, invalidArgumentf("file source must be working-tree, index, or revision")
	}
}

func (s Service) workingTreeFile(repo repository.Repository, path string) (FileContent, error) {
	resolved, err := security.ResolveExisting(repo.WorktreePath, filepath.FromSlash(path))
	if err != nil {
		return FileContent{}, err
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return FileContent{}, err
	}
	if !info.Mode().IsRegular() {
		return FileContent{}, invalidArgumentf("requested path is not a regular file")
	}
	limit := s.MaximumFileBytes
	if limit <= 0 {
		limit = 2 << 20
	}
	f, err := os.Open(resolved)
	if err != nil {
		return FileContent{}, err
	}
	defer f.Close()
	// Read at least the binary-sniff window so binary detection does not depend
	// on a display limit that may be much smaller than the first NUL byte.
	readLimit := limit
	if int64(binarySniffLimit) > readLimit {
		readLimit = int64(binarySniffLimit)
	}
	buffer, err := io.ReadAll(io.LimitReader(f, readLimit+1))
	if err != nil {
		return FileContent{}, err
	}
	binary := detectBinary(buffer)
	truncated := int64(len(buffer)) > limit
	raw := buffer
	if int64(len(raw)) > limit {
		raw = raw[:limit]
	}
	return renderFileContent(path, raw, info.Size(), truncated, binary), nil
}

func (s Service) gitBlobFile(ctx context.Context, repo repository.Repository, path, object string) (FileContent, error) {
	if s.Runner == nil {
		return FileContent{}, errors.New("Git runner is unavailable")
	}
	limit := s.MaximumFileBytes
	if limit <= 0 {
		limit = 2 << 20
	}
	readLimit := limit
	if readLimit < int64(binarySniffLimit) {
		readLimit = int64(binarySniffLimit)
	}
	maximumInt := int(^uint(0)>>1) - (8 << 10)
	if readLimit > int64(maximumInt) {
		return FileContent{}, errors.New("Git file output limit exceeds platform capacity")
	}
	stdoutLimit := int(readLimit)
	sizeResult, err := s.Runner.Run(ctx, gitexec.Request{
		Category: gitexec.Category("file"), Repository: repo.ID, Dir: repo.WorktreePath,
		Args: []string{"cat-file", "-s", object},
	})
	if err != nil {
		return FileContent{}, fmt.Errorf("read Git file %q: %w", path, err)
	}
	size, err := strconv.ParseInt(strings.TrimSpace(string(sizeResult.Stdout)), 10, 64)
	if err != nil || size < 0 {
		return FileContent{}, fmt.Errorf("read Git file %q: invalid blob size", path)
	}
	result, err := s.Runner.Run(ctx, gitexec.Request{
		Category: gitexec.Category("file"), Repository: repo.ID, Dir: repo.WorktreePath,
		Args: []string{"cat-file", "blob", object}, MaxStdout: stdoutLimit,
	})
	if err != nil {
		return FileContent{}, fmt.Errorf("read Git file %q: %w", path, err)
	}
	raw := result.Stdout
	binary := detectBinary(raw)
	truncated := result.StdoutTruncated || size > limit || int64(len(raw)) > limit
	if int64(len(raw)) > limit {
		raw = raw[:limit]
	}
	return renderFileContent(path, raw, size, truncated, binary), nil
}

func (s Service) resolveHeadCommit(ctx context.Context, repo repository.Repository) (string, error) {
	result, err := s.Runner.Run(ctx, gitexec.Request{
		Category: gitexec.Category("file"), Repository: repo.ID, Dir: repo.WorktreePath,
		Args: []string{"rev-parse", "--verify", "--end-of-options", "HEAD^{commit}"},
	})
	if err != nil {
		return "", fmt.Errorf("HEAD does not resolve to a commit: %w", err)
	}
	resolved := strings.ToLower(strings.TrimSpace(string(result.Stdout)))
	if !fullObjectID.MatchString(resolved) {
		return "", errors.New("HEAD resolved to an invalid object ID")
	}
	return resolved, nil
}

// binarySniffLimit bounds the prefix scanned for a NUL byte, matching Git's own
// binary-detection window. Detection reads this many bytes regardless of the
// display limit, so a binary file is not misread as text when the display limit
// truncates before the first NUL.
const binarySniffLimit = 8000

// fullFileDiffContext asks Git to include every unchanged line around a file's
// modifications. The existing stdout and structured-line limits still bound
// the response for exceptionally large files.
const fullFileDiffContext = 2147483647

func detectBinary(content []byte) bool {
	window := content
	if len(window) > binarySniffLimit {
		window = window[:binarySniffLimit]
	}
	return bytes.IndexByte(window, 0) >= 0
}

func renderFileContent(path string, raw []byte, size int64, truncated, binary bool) FileContent {
	encoding := "utf-8"
	content := string(raw)
	if binary {
		encoding = "base64"
		content = base64.StdEncoding.EncodeToString(raw)
	}
	return FileContent{Path: path, Language: languageForPath(path), Content: content, Encoding: encoding, Size: size, Truncated: truncated, Binary: binary}
}

func (s Service) Diff(ctx context.Context, repo repository.Repository, path, baseline string) (Diff, error) {
	return s.DiffWithOptions(ctx, repo, path, baseline, DiffOptions{})
}

func (s Service) DiffWithOptions(ctx context.Context, repo repository.Repository, path, baseline string, options DiffOptions) (Diff, error) {
	path, err := validatePath(path)
	if err != nil {
		return Diff{}, err
	}
	args := []string{
		"diff",
		"--no-ext-diff",
		"--no-color",
		fmt.Sprintf("--unified=%d", fullFileDiffContext),
	}
	switch baseline {
	case "staged":
		args = append(args, "--cached")
	case "unstaged":
	default:
		return Diff{}, invalidArgumentf("baseline must be staged or unstaged")
	}
	args = append(args, "--", path)
	runner := s.Runner
	lineLimit := s.MaximumDiffLines
	if options.Expanded && runner != nil {
		copy := *runner
		copy.MaxStdout = expandedLimit(copy.MaxStdout, 16<<20)
		runner = &copy
		lineLimit = expandedLimit(lineLimit, 200000)
	}
	result, err := runner.Run(ctx, gitexec.Request{Category: gitexec.Category("diff"), Repository: repo.ID, Dir: repo.WorktreePath, Args: args})
	if err != nil {
		return Diff{}, err
	}
	diff := parseUnifiedDiff(path, baseline, result.Stdout)
	if len(diff.Hunks) == 0 && !diff.Binary {
		fallback, ok, fallbackErr := s.fullFileDiffFallback(ctx, repo, path, baseline, options)
		if fallbackErr != nil {
			return Diff{}, fallbackErr
		}
		if ok {
			diff = fallback
		}
	}
	diff.Truncated = diff.Truncated || result.StdoutTruncated
	applyDiffLineLimit(&diff, lineLimit)
	return diff, nil
}

func (s Service) fullFileDiffFallback(ctx context.Context, repo repository.Repository, path, baseline string, options DiffOptions) (Diff, bool, error) {
	status, err := s.Reader.Status(ctx, repo)
	if err != nil {
		return Diff{}, false, err
	}
	var change *repository.FileChange
	for index := range status.Changes {
		if status.Changes[index].Path == path {
			change = &status.Changes[index]
			break
		}
	}
	if change == nil {
		return Diff{}, false, nil
	}

	fileOptions := FileOptions{}
	kind := ""
	switch {
	case baseline == "unstaged" && change.WorktreeStatus == repository.ChangeUntracked:
		fileOptions.Source = "working-tree"
		kind = "addition"
	case baseline == "unstaged" && change.WorktreeStatus == repository.ChangeDeleted:
		fileOptions.Source = "index"
		kind = "deletion"
	case baseline == "staged" && change.IndexStatus == repository.ChangeAdded:
		fileOptions.Source = "index"
		kind = "addition"
	case baseline == "staged" && change.IndexStatus == repository.ChangeDeleted:
		fileOptions.Source = "revision"
		fileOptions.Revision = "HEAD"
		kind = "deletion"
	default:
		return Diff{}, false, nil
	}

	reader := s
	if options.Expanded {
		limit := reader.MaximumFileBytes
		if limit <= 0 {
			limit = 2 << 20
		}
		reader.MaximumFileBytes = int64(expandedLimit(int(limit), 16<<20))
	}
	content, err := reader.FileWithOptions(ctx, repo, path, fileOptions)
	if err != nil {
		return Diff{}, false, err
	}
	return fullFileDiff(path, baseline, content, kind), true, nil
}

func fullFileDiff(path, baseline string, file FileContent, kind string) Diff {
	diff := Diff{
		Path: path, Baseline: baseline, Binary: file.Binary, Truncated: file.Truncated, Hunks: []Hunk{},
	}
	if file.Binary || file.Content == "" {
		return diff
	}
	lines := strings.Split(file.Content, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) == 0 {
		return diff
	}
	// Drop the CR of a CRLF ending so rendered lines do not carry a trailing
	// control character; the split above only consumed the LF.
	for index := range lines {
		lines[index] = strings.TrimSuffix(lines[index], "\r")
	}
	hunk := Hunk{ID: "hunk-1", Lines: make([]DiffLine, 0, len(lines))}
	if kind == "addition" {
		hunk.Header = fmt.Sprintf("@@ -0,0 +1,%d @@", len(lines))
		for index, line := range lines {
			hunk.Lines = append(hunk.Lines, DiffLine{NewNumber: intPointer(index + 1), Kind: kind, Content: line})
		}
	} else {
		hunk.Header = fmt.Sprintf("@@ -1,%d +0,0 @@", len(lines))
		for index, line := range lines {
			hunk.Lines = append(hunk.Lines, DiffLine{OldNumber: intPointer(index + 1), Kind: kind, Content: line})
		}
	}
	diff.Hunks = append(diff.Hunks, hunk)
	return diff
}

func expandedLimit(limit, hardMaximum int) int {
	if limit <= 0 {
		return limit
	}
	if limit >= hardMaximum/4 {
		return hardMaximum
	}
	return limit * 4
}

func (s Service) Branches(ctx context.Context, repo repository.Repository) ([]Branch, error) {
	format := "%(*refname)%00%(refname)%00%(HEAD)%00%(upstream:short)%00"
	result, err := s.Runner.Run(ctx, gitexec.Request{
		Category: gitexec.CategoryBranches, Repository: repo.ID, Dir: repo.WorktreePath,
		Args: []string{"for-each-ref", "--format=" + format, "refs/heads", "refs/remotes"},
	})
	if err != nil {
		return nil, err
	}
	return parseBranches(result.Stdout), nil
}

// Remotes lists configured remote names independently of remote-tracking
// references. A newly configured empty remote has no refs yet, but must still
// be available as a publication target.
func (s Service) Remotes(ctx context.Context, repo repository.Repository) ([]string, error) {
	result, err := s.Runner.Run(ctx, gitexec.Request{
		Category: gitexec.CategoryBranches, Repository: repo.ID, Dir: repo.WorktreePath,
		Args: []string{"remote"},
	})
	if err != nil {
		return nil, err
	}
	return parseConfiguredRemotes(result.Stdout), nil
}

func (s Service) EnqueueGit(repo repository.Repository, kind string, args []string, cancellable bool, parameters any) (operations.Record, error) {
	if s.Operations == nil || s.Runner == nil {
		return operations.Record{}, errors.New("Git operation service is unavailable")
	}
	copyArgs := append([]string(nil), args...)
	return s.Operations.Enqueue(operations.Request{
		RepositoryID: repo.ID, CommonGitDir: repo.CommonGitDir, Kind: kind,
		Parameters: parameters, Cancellable: cancellable, Snapshot: s.snapshotter(repo),
		Run: func(ctx context.Context) (operations.Result, error) {
			result, err := s.Runner.Run(ctx, gitexec.Request{Category: gitexec.Category(kind), Repository: repo.ID, Dir: repo.WorktreePath, Args: copyArgs})
			return operations.Result{
				DisplayCommand: result.DisplayCommand, Stdout: string(result.Stdout), Stderr: string(result.Stderr),
				ExitCode: result.ExitCode, FailureCategory: failureCategory(result, err), FollowUpRequired: err != nil,
			}, err
		},
	})
}

func (s Service) snapshotter(repo repository.Repository) func(context.Context) (operations.RepositorySnapshot, error) {
	return func(ctx context.Context) (operations.RepositorySnapshot, error) {
		status, err := s.Status(ctx, repo)
		snapshot := operations.RepositorySnapshot{CapturedAt: time.Now().UTC()}
		if err != nil {
			return snapshot, err
		}
		snapshot.HeadOID = status.Branch.OID
		snapshot.Branch = operations.BranchSnapshot{
			Name: status.Branch.Name, Upstream: status.Branch.Upstream,
			Detached: status.Branch.Detached, Unborn: status.Branch.Unborn,
			Ahead: status.Branch.Ahead, Behind: status.Branch.Behind,
		}
		snapshot.Counts = operations.CountsSnapshot{
			Staged: status.Counts.Staged, Unstaged: status.Counts.Unstaged,
			Untracked: status.Counts.Untracked, Conflicted: status.Counts.Conflicted,
		}
		snapshot.Interrupted = operations.InterruptedSnapshot{
			Type: string(status.Operation.Type), InProgress: status.Operation.InProgress,
			ContinueReady: status.Operation.ContinueReady, AbortAvailable: status.Operation.AbortAvailable,
			CurrentStep: status.Operation.CurrentStep, TotalSteps: status.Operation.TotalSteps,
			HeadOID: status.Operation.HeadOID,
		}
		return snapshot, nil
	}
}

func validatePath(path string) (string, error) {
	if path == "" || filepath.IsAbs(path) || strings.IndexByte(path, 0) >= 0 {
		return "", invalidArgumentf("a non-empty relative path is required")
	}
	cleaned := filepath.ToSlash(filepath.Clean(filepath.FromSlash(path)))
	if cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", invalidArgumentf("path escapes repository")
	}
	return cleaned, nil
}

func displayStatus(change repository.FileChange) string {
	if change.Conflict != repository.ConflictNone {
		return "conflicted"
	}
	status := change.WorktreeStatus
	if status == repository.ChangeUnchanged {
		status = change.IndexStatus
	}
	return strings.ReplaceAll(string(status), "_", "-")
}

func languageForPath(path string) string {
	extension := strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), ".")
	switch extension {
	case "go", "rs", "py", "rb", "java", "c", "h", "cpp", "css", "html", "json", "yaml", "yml", "toml", "sql", "sh", "md":
		return extension
	case "js", "jsx":
		return "javascript"
	case "ts", "tsx":
		return "typescript"
	default:
		return "plaintext"
	}
}

func failureCategory(result gitexec.Result, err error) string {
	if err == nil {
		return ""
	}
	if result.TimedOut {
		return "timeout"
	}
	if result.Cancelled {
		return "cancelled"
	}
	text := strings.ToLower(string(result.Stderr))
	switch {
	case strings.Contains(text, "authentication failed"), strings.Contains(text, "permission denied (publickey)"):
		return "authentication"
	case strings.Contains(text, "non-fast-forward"), strings.Contains(text, "fetch first"):
		return "non_fast_forward"
	case strings.Contains(text, "conflict"):
		return "conflict"
	case strings.Contains(text, "index.lock"):
		return "locked"
	default:
		return "git_error"
	}
}
