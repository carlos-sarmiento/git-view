import { describe, expect, it } from "vitest";
import type { RepositoryStatus } from "./types";
import { changeCountsFromFiles, optimisticallyApplyChangeOperation } from "./optimisticChanges";

const status: RepositoryStatus = {
  repositoryId: "repo-1",
  refreshedAt: "2026-07-26T12:00:00Z",
  files: [
    { path: "src/mixed.ts", status: "modified", staged: true, unstaged: true },
    { path: "src/new.ts", status: "untracked", staged: false, unstaged: true },
    { path: "src/nested/other.ts", status: "modified", staged: false, unstaged: true },
    { path: "source/outside.ts", status: "added", staged: true, unstaged: false },
  ],
};

describe("optimistic stage state", () => {
  it("stages one side of a mixed file without dropping the path", () => {
    const next = optimisticallyApplyChangeOperation(status, "stage", {
      scope: "files",
      paths: ["src/mixed.ts"],
    });

    expect(next?.files).toHaveLength(status.files.length);
    expect(next?.files[0]).toMatchObject({
      path: "src/mixed.ts",
      staged: true,
      unstaged: false,
      status: "modified",
    });
    expect(next?.files[1]).toBe(status.files[1]);
  });

  it("matches directory boundaries and promotes untracked files to staged additions", () => {
    const next = optimisticallyApplyChangeOperation(status, "stage", {
      scope: "folders",
      paths: ["src"],
    });

    expect(
      next?.files.map(({ path, status, staged, unstaged }) => ({
        path,
        status,
        staged,
        unstaged,
      })),
    ).toEqual([
      { path: "src/mixed.ts", status: "modified", staged: true, unstaged: false },
      { path: "src/new.ts", status: "added", staged: true, unstaged: false },
      { path: "src/nested/other.ts", status: "modified", staged: true, unstaged: false },
      { path: "source/outside.ts", status: "added", staged: true, unstaged: false },
    ]);
    expect(changeCountsFromFiles(next?.files ?? [])).toEqual({
      staged: 4,
      unstaged: 0,
      untracked: 0,
      conflicted: 0,
    });
  });

  it("unstages every indexed path while retaining its working-copy representation", () => {
    const next = optimisticallyApplyChangeOperation(status, "unstage", {
      scope: "all",
      paths: [],
    });

    expect(next?.files).toHaveLength(status.files.length);
    expect(next?.files[0]).toMatchObject({ staged: false, unstaged: true, status: "modified" });
    expect(next?.files[3]).toMatchObject({ staged: false, unstaged: true, status: "untracked" });
    expect(changeCountsFromFiles(next?.files ?? [])).toEqual({
      staged: 0,
      unstaged: 2,
      untracked: 2,
      conflicted: 0,
    });
  });
});
