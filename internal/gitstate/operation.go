package gitstate

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/carlos-sarmiento/git-view/internal/repository"
)

type OperationDetector struct{}

func (OperationDetector) Detect(repo repository.Repository, hasConflicts bool) (repository.OperationState, error) {
	if repo.GitDir == "" {
		return repository.OperationState{}, fmt.Errorf("detect operation: git directory is empty")
	}
	state := repository.OperationState{Type: repository.OperationNone}

	rebaseDir := ""
	for _, name := range []string{"rebase-merge", "rebase-apply"} {
		candidate := filepath.Join(repo.GitDir, name)
		info, err := os.Stat(candidate)
		if err == nil && info.IsDir() {
			rebaseDir = candidate
			break
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return repository.OperationState{}, fmt.Errorf("inspect rebase state %q: %w", candidate, err)
		}
	}
	if rebaseDir != "" {
		state = activeOperation(repository.OperationRebase, !hasConflicts)
		state.CurrentStep, state.TotalSteps = rebaseProgress(rebaseDir)
		state.HeadOID = readOptional(filepath.Join(repo.GitDir, "REBASE_HEAD"))
		return state, nil
	}

	checks := []struct {
		file string
		kind repository.OperationType
	}{
		{"MERGE_HEAD", repository.OperationMerge},
		{"CHERRY_PICK_HEAD", repository.OperationCherryPick},
		{"REVERT_HEAD", repository.OperationRevert},
	}
	for _, check := range checks {
		path := filepath.Join(repo.GitDir, check.file)
		value, present, err := readStateFile(path)
		if err != nil {
			return repository.OperationState{}, err
		}
		if present {
			state = activeOperation(check.kind, !hasConflicts)
			fields := strings.Fields(value)
			if len(fields) == 0 {
				return repository.OperationState{}, fmt.Errorf("git operation state %q is empty", path)
			}
			// MERGE_HEAD lists one OID per line for an octopus merge. Record the
			// first as the primary head and keep every head in MergeHeads so state
			// tokens and display reflect all merged parents instead of dropping any.
			state.HeadOID = fields[0]
			if check.kind == repository.OperationMerge && len(fields) > 1 {
				state.MergeHeads = fields
			}
			return state, nil
		}
	}
	return state, nil
}

func activeOperation(kind repository.OperationType, continueReady bool) repository.OperationState {
	return repository.OperationState{
		Type:           kind,
		InProgress:     true,
		ContinueReady:  continueReady,
		AbortAvailable: true,
	}
}

func rebaseProgress(dir string) (current, total int) {
	current = readOptionalInt(filepath.Join(dir, "msgnum"))
	total = readOptionalInt(filepath.Join(dir, "end"))
	if current == 0 {
		current = readOptionalInt(filepath.Join(dir, "next"))
	}
	if total == 0 {
		total = readOptionalInt(filepath.Join(dir, "last"))
	}
	return current, total
}

func readOptionalInt(path string) int {
	value := readOptional(path)
	number, _ := strconv.Atoi(value)
	return number
}

func readOptional(path string) string {
	value, present, _ := readStateFile(path)
	if !present {
		return ""
	}
	return strings.TrimSpace(value)
}

func readStateFile(path string) (value string, present bool, err error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("read git operation state %q: %w", path, err)
	}
	return strings.TrimSpace(string(raw)), true, nil
}
