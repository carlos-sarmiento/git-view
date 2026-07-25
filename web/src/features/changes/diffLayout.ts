import type { DiffLine, FileDiff } from "../../api/types";

export interface SplitDiffRow {
  oldLine?: DiffLine;
  newLine?: DiffLine;
}

export interface CombinedDiffLine {
  markers: string[];
  content: string;
}

export function combinedDiffParentCount(header: string): number {
  const marker = header.match(/^(@{3,})\s/);
  return marker ? marker[1].length - 1 : 0;
}

export function hasCombinedDiff(diff: FileDiff): boolean {
  return diff.hunks.some((hunk) => combinedDiffParentCount(hunk.header) > 0);
}

export function splitCombinedDiffLine(line: DiffLine, parentCount: number): CombinedDiffLine {
  if (parentCount <= 0 || line.content.length < parentCount) {
    return { markers: [], content: line.content };
  }
  const prefix = line.content.slice(0, parentCount);
  if (![...prefix].every((marker) => marker === " " || marker === "+" || marker === "-")) {
    return { markers: [], content: line.content };
  }
  return { markers: [...prefix], content: line.content.slice(parentCount) };
}

export function buildSplitRows(lines: DiffLine[]): SplitDiffRow[] {
  const rows: SplitDiffRow[] = [];
  let index = 0;
  while (index < lines.length) {
    const line = lines[index];
    if (line.kind === "context" || line.kind === "header") {
      rows.push({ oldLine: line, newLine: line });
      index += 1;
      continue;
    }
    if (line.kind === "addition") {
      rows.push({ newLine: line });
      index += 1;
      continue;
    }

    const deletions: DiffLine[] = [];
    const additions: DiffLine[] = [];
    while (index < lines.length && lines[index].kind === "deletion") {
      deletions.push(lines[index]);
      index += 1;
    }
    while (index < lines.length && lines[index].kind === "addition") {
      additions.push(lines[index]);
      index += 1;
    }
    const rowCount = Math.max(deletions.length, additions.length);
    for (let row = 0; row < rowCount; row += 1) {
      rows.push({ oldLine: deletions[row], newLine: additions[row] });
    }
  }
  return rows;
}

export function visibleDiffPatch(diff: FileDiff): string {
  const lines = [`diff -- ${diff.path}`];
  for (const hunk of diff.hunks) {
    lines.push(hunk.header);
    const combined = combinedDiffParentCount(hunk.header) > 0;
    for (const line of hunk.lines) {
      if (combined) {
        lines.push(line.content);
        continue;
      }
      const prefix = line.kind === "addition" ? "+" : line.kind === "deletion" ? "-" : " ";
      lines.push(`${prefix}${line.content}`);
    }
  }
  return lines.join("\n");
}
