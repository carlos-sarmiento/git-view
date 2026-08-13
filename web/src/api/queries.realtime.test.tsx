import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { api } from "./client";
import {
  clearPendingOptimisticChanges,
  hasPendingOptimisticChange,
  queryKeys,
  useOperations,
  useRealtimeInvalidation,
  useRunOperation,
} from "./queries";
import type { GitOperation, RepositoryDetail, RepositoryStatus, RepositorySummary } from "./types";

class EventSourceStub {
  static latest: EventSourceStub | undefined;
  static readonly CLOSED = 2;

  readyState = 0;
  private readonly listeners = new Map<string, Array<(event: Event) => void>>();

  constructor(readonly url: string) {
    EventSourceStub.latest = this;
  }

  addEventListener(type: string, listener: EventListenerOrEventListenerObject) {
    const callback =
      typeof listener === "function" ? listener : (event: Event) => listener.handleEvent(event);
    this.listeners.set(type, [...(this.listeners.get(type) ?? []), callback]);
  }

  close() {}

  emit(type: string, data: unknown) {
    const event = new MessageEvent(type, { data: JSON.stringify(data) });
    for (const listener of this.listeners.get(type) ?? []) listener(event);
  }
}

const originalEventSource = globalThis.EventSource;

function setupClient() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  const wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={client}>{children}</QueryClientProvider>
  );
  return { client, wrapper };
}

beforeEach(() => {
  clearPendingOptimisticChanges();
  EventSourceStub.latest = undefined;
  Object.defineProperty(globalThis, "EventSource", {
    configurable: true,
    value: EventSourceStub,
  });
});

afterEach(() => {
  clearPendingOptimisticChanges();
  vi.restoreAllMocks();
  Object.defineProperty(globalThis, "EventSource", {
    configurable: true,
    value: originalEventSource,
  });
});

describe("operation realtime reconciliation", () => {
  it("uses the terminal SSE record and aborts a stale operation-list request", async () => {
    const queued: GitOperation = {
      id: "operation-1",
      repositoryId: "repo-1",
      repositoryName: "repo-1",
      kind: "stage",
      label: "git add -- config.json",
      status: "queued",
      createdAt: "2026-07-29T00:00:00Z",
    };
    const { client, wrapper } = setupClient();
    client.setQueryData(queryKeys.operations, [queued]);
    let requestSignal: AbortSignal | undefined;
    vi.spyOn(api, "operations").mockImplementation(
      (signal) =>
        new Promise<GitOperation[]>((_resolve, reject) => {
          requestSignal = signal;
          signal?.addEventListener("abort", () =>
            reject(new DOMException("Aborted", "AbortError")),
          );
        }),
    );

    const { unmount } = renderHook(
      () => {
        useRealtimeInvalidation();
        return useOperations();
      },
      { wrapper },
    );
    await waitFor(() => expect(api.operations).toHaveBeenCalledOnce());

    act(() => {
      EventSourceStub.latest?.emit("operation", {
        repositoryId: "repo-1",
        payload: {
          type: "operation.failed",
          operation: {
            id: queued.id,
            repositoryId: queued.repositoryId,
            kind: queued.kind,
            state: "failed",
            createdAt: queued.createdAt,
            completedAt: "2026-07-29T00:00:01Z",
            displayCommand: ["git", "add", "--", "config.json"],
            stderr: "index.lock exists",
            failureCategory: "git_error",
          },
        },
      });
    });

    await waitFor(() => expect(requestSignal?.aborted).toBe(true));
    await waitFor(() => {
      expect(client.getQueryData<GitOperation[]>(queryKeys.operations)?.[0]).toMatchObject({
        id: queued.id,
        status: "failed",
        completedAt: "2026-07-29T00:00:01Z",
        stderr: "index.lock exists",
      });
    });
    unmount();
  });

  it("does not invalidate operation history for a repository-only event", () => {
    const { client, wrapper } = setupClient();
    const invalidateQueries = vi.spyOn(client, "invalidateQueries");
    const { unmount } = renderHook(() => useRealtimeInvalidation(), { wrapper });

    act(() => {
      EventSourceStub.latest?.emit("repository", {
        repositoryId: "repo-1",
        payload: { reason: "filesystem_change" },
      });
    });

    expect(invalidateQueries).not.toHaveBeenCalledWith({ queryKey: queryKeys.operations });
    expect(invalidateQueries).toHaveBeenCalledWith({ queryKey: queryKeys.repositories });
    expect(invalidateQueries).toHaveBeenCalledWith({ queryKey: queryKeys.status("repo-1") });
    unmount();
  });
});

