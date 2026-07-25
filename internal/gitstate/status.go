// Package gitstate parses machine-oriented Git output and detects state from
// Git metadata. Parsers never depend on localized, human-oriented messages.
package gitstate

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/carlos-sarmiento/git-view/internal/repository"
)

func ParsePorcelainV2(raw []byte) (repository.RepositoryStatus, error) {
	status := repository.RepositoryStatus{
		Changes: make([]repository.FileChange, 0),
	}
	records := strings.Split(string(raw), "\x00")
	for index := 0; index < len(records); index++ {
		record := records[index]
		if record == "" {
			continue
		}
		if strings.HasPrefix(record, "# ") {
			if err := parseHeader(record, &status.Branch); err != nil {
				return repository.RepositoryStatus{}, err
			}
			continue
		}

		var change repository.FileChange
		var err error
		switch record[0] {
		case '1':
			change, err = parseOrdinary(record)
		case '2':
			if index+1 >= len(records) {
				return repository.RepositoryStatus{}, fmt.Errorf("porcelain v2 rename record is missing original path")
			}
			change, err = parseRename(record, records[index+1])
			index++
		case 'u':
			change, err = parseUnmerged(record)
		case '?':
			change, err = parseUntracked(record)
		case '!':
			continue
		default:
			err = fmt.Errorf("unsupported porcelain v2 record type %q", record[0])
		}
		if err != nil {
			return repository.RepositoryStatus{}, err
		}
		status.Changes = append(status.Changes, change)
		countChange(&status.Counts, change)
	}
	status.Clean = len(status.Changes) == 0
	return status, nil
}

func ParseBranchHeaders(raw []byte) (repository.BranchState, error) {
	branch := repository.BranchState{}
	text := strings.ReplaceAll(string(raw), "\x00", "\n")
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if err := parseHeader(line, &branch); err != nil {
			return repository.BranchState{}, err
		}
	}
	return branch, nil
}

func ParseAheadBehind(raw []byte) (ahead, behind int, err error) {
	fields := strings.Fields(string(raw))
	if len(fields) != 2 {
		return 0, 0, fmt.Errorf("expected ahead/behind pair, got %q", strings.TrimSpace(string(raw)))
	}
	ahead, err = strconv.Atoi(fields[0])
	if err != nil || ahead < 0 {
		return 0, 0, fmt.Errorf("invalid ahead count %q", fields[0])
	}
	behind, err = strconv.Atoi(fields[1])
	if err != nil || behind < 0 {
		return 0, 0, fmt.Errorf("invalid behind count %q", fields[1])
	}
	return ahead, behind, nil
}

func parseHeader(record string, branch *repository.BranchState) error {
	key, value, ok := strings.Cut(strings.TrimPrefix(record, "# "), " ")
	if !ok {
		return fmt.Errorf("malformed porcelain v2 header %q", record)
	}
	switch key {
	case "branch.oid":
		if value == "(initial)" {
			branch.Unborn = true
			branch.OID = ""
		} else {
			branch.OID = value
		}
	case "branch.head":
		if value == "(detached)" {
			branch.Detached = true
			branch.Name = ""
		} else {
			branch.Name = value
		}
	case "branch.upstream":
		branch.Upstream = value
	case "branch.ab":
		fields := strings.Fields(value)
		if len(fields) != 2 || !strings.HasPrefix(fields[0], "+") || !strings.HasPrefix(fields[1], "-") {
			return fmt.Errorf("malformed branch.ab header %q", record)
		}
		ahead, err := strconv.Atoi(strings.TrimPrefix(fields[0], "+"))
		if err != nil || ahead < 0 {
			return fmt.Errorf("invalid ahead count in %q", record)
		}
		behind, err := strconv.Atoi(strings.TrimPrefix(fields[1], "-"))
		if err != nil || behind < 0 {
			return fmt.Errorf("invalid behind count in %q", record)
		}
		branch.Ahead = ahead
		branch.Behind = behind
	}
	return nil
}

func parseOrdinary(record string) (repository.FileChange, error) {
	fields := strings.SplitN(record, " ", 9)
	if len(fields) != 9 || len(fields[1]) != 2 || fields[8] == "" {
		return repository.FileChange{}, fmt.Errorf("malformed ordinary porcelain v2 record %q", record)
	}
	indexStatus, err := parseStatusCode(fields[1][0])
	if err != nil {
		return repository.FileChange{}, err
	}
	worktreeStatus, err := parseStatusCode(fields[1][1])
	if err != nil {
		return repository.FileChange{}, err
	}
	return repository.FileChange{
		Path:           fields[8],
		IndexStatus:    indexStatus,
		WorktreeStatus: worktreeStatus,
		Submodule:      parseSubmodule(fields[2]),
	}, nil
}

