import {
  getMockRepository,
  getMockCommitDetail,
  getMockScanDetail,
  mockBranches,
  mockCommits,
  mockDiff,
  mockExclusions,
  mockFileContent,
  mockOperations,
  mockPublicConfig,
  mockRepositories,
  mockScans,
  mockStatus,
  mockTree,
} from "./mock";
import type {
  Branch,
  BranchList,
  CommitDetail,
  CommitFileChange,
  CommitIdentity,
  CommitPage,
  CommitSummary,
  Exclusion,
  FileChange,
  FileContent,
  FileDiff,
  GitOperation,
  InterruptedOperationState,
  OperationStateSnapshot,
  PublicConfig,
  RepositoryDetail,
  RepositoryMetadataPatch,
  RepositoryStatus,
  RepositorySummary,
  ScanDetail,
  ScanSummary,
  TreeNode,
  UIPreferenceRecord,
  DiscardPreview,
} from "./types";

const apiMode = import.meta.env.VITE_API_MODE ?? (import.meta.env.DEV ? "auto" : "live");

interface ProblemResponse {
  title?: string;
  detail?: string;
  gitFailure?: { summary?: string; followUp?: string };
}

export class ApiError extends Error {
  constructor(
    message: string,
    readonly status: number,
    readonly detail = message,
    readonly followUp?: string,
  ) {
    super(message);
    this.name = "ApiError";
  }
}

// Raised when fetch() itself rejects: the request never produced an HTTP
// response (DNS failure, refused connection, offline, blocked redirect).
export class NetworkError extends Error {
  constructor(message = "The GitViewer server could not be reached", options?: ErrorOptions) {
    super(message, options);
    this.name = "NetworkError";
  }
}

const requestTimeoutMs = 30_000;
const timeoutMessage = "Request timed out";

function isAbortError(error: unknown): boolean {
  return (
    typeof error === "object" &&
    error !== null &&
    (error as { name?: string }).name === "AbortError"
  );
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const isMutation = Boolean(init?.method && init.method.toUpperCase() !== "GET");
  const hasBody = init?.body != null;

  const controller = new AbortController();
  const timeout = setTimeout(
    () => controller.abort(new DOMException(timeoutMessage, "AbortError")),
    requestTimeoutMs,
  );
  (timeout as { unref?: () => void }).unref?.();
  if (init?.signal) {
    if (init.signal.aborted) controller.abort(init.signal.reason);
    else
      init.signal.addEventListener("abort", () => controller.abort(init.signal?.reason), {
        once: true,
      });
  }

  try {
    let response: Response;
    try {
      response = await fetch(path, {
        ...init,
        signal: controller.signal,
        headers: {
          ...(hasBody ? { "Content-Type": "application/json" } : {}),
          ...(isMutation ? { "X-GitViewer-Request": "mutation" } : {}),
          ...init?.headers,
        },
      });
    } catch (error) {
      if (isAbortError(error)) throw error;
      throw new NetworkError(undefined, { cause: error });
    }

    if (!response.ok) {
      const raw = await response.text();
      let problem: ProblemResponse = {};
      try {
        problem = JSON.parse(raw) as ProblemResponse;
      } catch {
        problem = { detail: plainTextDetail(raw) };
      }
      const detail =
        problem.detail ||
        problem.gitFailure?.summary ||
        problem.title ||
        response.statusText ||
        `HTTP ${response.status}`;
      throw new ApiError(detail, response.status, detail, problem.gitFailure?.followUp);
    }

    if (response.status === 204) return undefined as T;
    try {
      return (await response.json()) as T;
    } catch (error) {
      if (isAbortError(error)) throw error;
      // A 200 that is not JSON usually means something in front of GitViewer
      // (a sign-in page, captive portal, or misrouted proxy) answered instead.
      const contentType = response.headers.get("Content-Type")?.split(";")[0] || "unknown type";
      const detail = response.redirected
        ? `The request was redirected and returned ${contentType} instead of GitViewer data. An authentication proxy may require signing in again.`
        : `The server returned ${contentType} instead of GitViewer data.`;
      throw new ApiError(detail, response.status, detail);
    }
  } finally {
    clearTimeout(timeout);
  }
}

// Keeps short plain-text bodies (e.g. "untrusted host") and drops HTML error
// pages, which say nothing useful once flattened into a message.
function plainTextDetail(raw: string): string {
  const text = raw.trim();
  if (!text || text.length > 300 || /^<(!doctype|html|\?xml)/i.test(text)) return "";
  return text;
}

export type RequestFailureKind =
  "offline" | "unreachable" | "timeout" | "auth" | "rejected" | "server" | "unknown";

export interface RequestFailure {
  kind: RequestFailureKind;
  status?: number;
  title: string;
  detail: string;
}

