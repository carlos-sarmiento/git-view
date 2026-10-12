import { useVirtualizer } from "@tanstack/react-virtual";
import {
  ArrowDown,
  ArrowUp,
  ChevronRight,
  Copy,
  FileDiff,
  GitCommitHorizontal,
  Search,
} from "lucide-react";
import { useMemo, useRef, useState } from "react";
import { Panel, PanelGroup, PanelResizeHandle } from "react-resizable-panels";
import { useCommit, useCommitDiff, useCommits, useRepositoryStatus } from "../../api/queries";
import type { CommitSummary, FileDiff as StructuredFileDiff } from "../../api/types";
import { relativeTime } from "../../app/format";
import { useSyncedPanelLayout } from "../../app/panelLayouts";
import {
  ActionError,
  ButtonSpinner,
  ContentLoadingState,
  Pill,
  Skeleton,
  StatusPip,
  cx,
} from "../../design-system/primitives";
import { RequestErrorState } from "../common/RequestError";
import { CommitGraph } from "./CommitGraph";

const commitFileStatusCode = {
  modified: "M",
  added: "A",
  deleted: "D",
  renamed: "R",
  untracked: "?",
  conflicted: "!",
  copied: "C",
  "type-changed": "T",
  unchanged: "·",
  unmerged: "!",
  ignored: "I",
} as const;

function CommitFilePreview({
  diff,
  loading,
  path,
}: {
  diff: StructuredFileDiff | undefined;
  loading: boolean;
  path: string;
}) {
  if (loading)
    return (
      <ContentLoadingState
        className="commit-diff-loading-state"
        label="Loading commit diff"
        detail={path}
      />
    );
  if (!diff) return null;
  if (diff.binary)
    return <p className="commit-diff-note">Binary change. Text preview is unavailable.</p>;
  if (diff.hunks.length === 0)
    return <p className="commit-diff-note">No textual hunks were returned for this path.</p>;
  return (
    <div className="commit-file-diff" aria-label={`Commit diff for ${diff.path}`}>
      {diff.truncated && <div className="commit-diff-limit">Bounded at the server limit.</div>}
      {diff.hunks.map((hunk) => (
        <section key={hunk.id}>
          <h3>{hunk.header}</h3>
          {hunk.lines.map((line, index) => (
            <div className={cx("commit-diff-line", `is-${line.kind}`)} key={`${hunk.id}-${index}`}>
              <span>{line.oldNumber ?? ""}</span>
              <span>{line.newNumber ?? ""}</span>
              <code>
                {line.kind === "addition" ? "+" : line.kind === "deletion" ? "−" : " "}
                {line.content}
              </code>
            </div>
          ))}
        </section>
      ))}
    </div>
  );
}

