import {
  AlertTriangle,
  ArrowRight,
  Check,
  ChevronDown,
  ChevronUp,
  CircleDashed,
  Clock3,
  TerminalSquare,
  X,
} from "lucide-react";
import { useCancelOperation, useOperations, useRepositories } from "../../api/queries";
import type { OperationStateSnapshot } from "../../api/types";
import { relativeTime } from "../../app/format";
import { useUIStore } from "../../app/store";
import { ActionError, ButtonSpinner, Pill, StatusPip, cx } from "../../design-system/primitives";
import { operationFollowUpCopy } from "./operationCopy";

const operationIcon = {
  queued: Clock3,
  running: CircleDashed,
  succeeded: Check,
  failed: AlertTriangle,
  cancelled: X,
};

function SnapshotCard({
  label,
  snapshot,
}: {
  label: string;
  snapshot: OperationStateSnapshot | undefined;
}) {
  if (!snapshot)
    return (
      <span className="operation-snapshot is-missing">
        <small>{label}</small>
        <strong>Not captured</strong>
      </span>
    );
  if (snapshot.captureError)
    return (
      <span className="operation-snapshot is-error">
        <small>{label} capture unavailable</small>
        <strong>{snapshot.captureError}</strong>
      </span>
    );
  const changed = snapshot.counts
    ? snapshot.counts.staged +
      snapshot.counts.unstaged +
      snapshot.counts.untracked +
      snapshot.counts.conflicted
    : 0;
  const branch =
    typeof snapshot.branch === "string"
      ? snapshot.branch
      : snapshot.branch?.name ||
        (snapshot.branch?.unborn
          ? "Unborn branch"
          : snapshot.branch?.detached
            ? "Detached HEAD"
            : "Branch unavailable");
  const interrupted =
    typeof snapshot.interrupted === "string"
      ? snapshot.interrupted
      : snapshot.interrupted?.inProgress
        ? snapshot.interrupted.type || "Git operation"
        : null;
  return (
    <span className="operation-snapshot">
      <small>{label}</small>
      <strong>{branch}</strong>
      <code>{snapshot.headOid?.slice(0, 9) ?? "no HEAD"}</code>
      <span>
        {snapshot.counts ? `${changed} changed` : "counts unavailable"}
        {interrupted && ` · ${interrupted} interrupted`}
      </span>
    </span>
  );
}

