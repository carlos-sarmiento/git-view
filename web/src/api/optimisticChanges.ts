import type { ChangeCounts, FileChange, RepositoryStatus, RepositorySummary } from "./types";

export type ChangeSelectionScope = "files" | "folders" | "all";

export interface ChangeSelection {
  scope: ChangeSelectionScope;
  paths: string[];
}

function normalizeSelection(body: unknown): ChangeSelection | null {
  if (!body || typeof body !== "object") return null;
  const candidate = body as { scope?: unknown; paths?: unknown };
  if (candidate.scope !== "files" && candidate.scope !== "folders" && candidate.scope !== "all") {
    return null;
  }
  const paths = Array.isArray(candidate.paths)
    ? candidate.paths.filter((path): path is string => typeof path === "string" && path.length > 0)
    : [];
  if (candidate.scope !== "all" && paths.length === 0) return null;
  return { scope: candidate.scope, paths };
}

function selectionIncludesPath(selection: ChangeSelection, path: string) {
  if (selection.scope === "all") return true;
  if (selection.scope === "files") return selection.paths.includes(path);
  return selection.paths.some((folder) => path === folder || path.startsWith(`${folder}/`));
}

function stageChange(change: FileChange): FileChange {
  if (!change.unstaged) return change;
  return {
    ...change,
    status:
      change.status === "untracked"
        ? "added"
        : change.status === "conflicted"
          ? "modified"
          : change.status,
    staged: true,
    unstaged: false,
    conflict: undefined,
  };
}

function unstageChange(change: FileChange): FileChange {
  if (!change.staged) return change;
  return {
    ...change,
    status: change.status === "added" ? "untracked" : change.status,
    staged: false,
    unstaged: true,
  };
}

export function optimisticallyApplyChangeOperation(
  status: RepositoryStatus | undefined,
  operation: string,
  body: unknown,
): RepositoryStatus | undefined {
  if (!status || (operation !== "stage" && operation !== "unstage")) return status;
  const selection = normalizeSelection(body);
  if (!selection) return status;

  let changed = false;
  const files = status.files.map((file) => {
    if (!selectionIncludesPath(selection, file.path)) return file;
    const next = operation === "stage" ? stageChange(file) : unstageChange(file);
    changed ||= next !== file;
    return next;
  });
  return changed ? { ...status, files } : status;
}

export function changeCountsFromFiles(files: FileChange[]): ChangeCounts {
  const counts: ChangeCounts = { staged: 0, unstaged: 0, untracked: 0, conflicted: 0 };
  for (const file of files) {
    if (file.status === "conflicted") {
      counts.conflicted += 1;
      continue;
    }
    if (file.staged) counts.staged += 1;
    if (file.unstaged) {
      if (file.status === "untracked") counts.untracked += 1;
      else counts.unstaged += 1;
    }
  }
  return counts;
}

export function withOptimisticCounts<T extends RepositorySummary>(
  repository: T,
  counts: ChangeCounts,
): T {
  return {
    ...repository,
    counts,
    health:
      counts.conflicted > 0 || repository.operationState
        ? "attention"
        : counts.staged + counts.unstaged + counts.untracked > 0
          ? "dirty"
          : "clean",
  };
}
