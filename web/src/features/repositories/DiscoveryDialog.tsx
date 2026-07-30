import { AlertTriangle, Ban, CheckCircle2, FolderSearch, Plus, Radar, Trash2 } from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import {
  useCreateExclusion,
  useDeleteExclusion,
  useExclusions,
  usePublicConfig,
  useRegisterRepository,
  useRescan,
  useScans,
} from "../../api/queries";
import type { Exclusion } from "../../api/types";
import { relativeTime } from "../../app/format";
import { ActionError, ButtonSpinner, DialogFrame, Pill, cx } from "../../design-system/primitives";
import { validateExclusionReason, validateRelativeDiscoveryPath } from "./discoveryValidation";

export function DiscoveryDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  const { data: config, error: configError } = usePublicConfig();
  const { data: exclusions = [], error: exclusionsError } = useExclusions();
  const { data: scans = [] } = useScans();
  const createExclusion = useCreateExclusion();
  const deleteExclusion = useDeleteExclusion();
  const registerRepository = useRegisterRepository();
  const rescan = useRescan();
  const [registerRootId, setRegisterRootId] = useState("");
  const [registerPath, setRegisterPath] = useState("");
  const [excludeRootId, setExcludeRootId] = useState("");
  const [excludePath, setExcludePath] = useState("");
  const [excludeReason, setExcludeReason] = useState("");
  const [registerError, setRegisterError] = useState<string | null>(null);
  const [exclusionInputError, setExclusionInputError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [pendingDelete, setPendingDelete] = useState<Exclusion | null>(null);

  // Clear transient banners when the dialog closes so a stale success/error
  // notice never greets the user on reopen.
  useEffect(() => {
    if (!open) {
      setNotice(null);
      setRegisterError(null);
      setExclusionInputError(null);
    }
  }, [open]);

  const roots = useMemo(() => config?.roots ?? [], [config?.roots]);
  const activeRegisterRoot = registerRootId || roots[0]?.id || "";
  const activeExcludeRoot = excludeRootId || roots[0]?.id || "";
  const rootNames = useMemo(() => new Map(roots.map((root) => [root.id, root.name])), [roots]);
  const latestScan = scans[0];
  const scanPending = rescan.isPending || latestScan?.status === "running";
  const excludedPaths = latestScan?.report?.excluded ?? [];
  const inaccessiblePaths = latestScan?.report?.errors ?? [];

  const submitRegister = () => {
    const error = validateRelativeDiscoveryPath(registerPath);
    if (!activeRegisterRoot) {
      setRegisterError("No configured repository root is available.");
      return;
    }
    if (error) {
      setRegisterError(error);
      return;
    }
    setRegisterError(null);
    setNotice(null);
    registerRepository.mutate(
      { rootId: activeRegisterRoot, relativePath: registerPath.trim() },
      {
        onSuccess: () => {
          setRegisterPath("");
          setNotice("Exact path registered and queued for reconciliation.");
        },
      },
    );
  };

  const submitExclusion = () => {
    const pathError = validateRelativeDiscoveryPath(excludePath);
    const reasonError = validateExclusionReason(excludeReason);
    if (!activeExcludeRoot) {
      setExclusionInputError("No configured repository root is available.");
      return;
    }
    if (pathError || reasonError) {
      setExclusionInputError(pathError ?? reasonError);
      return;
    }
    setExclusionInputError(null);
    setNotice(null);
    createExclusion.mutate(
      {
        rootId: activeExcludeRoot,
        relativePath: excludePath.trim(),
        reason: excludeReason.trim(),
      },
      {
        onSuccess: () => {
          setExcludePath("");
          setExcludeReason("");
          setNotice("Exclusion saved. Run discovery to apply it to the current index.");
        },
      },
    );
  };

  return (
    <>
      <DialogFrame
        open={open}
        className="discovery-dialog"
        eyebrow="Repository discovery"
        title="Discovery control"
        onClose={onClose}
        footer={
          <>
            <button type="button" onClick={onClose}>
              Close
            </button>
            <button
              type="button"
              className="primary"
              aria-busy={scanPending || undefined}
              disabled={scanPending}
              onClick={() =>
                rescan.mutate(undefined, {
                  onSuccess: () => setNotice("Full discovery scan started."),
                })
              }
            >
              {scanPending ? <ButtonSpinner size={13} /> : <Radar size={13} />}
              {scanPending ? "Scanning roots…" : "Rescan all roots"}
            </button>
          </>
        }
      >
        <ActionError error={configError} title="Configured roots could not be loaded" />
        <ActionError error={exclusionsError} title="Exclusions could not be loaded" />
        <ActionError error={rescan.error} title="Discovery scan could not be started" />
        {notice && (
          <div className="discovery-notice" role="status">
            <CheckCircle2 size={14} /> {notice}
          </div>
        )}

        <section className="discovery-scan-card" aria-label="Latest discovery scan">
          <header>
            <span>
              <Radar size={15} />
              <strong>Latest field scan</strong>
            </span>
            {latestScan ? (
              <Pill
                tone={
                  latestScan.status === "failed"
                    ? "danger"
                    : latestScan.status === "running"
                      ? "info"
                      : "success"
                }
              >
                {latestScan.status}
              </Pill>
            ) : (
              <Pill>No scan recorded</Pill>
            )}
          </header>
          {latestScan && (
            <>
              <div className="discovery-scan-metrics">
                <span>
                  <strong>{latestScan.found}</strong> repositories
                </span>
                <span>
                  <strong>{latestScan.excluded}</strong> excluded
                </span>
                <span>
                  <strong>{latestScan.inaccessible}</strong> inaccessible
                </span>
                <small>started {relativeTime(latestScan.startedAt)}</small>
              </div>
              {(latestScan.error || excludedPaths.length > 0 || inaccessiblePaths.length > 0) && (
                <div className="scan-reason-list">
                  {latestScan.error && (
                    <div className="is-error">
                      <AlertTriangle size={13} />
                      <span>
                        <strong>Scan failed</strong>
                        <small>{latestScan.error}</small>
                      </span>
                    </div>
                  )}
                  {excludedPaths.map((entry, index) => (
                    <div key={`excluded-${entry.rootId}-${entry.path}-${index}`}>
                      <Ban size={13} />
                      <span>
                        <strong>{entry.path || "Configured root"}</strong>
                        <small>
                          {rootNames.get(entry.rootId) ?? entry.rootId} · {entry.reason}
                        </small>
                      </span>
                    </div>
                  ))}
                  {inaccessiblePaths.map((entry, index) => (
                    <div className="is-error" key={`error-${entry.rootId}-${entry.path}-${index}`}>
                      <AlertTriangle size={13} />
                      <span>
                        <strong>{entry.path || "Configured root"}</strong>
                        <small>
                          {rootNames.get(entry.rootId) ?? entry.rootId} · {entry.error}
                        </small>
                      </span>
                    </div>
                  ))}
                </div>
              )}
            </>
          )}
        </section>

        <div className="discovery-action-grid">
          <form
            className="discovery-action-card"
            onSubmit={(event) => {
              event.preventDefault();
              submitRegister();
            }}
          >
            <header>
              <FolderSearch size={15} />
              <span>
                <strong>Register exact path</strong>
                <small>Validate one repository without a broad scan.</small>
              </span>
            </header>
            <label className="dialog-field">
              <span>Configured root</span>
              <select
                value={activeRegisterRoot}
                onChange={(event) => setRegisterRootId(event.target.value)}
                disabled={roots.length === 0}
              >
                {roots.map((root) => (
                  <option key={root.id} value={root.id}>
                    {root.name}
                  </option>
                ))}
              </select>
            </label>
            <label className="dialog-field">
              <span>
                Relative path <small>exact working tree</small>
              </span>
              <input
                value={registerPath}
                onChange={(event) => setRegisterPath(event.target.value)}
                placeholder="teams/signal-yard"
                aria-describedby={registerError ? "register-path-error" : undefined}
              />
            </label>
            {registerError && (
              <p className="discovery-field-error" id="register-path-error" role="alert">
                {registerError}
              </p>
            )}
            <ActionError error={registerRepository.error} title="Path could not be registered" />
            <button
              type="submit"
              className="discovery-submit"
              aria-busy={registerRepository.isPending || undefined}
              disabled={registerRepository.isPending || roots.length === 0}
            >
              {registerRepository.isPending ? <ButtonSpinner size={13} /> : <Plus size={13} />}
              {registerRepository.isPending ? "Registering…" : "Register repository"}
            </button>
          </form>

          <form
            className="discovery-action-card"
            onSubmit={(event) => {
              event.preventDefault();
              submitExclusion();
            }}
          >
            <header>
              <Ban size={15} />
              <span>
                <strong>Exclude path</strong>
                <small>Persist a reasoned discovery boundary.</small>
              </span>
            </header>
            <label className="dialog-field">
              <span>Configured root</span>
              <select
                value={activeExcludeRoot}
                onChange={(event) => setExcludeRootId(event.target.value)}
                disabled={roots.length === 0}
              >
                {roots.map((root) => (
                  <option key={root.id} value={root.id}>
                    {root.name}
                  </option>
                ))}
              </select>
            </label>
            <label className="dialog-field">
              <span>Relative path</span>
              <input
                value={excludePath}
                onChange={(event) => setExcludePath(event.target.value)}
                placeholder="vendor/generated"
              />
            </label>
            <label className="dialog-field">
              <span>
                Reason <small>{excludeReason.length}/500</small>
              </span>
              <input
                value={excludeReason}
                onChange={(event) => setExcludeReason(event.target.value)}
                placeholder="Generated dependency cache"
              />
            </label>
            {exclusionInputError && (
              <p className="discovery-field-error" role="alert">
                {exclusionInputError}
              </p>
            )}
            <ActionError error={createExclusion.error} title="Exclusion could not be saved" />
            <button
              type="submit"
              className="discovery-submit"
              aria-busy={createExclusion.isPending || undefined}
              disabled={createExclusion.isPending || roots.length === 0}
            >
              {createExclusion.isPending ? <ButtonSpinner size={13} /> : <Ban size={13} />}
              {createExclusion.isPending ? "Saving…" : "Save exclusion"}
            </button>
          </form>
        </div>

        <section className="persisted-exclusions" aria-label="Persisted discovery exclusions">
          <header>
            <span>
              <strong>Persisted exclusions</strong>
              <small>Applied to subsequent discovery scans</small>
            </span>
            <Pill>{exclusions.length}</Pill>
          </header>
          {exclusions.map((exclusion) => (
            <div className="exclusion-row" key={exclusion.id}>
              <span className="exclusion-row__root">
                {rootNames.get(exclusion.rootId) ?? exclusion.rootId}
              </span>
              <span>
                <strong>{exclusion.relativePath}</strong>
                <small>{exclusion.reason}</small>
              </span>
              <button
                type="button"
                aria-label={`Delete exclusion ${exclusion.relativePath}`}
                title={`Delete exclusion ${exclusion.relativePath}`}
                onClick={() => setPendingDelete(exclusion)}
              >
                <Trash2 size={14} />
              </button>
            </div>
          ))}
          {exclusions.length === 0 && (
            <p className="discovery-empty">
              No persisted exclusions. Every configured root is open.
            </p>
          )}
          <ActionError error={deleteExclusion.error} title="Exclusion could not be deleted" />
        </section>
      </DialogFrame>

      <DialogFrame
        open={Boolean(pendingDelete)}
        eyebrow="Discovery boundary"
        title="Delete persisted exclusion?"
        onClose={() => setPendingDelete(null)}
        footer={
          <>
            <button type="button" onClick={() => setPendingDelete(null)}>
              Keep exclusion
            </button>
            <button
              type="button"
              className="danger"
              aria-busy={deleteExclusion.isPending || undefined}
              disabled={!pendingDelete || deleteExclusion.isPending}
              onClick={() => {
                if (!pendingDelete) return;
                deleteExclusion.mutate(pendingDelete.id, {
                  onSuccess: () => {
                    setNotice("Exclusion deleted. Run discovery to reconsider the path.");
                    setPendingDelete(null);
                  },
                });
              }}
            >
              {deleteExclusion.isPending && <ButtonSpinner />}
              {deleteExclusion.isPending ? "Deleting…" : "Delete exclusion"}
            </button>
          </>
        }
      >
        <div className={cx("scope-summary", "is-danger")}>
          <strong>{pendingDelete?.relativePath}</strong>
          <span>{pendingDelete?.reason}</span>
        </div>
        <p>
          Future scans may discover repositories beneath this path. Existing indexed repositories
          are not deleted by this action.
        </p>
      </DialogFrame>
    </>
  );
}