// Turns a failed query into user-facing copy that separates "the request never
// reached the server" from "the server (or a proxy in front of it) answered
// with an error", so a failed load is never mistaken for empty data.
export function describeRequestFailure(error: unknown): RequestFailure {
  const offline = typeof navigator !== "undefined" && navigator.onLine === false;
  if (error instanceof ApiError) {
    const status = error.status;
    if (status === 401 || status === 403)
      return {
        kind: "auth",
        status,
        title: `Access denied (HTTP ${status})`,
        detail: `${error.message.replace(/\.$/, "")}. The server or an authentication proxy rejected the request; sign in again or check access rules.`,
      };
    if (status >= 500)
      return {
        kind: "server",
        status,
        title: `Server error (HTTP ${status})`,
        detail: `Server response: ${error.message}`,
      };
    if (status >= 400)
      return {
        kind: "rejected",
        status,
        title: `Request rejected (HTTP ${status})`,
        detail: `Server response: ${error.message}`,
      };
    return {
      kind: "unknown",
      status,
      title: `Unexpected response (HTTP ${status})`,
      detail: `Server response: ${error.message}`,
    };
  }
  if (error instanceof NetworkError || offline)
    return offline
      ? {
          kind: "offline",
          title: "You are offline",
          detail:
            "This device has no network connection. GitViewer will reconnect when it returns.",
        }
      : {
          kind: "unreachable",
          title: "GitViewer server unreachable",
          detail:
            "The request never reached the server. Check the network connection, DNS, and that the GitViewer service is running.",
        };
  if (isAbortError(error) && (error as Error).message === timeoutMessage)
    return {
      kind: "timeout",
      title: "GitViewer server did not respond",
      detail: `The request timed out after ${requestTimeoutMs / 1000} seconds.`,
    };
  return {
    kind: "unknown",
    title: "Request failed",
    detail: error instanceof Error && error.message ? error.message : "An unknown error occurred.",
  };
}

async function withFallback<T>(live: () => Promise<T>, mock: () => T | Promise<T>): Promise<T> {
  if (apiMode === "mock") return mock();
  try {
    return await live();
  } catch (error) {
    // A cancelled request (unmount, superseded refetch) is not a live-API
    // failure, so it must propagate instead of injecting mock data.
    if (isAbortError(error)) throw error;
    if (apiMode !== "auto") throw error;
    return mock();
  }
}

async function withMutationFallback<T>(
  live: () => Promise<T>,
  mock: () => T | Promise<T>,
): Promise<T> {
  if (apiMode === "mock") return mock();
  try {
    return await live();
  } catch (error) {
    if (isAbortError(error)) throw error;
    if (apiMode === "auto" && !(error instanceof ApiError)) return mock();
    throw error;
  }
}

function unwrapList<T>(value: T[] | Record<string, T[]>): T[] {
  if (Array.isArray(value)) return value;
  return Object.values(value).find(Array.isArray) ?? [];
}

interface RawBranchState {
  name?: string;
  detached: boolean;
  unborn: boolean;
  headSha?: string;
}

interface RawOperationSummary {
  kind: string;
  state: "queued" | "running" | "succeeded" | "failed" | "cancelled";
  createdAt: string;
  completedAt?: string;
}

interface RawRepository {
  id: string;
  displayName: string;
  alias?: string;
  relativePath?: string;
  rootId: string;
  branch: RawBranchState;
  upstream?: string;
  ahead: number;
  behind: number;
  counts: RepositorySummary["counts"];
  interruptedOperation?: RepositorySummary["operationState"];
  attention: string[];
  lastActivityAt?: string | null;
  latestOperation?: RawOperationSummary | null;
  pinned: boolean;
  group?: string;
  stale: boolean;
  canonicalWorktreePath?: string;
  canonicalGitDirectory?: string;
  canonicalCommonGitDirectory?: string;
  worktree?: RepositorySummary["worktree"];
  submodule?: RepositorySummary["submodule"];
}

interface RawFileChange {
  path: string;
  originalPath?: string;
  indexStatus: string;
  worktreeStatus: string;
  conflict: { conflicted: boolean; stages: number[] };
  binary: boolean;
  additions?: number;
  deletions?: number;
}

interface RawRepositoryStatus {
  repoId: string;
  generatedAt: string;
  changes: RawFileChange[];
}

interface RawTreeEntry {
  name: string;
  path: string;
  kind?: "file" | "directory" | "symlink" | "submodule";
  type?: "file" | "directory";
  status?: string;
  children?: RawTreeEntry[];
}

interface RawTreeListing {
  entries: RawTreeEntry[];
}

interface RawFileContent {
  path: string;
  content?: string;
  mediaType?: string;
  sizeBytes: number;
  truncated: boolean;
}

