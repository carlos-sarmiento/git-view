import type { GitOperation, OperationStateSnapshot } from "../../api/types";

function interruptedSnapshotLabel(snapshot: OperationStateSnapshot | undefined): string | null {
  if (!snapshot?.interrupted) return null;
  if (typeof snapshot.interrupted === "string") return snapshot.interrupted;
  return snapshot.interrupted.inProgress ? snapshot.interrupted.type || "Git operation" : null;
}

export function operationFollowUpCopy(operation: GitOperation): string | null {
  const interrupted = interruptedSnapshotLabel(operation.stateAfter);
  if (interrupted) {
    return `${interrupted} is still in progress. Open the repository to continue or abort it explicitly.`;
  }
  if (operation.followUpRequired) {
    return "Git reported that this failure needs follow-up. Review the command output and refreshed repository state before retrying.";
  }
  return null;
}
