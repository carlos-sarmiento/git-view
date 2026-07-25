import { FileCode2, GitCommitHorizontal, History } from "lucide-react";
import { useState } from "react";
import { useOperationState, useRepository, useRunOperation } from "../../api/queries";
import { useUIStore } from "../../app/store";
import { ActionError, DialogFrame, Pill, cx } from "../../design-system/primitives";
import { ChangesWorkspace } from "../changes/ChangesWorkspace";
import { FilesWorkspace } from "../files/FilesWorkspace";
import { HistoryWorkspace } from "../history/HistoryWorkspace";
import { RepositoryHeader } from "./RepositoryHeader";

const modes = [
  { value: "changes" as const, label: "Changes", icon: GitCommitHorizontal },
  { value: "history" as const, label: "History", icon: History },
  { value: "files" as const, label: "Files", icon: FileCode2 },
];

export function RepositoryWorkspace({ repositoryId }: { repositoryId: string }) {
  const { data: repository } = useRepository(repositoryId);
  const { data: operationState } = useOperationState(repositoryId);
  const operation = useRunOperation(repositoryId);
  const [abortDialogOpen, setAbortDialogOpen] = useState(false);
  const { workspaceMode, setWorkspaceMode } = useUIStore();
  const changeCount = repository
    ? repository.counts.staged + repository.counts.unstaged + repository.counts.untracked
    : 0;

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
              disabled={!operationState.canContinue || operation.isPending}
              onClick={() => operation.mutate({ operation: "operation-state/continue" })}
            >
              {operation.isPending ? "Queueing…" : "Continue"}
            </button>
          </div>
        </div>
      )}
      {operation.error && (
        <div className="repository-action-error" role="alert">
          <strong>Interrupted operation action failed</strong>
          <span>{operation.error.message}</span>
          <button type="button" onClick={() => operation.reset()}>
            Dismiss
          </button>
        </div>
      )}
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
        <span className="workspace-refresh-state">
          <span className="live-dot" />
          Watching working tree and Git metadata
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
              disabled={!operationState?.stateToken || operation.isPending}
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
              {operation.isPending ? "Queueing…" : `Abort ${operationState?.active ?? "operation"}`}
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
        <ActionError error={operation.error} title="Abort could not be queued" />
      </DialogFrame>
    </div>
  );
}