describe("optimistic change vs. repository event race", () => {
  const repository: RepositoryDetail = {
    id: "repo-1",
    name: "repo",
    path: "repo",
    rootName: "Projects",
    pinned: false,
    branch: "main",
    ahead: 0,
    behind: 0,
    health: "dirty",
    counts: { staged: 0, unstaged: 1, untracked: 0, conflicted: 0 },
    operationState: null,
    lastActivity: "2026-07-26T12:00:00Z",
    gitDirectory: "/repos/repo/.git",
    commonGitDirectory: "/repos/repo/.git",
  };
  const status: RepositoryStatus = {
    repositoryId: "repo-1",
    refreshedAt: "2026-07-26T12:00:00Z",
    files: [{ path: "src/a.ts", status: "modified", staged: false, unstaged: true }],
  };

  it("keeps optimistic status when a repository event lands while a stage is pending", async () => {
    const { client, wrapper } = setupClient();
    client.setQueryData(queryKeys.status("repo-1"), status);
    client.setQueryData(queryKeys.repository("repo-1"), repository);
    client.setQueryData<RepositorySummary[]>(queryKeys.repositories, [repository]);
    vi.spyOn(api, "run").mockResolvedValue({
      id: "op-stage",
      repositoryId: "repo-1",
      repositoryName: "repo",
      kind: "stage",
      label: "git add",
      status: "queued",
      createdAt: "2026-07-26T12:00:00Z",
    });
    const invalidateQueries = vi.spyOn(client, "invalidateQueries");

    const { result } = renderHook(
      () => {
        useRealtimeInvalidation();
        return useRunOperation("repo-1");
      },
      { wrapper },
    );

    act(() => {
      result.current.mutate({ operation: "stage", body: { scope: "files", paths: ["src/a.ts"] } });
    });
    await waitFor(() => expect(api.run).toHaveBeenCalled());
    // Optimistic status now marks the file staged.
    expect(
      client.getQueryData<RepositoryStatus>(queryKeys.status("repo-1"))?.files[0],
    ).toMatchObject({ staged: true, unstaged: false });

    invalidateQueries.mockClear();
    act(() => {
      EventSourceStub.latest?.emit("repository", {
        repositoryId: "repo-1",
        payload: { reason: "filesystem_change" },
      });
    });

    // The pending guard refreshes only the summary list, never the status query,
    // so the optimistic working-copy state survives.
    expect(invalidateQueries).toHaveBeenCalledWith({ queryKey: queryKeys.repositories });
    expect(invalidateQueries).not.toHaveBeenCalledWith({ queryKey: queryKeys.status("repo-1") });
    expect(
      client.getQueryData<RepositoryStatus>(queryKeys.status("repo-1"))?.files[0],
    ).toMatchObject({ staged: true, unstaged: false });

    // The terminal operation event clears the guard and reconciles status.
    invalidateQueries.mockClear();
    act(() => {
      EventSourceStub.latest?.emit("operation", {
        repositoryId: "repo-1",
        payload: {
          type: "operation.succeeded",
          operation: {
            id: "op-stage",
            repositoryId: "repo-1",
            kind: "stage",
            state: "succeeded",
            createdAt: "2026-07-26T12:00:00Z",
            completedAt: "2026-07-26T12:00:01Z",
          },
        },
      });
    });
    expect(invalidateQueries).toHaveBeenCalledWith({ queryKey: queryKeys.status("repo-1") });
  });
});