export function OperationDrawer() {
  const { data: operations = [] } = useOperations();
  const { data: repositories = [] } = useRepositories();
  const cancelOperation = useCancelOperation();
  const { operationDrawerOpen, setOperationDrawerOpen } = useUIStore();
  const active = operations.filter(
    (operation) => operation.status === "running" || operation.status === "queued",
  );
  const failures = operations.filter((operation) => operation.status === "failed");
  const repositoryNames = new Map(
    repositories.map((repository) => [repository.id, repository.alias || repository.name]),
  );
  const operationRepository = (repositoryId: string, fallback: string) =>
    repositoryNames.get(repositoryId) ?? fallback;

  return (
    <aside
      className={cx("operation-drawer", operationDrawerOpen && "is-open")}
      aria-label="Git operation history"
    >
      <button
        type="button"
        className="operation-strip"
        onClick={() => setOperationDrawerOpen(!operationDrawerOpen)}
        aria-expanded={operationDrawerOpen}
      >
        <span className="operation-strip__title">
          <TerminalSquare size={14} />
          <strong>Operations</strong>
          {active.length > 0 ? (
            <StatusPip tone="running" label={`${active.length} active`} />
          ) : (
            <span className="operation-idle">
              <span className="live-dot" />
              Idle
            </span>
          )}
          {failures.length > 0 && (
            <Pill tone="danger">
              <AlertTriangle size={11} />
              {failures.length} recent failure{failures.length === 1 ? "" : "s"}
            </Pill>
          )}
        </span>
        <span className="operation-strip__latest">
          {active[0] ? (
            <>
              <strong>
                {operationRepository(active[0].repositoryId, active[0].repositoryName)}
              </strong>{" "}
              · {active[0].label}
              {active[0].phase && ` · ${active[0].phase}`}
            </>
          ) : operations[0] ? (
            <>
              <strong>
                {operationRepository(operations[0].repositoryId, operations[0].repositoryName)}
              </strong>{" "}
              · {operations[0].label} · {relativeTime(operations[0].createdAt)}
            </>
          ) : (
            "No operations recorded"
          )}
        </span>
        {operationDrawerOpen ? <ChevronDown size={15} /> : <ChevronUp size={15} />}
      </button>
      {operationDrawerOpen && (
        <div className="operation-list">
          <ActionError error={cancelOperation.error} title="Operation could not be cancelled" />
          {operations.map((operation) => {
            const Icon = operationIcon[operation.status];
            const followUpCopy = operationFollowUpCopy(operation);
            const cancelling =
              cancelOperation.isPending && cancelOperation.variables === operation.id;
            return (
              <details
                className={cx("operation-row", `is-${operation.status}`)}
                key={operation.id}
                open={
                  operation.status === "failed" ||
                  operation.status === "running" ||
                  operation.status === "queued"
                }
              >
                <summary>
                  <span className="operation-row__icon">
                    <Icon size={14} />
                  </span>
                  <span className="operation-row__main">
                    <strong>{operation.label}</strong>
                    <small>
                      {operationRepository(operation.repositoryId, operation.repositoryName)} ·{" "}
                      {operation.summary ?? operation.status}
                    </small>
                  </span>
                  <span className="operation-row__time">
                    {operation.durationMs
                      ? `${(operation.durationMs / 1000).toFixed(1)}s`
                      : relativeTime(operation.createdAt)}
                  </span>
                  <Pill
                    tone={
                      operation.status === "failed"
                        ? "danger"
                        : operation.status === "succeeded"
                          ? "success"
                          : operation.status === "running"
                            ? "info"
                            : "neutral"
                    }
                  >
                    {operation.status}
                  </Pill>
                </summary>
                {(operation.status === "running" || operation.status === "queued") && (
                  <div className="operation-active-controls">
                    <span>
                      {operation.cancellable === false
                        ? "This operation has crossed the safe cancellation boundary."
                        : operation.status === "queued"
                          ? "Waiting for the repository mutation lock."
                          : "Cancellation is requested only when the running Git process can stop safely."}
                    </span>
                    <button
                      type="button"
                      aria-busy={cancelling || undefined}
                      disabled={cancelOperation.isPending || operation.cancellable === false}
                      onClick={() => cancelOperation.mutate(operation.id)}
                    >
                      {cancelling && <ButtonSpinner />}
                      {cancelling ? "Cancelling…" : "Cancel operation"}
                    </button>
                  </div>
                )}
                {followUpCopy && (
                  <div className="operation-follow-up" role="status">
                    <AlertTriangle size={14} />
                    <span>
                      <strong>Repository needs follow-up</strong>
                      <small>{followUpCopy}</small>
                    </span>
                  </div>
                )}
                {(operation.stateBefore || operation.stateAfter) && (
                  <div
                    className="operation-state-transition"
                    aria-label="Repository state before and after operation"
                  >
                    <SnapshotCard label="Before" snapshot={operation.stateBefore} />
                    <ArrowRight size={14} />
                    <SnapshotCard label="After" snapshot={operation.stateAfter} />
                  </div>
                )}
                {(operation.stderr || operation.stdout) && (
                  <div className="operation-output">
                    <header>
                      <span>{operation.stderr ? "Git reported" : "Git output"}</span>
                      <button
                        type="button"
                        onClick={() =>
                          void navigator.clipboard?.writeText(
                            [operation.stdout, operation.stderr].filter(Boolean).join("\n"),
                          )
                        }
                      >
                        Copy details
                      </button>
                    </header>
                    <pre>{operation.stderr || operation.stdout}</pre>
                    {operation.status === "failed" && (
                      <p>
                        Repository state was refreshed after this operation. Review the message
                        before retrying.
                      </p>
                    )}
                  </div>
                )}
              </details>
            );
          })}
        </div>
      )}
    </aside>
  );
}
