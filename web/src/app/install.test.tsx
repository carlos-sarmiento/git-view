import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { useInstallableApp } from "./install";

function InstallHarness() {
  const { canInstall, install } = useInstallableApp();
  if (!canInstall) return null;
  return (
    <button type="button" onClick={() => void install()}>
      Install GitViewer app
    </button>
  );
}

function installPrompt(outcome: "accepted" | "dismissed" = "accepted") {
  const event = new Event("beforeinstallprompt", { cancelable: true });
  const prompt = vi.fn().mockResolvedValue(undefined);
  Object.defineProperties(event, {
    prompt: { value: prompt },
    userChoice: { value: Promise.resolve({ outcome, platform: "web" }) },
  });
  return { event, prompt };
}

describe("useInstallableApp", () => {
  it("captures Chrome's install prompt and consumes it after use", async () => {
    const user = userEvent.setup();
    render(<InstallHarness />);
    const { event, prompt } = installPrompt();

    act(() => window.dispatchEvent(event));
    await user.click(screen.getByRole("button", { name: "Install GitViewer app" }));

    expect(event.defaultPrevented).toBe(true);
    expect(prompt).toHaveBeenCalledOnce();
    await waitFor(() =>
      expect(screen.queryByRole("button", { name: "Install GitViewer app" })).toBeNull(),
    );
  });

  it("hides the prompt when Chrome reports installation", () => {
    render(<InstallHarness />);
    const { event } = installPrompt();

    act(() => window.dispatchEvent(event));
    expect(screen.getByRole("button", { name: "Install GitViewer app" })).toBeVisible();

    act(() => window.dispatchEvent(new Event("appinstalled")));
    expect(screen.queryByRole("button", { name: "Install GitViewer app" })).toBeNull();
  });
});
