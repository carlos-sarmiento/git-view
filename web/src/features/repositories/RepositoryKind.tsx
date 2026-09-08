import { Boxes, FolderTree, GitFork } from "lucide-react";
import type { RepositoryHierarchyEntry } from "./repositoryFilters";

export function RepositoryKind({ kind }: { kind: RepositoryHierarchyEntry["relationship"] }) {
  if (!kind) return null;
  const Icon = kind === "worktree" ? GitFork : kind === "submodule" ? Boxes : FolderTree;
  const label =
    kind === "worktree" ? "Worktree" : kind === "submodule" ? "Submodule" : "Nested repo";
  const title =
    kind === "worktree"
      ? "Linked worktree: shares Git history with its main repository"
      : kind === "submodule"
        ? "Submodule: registered in its parent Git repository"
        : "Nested repository: inside another repository's directory, but independently managed";
  return (
    <span className={`repository-kind repository-kind--${kind}`} title={title}>
      <Icon size={11} aria-hidden="true" />
      {label}
    </span>
  );
}
