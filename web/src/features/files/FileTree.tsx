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
}: {
  node: TreeNode;
  selectedPath: string | null;
  onSelect: (path: string) => void;
  depth?: number;
}) {
  const [open, setOpen] = useState(depth < 1);
  const directory = node.type === "directory";
  return (
    <div className="tree-item">
      <button
        type="button"
        className={cx("tree-row", selectedPath === node.path && "is-selected")}
        style={{ paddingLeft: 10 + depth * 14 }}
        onClick={() => (directory ? setOpen((value) => !value) : onSelect(node.path))}
      >
        {directory ? (
          open ? (
            <ChevronDown size={13} />
          ) : (
            <ChevronRight size={13} />
          )
        ) : (
          <span className="tree-indent" />
        )}
        {directory ? open ? <FolderOpen size={14} /> : <Folder size={14} /> : <File size={14} />}
        <span>{node.name}</span>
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
        open &&
        node.children?.map((child) => (
          <TreeItem
            key={child.path}
            node={child}
            selectedPath={selectedPath}
            onSelect={onSelect}
            depth={depth + 1}
          />
        ))}
    </div>
  );
}

export function FileTree({
  nodes,
  selectedPath,
  onSelect,
}: {
  nodes: TreeNode[];
  selectedPath: string | null;
  onSelect: (path: string) => void;
}) {
  return (
    <nav className="file-tree" aria-label="Repository files">
      {nodes.map((node) => (
        <TreeItem key={node.path} node={node} selectedPath={selectedPath} onSelect={onSelect} />
      ))}
    </nav>
  );
}
