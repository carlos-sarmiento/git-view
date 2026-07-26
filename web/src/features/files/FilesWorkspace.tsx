import { Columns2, FileSearch, Search, SplitSquareHorizontal } from "lucide-react";
import { useMemo, useState } from "react";
import { Panel, PanelGroup, PanelResizeHandle } from "react-resizable-panels";
import { useFileContent, useRepositoryStatus, useRepositoryTree } from "../../api/queries";
import type { TreeNode } from "../../api/types";
import { useSyncedPanelLayout } from "../../app/panelLayouts";
import { useUIStore } from "../../app/store";
import { ActionError, EmptyState, IconButton, Skeleton } from "../../design-system/primitives";
import { FileTree } from "./FileTree";
import { SourceViewer } from "./SourceViewer";
import { diffBaselineForFile } from "./diffContext";

function filterTree(nodes: TreeNode[], query: string): TreeNode[] {
  if (!query.trim()) return nodes;
  const normalized = query.toLowerCase();
  return nodes.flatMap((node) => {
    if (node.type === "file") return node.path.toLowerCase().includes(normalized) ? [node] : [];
    const children = filterTree(node.children ?? [], query);
    return children.length ? [{ ...node, children }] : [];
  });
}

export function FilesWorkspace({ repositoryId }: { repositoryId: string }) {
  const treeQuery = useRepositoryTree(repositoryId);
  const { data: tree = [], isLoading: treeLoading, error: treeError } = treeQuery;
  const { data: status } = useRepositoryStatus(repositoryId);
  const { theme, selectedPath, selectPath, setWorkspaceMode } = useUIStore();
  const [query, setQuery] = useState("");
  const panelLayout = useSyncedPanelLayout("files");
  const filteredTree = useMemo(() => filterTree(tree, query), [tree, query]);
  const {
    data: file,
    isLoading: fileLoading,
    error: fileError,
  } = useFileContent(repositoryId, selectedPath);
  const breadcrumbs = selectedPath?.split("/") ?? [];

  return (
    <PanelGroup
      ref={panelLayout.groupRef}
      direction="horizontal"
      onLayout={panelLayout.onLayout}
      className="workspace-panels"
    >
      <Panel defaultSize={panelLayout.layout[0]} minSize={16} maxSize={36}>
        <section className="files-sidebar">
          <header>
            <strong>Repository files</strong>
            <label>
              <Search size={13} />
              <input
                value={query}
                onChange={(event) => setQuery(event.target.value)}
                placeholder="Find filename…"
                aria-label="Find filename"
              />
            </label>
          </header>
          <ActionError error={treeError} title="Repository files could not be loaded" />
          {treeLoading ? (
            <div className="file-tree-loading" aria-label="Loading repository files">
              <Skeleton />
              <Skeleton />
              <Skeleton />
              <Skeleton />
            </div>
          ) : filteredTree.length ? (
            <FileTree
              nodes={filteredTree}
              selectedPath={selectedPath}
              onSelect={(path) => selectPath(path)}
              expandAll={Boolean(query.trim())}
            />
          ) : (
            <p className="file-tree-empty">
              {treeError
                ? "The file tree could not be loaded. See the error notification for details."
                : query
                  ? "No file paths match this search."
                  : "This repository does not contain any files."}
            </p>
          )}
        </section>
      </Panel>
      <PanelResizeHandle className="resize-handle" />
      <Panel defaultSize={panelLayout.layout[1]} minSize={40}>
        <section className="source-panel">
          {selectedPath ? (
            <>
              <header className="source-toolbar">
                <nav aria-label="File breadcrumbs">
                  {breadcrumbs.map((part, index) => (
                    <span key={`${part}-${index}`}>{part}</span>
                  ))}
                </nav>
                <div>
                  <button
                    type="button"
                    onClick={() => {
                      const change = status?.files.find((item) => item.path === selectedPath);
                      selectPath(selectedPath, diffBaselineForFile(change));
                      setWorkspaceMode("changes");
                    }}
                  >
                    <SplitSquareHorizontal size={14} />
                    Open diff context
                  </button>
                  <IconButton icon={Columns2} label="Split file view" />
                </div>
              </header>
              <ActionError error={fileError} title="File content could not be loaded" />
              {fileLoading && (
                <div className="source-loading" aria-label="Loading file content">
                  <Skeleton />
                  <Skeleton />
                  <Skeleton />
                </div>
              )}
              {file?.truncated && (
                <div className="limit-banner">Showing a bounded preview of this large file.</div>
              )}
              {file && (
                <div className="source-editor">
                  <SourceViewer file={file} theme={theme} />
                </div>
              )}
              {!fileLoading && fileError && (
                <EmptyState
                  icon={FileSearch}
                  title="File could not be opened"
                  detail="The full error is available in the notification. Choose another file or retry after refreshing repository state."
                />
              )}
            </>
          ) : (
            <EmptyState
              icon={FileSearch}
              title="Choose a file to inspect"
              detail="This browser is read-only. Changed files can be opened directly in their staged or unstaged diff context."
            />
          )}
        </section>
      </Panel>
    </PanelGroup>
  );
}
