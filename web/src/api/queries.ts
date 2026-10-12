import { useEffect } from "react";
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import type { QueryClient } from "@tanstack/react-query";
import { api, normalizeOperation } from "./client";
import type { OperationPayload } from "./client";
import type {
  DiscardPreview,
  Exclusion,
  GitOperation,
  RepositoryDetail,
  RepositoryMetadataPatch,
  RepositoryStatus,
  RepositorySummary,
  ScanDetail,
  ScanSummary,
} from "./types";
import {
  changeCountsFromFiles,
  optimisticallyApplyChangeOperation,
  withOptimisticCounts,
} from "./optimisticChanges";

export const queryKeys = {
  publicConfig: ["public-config"] as const,
  exclusions: ["exclusions"] as const,
  repositories: ["repositories"] as const,
  repository: (id: string) => ["repository", id] as const,
  status: (id: string) => ["status", id] as const,
  tree: (id: string) => ["tree", id] as const,
  diff: (id: string, path: string, baseline: string, expanded = false) =>
    ["diff", id, path, baseline, expanded ? "expanded" : "bounded"] as const,
  file: (id: string, path: string) => ["file", id, path] as const,
  commits: (id: string) => ["commits", id] as const,
  commit: (id: string, sha: string) => ["commit", id, sha] as const,
  commitDiff: (id: string, sha: string, path: string) => ["commit-diff", id, sha, path] as const,
  branches: (id: string) => ["branches", id] as const,
  operations: ["operations"] as const,
  operationState: (id: string) => ["operation-state", id] as const,
  scans: ["scans"] as const,
  // Nested under scans so every scan-list invalidation also refreshes an open report.
  scan: (id: string) => ["scans", id] as const,
};

export const minimumRepositoryStatusRefreshIntervalMs = 60_000;

export const usePublicConfig = () =>
  useQuery({ queryKey: queryKeys.publicConfig, queryFn: api.publicConfig, staleTime: 60_000 });
export const useExclusions = () =>
  useQuery({ queryKey: queryKeys.exclusions, queryFn: api.exclusions });

export function dashboardRefreshInterval(
  repositories: RepositorySummary[] | undefined,
  configuredIntervalMs: number,
  now = Date.now(),
): number | false {
  if (configuredIntervalMs <= 0) return false;
  const baseIntervalMs = Math.max(configuredIntervalMs, minimumRepositoryStatusRefreshIntervalMs);
  const recentlyActiveCutoff = now - 10 * 60_000;
  const needsBaseInterval =
    !repositories?.length ||
    repositories.some(
      (repository) =>
        repository.health !== "clean" ||
        Boolean(repository.operationState) ||
        new Date(repository.lastActivity).getTime() >= recentlyActiveCutoff,
    );
  return needsBaseInterval ? baseIntervalMs : Math.min(baseIntervalMs * 4, 300_000);
}

export const useRepositories = () => {
  const { data: publicConfig } = usePublicConfig();
  return useQuery({
    queryKey: queryKeys.repositories,
    queryFn: api.repositories,
    refetchInterval: (query) =>
      publicConfig
        ? dashboardRefreshInterval(
            query.state.data as RepositorySummary[] | undefined,
            publicConfig.refresh.dashboardIntervalMs,
          )
        : false,
  });
};
export const useRepository = (id: string) =>
  useQuery({
    queryKey: queryKeys.repository(id),
    queryFn: () => api.repository(id),
    enabled: Boolean(id),
  });
export const useRepositoryStatus = (id: string) =>
  useQuery({
    queryKey: queryKeys.status(id),
    queryFn: () => api.status(id),
    enabled: Boolean(id),
    refetchInterval: minimumRepositoryStatusRefreshIntervalMs,
  });
export const useRepositoryTree = (id: string) =>
  useQuery({ queryKey: queryKeys.tree(id), queryFn: () => api.tree(id), enabled: Boolean(id) });
export const useFileContent = (id: string, path: string | null) =>
  useQuery({
    queryKey: queryKeys.file(id, path ?? ""),
    queryFn: () => api.file(id, path ?? ""),
    enabled: Boolean(id && path),
  });
