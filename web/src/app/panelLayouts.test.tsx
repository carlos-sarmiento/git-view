import { act, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useLayoutEffect } from "react";
import type { ImperativePanelGroupHandle } from "react-resizable-panels";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { defaultSyncedUIPreferences } from "./preferences";
import { useSyncedPanelLayout } from "./panelLayouts";
import { useUIStore } from "./store";

function Harness({ handle }: { handle: ImperativePanelGroupHandle }) {
  const panel = useSyncedPanelLayout("history");
  useLayoutEffect(() => {
    panel.groupRef.current = handle;
  }, [handle, panel.groupRef]);
  return (
    <button type="button" onClick={() => panel.onLayout([65, 35])}>
      Simulate resize
    </button>
  );
}

beforeEach(() => {
  useUIStore.setState({
    paneLayouts: {
      changes: [...defaultSyncedUIPreferences.paneLayouts.changes],
      history: [...defaultSyncedUIPreferences.paneLayouts.history],
      files: [...defaultSyncedUIPreferences.paneLayouts.files],
    },
  });
});

describe("synced panel layouts", () => {
  it("applies hydrated layouts imperatively and records later resizes", async () => {
    const setLayout = vi.fn();
    const handle: ImperativePanelGroupHandle = {
      getId: () => "history",
      getLayout: () => [72, 28],
      setLayout,
    };
    const user = userEvent.setup();
    render(<Harness handle={handle} />);

    act(() => useUIStore.getState().setPaneLayout("history", [60, 40]));
    expect(setLayout).toHaveBeenCalledWith([60, 40]);

    await user.click(screen.getByRole("button", { name: "Simulate resize" }));
    expect(useUIStore.getState().paneLayouts.history).toEqual([65, 35]);
  });
});
