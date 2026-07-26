import { beforeEach, describe, expect, it } from "vitest";
import { defaultSyncedUIPreferences } from "./preferences";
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
});
