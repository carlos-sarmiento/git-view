import { describe, expect, it } from "vitest";
import type { DiffLine, FileDiff } from "../../api/types";
import {
  buildSplitRows,
  combinedDiffParentCount,
  hasCombinedDiff,
  splitCombinedDiffLine,
  visibleDiffPatch,
} from "./diffLayout";

describe("structured diff layout", () => {
  it("pairs replacement blocks and preserves standalone additions", () => {
    const lines: DiffLine[] = [
      { oldNumber: 1, newNumber: 1, kind: "context", content: "same" },
      { oldNumber: 2, kind: "deletion", content: "old one" },
      { oldNumber: 3, kind: "deletion", content: "old two" },
      { newNumber: 2, kind: "addition", content: "new one" },
      { newNumber: 3, kind: "addition", content: "new two" },
      { newNumber: 4, kind: "addition", content: "new three" },
    ];

    const rows = buildSplitRows(lines);
    expect(rows).toHaveLength(4);
    expect(rows[1]).toMatchObject({
      oldLine: { content: "old one" },
      newLine: { content: "new one" },
    });
    expect(rows[3]).toMatchObject({ newLine: { content: "new three" } });
    expect(rows[3].oldLine).toBeUndefined();
  });

  it("labels copied output as the visible bounded diff", () => {
    const diff: FileDiff = {
      path: "README.md",
      baseline: "unstaged",
      binary: false,
      truncated: true,
      hunks: [
        {
          id: "one",
          header: "@@ -1 +1 @@",
          lines: [
            { oldNumber: 1, kind: "deletion", content: "before" },
            { newNumber: 1, kind: "addition", content: "after" },
          ],
        },
      ],
    };
    expect(visibleDiffPatch(diff)).toContain("@@ -1 +1 @@\n-before\n+after");
  });

  it("preserves and separates combined conflict parent columns", () => {
    const diff: FileDiff = {
      path: "conflicted.txt",
      baseline: "unstaged",
      binary: false,
      truncated: false,
      hunks: [
        {
          id: "conflict",
          header: "@@@ -1,2 -1,2 +1,6 @@@",
          lines: [{ kind: "addition", content: "++<<<<<<< HEAD" }],
        },
      ],
    };

    expect(hasCombinedDiff(diff)).toBe(true);
    expect(combinedDiffParentCount(diff.hunks[0].header)).toBe(2);
    expect(splitCombinedDiffLine(diff.hunks[0].lines[0], 2)).toEqual({
      markers: ["+", "+"],
      content: "<<<<<<< HEAD",
    });
    expect(visibleDiffPatch(diff)).toContain("\n++<<<<<<< HEAD");
  });
});
