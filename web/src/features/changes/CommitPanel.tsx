import {
  Check,
  ChevronDown,
  ChevronUp,
  CircleAlert,
  GitCommitHorizontal,
  History,
  Sparkles,
} from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { useCommit, useCommits, useOperations, useRunOperation } from "../../api/queries";
import { ActionError, ButtonSpinner, Pill, cx } from "../../design-system/primitives";
import {
  operationMatchesAction,
  repositoryOperationsInFlight,
} from "../operations/operationActivity";

export function CommitPanel({
  repositoryId,
  stagedCount,
  publishedLikely = false,
  collapsed = false,
  onCollapse,
  onExpand,
}: {
  repositoryId: string;
  stagedCount: number;
  publishedLikely?: boolean;
  collapsed?: boolean;
  onCollapse?: () => void;
  onExpand?: () => void;
}) {
  const [summary, setSummary] = useState("");
  const [body, setBody] = useState("");
  const [mode, setMode] = useState<"staged" | "all-tracked" | "amend">("staged");
  const [acknowledgePublishedAmend, setAcknowledgePublishedAmend] = useState(false);
  const operation = useRunOperation(repositoryId);
  const { data: operations = [] } = useOperations();
  const commits = useCommits(repositoryId);
  const latestCommit = commits.data?.pages[0]?.items[0];
  const { data: latestDetail } = useCommit(repositoryId, latestCommit?.sha ?? null);
  const amendPrefilledRef = useRef(false);

  const applyLatestMessage = () => {
    const message = latestDetail?.message ?? latestCommit?.message;
    if (!message) return;
    setSummary(message);
    setBody(latestDetail?.body ?? "");
  };

  // Amending reuses the previous commit's message. Prefill it once when the
  // user switches into amend mode, but only while the fields are untouched so
  // an in-progress draft is never clobbered.
  useEffect(() => {
    if (mode !== "amend") {
      amendPrefilledRef.current = false;
      return;
    }
    if (amendPrefilledRef.current) return;
    const message = latestDetail?.message ?? latestCommit?.message;
    if (!message) return;
    if (summary.trim() === "" && body.trim() === "") {
      setSummary(message);
      setBody(latestDetail?.body ?? "");
    }
    amendPrefilledRef.current = true;
  }, [mode, latestCommit, latestDetail, summary, body]);
  const commitPending =
    operation.isPending ||
    repositoryOperationsInFlight(operations, repositoryId).some((activeOperation) =>
      operationMatchesAction(activeOperation.kind, "commits"),
    );
  const canCommit =
    summary.trim().length > 0 &&
    (stagedCount > 0 || mode === "all-tracked" || mode === "amend") &&
    (mode !== "amend" || !publishedLikely || acknowledgePublishedAmend);

  const submit = () => {
    if (!canCommit || commitPending) return;
    operation.mutate(
      {
        operation: "commits",
        body: {
          summary: summary.trim(),
          body: body.trim(),
          mode,
          acknowledgePublishedAmend,
        },
      },
      {
        onSuccess: () => {
          setSummary("");
          setBody("");
          setAcknowledgePublishedAmend(false);
        },
      },
    );
  };

  if (collapsed) {
    const stagedLabel = `${stagedCount} staged file${stagedCount === 1 ? "" : "s"}`;
    return (
      <section className="commit-panel-rail" aria-label="Collapsed commit composer">
        <button
          type="button"
          aria-label={`Expand create commit panel, ${stagedLabel}`}
          aria-expanded="false"
          title="Expand create commit panel"
          onClick={onExpand}
        >
          <span className="commit-panel-rail__icon" aria-hidden="true">
            <ChevronDown size={13} />
            <GitCommitHorizontal size={16} />
          </span>
          <strong>Create commit</strong>
          <span className="commit-panel-rail__count" aria-hidden="true">
            {stagedCount}
          </span>
          <small aria-hidden="true">staged</small>
        </button>
      </section>
    );
  }

  return (
    <section className="commit-panel" aria-label="Commit composer">
      <header>
        <span>
          <GitCommitHorizontal size={15} />
          <strong>Create commit</strong>
        </span>
        <span className="commit-panel__header-actions">
          <button
            type="button"
            aria-label="Reuse latest commit message"
            title="Reuse latest commit message"
            disabled={!latestCommit}
            onClick={applyLatestMessage}
          >
            <History size={14} />
          </button>
          {onCollapse && (
            <button
              type="button"
              aria-label="Collapse create commit panel"
              title="Collapse create commit panel"
              aria-expanded="true"
              onClick={onCollapse}
            >
              <ChevronUp size={14} />
            </button>
          )}
        </span>
      </header>
      <div className="commit-panel__mode">
        <button
          type="button"
          className={cx(mode === "staged" && "is-active")}
          onClick={() => {
            setMode("staged");
            setAcknowledgePublishedAmend(false);
          }}
        >
          <Check size={13} />
          Staged <Pill>{stagedCount}</Pill>
        </button>
        <button
          type="button"
          className={cx(mode === "all-tracked" && "is-active")}
          onClick={() => {
            setMode("all-tracked");
            setAcknowledgePublishedAmend(false);
          }}
        >
          All tracked
        </button>
        <button
          type="button"
          className={cx(mode === "amend" && "is-active")}
          onClick={() => {
            setMode("amend");
            setAcknowledgePublishedAmend(false);
          }}
        >
          Amend
        </button>
      </div>
      {mode === "amend" && (
        <div className="amend-warning">
          <CircleAlert size={14} />
          <span>
            <strong>
              {publishedLikely ? "Latest commit appears published" : "Rewrites the latest commit"}
            </strong>
            <small>
              {publishedLikely
                ? "Amending will rewrite history already present on the upstream branch."
                : "Confirm the commit has not been shared before amending."}
            </small>
          </span>
        </div>
      )}
      {mode === "amend" && publishedLikely && (
        <label className="amend-acknowledgement">
          <input
            type="checkbox"
            checked={acknowledgePublishedAmend}
            onChange={(event) => setAcknowledgePublishedAmend(event.target.checked)}
          />
          <span>I understand this rewrites a commit that appears published.</span>
        </label>
      )}
      <ActionError error={operation.error} title="Commit could not be queued" />
      <label className="commit-field commit-field--summary">
        <span>
          Summary <small>{summary.length}/72</small>
        </span>
        <input
          value={summary}
          maxLength={120}
          onChange={(event) => setSummary(event.target.value)}
          placeholder="Describe the change in imperative mood"
        />
      </label>
      <details className="commit-description">
        <summary>
          Description <small>optional</small>
        </summary>
        <label className="commit-field commit-field--body">
          <span>
            Description <small>optional</small>
          </span>
          <textarea
            aria-label="Description"
            rows={2}
            value={body}
            onChange={(event) => setBody(event.target.value)}
            placeholder="Why was this change necessary?"
          />
        </label>
      </details>
      <div className="commit-panel__footer">
        <span>
          {mode === "staged"
            ? `${stagedCount} staged file${stagedCount === 1 ? "" : "s"}`
            : mode === "all-tracked"
              ? "Stages tracked changes first"
              : "Reuses the current index"}
        </span>
        <div className="split-commit">
          <button
            type="button"
            aria-busy={commitPending || undefined}
            disabled={!canCommit || commitPending}
            onClick={submit}
          >
            {commitPending && <ButtonSpinner />}
            {commitPending
              ? mode === "amend"
                ? "Amending…"
                : "Committing…"
              : mode === "amend"
                ? "Amend commit"
                : "Commit"}
          </button>
        </div>
      </div>
      {!stagedCount && mode === "staged" && (
        <p className="commit-hint">
          <Sparkles size={13} />
          Stage at least one file, or explicitly choose All tracked.
        </p>
      )}
    </section>
  );
}