export const useDiff = (
  id: string,
  path: string | null,
  baseline: "staged" | "unstaged",
  expanded = false,
) =>
  useQuery({
    queryKey: queryKeys.diff(id, path ?? "", baseline, expanded),
    queryFn: () => api.diff(id, path ?? "", baseline, expanded),
    enabled: Boolean(id && path),
  });
export const useCommits = (id: string) =>
  useInfiniteQuery({
    queryKey: queryKeys.commits(id),
    queryFn: ({ pageParam }) => api.commits(id, pageParam),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (lastPage) => lastPage.nextCursor,
    enabled: Boolean(id),
  });
export const useCommit = (id: string, sha: string | null) =>
  useQuery({
    queryKey: queryKeys.commit(id, sha ?? ""),
    queryFn: () => api.commit(id, sha ?? ""),
    enabled: Boolean(id && sha),
  });
export const useCommitDiff = (id: string, sha: string | null, path: string | null) =>
  useQuery({
    queryKey: queryKeys.commitDiff(id, sha ?? "", path ?? ""),
    queryFn: () => api.commitDiff(id, sha ?? "", path ?? undefined),
    enabled: Boolean(id && sha && path),
  });
export const useBranches = (id: string) =>
  useQuery({
    queryKey: queryKeys.branches(id),
    queryFn: () => api.branches(id),
    enabled: Boolean(id),
  });
export const useOperations = () =>
  useQuery({
    queryKey: queryKeys.operations,
    queryFn: ({ signal }) => api.operations(signal),
    // Poll only while work is in flight; SSE operation events and mutation
    // upserts surface newly queued operations and resume the interval.
    refetchInterval: (query) =>
      (query.state.data as GitOperation[] | undefined)?.some(
        (operation) => operation.status === "queued" || operation.status === "running",
      )
        ? 5_000
        : false,
  });
export const useOperationState = (id: string) =>
  useQuery({
    queryKey: queryKeys.operationState(id),
    queryFn: () => api.operationState(id),
    enabled: Boolean(id),
    refetchInterval: minimumRepositoryStatusRefreshIntervalMs,
  });
export const useScans = () =>
  useQuery({
    queryKey: queryKeys.scans,
    queryFn: api.scans,
    refetchInterval: (query) =>
      (query.state.data as ScanSummary[] | undefined)?.some((scan) => scan.status === "running")
        ? 2_000
        : false,
  });
export const useScan = (id: string | undefined, enabled: boolean) =>
  useQuery({
    queryKey: queryKeys.scan(id ?? ""),
    queryFn: ({ signal }) => api.scan(id ?? "", signal),
    enabled: enabled && Boolean(id),
    refetchInterval: (query) =>
      (query.state.data as ScanDetail | undefined)?.status === "running" ? 2_000 : false,
  });

export function repositoryResourceQueryKeys(repositoryId: string) {
  return [
    queryKeys.repository(repositoryId),
    queryKeys.status(repositoryId),
    queryKeys.tree(repositoryId),
    ["file", repositoryId] as const,
    ["diff", repositoryId] as const,
    queryKeys.commits(repositoryId),
    ["commit", repositoryId] as const,
    ["commit-diff", repositoryId] as const,
    queryKeys.branches(repositoryId),
    queryKeys.operationState(repositoryId),
  ];
}

function operationProgress(status: GitOperation["status"]) {
  if (status === "queued") return 0;
  if (status === "running") return 1;
  return 2;
}

export function upsertOperation(current: GitOperation[] | undefined, incoming: GitOperation) {
  const existing = current?.find((operation) => operation.id === incoming.id);
  // A stale/out-of-order event that does not advance the operation is discarded
  // without reordering the list, so retained records keep their position.
  if (existing && operationProgress(existing.status) >= operationProgress(incoming.status)) {
    return current ?? [existing];
  }
  return [incoming, ...(current ?? []).filter((item) => item.id !== incoming.id)];
}

function upsertScan(current: ScanSummary[] | undefined, incoming: ScanSummary) {
  const existing = current?.find((scan) => scan.id === incoming.id);
  const scan = existing && existing.status !== "running" ? existing : incoming;
  return [scan, ...(current ?? []).filter((item) => item.id !== incoming.id)];
}

