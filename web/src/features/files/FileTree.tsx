import { ChevronDown, ChevronRight, File, Folder, FolderOpen } from "lucide-react";
import type { KeyboardEvent } from "react";
import type { TreeNode } from "../../api/types";
import { fileStatusCode, fileStatusLabel } from "../../app/format";
import { cx } from "../../design-system/primitives";

function hasChangedDescendant(node: TreeNode): boolean {
  return Boolean(node.status || node.children?.some(hasChangedDescendant));
}

function treeItems(from: HTMLElement): HTMLButtonElement[] {
  const tree = from.closest('[role="tree"]');
  return tree ? Array.from(tree.querySelectorAll<HTMLButtonElement>('[role="treeitem"]')) : [];
}

function itemLevel(item: HTMLElement): number {
  return Number(item.getAttribute("aria-level") ?? "1");
}

function moveFocus(event: KeyboardEvent<HTMLButtonElement>, direction: -1 | 1 | "first" | "last") {
  const items = treeItems(event.currentTarget);
  if (items.length === 0) return;
  const currentIndex = items.indexOf(event.currentTarget);
  const nextIndex =
    direction === "first"
      ? 0
      : direction === "last"
        ? items.length - 1
        : Math.min(items.length - 1, Math.max(0, currentIndex + direction));
  items[nextIndex]?.focus();
}

function moveToParent(event: KeyboardEvent<HTMLButtonElement>) {
  const items = treeItems(event.currentTarget);
  const currentIndex = items.indexOf(event.currentTarget);
  const level = itemLevel(event.currentTarget);
  for (let index = currentIndex - 1; index >= 0; index -= 1) {
    if (itemLevel(items[index]) < level) {
      items[index].focus();
      return;
    }
  }
}

function moveToFirstChild(event: KeyboardEvent<HTMLButtonElement>) {
  const items = treeItems(event.currentTarget);
  const currentIndex = items.indexOf(event.currentTarget);
  const next = items[currentIndex + 1];
  if (next && itemLevel(next) === itemLevel(event.currentTarget) + 1) next.focus();
}

let typeAheadBuffer = "";
let typeAheadTimer: ReturnType<typeof setTimeout> | undefined;

function typeAheadFocus(event: KeyboardEvent<HTMLButtonElement>) {
  const items = treeItems(event.currentTarget);
  if (items.length === 0) return;
  const currentIndex = items.indexOf(event.currentTarget);
  typeAheadBuffer += event.key.toLowerCase();
  if (typeAheadTimer) clearTimeout(typeAheadTimer);
  typeAheadTimer = setTimeout(() => {
    typeAheadBuffer = "";
  }, 600);
  const labelOf = (item: HTMLElement) =>
    item.querySelector(".tree-row__label")?.textContent?.toLowerCase() ?? "";
  for (let offset = 1; offset <= items.length; offset += 1) {
    const candidate = items[(currentIndex + offset) % items.length];
    if (labelOf(candidate).startsWith(typeAheadBuffer)) {
      candidate.focus();
      return;
    }
  }
}

function TreeItem({
  node,
  selectedPath,
  onSelect,
  expandedPaths,
  onToggle,
  depth = 0,
  expandAll = false,
}: {
  node: TreeNode;
  selectedPath: string | null;
  onSelect: (path: string) => void;
  expandedPaths: ReadonlySet<string>;
  onToggle: (path: string) => void;
  depth?: number;
  expandAll?: boolean;
}) {
  const directory = node.type === "directory";
  const visibleOpen = directory && (expandAll || expandedPaths.has(node.path));
  const changedBelow = directory && !node.status && hasChangedDescendant(node);

  const activate = () => (directory ? onToggle(node.path) : onSelect(node.path));

  return (
    <div className="tree-item" role="none">
      <button
        type="button"
        className={cx("tree-row", selectedPath === node.path && "is-selected")}
        role="treeitem"
        aria-level={depth + 1}
        aria-selected={directory ? undefined : selectedPath === node.path}
        onClick={activate}
        onKeyDown={(event) => {
          if (event.key === "ArrowDown") {
            event.preventDefault();
            moveFocus(event, 1);
          } else if (event.key === "ArrowUp") {
            event.preventDefault();
            moveFocus(event, -1);
          } else if (event.key === "Home") {
            event.preventDefault();
            moveFocus(event, "first");
          } else if (event.key === "End") {
            event.preventDefault();
            moveFocus(event, "last");
          } else if (event.key === "ArrowRight") {
            if (directory && !visibleOpen) {
              event.preventDefault();
              onToggle(node.path);
            } else if (directory && visibleOpen) {
              event.preventDefault();
              moveToFirstChild(event);
            }
          } else if (event.key === "ArrowLeft") {
            if (directory && visibleOpen && !expandAll) {
              event.preventDefault();
              onToggle(node.path);
            } else {
              event.preventDefault();
              moveToParent(event);
            }
          } else if (
            event.key.length === 1 &&
            event.key !== " " &&
            !event.ctrlKey &&
            !event.metaKey &&
            !event.altKey
          ) {
            event.preventDefault();
            typeAheadFocus(event);
          }
        }}
        aria-expanded={directory ? visibleOpen : undefined}
        title={directory ? `${visibleOpen ? "Collapse" : "Expand"} ${node.path}` : node.path}
      >
        <span className="tree-row__chevron" aria-hidden="true">
          {directory && (visibleOpen ? <ChevronDown size={13} /> : <ChevronRight size={13} />)}
        </span>
        {directory ? (
          visibleOpen ? (
            <FolderOpen className="tree-row__icon is-folder" size={15} />
          ) : (
            <Folder className="tree-row__icon is-folder" size={15} />
          )
        ) : (
          <File className="tree-row__icon" size={14} />
        )}
        <span className="tree-row__label">{node.name}</span>
        {changedBelow && <span className="tree-change-dot" title="Contains changed files" />}
        {node.status && (
          <span
            className={cx("file-status", `is-${node.status}`)}
            title={fileStatusLabel[node.status]}
          >
            {fileStatusCode[node.status]}
          </span>
        )}
      </button>
      {directory && visibleOpen && Boolean(node.children?.length) && (
        <div className="tree-children" role="group">
          {node.children?.map((child) => (
            <TreeItem
              key={child.path}
              node={child}
              selectedPath={selectedPath}
              onSelect={onSelect}
              expandedPaths={expandedPaths}
              onToggle={onToggle}
              depth={depth + 1}
              expandAll={expandAll}
            />
          ))}
        </div>
      )}
    </div>
  );
}

export function FileTree({
  nodes,
  selectedPath,
  onSelect,
  expandedPaths,
  onToggle,
  expandAll = false,
}: {
  nodes: TreeNode[];
  selectedPath: string | null;
  onSelect: (path: string) => void;
  expandedPaths: ReadonlySet<string>;
  onToggle: (path: string) => void;
  expandAll?: boolean;
}) {
  return (
    <div className="file-tree" role="tree" aria-label="Repository files">
      {nodes.map((node) => (
        <TreeItem
          key={node.path}
          node={node}
          selectedPath={selectedPath}
          onSelect={onSelect}
          expandedPaths={expandedPaths}
          onToggle={onToggle}
          expandAll={expandAll}
        />
      ))}
    </div>
  );
}
