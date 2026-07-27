import { useQueryClient } from "@tanstack/react-query";
import {
  ArrowDownToLine,
  ArrowUpFromLine,
  Check,
  ChevronDown,
  Copy,
  GitBranch,
  GitFork,
  Home,
  LoaderCircle,
  Pin,
  PinOff,
  Plus,
  RefreshCw,
  RotateCw,
  ScanSearch,
  Settings2,
  Waypoints,
} from "lucide-react";
import { useMemo, useState } from "react";
import {
  queryKeys,
  useBranches,
  useRepository,
  useRescan,
  useRunOperation,
  useUpdateRepositoryMetadata,
} from "../../api/queries";
import { useUIStore } from "../../app/store";
import { repositoryDisplayName } from "../../app/format";
import { ActionError, DialogFrame, IconButton, Pill, cx } from "../../design-system/primitives";
import { RepositorySwitcherDialog } from "./RepositorySwitcherDialog";

export function RepositoryHeader({ repositoryId }: { repositoryId: string }) {
  const queryClient = useQueryClient();
  const { data: repository } = useRepository(repositoryId);
  const { data: branchData } = useBranches(repositoryId);
  const branches = useMemo(() => branchData?.items ?? [], [branchData?.items]);
  const operation = useRunOperation(repositoryId);
  const updateMetadata = useUpdateRepositoryMetadata(repositoryId);
  const rescan = useRescan();
  const { selectRepository } = useUIStore();
  const [branchMenuOpen, setBranchMenuOpen] = useState(false);
  const [pullMenuOpen, setPullMenuOpen] = useState(false);
  const [syncMenuOpen, setSyncMenuOpen] = useState(false);
  const [branchDialogOpen, setBranchDialogOpen] = useState(false);
  const [publishDialogOpen, setPublishDialogOpen] = useState(false);
  const [metadataDialogOpen, setMetadataDialogOpen] = useState(false);
  const [repositorySwitcherOpen, setRepositorySwitcherOpen] = useState(false);
  const [newBranchName, setNewBranchName] = useState("");
  const [branchSource, setBranchSource] = useState("");
  const [checkoutNewBranch, setCheckoutNewBranch] = useState(true);
  const [publishRemote, setPublishRemote] = useState("");
  const [alias, setAlias] = useState("");
  const [group, setGroup] = useState("");
  const [pathCopied, setPathCopied] = useState(false);

  const localBranches = branches.filter((branch) => branch.kind === "local");
  const knownRemotes = useMemo(
    () =>
      Array.from(
        new Set(
          [
            ...(branchData?.remotes ?? []),
            ...branches
              .filter((branch) => branch.kind === "remote")
              .map((branch) => branch.name.split("/")[0]),
          ].filter(Boolean),
        ),
      ),
    [branchData?.remotes, branches],
  );

  if (!repository) return <header className="repository-header repository-header--loading" />;

  const pendingAction = operation.isPending ? operation.variables?.operation : null;
  const run = (kind: string, body?: unknown, onSuccess?: () => void) => {
    if (operation.isPending) return;
    operation.mutate({ operation: kind, body }, { onSuccess });
  };
  const actionPending = (kind: string) => pendingAction === kind;

  const refresh = () => {
    void queryClient.invalidateQueries({ queryKey: queryKeys.repository(repositoryId) });
    void queryClient.invalidateQueries({ queryKey: queryKeys.status(repositoryId) });
    void queryClient.invalidateQueries({ queryKey: queryKeys.branches(repositoryId) });
    void queryClient.invalidateQueries({ queryKey: queryKeys.operationState(repositoryId) });
  };

  const openBranchDialog = () => {
    setNewBranchName("");
    setBranchSource(repository.branch ?? localBranches[0]?.name ?? "");
    setCheckoutNewBranch(true);
    setBranchMenuOpen(false);
    setBranchDialogOpen(true);
  };

  const openPublishDialog = () => {
    setPublishRemote(knownRemotes[0] ?? "");
    setPublishDialogOpen(true);
  };

  const openMetadataDialog = () => {
    setAlias(repository.alias ?? "");
    setGroup(repository.group ?? "");
    setMetadataDialogOpen(true);
  };

  const actionError = operation.error ?? updateMetadata.error ?? rescan.error;
  const filesystemPath = repository.filesystemPath ?? repository.path;
  const actionErrorTitle = operation.error
    ? `${operation.variables?.operation?.replaceAll("-", " ") ?? "Repository action"} failed`
    : updateMetadata.error
      ? "Repository metadata could not be saved"
      : "Repository scan could not be started";

  return (
    <>
      <header className="repository-header">
        <div className="repository-header__identity">
          <IconButton
            icon={Home}
            label="Back to repository dashboard"
            onClick={() => selectRepository(null)}
          />
          <span
            className={cx("repository-header__sigil", `is-${repository.health}`)}
            title={`Repository status: ${repository.health}`}
            aria-label={`Repository status: ${repository.health}`}
          >
            <GitFork size={16} aria-hidden="true" />
          </span>
          <div className="repository-header__name">
            <div className="repository-header__title-row">
              <button
                type="button"
                className="repository-header__title-trigger"
                aria-label={`Switch repository, current ${repositoryDisplayName(repository)}`}
                title={filesystemPath}
                aria-haspopup="dialog"
                aria-expanded={repositorySwitcherOpen}
                onClick={() => setRepositorySwitcherOpen(true)}
              >
                <strong>{repositoryDisplayName(repository)}</strong>
                <ChevronDown size={13} aria-hidden="true" />
              </button>
              <span
                className="repository-header__identity-actions"
                role="group"
                aria-label="Repository actions"
              >
                <button
                  type="button"
                  className="repository-header__copy-path"
                  aria-label="Copy repository filesystem path"
                  title={`Copy repository filesystem path: ${filesystemPath}`}
                  onClick={async () => {
                    await navigator.clipboard.writeText(filesystemPath);
                    setPathCopied(true);
                    window.setTimeout(() => setPathCopied(false), 1800);
                  }}
                >
                  {pathCopied ? <Check size={12} /> : <Copy size={12} />}
                  <span>{pathCopied ? "Copied" : "Copy"}</span>
                </button>
                <IconButton
                  className="repository-header__identity-action"
                  icon={repository.pinned ? PinOff : Pin}
                  label={repository.pinned ? "Unpin repository" : "Pin repository"}
                  active={repository.pinned}
                  onClick={() => updateMetadata.mutate({ pinned: !repository.pinned })}
                />
                <IconButton
                  className="repository-header__identity-action"
                  icon={Settings2}
                  label="Edit repository alias and group"
                  onClick={openMetadataDialog}
                />
              </span>
            </div>
          </div>
          {repository.worktreeLabel && <Pill tone="info">{repository.worktreeLabel}</Pill>}
        </div>

        <div className="repository-header__branch">
          <button
            type="button"
            className="branch-picker"
            title="Switch or create branch"
            disabled={operation.isPending}
            onClick={() => setBranchMenuOpen((open) => !open)}
            aria-expanded={branchMenuOpen}
          >
            <GitBranch size={15} />
            <span>
              <strong>{repository.branch ?? repository.detachedSha ?? "Detached"}</strong>
              <small>{repository.upstream ?? "Unpublished branch"}</small>
            </span>
            <ChevronDown size={14} />
          </button>
          {branchMenuOpen && (
            <div className="branch-menu" role="menu">
              <div className="branch-menu__heading">
                <span>Switch local branch</span>
                <button type="button" onClick={openBranchDialog}>
                  <Plus size={12} /> New branch
                </button>
              </div>
              {localBranches.map((branch) => (
                <button
                  type="button"
                  role="menuitem"
                  key={branch.name}
                  className={branch.current ? "is-current" : ""}
                  disabled={branch.current}
                  title={branch.current ? `${branch.name} is current` : `Switch to ${branch.name}`}
                  onClick={() =>
                    run("checkout", { ref: branch.name }, () => setBranchMenuOpen(false))
                  }
                >
                  <GitBranch size={13} />
                  <span>
                    <strong>{branch.name}</strong>
                    <small>{branch.upstream || "Local branch"}</small>
                  </span>
                  {branch.current && <Pill tone="success">Current</Pill>}
                </button>
              ))}
            </div>
          )}
          <span
            className="ahead-behind"
            aria-label={`${repository.ahead} ahead and ${repository.behind} behind upstream`}
          >
            <span>↑ {repository.ahead}</span>
            <span>↓ {repository.behind}</span>
          </span>
        </div>

        <nav className="repository-actions" aria-label="Repository actions">
          <button
            type="button"
            aria-label={actionPending("fetch") ? "Fetching repository" : "Fetch"}
            title="Fetch repository"
            disabled={operation.isPending}
            onClick={() => run("fetch")}
          >
            {actionPending("fetch") ? (
              <LoaderCircle className="is-spinning" size={15} />
            ) : (
              <ArrowDownToLine size={15} />
            )}
            <span>{actionPending("fetch") ? "Fetching…" : "Fetch"}</span>
          </button>
          <div className="split-action action-menu-anchor">
            <button
              type="button"
              className="split-action__primary"
              aria-label={actionPending("pull") ? "Pulling repository" : "Pull"}
              title="Pull repository"
              disabled={operation.isPending}
              onClick={() => run("pull", { mode: "configured" })}
            >
              {actionPending("pull") ? (
                <LoaderCircle className="is-spinning" size={15} />
              ) : (
                <RotateCw size={15} />
              )}
              <span>{actionPending("pull") ? "Pulling…" : "Pull"}</span>
            </button>
            <button
              type="button"
              className="split-action__toggle"
              aria-label="Pull options"
              title="Pull options"
              disabled={operation.isPending}
              aria-expanded={pullMenuOpen}
              onClick={() => setPullMenuOpen((open) => !open)}
            >
              <ChevronDown size={13} />
            </button>
            {pullMenuOpen && (
              <div className="action-menu action-menu--right">
                <button
                  type="button"
                  disabled={operation.isPending}
                  onClick={() => {
                    run("pull", { mode: "configured" });
                    setPullMenuOpen(false);
                  }}
                >
                  <strong>Pull</strong>
                  <small>Use configured merge behavior</small>
                </button>
                <button
                  type="button"
                  disabled={operation.isPending}
                  onClick={() => {
                    run("pull", { mode: "rebase" });
                    setPullMenuOpen(false);
                  }}
                >
                  <strong>Pull with rebase</strong>
                  <small>Replay local commits after fetch</small>
                </button>
              </div>
            )}
          </div>
          <button
            type="button"
            aria-label={repository.upstream ? "Push" : "Publish"}
            title={repository.upstream ? "Push repository" : "Publish branch"}
            disabled={operation.isPending || (!repository.upstream && knownRemotes.length === 0)}
            onClick={() => (repository.upstream ? run("push") : openPublishDialog())}
          >
            {actionPending("push") || actionPending("publish") ? (
              <LoaderCircle className="is-spinning" size={15} />
            ) : (
              <ArrowUpFromLine size={15} />
            )}
            <span>
              {actionPending("push")
                ? "Pushing…"
                : actionPending("publish")
                  ? "Publishing…"
                  : repository.upstream
                    ? "Push"
                    : "Publish"}
            </span>
          </button>
          <div className="split-action split-action--emphasis action-menu-anchor">
            <button
              type="button"
              className="split-action__primary"
              aria-label={actionPending("sync") ? "Syncing repository" : "Sync"}
              title="Sync repository"
              disabled={operation.isPending}
              onClick={() => run("sync", { pullMode: "configured" })}
            >
              {actionPending("sync") ? (
                <LoaderCircle className="is-spinning" size={15} />
              ) : (
                <Waypoints size={15} />
              )}
              <span>{actionPending("sync") ? "Syncing…" : "Sync"}</span>
            </button>
            <button
              type="button"
              className="split-action__toggle"
              aria-label="Sync options"
              title="Sync options"
              disabled={operation.isPending}
              aria-expanded={syncMenuOpen}
              onClick={() => setSyncMenuOpen((open) => !open)}
            >
              <ChevronDown size={13} />
            </button>
            {syncMenuOpen && (
              <div className="action-menu action-menu--right">
                <button
                  type="button"
                  disabled={operation.isPending}
                  onClick={() => {
                    run("sync", { pullMode: "configured" });
                    setSyncMenuOpen(false);
                  }}
                >
                  <strong>Sync</strong>
                  <small>Pull, then push as separate phases</small>
                </button>
                <button
                  type="button"
                  disabled={operation.isPending}
                  onClick={() => {
                    run("sync", { pullMode: "rebase" });
                    setSyncMenuOpen(false);
                  }}
                >
                  <strong>Sync with rebase</strong>
                  <small>Pull with rebase, then push</small>
                </button>
              </div>
            )}
          </div>
          <span className="toolbar-divider" />
          <IconButton
            icon={RefreshCw}
            label="Refresh repository state"
            disabled={operation.isPending}
            onClick={refresh}
          />
          <IconButton
            icon={rescan.isPending ? LoaderCircle : ScanSearch}
            label={rescan.isPending ? "Rescanning configured roots" : "Rescan configured roots"}
            className={rescan.isPending ? "is-spinning" : undefined}
            disabled={rescan.isPending || operation.isPending}
            onClick={() => rescan.mutate()}
          />
        </nav>
      </header>

      {repositorySwitcherOpen && (
        <RepositorySwitcherDialog
          open
          currentRepositoryId={repositoryId}
          onClose={() => setRepositorySwitcherOpen(false)}
        />
      )}
      <ActionError error={actionError} title={actionErrorTitle} />

      <DialogFrame
        open={branchDialogOpen}
        eyebrow="Structured branch creation"
        title="Create branch"
        onClose={() => setBranchDialogOpen(false)}
        footer={
          <>
            <button type="button" onClick={() => setBranchDialogOpen(false)}>
              Cancel
            </button>
            <button
              type="button"
              className="primary"
              disabled={!newBranchName.trim() || !branchSource || operation.isPending}
              onClick={() =>
                run(
                  "branches",
                  { name: newBranchName.trim(), source: branchSource, checkout: checkoutNewBranch },
                  () => setBranchDialogOpen(false),
                )
              }
            >
              {operation.isPending ? "Queueing…" : "Create branch"}
            </button>
          </>
        }
      >
        <label className="dialog-field">
          <span>
            Branch name <small>validated by Git</small>
          </span>
          <input
            value={newBranchName}
            onChange={(event) => setNewBranchName(event.target.value)}
            placeholder="feature/concise-name"
            autoFocus
          />
        </label>
        <label className="dialog-field">
          <span>
            Start from <small>known ref</small>
          </span>
          <select value={branchSource} onChange={(event) => setBranchSource(event.target.value)}>
            {branches.map((branch) => (
              <option key={`${branch.kind}-${branch.name}`} value={branch.name}>
                {branch.name} · {branch.kind}
              </option>
            ))}
          </select>
        </label>
        <label className="dialog-check">
          <input
            type="checkbox"
            checked={checkoutNewBranch}
            onChange={(event) => setCheckoutNewBranch(event.target.checked)}
          />
          <span>Switch to the new branch after creation.</span>
        </label>
      </DialogFrame>

      <DialogFrame
        open={publishDialogOpen}
        eyebrow="Set upstream intentionally"
        title="Publish current branch"
        onClose={() => setPublishDialogOpen(false)}
        footer={
          <>
            <button type="button" onClick={() => setPublishDialogOpen(false)}>
              Cancel
            </button>
            <button
              type="button"
              className="primary"
              disabled={!publishRemote || !repository.branch || operation.isPending}
              onClick={() =>
                run("publish", { remote: publishRemote, upstreamBranch: repository.branch }, () =>
                  setPublishDialogOpen(false),
                )
              }
            >
              {operation.isPending ? "Queueing…" : "Publish branch"}
            </button>
          </>
        }
      >
        <div className="scope-summary">
          <strong>Local branch</strong>
          <code>{repository.branch ?? "No local branch"}</code>
        </div>
        <label className="dialog-field">
          <span>
            Remote <small>configured in this repository</small>
          </span>
          <select value={publishRemote} onChange={(event) => setPublishRemote(event.target.value)}>
            {knownRemotes.map((remote) => (
              <option key={remote} value={remote}>
                {remote}
              </option>
            ))}
          </select>
        </label>
        <p>
          GitViewer will push HEAD and set{" "}
          <code>
            {publishRemote || "remote"}/{repository.branch ?? "branch"}
          </code>{" "}
          as upstream.
        </p>
      </DialogFrame>

      <DialogFrame
        open={metadataDialogOpen}
        eyebrow="Repository organization"
        title="Edit display metadata"
        onClose={() => setMetadataDialogOpen(false)}
        footer={
          <>
            <button type="button" onClick={() => setMetadataDialogOpen(false)}>
              Cancel
            </button>
            <button
              type="button"
              className="primary"
              disabled={updateMetadata.isPending}
              onClick={() =>
                updateMetadata.mutate(
                  { alias: alias.trim(), group: group.trim() },
                  { onSuccess: () => setMetadataDialogOpen(false) },
                )
              }
            >
              {updateMetadata.isPending ? "Saving…" : "Save metadata"}
            </button>
          </>
        }
      >
        <label className="dialog-field">
          <span>
            Alias <small>filesystem name stays unchanged</small>
          </span>
          <input
            value={alias}
            onChange={(event) => setAlias(event.target.value)}
            placeholder={repository.name}
          />
        </label>
        <label className="dialog-field">
          <span>
            Group <small>dashboard organization</small>
          </span>
          <input
            value={group}
            onChange={(event) => setGroup(event.target.value)}
            placeholder="Active builds"
          />
        </label>
      </DialogFrame>
    </>
  );
}
