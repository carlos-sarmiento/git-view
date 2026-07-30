import type { GitOperation } from "../../api/types";

export function operationIsInFlight(operation: GitOperation) {
  return operation.status === "queued" || operation.status === "running";
}

export function operationMatchesAction(kind: string, action: string) {
  if (kind === action) return true;
  if (action === "sync") return kind === "sync_pull" || kind === "sync_push";
  if (action === "branches") return kind === "create_branch";
  if (action === "commits") return kind === "commit";
  if (action === "operation-state/continue") return kind.startsWith("continue_");
  if (action === "operation-state/abort") return kind.startsWith("abort_");
  return false;
}

export function repositoryOperationsInFlight(operations: GitOperation[], repositoryId: string) {
  return operations.filter(
    (operation) => operation.repositoryId === repositoryId && operationIsInFlight(operation),
  );
}
