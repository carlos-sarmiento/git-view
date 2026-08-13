import { act, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { api } from "../../api/client";
import { mockPublicConfig } from "../../api/mock";
import type { RepositoryDetail, RepositorySummary } from "../../api/types";
import { useUIStore } from "../../app/store";
import { renderWithClient } from "../../test/render";
import { RepositoryHeader } from "./RepositoryHeader";

afterEach(() => vi.restoreAllMocks());
beforeEach(() =>
  useUIStore.setState({
    selectedRepositoryId: "new-repository",
    repositoryQuery: "",
    attentionFilter: "all",
  }),
);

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

const otherRepository: RepositorySummary = {
  ...repository,
  id: "other-repository",
  name: "other-repository",
  path: "/srv/projects/other-repository",
  health: "dirty",
  counts: { staged: 0, unstaged: 2, untracked: 0, conflicted: 0 },
};

function mockRepositoryQueries() {
  vi.spyOn(api, "publicConfig").mockResolvedValue(mockPublicConfig);
  vi.spyOn(api, "repositories").mockResolvedValue([repository, otherRepository]);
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
  it("blocks the toolbar while repository data loads", () => {
    vi.spyOn(api, "repository").mockReturnValue(new Promise(() => {}));
    vi.spyOn(api, "branches").mockReturnValue(new Promise(() => {}));
    renderWithClient(<RepositoryHeader repositoryId="new-repository" />);

    const toolbar = screen.getByRole("banner", { name: "Repository toolbar" });
    expect(toolbar).toHaveAttribute("aria-busy", "true");
    const loading = within(toolbar).getByRole("status", {
      name: "Loading repository toolbar",
    });
    expect(loading).toHaveTextContent("Loading");
    expect(loading.querySelector(".button-spinner")).toBeInTheDocument();
    expect(within(toolbar).queryByRole("button")).not.toBeInTheDocument();
  });

  it("shows and retries a repository-detail failure", async () => {
    mockRepositoryQueries();
    vi.mocked(api.repository)
      .mockRejectedValueOnce(new Error("repository unavailable"))
      .mockResolvedValueOnce(repository);
    const user = userEvent.setup();
    renderWithClient(<RepositoryHeader repositoryId="new-repository" />);

    expect(await screen.findByText("Repository details could not be loaded")).toBeInTheDocument();
    expect(screen.getByText("repository unavailable")).toBeInTheDocument();
    expect(
      screen.queryByRole("status", { name: "Loading repository toolbar" }),
    ).not.toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Retry repository details" }));

    expect(
      await screen.findByRole("button", { name: "Switch repository, current new-repository" }),
    ).toBeInTheDocument();
    expect(api.repository).toHaveBeenCalledTimes(2);
  });

  it("keeps repository controls while a branch failure is retried", async () => {
    mockRepositoryQueries();
    vi.mocked(api.branches)
      .mockRejectedValueOnce(new Error("branches unavailable"))
      .mockResolvedValueOnce({
        items: [
          { name: "main", kind: "local", current: true, ahead: 0, behind: 0 },
          { name: "feature", kind: "local", current: false, ahead: 0, behind: 0 },
        ],
        remotes: ["origin"],
      });
    const user = userEvent.setup();
    renderWithClient(<RepositoryHeader repositoryId="new-repository" />);

    expect(await screen.findByText("Branches could not be loaded")).toBeInTheDocument();
    expect(screen.getByText("branches unavailable")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Fetch" })).toBeEnabled();

    await user.click(screen.getByRole("button", { name: "Retry branches" }));
    await waitFor(() => expect(api.branches).toHaveBeenCalledTimes(2));
    await waitFor(() =>
      expect(screen.queryByText("Branches could not be loaded")).not.toBeInTheDocument(),
    );
    await user.click(screen.getByTitle("Switch or create branch"));
    expect(screen.getByRole("menuitem", { name: /feature/ })).toBeInTheDocument();
  });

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

  it("keeps repository actions beside the name without showing the filesystem path", async () => {
    mockRepositoryQueries();
    const user = userEvent.setup();
    const writeText = vi.spyOn(navigator.clipboard, "writeText");
    renderWithClient(<RepositoryHeader repositoryId="new-repository" />);

    expect(await screen.findByText(repository.name, { exact: true })).toBeInTheDocument();
    expect(
      screen.queryByText(repository.filesystemPath ?? repository.path),
    ).not.toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Switch repository, current new-repository" }),
    ).toHaveAttribute("title", repository.filesystemPath);
    const repositoryActions = screen.getByRole("group", { name: "Repository actions" });
    const copyPath = within(repositoryActions).getByRole("button", {
      name: "Copy repository filesystem path",
    });
    expect(copyPath).toHaveAttribute(
      "title",
      `Copy repository filesystem path: ${repository.filesystemPath}`,
    );
    expect(copyPath.querySelector(".lucide-copy")).toBeInTheDocument();
    expect(
      within(repositoryActions).getByRole("button", { name: "Pin repository" }),
    ).toBeInTheDocument();
    expect(
      within(repositoryActions).getByRole("button", { name: "Edit repository alias and group" }),
    ).toBeInTheDocument();
    await user.click(copyPath);
    expect(writeText).toHaveBeenCalledWith(repository.filesystemPath);
  });

  it("opens a searchable repository switcher from the title", async () => {
    mockRepositoryQueries();
    const user = userEvent.setup();
    renderWithClient(<RepositoryHeader repositoryId="new-repository" />);

    await user.click(
      await screen.findByRole("button", {
        name: "Switch repository, current new-repository",
      }),
    );

    const dialog = await screen.findByRole("dialog", { name: "Switch repository" });
    expect(within(dialog).getByRole("button", { name: "All" })).toHaveAttribute(
      "aria-pressed",
      "true",
    );
    const search = within(dialog).getByRole("textbox", { name: "Search repositories" });
    await user.type(search, "other");
    expect(within(dialog).queryByText("new-repository", { exact: true })).not.toBeInTheDocument();
    await user.click(within(dialog).getByRole("button", { name: /other-repository/ }));

    expect(useUIStore.getState().selectedRepositoryId).toBe("other-repository");
    expect(screen.queryByRole("dialog", { name: "Switch repository" })).not.toBeInTheDocument();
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

  it("keeps the push spinner visible while the queued Git operation is still active", async () => {
    mockRepositoryQueries();
    const pushRepository = { ...repository, upstream: "origin/main", ahead: 1 };
    vi.mocked(api.repository).mockResolvedValue(pushRepository);
    let resolveOperations:
      ((value: Awaited<ReturnType<typeof api.operations>>) => void) | undefined;
    vi.spyOn(api, "operations").mockReturnValue(
      new Promise((resolve) => {
        resolveOperations = resolve;
      }),
    );
    let resolveRun: ((value: Awaited<ReturnType<typeof api.run>>) => void) | undefined;
    const run = vi.spyOn(api, "run").mockReturnValue(
      new Promise((resolve) => {
        resolveRun = resolve;
      }),
    );
    const user = userEvent.setup();
    renderWithClient(<RepositoryHeader repositoryId="new-repository" />);

    await user.click(await screen.findByRole("button", { name: "Push" }));
    const submitting = screen.getByRole("button", { name: "Pushing repository" });
    expect(submitting).toBeDisabled();
    expect(submitting).toHaveAttribute("aria-busy", "true");
    expect(submitting.querySelector(".button-spinner")).toBeInTheDocument();

    const queued = {
      id: "push-operation-1",
      repositoryId: pushRepository.id,
      repositoryName: pushRepository.name,
      kind: "push",
      label: "Push main",
      status: "queued" as const,
      createdAt: "2026-07-28T13:56:04Z",
    };
    await act(async () => resolveRun?.(queued));

    const queuedButton = await screen.findByRole("button", { name: "Pushing repository" });
    expect(queuedButton).toBeDisabled();
    expect(queuedButton.querySelector(".button-spinner")).toBeInTheDocument();
    await user.click(queuedButton);
    expect(run).toHaveBeenCalledTimes(1);

    await act(async () => resolveOperations?.([]));
    expect(screen.getByRole("button", { name: "Pushing repository" })).toBeDisabled();
  });

  it("does not revive a push that completed before its submission response was handled", async () => {
    mockRepositoryQueries();
    const pushRepository = { ...repository, upstream: "origin/main", ahead: 1 };
    vi.mocked(api.repository).mockResolvedValue(pushRepository);
    let resolveOperations:
      ((value: Awaited<ReturnType<typeof api.operations>>) => void) | undefined;
    vi.spyOn(api, "operations").mockReturnValue(
      new Promise((resolve) => {
        resolveOperations = resolve;
      }),
    );
    let resolveRun: ((value: Awaited<ReturnType<typeof api.run>>) => void) | undefined;
    vi.spyOn(api, "run").mockReturnValue(
      new Promise((resolve) => {
        resolveRun = resolve;
      }),
    );
    const user = userEvent.setup();
    renderWithClient(<RepositoryHeader repositoryId="new-repository" />);

    await user.click(await screen.findByRole("button", { name: "Push" }));
    const queued = {
      id: "fast-push-operation",
      repositoryId: pushRepository.id,
      repositoryName: pushRepository.name,
      kind: "push",
      label: "Push main",
      status: "queued" as const,
      createdAt: "2026-07-28T13:56:04Z",
    };
    await act(async () =>
      resolveOperations?.([
        {
          ...queued,
          status: "succeeded",
          completedAt: "2026-07-28T13:56:05Z",
        },
      ]),
    );
    await act(async () => resolveRun?.(queued));

    await waitFor(() => expect(screen.getByRole("button", { name: "Push" })).toBeEnabled());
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
