import {
  AlertTriangle,
  Archive,
  Check,
  ChevronLeft,
  ChevronRight,
  CircleDot,
  GitBranch,
  Home,
  MoreHorizontal,
  MonitorDown,
  Moon,
  Pin,
  Search,
  Settings2,
  Sun,
} from "lucide-react";
import { useEffect, useId, useLayoutEffect, useMemo, useRef, useState } from "react";
import type { KeyboardEvent } from "react";
import { useRepositories } from "../../api/queries";
import type { AttentionFilter } from "../../api/types";
import { relativeTime, repositoryDisplayName } from "../../app/format";
import { useInstallableApp } from "../../app/install";
import { useUIStore } from "../../app/store";
import { GitViewerMark, IconButton, StatusPip, cx } from "../../design-system/primitives";
import { filterRepositories, repositoryFilterOptions } from "./repositoryFilters";

const pinnedFilterValues = new Set<AttentionFilter>(["all", "dirty", "staged"]);
const pinnedFilterOptions = repositoryFilterOptions.filter((filter) =>
  pinnedFilterValues.has(filter.value),
);
const overflowFilterOptions = repositoryFilterOptions.filter(
  (filter) => !pinnedFilterValues.has(filter.value),
);

interface RepositoryRailFiltersProps {
  value: AttentionFilter;
  onChange: (value: AttentionFilter) => void;
}

export function RepositoryRailFilters({ value, onChange }: RepositoryRailFiltersProps) {
  const [menuOpen, setMenuOpen] = useState(false);
  const rootRef = useRef<HTMLDivElement>(null);
  const triggerRef = useRef<HTMLButtonElement>(null);
  const menuRef = useRef<HTMLDivElement>(null);
  const initialMenuFocusRef = useRef<"first" | "last" | null>(null);
  const menuId = useId();
  const promotedFilter = overflowFilterOptions.find((filter) => filter.value === value);
  const visibleFilters = promotedFilter
    ? [...pinnedFilterOptions, promotedFilter]
    : pinnedFilterOptions;

  useEffect(() => {
    if (!menuOpen) return;
    const closeOnOutsideClick = (event: MouseEvent) => {
      if (!rootRef.current?.contains(event.target as Node)) setMenuOpen(false);
    };
    document.addEventListener("mousedown", closeOnOutsideClick);
    return () => document.removeEventListener("mousedown", closeOnOutsideClick);
  }, [menuOpen]);

  useLayoutEffect(() => {
    if (menuOpen && initialMenuFocusRef.current) {
      const items = menuRef.current?.querySelectorAll<HTMLButtonElement>("[role=menuitemradio]");
      items?.[initialMenuFocusRef.current === "first" ? 0 : items.length - 1]?.focus();
      initialMenuFocusRef.current = null;
    }
  }, [menuOpen]);

  const openMenuFromKeyboard = (position: "first" | "last") => {
    initialMenuFocusRef.current = position;
    setMenuOpen(true);
  };

  const handleTriggerKeyDown = (event: KeyboardEvent<HTMLButtonElement>) => {
    if (event.key === "ArrowDown") {
      event.preventDefault();
      openMenuFromKeyboard("first");
    } else if (event.key === "ArrowUp") {
      event.preventDefault();
      openMenuFromKeyboard("last");
    } else if (event.key === "Escape" && menuOpen) {
      event.preventDefault();
      setMenuOpen(false);
    }
  };

  const handleMenuKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    const items = Array.from(
      menuRef.current?.querySelectorAll<HTMLButtonElement>("[role=menuitemradio]") ?? [],
    );
    const currentIndex = items.indexOf(document.activeElement as HTMLButtonElement);
    let nextIndex: number | undefined;

    if (event.key === "ArrowDown") nextIndex = (currentIndex + 1) % items.length;
    if (event.key === "ArrowUp") nextIndex = (currentIndex - 1 + items.length) % items.length;
    if (event.key === "Home") nextIndex = 0;
    if (event.key === "End") nextIndex = items.length - 1;
    if (event.key === "Escape") {
      event.preventDefault();
      setMenuOpen(false);
      triggerRef.current?.focus();
      return;
    }
    if (nextIndex !== undefined) {
      event.preventDefault();
      items[nextIndex]?.focus();
    }
  };

  const selectOverflowFilter = (filter: AttentionFilter) => {
    onChange(filter);
    setMenuOpen(false);
    triggerRef.current?.focus();
  };

  return (
    <div
      className="rail-filters"
      role="group"
      aria-label="Repository filters"
      ref={rootRef}
      onBlur={(event) => {
        if (!event.currentTarget.contains(event.relatedTarget)) setMenuOpen(false);
      }}
    >
      <div className="rail-filters__row">
        {visibleFilters.map((filter) => (
          <button
            key={filter.value}
            type="button"
            className={value === filter.value ? "is-active" : ""}
            aria-pressed={value === filter.value}
            onClick={() => {
              onChange(filter.value);
              setMenuOpen(false);
            }}
          >
            {filter.label}
          </button>
        ))}
        <button
          ref={triggerRef}
          type="button"
          className="rail-filters__more"
          aria-label="More repository filters"
          aria-haspopup="menu"
          aria-expanded={menuOpen}
          aria-controls={menuId}
          onClick={() => setMenuOpen((open) => !open)}
          onKeyDown={handleTriggerKeyDown}
        >
          <MoreHorizontal size={13} aria-hidden="true" />
          More
        </button>
      </div>
      {menuOpen && (
        <div
          id={menuId}
          ref={menuRef}
          className="rail-filter-menu"
          role="menu"
          aria-label="More repository filters"
          onKeyDown={handleMenuKeyDown}
        >
          {overflowFilterOptions.map((filter) => (
            <button
              key={filter.value}
              type="button"
              role="menuitemradio"
              aria-checked={value === filter.value}
              className={value === filter.value ? "is-active" : ""}
              onClick={() => selectOverflowFilter(filter.value)}
            >
              <span>{filter.label}</span>
              {value === filter.value && <Check size={13} aria-hidden="true" />}
            </button>
          ))}
        </div>
      )}
    </div>
  );
}

export function RepositoryUpdateAge({ updatedAt }: { updatedAt: number }) {
  const [now, setNow] = useState(() => Date.now());

  useEffect(() => {
    const interval = window.setInterval(() => setNow(Date.now()), 10_000);
    return () => window.clearInterval(interval);
  }, []);

  return <>{updatedAt ? relativeTime(new Date(updatedAt).toISOString(), now) : "just now"}</>;
}

export function RepositoryRail() {
  const { data: repositories = [], isLoading, dataUpdatedAt } = useRepositories();
  const { canInstall, install } = useInstallableApp();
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
        {canInstall && (
          <IconButton
            className="install-app-button"
            icon={MonitorDown}
            label="Install GitViewer app"
            onClick={() => void install()}
          />
        )}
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
        <code
          className="rail-repository__path"
          title={repository.filesystemPath ?? repository.path}
        >
          {repository.filesystemPath ?? repository.path}
        </code>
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

      <RepositoryRailFilters value={attentionFilter} onChange={setAttentionFilter} />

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
          <span className="live-dot" /> Updated <RepositoryUpdateAge updatedAt={dataUpdatedAt} />
        </span>
        {canInstall && (
          <IconButton
            className="install-app-button"
            icon={MonitorDown}
            label="Install GitViewer app"
            onClick={() => void install()}
          />
        )}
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