describe("realtime reconnection catch-up", () => {
  it("resynchronizes cached reads on reconnect but not on the initial open", () => {
    const { client, wrapper } = setupClient();
    const invalidateQueries = vi.spyOn(client, "invalidateQueries");
    const { unmount } = renderHook(() => useRealtimeInvalidation(), { wrapper });

    act(() => EventSourceStub.latest?.emit("open", null));
    expect(invalidateQueries).not.toHaveBeenCalledWith({ queryKey: queryKeys.operations });

    invalidateQueries.mockClear();
    act(() => EventSourceStub.latest?.emit("open", null));
    expect(invalidateQueries).toHaveBeenCalledWith({ queryKey: queryKeys.repositories });
    expect(invalidateQueries).toHaveBeenCalledWith({ queryKey: queryKeys.operations });
    expect(invalidateQueries).toHaveBeenCalledWith({ queryKey: queryKeys.scans });
    expect(invalidateQueries).toHaveBeenCalledWith(
      expect.objectContaining({ predicate: expect.any(Function) }),
    );
    unmount();
  });

  it("clears optimistic guards before a resync invalidates authoritative state", async () => {
    const { client, wrapper } = setupClient();
    const repositoryId = "repo-resync";
    const status: RepositoryStatus = {
      repositoryId,
      refreshedAt: "2026-07-26T12:00:00Z",
      files: [{ path: "src/a.ts", status: "modified", staged: false, unstaged: true }],
    };
    client.setQueryData(queryKeys.status(repositoryId), status);
    vi.spyOn(api, "run").mockResolvedValue({
      id: "op-resync",
      repositoryId,
      repositoryName: "repo",
      kind: "stage",
      label: "git add",
      status: "queued",
      createdAt: "2026-07-26T12:00:00Z",
    });
    const invalidateQueries = vi.spyOn(client, "invalidateQueries");
    const { result, unmount } = renderHook(
      () => {
        useRealtimeInvalidation();
        return useRunOperation(repositoryId);
      },
      { wrapper },
    );

    act(() => {
      result.current.mutate({
        operation: "stage",
        body: { scope: "files", paths: ["src/a.ts"] },
      });
    });
    await waitFor(() => expect(api.run).toHaveBeenCalled());
    expect(hasPendingOptimisticChange(repositoryId)).toBe(true);

    invalidateQueries.mockClear();
    act(() => EventSourceStub.latest?.emit("resync", { type: "resync" }));

    expect(hasPendingOptimisticChange(repositoryId)).toBe(false);
    expect(invalidateQueries).toHaveBeenCalledWith({ queryKey: queryKeys.repositories });
    expect(invalidateQueries).toHaveBeenCalledWith({ queryKey: queryKeys.operations });
    expect(invalidateQueries).toHaveBeenCalledWith({ queryKey: queryKeys.scans });
    const predicateCall = invalidateQueries.mock.calls.find(
      ([filters]) => "predicate" in (filters as object),
    );
    expect(predicateCall).toBeDefined();
    const predicate = (predicateCall?.[0] as { predicate: (query: unknown) => boolean }).predicate;
    expect(predicate({ queryKey: queryKeys.status(repositoryId) })).toBe(true);
    expect(predicate({ queryKey: queryKeys.operationState(repositoryId) })).toBe(true);
    unmount();
  });

  it("warns when the stream closes without an automatic retry", () => {
    const warn = vi.spyOn(console, "warn").mockImplementation(() => undefined);
    const { wrapper } = setupClient();
    const { unmount } = renderHook(() => useRealtimeInvalidation(), { wrapper });

    act(() => {
      if (EventSourceStub.latest) EventSourceStub.latest.readyState = EventSourceStub.CLOSED;
      EventSourceStub.latest?.emit("error", null);
    });

    expect(warn).toHaveBeenCalled();
    unmount();
  });
});
