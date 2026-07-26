import { ChevronDown, ChevronRight, File, Folder, FolderOpen } from "lucide-react";
import { useState } from "react";
import type { TreeNode } from "../../api/types";
import { fileStatusCode, fileStatusLabel } from "../../app/format";
import { cx } from "../../design-system/primitives";

function TreeItem({
  node,
  selectedPath,
  onSelect,
  depth = 0,
  expandAll = false,
}: {
  node: TreeNode;
  selectedPath: string | null;
  onSelect: (path: string) => void;
  depth?: number;
  expandAll?: boolean;
}) {
  const [open, setOpen] = useState(depth < 1);
  const directory = node.type === "directory";
  const compacted = directory ? compactDirectory(node) : null;
  const visibleOpen = expandAll || open;
  const children = compacted?.node.children ?? node.children;
  return (
    <div className="tree-item">
      <button
        type="button"
        className={cx("tree-row", selectedPath === node.path && "is-selected")}
        style={{ paddingLeft: 10 + depth * 14 }}
        onClick={() => (directory ? setOpen((value) => !value) : onSelect(node.path))}
        aria-expanded={directory ? visibleOpen : undefined}
        title={directory ? `${visibleOpen ? "Collapse" : "Expand"} ${compacted?.label}` : node.path}
      >
        {directory ? (
          visibleOpen ? (
            <ChevronDown size={13} />
          ) : (
            <ChevronRight size={13} />
          )
        ) : (
          <span className="tree-indent" />
        )}
        {directory ? (
          visibleOpen ? (
            <FolderOpen size={14} />
          ) : (
            <Folder size={14} />
          )
        ) : (
          <File size={14} />
        )}
        <span>{compacted?.label ?? node.name}</span>
        {node.status && (
          <span
            className={cx("file-status", `is-${node.status}`)}
            title={fileStatusLabel[node.status]}
          >
            {fileStatusCode[node.status]}
          </span>
        )}
      </button>
      {directory &&
        visibleOpen &&
        children?.map((child) => (
          <TreeItem
            key={child.path}
            node={child}
            selectedPath={selectedPath}
            onSelect={onSelect}
            depth={depth + 1}
            expandAll={expandAll}
          />
        ))}
    </div>
  );
}

function compactDirectory(node: TreeNode) {
  const names = [node.name];
  let current = node;
  while (
    current.children?.length === 1 &&
    current.children[0]?.type === "directory" &&
    !current.status
  ) {
    current = current.children[0];
    names.push(current.name);
  }
  return { label: names.join(" / "), node: current };
}

export function FileTree({
  nodes,
  selectedPath,
  onSelect,
  expandAll = false,
}: {
  nodes: TreeNode[];
  selectedPath: string | null;
  onSelect: (path: string) => void;
  expandAll?: boolean;
}) {
  return (
    <nav className="file-tree" aria-label="Repository files">
      {nodes.map((node) => (
        <TreeItem
          key={node.path}
          node={node}
          selectedPath={selectedPath}
          onSelect={onSelect}
          expandAll={expandAll}
        />
      ))}
    </nav>
  );
}
