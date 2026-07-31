package repository

import "time"

// Repository is the stable identity and user-facing metadata for one working
// tree. Linked worktrees are represented by separate Repository values.
type Repository struct {
	ID           string               `json:"id"`
	WorktreePath string               `json:"worktreePath"`
	GitDir       string               `json:"gitDir"`
	CommonGitDir string               `json:"commonGitDir"`
	RootID       string               `json:"rootId"`
	DisplayName  string               `json:"displayName"`
	Alias        string               `json:"alias,omitempty"`
	Worktree     WorktreeRelationship `json:"worktree"`
	DiscoveredAt time.Time            `json:"discoveredAt"`
	LastSeenAt   time.Time            `json:"lastSeenAt"`
	Stale        bool                 `json:"stale"`
}

type WorktreeRelationship struct {
	IsLinked     bool   `json:"isLinked"`
	MainWorktree string `json:"mainWorktree,omitempty"`
}

type BranchState struct {
	Name     string `json:"name,omitempty"`
	OID      string `json:"oid,omitempty"`
	Upstream string `json:"upstream,omitempty"`
	Detached bool   `json:"detached"`
	Unborn   bool   `json:"unborn"`
	Ahead    int    `json:"ahead"`
	Behind   int    `json:"behind"`
}

type ChangeStatus string

const (
	ChangeUnchanged   ChangeStatus = "unchanged"
	ChangeModified    ChangeStatus = "modified"
	ChangeTypeChanged ChangeStatus = "type_changed"
	ChangeAdded       ChangeStatus = "added"
	ChangeDeleted     ChangeStatus = "deleted"
	ChangeRenamed     ChangeStatus = "renamed"
	ChangeCopied      ChangeStatus = "copied"
	ChangeUnmerged    ChangeStatus = "unmerged"
	ChangeUntracked   ChangeStatus = "untracked"
)

type ConflictKind string

const (
	ConflictNone          ConflictKind = ""
	ConflictBothDeleted   ConflictKind = "both_deleted"
	ConflictAddedByUs     ConflictKind = "added_by_us"
	ConflictDeletedByThem ConflictKind = "deleted_by_them"
	ConflictAddedByThem   ConflictKind = "added_by_them"
	ConflictDeletedByUs   ConflictKind = "deleted_by_us"
	ConflictBothAdded     ConflictKind = "both_added"
	ConflictBothModified  ConflictKind = "both_modified"
	ConflictUnknown       ConflictKind = "unknown"
)

type ConflictStage struct {
	Mode string `json:"mode,omitempty"`
	OID  string `json:"oid,omitempty"`
}

type ConflictStages struct {
	Base   ConflictStage `json:"base"`
	Ours   ConflictStage `json:"ours"`
	Theirs ConflictStage `json:"theirs"`
}

type SubmoduleState struct {
	IsSubmodule      bool `json:"isSubmodule"`
	CommitChanged    bool `json:"commitChanged"`
	TrackedModified  bool `json:"trackedModified"`
	UntrackedContent bool `json:"untrackedContent"`
}

type FileChange struct {
	Path           string          `json:"path"`
	OriginalPath   string          `json:"originalPath,omitempty"`
	IndexStatus    ChangeStatus    `json:"indexStatus"`
	WorktreeStatus ChangeStatus    `json:"worktreeStatus"`
	Conflict       ConflictKind    `json:"conflict,omitempty"`
	ConflictStages *ConflictStages `json:"conflictStages,omitempty"`
	Submodule      SubmoduleState  `json:"submodule"`
	Binary         *bool           `json:"binary,omitempty"`
	Additions      *int            `json:"additions,omitempty"`
	Deletions      *int            `json:"deletions,omitempty"`
	Size           *int64          `json:"size,omitempty"`
	DiffTruncated  bool            `json:"diffTruncated"`
}

type StatusCounts struct {
	Staged    int `json:"staged"`
	Unstaged  int `json:"unstaged"`
	Untracked int `json:"untracked"`
	Conflicts int `json:"conflicts"`
}

type RepositoryStatus struct {
	Branch  BranchState  `json:"branch"`
	Changes []FileChange `json:"changes"`
	Counts  StatusCounts `json:"counts"`
	Clean   bool         `json:"clean"`
}

type OperationType string

const (
	OperationNone       OperationType = "none"
	OperationMerge      OperationType = "merge"
	OperationRebase     OperationType = "rebase"
	OperationCherryPick OperationType = "cherry_pick"
	OperationRevert     OperationType = "revert"
)

type OperationState struct {
	Type           OperationType `json:"type"`
	InProgress     bool          `json:"inProgress"`
	ContinueReady  bool          `json:"continueReady"`
	AbortAvailable bool          `json:"abortAvailable"`
	CurrentStep    int           `json:"currentStep,omitempty"`
	TotalSteps     int           `json:"totalSteps,omitempty"`
	// HeadOID is the primary operation head (the first MERGE_HEAD for a merge,
	// REBASE_HEAD for a rebase, etc.). MergeHeads carries every head of an
	// octopus merge (one OID per MERGE_HEAD line); it is empty for non-merge and
	// two-parent merge operations that already fit in HeadOID.
	HeadOID    string   `json:"headOid,omitempty"`
	MergeHeads []string `json:"mergeHeads,omitempty"`
}

type AttentionState string

const (
	AttentionClean          AttentionState = "clean"
	AttentionDirty          AttentionState = "dirty"
	AttentionNeedsAttention AttentionState = "attention"
)

type RepositorySummary struct {
	Repository     Repository      `json:"repository"`
	Branch         BranchState     `json:"branch"`
	Counts         StatusCounts    `json:"counts"`
	Operation      OperationState  `json:"operation"`
	Attention      AttentionState  `json:"attention"`
	LastActivityAt *time.Time      `json:"lastActivityAt,omitempty"`
	LastSuccess    *OperationBrief `json:"lastSuccess,omitempty"`
	LastFailure    *OperationBrief `json:"lastFailure,omitempty"`
	Pinned         bool            `json:"pinned"`
	Group          string          `json:"group,omitempty"`
}

type OperationBrief struct {
	ID          string    `json:"id"`
	Kind        string    `json:"kind"`
	CompletedAt time.Time `json:"completedAt"`
	Summary     string    `json:"summary"`
}
