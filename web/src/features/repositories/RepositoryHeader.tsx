import { useQueryClient } from "@tanstack/react-query";
import {
  ArrowDownToLine,
  ArrowUpFromLine,
  ChevronDown,
  GitBranch,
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
import { ActionError, DialogFrame, IconButton, Pill, cx } from "../../design-system/primitives";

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
  const [newBranchName, setNewBranchName] = useState("");
  const [branchSource, setBranchSource] = useState("");
  const [checkoutNewBranch, setCheckoutNewBranch] = useState(true);
  const [publishRemote, setPublishRemote] = useState("");
  const [alias, setAlias] = useState("");
  const [group, setGroup] = useState("");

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

  const run = (kind: string, body?: unknown, onSuccess?: () => void) =>
    operation.mutate({ operation: kind, body }, { onSuccess });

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

  return (
    <>
      <header className="repository-header">
        <div className="repository-header__identity">
          <IconButton
            icon={Home}
            label="Back to repository dashboard"
            onClick={() => selectRepository(null)}
          />
          <span className={cx("repository-header__sigil", `is-${repository.health}`)}>
            {(repository.alias ?? repository.name).slice(0, 2).toUpperCase()}
          </span>
          <span>
            <strong>{repository.alias ?? repository.name}</strong>
            <small>{repository.path}</small>
          </span>
          {repository.worktreeLabel && <Pill tone="info">{repository.worktreeLabel}</Pill>}
          <IconButton
            icon={repository.pinned ? PinOff : Pin}
            label={repository.pinned ? "Unpin repository" : "Pin repository"}
            active={repository.pinned}
            onClick={() => updateMetadata.mutate({ pinned: !repository.pinned })}
          />
          <IconButton
            icon={Settings2}
            label="Edit repository alias and group"
            onClick={openMetadataDialog}
          />
        </div>

        <div className="repository-header__branch">
          <button
            type="button"
            className="branch-picker"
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
          <button type="button" onClick={() => run("fetch")}>
            <ArrowDownToLine size={15} />
            <span>Fetch</span>
          </button>
          <div className="split-action action-menu-anchor">
            <button type="button" onClick={() => run("pull", { mode: "configured" })}>
              <RotateCw size={15} />
              <span>Pull</span>
            </button>
            <button
              type="button"
              aria-label="Pull options"
              aria-expanded={pullMenuOpen}
              onClick={() => setPullMenuOpen((open) => !open)}
            >
              <ChevronDown size={13} />
            </button>
            {pullMenuOpen && (
              <div className="action-menu">
                <button
                  type="button"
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
            disabled={!repository.upstream && knownRemotes.length === 0}
            onClick={() => (repository.upstream ? run("push") : openPublishDialog())}
          >
            <ArrowUpFromLine size={15} />
            <span>{repository.upstream ? "Push" : "Publish"}</span>
          </button>
          <div className="split-action action-menu-anchor">
            <button
              type="button"
              className="action-emphasis"
              onClick={() => run("sync", { pullMode: "configured" })}
            >
              <Waypoints size={15} />
              <span>Sync</span>
            </button>
            <button
              type="button"
              className="action-emphasis"
              aria-label="Sync options"
              aria-expanded={syncMenuOpen}
              onClick={() => setSyncMenuOpen((open) => !open)}
            >
              <ChevronDown size={13} />
            </button>
            {syncMenuOpen && (
              <div className="action-menu action-menu--right">
                <button
                  type="button"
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
          <IconButton icon={RefreshCw} label="Refresh repository state" onClick={refresh} />
          <IconButton
            icon={ScanSearch}
            label="Rescan configured roots"
            onClick={() => rescan.mutate()}
          />
        </nav>
      </header>
      {actionError && (
        <div className="repository-action-error" role="alert">
          <strong>Repository action failed</strong>
          <span>{actionError.message}</span>
          <button
            type="button"
            onClick={() => {
              operation.reset();
              updateMetadata.reset();
              rescan.reset();
            }}
          >
            Dismiss
          </button>
        </div>
      )}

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
        <ActionError error={operation.error} title="Branch could not be created" />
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
        <ActionError error={operation.error} title="Branch could not be published" />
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
        <ActionError error={updateMetadata.error} title="Metadata could not be saved" />
      </DialogFrame>
    </>
  );
}