interface RawDiff {
  binary: boolean;
  truncated: boolean;
  files: Array<{
    oldPath: string;
    newPath: string;
    binary: boolean;
    hunks: Array<{
      header: string;
      lines: Array<{
        oldLine?: number;
        newLine?: number;
        kind: "context" | "addition" | "deletion" | "no-newline";
        content: string;
      }>;
    }>;
  }>;
}

interface RawCommit {
  sha: string;
  parents: string[];
  subject: string;
  author: { name: string; email?: string };
  authoredAt: string;
  committedAt?: string;
  refs: Array<{
    name: string;
    kind: "local-branch" | "remote-branch" | "tag" | "head";
    current?: boolean;
  }>;
  relationship?: "current" | "incoming" | "outgoing" | "common";
  lanes?: { column: number };
}

interface RawCommitDetail extends RawCommit {
  body: string;
  committer: CommitIdentity;
  changedFiles: CommitFileChange[];
}

interface RawBranch {
  name: string;
  kind: "local" | "remote-tracking";
  current: boolean;
  upstream?: string;
}

interface RawOperation {
  id: string;
  repoId: string;
  kind: string;
  state: GitOperation["status"];
  createdAt: string;
  startedAt?: string | null;
  completedAt?: string | null;
  displayCommand?: string | string[] | null;
  stdout?: { text: string };
  stderr?: { text: string };
  failure?: { summary: string } | null;
  phases?: Array<{ name: string; state: string }>;
  cancellable?: boolean;
  followUpRequired?: boolean;
  stateBefore?: OperationStateSnapshot;
  stateAfter?: OperationStateSnapshot;
}

interface RawLiveOperation {
  id: string;
  repositoryId: string;
  kind: string;
  state: GitOperation["status"];
  createdAt: string;
  startedAt?: string | null;
  completedAt?: string | null;
  displayCommand?: string | string[] | null;
  stdout?: string;
  stderr?: string;
  failureCategory?: string;
  followUpRequired?: boolean;
  cancellable?: boolean;
  stateBefore?: OperationStateSnapshot;
  stateAfter?: OperationStateSnapshot;
}

export type OperationPayload = RawOperation | RawLiveOperation | GitOperation;

interface RawScan {
  id: string;
  state?: "queued" | "running" | "succeeded" | "failed" | "cancelled";
  status?: "running" | "completed" | "failed" | "cancelled";
  createdAt?: string;
  startedAt?: string;
  visited?: number;
  found?: number;
  excluded?: number;
  inaccessible?: number;
  counters?: {
    directoriesVisited: number;
    repositoriesAdded: number;
    repositoriesChanged: number;
    repositoriesUnchanged: number;
  };
  skipCounts?: Record<string, number>;
  errorCount?: number;
  skips?: Array<{
    rootId: string;
    relativePath?: string;
    path?: string;
    category: string;
    reason?: string;
  }>;
  errors?: Array<{
    rootId: string;
    relativePath?: string;
    path?: string;
    message?: string;
    error?: string;
  }>;
  completedAt?: string | null;
}

function fileStatus(value: string, conflicted = false): FileChange["status"] {
  if (conflicted || value === "unmerged") return "conflicted";
  if (value === "added") return "added";
  if (value === "deleted") return "deleted";
  if (value === "renamed" || value === "copied") return "renamed";
  if (value === "untracked") return "untracked";
  return "modified";
}

function repositoryHealth(raw: RawRepository): RepositorySummary["health"] {
  if (raw.stale) return "stale";
  if (
    raw.interruptedOperation ||
    raw.attention.includes("interrupted") ||
    raw.attention.includes("conflicted")
  ) {
    return "attention";
  }
  if (raw.attention.some((state) => ["dirty", "staged", "ahead", "behind"].includes(state))) {
    return "dirty";
  }
  return "clean";
}

// The normalize* helpers accept either the raw wire payload or an
// already-normalized value and are idempotent: passing a normalized value back
// through returns it unchanged (the SSE operation path relies on this). Each
// guard below detects the normalized shape by a field that is exclusive to it
// and absent from the raw shape. This duck-typing is correct for the current
// contract; a raw payload that ever gained one of these fields would be
// misclassified. A protocol-level discriminator would remove the hazard but is
// unwarranted while the backend and frontend ship together.
function normalizeRepository(raw: RawRepository | RepositorySummary): RepositorySummary {
  if ("name" in raw) return raw;
  return {
    id: raw.id,
    name: raw.displayName,
    alias: raw.alias,
    path: raw.canonicalWorktreePath ?? raw.relativePath ?? raw.displayName,
    filesystemPath: raw.canonicalWorktreePath,
    rootName: raw.rootId,
    group: raw.group,
    pinned: raw.pinned,
    branch: raw.branch.detached || raw.branch.unborn ? null : (raw.branch.name ?? null),
    detachedSha: raw.branch.detached ? raw.branch.headSha?.slice(0, 12) : undefined,
    upstream: raw.upstream,
    remote: raw.upstream?.split("/")[0],
    ahead: raw.ahead,
    behind: raw.behind,
    health: repositoryHealth(raw),
    counts: raw.counts,
    operationState: raw.interruptedOperation ?? null,
    lastActivity: raw.lastActivityAt ?? new Date(0).toISOString(),
    lastOperation: raw.latestOperation
      ? {
          kind: raw.latestOperation.kind,
          state: raw.latestOperation.state === "failed" ? "failed" : "succeeded",
          completedAt: raw.latestOperation.completedAt ?? raw.latestOperation.createdAt,
        }
      : undefined,
    worktree: raw.worktree,
    submodule: raw.submodule,
  };
}

