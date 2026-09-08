import type { AttentionFilter } from "../api/types";

export type WorkspaceMode = "changes" | "history" | "files";
export type DiffMode = "split" | "inline";
export type ChangeListMode = "tree" | "flat";
export type Theme = "dark" | "light";
export type RepositoryView = "list" | "cards";
export type PaneLayoutKey = "changes" | "history" | "files";
export const uiPreferencesVersion = 2;

export interface PaneLayouts {
  changes: number[];
  history: number[];
  files: number[];
}

export interface SyncedUIPreferences {
  version: number;
  theme: Theme;
  workspaceMode: WorkspaceMode;
  diffMode: DiffMode;
  changeListMode: ChangeListMode;
  repositoryView: RepositoryView;
  attentionFilter: AttentionFilter;
  operationDrawerOpen: boolean;
  railCollapsed: boolean;
  lineWrapping: boolean;
  paneLayouts: PaneLayouts;
}

export const defaultSyncedUIPreferences: SyncedUIPreferences = {
  version: uiPreferencesVersion,
  theme: "dark",
  workspaceMode: "changes",
  diffMode: "split",
  changeListMode: "tree",
  repositoryView: "list",
  attentionFilter: "all",
  operationDrawerOpen: true,
  railCollapsed: false,
  lineWrapping: true,
  paneLayouts: {
    changes: [25, 75],
    history: [72, 28],
    files: [24, 76],
  },
};

const attentionFilters: AttentionFilter[] = [
  "all",
  "attention",
  "dirty",
  "staged",
  "conflicted",
  "ahead",
  "behind",
  "detached",
  "interrupted",
  "clean",
];

const layoutBounds: Record<PaneLayoutKey, { minimums: number[]; maximums: number[] }> = {
  changes: { minimums: [18, 62], maximums: [38, 82] },
  history: { minimums: [58, 22], maximums: [78, 42] },
  files: { minimums: [16, 64], maximums: [36, 84] },
};

export function isValidPaneLayout(key: PaneLayoutKey, value: unknown): value is number[] {
  if (!Array.isArray(value)) return false;
  const bounds = layoutBounds[key];
  if (value.length !== bounds.minimums.length) return false;
  if (
    !value.every(
      (size, index) =>
        typeof size === "number" &&
        Number.isFinite(size) &&
        size >= bounds.minimums[index] &&
        size <= bounds.maximums[index],
    )
  ) {
    return false;
  }
  const total = value.reduce((sum, size) => sum + size, 0);
  return total >= 99.5 && total <= 100.5;
}

export function normalizeUIPreferences(
  value: unknown,
  fallback: SyncedUIPreferences,
): SyncedUIPreferences {
  if (!value || typeof value !== "object" || Array.isArray(value)) return fallback;
  const candidate = value as Record<string, unknown>;
  const currentVersion = candidate.version === uiPreferencesVersion;
  const paneLayouts =
    candidate.paneLayouts &&
    typeof candidate.paneLayouts === "object" &&
    !Array.isArray(candidate.paneLayouts)
      ? (candidate.paneLayouts as Record<string, unknown>)
      : {};
  // Reclaim the old commit sidebar width for the diff pane.
  const oldChanges = paneLayouts.changes;
  const changes =
    Array.isArray(oldChanges) &&
    oldChanges.length === 3 &&
    oldChanges.every((size) => typeof size === "number" && Number.isFinite(size)) &&
    Math.abs(oldChanges.reduce((sum, size) => sum + size, 0) - 100) < 0.5
      ? [oldChanges[0], oldChanges[1] + oldChanges[2]]
      : oldChanges;
  return {
    version: uiPreferencesVersion,
    theme:
      candidate.theme === "dark" || candidate.theme === "light" ? candidate.theme : fallback.theme,
    workspaceMode:
      candidate.workspaceMode === "changes" ||
      candidate.workspaceMode === "history" ||
      candidate.workspaceMode === "files"
        ? candidate.workspaceMode
        : fallback.workspaceMode,
    diffMode:
      candidate.diffMode === "split" || candidate.diffMode === "inline"
        ? candidate.diffMode
        : fallback.diffMode,
    changeListMode:
      candidate.changeListMode === "tree" || candidate.changeListMode === "flat"
        ? candidate.changeListMode
        : fallback.changeListMode,
    repositoryView:
      candidate.repositoryView === "list" || candidate.repositoryView === "cards"
        ? candidate.repositoryView
        : fallback.repositoryView,
    attentionFilter: attentionFilters.includes(candidate.attentionFilter as AttentionFilter)
      ? (candidate.attentionFilter as AttentionFilter)
      : fallback.attentionFilter,
    operationDrawerOpen:
      typeof candidate.operationDrawerOpen === "boolean"
        ? candidate.operationDrawerOpen
        : fallback.operationDrawerOpen,
    railCollapsed:
      typeof candidate.railCollapsed === "boolean"
        ? candidate.railCollapsed
        : fallback.railCollapsed,
    lineWrapping: currentVersion
      ? typeof candidate.lineWrapping === "boolean"
        ? candidate.lineWrapping
        : fallback.lineWrapping
      : true,
    paneLayouts: {
      changes: isValidPaneLayout("changes", changes)
        ? [...changes]
        : [...fallback.paneLayouts.changes],
      history: isValidPaneLayout("history", paneLayouts.history)
        ? [...paneLayouts.history]
        : [...fallback.paneLayouts.history],
      files: isValidPaneLayout("files", paneLayouts.files)
        ? [...paneLayouts.files]
        : [...fallback.paneLayouts.files],
    },
  };
}
