import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it } from "vitest";
import { useUIStore } from "../../app/store";
import { renderWithClient } from "../../test/render";
import { Dashboard } from "./Dashboard";

describe("Dashboard triage controls", () => {
  beforeEach(() => {
    useUIStore.setState({ repositoryQuery: "", attentionFilter: "all", repositoryView: "list" });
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

    await user.type(search, "origin/feature/frontend-shell");
    expect(screen.getByText("GitViewer")).toBeInTheDocument();
    expect(screen.queryByText("Site")).not.toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Clear repository search" }));
    await user.click(screen.getByRole("button", { name: /^Conflicted/ }));
    expect(screen.getByText("orchard")).toBeInTheDocument();
    expect(screen.queryByText("GitViewer")).not.toBeInTheDocument();
  });
});
