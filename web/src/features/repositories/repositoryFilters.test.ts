import { describe, expect, it } from "vitest";
import { mockRepositories } from "../../api/mock";
import {
  filterRepositories,
  matchesRepositoryFilter,
  organizeRepositories,
  visibleRepositoryWindow,
} from "./repositoryFilters";

describe("repository filters", () => {
  it("nests independent repositories by closest directory without confusing path prefixes", () => {
    const base = mockRepositories[0];
    const root = { ...base, id: "root", filesystemPath: "/dev/git-view" };
    const child = { ...base, id: "child", filesystemPath: "/dev/git-view/.tmp/alpha" };
    const grandchild = {
      ...base,
      id: "grandchild",
      filesystemPath: "/dev/git-view/.tmp/alpha/inner",
    };
    const sibling = { ...base, id: "sibling", filesystemPath: "/dev/git-view-other" };
    const all = [root, grandchild, child, sibling];
    const organized = organizeRepositories(all, true);
    expect(organized.map(({ repository }) => repository.id)).toEqual([
      "root",
      "child",
      "grandchild",
      "sibling",
    ]);
    expect(organized[1]).toMatchObject({
      relationship: "nested",
      depth: 1,
      parent: { id: "root" },
    });
    expect(organized[2]).toMatchObject({
      relationship: "nested",
      depth: 2,
      parent: { id: "child" },
    });
    expect(organized[3].relationship).toBeUndefined();
    expect(organizeRepositories([child], true, all)[0]).toMatchObject({
      relationship: "nested",
      depth: 0,
    });
    expect(organizeRepositories(all, false)).toHaveLength(4);
  });

  it("prefers Git relationships over physical containment", () => {
    const base = mockRepositories[0];
    const root = { ...base, id: "root", filesystemPath: "/dev/root" };
    const main = { ...base, id: "main", filesystemPath: "/dev/main" };
    const linked = {
      ...base,
      id: "linked",
      filesystemPath: "/dev/root/linked",
      worktree: { isLinked: true, mainRepositoryId: "main" },
    };
    expect(organizeRepositories([root, main, linked], true)[2]).toMatchObject({
      relationship: "worktree",
      parent: { id: "main" },
    });
  });

  it("finds repositories by alias, path, and branch", () => {
    expect(filterRepositories(mockRepositories, "site", "all").map((repo) => repo.id)).toEqual([
      "site",
    ]);
    expect(filterRepositories(mockRepositories, ".dotfiles", "all").map((repo) => repo.id)).toEqual(
      ["dotfiles"],
    );
    expect(
      filterRepositories(mockRepositories, "perf/console", "all").map((repo) => repo.id),
    ).toEqual(["console-worktree"]);
    expect(
      filterRepositories(mockRepositories, "origin/main", "all").map((repo) => repo.id),
    ).toEqual(["orchard", "site", "dotfiles"]);
  });

  it("distinguishes every dashboard attention state", () => {
    const byId = Object.fromEntries(mockRepositories.map((repo) => [repo.id, repo]));
    expect(matchesRepositoryFilter(byId.orchard, "attention")).toBe(true);
    expect(matchesRepositoryFilter(byId.gitviewer, "staged")).toBe(true);
    expect(matchesRepositoryFilter(byId.site, "ahead")).toBe(true);
    expect(matchesRepositoryFilter(byId.site, "behind")).toBe(true);
    expect(matchesRepositoryFilter(byId.dotfiles, "clean")).toBe(true);
    expect(matchesRepositoryFilter(byId.orchard, "conflicted")).toBe(true);
    expect(matchesRepositoryFilter(byId.orchard, "interrupted")).toBe(true);

    const detached = {
      ...byId.dotfiles,
      id: "detached",
      branch: null,
      detachedSha: "123456789abc",
    };
    expect(matchesRepositoryFilter(detached, "detached")).toBe(true);
  });

  it("does not treat ahead-only repositories as dirty working copies", () => {
    const aheadOnly = {
      ...mockRepositories[3],
      ahead: 2,
      health: "dirty" as const,
    };
    expect(matchesRepositoryFilter(aheadOnly, "dirty")).toBe(false);
  });

  it("bounds the initial repository render window without changing result order", () => {
    const repositories = Array.from({ length: 1_000 }, (_, index) => ({
      ...mockRepositories[index % mockRepositories.length],
      id: `repo-${index}`,
    }));
    const visible = visibleRepositoryWindow(repositories, 200);
    expect(visible).toHaveLength(200);
    expect(visible[0]?.id).toBe("repo-0");
    expect(visible.at(-1)?.id).toBe("repo-199");
  });

  it("places linked worktrees immediately beneath their indexed main repository", () => {
    const organized = organizeRepositories(mockRepositories, true);
    const mainIndex = organized.findIndex(({ repository }) => repository.id === "orchard");

    expect(organized[mainIndex + 1]?.repository.id).toBe("console-worktree");
    expect(organized[mainIndex + 1]?.parent?.id).toBe("orchard");
  });

  it("recursively nests submodules and their linked worktrees beneath the true repository", () => {
    const base = mockRepositories[0];
    const superproject = { ...base, id: "superproject", name: "superproject" };
    const submodule = {
      ...base,
      id: "submodule",
      name: "submodule",
      submodule: { isSubmodule: true, parentRepositoryId: "superproject" },
    };
    const linked = {
      ...base,
      id: "linked",
      name: "linked",
      worktree: { isLinked: true, mainRepositoryId: "submodule" },
      // Worktree identity takes precedence over any stale submodule metadata.
      submodule: { isSubmodule: true, parentRepositoryId: "superproject" },
    };
    const nestedSubmodule = {
      ...base,
      id: "nested-submodule",
      name: "nested-submodule",
      submodule: { isSubmodule: true, parentRepositoryId: "linked" },
    };

    const organized = organizeRepositories(
      [nestedSubmodule, linked, submodule, superproject],
      true,
    );

    expect(organized.map(({ repository }) => repository.id)).toEqual([
      "superproject",
      "submodule",
      "linked",
      "nested-submodule",
    ]);
    expect(organized.map(({ depth }) => depth)).toEqual([0, 1, 2, 3]);
    expect(organized[2]).toMatchObject({
      parent: { id: "submodule" },
      root: { id: "superproject" },
      relationship: "worktree",
    });
    expect(organized[3]).toMatchObject({
      parent: { id: "linked" },
      root: { id: "superproject" },
      relationship: "submodule",
    });
  });

  it("can hide linked worktrees even when their main repository is not indexed", () => {
    const orphan = {
      ...mockRepositories[0],
      id: "orphan-worktree",
      worktree: { isLinked: true },
    };
    const organized = organizeRepositories([...mockRepositories, orphan], false);

    expect(organized.some(({ repository }) => repository.id === "console-worktree")).toBe(false);
    expect(organized.some(({ repository }) => repository.id === "orphan-worktree")).toBe(false);
    expect(organized.some(({ repository }) => repository.id === "orchard")).toBe(true);
  });

  it("keeps submodules visible when linked worktrees are hidden", () => {
    const submodule = {
      ...mockRepositories[0],
      id: "submodule",
      submodule: { isSubmodule: true, parentRepositoryId: "orchard" },
    };
    const organized = organizeRepositories([...mockRepositories, submodule], false);

    expect(organized.some(({ repository }) => repository.id === "submodule")).toBe(true);
    expect(organized.find(({ repository }) => repository.id === "submodule")?.parent?.id).toBe(
      "orchard",
    );
  });
});
