import { describe, expect, it } from "vitest";
import { mockRepositories } from "./mock";
import { dashboardRefreshInterval, repositoryResourceQueryKeys } from "./queries";

describe("repository realtime invalidation", () => {
  it("covers every repository-scoped read model affected by Git events", () => {
    expect(repositoryResourceQueryKeys("repo-1")).toEqual([
      ["repository", "repo-1"],
      ["status", "repo-1"],
      ["tree", "repo-1"],
      ["file", "repo-1"],
      ["diff", "repo-1"],
      ["commits", "repo-1"],
      ["commit", "repo-1"],
      ["commit-diff", "repo-1"],
      ["branches", "repo-1"],
      ["operation-state", "repo-1"],
    ]);
  });
});

describe("dashboard repository polling", () => {
  it("uses the configured base interval while repositories need attention", () => {
    expect(dashboardRefreshInterval(mockRepositories, 15_000)).toBe(15_000);
  });

  it("backs off as one bounded list request when every repository is long-clean", () => {
    const now = Date.parse("2026-07-25T12:00:00Z");
    const clean = mockRepositories.map((repository) => ({
      ...repository,
      health: "clean" as const,
      operationState: null,
      ahead: 0,
      behind: 0,
      counts: { staged: 0, unstaged: 0, untracked: 0, conflicted: 0 },
      lastActivity: "2026-07-25T10:00:00Z",
    }));
    expect(dashboardRefreshInterval(clean, 15_000, now)).toBe(60_000);
  });
});
