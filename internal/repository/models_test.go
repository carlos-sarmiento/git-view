package repository

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestCoreModelsJSONSerialization(t *testing.T) {
	now := time.Date(2026, 7, 25, 12, 34, 56, 0, time.UTC)
	binary := true
	additions, deletions := 3, 1
	status := RepositoryStatus{
		Branch: BranchState{Name: "feature/雪", OID: "abc", Upstream: "origin/feature/雪", Ahead: 2, Behind: 1},
		Changes: []FileChange{{
			Path: "line\nbreak.txt", IndexStatus: ChangeModified, WorktreeStatus: ChangeModified,
			Binary: &binary, Additions: &additions, Deletions: &deletions,
		}},
		Counts: StatusCounts{Staged: 1, Unstaged: 1},
	}
	summary := RepositorySummary{
		Repository: Repository{ID: "repo_abc", WorktreePath: "/repo", GitDir: "/repo/.git", CommonGitDir: "/repo/.git", RootID: "root", DisplayName: "repo", DiscoveredAt: now, LastSeenAt: now},
		Branch:     status.Branch, Counts: status.Counts,
		Operation: OperationState{Type: OperationRebase, InProgress: true, AbortAvailable: true, CurrentStep: 2, TotalSteps: 3},
		Attention: AttentionNeedsAttention, Pinned: true,
	}
	for name, value := range map[string]any{"status": status, "summary": summary} {
		t.Run(name, func(t *testing.T) {
			raw, err := json.Marshal(value)
			if err != nil {
				t.Fatal(err)
			}
			for _, key := range []string{`"branch"`, `"counts"`} {
				if !strings.Contains(string(raw), key) {
					t.Fatalf("missing stable JSON key %s in %s", key, raw)
				}
			}
			if !json.Valid(raw) {
				t.Fatalf("invalid JSON: %s", raw)
			}
		})
	}
}
