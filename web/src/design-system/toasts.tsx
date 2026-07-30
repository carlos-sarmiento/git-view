import { Check, CircleAlert, Clipboard, X } from "lucide-react";
import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import type { ReactNode } from "react";

interface ErrorToast {
  id: number;
  title: string;
  message: string;
  diagnostic: string;
  action?: ToastAction;
}

interface ToastAction {
  label: string;
  onClick: () => void;
}

interface ToastContextValue {
  showError: (title: string, error: Error, action?: ToastAction) => void;
}

const ToastContext = createContext<ToastContextValue | null>(null);
const noopToastContext: ToastContextValue = { showError: () => undefined };

function diagnosticFor(error: Error) {
  const detail = (error as Error & { detail?: string }).detail;
  const followUp = (error as Error & { followUp?: string }).followUp;
  return [
    `${error.name}: ${error.message}`,
    detail && detail !== error.message ? `Detail: ${detail}` : null,
    followUp ? `Follow-up: ${followUp}` : null,
    error.stack ? `\n${error.stack}` : null,
  ]
    .filter(Boolean)
    .join("\n");
}

export function ToastProvider({ children }: { children: ReactNode }) {
  const nextId = useRef(0);
  const [toasts, setToasts] = useState<ErrorToast[]>([]);
  const [copiedId, setCopiedId] = useState<number | null>(null);
  const copyResetTimer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  useEffect(() => () => clearTimeout(copyResetTimer.current), []);
  const copyDiagnostic = useCallback(async (toast: ErrorToast) => {
    if (!navigator.clipboard) return;
    try {
      await navigator.clipboard.writeText(toast.diagnostic);
    } catch {
      return;
    }
    setCopiedId(toast.id);
    clearTimeout(copyResetTimer.current);
    copyResetTimer.current = setTimeout(() => setCopiedId(null), 1800);
  }, []);
  const dismiss = useCallback((id: number) => {
    setToasts((current) => current.filter((toast) => toast.id !== id));
  }, []);
  const showError = useCallback((title: string, error: Error, action?: ToastAction) => {
    const id = ++nextId.current;
    setToasts((current) => [
      ...current.slice(-3),
      { id, title, message: error.message, diagnostic: diagnosticFor(error), action },
    ]);
  }, []);
  const value = useMemo(() => ({ showError }), [showError]);

  return (
    <ToastContext.Provider value={value}>
      {children}
      <aside className="toast-viewport" aria-label="Notifications" aria-live="polite">
        {toasts.map((toast) => (
          <section className="error-toast" role="alert" key={toast.id}>
            <CircleAlert className="error-toast__icon" size={21} aria-hidden="true" />
            <div className="error-toast__content">
              <strong>{toast.title}</strong>
              <p>{toast.message}</p>
              <div className="error-toast__actions">
                <button type="button" onClick={() => void copyDiagnostic(toast)}>
                  {copiedId === toast.id ? <Check size={13} /> : <Clipboard size={13} />}
                  {copiedId === toast.id ? "Copied" : "Copy full error"}
                </button>
                {toast.action && (
                  <button
                    type="button"
                    onClick={() => {
                      toast.action?.onClick();
                      dismiss(toast.id);
                    }}
                  >
                    {toast.action.label}
                  </button>
                )}
                <button type="button" onClick={() => dismiss(toast.id)}>
                  Dismiss
                </button>
              </div>
            </div>
            <button
              type="button"
              className="error-toast__close"
              aria-label={`Dismiss ${toast.title}`}
              title="Dismiss error"
              onClick={() => dismiss(toast.id)}
            >
              <X size={15} aria-hidden="true" />
            </button>
          </section>
        ))}
      </aside>
    </ToastContext.Provider>
  );
}

// Shared only with the design-system error bridge; provider state remains refresh-safe.
// eslint-disable-next-line react-refresh/only-export-components
export function useToasts() {
  const context = useContext(ToastContext);
  return context ?? noopToastContext;
}
