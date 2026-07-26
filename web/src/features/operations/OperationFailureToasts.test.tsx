import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { queryKeys } from "../../api/queries";
import type { GitOperation } from "../../api/types";
import { useUIStore } from "../../app/store";
import { ToastProvider } from "../../design-system/toasts";
import { OperationFailureToasts } from "./OperationFailureToasts";

const runningOperation: GitOperation = {
  id: "operation-1",
  repositoryId: "repo-1",
  repositoryName: "GitViewer",
  kind: "pull",
  label: "Pull with rebase",
  status: "running",
  createdAt: "2026-07-26T20:00:00Z",
};

function renderNotifier(initialOperations: GitOperation[]) {
  const client = new QueryClient({
    defaultOptions: {
      queries: { retry: false, staleTime: Number.POSITIVE_INFINITY },
      mutations: { retry: false },
    },
  });
  client.setQueryData(queryKeys.operations, initialOperations);
  render(
    <QueryClientProvider client={client}>
      <ToastProvider>
        <OperationFailureToasts />
      </ToastProvider>
    </QueryClientProvider>,
  );
  return client;
}

describe("OperationFailureToasts", () => {
  it("does not announce historical failures present on initial load", () => {
    renderNotifier([{ ...runningOperation, status: "failed", summary: "Already failed" }]);
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });

  it("announces a polled transition to failure once with full diagnostic content", async () => {
    const user = userEvent.setup();
    const writeText = vi.spyOn(navigator.clipboard, "writeText");
    const client = renderNotifier([runningOperation]);
    const failedOperation: GitOperation = {
      ...runningOperation,
      status: "failed",
      completedAt: "2026-07-26T20:00:04Z",
      summary: "Could not fast-forward",
      stderr: "fatal: Not possible to fast-forward, aborting.",
    };

    act(() => client.setQueryData(queryKeys.operations, [failedOperation]));
    expect(await screen.findByRole("alert")).toHaveTextContent("Pull with rebase failed");
    expect(screen.getByRole("alert")).toHaveTextContent("GitViewer: Could not fast-forward");

    act(() => client.setQueryData(queryKeys.operations, [{ ...failedOperation }]));
    expect(screen.getAllByRole("alert")).toHaveLength(1);

    await user.click(screen.getByRole("button", { name: "Copy full error" }));
    expect(writeText).toHaveBeenCalledWith(
      expect.stringContaining("fatal: Not possible to fast-forward, aborting."),
    );
  });

  it("announces a newly discovered failure after the initial poll", async () => {
    const client = renderNotifier([]);

    act(() =>
      client.setQueryData(queryKeys.operations, [
        { ...runningOperation, status: "failed", summary: "Authentication failed" },
      ]),
    );

    expect(await screen.findByRole("alert")).toHaveTextContent("Authentication failed");
  });

  it("opens the durable operation history from the failure toast", async () => {
    const user = userEvent.setup();
    useUIStore.setState({ operationDrawerOpen: false });
    const client = renderNotifier([runningOperation]);

    act(() =>
      client.setQueryData(queryKeys.operations, [
        { ...runningOperation, status: "failed", summary: "Remote rejected the update" },
      ]),
    );
    await user.click(await screen.findByRole("button", { name: "Open operations" }));

    expect(useUIStore.getState().operationDrawerOpen).toBe(true);
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });
});
