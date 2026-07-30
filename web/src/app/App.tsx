import { useEffect } from "react";
import { useRealtimeInvalidation } from "../api/queries";
import { OperationDrawer } from "../features/operations/OperationDrawer";
import { OperationFailureToasts } from "../features/operations/OperationFailureToasts";
import { Dashboard } from "../features/repositories/Dashboard";
import { RepositoryRail } from "../features/repositories/RepositoryRail";
import { RepositoryWorkspace } from "../features/repositories/RepositoryWorkspace";
import { useUIStore } from "./store";
import { UIPreferenceSync } from "./UIPreferenceSync";
import { ToastProvider } from "../design-system/toasts";

export function App() {
  const { theme, selectedRepositoryId, setRepositoryQuery } = useUIStore();
  useRealtimeInvalidation();

  useEffect(() => {
    document.documentElement.dataset.theme = theme;
    document.documentElement.style.colorScheme = theme;
  }, [theme]);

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
            {selectedRepositoryId ? (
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
