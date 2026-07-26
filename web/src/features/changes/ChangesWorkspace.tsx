import { useState } from "react";
import { ChevronLeft, GitCommitHorizontal } from "lucide-react";
import { Panel, PanelGroup, PanelResizeHandle } from "react-resizable-panels";
import {
  useConfirmDiscard,
  usePreviewDiscard,
  useRepository,
  useRepositoryStatus,
  useRunOperation,
} from "../../api/queries";
import type { DiscardPreview } from "../../api/types";
import { useSyncedPanelLayout } from "../../app/panelLayouts";
import { DialogFrame } from "../../design-system/primitives";
import { ChangeList } from "./ChangeList";
import { CommitPanel } from "./CommitPanel";
import { DiffViewer } from "./DiffViewer";

export function ChangesWorkspace({ repositoryId }: { repositoryId: string }) {
  const { data: status } = useRepositoryStatus(repositoryId);
  const { data: repository } = useRepository(repositoryId);
  const operation = useRunOperation(repositoryId);
  const previewDiscard = usePreviewDiscard(repositoryId);
  const confirmDiscard = useConfirmDiscard(repositoryId);
  const [discardPreview, setDiscardPreview] = useState<DiscardPreview | null>(null);
  const [commitPanelCollapsed, setCommitPanelCollapsed] = useState(
    () => sessionStorage.getItem("gitviewer.commit-panel-collapsed") === "true",
  );
  const panelLayout = useSyncedPanelLayout("changes");
  const files = status?.files ?? [];
  const stagedCount = files.filter((file) => file.staged).length;
  const publishedLikely = Boolean(repository?.upstream && repository.ahead === 0);

  const onAction = (kind: string, path?: string, scope: "files" | "folders" | "all" = "files") => {
    if (operation.isPending || previewDiscard.isPending || confirmDiscard.isPending) return;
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
  const setCommitPanel = (collapsed: boolean) => {
    setCommitPanelCollapsed(collapsed);
    sessionStorage.setItem("gitviewer.commit-panel-collapsed", String(collapsed));
  };

  return (
    <>
      <PanelGroup
        ref={panelLayout.groupRef}
        direction="horizontal"
        onLayout={commitPanelCollapsed ? undefined : panelLayout.onLayout}
        className="workspace-panels"
      >
        <Panel
          defaultSize={commitPanelCollapsed ? 30 : panelLayout.layout[0]}
          minSize={18}
          maxSize={38}
        >
          <ChangeList
            files={files}
            onAction={onAction}
            error={actionError}
            pendingAction={
              operation.isPending
                ? operation.variables?.operation
                : previewDiscard.isPending || confirmDiscard.isPending
                  ? "discard"
                  : null
            }
          />
        </Panel>
        <PanelResizeHandle className="resize-handle" />
        <Panel defaultSize={commitPanelCollapsed ? 70 : panelLayout.layout[1]} minSize={34}>
          <div className="changes-diff-panel">
            <DiffViewer repositoryId={repositoryId} />
            {commitPanelCollapsed && (
              <button
                type="button"
                className="commit-panel-reopen"
                title="Open create commit panel"
                onClick={() => setCommitPanel(false)}
              >
                <ChevronLeft size={14} />
                <GitCommitHorizontal size={14} />
                <span>Create commit</span>
                <strong>{stagedCount}</strong>
              </button>
            )}
          </div>
        </Panel>
        {!commitPanelCollapsed && (
          <>
            <PanelResizeHandle className="resize-handle" />
            <Panel defaultSize={panelLayout.layout[2]} minSize={20} maxSize={36}>
              <CommitPanel
                repositoryId={repositoryId}
                stagedCount={stagedCount}
                publishedLikely={publishedLikely}
                onCollapse={() => setCommitPanel(true)}
              />
            </Panel>
          </>
        )}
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
              disabled={!discardPreview || confirmDiscard.isPending}
              onClick={() => {
                if (!discardPreview) return;
                confirmDiscard.mutate(discardPreview, { onSuccess: () => setDiscardPreview(null) });
              }}
            >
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
