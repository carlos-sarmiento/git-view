import { useEffect } from "react";
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import type { QueryClient } from "@tanstack/react-query";
import { api } from "./client";
import type {
  DiscardPreview,
  Exclusion,
  RepositoryMetadataPatch,
  RepositorySummary,
} from "./types";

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
};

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
  const recentlyActiveCutoff = now - 10 * 60_000;
  const needsBaseInterval =
    !repositories?.length ||
    repositories.some(
      (repository) =>
        repository.health !== "clean" ||
        Boolean(repository.operationState) ||
        new Date(repository.lastActivity).getTime() >= recentlyActiveCutoff,
    );
  return needsBaseInterval ? configuredIntervalMs : Math.min(configuredIntervalMs * 4, 300_000);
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
    refetchInterval: 15_000,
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
    placeholderData: (previous) => previous,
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
  useQuery({ queryKey: queryKeys.operations, queryFn: api.operations, refetchInterval: 5_000 });
export const useOperationState = (id: string) =>
  useQuery({
    queryKey: queryKeys.operationState(id),
    queryFn: () => api.operationState(id),
    enabled: Boolean(id),
    refetchInterval: 5_000,
  });
export const useScans = () => useQuery({ queryKey: queryKeys.scans, queryFn: api.scans });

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

function invalidateRepository(queryClient: QueryClient, repositoryId: string) {
  void queryClient.invalidateQueries({ queryKey: queryKeys.operations });
  void queryClient.invalidateQueries({ queryKey: queryKeys.repositories });
  for (const queryKey of repositoryResourceQueryKeys(repositoryId)) {
    void queryClient.invalidateQueries({ queryKey });
  }
}

export function useRunOperation(repositoryId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ operation, body }: { operation: string; body?: unknown }) =>
      api.run(repositoryId, operation, body),
    onSuccess: () => invalidateRepository(queryClient, repositoryId),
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
    onSuccess: () => invalidateRepository(queryClient, repositoryId),
  });
}

export function useCancelOperation() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (operationId: string) => api.cancelOperation(operationId),
    onSuccess: () => void queryClient.invalidateQueries({ queryKey: queryKeys.operations }),
  });
}

export function useRescan() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: api.rescan,
    onSuccess: () => {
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
    const repositoryIdFromEvent = (event: Event) => {
      try {
        const payload = JSON.parse((event as MessageEvent).data) as { repositoryId?: string };
        return payload.repositoryId ?? null;
      } catch {
        return null;
      }
    };
    source.addEventListener("repository", (event) => {
      const repositoryId = repositoryIdFromEvent(event);
      if (repositoryId) invalidateRepository(queryClient, repositoryId);
      else void queryClient.invalidateQueries({ queryKey: queryKeys.repositories });
    });
    source.addEventListener("operation", (event) => {
      void queryClient.invalidateQueries({ queryKey: queryKeys.operations });
      const repositoryId = repositoryIdFromEvent(event);
      if (repositoryId) invalidateRepository(queryClient, repositoryId);
    });
    source.addEventListener("scan", () => {
      void queryClient.invalidateQueries({ queryKey: queryKeys.scans });
      void queryClient.invalidateQueries({ queryKey: queryKeys.repositories });
    });
    return () => source.close();
  }, [queryClient]);
}
