package gitstate_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/carlos-sarmiento/git-view/internal/gitstate"
	"github.com/carlos-sarmiento/git-view/internal/repository"
)

func TestOperationDetectorRealMergeConflict(t *testing.T) {
	f := newGitFixture(t, true)
	f.run("checkout", "-b", "other")
	f.write("tracked.txt", "other\n")
	f.run("commit", "-am", "other")
	f.run("checkout", "main")
	f.write("tracked.txt", "main\n")
	f.run("commit", "-am", "main")
	f.runFails("merge", "other")

	repo := repository.Repository{GitDir: filepath.Join(f.dir, ".git")}
	state, err := (gitstate.OperationDetector{}).Detect(repo, true)
	if err != nil {
		t.Fatal(err)
	}
	if state.Type != repository.OperationMerge || !state.InProgress || state.ContinueReady || !state.AbortAvailable || state.HeadOID == "" {
		t.Fatalf("unexpected merge state: %+v", state)
	}
	f.write("tracked.txt", "resolved\n")
	f.run("add", "--", "tracked.txt")
	state, err = (gitstate.OperationDetector{}).Detect(repo, false)
	if err != nil || !state.ContinueReady {
		t.Fatalf("resolved merge should be continuable: %+v err=%v", state, err)
	}
}

func TestOperationDetectorMetadataStates(t *testing.T) {
	for _, test := range []struct {
		name string
		kind repository.OperationType
		file string
	}{
		{"cherry-pick", repository.OperationCherryPick, "CHERRY_PICK_HEAD"},
		{"revert", repository.OperationRevert, "REVERT_HEAD"},
	} {
		t.Run(test.name, func(t *testing.T) {
			gitDir := t.TempDir()
			if err := os.WriteFile(filepath.Join(gitDir, test.file), []byte("0123456789abcdef\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			state, err := (gitstate.OperationDetector{}).Detect(repository.Repository{GitDir: gitDir}, false)
			if err != nil {
				t.Fatal(err)
			}
			if state.Type != test.kind || !state.InProgress || !state.ContinueReady || !state.AbortAvailable || state.HeadOID != "0123456789abcdef" {
				t.Fatalf("unexpected state: %+v", state)
			}
		})
	}
}

func TestOperationDetectorOctopusMergeHead(t *testing.T) {
	gitDir := t.TempDir()
	first := "1111111111111111111111111111111111111111"
	second := "2222222222222222222222222222222222222222"
	if err := os.WriteFile(filepath.Join(gitDir, "MERGE_HEAD"), []byte(first+"\n"+second+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	state, err := (gitstate.OperationDetector{}).Detect(repository.Repository{GitDir: gitDir}, false)
	if err != nil {
		t.Fatal(err)
	}
	if state.Type != repository.OperationMerge {
		t.Fatalf("unexpected octopus merge type: %+v", state)
	}
	if state.HeadOID != first {
		t.Fatalf("primary head = %q, want %q", state.HeadOID, first)
	}
	if len(state.MergeHeads) != 2 || state.MergeHeads[0] != first || state.MergeHeads[1] != second {
		t.Fatalf("octopus merge heads were not all captured: %#v", state.MergeHeads)
	}
}

func TestOperationDetectorRebaseProgress(t *testing.T) {
	gitDir := t.TempDir()
	rebaseDir := filepath.Join(gitDir, "rebase-merge")
	if err := os.Mkdir(rebaseDir, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, value := range map[string]string{"msgnum": "2\n", "end": "5\n"} {
		if err := os.WriteFile(filepath.Join(rebaseDir, name), []byte(value), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(gitDir, "REBASE_HEAD"), []byte("feedface\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	state, err := (gitstate.OperationDetector{}).Detect(repository.Repository{GitDir: gitDir}, true)
	if err != nil {
		t.Fatal(err)
	}
	if state.Type != repository.OperationRebase || state.CurrentStep != 2 || state.TotalSteps != 5 || state.ContinueReady || state.HeadOID != "feedface" {
		t.Fatalf("unexpected rebase state: %+v", state)
	}
}

func TestOperationDetectorCleanRepository(t *testing.T) {
	state, err := (gitstate.OperationDetector{}).Detect(repository.Repository{GitDir: t.TempDir()}, false)
	if err != nil {
		t.Fatal(err)
	}
	if state.Type != repository.OperationNone || state.InProgress || state.AbortAvailable {
		t.Fatalf("unexpected clean state: %+v", state)
	}
}
