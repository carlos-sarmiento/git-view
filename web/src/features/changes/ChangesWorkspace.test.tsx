import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { api } from "../../api/client";
import { getMockRepository, mockDiff, mockStatus } from "../../api/mock";
import { defaultSyncedUIPreferences } from "../../app/preferences";
import { useUIStore } from "../../app/store";
import { renderWithClient } from "../../test/render";
import { ChangesWorkspace } from "./ChangesWorkspace";

beforeEach(() => {
  vi.restoreAllMocks();
  sessionStorage.clear();
  useUIStore.setState({
    selectedPath: "web/src/app/App.tsx",
    selectedBaseline: "staged",
    lineWrapping: true,
    paneLayouts: {
      ...defaultSyncedUIPreferences.paneLayouts,
      changes: [25, 49, 26],
    },
  });
  vi.spyOn(api, "repository").mockResolvedValue(getMockRepository("gitviewer"));
  vi.spyOn(api, "status").mockResolvedValue({ ...mockStatus, repositoryId: "gitviewer" });
  vi.spyOn(api, "diff").mockResolvedValue({ ...mockDiff, path: "web/src/app/App.tsx" });
});

describe("ChangesWorkspace commit panel", () => {
  it("shrinks the commit pane to a right rail and gives its space to the diff", async () => {
    const user = userEvent.setup();
    const { container } = renderWithClient(<ChangesWorkspace repositoryId="gitviewer" />);

    const listPane = container.querySelector<HTMLElement>(".changes-list-pane");
    const diffPane = container.querySelector<HTMLElement>(".changes-diff-pane");
    const commitPane = container.querySelector<HTMLElement>(".changes-commit-pane");
    expect(listPane).not.toBeNull();
    expect(diffPane).not.toBeNull();
    expect(commitPane).not.toBeNull();
    expect(container.querySelectorAll(".resize-handle")).toHaveLength(2);

    const lineWrappingButton = await screen.findByRole("button", {
      name: "Disable line wrapping",
    });
    const listLayout = listPane?.getAttribute("style");
    const diffLayout = diffPane?.getAttribute("style");
    const commitLayout = commitPane?.getAttribute("style");

    await user.click(screen.getByRole("button", { name: "Collapse create commit panel" }));

    expect(container.querySelector(".changes-list-pane")).toBe(listPane);
    expect(container.querySelector(".changes-diff-pane")).toBe(diffPane);
    expect(container.querySelector(".changes-commit-pane")).toBe(commitPane);
    expect(container.querySelectorAll(".resize-handle")).toHaveLength(2);
    expect(listPane).toHaveAttribute("style", listLayout ?? "");
    expect(commitPane).toHaveAttribute("style", commitLayout ?? "");
    expect(diffPane).toHaveClass("is-commit-panel-collapsed");
    expect(commitPane).toHaveClass("is-commit-panel-collapsed");
    expect(container.querySelectorAll(".resize-handle")[1]).toHaveClass(
      "is-commit-panel-collapsed",
    );
    expect(screen.getByRole("button", { name: "Disable line wrapping" })).toBe(lineWrappingButton);

    await user.click(
      screen.getByRole("button", {
        name: "Expand create commit panel, 4 staged files",
      }),
    );
    expect(screen.getByLabelText("Commit composer")).toBeInTheDocument();
    expect(container.querySelector(".changes-diff-pane")).toBe(diffPane);
    expect(diffPane).toHaveAttribute("style", diffLayout ?? "");
    expect(diffPane).not.toHaveClass("is-commit-panel-collapsed");
    expect(commitPane).not.toHaveClass("is-commit-panel-collapsed");
    expect(screen.getByRole("button", { name: "Disable line wrapping" })).toBe(lineWrappingButton);
  });
});
