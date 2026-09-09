import type { RepositoryHierarchyEntry } from "./repositoryFilters";

export type RepositoryFolderNode = {
  id: string;
  name: string;
  path: string;
  entry?: RepositoryHierarchyEntry;
  children: RepositoryFolderNode[];
  count: number;
};

// Insert filesystem folders between repository nodes, retaining Git's parent
// relationships when a worktree lives outside its main repository's directory.
export function repositoryFolders(entries: RepositoryHierarchyEntry[]): RepositoryFolderNode[] {
  const roots: RepositoryFolderNode[] = [];
  const repositories = new Map<string, RepositoryFolderNode>();
  for (const entry of entries) {
    repositories.set(entry.repository.id, {
      id: entry.repository.id,
      name: entry.repository.name,
      path: entry.repository.filesystemPath ?? entry.repository.path,
      entry,
      children: [],
      count: 1,
    });
  }
  for (const entry of entries) {
    const node = repositories.get(entry.repository.id)!;
    const parent = entry.parent ? repositories.get(entry.parent.id) : undefined;
    let siblings = parent?.children ?? roots;
    let relative = "";
    if (parent && node.path.startsWith(`${parent.path.replace(/\/+$/, "")}/`)) {
      relative = node.path.slice(parent.path.replace(/\/+$/, "").length + 1);
    } else if (!parent && !entry.repository.path.startsWith("/")) {
      // API paths are relative to their configured scan root. Avoid exposing
      // absolute filesystem ancestors when no scan-root-relative path exists.
      relative = entry.repository.path;
    }
    const directories = relative
      .split("/")
      .slice(0, -1)
      .filter((part) => part && part !== ".");
    let folderPath = parent?.path ?? entry.repository.rootName;
    if (!directories.includes("..")) {
      for (const name of directories) {
        folderPath += `/${name}`;
        const id = `folder:${parent?.id ?? entry.repository.rootName}:${folderPath}`;
        let folder = siblings.find((sibling) => sibling.id === id);
        if (!folder) {
          folder = { id, name, path: folderPath, children: [], count: 0 };
          siblings.push(folder);
        }
        siblings = folder.children;
      }
    }
    siblings.push(node);
  }
  const count = (node: RepositoryFolderNode): number => {
    node.count =
      (node.entry ? 1 : 0) + node.children.reduce((total, child) => total + count(child), 0);
    return node.count;
  };
  roots.forEach(count);
  const compact = (node: RepositoryFolderNode): RepositoryFolderNode => {
    node.children = node.children.map(compact);
    // Only compress a single folder child: never cross a repository or hide
    // a branching point. Keep the outer ID so collapse state stays stable.
    while (!node.entry && node.children.length === 1 && !node.children[0].entry) {
      const child = node.children[0];
      node.name += `/${child.name}`;
      node.path = child.path;
      node.children = child.children;
    }
    return node;
  };
  return roots.map(compact);
}