function CommitDetails({
  repositoryId,
  commit,
}: {
  repositoryId: string;
  commit: CommitSummary | null;
}) {
  const { data: detail, isLoading, error } = useCommit(repositoryId, commit?.sha ?? null);
  const [selectedPath, setSelectedPath] = useState<string | null>(null);
  const activePath = selectedPath ?? detail?.changedFiles[0]?.path ?? null;
  const {
    data: queriedFileDiff,
    isFetching: diffFetching,
    error: diffError,
  } = useCommitDiff(repositoryId, commit?.sha ?? null, activePath);
  const fileDiff = queriedFileDiff?.path === activePath ? queriedFileDiff : undefined;

  if (!commit)
    return (
      <div className="commit-details-empty">
        <GitCommitHorizontal size={24} />
        <strong>Select a commit</strong>
        <span>Changed files and commit metadata appear here without leaving the graph.</span>
      </div>
    );
  if (isLoading && !detail)
    return (
      <aside className="commit-details commit-details--loading">
        <Skeleton />
        <Skeleton />
        <Skeleton />
      </aside>
    );

  const resolved = detail ?? commit;
  const changedFiles = detail?.changedFiles ?? [];
  const additions = changedFiles.reduce((total, file) => total + (file.additions ?? 0), 0);
  const deletions = changedFiles.reduce((total, file) => total + (file.deletions ?? 0), 0);

  return (
    <aside className="commit-details">
      <header>
        <span className="eyebrow">Commit details</span>
        <h2>{resolved.message}</h2>
        {(detail?.body || resolved.description) && <p>{detail?.body || resolved.description}</p>}
      </header>
      <ActionError error={error} title="Commit details could not be loaded" />
      <dl>
        <div>
          <dt>Author</dt>
          <dd>{detail?.authorInfo?.name ?? resolved.author}</dd>
        </div>
        <div>
          <dt>Committed</dt>
          <dd>{new Date(detail?.committedAt ?? resolved.authoredAt).toLocaleString()}</dd>
        </div>
        <div>
          <dt>SHA</dt>
          <dd>
            <code>{resolved.sha}</code>
            <button
              type="button"
              aria-label="Copy commit SHA"
              title="Copy commit SHA"
              onClick={() => void navigator.clipboard?.writeText(resolved.sha)}
            >
              <Copy size={13} />
            </button>
          </dd>
        </div>
      </dl>
      <section className="commit-file-summary">
        <header>
          <strong>Changed files</strong>
          <span>
            <b className="additions">+{additions}</b>
            <b className="deletions">−{deletions}</b>
          </span>
        </header>
        {changedFiles.map((file) => (
          <button
            type="button"
            key={file.path}
            className={cx(activePath === file.path && "is-selected")}
            aria-pressed={activePath === file.path}
            onClick={() => setSelectedPath(file.path)}
          >
            <FileDiff size={13} />
            <span>{file.path}</span>
            <small>{commitFileStatusCode[file.status]}</small>
            <ChevronRight size={13} />
          </button>
        ))}
        {!error && !isLoading && changedFiles.length === 0 && (
          <p className="commit-diff-note">This commit has no changed paths.</p>
        )}
      </section>
      {activePath && (
        <section className="commit-diff-preview">
          <header>
            <strong>{activePath}</strong>
            {diffFetching && fileDiff && <span>refreshing</span>}
          </header>
          <ActionError error={diffError} title="Commit diff could not be loaded" />
          {!diffError && (
            <CommitFilePreview
              diff={fileDiff}
              loading={diffFetching && !fileDiff}
              path={activePath}
            />
          )}
        </section>
      )}
    </aside>
  );
}

