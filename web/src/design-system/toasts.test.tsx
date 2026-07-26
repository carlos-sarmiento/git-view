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
});