function invalidateRepository(queryClient: QueryClient, repositoryId: string) {
  void queryClient.invalidateQueries({ queryKey: queryKeys.repositories });
  for (const queryKey of repositoryResourceQueryKeys(repositoryId)) {
    void queryClient.invalidateQueries({ queryKey });
  }
}

// Tracks repositories with an optimistic stage/unstage still awaiting its
// terminal operation event. While a change is pending, filesystem-driven
// `repository` events must not invalidate that repository's status, or the
// refetch would race the worker and revert the optimistic working-copy state.
const pendingOptimisticChangeCounts = new Map<string, number>();
const pendingOptimisticChangeTimeoutMs = 30_000;

function markPendingOptimisticChange(repositoryId: string): () => void {
  pendingOptimisticChangeCounts.set(
    repositoryId,
    (pendingOptimisticChangeCounts.get(repositoryId) ?? 0) + 1,
  );
  let released = false;
  return () => {
    if (released) return;
    released = true;
    clearPendingOptimisticChange(repositoryId);
  };
}

function clearPendingOptimisticChange(repositoryId: string) {
  const next = (pendingOptimisticChangeCounts.get(repositoryId) ?? 0) - 1;
  if (next > 0) pendingOptimisticChangeCounts.set(repositoryId, next);
  else pendingOptimisticChangeCounts.delete(repositoryId);
}

export function clearPendingOptimisticChanges() {
  pendingOptimisticChangeCounts.clear();
}

export function hasPendingOptimisticChange(repositoryId: string) {
  return (pendingOptimisticChangeCounts.get(repositoryId) ?? 0) > 0;
}

function isTerminalStatus(status: GitOperation["status"]) {
  return status === "succeeded" || status === "failed" || status === "cancelled";
}

interface RunOperationVariables {
  operation: string;
  body?: unknown;
}

interface OptimisticChangeContext {
  status?: RepositoryStatus;
  repository?: RepositoryDetail;
  repositories?: RepositorySummary[];
  applied: boolean;
  releasePending?: () => void;
  pendingTimeout?: ReturnType<typeof setTimeout>;
}

function isChangeOperation(operation: string) {
  return operation === "stage" || operation === "unstage";
}

export function useRunOperation(repositoryId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ operation, body }: RunOperationVariables) =>
      api.run(repositoryId, operation, body),
    onMutate: async ({ operation, body }): Promise<OptimisticChangeContext> => {
      if (!isChangeOperation(operation)) return { applied: false };
      await Promise.all([
        queryClient.cancelQueries({ queryKey: queryKeys.status(repositoryId) }),
        queryClient.cancelQueries({ queryKey: queryKeys.repository(repositoryId) }),
        queryClient.cancelQueries({ queryKey: queryKeys.repositories }),
      ]);

      const status = queryClient.getQueryData<RepositoryStatus>(queryKeys.status(repositoryId));
      const repository = queryClient.getQueryData<RepositoryDetail>(
        queryKeys.repository(repositoryId),
      );
      const repositories = queryClient.getQueryData<RepositorySummary[]>(queryKeys.repositories);
      const optimisticStatus = optimisticallyApplyChangeOperation(status, operation, body);
      if (!optimisticStatus || optimisticStatus === status) {
        return { status, repository, repositories, applied: false };
      }

      const counts = changeCountsFromFiles(optimisticStatus.files);
      queryClient.setQueryData(queryKeys.status(repositoryId), optimisticStatus);
      if (repository) {
        queryClient.setQueryData(
          queryKeys.repository(repositoryId),
          withOptimisticCounts(repository, counts),
        );
      }
      if (repositories) {
        queryClient.setQueryData(
          queryKeys.repositories,
          repositories.map((item) =>
            item.id === repositoryId ? withOptimisticCounts(item, counts) : item,
          ),
        );
      }
      // Guard the optimistic working-copy state against filesystem-driven
      // `repository` events until the terminal operation event reconciles it.
      // The timeout is a safety net for a dropped terminal event.
      const releasePending = markPendingOptimisticChange(repositoryId);
      const pendingTimeout = setTimeout(releasePending, pendingOptimisticChangeTimeoutMs);
      (pendingTimeout as { unref?: () => void }).unref?.();
      return { status, repository, repositories, applied: true, releasePending, pendingTimeout };
    },
    onError: (_error, _variables, context) => {
      if (!context?.applied) return;
      if (context.pendingTimeout) clearTimeout(context.pendingTimeout);
      context.releasePending?.();
      queryClient.setQueryData(queryKeys.status(repositoryId), context.status);
      queryClient.setQueryData(queryKeys.repository(repositoryId), context.repository);
      queryClient.setQueryData(queryKeys.repositories, context.repositories);
    },
    onSuccess: async (result, { operation }) => {
      const queuedOperation = result as GitOperation;
      await queryClient.cancelQueries({ queryKey: queryKeys.operations });
      queryClient.setQueryData<GitOperation[]>(queryKeys.operations, (current) =>
        upsertOperation(current, queuedOperation),
      );
      if (!isChangeOperation(operation)) {
        invalidateRepository(queryClient, repositoryId);
        return;
      }
      // Stage and unstage endpoints acknowledge a queued operation, not its completion.
      // Keep the optimistic working-copy state until the terminal operation event
      // invalidates it; refetching here would race the worker and restore stale data.
      void queryClient.invalidateQueries({ queryKey: queryKeys.operationState(repositoryId) });
    },
  });
}

