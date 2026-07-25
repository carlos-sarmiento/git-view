import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import { api } from "../../api/client";
import type { RepositoryDetail } from "../../api/types";
import { renderWithClient } from "../../test/render";
import { RepositoryHeader } from "./RepositoryHeader";

afterEach(() => vi.restoreAllMocks());

describe("RepositoryHeader publication", () => {
  it("offers configured remotes before any remote-tracking refs exist", async () => {
    const repository: RepositoryDetail = {
      id: "new-repository",
      name: "new-repository",
      path: "/srv/projects/new-repository",
      rootName: "Projects",
      pinned: false,
      branch: "main",
      ahead: 0,
      behind: 0,
      health: "clean",
      counts: { staged: 0, unstaged: 0, untracked: 0, conflicted: 0 },
      operationState: null,
      lastActivity: "2026-07-25T00:00:00Z",
      gitDirectory: "/srv/projects/new-repository/.git",
      commonGitDirectory: "/srv/projects/new-repository/.git",
    };
    vi.spyOn(api, "repository").mockResolvedValue(repository);
    vi.spyOn(api, "branches").mockResolvedValue({
      items: [{ name: "main", kind: "local", current: true, ahead: 0, behind: 0 }],
      remotes: ["backup", "origin"],
    });
    const user = userEvent.setup();
    renderWithClient(<RepositoryHeader repositoryId="new-repository" />);

    const publish = await screen.findByRole("button", { name: "Publish" });
    expect(publish).toBeEnabled();
    await user.click(publish);

    expect(
      await screen.findByRole("heading", { name: "Publish current branch" }),
    ).toBeInTheDocument();
    const remote = screen.getByRole("combobox", { name: /Remote/ });
    expect(remote).toHaveValue("backup");
    expect(screen.getByRole("option", { name: "origin" })).toBeInTheDocument();
  });
});
