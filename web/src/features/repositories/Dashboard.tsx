import {
  AlertTriangle,
  ArrowDown,
  ArrowUp,
  GitBranch,
  Grid2X2,
  List,
  RefreshCw,
  ScanSearch,
  Search,
  SearchX,
  X,
} from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import type { CSSProperties } from "react";
import { useRepositories, useScans } from "../../api/queries";
import type { RepositorySummary } from "../../api/types";
import { relativeTime, repositoryDisplayName } from "../../app/format";
import { useUIStore } from "../../app/store";
import {
  EmptyState,
  IconButton,
  Pill,
  SegmentedControl,
  StatusPip,
  cx,
} from "../../design-system/primitives";
import {
  filterRepositories,
  matchesRepositoryFilter,
  organizeRepositories,
  repositoryFilterOptions,
  visibleRepositoryWindow,
} from "./repositoryFilters";
import { RequestErrorBanner, RequestErrorState } from "../common/RequestError";
import { DiscoveryDialog } from "./DiscoveryDialog";
import { WorktreeVisibilityToggle } from "./WorktreeVisibilityToggle";
import { RepositoryKind } from "./RepositoryKind";
import { RepositoryHierarchy } from "./RepositoryHierarchy";

const repositoryWindowSize = 200;
const noRepositories: RepositorySummary[] = [];

function RepositoryStateSummary({ repository }: { repository: RepositorySummary }) {
  if (repository.operationState)
    return (
      <Pill tone="danger">
        <AlertTriangle size={12} /> {repository.operationState} paused
      </Pill>
    );
  if (repository.counts.conflicted)
    return (
      <Pill tone="danger">
        <AlertTriangle size={12} /> {repository.counts.conflicted} conflicts
      </Pill>
    );
  const changeCount =
    repository.counts.staged + repository.counts.unstaged + repository.counts.untracked;
  if (changeCount > 0)
    return (
      <Pill tone="warning">
        {changeCount} changed · {repository.counts.staged} staged
      </Pill>
    );
  return (
    <StatusPip
      tone={repository.health}
      label={repository.health === "stale" ? "Path unavailable" : "Clean"}
    />
  );
}

function SyncState({ repository }: { repository: RepositorySummary }) {
  if (!repository.upstream) return <Pill tone="neutral">Not published</Pill>;
  if (!repository.ahead && !repository.behind)
    return <span className="sync-state sync-state--even">In sync</span>;
  return (
    <span className="sync-state">
      {repository.ahead > 0 && (
        <span>
          <ArrowUp size={12} />
          {repository.ahead}
        </span>
      )}
      {repository.behind > 0 && (
        <span>
          <ArrowDown size={12} />
          {repository.behind}
        </span>
      )}
    </span>
  );
}