function normalizeRepositoryDetail(raw: RawRepository | RepositoryDetail): RepositoryDetail {
  if ("gitDirectory" in raw) return raw;
  return {
    ...normalizeRepository(raw),
    filesystemPath: raw.canonicalWorktreePath,
    gitDirectory: raw.canonicalGitDirectory ?? "",
    commonGitDirectory: raw.canonicalCommonGitDirectory ?? "",
  };
}

function normalizeStatus(raw: RawRepositoryStatus | RepositoryStatus): RepositoryStatus {
  if ("files" in raw) return raw;
  return {
    repositoryId: raw.repoId,
    refreshedAt: raw.generatedAt,
    files: raw.changes.map((change) => {
      const staged = change.indexStatus !== "unchanged";
      const unstaged = change.worktreeStatus !== "unchanged";
      const primary = unstaged ? change.worktreeStatus : change.indexStatus;
      return {
        path: change.path,
        originalPath: change.originalPath,
        status: fileStatus(primary, change.conflict.conflicted),
        staged,
        unstaged,
        conflict: change.conflict.conflicted
          ? `Stages ${change.conflict.stages.join(", ")}`
          : undefined,
        additions: change.additions,
        deletions: change.deletions,
        binary: change.binary,
      };
    }),
  };
}

function normalizeTree(raw: RawTreeListing | TreeNode[]): TreeNode[] {
  const sortTree = (nodes: TreeNode[]): TreeNode[] =>
    nodes
      .map((node) => ({
        ...node,
        children: node.children ? sortTree(node.children) : undefined,
      }))
      .sort((left, right) => {
        if (left.type !== right.type) return left.type === "directory" ? -1 : 1;
        return left.name.localeCompare(right.name);
      });

  if (Array.isArray(raw)) return sortTree(raw);

  const nestedEntries = raw.entries.some(
    (entry) => entry.type === "directory" || Boolean(entry.children?.length),
  );
  if (nestedEntries) {
    const normalizeNestedEntries = (entries: RawTreeEntry[]): TreeNode[] =>
      entries.map((entry) => ({
        name: entry.name,
        path: entry.path,
        type: entry.type === "directory" ? "directory" : "file",
        status: entry.status && entry.status !== "unchanged" ? fileStatus(entry.status) : undefined,
        children:
          entry.type === "directory" ? normalizeNestedEntries(entry.children ?? []) : undefined,
      }));
    return sortTree(normalizeNestedEntries(raw.entries));
  }

  const roots: TreeNode[] = [];
  const directories = new Map<string, TreeNode>();

  const ensureDirectory = (path: string) => {
    const normalized = path.replace(/^\/+|\/+$/g, "");
    if (!normalized) return null;
    const existing = directories.get(normalized);
    if (existing) return existing;

    const segments = normalized.split("/");
    const name = segments.pop() ?? normalized;
    const parentPath = segments.join("/");
    const node: TreeNode = { name, path: normalized, type: "directory", children: [] };
    directories.set(normalized, node);
    const parent = ensureDirectory(parentPath);
    (parent?.children ?? roots).push(node);
    return node;
  };

  for (const entry of raw.entries) {
    const path = entry.path.replace(/^\/+|\/+$/g, "");
    if (!path) continue;
    if (entry.kind === "directory") {
      const directory = ensureDirectory(path);
      if (directory && entry.status && entry.status !== "unchanged") {
        directory.status = fileStatus(entry.status);
      }
      continue;
    }

    const segments = path.split("/");
    const name = segments.pop() ?? entry.name;
    const parent = ensureDirectory(segments.join("/"));
    (parent?.children ?? roots).push({
      name,
      path,
      type: "file",
      status: entry.status && entry.status !== "unchanged" ? fileStatus(entry.status) : undefined,
    });
  }

  return sortTree(roots);
}

