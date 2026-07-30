import { GitFork } from "lucide-react";
import { cx } from "../../design-system/primitives";

export function WorktreeVisibilityToggle({
  count,
  visible,
  onChange,
  className,
}: {
  count: number;
  visible: boolean;
  onChange: (visible: boolean) => void;
  className?: string;
}) {
  if (count === 0) return null;

  return (
    <button
      type="button"
      className={cx("worktree-visibility-toggle", !visible && "is-filtered", className)}
      aria-label={visible ? "Hide linked worktrees" : "Show linked worktrees"}
      aria-pressed={visible}
      onClick={() => onChange(!visible)}
    >
      <GitFork size={12} aria-hidden="true" />
      <span>Worktrees</span>
      <strong>{count}</strong>
    </button>
  );
}
