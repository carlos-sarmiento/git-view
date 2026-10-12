export type AttentionFilter =
  | "all"
  | "attention"
  | "dirty"
  | "staged"
  | "conflicted"
  | "ahead"
  | "behind"
  | "detached"
  | "interrupted"
  | "clean";

export type RepositoryHealth = "clean" | "dirty" | "attention" | "stale";
export type OperationState = "merge" | "rebase" | "cherry-pick" | "revert" | null;

export interface ChangeCounts {
  staged: number;
  unstaged: number;
  untracked: number;
  conflicted: number;
}

export interface RepositorySummary {
  id: string;
  name: string;
  alias?: string;
  path: string;
  filesystemPath?: string;
  rootName: string;
  group?: string;
  pinned: boolean;
  branch: string | null;
  detachedSha?: string;
  upstream?: string;
  ahead: number;
  behind: number;
  health: RepositoryHealth;
  counts: ChangeCounts;
  operationState: OperationState;
  lastActivity: string;
  remote?: string;
  lastOperation?: {
    kind: string;
    state: "succeeded" | "failed";
    completedAt: string;
  };
  worktree?: {
    isLinked: boolean;
    mainRepositoryId?: string;
  };
  submodule?: {
    isSubmodule: boolean;
    parentRepositoryId?: string;
  };
}

export interface RepositoryDetail extends RepositorySummary {
  gitDirectory: string;
  commonGitDirectory: string;
  worktreeLabel?: string;
}

export type FileStatus = "modified" | "added" | "deleted" | "renamed" | "untracked" | "conflicted";

export interface FileChange {
  path: string;
  originalPath?: string;
  status: FileStatus;
  staged: boolean;
  unstaged: boolean;
  conflict?: string;
  additions?: number;
  deletions?: number;
  binary?: boolean;
}

export interface RepositoryStatus {
  repositoryId: string;
  files: FileChange[];
  refreshedAt: string;
}

export interface TreeNode {
  name: string;
  path: string;
  type: "file" | "directory";
  status?: FileStatus;
  children?: TreeNode[];
}

export interface FileContent {
  path: string;
  language: string;
  content: string;
  size: number;
  truncated: boolean;
}

export interface DiffLine {
  oldNumber?: number;
  newNumber?: number;
  kind: "context" | "addition" | "deletion" | "header";
  content: string;
}

export interface DiffHunk {
  id: string;
  header: string;
  lines: DiffLine[];
  collapsedBefore?: number;
}

export interface FileDiff {
  path: string;
  baseline: "staged" | "unstaged" | "commit";
  binary: boolean;
  truncated: boolean;
  oldContent?: string;
  newContent?: string;
  hunks: DiffHunk[];
}

export interface CommitRef {
  name: string;
  kind: "current" | "local" | "remote" | "tag";
}

export interface CommitSummary {
  sha: string;
  shortSha: string;
  message: string;
  description?: string;
  author: string;
  authoredAt: string;
  parents: string[];
  lane: number;
  refs: CommitRef[];
  state?: "incoming" | "outgoing";
  additions?: number;
  deletions?: number;
}

export interface CommitPage {
  items: CommitSummary[];
  nextCursor?: string;
}

export interface CommitIdentity {
  name: string;
  email: string;
}

export interface CommitFileChange {
  path: string;
  originalPath?: string;
  status: FileStatus | "copied" | "type-changed" | "unchanged" | "unmerged" | "ignored";
  additions?: number;
  deletions?: number;
  binary?: boolean;
}

export interface CommitDetail extends CommitSummary {
  body: string;
  authorInfo?: CommitIdentity;
  committer: CommitIdentity;
  committedAt?: string;
  changedFiles: CommitFileChange[];
}

export interface Branch {
  name: string;
  kind: "local" | "remote";
  current: boolean;
  upstream?: string;
  ahead: number;
  behind: number;
}

export interface BranchList {
  items: Branch[];
  remotes: string[];
}

export type OperationStatus = "queued" | "running" | "succeeded" | "failed" | "cancelled";

export interface OperationStateSnapshot {
  capturedAt: string;
  headOid?: string | null;
  branch?:
    | string
    | null
    | {
        name?: string;
        upstream?: string;
        detached: boolean;
        unborn: boolean;
        ahead: number;
        behind: number;
      };
  counts?: ChangeCounts;
  interrupted?:
    | OperationState
    | {
        type?: string;
        inProgress: boolean;
        continueReady: boolean;
        abortAvailable: boolean;
        currentStep?: number;
        totalSteps?: number;
        headOid?: string;
      };
  captureError?: string;
}

export interface GitOperation {
  id: string;
  repositoryId: string;
  repositoryName: string;
  kind: string;
  label: string;
  status: OperationStatus;
  createdAt: string;
  completedAt?: string;
  durationMs?: number;
  phase?: string;
  summary?: string;
  stdout?: string;
  stderr?: string;
  cancellable?: boolean;
  followUpRequired?: boolean;
  stateBefore?: OperationStateSnapshot;
  stateAfter?: OperationStateSnapshot;
}

export interface InterruptedOperationState {
  active: Exclude<OperationState, null> | null;
  canContinue: boolean;
  canAbort: boolean;
  conflicts: string[];
  stateToken?: string;
}

export interface DiscardPreview {
  mode: "tracked-to-index" | "tracked-to-head" | "delete-untracked";
  paths: string[];
  stateToken: string;
}

export interface RepositoryMetadataPatch {
  alias?: string;
  group?: string;
  pinned?: boolean;
}

export interface ScanSummary {
  id: string;
  status: "running" | "completed" | "failed" | "cancelled";
  visited: number;
  found: number;
  excluded: number;
  inaccessible: number;
  startedAt: string;
  completedAt?: string;
  error?: string;
}

// A single scan with its skip and error report, from GET /api/v1/scans/{id}.
export interface ScanDetail extends ScanSummary {
  report: {
    excluded: Array<{ rootId: string; path: string; reason: string; category?: string }>;
    errors: Array<{ rootId: string; path: string; error: string }>;
  };
}

export interface PublicRoot {
  id: string;
  name: string;
}

export interface PublicConfig {
  roots: PublicRoot[];
  limits: {
    maxDiffBytes: number;
    maxDiffLines: number;
    maxFileViewBytes: number;
  };
  refresh: {
    dashboardIntervalMs: number;
    activeRepositoryDebounceMs: number;
  };
}

export interface UIPreferenceRecord {
  key: "ui";
  value: unknown;
  updatedAt: string;
}

export interface Exclusion {
  id: string;
  rootId: string;
  relativePath: string;
  reason: string;
  createdAt: string;
}
