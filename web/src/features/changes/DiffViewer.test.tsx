import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { api } from "../../api/client";
import type { FileDiff } from "../../api/types";
import { useUIStore } from "../../app/store";
import { renderWithClient } from "../../test/render";
import { DiffViewer } from "./DiffViewer";

describe("DiffViewer", () => {
  beforeEach(() => {
    useUIStore.setState({
      selectedPath: "web/src/app/App.tsx",
      selectedBaseline: "unstaged",
      diffMode: "split",
      lineWrapping: true,
    });
  });

  afterEach(() => vi.restoreAllMocks());

  it("renders structured hunks side by side and exposes real wrap and hunk controls", async () => {
    const user = userEvent.setup();
    renderWithClient(<DiffViewer repositoryId="gitviewer" />);

    expect(
      await screen.findByRole("table", { name: "Side-by-side file diff" }),
    ).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Previous diff hunk" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Next diff hunk" })).toBeDisabled();

    const wrap = screen.getByRole("button", { name: "Disable line wrapping" });
    expect(document.querySelector(".diff-content")).toHaveClass("is-wrapped");
    await user.click(wrap);
    expect(screen.getByRole("button", { name: "Enable line wrapping" })).toHaveAttribute(
      "aria-pressed",
      "false",
    );
  });

  it("loads the expanded bounded response on demand", async () => {
    const user = userEvent.setup();
    const truncated: FileDiff = {
      path: "web/src/app/App.tsx",
      baseline: "unstaged",
      binary: false,
      truncated: true,
      hunks: [
        {
          id: "one",
          header: "@@ -1 +1 @@",
          lines: [{ oldNumber: 1, newNumber: 1, kind: "context", content: "line" }],
        },
      ],
    };
    const diffSpy = vi.spyOn(api, "diff").mockResolvedValue(truncated);
    renderWithClient(<DiffViewer repositoryId="gitviewer" />);

    await user.click(await screen.findByRole("button", { name: "Load more" }));

    expect(diffSpy).toHaveBeenLastCalledWith("gitviewer", "web/src/app/App.tsx", "unstaged", true);
    expect(await screen.findByText(/expanded server safety limit/i)).toBeInTheDocument();
  });

  it("renders combined conflict parent columns instead of an empty diff", async () => {
    vi.spyOn(api, "diff").mockResolvedValue({
      path: "web/src/app/App.tsx",
      baseline: "unstaged",
      binary: false,
      truncated: false,
      hunks: [
        {
          id: "conflict",
          header: "@@@ -1,2 -1,2 +1,6 @@@",
          lines: [
            { kind: "addition", content: "++<<<<<<< HEAD" },
            { kind: "context", content: "  shared" },
            { kind: "addition", content: "++>>>>>>> feature" },
          ],
        },
      ],
    });
    renderWithClient(<DiffViewer repositoryId="gitviewer" />);

    const combined = await screen.findByRole("table", { name: "Combined conflict diff" });
    expect(combined).toHaveTextContent("P1");
    expect(combined).toHaveTextContent("P2");
    expect(combined).toHaveTextContent("<<<<<<< HEAD");
    expect(screen.queryByText("No textual changes")).not.toBeInTheDocument();
  });

  it.each([
    {
      kind: "addition" as const,
      baseline: "unstaged" as const,
      oldNumber: undefined,
      newNumber: 1,
      visibleLabel: "WORKING TREE",
      hiddenLabel: "INDEX",
    },
    {
      kind: "deletion" as const,
      baseline: "staged" as const,
      oldNumber: 1,
      newNumber: undefined,
      visibleLabel: "HEAD",
      hiddenLabel: "INDEX",
    },
  ])("uses one full-width column for a pure $kind diff", async (fixture) => {
    useUIStore.setState({ selectedBaseline: fixture.baseline });
    vi.spyOn(api, "diff").mockResolvedValue({
      path: "web/src/app/App.tsx",
      baseline: fixture.baseline,
      binary: false,
      truncated: false,
      hunks: [
        {
          id: fixture.kind,
          header: fixture.kind === "addition" ? "@@ -0,0 +1 @@" : "@@ -1 +0,0 @@",
          lines: [
            {
              kind: fixture.kind,
              oldNumber: fixture.oldNumber,
              newNumber: fixture.newNumber,
              content: `${fixture.kind} line`,
            },
          ],
        },
      ],
    });
    renderWithClient(<DiffViewer repositoryId="gitviewer" />);

    const diff = await screen.findByRole("table", { name: "Single-sided file diff" });
    const heading = diff.querySelector(".split-diff__heading");
    expect(diff).toHaveClass("is-single-sided");
    expect(diff.querySelector(".split-diff__row")).toHaveClass("is-single-sided");
    expect(heading).toHaveTextContent(fixture.visibleLabel);
    expect(heading).not.toHaveTextContent(fixture.hiddenLabel);
    expect(diff.querySelector(".diff-cell--empty")).not.toBeInTheDocument();
  });
});
