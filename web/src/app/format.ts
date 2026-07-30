import type { FileStatus, RepositorySummary } from "../api/types";

export function relativeTime(value: string, now = Date.now()) {
  const deltaMs = now - new Date(value).getTime();
  if (!Number.isFinite(deltaMs) || deltaMs < 1000) return "just now";
  const seconds = Math.round(deltaMs / 1000);
  if (seconds < 60) return `${seconds}s ago`;
  const minutes = Math.round(seconds / 60);
  if (minutes < 60) return `${minutes}m ago`;
  const hours = Math.round(minutes / 60);
  if (hours < 24) return `${hours}h ago`;
  return `${Math.round(hours / 24)}d ago`;
}

export function repositoryDisplayName(repository: RepositorySummary) {
  return repository.alias || repository.name;
}

export const fileStatusLabel: Record<FileStatus, string> = {
  modified: "Modified",
  added: "Added",
  deleted: "Deleted",
  renamed: "Renamed",
  untracked: "Untracked",
  conflicted: "Conflict",
};

export const fileStatusCode: Record<FileStatus, string> = {
  modified: "M",
  added: "A",
  deleted: "D",
  renamed: "R",
  untracked: "U",
  conflicted: "!",
};
