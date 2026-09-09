import { ChevronDown, ChevronRight, Folder } from "lucide-react";
import { Fragment, useMemo, useState } from "react";
import type { CSSProperties, ReactNode } from "react";
import type { RepositoryHierarchyEntry } from "./repositoryFilters";
import { repositoryFolders } from "./repositoryFolders";
import type { RepositoryFolderNode } from "./repositoryFolders";

export function RepositoryHierarchy({
  entries,
  renderRepository,
}: {
  entries: RepositoryHierarchyEntry[];
  renderRepository: (entry: RepositoryHierarchyEntry) => ReactNode;
}) {
  const nodes = useMemo(() => repositoryFolders(entries), [entries]);
  const [collapsed, setCollapsed] = useState<Set<string>>(new Set());
  const render = (node: RepositoryFolderNode, depth: number): ReactNode => {
    if (node.entry)
      return (
        <Fragment key={node.id}>
          {renderRepository({ ...node.entry, depth })}
          {node.children.map((child) => render(child, depth + 1))}
        </Fragment>
      );
    const expanded = !collapsed.has(node.id);
    return (
      <Fragment key={node.id}>
        <button
          type="button"
          className="repository-folder"
          title={node.path}
          style={{ "--repository-depth": depth } as CSSProperties}
          aria-expanded={expanded}
          aria-label={`${expanded ? "Collapse" : "Expand"} folder ${node.name}`}
          onClick={() =>
            setCollapsed((previous) => {
              const next = new Set(previous);
              if (next.has(node.id)) next.delete(node.id);
              else next.add(node.id);
              return next;
            })
          }
        >
          {expanded ? <ChevronDown size={12} /> : <ChevronRight size={12} />}
          <Folder size={13} />
          <span>{node.name}</span>
          <small>{node.count}</small>
        </button>
        {expanded && node.children.map((child) => render(child, depth + 1))}
      </Fragment>
    );
  };
  return nodes.map((node) => render(node, 0));
}