function languageForPath(path: string, mediaType?: string) {
  if (mediaType?.includes("json")) return "json";
  const extension = path.split(".").pop()?.toLowerCase();
  return (
    {
      ts: "typescript",
      tsx: "typescript",
      js: "javascript",
      jsx: "javascript",
      go: "go",
      css: "css",
      html: "html",
      md: "markdown",
      yaml: "yaml",
      yml: "yaml",
      json: "json",
    }[extension ?? ""] ?? "plaintext"
  );
}

function normalizeFile(raw: RawFileContent | FileContent): FileContent {
  if ("language" in raw) return raw;
  return {
    path: raw.path,
    language: languageForPath(raw.path, raw.mediaType),
    content: raw.content ?? "",
    size: raw.sizeBytes,
    truncated: raw.truncated,
  };
}

function normalizeDiff(
  raw: RawDiff | FileDiff,
  path: string,
  baseline: FileDiff["baseline"],
): FileDiff {
  if ("path" in raw) return raw;
  const file = raw.files[0];
  return {
    path: file?.newPath || file?.oldPath || path,
    baseline,
    binary: raw.binary || Boolean(file?.binary),
    truncated: raw.truncated,
    hunks: (file?.hunks ?? []).map((hunk, index) => ({
      id: `${index}-${hunk.header}`,
      header: hunk.header,
      lines: hunk.lines.map((line) => ({
        oldNumber: line.oldLine,
        newNumber: line.newLine,
        kind: line.kind === "no-newline" ? "header" : line.kind,
        content: line.content,
      })),
    })),
  };
}

function normalizeCommit(raw: RawCommit | CommitSummary): CommitSummary {
  if ("message" in raw) return raw;
  return {
    sha: raw.sha,
    shortSha: raw.sha.slice(0, 7),
    message: raw.subject,
    author: raw.author.name,
    authoredAt: raw.authoredAt,
    parents: raw.parents,
    lane: raw.lanes?.column ?? 0,
    refs: raw.refs.map((ref) => ({
      name: ref.name,
      kind:
        ref.current || ref.kind === "head"
          ? "current"
          : ref.kind === "remote-branch"
            ? "remote"
            : ref.kind === "tag"
              ? "tag"
              : "local",
    })),
    state:
      raw.relationship === "incoming" || raw.relationship === "outgoing"
        ? raw.relationship
        : undefined,
  };
}

function normalizeCommitPage(
  raw:
    | CommitPage
    | { items: Array<RawCommit | CommitSummary>; nextCursor?: string }
    | { commits: Array<RawCommit | CommitSummary>; nextCursor?: string },
): CommitPage {
  const items = "commits" in raw ? raw.commits : raw.items;
  return { items: items.map(normalizeCommit), nextCursor: raw.nextCursor };
}

function normalizeCommitDetail(raw: RawCommitDetail | CommitDetail): CommitDetail {
  if ("message" in raw) return raw;
  return {
    ...normalizeCommit(raw),
    body: raw.body,
    authorInfo: { name: raw.author.name, email: raw.author.email ?? "" },
    committer: raw.committer,
    committedAt: raw.committedAt,
    changedFiles: raw.changedFiles,
  };
}

function normalizeBranch(raw: RawBranch | Branch): Branch {
  if ("ahead" in raw) return raw;
  return {
    name: raw.name,
    kind: raw.kind === "remote-tracking" ? "remote" : "local",
    current: raw.current,
    upstream: raw.upstream,
    ahead: 0,
    behind: 0,
  };
}

export function normalizeOperation(raw: OperationPayload): GitOperation {
  if ("status" in raw) return raw;
  if ("repositoryId" in raw) {
    const started = raw.startedAt ? new Date(raw.startedAt).getTime() : null;
    const completed = raw.completedAt ? new Date(raw.completedAt).getTime() : null;
    return {
      id: raw.id,
      repositoryId: raw.repositoryId,
      repositoryName: raw.repositoryId,
      kind: raw.kind,
      label: operationLabel(raw.displayCommand, raw.kind),
      status: raw.state,
      createdAt: raw.createdAt,
      completedAt: raw.completedAt ?? undefined,
      durationMs: started !== null && completed !== null ? completed - started : undefined,
      summary: raw.failureCategory || raw.stdout?.split("\n").find(Boolean),
      stdout: raw.stdout,
      stderr: raw.stderr,
      cancellable: raw.cancellable,
      followUpRequired: raw.followUpRequired,
      stateBefore: raw.stateBefore,
      stateAfter: raw.stateAfter,
    };
  }
  const started = raw.startedAt ? new Date(raw.startedAt).getTime() : null;
  const completed = raw.completedAt ? new Date(raw.completedAt).getTime() : null;
  return {
    id: raw.id,
    repositoryId: raw.repoId,
    repositoryName: raw.repoId,
    kind: raw.kind,
    label: operationLabel(raw.displayCommand, raw.kind),
    status: raw.state,
    createdAt: raw.createdAt,
    completedAt: raw.completedAt ?? undefined,
    durationMs: started !== null && completed !== null ? completed - started : undefined,
    phase: raw.phases?.find((phase) => phase.state === "running")?.name,
    summary: raw.failure?.summary ?? raw.stdout?.text,
    stdout: raw.stdout?.text,
    stderr: raw.stderr?.text,
    cancellable: raw.cancellable,
    followUpRequired: raw.followUpRequired,
    stateBefore: raw.stateBefore,
    stateAfter: raw.stateAfter,
  };
}

