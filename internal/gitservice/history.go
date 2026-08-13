package gitservice

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"

	"github.com/carlos-sarmiento/git-view/internal/gitexec"
	"github.com/carlos-sarmiento/git-view/internal/repository"
)

var fullObjectID = regexp.MustCompile(`^[0-9a-fA-F]{40,64}$`)

type HistoryOptions struct {
	Cursor   string `json:"cursor,omitempty"`
	PageSize int    `json:"pageSize,omitempty"`
	Branch   string `json:"branch,omitempty"`
}

type HistoryPage struct {
	Items      []Commit `json:"items"`
	NextCursor string   `json:"nextCursor,omitempty"`
}

const historyCursorVersion = 1

type historyCursor struct {
	Version     int      `json:"v"`
	Offset      int      `json:"o"`
	Branch      string   `json:"b,omitempty"`
	Roots       []string `json:"r"`
	Frontier    []string `json:"f,omitempty"`
	CurrentOID  string   `json:"c,omitempty"`
	UpstreamOID string   `json:"u,omitempty"`
}

type CommitIdentity struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

type CommitFileChange struct {
	Path         string `json:"path"`
	OriginalPath string `json:"originalPath,omitempty"`
	Status       string `json:"status"`
	Additions    int    `json:"additions"`
	Deletions    int    `json:"deletions"`
	Binary       bool   `json:"binary"`
}

type CommitDetails struct {
	Commit
	Body        string             `json:"body"`
	AuthorInfo  CommitIdentity     `json:"authorInfo"`
	Committer   CommitIdentity     `json:"committer"`
	CommittedAt string             `json:"committedAt"`
	Files       []CommitFileChange `json:"changedFiles"`
}

func (s Service) History(ctx context.Context, repo repository.Repository, options HistoryOptions) (HistoryPage, error) {
	pageSize := options.PageSize
	if pageSize <= 0 {
		pageSize = 100
	}
	if pageSize > 200 {
		return HistoryPage{}, invalidArgumentf("history page size cannot exceed 200")
	}
	status, err := s.Reader.Status(ctx, repo)
	if err != nil {
		return HistoryPage{}, err
	}
	if status.Branch.Unborn {
		return HistoryPage{Items: []Commit{}}, nil
	}

	cursor := historyCursor{Version: historyCursorVersion}
	if options.Cursor != "" {
		cursor, err = decodeHistoryCursor(options.Cursor)
		if err != nil {
			return HistoryPage{}, fmt.Errorf("%w: %w", err, ErrInvalidArgument)
		}
		if options.Branch != "" && options.Branch != cursor.Branch {
			return HistoryPage{}, invalidArgumentf("history cursor does not match the requested branch")
		}
	} else {
		cursor, err = s.initialHistoryCursor(ctx, repo, status.Branch, options.Branch)
		if err != nil {
			return HistoryPage{}, err
		}
	}

	format := "%H%x00%h%x00%s%x00%b%x00%an%x00%aI%x00%P%x00%D%x00%x1e"
	args := []string{
		"log", "--topo-order", "--decorate=full", "--date=iso-strict", "--pretty=format:" + format,
		"--skip=" + strconv.Itoa(cursor.Offset), "--max-count=" + strconv.Itoa(pageSize+1),
		"--end-of-options",
	}
	args = append(args, cursor.Roots...)
	result, err := s.Runner.Run(ctx, gitexec.Request{
		Category: gitexec.Category("history"), Repository: repo.ID, Dir: repo.WorktreePath, Args: args,
	})
	if err != nil {
		return HistoryPage{}, err
	}
	items := parseCommits(result.Stdout)
	hasMore := len(items) > pageSize
	if hasMore {
		items = items[:pageSize]
	}
	frontier := append([]string(nil), cursor.Frontier...)
	for index := range items {
		items[index].Lane, frontier = assignCommitLane(frontier, items[index].SHA, items[index].Parents)
	}
	// classifyHistory reuses a per-(current,upstream) cache across pages, so
	// paging does not recompute the full symmetric difference each time.
	if cursor.CurrentOID != "" && cursor.UpstreamOID != "" && cursor.CurrentOID != cursor.UpstreamOID {
		if err := s.classifyHistory(ctx, repo, items, cursor.CurrentOID, cursor.UpstreamOID); err != nil {
			return HistoryPage{}, err
		}
	}
	page := HistoryPage{Items: items}
	if hasMore {
		cursor.Offset += len(items)
		cursor.Frontier = frontier
		page.NextCursor, err = encodeHistoryCursor(cursor)
		if err != nil {
			return HistoryPage{}, err
		}
	}
	return page, nil
}