export function useUpdateRepositoryMetadata(repositoryId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (patch: RepositoryMetadataPatch) => api.updateMetadata(repositoryId, patch),
    onSuccess: (repository) => {
      queryClient.setQueryData(queryKeys.repository(repositoryId), repository);
      void queryClient.invalidateQueries({ queryKey: queryKeys.repositories });
    },
  });
}

export function usePreviewDiscard(repositoryId: string) {
  return useMutation({
    mutationFn: ({ mode, paths }: Pick<DiscardPreview, "mode" | "paths">) =>
      api.discardPreview(repositoryId, mode, paths),
  });
}

export function useConfirmDiscard(repositoryId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (preview: DiscardPreview) => api.discard(repositoryId, preview),
    onSuccess: async (result) => {
      const queuedOperation = result as GitOperation;
      await queryClient.cancelQueries({ queryKey: queryKeys.operations });
      queryClient.setQueryData<GitOperation[]>(queryKeys.operations, (current) =>
        upsertOperation(current, queuedOperation),
      );
      invalidateRepository(queryClient, repositoryId);
    },
  });
}

export function useCancelOperation() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (operationId: string) => api.cancelOperation(operationId),
    onSuccess: async (result) => {
      const cancelledOperation = result as GitOperation;
      await queryClient.cancelQueries({ queryKey: queryKeys.operations });
      queryClient.setQueryData<GitOperation[]>(queryKeys.operations, (current) =>
        upsertOperation(current, cancelledOperation),
      );
    },
  });
}

export function useRescan() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: api.rescan,
    onSuccess: async (result) => {
      const runningScan = result as ScanSummary;
      await queryClient.cancelQueries({ queryKey: queryKeys.scans });
      queryClient.setQueryData<ScanSummary[]>(queryKeys.scans, (current) =>
        upsertScan(current, runningScan),
      );
      void queryClient.invalidateQueries({ queryKey: queryKeys.scans });
      void queryClient.invalidateQueries({ queryKey: queryKeys.repositories });
    },
  });
}

export function useCreateExclusion() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: api.createExclusion,
    onSuccess: (exclusion) => {
      queryClient.setQueryData<Exclusion[]>(queryKeys.exclusions, (current = []) => [
        ...current,
        exclusion,
      ]);
    },
  });
}

export function useDeleteExclusion() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: api.deleteExclusion,
    onSuccess: (_, id) => {
      queryClient.setQueryData<Exclusion[]>(queryKeys.exclusions, (current = []) =>
        current.filter((exclusion) => exclusion.id !== id),
      );
    },
  });
}

export function useRegisterRepository() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ rootId, relativePath }: { rootId: string; relativePath: string }) =>
      api.registerRepository(rootId, relativePath),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: queryKeys.scans });
      void queryClient.invalidateQueries({ queryKey: queryKeys.repositories });
    },
  });
}