function operationLabel(displayCommand: string | string[] | null | undefined, kind: string) {
  const label = Array.isArray(displayCommand) ? displayCommand.join(" ") : displayCommand;
  return label?.trim() || kind.replaceAll("_", " ").replaceAll("-", " ");
}

function normalizeScan(raw: RawScan | ScanSummary): ScanSummary {
  if ("visited" in raw && typeof raw.visited === "number") return raw as ScanSummary;
  const candidate = raw as RawScan;
  const state = candidate.state ?? candidate.status ?? "running";
  return {
    id: candidate.id,
    status:
      state === "succeeded" || state === "completed"
        ? "completed"
        : state === "failed" || state === "cancelled"
          ? state
          : "running",
    visited: candidate.counters?.directoriesVisited ?? candidate.visited ?? 0,
    found:
      candidate.found ??
      (candidate.counters
        ? candidate.counters.repositoriesAdded +
          candidate.counters.repositoriesChanged +
          candidate.counters.repositoriesUnchanged
        : 0),
    excluded:
      candidate.excluded ??
      candidate.skipCounts?.excluded ??
      candidate.skips?.filter((skip) => skip.category === "excluded").length ??
      0,
    inaccessible: candidate.inaccessible ?? candidate.errorCount ?? candidate.errors?.length ?? 0,
    startedAt: candidate.startedAt ?? candidate.createdAt ?? new Date(0).toISOString(),
    completedAt: candidate.completedAt ?? undefined,
  };
}

function normalizeScanDetail(raw: RawScan): ScanDetail {
  return {
    ...normalizeScan(raw),
    report: {
      excluded: (raw.skips ?? []).map((skip) => ({
        rootId: skip.rootId,
        path: skip.relativePath ?? skip.path ?? "",
        reason: skip.reason ?? skip.category,
        category: skip.category,
      })),
      errors: (raw.errors ?? []).map((error) => ({
        rootId: error.rootId,
        path: error.relativePath ?? error.path ?? "",
        error: error.message ?? error.error ?? "Discovery failed",
      })),
    },
  };
}

function normalizeOperationBody(operation: string, body: unknown) {
  if (!body || typeof body !== "object") {
    if (operation === "pull") return { mode: "configured" };
    if (operation === "sync") return { pullMode: "configured" };
    return body ?? {};
  }
  const input = body as Record<string, unknown>;
  if ((operation === "stage" || operation === "unstage") && input.scope === "all") {
    return { scope: "all" };
  }
  if (operation === "commits") {
    return {
      mode: input.mode,
      message: { summary: input.summary, body: input.body },
      acknowledgePublishedAmend: input.acknowledgePublishedAmend ?? false,
    };
  }
  if (operation === "checkout" && input.ref) return { branch: input.ref };
  return body;
}

