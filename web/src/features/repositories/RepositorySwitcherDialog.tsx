import {
  AlertTriangle,
  Archive,
  Boxes,
  CircleDot,
  GitBranch,
  GitFork,
  Pin,
  Search,
} from "lucide-react";
import { useMemo } from "react";
import type { CSSProperties } from "react";
import { useRepositories } from "../../api/queries";
import { repositoryDisplayName } from "../../app/format";
import { useUIStore } from "../../app/store";
import { DialogFrame, cx } from "../../design-system/primitives";
import { RepositoryRailFilters } from "./RepositoryRail";
import { filterRepositories, organizeRepositories } from "./repositoryFilters";
import type { RepositoryHierarchyEntry } from "./repositoryFilters";
import { WorktreeVisibilityToggle } from "./WorktreeVisibilityToggle";
import { RepositoryKind } from "./RepositoryKind";

function groupRepositories(repositories: RepositoryHierarchyEntry[]) {
  const pinned = repositories.filter(({ root }) => root.pinned);
  const groups = Object.entries(
    repositories
      .filter(({ root }) => !root.pinned)
      .reduce<Record<string, RepositoryHierarchyEntry[]>>((acc, entry) => {
        const sectionRepository = entry.root;
        const group = sectionRepository.group ?? sectionRepository.rootName;
        (acc[group] ??= []).push(entry);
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
    worktreesVisible,
    setWorktreesVisible,
    selectRepository,
  } = useUIStore();
  const filtered = useMemo(
    () => filterRepositories(repositories, repositoryQuery, attentionFilter),
    [repositories, repositoryQuery, attentionFilter],
  );
  const organized = useMemo(
    () => organizeRepositories(filtered, worktreesVisible, repositories),
    [filtered, worktreesVisible, repositories],
  );
  const { pinned, groups } = useMemo(() => groupRepositories(organized), [organized]);
  const worktreeCount = repositories.filter((repository) => repository.worktree?.isLinked).length;

  const chooseRepository = (repositoryId: string) => {
    if (repositoryId !== currentRepositoryId) selectRepository(repositoryId);
    onClose();
  };

  const renderRepository = ({
    repository,
    parent,
    depth,
    relationship,
  }: RepositoryHierarchyEntry) => (
    <button
      key={repository.id}
      type="button"
      className={cx(
        "rail-repository",
        repository.worktree?.isLinked && "rail-repository--worktree",
        relationship && `repository-type--${relationship}`,
        parent && "rail-repository--nested-worktree",
        currentRepositoryId === repository.id && "is-selected",
      )}
      style={{ "--repository-depth": depth } as CSSProperties}
      aria-current={currentRepositoryId === repository.id ? "page" : undefined}
      onClick={() => chooseRepository(repository.id)}
    >
      <span className={cx("rail-repository__edge", `is-${repository.health}`)} />
      <span className="rail-repository__main">
        <span className="rail-repository__name" title={repositoryDisplayName(repository)}>
          {repository.pinned && <Pin size={11} aria-label="Pinned" />}
          {repository.worktree?.isLinked && (
            <GitFork className="worktree-icon" size={11} aria-label="Linked worktree" />
          )}
          {repository.submodule?.isSubmodule && (
            <Boxes className="worktree-icon" size={11} aria-label="Git submodule" />
          )}
          {repositoryDisplayName(repository)}
        </span>
        <code
          className="rail-repository__path"
          title={repository.filesystemPath ?? repository.path}
        >
          {repository.filesystemPath ?? repository.path}
        </code>
        <span className="rail-repository__branch">
          <RepositoryKind kind={relationship} />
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
            {organized.length} of {repositories.length} repositories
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

      <WorktreeVisibilityToggle
        className="repository-switcher-worktree-toggle"
        count={worktreeCount}
        visible={worktreesVisible}
        onChange={setWorktreesVisible}
      />

      <div className="rail-list repository-switcher-list">
        {isLoading &&
          Array.from({ length: 6 }, (_, index) => (
            <span className="rail-repository-skeleton" key={index} />
          ))}
        {!isLoading && organized.length === 0 && (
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
