import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { RepositoryKind } from "./RepositoryKind";

describe("RepositoryKind", () => {
  it.each([
    ["worktree", "Worktree", "shares Git history"],
    ["submodule", "Submodule", "registered in its parent"],
    ["nested", "Nested repo", "independently managed"],
  ] as const)("labels %s without relying on color", (kind, label, explanation) => {
    render(<RepositoryKind kind={kind} />);
    expect(screen.getByText(label)).toBeVisible();
    expect(screen.getByText(label)).toHaveAttribute("title", expect.stringContaining(explanation));
    expect(screen.getByText(label)).toHaveClass(`repository-kind--${kind}`);
  });
});
