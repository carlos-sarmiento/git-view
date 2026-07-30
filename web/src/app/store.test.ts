import { beforeEach, describe, expect, it } from "vitest";
import { defaultSyncedUIPreferences, uiPreferencesVersion } from "./preferences";
import { syncedPreferencesFromState, useUIStore } from "./store";

beforeEach(() => {
  window.localStorage.clear();
  useUIStore.setState({
    ...defaultSyncedUIPreferences,
    paneLayouts: {
      changes: [...defaultSyncedUIPreferences.paneLayouts.changes],
      history: [...defaultSyncedUIPreferences.paneLayouts.history],
      files: [...defaultSyncedUIPreferences.paneLayouts.files],
    },
    worktreesVisible: true,
    fileTreeExpandedPaths: {},
  });
});

describe("UI preference store", () => {
  it("retains synced preferences in the local startup fallback", () => {
    useUIStore.getState().setLineWrapping(false);
    useUIStore.getState().setPaneLayout("files", [32, 68]);

    const persisted = JSON.parse(window.localStorage.getItem("gitviewer-ui-v1") ?? "{}") as {
      state?: Record<string, unknown>;
    };
    expect(persisted.state).toMatchObject({
      lineWrapping: false,
      paneLayouts: { files: [32, 68] },
    });
  });

  it("rejects impossible pane layouts and selects only meaningful synced fields", () => {
    useUIStore.getState().setPaneLayout("history", [90, 10]);
    expect(useUIStore.getState().paneLayouts.history).toEqual([72, 28]);

    useUIStore.setState({ repositoryQuery: "temporary", selectedPath: "README.md" });
    expect(syncedPreferencesFromState(useUIStore.getState())).not.toHaveProperty("repositoryQuery");
    expect(syncedPreferencesFromState(useUIStore.getState())).not.toHaveProperty("selectedPath");
  });

  it("keeps file explorer expansion in memory without persisting it", () => {
    useUIStore.getState().setFileTreeExpandedPaths("repo-1", ["web", "web/src"]);

    expect(useUIStore.getState().fileTreeExpandedPaths["repo-1"]).toEqual(["web", "web/src"]);
    const persisted = JSON.parse(window.localStorage.getItem("gitviewer-ui-v1") ?? "{}") as {
      state?: Record<string, unknown>;
    };
    expect(persisted.state).not.toHaveProperty("fileTreeExpandedPaths");
    expect(syncedPreferencesFromState(useUIStore.getState())).not.toHaveProperty(
      "fileTreeExpandedPaths",
    );
  });

  it("persists worktree visibility as a local-only repository filter", () => {
    useUIStore.getState().setWorktreesVisible(false);

    const persisted = JSON.parse(window.localStorage.getItem("gitviewer-ui-v1") ?? "{}") as {
      state?: Record<string, unknown>;
    };
    expect(persisted.state?.worktreesVisible).toBe(false);
    expect(syncedPreferencesFromState(useUIStore.getState())).not.toHaveProperty(
      "worktreesVisible",
    );
  });

  it("keeps the visible default when an existing persisted payload lacks the field", async () => {
    window.localStorage.setItem(
      "gitviewer-ui-v1",
      JSON.stringify({ state: { theme: "light" }, version: uiPreferencesVersion }),
    );

    await useUIStore.persist.rehydrate();

    expect(useUIStore.getState().theme).toBe("light");
    expect(useUIStore.getState().worktreesVisible).toBe(true);
  });
});
