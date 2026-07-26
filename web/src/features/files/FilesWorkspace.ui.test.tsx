import { screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { api } from "../../api/client";
import { useUIStore } from "../../app/store";
import { renderWithClient } from "../../test/render";
import { FilesWorkspace } from "./FilesWorkspace";

afterEach(() => vi.restoreAllMocks());

describe("FilesWorkspace states", () => {
  it("shows an explicit loading state while the repository tree is pending", () => {
    vi.spyOn(api, "tree").mockReturnValue(new Promise(() => undefined));
    vi.spyOn(api, "status").mockReturnValue(new Promise(() => undefined));
    useUIStore.setState({ selectedPath: null });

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
    useUIStore.setState({ selectedPath: null });

    renderWithClient(<FilesWorkspace repositoryId="repo-1" />);

    expect(
      await screen.findByText(
        "The file tree could not be loaded. See the error notification for details.",
      ),
    ).toBeInTheDocument();
    expect(screen.getByRole("alert")).toHaveTextContent("tree unavailable");
  });
});
