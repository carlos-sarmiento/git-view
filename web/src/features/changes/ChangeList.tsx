import {
  ChevronDown,
  ChevronRight,
  File,
  FilePlus2,
  Folder,
  FolderOpen,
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
import { useMemo, useState } from "react";
import type { FileChange } from "../../api/types";
import { fileStatusCode, fileStatusLabel } from "../../app/format";
import { useUIStore } from "../../app/store";
import {
  ActionError,
  BlockingLoadingState,
  IconButton,
  SegmentedControl,
  cx,
} from "../../design-system/primitives";

type ChangeScope = "files" | "folders" | "all";

function ChangeRow({
  change,
  baseline,
  onAction,
  depth = 0,
  treeMode = false,
  disabled = false,
}: {
  change: FileChange;
  baseline: "staged" | "unstaged";
  onAction: (kind: string, path: string, scope: ChangeScope) => void;
  depth?: number;
  treeMode?: boolean;
  disabled?: boolean;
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
      style={treeMode ? { paddingLeft: 12 + depth * 16 } : undefined}
    >
      <button type="button" className="change-row__select" aria-pressed={selected} onClick={select}>
        <File size={14} aria-hidden="true" />
        <span className="change-row__path">
          <strong>{filename}</strong>
          {!treeMode && <small>{segments.join("/")}</small>}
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
      </button>
      <span className="change-row__actions">
        {baseline === "staged" ? (
          <IconButton
            icon={Minus}
            label={`Unstage ${change.path}`}
            disabled={disabled}
            onClick={() => onAction("unstage", change.path, "files")}
          />
        ) : (
          <IconButton
            icon={Plus}
            label={`Stage ${change.path}`}
            disabled={disabled}
            onClick={() => onAction("stage", change.path, "files")}
          />
        )}
        {folder && (
          <IconButton
            icon={baseline === "staged" ? FolderMinus : FolderPlus}
            label={`${baseline === "staged" ? "Unstage" : "Stage"} folder ${folder}`}
            disabled={disabled}
            onClick={() => onAction(baseline === "staged" ? "unstage" : "stage", folder, "folders")}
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
            disabled={disabled}
            onClick={() => onAction("discard", change.path, "files")}
          />
        )}
      </span>
    </div>
  );
}

export interface ChangeTreeDirectory {
  name: string;
  path: string;
  directories: ChangeTreeDirectory[];
  files: FileChange[];
}

function buildChangeTree(changes: FileChange[]) {
  const roots: ChangeTreeDirectory[] = [];
  const rootFiles: FileChange[] = [];
  const byPath = new Map<string, ChangeTreeDirectory>();

  const ensureDirectory = (path: string) => {
    const existing = byPath.get(path);
    if (existing) return existing;
    const segments = path.split("/");
    const name = segments.pop() ?? path;
    const parentPath = segments.join("/");
    const directory: ChangeTreeDirectory = { name, path, directories: [], files: [] };
    byPath.set(path, directory);
    if (parentPath) ensureDirectory(parentPath).directories.push(directory);
    else roots.push(directory);
    return directory;
  };

  for (const change of changes) {
    const segments = change.path.split("/");
    segments.pop();
    const parentPath = segments.join("/");
    if (parentPath) ensureDirectory(parentPath).files.push(change);
    else rootFiles.push(change);
  }

  const sortDirectories = (directories: ChangeTreeDirectory[]) => {
    directories.sort((left, right) => left.name.localeCompare(right.name));
    directories.forEach((directory) => {
      directory.files.sort((left, right) => left.path.localeCompare(right.path));
      sortDirectories(directory.directories);
    });
  };
  sortDirectories(roots);
  rootFiles.sort((left, right) => left.path.localeCompare(right.path));
  return { directories: roots, files: rootFiles };
}

function compactChangeDirectory(directory: ChangeTreeDirectory) {
  const names = [directory.name];
  let current = directory;
  while (current.files.length === 0 && current.directories.length === 1) {
    current = current.directories[0];
    names.push(current.name);
  }
  return { label: names.join(" / "), directory: current };
}

function ChangeDirectory({
  directory,
  depth,
  baseline,
  onAction,
  disabled,
}: {
  directory: ChangeTreeDirectory;
  depth: number;
  baseline: "staged" | "unstaged";
  onAction: (kind: string, path?: string, scope?: ChangeScope) => void;
  disabled: boolean;
}) {
  const [open, setOpen] = useState(true);
  const compacted = compactChangeDirectory(directory);
  return (
    <section className="change-tree-directory" aria-label={`Folder ${compacted.label}`}>
      <button
        type="button"
        className="change-tree-directory__row"
        style={{ paddingLeft: 10 + depth * 16 }}
        aria-expanded={open}
        title={`${open ? "Collapse" : "Expand"} ${compacted.label}`}
        onClick={() => setOpen((value) => !value)}
      >
        {open ? <ChevronDown size={13} /> : <ChevronRight size={13} />}
        {open ? <FolderOpen size={14} /> : <Folder size={14} />}
        <span>{compacted.label}</span>
        <small>{compacted.directory.files.length + compacted.directory.directories.length}</small>
      </button>
      {open && (
        <div>
          {compacted.directory.files.map((change) => (
            <ChangeRow
              key={`${baseline}-${change.path}`}
              change={change}
              baseline={baseline}
              depth={depth + 1}
              treeMode
              disabled={disabled}
              onAction={(kind, path, scope) => onAction(kind, path, scope)}
            />
          ))}
          {compacted.directory.directories.map((child) => (
            <ChangeDirectory
              key={child.path}
              directory={child}
              depth={depth + 1}
              baseline={baseline}
              onAction={onAction}
              disabled={disabled}
            />
          ))}
        </div>
      )}
    </section>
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
  disabled,
}: {
  title: string;
  count: number;
  tone: string;
  changes: FileChange[];
  baseline: "staged" | "unstaged";
  actionLabel: string;
  onAction: (kind: string, path?: string, scope?: ChangeScope) => void;
  layout: "tree" | "flat";
  disabled: boolean;
}) {
  const [open, setOpen] = useState(true);
  const tree = useMemo(() => buildChangeTree(changes), [changes]);

  const rows = (items: FileChange[]) =>
    items.map((change) => (
      <ChangeRow
        key={`${baseline}-${change.path}`}
        change={change}
        baseline={baseline}
        disabled={disabled}
        onAction={(kind, path, scope) => onAction(kind, path, scope)}
      />
    ));

  return (
    <section className={cx("change-group", `is-${tone}`)}>
      <header>
        <button
          type="button"
          aria-label={`${open ? "Collapse" : "Expand"} ${title}`}
          title={`${open ? "Collapse" : "Expand"} ${title}`}
          aria-expanded={open}
          onClick={() => setOpen((value) => !value)}
        >
          {open ? <ChevronDown size={14} /> : <ChevronRight size={14} />}
        </button>
        <strong>{title}</strong>
        <span>{count}</span>
        <button
          type="button"
          className="group-action"
          disabled={disabled}
          onClick={() => onAction(baseline === "staged" ? "unstage" : "stage", undefined, "all")}
        >
          {actionLabel}
        </button>
      </header>
      {open && (
        <div>
          {layout === "flat" ? (
            rows(changes)
          ) : (
            <>
              {tree.files.map((change) => (
                <ChangeRow
                  key={`${baseline}-${change.path}`}
                  change={change}
                  baseline={baseline}
                  treeMode
                  disabled={disabled}
                  onAction={(kind, path, scope) => onAction(kind, path, scope)}
                />
              ))}
              {tree.directories.map((directory) => (
                <ChangeDirectory
                  key={directory.path}
                  directory={directory}
                  depth={0}
                  baseline={baseline}
                  onAction={onAction}
                  disabled={disabled}
                />
              ))}
            </>
          )}
        </div>
      )}
    </section>
  );
}

export function ChangeList({
  files,
  loading = false,
  statusError,
  retryingStatus = false,
  onRetryStatus,
  onAction,
  error,
  pendingAction,
}: {
  files: FileChange[];
  loading?: boolean;
  statusError?: Error | null;
  retryingStatus?: boolean;
  onRetryStatus?: () => void;
  onAction: (kind: string, path?: string, scope?: ChangeScope) => void;
  error?: Error | null;
  pendingAction?: string | null;
}) {
  const { changeListMode, setChangeListMode } = useUIStore();
  const staged = files.filter((file) => file.staged);
  const unstaged = files.filter((file) => file.unstaged);
  const conflicts = unstaged.filter((file) => file.status === "conflicted");

  if (loading) {
    return (
      <section
        className="change-list change-list--loading"
        aria-label="Changed files"
        aria-busy="true"
      >
        <BlockingLoadingState label="Loading pending changes" />
      </section>
    );
  }

  return (
    <section className="change-list" aria-label="Changed files">
      <header className="change-list__toolbar">
        <span>
          <strong>Working copy</strong>
          <small>
            {pendingAction
              ? `${pendingAction.replaceAll("-", " ")} in progress…`
              : `${files.length} paths`}
          </small>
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
      {statusError && (
        <div className="operation-state-banner" role="alert">
          <ShieldAlert size={15} aria-hidden="true" />
          <span>
            <strong>Pending changes could not be loaded</strong>
            <small>{statusError.message}</small>
          </span>
          <button
            type="button"
            aria-label="Retry loading pending changes"
            aria-busy={retryingStatus || undefined}
            disabled={retryingStatus}
            onClick={onRetryStatus}
          >
            {retryingStatus ? "Retrying…" : "Retry"}
          </button>
        </div>
      )}
      <ActionError error={error ?? null} title="Git action could not be queued" />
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
          disabled={Boolean(pendingAction)}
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
          disabled={Boolean(pendingAction)}
        />
      )}
      {!files.length && !statusError && (
        <div className="changes-clean">
          <FilePlus2 size={22} />
          <strong>Working tree clean</strong>
          <span>There are no staged or unstaged changes.</span>
        </div>
      )}
    </section>
  );
}
