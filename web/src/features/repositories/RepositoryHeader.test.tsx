import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import { api } from "../../api/client";
import type { RepositoryDetail } from "../../api/types";
import { renderWithClient } from "../../test/render";
import { RepositoryHeader } from "./RepositoryHeader";

afterEach(() => vi.restoreAllMocks());

const repository: RepositoryDetail = {
  id: "new-repository",
  name: "new-repository",
  alias: "",
  path: "/srv/projects/new-repository",
  filesystemPath: "/srv/projects/new-repository",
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

function mockRepositoryQueries() {
  vi.spyOn(api, "repository").mockResolvedValue(repository);
  vi.spyOn(api, "branches").mockResolvedValue({
    items: [
      { name: "main", kind: "local", current: true, ahead: 0, behind: 0 },
      { name: "feature", kind: "local", current: false, ahead: 0, behind: 0 },
    ],
    remotes: ["backup", "origin"],
  });
}

describe("RepositoryHeader publication", () => {
  it("offers configured remotes before any remote-tracking refs exist", async () => {
    mockRepositoryQueries();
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

  it("shows the filesystem path with a copy action", async () => {
    mockRepositoryQueries();
    const user = userEvent.setup();
    const writeText = vi.spyOn(navigator.clipboard, "writeText");
    renderWithClient(<RepositoryHeader repositoryId="new-repository" />);

    expect(await screen.findByText(repository.name, { exact: true })).toBeInTheDocument();
    expect(await screen.findByText("Filesystem")).toBeInTheDocument();
    expect(screen.getByTitle(repository.filesystemPath ?? repository.path)).toHaveTextContent(
      repository.filesystemPath ?? repository.path,
    );
    const pathActions = screen.getByRole("group", { name: "Repository path actions" });
    const copyPath = within(pathActions).getByRole("button", {
      name: "Copy repository filesystem path",
    });
    expect(within(pathActions).getByRole("button", { name: "Pin repository" })).toBeInTheDocument();
    expect(
      within(pathActions).getByRole("button", { name: "Edit repository alias and group" }),
    ).toBeInTheDocument();
    await user.click(copyPath);
    expect(writeText).toHaveBeenCalledWith(repository.filesystemPath);
  });

  it("shows an action-specific pending state and prevents duplicate actions", async () => {
    mockRepositoryQueries();
    let resolveRun: ((value: Awaited<ReturnType<typeof api.run>>) => void) | undefined;
    const run = vi.spyOn(api, "run").mockReturnValue(
      new Promise((resolve) => {
        resolveRun = resolve;
      }),
    );
    const user = userEvent.setup();
    renderWithClient(<RepositoryHeader repositoryId="new-repository" />);

    await user.click(await screen.findByRole("button", { name: "Fetch" }));
    expect(screen.getByRole("button", { name: "Fetching repository" })).toBeDisabled();
    expect(screen.getByText("Fetching…")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Pull" })).toBeDisabled();
    expect(run).toHaveBeenCalledTimes(1);

    resolveRun?.({
      id: "operation-1",
      repositoryId: repository.id,
      repositoryName: repository.name,
      kind: "fetch",
      label: "fetch",
      status: "succeeded",
      createdAt: "2026-07-26T00:00:00Z",
    });
  });

  it("closes the branch menu after a successful checkout", async () => {
    mockRepositoryQueries();
    const run = vi.spyOn(api, "run").mockResolvedValue({
      id: "checkout-1",
      repositoryId: repository.id,
      repositoryName: repository.name,
      kind: "checkout",
      label: "checkout",
      status: "succeeded",
      createdAt: "2026-07-26T00:00:00Z",
    });
    const user = userEvent.setup();
    renderWithClient(<RepositoryHeader repositoryId="new-repository" />);

    await user.click(await screen.findByTitle("Switch or create branch"));
    await user.click(screen.getByRole("menuitem", { name: /feature/ }));

    await waitFor(() => expect(screen.queryByRole("menu")).not.toBeInTheDocument());
    expect(run).toHaveBeenCalledWith(repository.id, "checkout", { ref: "feature" });
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });
});