func parseRename(record, originalPath string) (repository.FileChange, error) {
	fields := strings.SplitN(record, " ", 10)
	if len(fields) != 10 || len(fields[1]) != 2 || originalPath == "" {
		return repository.FileChange{}, fmt.Errorf("malformed rename/copy porcelain v2 record %q", record)
	}
	indexStatus, err := parseStatusCode(fields[1][0])
	if err != nil {
		return repository.FileChange{}, err
	}
	worktreeStatus, err := parseStatusCode(fields[1][1])
	if err != nil {
		return repository.FileChange{}, err
	}
	return repository.FileChange{
		Path:           fields[9],
		OriginalPath:   originalPath,
		IndexStatus:    indexStatus,
		WorktreeStatus: worktreeStatus,
		Submodule:      parseSubmodule(fields[2]),
	}, nil
}

func parseUnmerged(record string) (repository.FileChange, error) {
	fields := strings.SplitN(record, " ", 11)
	if len(fields) != 11 || len(fields[1]) != 2 {
		return repository.FileChange{}, fmt.Errorf("malformed unmerged porcelain v2 record %q", record)
	}
	indexStatus, err := parseStatusCode(fields[1][0])
	if err != nil {
		return repository.FileChange{}, err
	}
	worktreeStatus, err := parseStatusCode(fields[1][1])
	if err != nil {
		return repository.FileChange{}, err
	}
	return repository.FileChange{
		Path:           fields[10],
		IndexStatus:    indexStatus,
		WorktreeStatus: worktreeStatus,
		Conflict:       parseConflict(fields[1]),
		ConflictStages: &repository.ConflictStages{
			Base:   repository.ConflictStage{Mode: fields[3], OID: fields[7]},
			Ours:   repository.ConflictStage{Mode: fields[4], OID: fields[8]},
			Theirs: repository.ConflictStage{Mode: fields[5], OID: fields[9]},
		},
		Submodule: parseSubmodule(fields[2]),
	}, nil
}

func parseUntracked(record string) (repository.FileChange, error) {
	if len(record) < 3 || record[1] != ' ' {
		return repository.FileChange{}, fmt.Errorf("malformed untracked porcelain v2 record %q", record)
	}
	return repository.FileChange{
		Path:           record[2:],
		IndexStatus:    repository.ChangeUnchanged,
		WorktreeStatus: repository.ChangeUntracked,
	}, nil
}

func parseStatusCode(code byte) (repository.ChangeStatus, error) {
	switch code {
	case '.':
		return repository.ChangeUnchanged, nil
	case 'M':
		return repository.ChangeModified, nil
	case 'T':
		return repository.ChangeTypeChanged, nil
	case 'A':
		return repository.ChangeAdded, nil
	case 'D':
		return repository.ChangeDeleted, nil
	case 'R':
		return repository.ChangeRenamed, nil
	case 'C':
		return repository.ChangeCopied, nil
	case 'U':
		return repository.ChangeUnmerged, nil
	case '?':
		return repository.ChangeUntracked, nil
	default:
		return "", fmt.Errorf("unsupported porcelain v2 status code %q", code)
	}
}

func parseConflict(pair string) repository.ConflictKind {
	switch pair {
	case "DD":
		return repository.ConflictBothDeleted
	case "AU":
		return repository.ConflictAddedByUs
	case "UD":
		return repository.ConflictDeletedByThem
	case "UA":
		return repository.ConflictAddedByThem
	case "DU":
		return repository.ConflictDeletedByUs
	case "AA":
		return repository.ConflictBothAdded
	case "UU":
		return repository.ConflictBothModified
	default:
		return repository.ConflictUnknown
	}
}

func parseSubmodule(field string) repository.SubmoduleState {
	if len(field) != 4 || field[0] != 'S' {
		return repository.SubmoduleState{}
	}
	return repository.SubmoduleState{
		IsSubmodule:      true,
		CommitChanged:    field[1] == 'C',
		TrackedModified:  field[2] == 'M',
		UntrackedContent: field[3] == 'U',
	}
}

func countChange(counts *repository.StatusCounts, change repository.FileChange) {
	if change.Conflict != repository.ConflictNone {
		counts.Conflicts++
		return
	}
	if change.IndexStatus != repository.ChangeUnchanged {
		counts.Staged++
	}
	if change.WorktreeStatus == repository.ChangeUntracked {
		counts.Untracked++
	} else if change.WorktreeStatus != repository.ChangeUnchanged {
		counts.Unstaged++
	}
}
