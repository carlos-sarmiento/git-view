import { fireEvent, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it } from "vitest";
import { useUIStore } from "../../app/store";
import { renderWithClient } from "../../test/render";
import { Dashboard } from "./Dashboard";

describe("Dashboard triage controls", () => {
  beforeEach(() => {
    useUIStore.setState({
      repositoryQuery: "",
      attentionFilter: "all",
      repositoryView: "list",
      worktreesVisible: true,
    });
  });

  it("exposes every P0 status filter and remote-aware search", async () => {
    const user = userEvent.setup();
    renderWithClient(<Dashboard />);

    const search = await screen.findByRole("textbox", { name: "Search repositories" });
    for (const filter of [
      "All",
      "Attention",
      "Clean",
      "Dirty",
      "Staged",
      "Conflicted",
      "Ahead",
      "Behind",
      "Detached",
      "Interrupted",
    ]) {
      expect(screen.getByRole("button", { name: new RegExp(`^${filter}`) })).toBeInTheDocument();
    }

    fireEvent.change(search, { target: { value: "origin/feature/frontend-shell" } });
    expect(screen.getByText("GitViewer")).toBeInTheDocument();
    expect(screen.queryByText("Site")).not.toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Clear repository search" }));
    await user.click(screen.getByRole("button", { name: /^Conflicted/ }));
    expect(screen.getByText("orchard")).toBeInTheDocument();
    expect(screen.queryByText("GitViewer")).not.toBeInTheDocument();
  });

  it("nests linked worktrees beneath their main repository and can hide them", async () => {
    const user = userEvent.setup();
    renderWithClient(<Dashboard />);

    const worktree = await screen.findByRole("button", { name: /console-performance/i });
    const main = screen
      .getByText("orchard", { selector: ".repository-identity strong" })
      .closest("button")!;
    expect(worktree).toHaveClass("repository-row--nested-worktree");
    expect(worktree.querySelector(".repository-identity strong svg")).toBeNull();
    expect(worktree.querySelector(".repository-identity__mark")).toHaveClass("is-dirty");
    expect(worktree.querySelector(".repository-identity__mark")).toHaveTextContent("CO");
    expect(worktree.querySelector(".repository-identity__mark svg")).toBeNull();
    expect(worktree.querySelector(".repository-kind")).toHaveTextContent("Worktree");
    expect(main.compareDocumentPosition(worktree) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();

    await user.click(screen.getByRole("button", { name: "Hide linked worktrees" }));
    expect(screen.queryByRole("button", { name: /console-performance/i })).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Show linked worktrees" })).toBeInTheDocument();
  });
});
