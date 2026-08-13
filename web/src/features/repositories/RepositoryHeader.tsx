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
  Pin,
  PinOff,
  Plus,
  RefreshCw,
  RotateCw,
  ScanSearch,
  Settings2,
  Waypoints,
} from "lucide-react";
import { useCallback, useMemo, useRef, useState } from "react";
import {
  queryKeys,
  useBranches,
  useOperations,
  useRepository,
  useRescan,
  useRunOperation,
  useScans,
  useUpdateRepositoryMetadata,
} from "../../api/queries";
import { useUIStore } from "../../app/store";
import { repositoryDisplayName } from "../../app/format";
import {
  ActionError,
  BlockingLoadingState,
  ButtonSpinner,
  DialogFrame,
  IconButton,
  Pill,
  cx,
} from "../../design-system/primitives";
import { useDismissableLayer } from "../common/useDismissableLayer";
import {
  operationMatchesAction,
  repositoryOperationsInFlight,
} from "../operations/operationActivity";
import { RepositorySwitcherDialog } from "./RepositorySwitcherDialog";

export function RepositoryHeader({ repositoryId }: { repositoryId: string }) {
  const queryClient = useQueryClient();
  const {
    data: repository,
    error: repositoryError,
    isLoading: repositoryLoading,
    isFetching: repositoryFetching,
    refetch: refetchRepository,
  } = useRepository(repositoryId);
  const {
    data: branchData,
    error: branchesError,
    isLoading: branchesLoading,
    isFetching: branchesFetching,
    refetch: refetchBranches,
  } = useBranches(repositoryId);
  const branches = useMemo(() => branchData?.items ?? [], [branchData?.items]);
  const operation = useRunOperation(repositoryId);
  const { data: operations = [] } = useOperations();
  const updateMetadata = useUpdateRepositoryMetadata(repositoryId);
  const rescan = useRescan();
  const { data: scans = [] } = useScans();
  const { selectRepository } = useUIStore();
  const [openMenu, setOpenMenu] = useState<"branch" | "pull" | "sync" | null>(null);
  const branchAnchorRef = useRef<HTMLDivElement>(null);
  const pullAnchorRef = useRef<HTMLDivElement>(null);
  const syncAnchorRef = useRef<HTMLDivElement>(null);
  const closeMenus = useCallback(() => setOpenMenu(null), []);
  const toggleMenu = (menu: "branch" | "pull" | "sync") =>
    setOpenMenu((current) => (current === menu ? null : menu));
  const activeAnchorRef =
    openMenu === "branch" ? branchAnchorRef : openMenu === "pull" ? pullAnchorRef : syncAnchorRef;
  useDismissableLayer(openMenu !== null, closeMenus, activeAnchorRef);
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

  if (repositoryError && !repository) {
    return (
      <header className="repository-header" aria-label="Repository toolbar">
        <div className="operation-state-banner" role="alert">
          <span>
            <strong>Repository details could not be loaded</strong>
            <small>{repositoryError.message}</small>
          </span>
          <button
            type="button"
            aria-label="Retry repository details"
            aria-busy={repositoryFetching || undefined}
            disabled={repositoryFetching}
            onClick={() => void refetchRepository()}
          >
            {repositoryFetching ? "Retrying…" : "Retry"}
          </button>
        </div>
      </header>
    );
  }

  if (repositoryLoading || !repository || (branchesLoading && !branchData)) {
    return (
      <header
        className="repository-header repository-header--loading"
        aria-label="Repository toolbar"
        aria-busy="true"
      >
        <BlockingLoadingState label="Loading repository toolbar" />
      </header>
    );
  }

  const activeOperations = repositoryOperationsInFlight(operations, repositoryId);
  const repositoryBusy = operation.isPending || activeOperations.length > 0;
  const scanRunning = rescan.isPending || scans.some((scan) => scan.status === "running");
  const run = (kind: string, body?: unknown, onSuccess?: () => void) => {
    if (repositoryBusy) return;
    operation.mutate({ operation: kind, body }, { onSuccess });
  };
  const actionPending = (kind: string) =>
    (operation.isPending && operation.variables?.operation === kind) ||
    activeOperations.some((activeOperation) => operationMatchesAction(activeOperation.kind, kind));

  const refresh = () => {
    void queryClient.invalidateQueries({ queryKey: queryKeys.repository(repositoryId) });
    void queryClient.invalidateQueries({ queryKey: queryKeys.status(repositoryId) });
    void queryClient.invalidateQueries({ queryKey: queryKeys.branches(repositoryId) });
    void queryClient.invalidateQueries({ queryKey: queryKeys.operationState(repositoryId) });
  };

  const openBranchDialog = () => {
    setNewBranchName("");
    const initialName = repository.branch ?? localBranches[0]?.name ?? branches[0]?.name ?? "";
    const initialBranch = branches.find((branch) => branch.name === initialName);
    setBranchSource(initialBranch ? `${initialBranch.kind}:${initialBranch.name}` : "");
    setCheckoutNewBranch(true);
    closeMenus();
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
                    try {
                      await navigator.clipboard?.writeText(filesystemPath);
                      setPathCopied(true);
                      window.setTimeout(() => setPathCopied(false), 1800);
                    } catch {
                      // Clipboard is unavailable in insecure contexts or when
                      // permission is denied; leave the button in its idle state.
                    }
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
                  pending={
                    updateMetadata.isPending && updateMetadata.variables?.pinned !== undefined
                  }
                  pendingLabel={repository.pinned ? "Unpinning repository" : "Pinning repository"}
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

        <div className="repository-header__branch" ref={branchAnchorRef}>
          <button
            type="button"
            className="branch-picker"
            title="Switch or create branch"
            disabled={repositoryBusy}
            onClick={() => toggleMenu("branch")}
            aria-expanded={openMenu === "branch"}
          >
            <GitBranch size={15} />
            <span>
              <strong>{repository.branch ?? repository.detachedSha ?? "Detached"}</strong>
              <small>{repository.upstream ?? "Unpublished branch"}</small>
            </span>
            <ChevronDown size={14} />
          </button>
          {openMenu === "branch" && (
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
                  onClick={() => run("checkout", { ref: branch.name }, closeMenus)}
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
            aria-busy={actionPending("fetch") || undefined}
            title="Fetch repository"
            disabled={repositoryBusy}
            onClick={() => run("fetch")}
          >
            {actionPending("fetch") ? <ButtonSpinner size={15} /> : <ArrowDownToLine size={15} />}
            <span>{actionPending("fetch") ? "Fetching…" : "Fetch"}</span>
          </button>
          <div className="split-action action-menu-anchor" ref={pullAnchorRef}>
            <button
              type="button"
              className="split-action__primary"
              aria-label={actionPending("pull") ? "Pulling repository" : "Pull"}
              aria-busy={actionPending("pull") || undefined}
              title="Pull repository"
              disabled={repositoryBusy}
              onClick={() => run("pull", { mode: "configured" })}
            >
              {actionPending("pull") ? <ButtonSpinner size={15} /> : <RotateCw size={15} />}
              <span>{actionPending("pull") ? "Pulling…" : "Pull"}</span>
            </button>
            <button
              type="button"
              className="split-action__toggle"
              aria-label="Pull options"
              title="Pull options"
              disabled={repositoryBusy}
              aria-expanded={openMenu === "pull"}
              onClick={() => toggleMenu("pull")}
            >
              <ChevronDown size={13} />
            </button>
            {openMenu === "pull" && (
              <div className="action-menu action-menu--right">
                <button
                  type="button"
                  disabled={repositoryBusy}
                  onClick={() => {
                    run("pull", { mode: "configured" });
                    closeMenus();
                  }}
                >
                  <strong>Pull</strong>
                  <small>Use configured merge behavior</small>
                </button>
                <button
                  type="button"
                  disabled={repositoryBusy}
                  onClick={() => {
                    run("pull", { mode: "rebase" });
                    closeMenus();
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
            aria-label={
              actionPending("push")
                ? "Pushing repository"
                : actionPending("publish")
                  ? "Publishing branch"
                  : repository.upstream
                    ? "Push"
                    : "Publish"
            }
            aria-busy={actionPending("push") || actionPending("publish") || undefined}
            title={repository.upstream ? "Push repository" : "Publish branch"}
            disabled={repositoryBusy || (!repository.upstream && knownRemotes.length === 0)}
            onClick={() => (repository.upstream ? run("push") : openPublishDialog())}
          >
            {actionPending("push") || actionPending("publish") ? (
              <ButtonSpinner size={15} />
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
          <div
            className="split-action split-action--emphasis action-menu-anchor"
            ref={syncAnchorRef}
          >
            <button
              type="button"
              className="split-action__primary"
              aria-label={actionPending("sync") ? "Syncing repository" : "Sync"}
              aria-busy={actionPending("sync") || undefined}
              title="Sync repository"
              disabled={repositoryBusy}
              onClick={() => run("sync", { pullMode: "configured" })}
            >
              {actionPending("sync") ? <ButtonSpinner size={15} /> : <Waypoints size={15} />}
              <span>{actionPending("sync") ? "Syncing…" : "Sync"}</span>
            </button>
            <button
              type="button"
              className="split-action__toggle"
              aria-label="Sync options"
              title="Sync options"
              disabled={repositoryBusy}
              aria-expanded={openMenu === "sync"}
              onClick={() => toggleMenu("sync")}
            >
              <ChevronDown size={13} />
            </button>
            {openMenu === "sync" && (
              <div className="action-menu action-menu--right">
                <button
                  type="button"
                  disabled={repositoryBusy}
                  onClick={() => {
                    run("sync", { pullMode: "configured" });
                    closeMenus();
                  }}
                >
                  <strong>Sync</strong>
                  <small>Pull, then push as separate phases</small>
                </button>
                <button
                  type="button"
                  disabled={repositoryBusy}
                  onClick={() => {
                    run("sync", { pullMode: "rebase" });
                    closeMenus();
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
            disabled={repositoryBusy}
            onClick={refresh}
          />
          <IconButton
            icon={ScanSearch}
            label="Rescan configured roots"
            pending={scanRunning}
            pendingLabel="Rescanning configured roots"
            disabled={repositoryBusy}
            onClick={() => rescan.mutate()}
          />
        </nav>
      </header>

      {repositoryError && (
        <div className="operation-state-banner" role="alert">
          <span>
            <strong>Repository details could not be refreshed</strong>
            <small>{repositoryError.message}</small>
          </span>
          <button
            type="button"
            aria-label="Retry repository details"
            aria-busy={repositoryFetching || undefined}
            disabled={repositoryFetching}
            onClick={() => void refetchRepository()}
          >
            {repositoryFetching ? "Retrying…" : "Retry"}
          </button>
        </div>
      )}
      {branchesError && (
        <div className="operation-state-banner" role="alert">
          <span>
            <strong>Branches could not be loaded</strong>
            <small>{branchesError.message}</small>
          </span>
          <button
            type="button"
            aria-label="Retry branches"
            aria-busy={branchesFetching || undefined}
            disabled={branchesFetching}
            onClick={() => void refetchBranches()}
          >
            {branchesFetching ? "Retrying…" : "Retry"}
          </button>
        </div>
      )}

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
              aria-busy={actionPending("branches") || undefined}
              disabled={!newBranchName.trim() || !branchSource || repositoryBusy}
              onClick={() =>
                run(
                  "branches",
                  {
                    name: newBranchName.trim(),
                    source: branchSource.slice(branchSource.indexOf(":") + 1),
                    checkout: checkoutNewBranch,
                  },
                  () => setBranchDialogOpen(false),
                )
              }
            >
              {actionPending("branches") && <ButtonSpinner />}
              {actionPending("branches") ? "Creating branch…" : "Create branch"}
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
              <option key={`${branch.kind}-${branch.name}`} value={`${branch.kind}:${branch.name}`}>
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
              aria-busy={actionPending("publish") || undefined}
              disabled={!publishRemote || !repository.branch || repositoryBusy}
              onClick={() =>
                run("publish", { remote: publishRemote, upstreamBranch: repository.branch }, () =>
                  setPublishDialogOpen(false),
                )
              }
            >
              {actionPending("publish") && <ButtonSpinner />}
              {actionPending("publish") ? "Publishing branch…" : "Publish branch"}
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
              aria-busy={updateMetadata.isPending || undefined}
              disabled={updateMetadata.isPending}
              onClick={() =>
                updateMetadata.mutate(
                  { alias: alias.trim(), group: group.trim() },
                  { onSuccess: () => setMetadataDialogOpen(false) },
                )
              }
            >
              {updateMetadata.isPending && <ButtonSpinner />}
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
