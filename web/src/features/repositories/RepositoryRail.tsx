import {
  AlertTriangle,
  Archive,
  ChevronLeft,
  ChevronRight,
  CircleDot,
  GitBranch,
  Home,
  Moon,
  Pin,
  Search,
  Settings2,
  Sun,
} from "lucide-react";
import { useMemo } from "react";
import { useRepositories } from "../../api/queries";
import { relativeTime, repositoryDisplayName } from "../../app/format";
import { useUIStore } from "../../app/store";
import { GitViewerMark, IconButton, StatusPip, cx } from "../../design-system/primitives";
import { filterRepositories, repositoryFilterOptions } from "./repositoryFilters";

export function RepositoryRail() {
  const { data: repositories = [], isLoading } = useRepositories();
  const {
    selectedRepositoryId,
    selectRepository,
    repositoryQuery,
    setRepositoryQuery,
    attentionFilter,
    setAttentionFilter,
    railCollapsed,
    setRailCollapsed,
    theme,
    setTheme,
  } = useUIStore();

  const filtered = useMemo(
    () => filterRepositories(repositories, repositoryQuery, attentionFilter),
    [repositories, repositoryQuery, attentionFilter],
  );
  const pinned = filtered.filter((repository) => repository.pinned);
  const groups = Object.entries(
    filtered
      .filter((repository) => !repository.pinned)
      .reduce<Record<string, typeof filtered>>((acc, repository) => {
        const group = repository.group ?? repository.rootName;
        (acc[group] ??= []).push(repository);
        return acc;
      }, {}),
  );

  if (railCollapsed) {
    return (
      <aside
        className="repository-rail repository-rail--collapsed"
        aria-label="Repository navigation"
      >
        <div className="rail-brand">
          <GitViewerMark />
        </div>
        <IconButton
          icon={Home}
          label="Repository dashboard"
          active={!selectedRepositoryId}
          onClick={() => selectRepository(null)}
        />
        <IconButton
          icon={CircleDot}
          label="Repositories needing attention"
          badge={repositories.filter((item) => item.health === "attention").length}
        />
        <div className="rail-spacer" />
        <IconButton
          icon={theme === "dark" ? Sun : Moon}
          label={`Use ${theme === "dark" ? "light" : "dark"} theme`}
          onClick={() => setTheme(theme === "dark" ? "light" : "dark")}
        />
        <IconButton
          icon={ChevronRight}
          label="Expand repository rail"
          onClick={() => setRailCollapsed(false)}
        />
      </aside>
    );
  }

  const renderRepository = (repository: (typeof filtered)[number]) => (
    <button
      key={repository.id}
      type="button"
      className={cx("rail-repository", selectedRepositoryId === repository.id && "is-selected")}
      onClick={() => selectRepository(repository.id)}
      aria-current={selectedRepositoryId === repository.id ? "page" : undefined}
    >
      <span className={cx("rail-repository__edge", `is-${repository.health}`)} />
      <span className="rail-repository__main">
        <span className="rail-repository__name">
          {repository.pinned && <Pin size={11} aria-label="Pinned" />}
          {repositoryDisplayName(repository)}
        </span>
        <span className="rail-repository__branch">
          <GitBranch size={11} />
          {repository.branch ?? repository.detachedSha ?? "Detached"}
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
    <aside className="repository-rail" aria-label="Repository navigation">
      <div className="rail-header">
        <button
          className="rail-brand"
          type="button"
          onClick={() => selectRepository(null)}
          aria-label="Open repository dashboard"
        >
          <GitViewerMark />
          <span>
            <strong>GitViewer</strong>
            <small>repository control</small>
          </span>
        </button>
        <IconButton
          icon={ChevronLeft}
          label="Collapse repository rail"
          onClick={() => setRailCollapsed(true)}
        />
      </div>

      <button
        type="button"
        className={cx("rail-home", !selectedRepositoryId && "is-selected")}
        onClick={() => selectRepository(null)}
      >
        <Home size={15} />
        <span>Overview</span>
        <StatusPip tone="running" label={`${repositories.length} indexed`} />
      </button>

      <label className="rail-search">
        <Search size={14} aria-hidden="true" />
        <span className="sr-only">Search repositories</span>
        <input
          value={repositoryQuery}
          onChange={(event) => setRepositoryQuery(event.target.value)}
          placeholder="Find name, path, branch…"
        />
        <kbd>/</kbd>
      </label>

      <div className="rail-filters" aria-label="Repository filters">
        {repositoryFilterOptions.map((filter) => (
          <button
            key={filter.value}
            type="button"
            className={attentionFilter === filter.value ? "is-active" : ""}
            onClick={() => setAttentionFilter(filter.value)}
          >
            {filter.label}
          </button>
        ))}
      </div>

      <div className="rail-list">
        {isLoading &&
          Array.from({ length: 7 }, (_, index) => (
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

      <footer className="rail-footer">
        <span className="rail-freshness">
          <span className="live-dot" /> Updated{" "}
          {relativeTime(new Date(Date.now() - 20_000).toISOString())}
        </span>
        <IconButton
          icon={theme === "dark" ? Sun : Moon}
          label={`Use ${theme === "dark" ? "light" : "dark"} theme`}
          onClick={() => setTheme(theme === "dark" ? "light" : "dark")}
        />
        <IconButton icon={Settings2} label="Preferences" />
      </footer>
    </aside>
  );
}