export function HistoryWorkspace({ repositoryId }: { repositoryId: string }) {
  const history = useCommits(repositoryId);
  const commits = useMemo(
    () => history.data?.pages.flatMap((page) => page.items) ?? [],
    [history.data],
  );
  const historyUnavailable = Boolean(history.error) && !history.data;
  const { data: status, error: statusError } = useRepositoryStatus(repositoryId);
  const [selectedSha, setSelectedSha] = useState<string | null>(null);
  const [query, setQuery] = useState("");
  const panelLayout = useSyncedPanelLayout("history");
  const parentRef = useRef<HTMLDivElement>(null);
  const filtered = useMemo(
    () =>
      commits.filter((commit) =>
        `${commit.message} ${commit.author} ${commit.sha}`
          .toLowerCase()
          .includes(query.toLowerCase()),
      ),
    [commits, query],
  );
  const virtualizer = useVirtualizer({
    count: filtered.length,
    getScrollElement: () => parentRef.current,
    estimateSize: () => 50,
    overscan: 8,
  });
  // Keep the details pane in step with the visible (filtered) list: never fall
  // back to a commit that the active query has filtered out of view.
  const selected = filtered.find((commit) => commit.sha === selectedSha) ?? filtered[0] ?? null;
  const changeCount = status?.files.length ?? 0;

  return (
    <PanelGroup
      ref={panelLayout.groupRef}
      direction="horizontal"
      onLayout={panelLayout.onLayout}
      className="workspace-panels"
    >
      <Panel defaultSize={panelLayout.layout[0]} minSize={52}>
        <section className="history-list">
          <header className="history-toolbar">
            <label>
              <Search size={14} />
              <span className="sr-only">Filter loaded commits</span>
              <input
                value={query}
                onChange={(event) => setQuery(event.target.value)}
                placeholder="Filter message, author, SHA…"
              />
            </label>
            <span>
              {historyUnavailable
                ? "Branch history unavailable"
                : `Loaded branch history · ${commits.length} commit${commits.length === 1 ? "" : "s"}`}
              {query && !historyUnavailable && ` · ${filtered.length} matching`}
            </span>
          </header>
          <div className="history-columns">
            <span>Ref / graph</span>
            <span>Commit message</span>
            <span>Author</span>
            <span>When</span>
            <span>SHA</span>
          </div>
          <div className="wip-row">
            <span className="wip-graph">
              <span />
            </span>
            <span className="wip-label">
              <Pill tone="info">WIP</Pill>
              <strong>Working copy</strong>
              <small>
                {!status && statusError ? "Status unavailable" : `${changeCount} changed paths`}
              </small>
            </span>
            <span>Local state</span>
            <span>now</span>
            <span>—</span>
          </div>
          <ActionError
            error={history.data ? history.error : null}
            title="Commit history could not be loaded"
          />
          {historyUnavailable && (
            <RequestErrorState
              compact
              error={history.error}
              subject="Commit history"
              onRetry={() => void history.refetch()}
              retrying={history.isFetching}
              retryLabel="Retry loading commit history"
            />
          )}
          <div className="history-scroll" ref={parentRef}>
            <div style={{ height: virtualizer.getTotalSize(), position: "relative" }}>
              {virtualizer.getVirtualItems().map((virtualRow) => {
                const commit = filtered[virtualRow.index];
                const previous = filtered[virtualRow.index - 1];
                return (
                  <button
                    type="button"
                    key={commit.sha}
                    className={cx("commit-row", selected?.sha === commit.sha && "is-selected")}
                    style={{ transform: `translateY(${virtualRow.start}px)` }}
                    onClick={() => setSelectedSha(commit.sha)}
                  >
                    <span className="commit-row__graph">
                      {commit.refs.map((ref) => (
                        <Pill
                          key={ref.name}
                          tone={
                            ref.kind === "current"
                              ? "current"
                              : ref.kind === "remote"
                                ? "remote"
                                : "neutral"
                          }
                        >
                          {ref.name}
                        </Pill>
                      ))}
                      <CommitGraph commit={commit} previous={previous} />
                    </span>
                    <span className="commit-row__message">
                      <strong>{commit.message}</strong>
                      {commit.state && (
                        <small className={`is-${commit.state}`}>
                          {commit.state === "outgoing" ? (
                            <ArrowUp size={11} />
                          ) : (
                            <ArrowDown size={11} />
                          )}
                          {commit.state}
                        </small>
                      )}
                    </span>
                    <span>{commit.author}</span>
                    <span>{relativeTime(commit.authoredAt)}</span>
                    <code>{commit.shortSha}</code>
                  </button>
                );
              })}
            </div>
          </div>
          <footer className="history-footer">
            <StatusPip
              tone={history.hasNextPage ? "running" : "clean"}
              label={history.hasNextPage ? "Older commits available" : "History boundary reached"}
            />
            <button
              type="button"
              aria-busy={history.isFetchingNextPage || undefined}
              disabled={!history.hasNextPage || history.isFetchingNextPage}
              onClick={() => void history.fetchNextPage()}
            >
              {history.isFetchingNextPage && <ButtonSpinner size={12} />}
              {history.isFetchingNextPage
                ? "Loading older commits…"
                : history.hasNextPage
                  ? "Load older commits"
                  : "All commits loaded"}
            </button>
          </footer>
        </section>
      </Panel>
      <PanelResizeHandle className="resize-handle" />
      <Panel defaultSize={panelLayout.layout[1]} minSize={22} maxSize={42}>
        <CommitDetails
          key={selected?.sha ?? "no-commit"}
          repositoryId={repositoryId}
          commit={selected}
        />
      </Panel>
    </PanelGroup>
  );
}
