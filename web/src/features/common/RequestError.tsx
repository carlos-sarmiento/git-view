import { CircleAlert, ServerCrash, ServerOff, ShieldAlert, TimerOff, WifiOff } from "lucide-react";
import type { LucideIcon } from "lucide-react";
import { describeRequestFailure } from "../../api/client";
import type { RequestFailureKind } from "../../api/client";
import { relativeTime } from "../../app/format";
import { ButtonSpinner, EmptyState, cx } from "../../design-system/primitives";

const failureIcons: Record<RequestFailureKind, LucideIcon> = {
  offline: WifiOff,
  unreachable: ServerOff,
  timeout: TimerOff,
  auth: ShieldAlert,
  rejected: CircleAlert,
  server: ServerCrash,
  unknown: CircleAlert,
};

interface RetryProps {
  onRetry: () => void;
  retrying?: boolean;
  retryLabel: string;
}

function RetryButton({ onRetry, retrying = false, retryLabel }: RetryProps) {
  return (
    <button
      type="button"
      className="request-error-retry"
      aria-label={retryLabel}
      aria-busy={retrying || undefined}
      disabled={retrying}
      onClick={onRetry}
    >
      {retrying && <ButtonSpinner size={13} />}
      {retrying ? "Retrying…" : "Retry"}
    </button>
  );
}

// Blocking state for a query that failed before any data arrived. It replaces
// the empty view so a failed load never reads as "nothing here".
export function RequestErrorState({
  error,
  subject,
  compact = false,
  ...retry
}: RetryProps & { error: unknown; subject: string; compact?: boolean }) {
  const failure = describeRequestFailure(error);
  return (
    <EmptyState
      icon={failureIcons[failure.kind]}
      tone="danger"
      compact={compact}
      role="alert"
      title={failure.title}
      detail={`${subject} could not be loaded. ${failure.detail}`}
      action={<RetryButton {...retry} />}
    />
  );
}

// Non-blocking indicator for a refresh that failed while earlier data is still
// on screen: the data stays visible and is labelled as possibly stale. Pass
// `title` to reuse it inline where a secondary resource never loaded.
export function RequestErrorBanner({
  error,
  subject,
  title = `${subject} could not be refreshed`,
  updatedAt,
  className,
  ...retry
}: RetryProps & {
  error: unknown;
  subject: string;
  title?: string;
  updatedAt?: number;
  className?: string;
}) {
  const failure = describeRequestFailure(error);
  const Icon = failureIcons[failure.kind];
  return (
    <div className={cx("request-error-banner", className)} role="status">
      <Icon size={15} aria-hidden="true" />
      <span>
        <strong>{title}</strong>
        <small title={failure.detail}>
          {failure.title}
          {updatedAt
            ? ` · showing data from ${relativeTime(new Date(updatedAt).toISOString())}`
            : ""}
        </small>
      </span>
      <RetryButton {...retry} />
    </div>
  );
}
