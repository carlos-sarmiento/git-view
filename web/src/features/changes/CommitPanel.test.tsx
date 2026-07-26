import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState } from "react";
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

  it("reopens from a labelled staged-count rail without losing the draft", async () => {
    function CollapsibleCommitPanel() {
      const [collapsed, setCollapsed] = useState(false);
      return (
        <CommitPanel
          repositoryId="gitviewer"
          stagedCount={3}
          collapsed={collapsed}
          onCollapse={() => setCollapsed(true)}
          onExpand={() => setCollapsed(false)}
        />
      );
    }

    const user = userEvent.setup();
    renderWithClient(<CollapsibleCommitPanel />);
    const summary = screen.getByPlaceholderText("Describe the change in imperative mood");
    await user.type(summary, "Keep this draft in place");

    await user.click(screen.getByRole("button", { name: "Collapse create commit panel" }));
    expect(screen.getByLabelText("Collapsed commit composer")).toBeInTheDocument();
    const expand = screen.getByRole("button", {
      name: "Expand create commit panel, 3 staged files",
    });
    expect(expand).toHaveAttribute("aria-expanded", "false");

    await user.tab();
    expect(expand).toHaveFocus();
    await user.keyboard("{Enter}");
    expect(screen.getByPlaceholderText("Describe the change in imperative mood")).toHaveValue(
      "Keep this draft in place",
    );
  });
});