export function useRealtimeInvalidation() {
  const queryClient = useQueryClient();

  useEffect(() => {
    if (import.meta.env.VITE_API_MODE === "mock") return;
    const source = new EventSource("/api/v1/events");
    const payloadFromEvent = (event: Event) => {
      try {
        return JSON.parse((event as MessageEvent).data) as {
          repositoryId?: string;
          payload?: {
            type?: string;
            operation?: OperationPayload;
          };
        };
      } catch {
        return null;
      }
    };
    source.addEventListener("repository", (event) => {
      const repositoryId = payloadFromEvent(event)?.repositoryId;
      if (!repositoryId) {
        void queryClient.invalidateQueries({ queryKey: queryKeys.repositories });
        return;
      }
      // While an optimistic stage/unstage is pending, refresh only the summary
      // list and leave this repository's status to the terminal operation event,
      // so a filesystem-change event cannot revert the optimistic working copy.
      if (hasPendingOptimisticChange(repositoryId)) {
        void queryClient.invalidateQueries({ queryKey: queryKeys.repositories });
        return;
      }
      invalidateRepository(queryClient, repositoryId);
    });
    source.addEventListener("operation", (event) => {
      const payload = payloadFromEvent(event);
      const repositoryId = payload?.repositoryId;
      const rawOperation = payload?.payload?.operation;
      const operation = rawOperation ? normalizeOperation(rawOperation) : undefined;
      if (operation) {
        void queryClient.cancelQueries({ queryKey: queryKeys.operations }).then(() => {
          queryClient.setQueryData<GitOperation[]>(queryKeys.operations, (current) =>
            upsertOperation(current, operation),
          );
        });
      } else {
        void queryClient.invalidateQueries({ queryKey: queryKeys.operations });
      }
      const isChange = Boolean(operation && isChangeOperation(operation.kind ?? ""));
      const isOptimisticChangeInFlight =
        isChange && (operation?.status === "queued" || operation?.status === "running");
      // A queued/running stage operation still describes the pre-operation status.
      // The terminal event is the authoritative point to reconcile or roll back.
      if (isOptimisticChangeInFlight) return;
      // A terminal stage/unstage event reconciles the optimistic state: clear the
      // pending guard first so the following invalidation refetches fresh status.
      if (isChange && repositoryId && operation && isTerminalStatus(operation.status)) {
        clearPendingOptimisticChange(repositoryId);
      }
      if (repositoryId) invalidateRepository(queryClient, repositoryId);
    });
    source.addEventListener("scan", () => {
      void queryClient.invalidateQueries({ queryKey: queryKeys.scans });
      void queryClient.invalidateQueries({ queryKey: queryKeys.repositories });
    });
    const resynchronize = () => {
      // A resync means the event stream can no longer prove which optimistic
      // operations completed. Remove every guard before invalidation so no stale
      // optimistic status can suppress the authoritative refetch.
      clearPendingOptimisticChanges();
      void queryClient.invalidateQueries({ queryKey: queryKeys.repositories });
      void queryClient.invalidateQueries({ queryKey: queryKeys.operations });
      void queryClient.invalidateQueries({ queryKey: queryKeys.scans });
      void queryClient.invalidateQueries({
        predicate: (query) => {
          const key = query.queryKey;
          return (
            Array.isArray(key) &&
            key.length >= 2 &&
            repositoryScopedQueryNames.has(key[0] as string)
          );
        },
      });
    };
    source.addEventListener("resync", resynchronize);
    // Native EventSource auto-reconnects. The first `open` is the initial
    // connection; any later one rebuilds authoritative state in case the
    // disconnect happened before the server could provide replay or resync.
    let connected = false;
    source.addEventListener("open", () => {
      if (!connected) {
        connected = true;
        return;
      }
      resynchronize();
    });
    source.addEventListener("error", () => {
      // Native EventSource retries automatically; surface for diagnostics only.
      if (source.readyState === EventSource.CLOSED) {
        console.warn("GitViewer realtime stream closed; awaiting reconnect");
      }
    });
    return () => source.close();
  }, [queryClient]);
}

const repositoryScopedQueryNames = new Set<string>([
  "repository",
  "status",
  "tree",
  "file",
  "diff",
  "commits",
  "commit",
  "commit-diff",
  "branches",
  "operation-state",
]);
