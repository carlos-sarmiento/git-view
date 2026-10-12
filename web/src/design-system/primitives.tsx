import { useEffect, useId, useRef } from "react";
import type { ButtonHTMLAttributes, ReactNode } from "react";
import { LoaderCircle } from "lucide-react";
import type { LucideIcon } from "lucide-react";
import { useToasts } from "./toasts";

const focusableSelector = [
  "a[href]",
  "button:not([disabled])",
  "textarea:not([disabled])",
  "input:not([disabled])",
  "select:not([disabled])",
  '[tabindex]:not([tabindex="-1"])',
].join(", ");

// Moves focus into `container` while `active`, keeps Tab/Shift+Tab cycling within
// it, and restores focus to the previously focused element on close.
function useFocusTrap<T extends HTMLElement>(active: boolean) {
  const containerRef = useRef<T>(null);
  useEffect(() => {
    if (!active) return;
    const container = containerRef.current;
    if (!container) return;
    const previouslyFocused = document.activeElement as HTMLElement | null;

    const focusables = () => Array.from(container.querySelectorAll<HTMLElement>(focusableSelector));
    (focusables()[0] ?? container).focus();

    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key !== "Tab") return;
      const elements = focusables();
      if (elements.length === 0) {
        event.preventDefault();
        container.focus();
        return;
      }
      const first = elements[0];
      const last = elements[elements.length - 1];
      const activeElement = document.activeElement;
      if (event.shiftKey && (activeElement === first || activeElement === container)) {
        event.preventDefault();
        last.focus();
      } else if (!event.shiftKey && activeElement === last) {
        event.preventDefault();
        first.focus();
      }
    };
    document.addEventListener("keydown", onKeyDown, true);
    return () => {
      document.removeEventListener("keydown", onKeyDown, true);
      previouslyFocused?.focus?.();
    };
  }, [active]);
  return containerRef;
}

// Shared only inside this leaf design-system module; safe for component refresh boundaries.
// eslint-disable-next-line react-refresh/only-export-components
export function cx(...values: Array<string | false | null | undefined>) {
  return values.filter(Boolean).join(" ");
}

interface IconButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  icon: LucideIcon;
  label: string;
  active?: boolean;
  badge?: string | number;
  pending?: boolean;
  pendingLabel?: string;
}

export function IconButton({
  icon: Icon,
  label,
  active,
  badge,
  pending = false,
  pendingLabel,
  className,
  disabled,
  ...props
}: IconButtonProps) {
  return (
    <button
      type="button"
      className={cx("icon-button", active && "is-active", pending && "is-pending", className)}
      aria-label={pending ? (pendingLabel ?? label) : label}
      aria-busy={pending || undefined}
      title={pending ? (pendingLabel ?? label) : label}
      disabled={disabled || pending}
      {...props}
    >
      {pending ? (
        <ButtonSpinner size={16} />
      ) : (
        <Icon aria-hidden="true" size={16} strokeWidth={1.8} />
      )}
      {badge !== undefined && <span className="icon-button__badge">{badge}</span>}
    </button>
  );
}

export function ButtonSpinner({ size = 14 }: { size?: number }) {
  return (
    <LoaderCircle className="button-spinner" size={size} strokeWidth={2.2} aria-hidden="true" />
  );
}

export function ContentLoadingState({
  label,
  detail,
  className,
}: {
  label: string;
  detail?: string;
  className?: string;
}) {
  return (
    <div
      className={cx("content-loading-state", className)}
      role="status"
      aria-live="polite"
      aria-label={label}
    >
      <span className="content-loading-state__indicator" aria-hidden="true">
        <ButtonSpinner size={20} />
      </span>
      <span className="content-loading-state__copy">
        <strong>{label}</strong>
        {detail && <small>{detail}</small>}
      </span>
    </div>
  );
}

export function BlockingLoadingState({ label, className }: { label: string; className?: string }) {
  return (
    <div
      className={cx("blocking-loading-state", className)}
      role="status"
      aria-live="polite"
      aria-label={label}
    >
      <span className="blocking-loading-state__indicator" aria-hidden="true">
        <ButtonSpinner size={18} />
      </span>
      <strong className="blocking-loading-state__label">Loading</strong>
    </div>
  );
}

