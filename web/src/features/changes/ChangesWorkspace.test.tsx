import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { api } from "../../api/client";
import { getMockRepository, mockDiff, mockStatus } from "../../api/mock";
import { defaultSyncedUIPreferences } from "../../app/preferences";
import { useUIStore } from "../../app/store";
import { renderWithClient } from "../../test/render";
import { ChangesWorkspace } from "./ChangesWorkspace";

beforeEach(() => {
  vi.restoreAllMocks();
  useUIStore.setState({
    selectedPath: "web/src/app/App.tsx",
    selectedBaseline: "staged",
    lineWrapping: true,
    paneLayouts: {
      ...defaultSyncedUIPreferences.paneLayouts,
      changes: [25, 75],
    },
  });
  vi.spyOn(api, "repository").mockResolvedValue(getMockRepository("gitviewer"));
  vi.spyOn(api, "status").mockResolvedValue({ ...mockStatus, repositoryId: "gitviewer" });
  vi.spyOn(api, "diff").mockResolvedValue({ ...mockDiff, path: "web/src/app/App.tsx" });
});

describe("ChangesWorkspace commit panel", () => {
  it("blocks the pending changes pane while repository status loads", () => {
    vi.mocked(api.status).mockImplementationOnce(() => new Promise(() => {}));
    renderWithClient(<ChangesWorkspace repositoryId="gitviewer" />);

    const changeList = screen.getByLabelText("Changed files");
    expect(changeList).toHaveAttribute("aria-busy", "true");
    const loading = within(changeList).getByRole("status", {
      name: "Loading pending changes",
    });
    expect(loading).toHaveTextContent("Loading");
    expect(loading.querySelector(".button-spinner")).toBeInTheDocument();
    expect(within(changeList).queryByText("Working tree clean")).not.toBeInTheDocument();
  });

  it("shows a retryable status error instead of a clean working tree", async () => {
    vi.mocked(api.status)
      .mockRejectedValueOnce(new Error("status unavailable"))
      .mockResolvedValueOnce({ ...mockStatus, repositoryId: "gitviewer", files: [] });
    renderWithClient(<ChangesWorkspace repositoryId="gitviewer" />);

    expect(await screen.findByText("Pending changes could not be loaded")).toBeInTheDocument();
    expect(screen.getByText("status unavailable")).toBeInTheDocument();
    expect(screen.queryByText("Working tree clean")).not.toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "Retry loading pending changes" }));

    await waitFor(() => expect(api.status).toHaveBeenCalledTimes(2));
    expect(await screen.findByText("Working tree clean")).toBeInTheDocument();
    expect(screen.queryByText("Pending changes could not be loaded")).not.toBeInTheDocument();
  });

  it("shows the clean-tree message after a successful empty status response", async () => {
    vi.mocked(api.status).mockResolvedValue({
      ...mockStatus,
      repositoryId: "gitviewer",
      files: [],
    });
    renderWithClient(<ChangesWorkspace repositoryId="gitviewer" />);

    expect(await screen.findByText("Working tree clean")).toBeInTheDocument();
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    expect(screen.getByLabelText("Collapsed commit composer")).toBeInTheDocument();
  });

  it("opens on staging and closes when the index clears", async () => {
    vi.mocked(api.status).mockResolvedValue({ ...mockStatus, files: [] });
    const { client } = renderWithClient(<ChangesWorkspace repositoryId="gitviewer" />);
    await screen.findByText("Working tree clean");
    expect(screen.getByLabelText("Collapsed commit composer")).toBeInTheDocument();
    vi.mocked(api.status).mockResolvedValue(mockStatus);
    await client.invalidateQueries({ queryKey: ["status", "gitviewer"] });
    expect(await screen.findByLabelText("Commit composer")).toBeInTheDocument();
    vi.mocked(api.status).mockResolvedValue({ ...mockStatus, files: [] });
    await client.invalidateQueries({ queryKey: ["status", "gitviewer"] });
    expect(await screen.findByLabelText("Collapsed commit composer")).toBeInTheDocument();
  });

  it("auto-expands for staged files above the two unchanged workspace panes", async () => {
    const { container } = renderWithClient(<ChangesWorkspace repositoryId="gitviewer" />);

    const listPane = container.querySelector<HTMLElement>(".changes-list-pane");
    const diffPane = container.querySelector<HTMLElement>(".changes-diff-pane");
    expect(listPane).not.toBeNull();
    expect(diffPane).not.toBeNull();
    expect(container.querySelector(".changes-commit-pane")).toBeNull();
    expect(container.querySelectorAll(".resize-handle")).toHaveLength(1);

    const lineWrappingButton = await screen.findByRole("button", {
      name: "Disable line wrapping",
    });
    expect(await screen.findByLabelText("Commit composer")).toBeInTheDocument();
    expect(container.querySelector(".changes-list-pane")).toBe(listPane);
    expect(container.querySelector(".changes-diff-pane")).toBe(diffPane);
    expect(container.querySelector(".changes-workspace")?.firstElementChild).toBe(
      screen.getByLabelText("Commit composer"),
    );
    expect(screen.getByRole("button", { name: "Disable line wrapping" })).toBe(lineWrappingButton);

    fireEvent.click(screen.getByRole("button", { name: "Collapse create commit panel" }));
    fireEvent.click(
      screen.getByRole("button", {
        name: "Expand create commit panel, 4 staged files",
      }),
    );
    expect(screen.getByLabelText("Commit composer")).toBeInTheDocument();
    expect(container.querySelector(".changes-diff-pane")).toBe(diffPane);
    expect(screen.getByRole("button", { name: "Disable line wrapping" })).toBe(lineWrappingButton);

    fireEvent.click(screen.getByRole("button", { name: "Collapse create commit panel" }));
    expect(screen.getByLabelText("Collapsed commit composer")).toBeInTheDocument();
  }, 20_000);
});
