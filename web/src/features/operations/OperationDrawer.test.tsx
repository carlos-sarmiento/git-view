import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";
import { useUIStore } from "../../app/store";
import { renderWithClient } from "../../test/render";
import { OperationDrawer } from "./OperationDrawer";
import { operationFollowUpCopy } from "./operationCopy";

describe("OperationDrawer", () => {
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