export function Dashboard() {
  const { data, error, isLoading, refetch, isFetching, dataUpdatedAt } = useRepositories();
  const repositories = data ?? noRepositories;
  // A failed first load has no data to show; never present it as an empty index.
  const repositoriesUnavailable = Boolean(error) && !data;
  const { data: scans = [] } = useScans();
  const {
    repositoryQuery,
    setRepositoryQuery,
    attentionFilter,
    setAttentionFilter,
    repositoryView,
    setRepositoryView,
    worktreesVisible,
    setWorktreesVisible,
    selectRepository,
  } = useUIStore();
  const filtered = useMemo(
    () => filterRepositories(repositories, repositoryQuery, attentionFilter),
    [repositories, repositoryQuery, attentionFilter],
  );
  const [visibleLimit, setVisibleLimit] = useState(repositoryWindowSize);
  const [discoveryOpen, setDiscoveryOpen] = useState(false);
  useEffect(
    () => setVisibleLimit(repositoryWindowSize),
    [repositoryQuery, attentionFilter, worktreesVisible],
  );
  const organized = useMemo(
    () => organizeRepositories(filtered, worktreesVisible, repositories),
    [filtered, worktreesVisible, repositories],
  );
  const visibleRepositories = useMemo(
    () => visibleRepositoryWindow(organized, visibleLimit),
    [organized, visibleLimit],
  );
  const worktreeCount = repositories.filter((repository) => repository.worktree?.isLinked).length;
  const attentionCount = repositories.filter(
    (repository) => repository.health === "attention" || repository.operationState,
  ).length;
  const dirtyCount = repositories.filter((repository) =>
    matchesRepositoryFilter(repository, "dirty"),
  ).length;
  const aheadCount = repositories.filter((repository) => repository.ahead > 0).length;
  const scan = scans[0];

  return (
    <main className="dashboard" aria-labelledby="dashboard-title">
      <header className="dashboard-header">
        <div>
          <span className="eyebrow">Repository field report</span>
          <h1 id="dashboard-title">What needs attention?</h1>
          <p>Live Git state across every configured root and linked worktree.</p>
        </div>
        <div className="dashboard-header__actions">
          <span className={cx("scan-summary", error && "is-error")}>
            <span className="live-dot" />
            {repositoriesUnavailable
              ? "Repository index unavailable"
              : scan
                ? `${scan.found} repositories · ${scan.visited.toLocaleString()} paths scanned`
                : `${repositories.length} repositories indexed`}
          </span>
          <IconButton
            icon={RefreshCw}
            label="Refresh repository status"
            className={isFetching ? "is-spinning" : ""}
            onClick={() => void refetch()}
          />
          <IconButton
            icon={ScanSearch}
            label="Manage repository discovery"
            onClick={() => setDiscoveryOpen(true)}
          />
          <SegmentedControl
            value={repositoryView}
            onChange={setRepositoryView}
            label="Repository view"
            options={[
              { value: "list", label: "List", icon: List },
              { value: "cards", label: "Cards", icon: Grid2X2 },
            ]}
          />
        </div>
      </header>

      {repositoriesUnavailable ? (
        <section className="dashboard-unavailable" aria-label="Repositories">
          <RequestErrorState
            error={error}
            subject="Repositories"
            onRetry={() => void refetch()}
            retrying={isFetching}
            retryLabel="Retry loading repositories"
          />
        </section>
      ) : (
        <>
          {error && (
            <RequestErrorBanner
              className="dashboard-stale-banner"
              error={error}
              subject="Repository status"
              updatedAt={dataUpdatedAt}
              onRetry={() => void refetch()}
              retrying={isFetching}
              retryLabel="Retry loading repositories"
            />
          )}
          <section className="dashboard-metrics" aria-label="Repository summary">
            <article className="metric metric--signal">
              <span className="metric__label">Indexed</span>
              <strong>{repositories.length}</strong>
              <small>across {new Set(repositories.map((item) => item.rootName)).size} roots</small>
            </article>
            <article>
              <span className="metric__label">Needs attention</span>
              <strong>{attentionCount}</strong>
              <small>conflict or interrupted state</small>
            </article>
            <article>
              <span className="metric__label">Working copies</span>
              <strong>{dirtyCount}</strong>
              <small>repositories with local edits</small>
            </article>
            <article>
              <span className="metric__label">Outgoing</span>
              <strong>{aheadCount}</strong>
              <small>branches ready to push</small>
            </article>
          </section>

          <section className="dashboard-triage" aria-label="Find and filter repositories">
            <label className="dashboard-search">
              <Search size={15} aria-hidden="true" />
              <span className="sr-only">Search repositories</span>
              <input
                value={repositoryQuery}
                onChange={(event) => setRepositoryQuery(event.target.value)}
                placeholder="Search name, alias, path, branch, upstream, remote, or group"
              />
              {repositoryQuery && (
                <button
                  type="button"
                  aria-label="Clear repository search"
                  title="Clear repository search"
                  onClick={() => setRepositoryQuery("")}
                >
                  <X size={13} />
                </button>
              )}
            </label>
            <div className="dashboard-filters" aria-label="Repository status filters">
              {repositoryFilterOptions.map((filter) => {
                const count = repositories.filter((repository) =>
                  matchesRepositoryFilter(repository, filter.value),
                ).length;
                return (
                  <button
                    key={filter.value}
                    type="button"
                    className={attentionFilter === filter.value ? "is-active" : ""}
                    aria-pressed={attentionFilter === filter.value}
                    onClick={() => setAttentionFilter(filter.value)}
                  >
                    {filter.label}
                    <span>{count}</span>
                  </button>
                );
              })}
            </div>
            <div className="dashboard-result-tools">
              <WorktreeVisibilityToggle
                count={worktreeCount}
                visible={worktreesVisible}
                onChange={setWorktreesVisible}
              />
              <span className="dashboard-result-count" aria-live="polite">
                {organized.length.toLocaleString()} shown
              </span>
            </div>
          </section>

          <section className="repository-board" aria-label="Repositories">
            <div className="repository-board__header">
              <span>Repository</span>
              <span>Working copy</span>
              <span>Branch / upstream</span>
              <span>Sync</span>
              <span>Activity</span>
              <span className="sr-only">Open</span>
            </div>
            <div
              className={cx("repository-board__body", repositoryView === "cards" && "is-card-view")}
            >
              {isLoading &&
                Array.from({ length: 7 }, (_, index) => (
                  <div className="repository-row repository-row--loading" key={index}>
                    <span />
                    <span />
                    <span />
                    <span />
                  </div>
                ))}
              {!isLoading && (
                <RepositoryHierarchy
                  key={`${repositoryQuery}:${attentionFilter}`}
                  entries={visibleRepositories}
                  renderRepository={({ repository, depth, relationship }) => (
                    <button
                      type="button"
                      className={cx(
                        "repository-row",
                        relationship && `repository-type--${relationship}`,
                        repository.worktree?.isLinked && "repository-row--worktree",
                        depth > 0 && "repository-row--nested-worktree",
                      )}
                      style={{ "--repository-depth": depth } as CSSProperties}
                      key={repository.id}
                      onClick={() => selectRepository(repository.id)}
                    >
                      <span className="repository-identity">
                        <span
                          className={cx("repository-identity__mark", `is-${repository.health}`)}
                        >
                          {repositoryDisplayName(repository).slice(0, 2).toUpperCase()}
                        </span>
                        <span>
                          <strong title={repositoryDisplayName(repository)}>
                            {repositoryDisplayName(repository)}
                          </strong>
                          <small title={repository.path}>
                            <RepositoryKind kind={relationship} />
                            {repository.path}
                          </small>
                        </span>
                      </span>
                      <span>
                        <RepositoryStateSummary repository={repository} />
                      </span>
                      <span className="repository-branch">
                        <GitBranch size={13} />
                        <span>
                          <strong>
                            {repository.branch ?? repository.detachedSha ?? "Detached HEAD"}
                          </strong>
                          <small>{repository.upstream ?? "No upstream"}</small>
                        </span>
                      </span>
                      <SyncState repository={repository} />
                      <span className="repository-activity">
                        <strong>{relativeTime(repository.lastActivity)}</strong>
                        <small
                          className={
                            repository.lastOperation?.state === "failed" ? "is-failed" : ""
                          }
                        >
                          {repository.lastOperation
                            ? `${repository.lastOperation.kind} ${repository.lastOperation.state}`
                            : "No recent operation"}
                        </small>
                      </span>
                      <span className="repository-row__arrow">→</span>
                    </button>
                  )}
                />
              )}
              {!isLoading && visibleRepositories.length < organized.length && (
                <div className="repository-window-footer">
                  <span>
                    Showing {visibleRepositories.length.toLocaleString()} of{" "}
                    {organized.length.toLocaleString()} repositories
                  </span>
                  <button
                    type="button"
                    onClick={() => setVisibleLimit((limit) => limit + repositoryWindowSize)}
                  >
                    Show {Math.min(repositoryWindowSize, organized.length - visibleLimit)} more
                  </button>
                </div>
              )}
              {!isLoading && organized.length === 0 && (
                <EmptyState
                  icon={SearchX}
                  title="No repositories in this view"
                  detail="Try a different search or attention filter. Repository discovery keeps running in the background."
                />
              )}
            </div>
          </section>
        </>
      )}
      <DiscoveryDialog open={discoveryOpen} onClose={() => setDiscoveryOpen(false)} />
    </main>
  );
}
