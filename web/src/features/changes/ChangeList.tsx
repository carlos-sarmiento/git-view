import {
  ChevronDown,
  ChevronRight,
  File,
  FilePlus2,
  Folder,
  FolderMinus,
  FolderPlus,
  FolderTree,
  List,
  Minus,
  Plus,
  RotateCcw,
  ShieldAlert,
  Trash2,
} from "lucide-react";
import type { FileChange } from "../../api/types";
import { fileStatusCode, fileStatusLabel } from "../../app/format";
import { useUIStore } from "../../app/store";
import { IconButton, SegmentedControl, cx } from "../../design-system/primitives";

type ChangeScope = "files" | "folders" | "all";

function ChangeRow({
  change,
  baseline,
  onAction,
}: {
  change: FileChange;
  baseline: "staged" | "unstaged";
  onAction: (kind: string, path: string, scope: ChangeScope) => void;
}) {
  const { selectedPath, selectedBaseline, selectPath } = useUIStore();
  const segments = change.path.split("/");
  const filename = segments.pop();
  const folder = segments.join("/");
  const selected = selectedPath === change.path && selectedBaseline === baseline;
  const select = () => selectPath(change.path, baseline);
  return (
    <div
      className={cx("change-row", selected && "is-selected")}
      role="button"
      tabIndex={0}
      onClick={select}
      onKeyDown={(event) => {
        if (event.key === "Enter" || event.key === " ") {
          event.preventDefault();
          select();
        }
      }}
    >
      <File size={14} aria-hidden="true" />
      <span className="change-row__path">
        <strong>{filename}</strong>
        <small>{segments.join("/")}</small>
      </span>
      <span className="change-row__stats">
        {change.additions !== undefined && <span className="additions">+{change.additions}</span>}
        {change.deletions !== undefined && <span className="deletions">−{change.deletions}</span>}
      </span>
      <span
        className={cx("file-status", `is-${change.status}`)}
        title={fileStatusLabel[change.status]}
        aria-label={fileStatusLabel[change.status]}
      >
        {fileStatusCode[change.status]}
      </span>
      <span className="change-row__actions">
        {baseline === "staged" ? (
          <IconButton
            icon={Minus}
            label={`Unstage ${change.path}`}
            onClick={(event) => {
              event.stopPropagation();
              onAction("unstage", change.path, "files");
            }}
          />
        ) : (
          <IconButton
            icon={Plus}
            label={`Stage ${change.path}`}
            onClick={(event) => {
              event.stopPropagation();
              onAction("stage", change.path, "files");
            }}
          />
        )}
        {folder && (
          <IconButton
            icon={baseline === "staged" ? FolderMinus : FolderPlus}
            label={`${baseline === "staged" ? "Unstage" : "Stage"} folder ${folder}`}
            onClick={(event) => {
              event.stopPropagation();
              onAction(baseline === "staged" ? "unstage" : "stage", folder, "folders");
            }}
          />
        )}
        {baseline === "unstaged" && (
          <IconButton
            icon={change.status === "untracked" ? Trash2 : RotateCcw}
            label={
              change.status === "untracked"
                ? `Delete untracked path ${change.path}`
                : `Discard working-tree changes in ${change.path}`
            }
            onClick={(event) => {
              event.stopPropagation();
              onAction("discard", change.path, "files");
            }}
          />
        )}
      </span>
    </div>
  );
}

function ChangeGroup({
  title,
  count,
  tone,
  changes,
  baseline,
  actionLabel,
  onAction,
  layout,
}: {
  title: string;
  count: number;
  tone: string;
  changes: FileChange[];
  baseline: "staged" | "unstaged";
  actionLabel: string;
  onAction: (kind: string, path?: string, scope?: ChangeScope) => void;
  layout: "tree" | "flat";
}) {
  const directoryGroups = Array.from(
    changes.reduce((groups, change) => {
      const segments = change.path.split("/");
      segments.pop();
      const directory = segments.join("/") || "Repository root";
      const existing = groups.get(directory) ?? [];
      existing.push(change);
      groups.set(directory, existing);
      return groups;
    }, new Map<string, FileChange[]>()),
  ).sort(([left], [right]) => left.localeCompare(right));

  const rows = (items: FileChange[]) =>
    items.map((change) => (
      <ChangeRow
        key={`${baseline}-${change.path}`}
        change={change}
        baseline={baseline}
        onAction={(kind, path, scope) => onAction(kind, path, scope)}
      />
    ));

  return (
    <section className={cx("change-group", `is-${tone}`)}>
      <header>
        <button type="button" aria-label={`Collapse ${title}`}>
          <ChevronDown size={14} />
        </button>
        <strong>{title}</strong>
        <span>{count}</span>
        <button
          type="button"
          className="group-action"
          onClick={() => onAction(baseline === "staged" ? "unstage" : "stage", undefined, "all")}
        >
          {actionLabel}
        </button>
      </header>
      <div>
        {layout === "flat"
          ? rows(changes)
          : directoryGroups.map(([directory, items]) => (
              <section
                className="change-directory-group"
                aria-label={`Folder ${directory}`}
                key={`${baseline}-${directory}`}
              >
                <header>
                  <Folder size={12} />
                  <span>{directory}</span>
                  <small>{items.length}</small>
                </header>
                {rows(items)}
              </section>
            ))}
      </div>
    </section>
  );
}

export function ChangeList({
  files,
  onAction,
  error,
}: {
  files: FileChange[];
  onAction: (kind: string, path?: string, scope?: ChangeScope) => void;
  error?: Error | null;
}) {
  const { changeListMode, setChangeListMode } = useUIStore();
  const staged = files.filter((file) => file.staged);
  const unstaged = files.filter((file) => file.unstaged);
  const conflicts = unstaged.filter((file) => file.status === "conflicted");

  return (
    <section className="change-list" aria-label="Changed files">
      <header className="change-list__toolbar">
        <span>
          <strong>Working copy</strong>
          <small>{files.length} paths</small>
        </span>
        <SegmentedControl
          value={changeListMode}
          onChange={setChangeListMode}
          label="Changed file layout"
          options={[
            { value: "tree", label: "Tree", icon: FolderTree },
            { value: "flat", label: "Flat", icon: List },
          ]}
        />
      </header>
      {error && (
        <div className="change-action-error" role="alert">
          <strong>Git action could not be queued</strong>
          <span>{error.message}</span>
        </div>
      )}
      {conflicts.length > 0 && (
        <div className="operation-state-banner">
          <ShieldAlert size={15} />
          <span>
            <strong>Conflicts require attention</strong>
            <small>Resolve externally, then stage the result.</small>
          </span>
          <ChevronRight size={14} />
        </div>
      )}
      {staged.length > 0 && (
        <ChangeGroup
          title="Staged changes"
          count={staged.length}
          tone="staged"
          changes={staged}
          baseline="staged"
          actionLabel="Unstage all"
          onAction={onAction}
          layout={changeListMode}
        />
      )}
      {unstaged.length > 0 && (
        <ChangeGroup
          title="Unstaged changes"
          count={unstaged.length}
          tone="unstaged"
          changes={unstaged}
          baseline="unstaged"
          actionLabel="Stage all"
          onAction={onAction}
          layout={changeListMode}
        />
      )}
      {!files.length && (
        <div className="changes-clean">
          <FilePlus2 size={22} />
          <strong>Working tree clean</strong>
          <span>There are no staged or unstaged changes.</span>
        </div>
      )}
    </section>
  );
}
