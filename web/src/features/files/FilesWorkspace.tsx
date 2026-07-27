import {
  ChevronsDownUp,
  ChevronsUpDown,
  Copy,
  FileSearch,
  FolderTree,
  Search,
  SplitSquareHorizontal,
  X,
} from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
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

function directoryPaths(nodes: TreeNode[]): string[] {
  return nodes.flatMap((node) =>
    node.type === "directory" ? [node.path, ...directoryPaths(node.children ?? [])] : [],
  );
}

function fileCount(nodes: TreeNode[]): number {
  return nodes.reduce(
    (count, node) => count + (node.type === "file" ? 1 : fileCount(node.children ?? [])),
    0,
  );
}

function ancestorPaths(path: string): string[] {
  const parts = path.split("/");
  return parts.slice(0, -1).map((_, index) => parts.slice(0, index + 1).join("/"));
}

function formatFileSize(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(bytes < 10 * 1024 ? 1 : 0)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

export function FilesWorkspace({ repositoryId }: { repositoryId: string }) {
  const treeQuery = useRepositoryTree(repositoryId);
  const { data: tree = [], isLoading: treeLoading, error: treeError } = treeQuery;
  const { data: status } = useRepositoryStatus(repositoryId);
  const { theme, selectedPath, selectPath, setWorkspaceMode } = useUIStore();
  const [query, setQuery] = useState("");
  const [expandedPaths, setExpandedPaths] = useState<Set<string>>(new Set());
  const initializedRepository = useRef<string | null>(null);
  const panelLayout = useSyncedPanelLayout("files");
  const filteredTree = useMemo(() => filterTree(tree, query), [tree, query]);
  const allDirectoryPaths = useMemo(() => directoryPaths(tree), [tree]);
  const totalFiles = useMemo(() => fileCount(tree), [tree]);
  const visibleFiles = useMemo(() => fileCount(filteredTree), [filteredTree]);
  const {
    data: file,
    isLoading: fileLoading,
    error: fileError,
  } = useFileContent(repositoryId, selectedPath);
  const breadcrumbs = selectedPath?.split("/") ?? [];
  const selectedChange = status?.files.find((item) => item.path === selectedPath);

  useEffect(() => {
    if (treeLoading || initializedRepository.current === repositoryId) return;
    setExpandedPaths(
      new Set(tree.filter((node) => node.type === "directory").map((node) => node.path)),
    );
    initializedRepository.current = repositoryId;
  }, [repositoryId, tree, treeLoading]);

  useEffect(() => {
    if (!selectedPath) return;
    setExpandedPaths((current) => {
      const next = new Set(current);
      ancestorPaths(selectedPath).forEach((path) => next.add(path));
      return next;
    });
  }, [selectedPath]);

  const toggleDirectory = (path: string) => {
    setExpandedPaths((current) => {
      const next = new Set(current);
      if (next.has(path)) next.delete(path);
      else next.add(path);
      return next;
    });
  };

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
            <div className="file-explorer-heading">
              <span>
                <FolderTree size={15} />
                <strong>Files</strong>
                <small>{query ? `${visibleFiles} of ${totalFiles}` : totalFiles}</small>
              </span>
              <div className="file-explorer-actions">
                <IconButton
                  icon={ChevronsUpDown}
                  label="Expand all folders"
                  disabled={!allDirectoryPaths.length}
                  onClick={() => setExpandedPaths(new Set(allDirectoryPaths))}
                />
                <IconButton
                  icon={ChevronsDownUp}
                  label="Collapse all folders"
                  disabled={!allDirectoryPaths.length}
                  onClick={() => setExpandedPaths(new Set())}
                />
              </div>
            </div>
            <label>
              <Search size={13} />
              <input
                value={query}
                onChange={(event) => setQuery(event.target.value)}
                placeholder="Find filename…"
                aria-label="Find filename"
              />
              {query && (
                <button type="button" aria-label="Clear file search" onClick={() => setQuery("")}>
                  <X size={12} />
                </button>
              )}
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
              expandedPaths={expandedPaths}
              onToggle={toggleDirectory}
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
                <div className="source-toolbar__identity">
                  <nav aria-label="File breadcrumbs">
                    {breadcrumbs.map((part, index) => (
                      <span key={`${part}-${index}`}>{part}</span>
                    ))}
                  </nav>
                  {file && (
                    <small>
                      {file.language} · {formatFileSize(file.size)}
                    </small>
                  )}
                </div>
                <div className="source-toolbar__actions">
                  <IconButton
                    icon={Copy}
                    label="Copy repository file path"
                    onClick={() => void navigator.clipboard?.writeText(selectedPath)}
                  />
                  <button
                    type="button"
                    disabled={!selectedChange}
                    title={selectedChange ? "Open this file's changes" : "This file has no changes"}
                    onClick={() => {
                      if (!selectedChange) return;
                      selectPath(selectedPath, diffBaselineForFile(selectedChange));
                      setWorkspaceMode("changes");
                    }}
                  >
                    <SplitSquareHorizontal size={14} />
                    Open diff context
                  </button>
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
