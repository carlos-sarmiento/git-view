import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useEffect } from "react";
import { describe, expect, it, vi } from "vitest";
import { ToastProvider, useToasts } from "./toasts";

function RaiseError() {
  const { showError } = useToasts();
  useEffect(() => {
    showError("Fetch failed", new Error("remote unavailable"));
  }, [showError]);
  return null;
}

function RaiseActionError({ onAction }: { onAction: () => void }) {
  const { showError } = useToasts();
  useEffect(() => {
    showError("Pull failed", new Error("remote unavailable"), {
      label: "Open operations",
      onClick: onAction,
    });
  }, [onAction, showError]);
  return null;
}

describe("ToastProvider", () => {
  it("renders a clear error notification and copies the full diagnostic", async () => {
    const user = userEvent.setup();
    const writeText = vi.spyOn(navigator.clipboard, "writeText");
    render(
      <ToastProvider>
        <RaiseError />
      </ToastProvider>,
    );

    expect(screen.getByRole("alert")).toHaveTextContent("Fetch failed");
    expect(screen.getByRole("alert")).toHaveTextContent("remote unavailable");
    await user.click(screen.getByRole("button", { name: "Copy full error" }));
    expect(writeText).toHaveBeenCalledWith(expect.stringContaining("Error: remote unavailable"));
  });

  it("does not crash when the clipboard API is unavailable (insecure context)", async () => {
    const user = userEvent.setup();
    const original = Object.getOwnPropertyDescriptor(navigator, "clipboard");
    Object.defineProperty(navigator, "clipboard", { configurable: true, value: undefined });
    try {
      render(
        <ToastProvider>
          <RaiseError />
        </ToastProvider>,
      );
      await user.click(screen.getByRole("button", { name: "Copy full error" }));
      expect(screen.getByRole("button", { name: "Copy full error" })).toBeInTheDocument();
      expect(screen.queryByRole("button", { name: "Copied" })).not.toBeInTheDocument();
    } finally {
      if (original) Object.defineProperty(navigator, "clipboard", original);
    }
  });

  it("runs an optional action and dismisses the notification", async () => {
    const user = userEvent.setup();
    const onAction = vi.fn();
    render(
      <ToastProvider>
        <RaiseActionError onAction={onAction} />
      </ToastProvider>,
    );

    await user.click(screen.getByRole("button", { name: "Open operations" }));
    expect(onAction).toHaveBeenCalledOnce();
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });
});
