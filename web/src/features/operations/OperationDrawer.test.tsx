import { act, fireEvent, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import * as queries from "../../api/queries";
import type { GitOperation } from "../../api/types";
import { useUIStore } from "../../app/store";
import { renderWithClient } from "../../test/render";
import { OperationDrawer } from "./OperationDrawer";
import { operationFollowUpCopy } from "./operationCopy";

afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
});

describe("OperationDrawer", () => {
  it("quietly counts only errors from the past hour and expires them while idle", () => {
    vi.useFakeTimers();
    const now = Date.now();
    const failed = (id: string, minutesAgo: number): GitOperation => ({
      id,
      repositoryId: "repo",
      repositoryName: "Repo",
      kind: "push",
      label: "Push",
      status: "failed",
      createdAt: new Date(now - 3 * 60 * 60 * 1000).toISOString(),
      completedAt: new Date(now - minutesAgo * 60 * 1000).toISOString(),
    });
    vi.spyOn(queries, "useOperations").mockReturnValue({
      data: [
        failed("recent", 5),
        failed("expiring", 59),
        failed("old", 61),
        { ...failed("success", 1), status: "succeeded" },
      ],
    } as ReturnType<typeof queries.useOperations>);
    useUIStore.setState({ operationDrawerOpen: false });
    renderWithClient(<OperationDrawer />);
    expect(screen.getByText("2 errors · past hour")).not.toHaveClass("pill");
    expect(screen.queryByText(/recent failure/)).not.toBeInTheDocument();
    act(() => vi.advanceTimersByTime(60_000));
    expect(screen.getByText("1 error · past hour")).toBeInTheDocument();
    act(() => vi.advanceTimersByTime(54 * 60_000));
    expect(screen.queryByText(/past hour/)).not.toBeInTheDocument();
  });

  it("resizes with the keyboard and preserves height when reopened", () => {
    useUIStore.setState({ operationDrawerOpen: true });
    renderWithClient(<OperationDrawer />);
    const handle = screen.getByRole("separator", { name: "Resize operations drawer" });
    fireEvent.keyDown(handle, { key: "ArrowUp" });
    expect(handle).toHaveAttribute("aria-valuenow", "277");
    const toggle = screen.getByRole("button", { name: /Operations/ });
    fireEvent.click(toggle);
    expect(screen.queryByRole("separator")).not.toBeInTheDocument();
    fireEvent.click(toggle);
    expect(screen.getByRole("separator")).toHaveAttribute("aria-valuenow", "277");
    fireEvent.keyDown(screen.getByRole("separator"), { key: "Home" });
    expect(screen.getByRole("separator")).toHaveAttribute("aria-valuenow", "120");
  });
  it("keeps actionable Git failure output visible", async () => {
    useUIStore.setState({ operationDrawerOpen: true });
    renderWithClient(<OperationDrawer />);
    expect(await screen.findByText(/Remote rejected the update/)).toBeInTheDocument();
    expect(screen.getByText(/non-fast-forward/)).toBeInTheDocument();
    expect(screen.getByText(/Repository state was refreshed/)).toBeInTheDocument();
    expect(screen.queryByText(/interrupted state/i)).not.toBeInTheDocument();
  });

  it("shows compact repository state transitions when snapshots are available", async () => {
    const user = userEvent.setup();
    useUIStore.setState({ operationDrawerOpen: true });
    renderWithClient(<OperationDrawer />);
    await user.click(await screen.findByText("Commit staged changes"));
    const transition = screen.getByLabelText("Repository state before and after operation");
    expect(transition).toHaveTextContent("3 changed");
    expect(transition).toHaveTextContent("1 changed");
    expect(transition).toHaveTextContent("96d133afc");
    expect(transition).toHaveTextContent("e684d281a");
  });

  it("reserves interrupted-state recovery copy for a captured interrupted state", () => {
    expect(
      operationFollowUpCopy({
        id: "ordinary-failure",
        repositoryId: "repo-1",
        repositoryName: "Repo",
        kind: "push",
        label: "Push",
        status: "failed",
        createdAt: "2026-07-25T00:00:00Z",
      }),
    ).toBeNull();

    expect(
      operationFollowUpCopy({
        id: "conflict",
        repositoryId: "repo-1",
        repositoryName: "Repo",
        kind: "pull",
        label: "Pull with rebase",
        status: "failed",
        createdAt: "2026-07-25T00:00:00Z",
        followUpRequired: true,
        stateAfter: {
          capturedAt: "2026-07-25T00:00:01Z",
          interrupted: {
            type: "rebase",
            inProgress: true,
            continueReady: false,
            abortAvailable: true,
          },
        },
      }),
    ).toMatch(/rebase is still in progress/i);
  });
});
