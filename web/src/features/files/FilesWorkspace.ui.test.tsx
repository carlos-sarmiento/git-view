import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { api } from "../../api/client";
import { useUIStore } from "../../app/store";
import { renderWithClient } from "../../test/render";
import { FilesWorkspace } from "./FilesWorkspace";

beforeEach(() => useUIStore.setState({ selectedPath: null, fileTreeExpandedPaths: {} }));
afterEach(() => vi.restoreAllMocks());

describe("FilesWorkspace states", () => {
  it("shows an explicit loading state while the repository tree is pending", () => {
    vi.spyOn(api, "tree").mockReturnValue(new Promise(() => undefined));
    vi.spyOn(api, "status").mockReturnValue(new Promise(() => undefined));
    renderWithClient(<FilesWorkspace repositoryId="repo-1" />);

    expect(screen.getByLabelText("Loading repository files")).toBeInTheDocument();
  });

  it("shows a bounded empty state when loading the tree fails", async () => {
    vi.spyOn(api, "tree").mockRejectedValue(new Error("tree unavailable"));
    vi.spyOn(api, "status").mockResolvedValue({
      repositoryId: "repo-1",
      files: [],
      refreshedAt: "2026-07-26T00:00:00Z",
    });
    renderWithClient(<FilesWorkspace repositoryId="repo-1" />);

    expect(
      await screen.findByText(
        "The file tree could not be loaded. See the error notification for details.",
      ),
    ).toBeInTheDocument();
    expect(screen.getByRole("alert")).toHaveTextContent("tree unavailable");
  });

  it("starts collapsed and remembers open folders across workspace remounts", async () => {
    const user = userEvent.setup();
    vi.spyOn(api, "tree").mockResolvedValue([
      {
        name: "web",
        path: "web",
        type: "directory",
        children: [
          {
            name: "src",
            path: "web/src",
            type: "directory",
            children: [{ name: "App.tsx", path: "web/src/App.tsx", type: "file" }],
          },
        ],
      },
    ]);
    vi.spyOn(api, "status").mockResolvedValue({
      repositoryId: "repo-1",
      files: [],
      refreshedAt: "2026-07-26T00:00:00Z",
    });

    const firstRender = renderWithClient(<FilesWorkspace repositoryId="repo-1" />);
    const web = await screen.findByRole("treeitem", { name: "web" });
    expect(screen.queryByRole("treeitem", { name: "src" })).not.toBeInTheDocument();
    await user.click(web);
    expect(await screen.findByRole("treeitem", { name: "src" })).toBeInTheDocument();

    firstRender.unmount();
    renderWithClient(<FilesWorkspace repositoryId="repo-1" />);

    expect(await screen.findByRole("treeitem", { name: "src" })).toBeInTheDocument();
  });
});
