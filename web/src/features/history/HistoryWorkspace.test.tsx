import { act, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import { ApiError, api } from "../../api/client";
import { mockDiff } from "../../api/mock";
import type { FileDiff } from "../../api/types";
import { renderWithClient } from "../../test/render";
import { HistoryWorkspace } from "./HistoryWorkspace";

describe("HistoryWorkspace", () => {
  afterEach(() => vi.restoreAllMocks());

  it("shows a retryable error instead of an empty history when commits fail to load", async () => {
    vi.spyOn(api, "commits").mockRejectedValue(new ApiError("Service Unavailable", 503));
    renderWithClient(<HistoryWorkspace repositoryId="gitviewer" />);

    const failure = await screen.findByRole("alert");
    expect(failure).toHaveTextContent("Server error (HTTP 503)");
    expect(failure).toHaveTextContent("Commit history could not be loaded.");
    expect(screen.getByText("Branch history unavailable")).toBeInTheDocument();
    expect(screen.queryByText(/Loaded branch history/)).not.toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Retry loading commit history" }),
    ).toBeInTheDocument();
  });

  it("loads commit details, changed paths, and a real file diff from API hooks", async () => {
    renderWithClient(<HistoryWorkspace repositoryId="gitviewer" />);

    expect(await screen.findByText("Changed files")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /web\/src\/app\/App\.tsx/ })).toBeInTheDocument();
    expect(await screen.findByLabelText("Commit diff for web/src/app/App.tsx")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "All commits loaded" })).toBeDisabled();
  });

  it("hides the previous commit diff while a newly selected path is loading", async () => {
    const user = userEvent.setup();
    let resolveNextDiff: ((diff: FileDiff) => void) | undefined;
    vi.spyOn(api, "commitDiff").mockImplementation((_id, _sha, path) => {
      if (path === "web/src/app/App.tsx") {
        return Promise.resolve({ ...mockDiff, path, baseline: "commit" });
      }
      return new Promise<FileDiff>((resolve) => {
        resolveNextDiff = resolve;
      });
    });
    renderWithClient(<HistoryWorkspace repositoryId="gitviewer" />);

    expect(await screen.findByLabelText("Commit diff for web/src/app/App.tsx")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: /docs\/design-reference\.md/ }));

    const loading = screen.getByRole("status", { name: "Loading commit diff" });
    expect(loading).toHaveTextContent("docs/design-reference.md");
    expect(screen.queryByLabelText("Commit diff for web/src/app/App.tsx")).not.toBeInTheDocument();

    await act(async () => {
      resolveNextDiff?.({
        ...mockDiff,
        path: "docs/design-reference.md",
        baseline: "commit",
      });
    });

    expect(
      await screen.findByLabelText("Commit diff for docs/design-reference.md"),
    ).toBeInTheDocument();
    expect(screen.queryByRole("status", { name: "Loading commit diff" })).not.toBeInTheDocument();
  });
});
