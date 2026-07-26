import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { api } from "./client";
import { queryKeys, useRunOperation } from "./queries";
import type { GitOperation, RepositoryDetail, RepositoryStatus } from "./types";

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
  counts: { staged: 1, unstaged: 1, untracked: 1, conflicted: 0 },
  operationState: null,
  lastActivity: "2026-07-26T12:00:00Z",
  gitDirectory: "/repos/repo/.git",
  commonGitDirectory: "/repos/repo/.git",
};

const status: RepositoryStatus = {
  repositoryId: "repo-1",
  refreshedAt: "2026-07-26T12:00:00Z",
  files: [
    { path: "src/mixed.ts", status: "modified", staged: true, unstaged: true },
    { path: "src/new.ts", status: "untracked", staged: false, unstaged: true },
  ],
};

function setup() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  client.setQueryData(queryKeys.status("repo-1"), status);
  client.setQueryData(queryKeys.repository("repo-1"), repository);
  client.setQueryData(queryKeys.repositories, [repository]);
  const wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={client}>{children}</QueryClientProvider>
  );
  return { client, wrapper };
}

function queuedOperation(kind: string): GitOperation {
  return {
    id: `op-${kind}`,
    repositoryId: "repo-1",
    repositoryName: "repo",
    kind,
    label: kind,
    status: "queued",
    createdAt: "2026-07-26T12:00:00Z",
  };
}

afterEach(() => vi.restoreAllMocks());

describe("useRunOperation optimistic change cache", () => {
  it("updates status and repository counts before a stage request resolves", async () => {
    let resolveRun!: (operation: GitOperation) => void;
    const run = vi.spyOn(api, "run").mockReturnValue(
      new Promise<GitOperation>((resolve) => {
        resolveRun = resolve;
      }),
    );
    const { client, wrapper } = setup();
    const { result } = renderHook(() => useRunOperation("repo-1"), { wrapper });

    act(() => {
      result.current.mutate({
        operation: "stage",
        body: { scope: "files", paths: ["src/new.ts"] },
      });
    });

    await waitFor(() => expect(run).toHaveBeenCalled());
    expect(
      client.getQueryData<RepositoryStatus>(queryKeys.status("repo-1"))?.files[1],
    ).toMatchObject({ status: "added", staged: true, unstaged: false });
    expect(client.getQueryData<RepositoryDetail>(queryKeys.repository("repo-1"))?.counts).toEqual({
      staged: 2,
      unstaged: 1,
      untracked: 0,
      conflicted: 0,
    });

    await act(async () => resolveRun(queuedOperation("stage")));
    await waitFor(() => expect(result.current.isSuccess).toBe(true));
    expect(
      client.getQueryData<RepositoryStatus>(queryKeys.status("repo-1"))?.files[1],
    ).toMatchObject({ status: "added", staged: true, unstaged: false });
  });

  it("rolls every cache back exactly when an optimistic bulk operation is rejected", async () => {
    let rejectRun!: (error: Error) => void;
    vi.spyOn(api, "run").mockReturnValue(
      new Promise<GitOperation>((_resolve, reject) => {
        rejectRun = reject;
      }),
    );
    const { client, wrapper } = setup();
    const { result } = renderHook(() => useRunOperation("repo-1"), { wrapper });

    act(() => {
      result.current.mutate({ operation: "unstage", body: { scope: "all", paths: [] } });
    });

    await waitFor(() => {
      expect(
        client.getQueryData<RepositoryStatus>(queryKeys.status("repo-1"))?.files[0],
      ).toMatchObject({ staged: false, unstaged: true });
    });
    expect(client.getQueryData<RepositoryDetail>(queryKeys.repository("repo-1"))?.counts).toEqual({
      staged: 0,
      unstaged: 1,
      untracked: 1,
      conflicted: 0,
    });

    await act(async () => rejectRun(new Error("queue unavailable")));
    await waitFor(() => expect(result.current.isError).toBe(true));
    expect(client.getQueryData(queryKeys.status("repo-1"))).toEqual(status);
    expect(client.getQueryData(queryKeys.repository("repo-1"))).toEqual(repository);
    expect(client.getQueryData(queryKeys.repositories)).toEqual([repository]);
  });
});
