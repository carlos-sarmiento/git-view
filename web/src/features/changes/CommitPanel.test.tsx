import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { renderWithClient } from "../../test/render";
import { CommitPanel } from "./CommitPanel";

describe("CommitPanel", () => {
  it("does not imply staging and clears the message after an explicit staged commit", async () => {
    const user = userEvent.setup();
    renderWithClient(<CommitPanel repositoryId="gitviewer" stagedCount={2} />);
    const commit = screen.getByRole("button", { name: "Commit" });
    expect(commit).toBeDisabled();
    const summary = screen.getByPlaceholderText("Describe the change in imperative mood");
    await user.type(summary, "Build repository control surface");
    expect(commit).toBeEnabled();
    await user.click(commit);
    await waitFor(() => expect(summary).toHaveValue(""));
  });

  it("makes all-tracked mode explicit when nothing is staged", async () => {
    const user = userEvent.setup();
    renderWithClient(<CommitPanel repositoryId="gitviewer" stagedCount={0} />);
    expect(
      screen.getByText("Stage at least one file, or explicitly choose All tracked."),
    ).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "All tracked" }));
    await user.type(
      screen.getByPlaceholderText("Describe the change in imperative mood"),
      "Update tracked files",
    );
    expect(screen.getByRole("button", { name: "Commit" })).toBeEnabled();
  });

  it("provides a labelled control to collapse the commit composer", async () => {
    const onCollapse = vi.fn();
    const user = userEvent.setup();
    renderWithClient(
      <CommitPanel repositoryId="gitviewer" stagedCount={3} onCollapse={onCollapse} />,
    );

    await user.click(screen.getByRole("button", { name: "Collapse create commit panel" }));
    expect(onCollapse).toHaveBeenCalledOnce();
  });
});