export function StatusPip({
  tone,
  label,
}: {
  tone: "clean" | "dirty" | "attention" | "stale" | "running";
  label: string;
}) {
  return (
    <span className={cx("status-pip", `status-pip--${tone}`)}>
      <span className="status-pip__dot" aria-hidden="true" />
      {label}
    </span>
  );
}

export function Pill({
  children,
  tone = "neutral",
  className,
}: {
  children: ReactNode;
  tone?: string;
  className?: string;
}) {
  return <span className={cx("pill", `pill--${tone}`, className)}>{children}</span>;
}

export function SegmentedControl<T extends string>({
  value,
  options,
  onChange,
  label,
}: {
  value: T;
  options: Array<{ value: T; label: string; icon?: LucideIcon }>;
  onChange: (value: T) => void;
  label: string;
}) {
  return (
    <div className="segmented-control" role="group" aria-label={label}>
      {options.map((option) => {
        const Icon = option.icon;
        return (
          <button
            key={option.value}
            type="button"
            className={cx("segmented-control__button", value === option.value && "is-active")}
            aria-label={option.label}
            aria-pressed={value === option.value}
            onClick={() => onChange(option.value)}
          >
            {Icon && <Icon size={14} aria-hidden="true" />}
            <span>{option.label}</span>
          </button>
        );
      })}
    </div>
  );
}

export function Skeleton({ className }: { className?: string }) {
  return <span className={cx("skeleton", className)} aria-hidden="true" />;
}

export function EmptyState({
  icon: Icon,
  title,
  detail,
  action,
  tone,
  compact = false,
  role,
}: {
  icon: LucideIcon;
  title: string;
  detail: string;
  action?: ReactNode;
  tone?: "danger";
  compact?: boolean;
  role?: "alert" | "status";
}) {
  return (
    <div
      className={cx(
        "empty-state",
        tone && `empty-state--${tone}`,
        compact && "empty-state--compact",
      )}
      role={role}
    >
      <span className="empty-state__icon">
        <Icon size={24} />
      </span>
      <h3>{title}</h3>
      <p>{detail}</p>
      {action}
    </div>
  );
}

export function GitViewerMark() {
  return (
    <svg className="gitviewer-mark" viewBox="0 0 40 40" role="img" aria-label="GitViewer">
      <path d="M9 8v12c0 7 4 12 11 12s11-5 11-12V8" />
      <circle cx="9" cy="8" r="3" />
      <circle cx="31" cy="8" r="3" />
      <circle cx="20" cy="21" r="3" />
      <path d="M20 18V8" />
    </svg>
  );
}

export function ActionError({
  error,
  title = "Action could not be queued",
}: {
  error: Error | null;
  title?: string;
}) {
  const { showError } = useToasts();
  const shownError = useRef<Error | null>(null);
  useEffect(() => {
    if (error && shownError.current !== error) {
      shownError.current = error;
      showError(title, error);
    }
    if (!error) shownError.current = null;
  }, [error, showError, title]);
  return null;
}

export function DialogFrame({
  open,
  title,
  eyebrow,
  children,
  footer,
  onClose,
  className,
}: {
  open: boolean;
  title: string;
  eyebrow?: string;
  children: ReactNode;
  footer: ReactNode;
  onClose: () => void;
  className?: string;
}) {
  const titleId = useId();
  const dialogRef = useFocusTrap<HTMLElement>(open);
  useEffect(() => {
    if (!open) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") onClose();
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [open, onClose]);

  if (!open) return null;
  return (
    <div
      className="dialog-backdrop"
      role="presentation"
      onMouseDown={(event) => {
        if (event.target === event.currentTarget) onClose();
      }}
    >
      <section
        ref={dialogRef}
        tabIndex={-1}
        className={cx("dialog-frame", className)}
        role="dialog"
        aria-modal="true"
        aria-labelledby={titleId}
      >
        <header>
          {eyebrow && <span className="eyebrow">{eyebrow}</span>}
          <h2 id={titleId}>{title}</h2>
        </header>
        <div className="dialog-frame__body">{children}</div>
        <footer>{footer}</footer>
      </section>
    </div>
  );
}
