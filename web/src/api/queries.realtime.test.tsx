import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { api } from "./client";
import { queryKeys, useOperations, useRealtimeInvalidation } from "./queries";
import type { GitOperation } from "./types";

class EventSourceStub {
  static latest: EventSourceStub | undefined;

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
  EventSourceStub.latest = undefined;
  Object.defineProperty(globalThis, "EventSource", {
    configurable: true,
    value: EventSourceStub,
  });
});

afterEach(() => {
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