func (s Service) initialHistoryCursor(ctx context.Context, repo repository.Repository, branch repository.BranchState, requested string) (historyCursor, error) {
	primary := strings.ToLower(branch.OID)
	if requested != "" {
		resolved, err := s.resolveKnownRevision(ctx, repo, requested)
		if err != nil {
			return historyCursor{}, err
		}
		primary = resolved
	}
	if !fullObjectID.MatchString(primary) {
		return historyCursor{}, errors.New("current history revision is invalid")
	}
	cursorBranch := requested
	if cursorBranch == "" {
		cursorBranch = branch.Name
	}
	cursor := historyCursor{Version: historyCursorVersion, Branch: cursorBranch, Roots: []string{primary}}
	selectedCurrent := requested == "" || requested == branch.Name || requested == branch.OID || strings.EqualFold(requested, "HEAD")
	if selectedCurrent {
		cursor.CurrentOID = primary
		if branch.Upstream != "" {
			upstream, err := s.resolveKnownRevision(ctx, repo, branch.Upstream)
			if err != nil {
				return historyCursor{}, fmt.Errorf("resolve history upstream: %w", err)
			}
			cursor.UpstreamOID = upstream
			if upstream != primary {
				cursor.Roots = append(cursor.Roots, upstream)
			}
		}
	}
	return cursor, nil
}

