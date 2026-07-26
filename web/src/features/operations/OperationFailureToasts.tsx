import { useEffect, useRef } from "react";
import { useOperations } from "../../api/queries";
import type { GitOperation, OperationStatus } from "../../api/types";
import { useUIStore } from "../../app/store";
import { useToasts } from "../../design-system/toasts";
import { operationFollowUpCopy } from "./operationCopy";

function firstNonemptyLine(value: string | undefined) {
  return value
    ?.split("\n")
    .map((line) => line.trim())
    .find(Boolean);
}

function operationFailureError(operation: GitOperation) {
  const summary =
    firstNonemptyLine(operation.summary) ||
    firstNonemptyLine(operation.stderr) ||
    firstNonemptyLine(operation.stdout) ||
    "Git reported that the operation failed.";
  const error = new Error(`${operation.repositoryName}: ${summary}`) as Error & {
    detail?: string;
    followUp?: string;
  };
  error.name = "GitOperationError";
  error.detail = [
    `Operation: ${operation.label}`,
    `Repository: ${operation.repositoryName}`,
    `Operation ID: ${operation.id}`,
    `Kind: ${operation.kind}`,
    operation.phase ? `Phase: ${operation.phase}` : null,
    operation.createdAt ? `Created: ${operation.createdAt}` : null,
    operation.completedAt ? `Completed: ${operation.completedAt}` : null,
    operation.summary ? `Summary: ${operation.summary}` : null,
    operation.stderr ? `\nStderr:\n${operation.stderr}` : null,
    operation.stdout ? `\nStdout:\n${operation.stdout}` : null,
  ]
    .filter(Boolean)
    .join("\n");
  error.followUp = operationFollowUpCopy(operation) ?? undefined;
  return error;
}

export function OperationFailureToasts() {
  const { data: operations, isFetched } = useOperations();
  const showError = useToasts().showError;
  const setOperationDrawerOpen = useUIStore((state) => state.setOperationDrawerOpen);
  const initialized = useRef(false);
  const previousStatuses = useRef(new Map<string, OperationStatus>());
  const notifiedFailures = useRef(new Set<string>());

  useEffect(() => {
    if (!isFetched || !operations) return;

    if (!initialized.current) {
      previousStatuses.current = new Map(
        operations.map((operation) => [operation.id, operation.status]),
      );
      initialized.current = true;
      return;
    }

    for (const operation of operations) {
      const previousStatus = previousStatuses.current.get(operation.id);
      const newlyFailed =
        operation.status === "failed" &&
        (previousStatus === undefined ||
          previousStatus === "queued" ||
          previousStatus === "running") &&
        !notifiedFailures.current.has(operation.id);

      if (newlyFailed) {
        notifiedFailures.current.add(operation.id);
        showError(`${operation.label} failed`, operationFailureError(operation), {
          label: "Open operations",
          onClick: () => setOperationDrawerOpen(true),
        });
      }

      previousStatuses.current.set(operation.id, operation.status);
    }
  }, [isFetched, operations, setOperationDrawerOpen, showError]);

  return null;
}
