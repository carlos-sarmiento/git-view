import { describe, expect, it } from "vitest";
import type { FileChange } from "../../api/types";
import { diffBaselineForFile } from "./diffContext";

function change(overrides: Partial<FileChange>): FileChange {
  return {
    path: "README.md",
    status: "modified",
    staged: false,
    unstaged: false,
    ...overrides,
  };
}

describe("FilesWorkspace diff context", () => {
  it("chooses the working-tree baseline whenever unstaged changes exist", () => {
    expect(diffBaselineForFile(change({ staged: true, unstaged: true }))).toBe("unstaged");
    expect(diffBaselineForFile(change({ unstaged: true }))).toBe("unstaged");
  });

  it("chooses the index baseline for staged-only files", () => {
    expect(diffBaselineForFile(change({ staged: true }))).toBe("staged");
  });
});