export const api = {
  uiPreferences: async (): Promise<UIPreferenceRecord | null> => {
    if (apiMode === "mock") return null;
    try {
      return await request<UIPreferenceRecord>("/api/v1/preferences/ui");
    } catch (error) {
      if (error instanceof ApiError && error.status === 404) return null;
      throw error;
    }
  },
  saveUIPreferences: (value: object) =>
    withMutationFallback(
      () =>
        request<UIPreferenceRecord>("/api/v1/preferences/ui", {
          method: "PUT",
          body: JSON.stringify({ value }),
        }),
      (): UIPreferenceRecord => ({ key: "ui", value, updatedAt: new Date().toISOString() }),
    ),
  publicConfig: () =>
    withFallback(
      () => request<PublicConfig>("/api/v1/config/public"),
      () => mockPublicConfig,
    ),
  exclusions: () =>
    withFallback(
      async () =>
        unwrapList(
          await request<Exclusion[] | { items: Exclusion[] } | { exclusions: Exclusion[] }>(
            "/api/v1/exclusions",
          ),
        ),
      () => mockExclusions,
    ),
  createExclusion: (input: Pick<Exclusion, "rootId" | "relativePath" | "reason">) =>
    withMutationFallback(
      () =>
        request<Exclusion>("/api/v1/exclusions", {
          method: "POST",
          body: JSON.stringify(input),
        }),
      () => ({ id: `exclusion-${Date.now()}`, ...input, createdAt: new Date().toISOString() }),
    ),
  deleteExclusion: (id: string) =>
    withMutationFallback(
      () => request<void>(`/api/v1/exclusions/${id}`, { method: "DELETE" }),
      () => undefined,
    ),
  registerRepository: (rootId: string, relativePath: string) =>
    withMutationFallback(
      async () =>
        normalizeScan(
          await request<RawScan | ScanSummary>("/api/v1/repositories/register", {
            method: "POST",
            body: JSON.stringify({ rootId, relativePath }),
          }),
        ),
      () => ({
        id: `scan-register-${Date.now()}`,
        status: "completed",
        visited: 1,
        found: 1,
        excluded: 0,
        inaccessible: 0,
        startedAt: new Date().toISOString(),
      }),
    ),
  repositories: () =>
    withFallback(
      async () =>
        unwrapList(
          await request<
            | Array<RawRepository | RepositorySummary>
            | { items: Array<RawRepository | RepositorySummary> }
          >("/api/v1/repositories"),
        ).map(normalizeRepository),
      () => mockRepositories,
    ),
  repository: (id: string) =>
    withFallback(
      async () =>
        normalizeRepositoryDetail(
          await request<RawRepository | RepositoryDetail>(`/api/v1/repositories/${id}`),
        ),
      () => getMockRepository(id),
    ),
  status: (id: string) =>
    withFallback(
      async () =>
        normalizeStatus(
          await request<RawRepositoryStatus | RepositoryStatus>(
            `/api/v1/repositories/${id}/status`,
          ),
        ),
      () => ({ ...mockStatus, repositoryId: id }),
    ),
  tree: (id: string) =>
    withFallback(
      async () =>
        normalizeTree(
          await request<RawTreeListing | TreeNode[]>(`/api/v1/repositories/${id}/tree`),
        ),
      () => mockTree,
    ),
  file: (id: string, path: string) =>
    withFallback(
      async () =>
        normalizeFile(
          await request<RawFileContent | FileContent>(
            `/api/v1/repositories/${id}/files/content?path=${encodeURIComponent(path)}`,
          ),
        ),
      () => ({ ...mockFileContent, path }),
    ),
  diff: (id: string, path: string, baseline: "staged" | "unstaged", expanded = false) =>
    withFallback(
      async () =>
        normalizeDiff(
          await request<RawDiff | FileDiff>(
            `/api/v1/repositories/${id}/diff?path=${encodeURIComponent(path)}&scope=${baseline}&format=structured${expanded ? "&expanded=true" : ""}`,
          ),
          path,
          baseline,
        ),
      () => ({ ...mockDiff, path, baseline }),
    ),
  commits: (id: string, cursor?: string) =>
    withFallback(
      async () =>
        normalizeCommitPage(
          await request<
            | CommitPage
            | { items: Array<RawCommit | CommitSummary>; nextCursor?: string }
            | { commits: Array<RawCommit | CommitSummary>; nextCursor?: string }
          >(
            `/api/v1/repositories/${id}/commits?pageSize=100${cursor ? `&cursor=${encodeURIComponent(cursor)}` : ""}`,
          ),
        ),
      (): CommitPage => ({ items: mockCommits }),
    ),
  commit: (id: string, sha: string) =>
    withFallback(
      async () =>
        normalizeCommitDetail(
          await request<RawCommitDetail | CommitDetail>(
            `/api/v1/repositories/${id}/commits/${sha}`,
          ),
        ),
      () => getMockCommitDetail(sha),
    ),
  commitDiff: (id: string, sha: string, path?: string) =>
    withFallback(
      async () =>
        normalizeDiff(
          await request<RawDiff | FileDiff>(
            `/api/v1/repositories/${id}/commits/${sha}/diff?format=structured${path ? `&path=${encodeURIComponent(path)}` : ""}`,
          ),
          path ?? sha,
          "commit",
        ),
      (): FileDiff => ({ ...mockDiff, path: path ?? mockDiff.path, baseline: "commit" }),
    ),
  branches: (id: string) =>
    withFallback(
      async (): Promise<BranchList> => {
        const response = await request<
          | Array<RawBranch | Branch>
          | {
              items?: Array<RawBranch | Branch>;
              branches?: Array<RawBranch | Branch>;
              remotes?: string[];
            }
        >(`/api/v1/repositories/${id}/branches`);
        const items = Array.isArray(response)
          ? response
          : (response.items ?? response.branches ?? []);
        return {
          items: items.map(normalizeBranch),
          remotes: Array.isArray(response) ? [] : (response.remotes ?? []),
        };
      },
      (): BranchList => ({ items: mockBranches, remotes: ["origin"] }),
    ),
  operations: (signal?: AbortSignal) =>
    withFallback(
      async () =>
        unwrapList(
          await request<
            | Array<RawOperation | RawLiveOperation | GitOperation>
            | { items: Array<RawOperation | RawLiveOperation | GitOperation> }
          >("/api/v1/operations?limit=30", { signal }),
        ).map(normalizeOperation),
      () => mockOperations,
    ),
  scans: () =>
    withFallback(
      async () =>
        unwrapList(
          await request<Array<RawScan | ScanSummary> | { items: Array<RawScan | ScanSummary> }>(
            "/api/v1/scans?limit=1",
          ),
        ).map(normalizeScan),
      () => mockScans,
    ),
  scan: (id: string, signal?: AbortSignal) =>
    withFallback(
      async () =>
        normalizeScanDetail(
          await request<RawScan>(`/api/v1/scans/${encodeURIComponent(id)}`, { signal }),
        ),
      () => getMockScanDetail(id),
    ),
  rescan: () =>
    withMutationFallback(
      async () =>
        normalizeScan(
          await request<RawScan | ScanSummary>("/api/v1/scans", {
            method: "POST",
            body: JSON.stringify({ scope: "all-roots", rootIds: [] }),
          }),
        ),
      () => ({
        id: `scan_mock_${Date.now()}`,
        status: "running",
        visited: 0,
        found: mockRepositories.length,
        excluded: 0,
        inaccessible: 0,
        startedAt: new Date().toISOString(),
      }),
    ),
  updateMetadata: (id: string, patch: RepositoryMetadataPatch) =>
    withMutationFallback(
      async () =>
        normalizeRepositoryDetail(
          await request<RawRepository | RepositoryDetail>(`/api/v1/repositories/${id}/metadata`, {
            method: "PATCH",
            body: JSON.stringify(patch),
          }),
        ),
      () => ({ ...getMockRepository(id), ...patch }),
    ),
  discardPreview: (id: string, mode: DiscardPreview["mode"], paths: string[]) =>
    withMutationFallback(
      () =>
        request<DiscardPreview>(`/api/v1/repositories/${id}/discard/preview`, {
          method: "POST",
          body: JSON.stringify({ mode, paths }),
        }),
      () => ({ mode, paths, stateToken: `state_mock_${Date.now()}` }),
    ),
  discard: (id: string, preview: DiscardPreview) =>
    withMutationFallback(
      async () =>
        normalizeOperation(
          await request<RawLiveOperation | GitOperation>(`/api/v1/repositories/${id}/discard`, {
            method: "POST",
            body: JSON.stringify({
              mode: preview.mode,
              paths: preview.paths,
              confirmation: { confirmed: true, expectedStateToken: preview.stateToken },
            }),
          }),
        ),
      () => ({
        id: `mock-discard-${Date.now()}`,
        repositoryId: id,
        repositoryName: getMockRepository(id).name,
        kind: "discard",
        label: "discard confirmed paths",
        status: "queued",
        createdAt: new Date().toISOString(),
      }),
    ),
  operationState: (id: string) =>
    withFallback(
      async () => {
        const state = await request<InterruptedOperationState>(
          `/api/v1/repositories/${id}/operation-state`,
        );
        return {
          ...state,
          active: state.active?.replaceAll("_", "-") as InterruptedOperationState["active"],
        };
      },
      () => ({ active: null, canContinue: false, canAbort: false, conflicts: [] }),
    ),
  cancelOperation: (operationId: string) =>
    withMutationFallback(
      async () =>
        normalizeOperation(
          await request<RawLiveOperation | GitOperation>(
            `/api/v1/operations/${operationId}/cancel`,
            { method: "POST", body: "{}" },
          ),
        ),
      () => ({
        id: operationId,
        repositoryId: "mock",
        repositoryName: "Mock repository",
        kind: "cancel",
        label: "Cancel operation",
        status: "cancelled",
        createdAt: new Date().toISOString(),
      }),
    ),
  run: (id: string, operation: string, body?: unknown) =>
    withMutationFallback(
      async () => {
        const response = await request<
          RawLiveOperation | GitOperation | { pull: RawLiveOperation; push: RawLiveOperation }
        >(`/api/v1/repositories/${id}/${operation}`, {
          method: "POST",
          body: JSON.stringify(normalizeOperationBody(operation, body)),
        });
        return "pull" in response
          ? normalizeOperation(response.pull)
          : normalizeOperation(response);
      },
      () => ({
        id: `mock-${operation}-${Date.now()}`,
        repositoryId: id,
        repositoryName: getMockRepository(id).name,
        kind: operation,
        label: operation.replaceAll("-", " "),
        status: "queued",
        createdAt: new Date().toISOString(),
      }),
    ),
};
