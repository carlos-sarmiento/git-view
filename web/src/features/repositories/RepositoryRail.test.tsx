import { act, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { NetworkError, api } from "../../api/client";
import { mockPublicConfig } from "../../api/mock";
import type { AttentionFilter } from "../../api/types";
import { useUIStore } from "../../app/store";
import { renderWithClient } from "../../test/render";
import { RepositoryRail, RepositoryRailFilters, RepositoryUpdateAge } from "./RepositoryRail";

afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
});

function FilterHarness({ initialValue = "all" }: { initialValue?: AttentionFilter }) {
  const [value, setValue] = useState<AttentionFilter>(initialValue);
  return <RepositoryRailFilters value={value} onChange={setValue} />;
}

describe("RepositoryRailFilters", () => {
  it("keeps the compact default filters visible and overflow filters out of the row", () => {
    render(<FilterHarness />);

    expect(screen.getByRole("button", { name: "All" })).toBeVisible();
    expect(screen.getByRole("button", { name: "Dirty" })).toBeVisible();
    expect(screen.getByRole("button", { name: "Staged" })).toBeVisible();
    expect(screen.getByRole("button", { name: "More repository filters" })).toBeVisible();
    expect(screen.queryByRole("button", { name: "Conflicted" })).not.toBeInTheDocument();
  });

  it("opens an accessible overflow menu containing every remaining filter", async () => {
    const user = userEvent.setup();
    render(<FilterHarness />);

    const trigger = screen.getByRole("button", { name: "More repository filters" });
    await user.click(trigger);

    const menu = screen.getByRole("menu", { name: "More repository filters" });
    expect(trigger).toHaveAttribute("aria-expanded", "true");
    expect(
      within(menu)
        .getAllByRole("menuitemradio")
        .map((item) => item.textContent),
    ).toEqual(["Attention", "Clean", "Conflicted", "Ahead", "Behind", "Detached", "Interrupted"]);
  });

  it("selects and promotes one active overflow filter at a time", async () => {
    const user = userEvent.setup();
    render(<FilterHarness />);

    await user.click(screen.getByRole("button", { name: "More repository filters" }));
    await user.click(screen.getByRole("menuitemradio", { name: "Conflicted" }));

    expect(screen.queryByRole("menu")).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Conflicted" })).toHaveAttribute(
      "aria-pressed",
      "true",
    );
    expect(screen.getByRole("button", { name: "All" })).toBeVisible();
    expect(screen.getByRole("button", { name: "Dirty" })).toBeVisible();
    expect(screen.getByRole("button", { name: "Staged" })).toBeVisible();

    await user.click(screen.getByRole("button", { name: "More repository filters" }));
    expect(screen.getByRole("menuitemradio", { name: "Conflicted" })).toHaveAttribute(
      "aria-checked",
      "true",
    );
    await user.click(screen.getByRole("menuitemradio", { name: "Ahead" }));

    expect(screen.queryByRole("button", { name: "Conflicted" })).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Ahead" })).toHaveAttribute("aria-pressed", "true");
  });

  it("supports arrow-key menu entry and Escape focus restoration", async () => {
    const user = userEvent.setup();
    render(<FilterHarness />);

    const trigger = screen.getByRole("button", { name: "More repository filters" });
    trigger.focus();
    await user.keyboard("{ArrowDown}");

    expect(screen.getByRole("menuitemradio", { name: "Attention" })).toHaveFocus();
    await user.keyboard("{ArrowDown}");
    expect(screen.getByRole("menuitemradio", { name: "Clean" })).toHaveFocus();
    await user.keyboard("{Escape}");

    expect(screen.queryByRole("menu")).not.toBeInTheDocument();
    expect(trigger).toHaveFocus();
  });
});

describe("RepositoryUpdateAge", () => {
  it("advances while repository data remains unchanged", () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date("2026-07-27T12:00:20Z"));
    const updatedAt = new Date("2026-07-27T12:00:00Z").getTime();
    render(<RepositoryUpdateAge updatedAt={updatedAt} />);

    expect(screen.getByText("20s ago")).toBeInTheDocument();
    act(() => vi.advanceTimersByTime(40_000));
    expect(screen.getByText("1m ago")).toBeInTheDocument();
  });
});

describe("RepositoryRail worktree organization", () => {
  it("blocks the full rail while repositories load", () => {
    useUIStore.setState({ railCollapsed: false });
    vi.spyOn(api, "publicConfig").mockResolvedValue(mockPublicConfig);
    vi.spyOn(api, "repositories").mockReturnValue(new Promise(() => {}));
    renderWithClient(<RepositoryRail />);

    const rail = screen.getByRole("complementary", { name: "Repository navigation" });
    expect(rail).toHaveAttribute("aria-busy", "true");
    const loading = within(rail).getByRole("status", { name: "Loading repositories" });
    expect(loading).toHaveTextContent("Loading");
    expect(loading.querySelector(".button-spinner")).toBeInTheDocument();
    expect(within(rail).queryByRole("button")).not.toBeInTheDocument();
  });

  it("keeps a linked worktree beneath its main repository and shares the visibility filter", async () => {
    const user = userEvent.setup();
    useUIStore.setState({
      repositoryQuery: "",
      attentionFilter: "all",
      railCollapsed: false,
      worktreesVisible: true,
    });
    renderWithClient(<RepositoryRail />);

    const worktree = await screen.findByRole("button", { name: /console-performance/i });
    const main = screen
      .getByText("orchard", { selector: ".rail-repository__name" })
      .closest("button")!;
    expect(worktree).toHaveClass("rail-repository--nested-worktree");
    expect(worktree.querySelector(".rail-repository__name svg")).toBeNull();
    expect(worktree.querySelector(".rail-repository__edge")).toHaveClass("is-dirty");
    expect(worktree.querySelector(".repository-kind")).toHaveTextContent("Worktree");
    expect(main.compareDocumentPosition(worktree) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();

    await user.click(screen.getByRole("button", { name: "Hide linked worktrees" }));
    expect(screen.queryByRole("button", { name: /console-performance/i })).not.toBeInTheDocument();
  });
});

describe("RepositoryRail request failures", () => {
  it("reports an unavailable index instead of zero indexed repositories", async () => {
    useUIStore.setState({ railCollapsed: false, repositoryQuery: "", attentionFilter: "all" });
    vi.spyOn(api, "publicConfig").mockResolvedValue(mockPublicConfig);
    vi.spyOn(api, "repositories").mockRejectedValue(new NetworkError());
    renderWithClient(<RepositoryRail />);

    const rail = screen.getByRole("complementary", { name: "Repository navigation" });
    expect(await within(rail).findByRole("alert")).toHaveTextContent(
      "GitViewer server unreachable",
    );
    expect(within(rail).getByText("Unavailable")).toBeInTheDocument();
    expect(within(rail).getByText("Not loaded")).toBeInTheDocument();
    expect(within(rail).queryByText(/indexed/)).not.toBeInTheDocument();
    expect(within(rail).queryByText("No repositories match this view.")).not.toBeInTheDocument();
    expect(
      within(rail).getByRole("button", { name: "Retry loading repositories" }),
    ).toBeInTheDocument();
  });
});
