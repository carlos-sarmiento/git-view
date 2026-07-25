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

export function visibleRepositoryWindow(
  repositories: RepositorySummary[],
  limit: number,
): RepositorySummary[] {
  return repositories.slice(0, Math.max(0, limit));
}
