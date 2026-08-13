import { useState, type CSSProperties } from "react";
import { Panel, PanelGroup, PanelResizeHandle } from "react-resizable-panels";
import {
  useConfirmDiscard,
  useOperations,
  usePreviewDiscard,
  useRepository,
  useRepositoryStatus,
  useRunOperation,
} from "../../api/queries";
import type { DiscardPreview } from "../../api/types";
import { useSyncedPanelLayout } from "../../app/panelLayouts";
import { ButtonSpinner, DialogFrame, cx } from "../../design-system/primitives";
import { repositoryOperationsInFlight } from "../operations/operationActivity";
import { ChangeList } from "./ChangeList";
import { CommitPanel } from "./CommitPanel";
import { DiffViewer } from "./DiffViewer";

export function ChangesWorkspace({ repositoryId }: { repositoryId: string }) {
  const {
    data: status,
    error: statusError,
    isLoading: statusLoading,
    isFetching: statusFetching,
    refetch: refetchStatus,
  } = useRepositoryStatus(repositoryId);
  const { data: repository } = useRepository(repositoryId);
  const operation = useRunOperation(repositoryId);
  const previewDiscard = usePreviewDiscard(repositoryId);
  const confirmDiscard = useConfirmDiscard(repositoryId);
  const { data: operations = [] } = useOperations();
  const [discardPreview, setDiscardPreview] = useState<DiscardPreview | null>(null);
  const [commitPanelCollapsed, setCommitPanelCollapsed] = useState(true);
  const panelLayout = useSyncedPanelLayout("changes");
  const files = status?.files ?? [];
  const stagedCount = files.filter((file) => file.staged).length;
  const publishedLikely = Boolean(repository?.upstream && repository.ahead === 0);
  const activeOperation = repositoryOperationsInFlight(operations, repositoryId)[0];
  const repositoryBusy =
    operation.isPending ||
    previewDiscard.isPending ||
    confirmDiscard.isPending ||
    Boolean(activeOperation);

  const onAction = (kind: string, path?: string, scope: "files" | "folders" | "all" = "files") => {
    if (repositoryBusy) return;
    if (kind === "discard" && path) {
      const change = files.find((file) => file.path === path);
      const mode = change?.status === "untracked" ? "delete-untracked" : "tracked-to-index";
      previewDiscard.mutate(
        { mode, paths: [path] },
        { onSuccess: (preview) => setDiscardPreview(preview) },
      );
      return;
    }
    operation.mutate({
      operation: kind,
      body: { scope, paths: path ? [path] : [] },
    });
  };

  const actionError = operation.error ?? previewDiscard.error ?? confirmDiscard.error;
  return (
    <>
      <PanelGroup
        ref={panelLayout.groupRef}
        direction="horizontal"
        onLayout={panelLayout.onLayout}
        className="workspace-panels"
      >
        <Panel
          className={cx("changes-list-pane", commitPanelCollapsed && "is-commit-panel-collapsed")}
          defaultSize={panelLayout.layout[0]}
          minSize={18}
          maxSize={38}
          style={
            {
              "--collapsed-list-size": `${panelLayout.layout[0]}%`,
            } as CSSProperties
          }
        >
          <ChangeList
            files={files}
            loading={statusLoading && !status}
            statusError={statusError}
            retryingStatus={statusFetching && Boolean(statusError)}
            onRetryStatus={() => void refetchStatus()}
            onAction={onAction}
            error={actionError}
            pendingAction={
              operation.isPending
                ? operation.variables?.operation
                : previewDiscard.isPending || confirmDiscard.isPending
                  ? "discard"
                  : (activeOperation?.kind ?? null)
            }
          />
        </Panel>
        <PanelResizeHandle className="resize-handle" />
        <Panel
          className={cx("changes-diff-pane", commitPanelCollapsed && "is-commit-panel-collapsed")}
          defaultSize={panelLayout.layout[1]}
          minSize={34}
        >
          <DiffViewer repositoryId={repositoryId} />
        </Panel>
        <PanelResizeHandle
          className={cx("resize-handle", commitPanelCollapsed && "is-commit-panel-collapsed")}
        />
        <Panel
          className={cx("changes-commit-pane", commitPanelCollapsed && "is-commit-panel-collapsed")}
          defaultSize={panelLayout.layout[2]}
          minSize={20}
          maxSize={36}
        >
          <CommitPanel
            repositoryId={repositoryId}
            stagedCount={stagedCount}
            publishedLikely={publishedLikely}
            collapsed={commitPanelCollapsed}
            onCollapse={() => setCommitPanelCollapsed(true)}
            onExpand={() => setCommitPanelCollapsed(false)}
          />
        </Panel>
      </PanelGroup>
      <DialogFrame
        open={Boolean(discardPreview)}
        eyebrow="Destructive Git action"
        title={
          discardPreview?.mode === "delete-untracked"
            ? "Delete untracked path?"
            : "Discard working-tree changes?"
        }
        onClose={() => setDiscardPreview(null)}
        footer={
          <>
            <button type="button" onClick={() => setDiscardPreview(null)}>
              Cancel
            </button>
            <button
              type="button"
              className="danger"
              aria-busy={confirmDiscard.isPending || undefined}
              disabled={!discardPreview || confirmDiscard.isPending}
              onClick={() => {
                if (!discardPreview) return;
                confirmDiscard.mutate(discardPreview, { onSuccess: () => setDiscardPreview(null) });
              }}
            >
              {confirmDiscard.isPending && <ButtonSpinner />}
              {confirmDiscard.isPending
                ? "Queueing…"
                : discardPreview?.mode === "delete-untracked"
                  ? "Delete permanently"
                  : "Discard changes"}
            </button>
          </>
        }
      >
        {discardPreview && (
          <>
            <div className="scope-summary is-danger">
              <strong>{discardPreview.paths.length} path selected</strong>
              {discardPreview.paths.map((path) => (
                <code key={path}>{path}</code>
              ))}
            </div>
            <p>
              {discardPreview.mode === "delete-untracked"
                ? "This removes untracked content from the server filesystem. Git cannot restore it."
                : "The working-tree copy will be restored to the staged index. Any staged version remains staged."}
            </p>
          </>
        )}
      </DialogFrame>
    </>
  );
}
