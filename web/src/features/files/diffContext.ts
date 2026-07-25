import type { FileChange } from "../../api/types";

export function diffBaselineForFile(file: FileChange | undefined): "staged" | "unstaged" {
  if (file?.unstaged) return "unstaged";
  return "staged";
}