func encodeHistoryCursor(cursor historyCursor) (string, error) {
	raw, err := json.Marshal(cursor)
	if err != nil {
		return "", fmt.Errorf("encode history cursor: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

func decodeHistoryCursor(value string) (historyCursor, error) {
	if value == "" || len(value) > 32*1024 {
		return historyCursor{}, errors.New("history cursor is invalid")
	}
	raw, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		return historyCursor{}, errors.New("history cursor is invalid")
	}
	var cursor historyCursor
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&cursor); err != nil || decoder.Decode(&struct{}{}) != io.EOF || cursor.Version != historyCursorVersion || cursor.Offset < 0 || cursor.Offset > 10_000_000 || len(cursor.Roots) == 0 || len(cursor.Roots) > 2 || len(cursor.Frontier) > 512 {
		return historyCursor{}, errors.New("history cursor is invalid")
	}
	for _, oid := range append(append([]string(nil), cursor.Roots...), cursor.Frontier...) {
		if !fullObjectID.MatchString(oid) || oid != strings.ToLower(oid) {
			return historyCursor{}, errors.New("history cursor is invalid")
		}
	}
	if (cursor.CurrentOID != "" && !fullObjectID.MatchString(cursor.CurrentOID)) || (cursor.UpstreamOID != "" && !fullObjectID.MatchString(cursor.UpstreamOID)) {
		return historyCursor{}, errors.New("history cursor is invalid")
	}
	if len(cursor.Branch) > 256 || strings.IndexByte(cursor.Branch, 0) >= 0 {
		return historyCursor{}, errors.New("history cursor is invalid")
	}
	if cursor.CurrentOID != "" && (cursor.CurrentOID != strings.ToLower(cursor.CurrentOID) || cursor.CurrentOID != cursor.Roots[0]) {
		return historyCursor{}, errors.New("history cursor is invalid")
	}
	if cursor.UpstreamOID != "" {
		if cursor.CurrentOID == "" || cursor.UpstreamOID != strings.ToLower(cursor.UpstreamOID) {
			return historyCursor{}, errors.New("history cursor is invalid")
		}
		if cursor.UpstreamOID != cursor.CurrentOID && (len(cursor.Roots) != 2 || cursor.Roots[1] != cursor.UpstreamOID) {
			return historyCursor{}, errors.New("history cursor is invalid")
		}
	}
	return cursor, nil
}

func assignCommitLane(frontier []string, sha string, parents []string) (int, []string) {
	lane := -1
	for index, expected := range frontier {
		if expected == sha {
			lane = index
			break
		}
	}
	if lane < 0 {
		lane = len(frontier)
		frontier = append(frontier, sha)
	}
	if len(parents) == 0 {
		frontier = append(frontier[:lane], frontier[lane+1:]...)
		return lane, frontier
	}
	frontier[lane] = parents[0]
	insertAt := lane + 1
	for _, parent := range parents[1:] {
		if containsOID(frontier, parent) {
			continue
		}
		frontier = append(frontier, "")
		copy(frontier[insertAt+1:], frontier[insertAt:])
		frontier[insertAt] = parent
		insertAt++
	}
	frontier = uniqueOIDs(frontier)
	return lane, frontier
}

func containsOID(oids []string, target string) bool {
	for _, oid := range oids {
		if oid == target {
			return true
		}
	}
	return false
}

func uniqueOIDs(oids []string) []string {
	seen := make(map[string]struct{}, len(oids))
	result := oids[:0]
	for _, oid := range oids {
		if _, exists := seen[oid]; exists {
			continue
		}
		seen[oid] = struct{}{}
		result = append(result, oid)
	}
	return result
}

func (s Service) classifyHistory(ctx context.Context, repo repository.Repository, commits []Commit, currentOID, upstreamOID string) error {
	// The relationship map is identical for every page of one traversal, so a
	// cache keyed by the (immutable) repository + current + upstream OIDs lets
	// later pages skip the rev-list entirely.
	cacheKey := repo.ID + "\x00" + currentOID + "\x00" + upstreamOID
	if relationships, ok := s.Classification.get(cacheKey); ok {
		applyRelationships(commits, relationships)
		return nil
	}
	result, err := s.Runner.Run(ctx, gitexec.Request{
		Category: gitexec.Category("history"), Repository: repo.ID, Dir: repo.WorktreePath,
		Args: []string{"rev-list", "--left-right", currentOID + "..." + upstreamOID},
	})
	if err != nil {
		return err
	}
	if result.StdoutTruncated {
		// The membership fallback is bounded per page and cannot be cached as a
		// complete relationship map, so leave the cache untouched here.
		return s.classifyVisibleHistoryByAncestry(ctx, repo, commits, currentOID, upstreamOID)
	}
	relationships := make(map[string]string)
	for _, line := range strings.Fields(string(result.Stdout)) {
		if len(line) < 2 || !fullObjectID.MatchString(line[1:]) {
			continue
		}
		switch line[0] {
		case '<':
			relationships[line[1:]] = "outgoing"
		case '>':
			relationships[line[1:]] = "incoming"
		}
	}
	s.Classification.put(cacheKey, relationships)
	applyRelationships(commits, relationships)
	return nil
}

func applyRelationships(commits []Commit, relationships map[string]string) {
	for index := range commits {
		commits[index].State = relationships[commits[index].SHA]
	}
}

// classifyVisibleHistoryByAncestry bounds the work when the full
// symmetric-difference listing was truncated by a very large divergence. It
// issues two rev-list membership queries per page — independent of page size,
// replacing the previous two subprocesses per commit. A visible commit not
// reachable from upstream is outgoing; one not reachable from current is
// incoming. Under extreme divergence a membership walk may itself truncate,
// leaving the deepest commits unclassified (no badge) rather than mislabeled.
func (s Service) classifyVisibleHistoryByAncestry(ctx context.Context, repo repository.Repository, commits []Commit, currentOID, upstreamOID string) error {
	shas := make([]string, len(commits))
	for index := range commits {
		shas[index] = commits[index].SHA
	}
	outgoing, err := s.unreachableSubset(ctx, repo, shas, upstreamOID)
	if err != nil {
		return err
	}
	incoming, err := s.unreachableSubset(ctx, repo, shas, currentOID)
	if err != nil {
		return err
	}
	for index := range commits {
		switch {
		case outgoing[commits[index].SHA]:
			commits[index].State = "outgoing"
		case incoming[commits[index].SHA]:
			commits[index].State = "incoming"
		}
	}
	return nil
}

// unreachableSubset returns the subset of the requested commit OIDs that are not
// reachable from tip, using a single rev-list. The OIDs come straight from git
// log output (full hex), so they cannot be option-like. Ancestors that git also
// emits are ignored — only the requested OIDs are considered.
func (s Service) unreachableSubset(ctx context.Context, repo repository.Repository, shas []string, tip string) (map[string]bool, error) {
	requested := make(map[string]struct{}, len(shas))
	for _, sha := range shas {
		requested[sha] = struct{}{}
	}
	args := append([]string{"rev-list", "--no-walk=unsorted"}, shas...)
	args = append(args, "--not", tip)
	result, err := s.Runner.Run(ctx, gitexec.Request{
		Category: gitexec.Category("history"), Repository: repo.ID, Dir: repo.WorktreePath, Args: args,
	})
	if err != nil {
		return nil, err
	}
	unreachable := make(map[string]bool, len(shas))
	for _, line := range strings.Fields(string(result.Stdout)) {
		if _, ok := requested[line]; ok {
			unreachable[line] = true
		}
	}
	return unreachable, nil
}

func (s Service) CommitDetail(ctx context.Context, repo repository.Repository, sha string) (CommitDetails, error) {
	sha, err := s.requireCommit(ctx, repo, sha)
	if err != nil {
		return CommitDetails{}, err
	}
	format := "%H%x00%h%x00%s%x00%b%x00%an%x00%ae%x00%aI%x00%cn%x00%ce%x00%cI%x00%P%x00%D"
	metadata, err := s.Runner.Run(ctx, gitexec.Request{
		Category: gitexec.Category("commit_detail"), Repository: repo.ID, Dir: repo.WorktreePath,
		Args: []string{"show", "-s", "--decorate=full", "--date=iso-strict", "--format=" + format, sha},
	})
	if err != nil {
		return CommitDetails{}, err
	}
	fields := bytes.Split(bytes.TrimSuffix(metadata.Stdout, []byte{'\n'}), []byte{0})
	if len(fields) != 12 {
		return CommitDetails{}, fmt.Errorf("parse commit %s: expected 12 metadata fields, got %d", sha, len(fields))
	}
	commit := Commit{
		SHA: string(fields[0]), ShortSHA: string(fields[1]), Message: string(fields[2]),
		Description: strings.TrimSpace(string(fields[3])), Author: string(fields[4]), AuthoredAt: string(fields[6]),
		Parents: strings.Fields(string(fields[10])), Lane: 0,
		Refs: parseCommitRefs(string(fields[11])),
	}
	files, err := s.commitFiles(ctx, repo, sha)
	if err != nil {
		return CommitDetails{}, err
	}
	return CommitDetails{
		Commit: commit, Body: string(fields[3]),
		AuthorInfo:  CommitIdentity{Name: string(fields[4]), Email: string(fields[5])},
		Committer:   CommitIdentity{Name: string(fields[7]), Email: string(fields[8])},
		CommittedAt: string(fields[9]), Files: files,
	}, nil
}

func (s Service) CommitDiff(ctx context.Context, repo repository.Repository, sha, path string) (Diff, error) {
	sha, err := s.requireCommit(ctx, repo, sha)
	if err != nil {
		return Diff{}, err
	}
	if path != "" {
		path, err = validatePath(path)
		if err != nil {
			return Diff{}, err
		}
	}
	contextLines := 3
	if path != "" {
		contextLines = fullFileDiffContext
	}
	args := []string{
		"show",
		"--format=",
		"--no-ext-diff",
		"--no-color",
		fmt.Sprintf("--unified=%d", contextLines),
		"--binary",
		sha,
	}
	if path != "" {
		args = append(args, "--", path)
	}
	result, err := s.Runner.Run(ctx, gitexec.Request{
		Category: gitexec.Category("commit_diff"), Repository: repo.ID, Dir: repo.WorktreePath, Args: args,
	})
	if err != nil {
		return Diff{}, err
	}
	diff := parseUnifiedDiff(path, "commit", result.Stdout)
	diff.Truncated = result.StdoutTruncated
	applyDiffLineLimit(&diff, s.MaximumDiffLines)
	return diff, nil
}

func (s Service) requireCommit(ctx context.Context, repo repository.Repository, sha string) (string, error) {
	if !fullObjectID.MatchString(sha) {
		return "", invalidArgumentf("a full hexadecimal commit object ID is required")
	}
	sha = strings.ToLower(sha)
	result, err := s.Runner.Run(ctx, gitexec.Request{
		Category: gitexec.Category("commit_detail"), Repository: repo.ID, Dir: repo.WorktreePath,
		Args: []string{"rev-parse", "--verify", "--end-of-options", sha + "^{commit}"},
	})
	if err != nil {
		// A caller-supplied sha/revision that git cannot resolve is bad input,
		// not an internal failure.
		return "", fmt.Errorf("commit %s does not exist: %w", sha, ErrInvalidArgument)
	}
	resolved := strings.TrimSpace(string(result.Stdout))
	if !fullObjectID.MatchString(resolved) {
		return "", fmt.Errorf("commit %s resolved to an invalid object ID", sha)
	}
	return resolved, nil
}

func (s Service) commitFiles(ctx context.Context, repo repository.Repository, sha string) ([]CommitFileChange, error) {
	nameStatus, err := s.Runner.Run(ctx, gitexec.Request{
		Category: gitexec.Category("commit_detail"), Repository: repo.ID, Dir: repo.WorktreePath,
		Args: []string{"diff-tree", "--root", "--no-commit-id", "--name-status", "-r", "-z", "-M", sha},
	})
	if err != nil {
		return nil, err
	}
	numstat, err := s.Runner.Run(ctx, gitexec.Request{
		Category: gitexec.Category("commit_detail"), Repository: repo.ID, Dir: repo.WorktreePath,
		Args: []string{"diff-tree", "--root", "--no-commit-id", "--numstat", "-r", "-z", "-M", sha},
	})
	if err != nil {
		return nil, err
	}
	files, err := parseNameStatus(nameStatus.Stdout)
	if err != nil {
		return nil, err
	}
	stats, err := parseNumstat(numstat.Stdout)
	if err != nil {
		return nil, err
	}
	for index := range files {
		if stat, exists := stats[files[index].Path]; exists {
			files[index].Additions = stat.additions
			files[index].Deletions = stat.deletions
			files[index].Binary = stat.binary
		}
	}
	return files, nil
}

// parseCommitRefs interprets the %D ref decoration produced with
// --decorate=full, where every ref carries its full path. Remote-tracking refs
// are identified by the refs/remotes/ namespace rather than by guessing from a
// slash, which previously mislabeled slashed local branches (e.g. feature/x) as
// remote.
func parseCommitRefs(raw string) []Ref {
	refs := make([]Ref, 0)
	for _, rawRef := range strings.Split(raw, ",") {
		name := strings.TrimSpace(rawRef)
		if name == "" {
			continue
		}
		kind := "local"
		switch {
		case strings.HasPrefix(name, "HEAD -> "):
			name = strings.TrimPrefix(name, "HEAD -> ")
			kind = "head"
		case name == "HEAD":
			kind = "head"
		case strings.HasPrefix(name, "tag: "):
			name = strings.TrimPrefix(name, "tag: ")
			kind = "tag"
		}
		switch {
		case strings.HasPrefix(name, "refs/remotes/"):
			name = strings.TrimPrefix(name, "refs/remotes/")
			if kind == "local" {
				kind = "remote"
			}
		case strings.HasPrefix(name, "refs/heads/"):
			name = strings.TrimPrefix(name, "refs/heads/")
		case strings.HasPrefix(name, "refs/tags/"):
			name = strings.TrimPrefix(name, "refs/tags/")
			if kind == "local" {
				kind = "tag"
			}
		}
		refs = append(refs, Ref{Name: name, Kind: kind})
	}
	return refs
}

func parseNameStatus(raw []byte) ([]CommitFileChange, error) {
	parts := bytes.Split(raw, []byte{0})
	files := make([]CommitFileChange, 0)
	for index := 0; index < len(parts); {
		part := string(parts[index])
		index++
		if part == "" {
			continue
		}
		// With -z the status is its own NUL-delimited field, so hasPath is always
		// false here; the tab-split branch only guards a hypothetical non-`-z`
		// caller.
		status, path, hasPath := strings.Cut(part, "\t")
		if !hasPath {
			status = part
			if index >= len(parts) || len(parts[index]) == 0 {
				return nil, fmt.Errorf("name-status record %q is missing a path", status)
			}
			path = string(parts[index])
			index++
		}
		change := CommitFileChange{Path: path, Status: commitFileStatus(status)}
		if strings.HasPrefix(status, "R") || strings.HasPrefix(status, "C") {
			if index >= len(parts) || len(parts[index]) == 0 {
				return nil, fmt.Errorf("rename/copy record %q is missing its destination", status)
			}
			change.OriginalPath = path
			change.Path = string(parts[index])
			index++
		}
		files = append(files, change)
	}
	return files, nil
}

type fileStat struct {
	additions int
	deletions int
	binary    bool
}

func parseNumstat(raw []byte) (map[string]fileStat, error) {
	parts := bytes.Split(raw, []byte{0})
	stats := make(map[string]fileStat)
	for index := 0; index < len(parts); index++ {
		if len(parts[index]) == 0 {
			continue
		}
		fields := bytes.SplitN(parts[index], []byte{'\t'}, 3)
		if len(fields) != 3 {
			return nil, fmt.Errorf("malformed numstat record %q", parts[index])
		}
		path := string(fields[2])
		if path == "" {
			if index+2 >= len(parts) {
				return nil, errors.New("rename/copy numstat record is incomplete")
			}
			path = string(parts[index+2])
			index += 2
		}
		stat := fileStat{}
		if string(fields[0]) == "-" || string(fields[1]) == "-" {
			stat.binary = true
		} else {
			stat.additions, _ = strconv.Atoi(string(fields[0]))
			stat.deletions, _ = strconv.Atoi(string(fields[1]))
		}
		stats[path] = stat
	}
	return stats, nil
}

func commitFileStatus(raw string) string {
	if raw == "" {
		return "modified"
	}
	switch raw[0] {
	case 'A':
		return "added"
	case 'D':
		return "deleted"
	case 'R':
		return "renamed"
	case 'C':
		return "copied"
	case 'T':
		return "type-changed"
	default:
		return "modified"
	}
}
