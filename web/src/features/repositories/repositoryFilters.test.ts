import { describe, expect, it } from "vitest";
import { mockRepositories } from "../../api/mock";
import {
  filterRepositories,
  matchesRepositoryFilter,
  visibleRepositoryWindow,
} from "./repositoryFilters";

describe("repository filters", () => {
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
});
