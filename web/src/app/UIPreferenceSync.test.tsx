import { act, render, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { api } from "../api/client";
import type { UIPreferenceRecord } from "../api/types";
import { defaultSyncedUIPreferences } from "./preferences";
import { useUIStore } from "./store";
import { UIPreferenceSync } from "./UIPreferenceSync";

function resetUIState() {
  useUIStore.setState({
    ...defaultSyncedUIPreferences,
    paneLayouts: {
      changes: [...defaultSyncedUIPreferences.paneLayouts.changes],
      history: [...defaultSyncedUIPreferences.paneLayouts.history],
      files: [...defaultSyncedUIPreferences.paneLayouts.files],
    },
    selectedRepositoryId: null,
    repositoryQuery: "",
    worktreesVisible: true,
    selectedPath: null,
    selectedBaseline: "unstaged",
  });
}

function record(value: unknown): UIPreferenceRecord {
  return { key: "ui", value, updatedAt: "2026-07-25T12:00:00Z" };
}

beforeEach(() => {
  window.localStorage.clear();
  resetUIState();
});

afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
});

describe("UIPreferenceSync", () => {
  it("hydrates from the server after cleared local storage without writing it back", async () => {
    vi.spyOn(api, "uiPreferences").mockResolvedValue(
      record({
        theme: "light",
        workspaceMode: "files",
        diffMode: "inline",
        lineWrapping: true,
        paneLayouts: { files: [32, 68] },
      }),
    );
    const save = vi.spyOn(api, "saveUIPreferences").mockResolvedValue(record({}));

    render(<UIPreferenceSync />);

    await waitFor(() => expect(useUIStore.getState().theme).toBe("light"));
    expect(useUIStore.getState()).toMatchObject({
      workspaceMode: "files",
      diffMode: "inline",
      lineWrapping: true,
      paneLayouts: { files: [32, 68] },
    });
    expect(save).not.toHaveBeenCalled();
  });

  it("does not save before hydration resolves and lets the server value win", async () => {
    let resolvePreference!: (value: UIPreferenceRecord) => void;
    vi.spyOn(api, "uiPreferences").mockImplementation(
      () => new Promise((resolve) => (resolvePreference = resolve)),
    );
    const save = vi.spyOn(api, "saveUIPreferences").mockResolvedValue(record({}));
    vi.useFakeTimers();
    render(<UIPreferenceSync />);

    act(() => useUIStore.getState().setTheme("light"));
    await act(async () => vi.advanceTimersByTime(1_000));
    expect(save).not.toHaveBeenCalled();

    await act(async () => resolvePreference(record({ theme: "dark" })));
    expect(useUIStore.getState().theme).toBe("dark");
    expect(save).not.toHaveBeenCalled();
  });

  it("debounces preference writes after successful hydration", async () => {
    vi.useFakeTimers();
    vi.spyOn(api, "uiPreferences").mockResolvedValue(record(defaultSyncedUIPreferences));
    const save = vi.spyOn(api, "saveUIPreferences").mockResolvedValue(record({}));
    render(<UIPreferenceSync />);
    await act(async () => Promise.resolve());
    await act(async () => Promise.resolve());

    act(() => {
      useUIStore.getState().setTheme("light");
      useUIStore.getState().setLineWrapping(true);
      useUIStore.getState().setRepositoryView("cards");
    });
    await act(async () => vi.advanceTimersByTime(499));
    expect(save).not.toHaveBeenCalled();
    await act(async () => vi.advanceTimersByTime(1));

    expect(save).toHaveBeenCalledTimes(1);
    expect(save).toHaveBeenCalledWith(
      expect.objectContaining({ theme: "light", lineWrapping: true, repositoryView: "cards" }),
    );
  });
});
