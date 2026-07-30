import { create } from "zustand";
import { persist } from "zustand/middleware";
import type { AttentionFilter } from "../api/types";
import { defaultSyncedUIPreferences, isValidPaneLayout, uiPreferencesVersion } from "./preferences";
import type {
  ChangeListMode,
  DiffMode,
  PaneLayoutKey,
  PaneLayouts,
  RepositoryView,
  SyncedUIPreferences,
  Theme,
  WorkspaceMode,
} from "./preferences";

export type { ChangeListMode, DiffMode, Theme, WorkspaceMode } from "./preferences";

interface UIState {
  theme: Theme;
  selectedRepositoryId: string | null;
  workspaceMode: WorkspaceMode;
  diffMode: DiffMode;
  changeListMode: ChangeListMode;
  repositoryView: RepositoryView;
  worktreesVisible: boolean;
  attentionFilter: AttentionFilter;
  repositoryQuery: string;
  selectedPath: string | null;
  selectedBaseline: "staged" | "unstaged";
  fileTreeExpandedPaths: Record<string, string[]>;
  operationDrawerOpen: boolean;
  railCollapsed: boolean;
  lineWrapping: boolean;
  paneLayouts: PaneLayouts;
  setTheme: (theme: Theme) => void;
  selectRepository: (id: string | null) => void;
  setWorkspaceMode: (mode: WorkspaceMode) => void;
  setDiffMode: (mode: DiffMode) => void;
  setChangeListMode: (mode: ChangeListMode) => void;
  setRepositoryView: (view: RepositoryView) => void;
  setWorktreesVisible: (visible: boolean) => void;
  setAttentionFilter: (filter: AttentionFilter) => void;
  setRepositoryQuery: (query: string) => void;
  selectPath: (path: string | null, baseline?: "staged" | "unstaged") => void;
  setFileTreeExpandedPaths: (repositoryId: string, paths: string[]) => void;
  setOperationDrawerOpen: (open: boolean) => void;
  setRailCollapsed: (collapsed: boolean) => void;
  setLineWrapping: (enabled: boolean) => void;
  setPaneLayout: (key: PaneLayoutKey, layout: number[]) => void;
  applySyncedPreferences: (preferences: SyncedUIPreferences) => void;
}

function sanitizePaneLayouts(value: unknown, fallback: PaneLayouts): PaneLayouts {
  const candidate = value && typeof value === "object" ? (value as Record<string, unknown>) : {};
  return {
    changes: isValidPaneLayout("changes", candidate.changes)
      ? [...candidate.changes]
      : [...fallback.changes],
    history: isValidPaneLayout("history", candidate.history)
      ? [...candidate.history]
      : [...fallback.history],
    files: isValidPaneLayout("files", candidate.files) ? [...candidate.files] : [...fallback.files],
  };
}

export function syncedPreferencesFromState(state: UIState): SyncedUIPreferences {
  return {
    version: uiPreferencesVersion,
    theme: state.theme,
    workspaceMode: state.workspaceMode,
    diffMode: state.diffMode,
    changeListMode: state.changeListMode,
    repositoryView: state.repositoryView,
    attentionFilter: state.attentionFilter,
    operationDrawerOpen: state.operationDrawerOpen,
    railCollapsed: state.railCollapsed,
    lineWrapping: state.lineWrapping,
    paneLayouts: {
      changes: [...state.paneLayouts.changes],
      history: [...state.paneLayouts.history],
      files: [...state.paneLayouts.files],
    },
  };
}

export const useUIStore = create<UIState>()(
  persist(
    (set) => ({
      ...defaultSyncedUIPreferences,
      selectedRepositoryId: null,
      repositoryQuery: "",
      worktreesVisible: true,
      selectedPath: null,
      selectedBaseline: "unstaged",
      fileTreeExpandedPaths: {},
      setTheme: (theme) => set({ theme }),
      selectRepository: (selectedRepositoryId) =>
        set({ selectedRepositoryId, selectedPath: null, workspaceMode: "changes" }),
      setWorkspaceMode: (workspaceMode) => set({ workspaceMode }),
      setDiffMode: (diffMode) => set({ diffMode }),
      setChangeListMode: (changeListMode) => set({ changeListMode }),
      setRepositoryView: (repositoryView) => set({ repositoryView }),
      setWorktreesVisible: (worktreesVisible) => set({ worktreesVisible }),
      setAttentionFilter: (attentionFilter) => set({ attentionFilter }),
      setRepositoryQuery: (repositoryQuery) => set({ repositoryQuery }),
      selectPath: (selectedPath, selectedBaseline) =>
        set((state) => ({
          selectedPath,
          selectedBaseline: selectedBaseline ?? state.selectedBaseline,
        })),
      setFileTreeExpandedPaths: (repositoryId, paths) =>
        set((state) => ({
          fileTreeExpandedPaths: {
            ...state.fileTreeExpandedPaths,
            [repositoryId]: [...paths],
          },
        })),
      setOperationDrawerOpen: (operationDrawerOpen) => set({ operationDrawerOpen }),
      setRailCollapsed: (railCollapsed) => set({ railCollapsed }),
      setLineWrapping: (lineWrapping) => set({ lineWrapping }),
      setPaneLayout: (key, layout) =>
        set((state) =>
          isValidPaneLayout(key, layout)
            ? { paneLayouts: { ...state.paneLayouts, [key]: [...layout] } }
            : state,
        ),
      applySyncedPreferences: (preferences) => set(preferences),
    }),
    {
      name: "gitviewer-ui-v1",
      version: uiPreferencesVersion,
      migrate: (persistedState, version) =>
        version < uiPreferencesVersion
          ? { ...(persistedState as UIState), lineWrapping: true }
          : (persistedState as UIState),
      // Persisted pane layouts bypass setPaneLayout's validation, so re-validate
      // them here (via the shared isValidPaneLayout) as normalizeUIPreferences
      // does for server-synced values; a tampered/drifted layout falls back.
      merge: (persistedState, currentState) => {
        const persisted = persistedState as Partial<UIState> | undefined;
        return {
          ...currentState,
          ...persisted,
          paneLayouts: sanitizePaneLayouts(persisted?.paneLayouts, currentState.paneLayouts),
        };
      },
      partialize: (state) => ({
        theme: state.theme,
        selectedRepositoryId: state.selectedRepositoryId,
        workspaceMode: state.workspaceMode,
        diffMode: state.diffMode,
        changeListMode: state.changeListMode,
        repositoryView: state.repositoryView,
        worktreesVisible: state.worktreesVisible,
        attentionFilter: state.attentionFilter,
        operationDrawerOpen: state.operationDrawerOpen,
        railCollapsed: state.railCollapsed,
        lineWrapping: state.lineWrapping,
        paneLayouts: state.paneLayouts,
      }),
    },
  ),
);
