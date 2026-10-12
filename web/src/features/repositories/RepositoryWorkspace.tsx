import { FileCode2, GitCommitHorizontal, History } from "lucide-react";
import { useState } from "react";
import {
  useOperations,
  useOperationState,
  useRepository,
  useRepositoryStatus,
  useRunOperation,
} from "../../api/queries";
import { describeRequestFailure } from "../../api/client";
import { useUIStore } from "../../app/store";
import { ActionError, ButtonSpinner, DialogFrame, Pill, cx } from "../../design-system/primitives";
import { ChangesWorkspace } from "../changes/ChangesWorkspace";
import { FilesWorkspace } from "../files/FilesWorkspace";
import { HistoryWorkspace } from "../history/HistoryWorkspace";
import {
  operationMatchesAction,
  repositoryOperationsInFlight,
} from "../operations/operationActivity";
import { RepositoryHeader } from "./RepositoryHeader";

const modes = [
  { value: "changes" as const, label: "Changes", icon: GitCommitHorizontal },
  { value: "history" as const, label: "History", icon: History },
  { value: "files" as const, label: "Files", icon: FileCode2 },
];

export function RepositoryWorkspace({ repositoryId }: { repositoryId: string }) {
  const { data: repository, error: repositoryError } = useRepository(repositoryId);
  // The live-state indicator must not claim to be watching while requests fail.
  const { error: statusError } = useRepositoryStatus(repositoryId);
  const refreshError = repositoryError ?? statusError;
  const { data: operationState } = useOperationState(repositoryId);
  const operation = useRunOperation(repositoryId);
  const { data: operations = [] } = useOperations();
  const [abortDialogOpen, setAbortDialogOpen] = useState(false);
  const { workspaceMode, setWorkspaceMode } = useUIStore();
  const changeCount = repository
    ? repository.counts.staged + repository.counts.unstaged + repository.counts.untracked
    : 0;
  const activeOperations = repositoryOperationsInFlight(operations, repositoryId);
  const continuePending =
    (operation.isPending && operation.variables?.operation === "operation-state/continue") ||
    activeOperations.some((activeOperation) =>
      operationMatchesAction(activeOperation.kind, "operation-state/continue"),
    );
  const abortPending =
    (operation.isPending && operation.variables?.operation === "operation-state/abort") ||
    activeOperations.some((activeOperation) =>
      operationMatchesAction(activeOperation.kind, "operation-state/abort"),
    );
  const repositoryBusy = operation.isPending || activeOperations.length > 0;

  return (
    <div className="repository-workspace">
      <RepositoryHeader repositoryId={repositoryId} />
      {operationState?.active && (
        <div className="interrupted-banner" role="alert">
          <span>
            <strong>{operationState.active} in progress</strong>
            <small>
              {operationState.conflicts.length > 0
                ? `${operationState.conflicts.length} conflicted path${operationState.conflicts.length === 1 ? " remains" : "s remain"}. Resolve externally and stage the result before continuing.`
                : "Git reports the interrupted operation is ready for the next explicit step."}
            </small>
          </span>
          <div>
            <button
              type="button"
              disabled={!operationState.canAbort}
              onClick={() => setAbortDialogOpen(true)}
            >
              Abort {operationState.active}
            </button>
            <button
              type="button"
              className="primary"
              aria-busy={continuePending || undefined}
              disabled={!operationState.canContinue || repositoryBusy}
              onClick={() => operation.mutate({ operation: "operation-state/continue" })}
            >
              {continuePending && <ButtonSpinner />}
              {continuePending ? "Continuing…" : "Continue"}
            </button>
          </div>
        </div>
      )}
      <ActionError error={operation.error} title="Interrupted operation action failed" />
      <nav className="workspace-tabs" aria-label="Repository workspace">
        {modes.map(({ value, label, icon: Icon }) => (
          <button
            type="button"
            key={value}
            className={cx(workspaceMode === value && "is-active")}
            aria-current={workspaceMode === value ? "page" : undefined}
            onClick={() => setWorkspaceMode(value)}
          >
            <Icon size={14} />
            <span>{label}</span>
            {value === "changes" && changeCount > 0 && <Pill tone="warning">{changeCount}</Pill>}
          </button>
        ))}
        <span className="workspace-tabs__spacer" />
        <span
          className={cx("workspace-refresh-state", refreshError && "is-error")}
          title={refreshError ? describeRequestFailure(refreshError).detail : undefined}
        >
          <span className="live-dot" />
          {refreshError
            ? `Live updates interrupted · ${describeRequestFailure(refreshError).title}`
            : "Watching working tree and Git metadata"}
        </span>
      </nav>
      <div className="workspace-content">
        {workspaceMode === "changes" && <ChangesWorkspace repositoryId={repositoryId} />}
        {workspaceMode === "history" && <HistoryWorkspace repositoryId={repositoryId} />}
        {workspaceMode === "files" && <FilesWorkspace repositoryId={repositoryId} />}
      </div>
      <DialogFrame
        open={abortDialogOpen}
        eyebrow="Destructive recovery action"
        title={`Abort ${operationState?.active ?? "interrupted operation"}?`}
        onClose={() => setAbortDialogOpen(false)}
        footer={
          <>
            <button type="button" onClick={() => setAbortDialogOpen(false)}>
              Keep operation
            </button>
            <button
              type="button"
              className="danger"
              aria-busy={abortPending || undefined}
              disabled={!operationState?.stateToken || repositoryBusy}
              onClick={() => {
                if (!operationState?.stateToken) return;
                operation.mutate(
                  {
                    operation: "operation-state/abort",
                    body: { confirmed: true, expectedStateToken: operationState.stateToken },
                  },
                  { onSuccess: () => setAbortDialogOpen(false) },
                );
              }}
            >
              {abortPending && <ButtonSpinner />}
              {abortPending ? "Aborting…" : `Abort ${operationState?.active ?? "operation"}`}
            </button>
          </>
        }
      >
        <div className="scope-summary is-danger">
          <strong>
            Repository state will be returned to its pre-{operationState?.active} condition.
          </strong>
          <span>
            This invokes Git's operation-specific abort command. Any resolved conflict work from
            this interrupted operation may be discarded.
          </span>
        </div>
        {operationState?.conflicts.map((path) => (
          <code key={path}>{path}</code>
        ))}
      </DialogFrame>
    </div>
  );
}
