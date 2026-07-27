import { act, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { AttentionFilter } from "../../api/types";
import { RepositoryRailFilters, RepositoryUpdateAge } from "./RepositoryRail";

afterEach(() => vi.useRealTimers());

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
