import { act, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { ApiError, api } from "../../api/client";
import type { FileContent } from "../../api/types";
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

  it("shows a retryable error state instead of an empty tree when loading fails", async () => {
    const user = userEvent.setup();
    const tree = vi
      .spyOn(api, "tree")
      .mockRejectedValueOnce(new ApiError("repository path unavailable", 503))
      .mockResolvedValueOnce([{ name: "README.md", path: "README.md", type: "file" }]);
    vi.spyOn(api, "status").mockResolvedValue({
      repositoryId: "repo-1",
      files: [],
      refreshedAt: "2026-07-26T00:00:00Z",
    });
    renderWithClient(<FilesWorkspace repositoryId="repo-1" />);

    const failure = await screen.findByRole("alert");
    expect(failure).toHaveTextContent("Server error (HTTP 503)");
    expect(failure).toHaveTextContent("The file tree could not be loaded.");
    expect(failure).toHaveTextContent("repository path unavailable");
    expect(screen.queryByText("This repository does not contain any files.")).toBeNull();

    await user.click(screen.getByRole("button", { name: "Retry loading repository files" }));
    expect(await screen.findByText("README.md")).toBeInTheDocument();
    expect(tree).toHaveBeenCalledTimes(2);
    expect(screen.queryByRole("alert")).toBeNull();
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

  it("clears the previous file and shows an accessible spinner while the next file loads", async () => {
    let resolveNextFile: ((file: FileContent) => void) | undefined;
    useUIStore.setState({ selectedPath: "src/first.ts" });
    vi.spyOn(api, "tree").mockResolvedValue([
      { name: "first.ts", path: "src/first.ts", type: "file" },
      { name: "second.md", path: "docs/second.md", type: "file" },
    ]);
    vi.spyOn(api, "status").mockResolvedValue({
      repositoryId: "repo-1",
      files: [],
      refreshedAt: "2026-07-26T00:00:00Z",
    });
    vi.spyOn(api, "file").mockImplementation((_id, path) => {
      if (path === "src/first.ts") {
        return Promise.resolve({
          path,
          language: "typescript",
          size: 12,
          truncated: false,
          content: "first file",
        });
      }
      return new Promise<FileContent>((resolve) => {
        resolveNextFile = resolve;
      });
    });
    renderWithClient(<FilesWorkspace repositoryId="repo-1" />);

    expect(await screen.findByText("typescript · 12 B")).toBeInTheDocument();

    act(() => useUIStore.getState().selectPath("docs/second.md"));

    const loading = screen.getByRole("status", { name: "Loading file content" });
    expect(loading).toHaveTextContent("docs/second.md");
    expect(screen.queryByText("typescript · 12 B")).not.toBeInTheDocument();

    await act(async () => {
      resolveNextFile?.({
        path: "docs/second.md",
        language: "markdown",
        size: 24,
        truncated: false,
        content: "second file",
      });
    });

    expect(await screen.findByText("markdown · 24 B")).toBeInTheDocument();
    expect(screen.queryByRole("status", { name: "Loading file content" })).not.toBeInTheDocument();
  });
});
