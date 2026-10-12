import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { NetworkError, api } from "../../api/client";
import { mockExclusions, mockPublicConfig, mockScans } from "../../api/mock";
import { renderWithClient } from "../../test/render";
import { DiscoveryDialog } from "./DiscoveryDialog";

describe("DiscoveryDialog", () => {
  beforeEach(() => {
    vi.spyOn(api, "publicConfig").mockResolvedValue(mockPublicConfig);
    vi.spyOn(api, "exclusions").mockResolvedValue(mockExclusions);
    vi.spyOn(api, "scans").mockResolvedValue(mockScans);
    vi.spyOn(api, "registerRepository").mockResolvedValue({
      id: "scan-register-test",
      status: "completed",
      visited: 1,
      found: 1,
      excluded: 0,
      inaccessible: 0,
      startedAt: new Date().toISOString(),
    });
  });

  afterEach(() => vi.restoreAllMocks());

  it("labels failed discovery reads instead of reporting empty scans and exclusions", async () => {
    vi.spyOn(api, "exclusions").mockRejectedValue(new NetworkError());
    vi.spyOn(api, "scans").mockRejectedValue(new NetworkError());
    renderWithClient(<DiscoveryDialog open onClose={() => {}} />);

    expect(await screen.findByText("Exclusions could not be loaded")).toBeInTheDocument();
    expect(await screen.findByText("Scan history could not be loaded")).toBeInTheDocument();
    expect(screen.getByText("Unavailable")).toBeInTheDocument();
    expect(screen.queryByText("No scan recorded")).not.toBeInTheDocument();
    expect(screen.queryByText(/No persisted exclusions/)).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Retry loading exclusions" })).toBeInTheDocument();
  });

  it("shows scan reasons and validates exact-path registration before mutation", async () => {
    const user = userEvent.setup();
    renderWithClient(<DiscoveryDialog open onClose={() => {}} />);

    expect(await screen.findByText("Large generated dependency tree")).toBeInTheDocument();
    expect(screen.getByText(/permission denied while reading directory/)).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Register repository" }));
    expect(screen.getByRole("alert")).toHaveTextContent("Enter a path relative");

    await user.type(screen.getByPlaceholderText("teams/signal-yard"), "teams/signal-yard");
    await user.click(screen.getByRole("button", { name: "Register repository" }));
    expect(
      await screen.findByText("Exact path registered and queued for reconciliation."),
    ).toBeInTheDocument();
  });

  it("requires confirmation before deleting a persisted exclusion", async () => {
    const user = userEvent.setup();
    renderWithClient(<DiscoveryDialog open onClose={() => {}} />);
    await user.click(
      await screen.findByRole("button", { name: "Delete exclusion vendor/archived-sdk" }),
    );

    expect(screen.getByRole("dialog", { name: "Delete persisted exclusion?" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Delete exclusion" })).toBeInTheDocument();
  });
});
