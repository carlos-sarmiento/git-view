import { fireEvent, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { ApiError, NetworkError, api } from "../../api/client";
import { mockPublicConfig, mockRepositories } from "../../api/mock";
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

describe("Dashboard request failures", () => {
  beforeEach(() => {
    useUIStore.setState({
      repositoryQuery: "",
      attentionFilter: "all",
      repositoryView: "list",
      worktreesVisible: true,
    });
    vi.spyOn(api, "publicConfig").mockResolvedValue(mockPublicConfig);
    vi.spyOn(api, "scans").mockResolvedValue([]);
  });

  afterEach(() => vi.restoreAllMocks());

  it("shows an unreachable-server error instead of an empty index and recovers on retry", async () => {
    const user = userEvent.setup();
    const repositories = vi
      .spyOn(api, "repositories")
      .mockRejectedValueOnce(new NetworkError())
      .mockResolvedValueOnce(mockRepositories);
    renderWithClient(<Dashboard />);

    const failure = await screen.findByRole("alert");
    expect(failure).toHaveTextContent("GitViewer server unreachable");
    expect(failure).toHaveTextContent("Repositories could not be loaded.");
    expect(screen.getByText("Repository index unavailable")).toBeInTheDocument();
    expect(screen.queryByText(/repositories indexed/)).not.toBeInTheDocument();
    expect(screen.queryByText("No repositories in this view")).not.toBeInTheDocument();
    expect(screen.queryByRole("region", { name: "Repository summary" })).not.toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Retry loading repositories" }));

    expect(await screen.findByText("GitViewer")).toBeInTheDocument();
    expect(repositories).toHaveBeenCalledTimes(2);
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    expect(screen.getByText(`${mockRepositories.length} repositories indexed`)).toBeInTheDocument();
  });

  it("names the HTTP status when the server answers with an error", async () => {
    vi.spyOn(api, "repositories").mockRejectedValue(new ApiError("untrusted host", 400));
    renderWithClient(<Dashboard />);

    const failure = await screen.findByRole("alert");
    expect(failure).toHaveTextContent("Request rejected (HTTP 400)");
    expect(failure).toHaveTextContent("untrusted host");
  });

  it("keeps loaded repositories visible and flags a failed refresh as stale", async () => {
    const user = userEvent.setup();
    vi.spyOn(api, "repositories")
      .mockResolvedValueOnce(mockRepositories)
      .mockRejectedValueOnce(new ApiError("Bad Gateway", 502));
    renderWithClient(<Dashboard />);

    expect(await screen.findByText("GitViewer")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Refresh repository status" }));

    const stale = (await screen.findByText("Repository status could not be refreshed")).closest(
      ".request-error-banner",
    );
    expect(stale).toHaveAttribute("role", "status");
    expect(stale).toHaveTextContent("Server error (HTTP 502)");
    expect(screen.getByText("GitViewer")).toBeInTheDocument();
    expect(
      within(screen.getByRole("region", { name: "Repository summary" })).getByText(
        String(mockRepositories.length),
      ),
    ).toBeInTheDocument();
  });
});
