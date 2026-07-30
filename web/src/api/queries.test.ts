import { describe, expect, it } from "vitest";
import { mockRepositories } from "./mock";
import { dashboardRefreshInterval, repositoryResourceQueryKeys, upsertOperation } from "./queries";
import type { GitOperation } from "./types";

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

  it("does not let a queued acknowledgement overwrite a terminal operation", () => {
    const terminal: GitOperation = {
      id: "operation-1",
      repositoryId: "repo-1",
      repositoryName: "repo-1",
      kind: "push",
      label: "git push",
      status: "failed",
      createdAt: "2026-07-29T00:00:00Z",
      completedAt: "2026-07-29T00:00:01Z",
    };

    expect(
      upsertOperation([terminal], { ...terminal, status: "queued", completedAt: undefined }),
    ).toEqual([terminal]);
  });

  it("preserves list order when a stale event does not advance an operation", () => {
    const newer: GitOperation = {
      id: "op-newer",
      repositoryId: "repo-1",
      repositoryName: "repo-1",
      kind: "fetch",
      label: "git fetch",
      status: "running",
      createdAt: "2026-07-29T00:00:02Z",
    };
    const older: GitOperation = {
      id: "op-older",
      repositoryId: "repo-1",
      repositoryName: "repo-1",
      kind: "stage",
      label: "git add",
      status: "running",
      createdAt: "2026-07-29T00:00:01Z",
    };
    const list = [newer, older];

    // A late queued acknowledgement for the older operation is discarded without
    // moving it to the front of the list.
    const result = upsertOperation(list, { ...older, status: "queued" });
    expect(result).toBe(list);
    expect(result.map((operation) => operation.id)).toEqual(["op-newer", "op-older"]);
  });
});

describe("dashboard repository polling", () => {
  it("never polls repository status more often than once per minute", () => {
    expect(dashboardRefreshInterval(mockRepositories, 15_000)).toBe(60_000);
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
    expect(dashboardRefreshInterval(clean, 15_000, now)).toBe(240_000);
  });
});
