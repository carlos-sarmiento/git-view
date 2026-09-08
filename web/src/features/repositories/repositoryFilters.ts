import type { AttentionFilter, RepositorySummary } from "../../api/types";

export const repositoryFilterOptions: Array<{ value: AttentionFilter; label: string }> = [
  { value: "all", label: "All" },
  { value: "attention", label: "Attention" },
  { value: "clean", label: "Clean" },
  { value: "dirty", label: "Dirty" },
  { value: "staged", label: "Staged" },
  { value: "conflicted", label: "Conflicted" },
  { value: "ahead", label: "Ahead" },
  { value: "behind", label: "Behind" },
  { value: "detached", label: "Detached" },
  { value: "interrupted", label: "Interrupted" },
];

export function matchesRepositoryFilter(repository: RepositorySummary, filter: AttentionFilter) {
  switch (filter) {
    case "all":
      return true;
    case "attention":
      return repository.health === "attention" || Boolean(repository.operationState);
    case "dirty":
      return (
        repository.counts.staged + repository.counts.unstaged + repository.counts.untracked > 0
      );
    case "staged":
      return repository.counts.staged > 0;
    case "conflicted":
      return repository.counts.conflicted > 0;
    case "ahead":
      return repository.ahead > 0;
    case "behind":
      return repository.behind > 0;
    case "detached":
      return repository.branch === null && Boolean(repository.detachedSha);
    case "interrupted":
      return Boolean(repository.operationState);
    case "clean":
      return (
        repository.health === "clean" &&
        repository.counts.staged +
          repository.counts.unstaged +
          repository.counts.untracked +
          repository.counts.conflicted ===
          0 &&
        !repository.operationState
      );
  }
}

export function filterRepositories(
  repositories: RepositorySummary[],
  query: string,
  filter: AttentionFilter,
) {
  const normalizedQuery = query.trim().toLowerCase();
  return repositories.filter((repository) => {
    if (!matchesRepositoryFilter(repository, filter)) return false;
    if (!normalizedQuery) return true;
    return [
      repository.name,
      repository.alias,
      repository.path,
      repository.branch,
      repository.detachedSha,
      repository.upstream,
      repository.remote,
      repository.group,
    ]
      .filter(Boolean)
      .some((field) => field!.toLowerCase().includes(normalizedQuery));
  });
}

export function visibleRepositoryWindow<T>(repositories: T[], limit: number): T[] {
  return repositories.slice(0, Math.max(0, limit));
}

export interface RepositoryHierarchyEntry {
  repository: RepositorySummary;
  parent?: RepositorySummary;
  root: RepositorySummary;
  depth: number;
  relationship?: "worktree" | "submodule" | "nested";
}

export function repositoryKind(
  repository: RepositorySummary,
  repositories: RepositorySummary[],
): RepositoryHierarchyEntry["relationship"] {
  if (repository.worktree?.isLinked) return "worktree";
  if (repository.submodule?.isSubmodule) return "submodule";
  if (containingRepository(repository, repositories)) return "nested";
  return undefined;
}

function containingRepository(repository: RepositorySummary, repositories: RepositorySummary[]) {
  const path = repository.filesystemPath ?? repository.path;
  return repositories
    .filter((candidate) => {
      const parentPath = (candidate.filesystemPath ?? candidate.path).replace(/\/+$/, "");
      return candidate.id !== repository.id && path.startsWith(`${parentPath}/`);
    })
    .sort((a, b) => (b.filesystemPath ?? b.path).length - (a.filesystemPath ?? a.path).length)[0];
}

export function organizeRepositories(
  repositories: RepositorySummary[],
  worktreesVisible: boolean,
  allRepositories: RepositorySummary[] = repositories,
): RepositoryHierarchyEntry[] {
  const visible = worktreesVisible
    ? repositories
    : repositories.filter((repository) => !repository.worktree?.isLinked);
  const byId = new Map(visible.map((repository) => [repository.id, repository]));
  const childrenByParent = new Map<string, RepositorySummary[]>();
  const relationshipByChild = new Map<
    string,
    { parent: RepositorySummary; relationship: "worktree" | "submodule" | "nested" }
  >();

  for (const repository of visible) {
    const worktreeParentId = repository.worktree?.isLinked
      ? repository.worktree.mainRepositoryId
      : undefined;
    const submoduleParentId = repository.submodule?.isSubmodule
      ? repository.submodule.parentRepositoryId
      : undefined;
    const kind = repositoryKind(repository, allRepositories);
    const parentId =
      worktreeParentId ??
      submoduleParentId ??
      (kind === "nested" ? containingRepository(repository, allRepositories)?.id : undefined);
    const parent = parentId ? byId.get(parentId) : undefined;
    if (!parent || parent.id === repository.id) continue;
    const children = childrenByParent.get(parent.id) ?? [];
    children.push(repository);
    childrenByParent.set(parent.id, children);
    relationshipByChild.set(repository.id, {
      parent,
      relationship: kind!,
    });
  }

  const organized: RepositoryHierarchyEntry[] = [];
  const visited = new Set<string>();
  const appendRepository = (
    repository: RepositorySummary,
    parent: RepositorySummary | undefined,
    root: RepositorySummary,
    depth: number,
    relationship = repositoryKind(repository, allRepositories),
  ) => {
    if (visited.has(repository.id)) return;
    visited.add(repository.id);
    organized.push({ repository, parent, root, depth, relationship });
    for (const child of childrenByParent.get(repository.id) ?? []) {
      appendRepository(
        child,
        repository,
        root,
        depth + 1,
        relationshipByChild.get(child.id)?.relationship,
      );
    }
  };

  for (const repository of visible) {
    if (relationshipByChild.has(repository.id)) continue;
    appendRepository(repository, undefined, repository, 0);
  }
  // Invalid cyclic metadata should not make repositories disappear. Keep any
  // such entries visible as standalone roots.
  for (const repository of visible) {
    appendRepository(repository, undefined, repository, 0);
  }
  return organized;
}
