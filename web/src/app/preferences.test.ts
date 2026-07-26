import { describe, expect, it } from "vitest";
import { defaultSyncedUIPreferences, normalizeUIPreferences } from "./preferences";

describe("UI preference validation", () => {
  it("accepts known enums, booleans, and bounded pane layouts", () => {
    const normalized = normalizeUIPreferences(
      {
        version: 2,
        theme: "light",
        workspaceMode: "history",
        diffMode: "inline",
        changeListMode: "flat",
        repositoryView: "cards",
        attentionFilter: "conflicted",
        operationDrawerOpen: false,
        railCollapsed: true,
        lineWrapping: true,
        paneLayouts: {
          changes: [30, 45, 25],
          history: [60, 40],
          files: [32, 68],
        },
      },
      defaultSyncedUIPreferences,
    );

    expect(normalized).toMatchObject({
      theme: "light",
      workspaceMode: "history",
      diffMode: "inline",
      changeListMode: "flat",
      repositoryView: "cards",
      attentionFilter: "conflicted",
      operationDrawerOpen: false,
      railCollapsed: true,
      lineWrapping: true,
      paneLayouts: {
        changes: [30, 45, 25],
        history: [60, 40],
        files: [32, 68],
      },
    });
  });

  it("falls back field-by-field for invalid values and impossible layouts", () => {
    const normalized = normalizeUIPreferences(
      {
        theme: "sepia",
        workspaceMode: "settings",
        attentionFilter: "everything",
        lineWrapping: "yes",
        paneLayouts: {
          changes: [5, 90, 5],
          history: [60, Number.NaN],
          files: [30, 30],
        },
      },
      defaultSyncedUIPreferences,
    );

    expect(normalized.theme).toBe("dark");
    expect(normalized.workspaceMode).toBe("changes");
    expect(normalized.attentionFilter).toBe("all");
    expect(normalized.lineWrapping).toBe(true);
    expect(normalized.paneLayouts).toEqual(defaultSyncedUIPreferences.paneLayouts);
  });

  it("migrates legacy no-wrap preferences to wrapped diffs", () => {
    const legacy = normalizeUIPreferences(
      { version: 1, lineWrapping: false },
      defaultSyncedUIPreferences,
    );
    const current = normalizeUIPreferences(
      { version: 2, lineWrapping: false },
      defaultSyncedUIPreferences,
    );

    expect(legacy.lineWrapping).toBe(true);
    expect(current.lineWrapping).toBe(false);
  });
});
