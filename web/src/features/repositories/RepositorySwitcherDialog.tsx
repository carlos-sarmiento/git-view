import { AlertTriangle, Archive, CircleDot, GitBranch, Pin, Search } from "lucide-react";
import { useMemo } from "react";
import { useRepositories } from "../../api/queries";
import type { RepositorySummary } from "../../api/types";
import { repositoryDisplayName } from "../../app/format";
import { useUIStore } from "../../app/store";
import { DialogFrame, cx } from "../../design-system/primitives";
import { RepositoryRailFilters } from "./RepositoryRail";
import { filterRepositories } from "./repositoryFilters";

function groupRepositories(repositories: RepositorySummary[]) {
  const pinned = repositories.filter((repository) => repository.pinned);
  const groups = Object.entries(
    repositories
      .filter((repository) => !repository.pinned)
      .reduce<Record<string, RepositorySummary[]>>((acc, repository) => {
        const group = repository.group ?? repository.rootName;
        (acc[group] ??= []).push(repository);
        return acc;
      }, {}),
  );
  return { pinned, groups };
}

export function RepositorySwitcherDialog({
  open,
  currentRepositoryId,
  onClose,
}: {
  open: boolean;
  currentRepositoryId: string;
  onClose: () => void;
}) {
  const { data: repositories = [], isLoading } = useRepositories();
  const {
    repositoryQuery,
    setRepositoryQuery,
    attentionFilter,
    setAttentionFilter,
    selectRepository,
  } = useUIStore();
  const filtered = useMemo(
    () => filterRepositories(repositories, repositoryQuery, attentionFilter),
    [repositories, repositoryQuery, attentionFilter],
  );
  const { pinned, groups } = useMemo(() => groupRepositories(filtered), [filtered]);

  const chooseRepository = (repositoryId: string) => {
    if (repositoryId !== currentRepositoryId) selectRepository(repositoryId);
    onClose();
  };

  const renderRepository = (repository: RepositorySummary) => (
    <button
      key={repository.id}
      type="button"
      className={cx("rail-repository", currentRepositoryId === repository.id && "is-selected")}
      aria-current={currentRepositoryId === repository.id ? "page" : undefined}
      onClick={() => chooseRepository(repository.id)}
    >
      <span className={cx("rail-repository__edge", `is-${repository.health}`)} />
      <span className="rail-repository__main">
        <span className="rail-repository__name">
          {repository.pinned && <Pin size={11} aria-label="Pinned" />}
          {repositoryDisplayName(repository)}
        </span>
        <code
          className="rail-repository__path"
          title={repository.filesystemPath ?? repository.path}
        >
          {repository.filesystemPath ?? repository.path}
        </code>
        <span className="rail-repository__branch">
          <GitBranch size={11} />
          {repository.branch ?? repository.detachedSha ?? "Detached"}
          {repository.upstream && <span>· {repository.upstream}</span>}
        </span>
      </span>
      <span className="rail-repository__meta">
        {(repository.counts.conflicted > 0 || repository.operationState) && (
          <AlertTriangle size={13} aria-label="Needs attention" />
        )}
        {repository.ahead > 0 && <span title="Commits ahead">↑{repository.ahead}</span>}
        {repository.behind > 0 && <span title="Commits behind">↓{repository.behind}</span>}
        {repository.counts.staged + repository.counts.unstaged + repository.counts.untracked >
          0 && (
          <span title="Changed files">
            {repository.counts.staged + repository.counts.unstaged + repository.counts.untracked}
          </span>
        )}
      </span>
    </button>
  );

  return (
    <DialogFrame
      open={open}
      eyebrow="Repository navigator"
      title="Switch repository"
      className="repository-switcher-dialog"
      onClose={onClose}
      footer={
        <>
          <span className="repository-switcher-summary">
            {filtered.length} of {repositories.length} repositories
          </span>
          <button type="button" onClick={onClose}>
            Close
          </button>
        </>
      }
    >
      <label className="rail-search repository-switcher-search">
        <Search size={14} aria-hidden="true" />
        <span className="sr-only">Search repositories</span>
        <input
          autoFocus
          aria-label="Search repositories"
          value={repositoryQuery}
          onChange={(event) => setRepositoryQuery(event.target.value)}
          placeholder="Find name, path, branch…"
        />
        <kbd>/</kbd>
      </label>

      <RepositoryRailFilters value={attentionFilter} onChange={setAttentionFilter} />

      <div className="rail-list repository-switcher-list">
        {isLoading &&
          Array.from({ length: 6 }, (_, index) => (
            <span className="rail-repository-skeleton" key={index} />
          ))}
        {!isLoading && filtered.length === 0 && (
          <div className="rail-empty">No repositories match this view.</div>
        )}
        {pinned.length > 0 && (
          <section>
            <h2>
              <Pin size={11} /> Pinned <span>{pinned.length}</span>
            </h2>
            {pinned.map(renderRepository)}
          </section>
        )}
        {groups.map(([group, items]) => (
          <section key={group}>
            <h2>
              {group === "Archive" ? <Archive size={11} /> : <CircleDot size={11} />} {group}{" "}
              <span>{items.length}</span>
            </h2>
            {items.map(renderRepository)}
          </section>
        ))}
      </div>
    </DialogFrame>
  );
}
