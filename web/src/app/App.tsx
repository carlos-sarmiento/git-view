import { useEffect } from "react";
import { useRealtimeInvalidation, useRepositories } from "../api/queries";
import { OperationDrawer } from "../features/operations/OperationDrawer";
import { OperationFailureToasts } from "../features/operations/OperationFailureToasts";
import { Dashboard } from "../features/repositories/Dashboard";
import { RepositoryRail } from "../features/repositories/RepositoryRail";
import { RepositoryWorkspace } from "../features/repositories/RepositoryWorkspace";
import { useUIStore } from "./store";
import { UIPreferenceSync } from "./UIPreferenceSync";
import { ToastProvider } from "../design-system/toasts";

export function App() {
  const { theme, selectedRepositoryId, setRepositoryQuery, selectRepository } = useUIStore();
  useRealtimeInvalidation();
  const { data: repositories } = useRepositories();

  useEffect(() => {
    document.documentElement.dataset.theme = theme;
    document.documentElement.style.colorScheme = theme;
  }, [theme]);

  // A persisted selection can point at a repository that no longer exists
  // (removed from a root, excluded, path changed); fall back to the dashboard.
  useEffect(() => {
    if (!repositories || !selectedRepositoryId) return;
    if (!repositories.some((repository) => repository.id === selectedRepositoryId)) {
      selectRepository(null);
    }
  }, [repositories, selectedRepositoryId, selectRepository]);

  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (
        event.key === "/" &&
        !(event.target instanceof HTMLInputElement) &&
        !(event.target instanceof HTMLTextAreaElement)
      ) {
        event.preventDefault();
        document.querySelector<HTMLInputElement>(".rail-search input")?.focus();
      }
      if (event.key === "Escape" && document.activeElement instanceof HTMLInputElement) {
        document.activeElement.blur();
        setRepositoryQuery("");
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [setRepositoryQuery]);

  return (
    <ToastProvider>
      <OperationFailureToasts />
      <UIPreferenceSync />
      <div className="app-shell">
        <RepositoryRail />
        <div className="app-stage">
          <div className="app-stage__content">
            {selectedRepositoryId &&
            repositories?.some((repository) => repository.id === selectedRepositoryId) ? (
              <RepositoryWorkspace key={selectedRepositoryId} repositoryId={selectedRepositoryId} />
            ) : (
              <Dashboard />
            )}
          </div>
          <OperationDrawer />
        </div>
      </div>
    </ToastProvider>
  );
}
