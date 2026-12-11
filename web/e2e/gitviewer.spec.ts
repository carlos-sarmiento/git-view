import { execFileSync } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import process from "node:process";
import { fileURLToPath } from "node:url";
import { expect, test, type APIRequestContext, type Locator, type Page } from "@playwright/test";

const webDirectory = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const projectDirectory = path.resolve(webDirectory, "..");
const runtimeDirectory = process.env.GITVIEWER_E2E_DIR ?? path.join(projectDirectory, ".tmp/e2e");
const alphaPath = path.join(runtimeDirectory, "root/alpha-live");
const commitWorkflowPath = path.join(runtimeDirectory, "root/commit-workflow");
const publishReadyPath = path.join(runtimeDirectory, "root/publish-ready");
const publishRemotePath = path.join(runtimeDirectory, "remotes/publish-ready.git");
const remoteFlowPath = path.join(runtimeDirectory, "root/remote-flow");
const remoteFlowPeerPath = path.join(runtimeDirectory, "fixtures/remote-flow-peer");
const remoteFlowRemotePath = path.join(runtimeDirectory, "remotes/remote-flow.git");
const conflictAbortPath = path.join(runtimeDirectory, "root/conflict-abort");
const conflictContinuePath = path.join(runtimeDirectory, "root/conflict-continue");
const mutationHeaders = { "X-GitViewer-Request": "mutation" };

interface RepositorySummary {
  id: string;
  path: string;
  filesystemPath?: string;
  alias?: string;
  group?: string;
  pinned?: boolean;
  health?: string;
}

interface OperationRecord {
  id: string;
  state: "queued" | "running" | "succeeded" | "failed" | "cancelled";
  stderr: string;
  exitCode?: number;
  failureCategory?: string;
}

interface SyncOperations {
  pull: OperationRecord;
  push: OperationRecord;
}

interface InterruptedOperationState {
  active: string | null;
  canContinue: boolean;
  canAbort: boolean;
  conflicts: string[];
  stateToken: string;
}

async function repositories(request: APIRequestContext): Promise<RepositorySummary[]> {
  const response = await request.get("/api/v1/repositories");
  expect(response.ok()).toBeTruthy();
  const payload = (await response.json()) as { repositories: RepositorySummary[] };
  return payload.repositories;
}

async function alphaRepository(request: APIRequestContext): Promise<RepositorySummary> {
  return repositoryByPath(request, "alpha-live");
}

async function repositoryByPath(
  request: APIRequestContext,
  repositoryPath: string,
): Promise<RepositorySummary> {
  await expect
    .poll(async () =>
      (await repositories(request)).some((repository) => repository.path === repositoryPath),
    )
    .toBe(true);
  const repository = (await repositories(request)).find((item) => item.path === repositoryPath);
  expect(repository).toBeDefined();
  return repository!;
}

async function mutate(
  request: APIRequestContext,
  path: string,
  body?: unknown,
): Promise<OperationRecord> {
  const response = await request.post(path, {
    headers: mutationHeaders,
    ...(body === undefined ? {} : { data: body }),
  });
  expect(response.ok(), await response.text()).toBeTruthy();
  return (await response.json()) as OperationRecord;
}

async function waitForOperation(
  request: APIRequestContext,
  operationId: string,
  state: OperationRecord["state"],
): Promise<OperationRecord> {
  await expect
    .poll(async () => {
      const response = await request.get(`/api/v1/operations/${operationId}`);
      if (!response.ok()) return "missing";
      return ((await response.json()) as OperationRecord).state;
    })
    .toBe(state);
  const response = await request.get(`/api/v1/operations/${operationId}`);
  return (await response.json()) as OperationRecord;
}

async function openAlpha(page: Page): Promise<void> {
  await openRepository(page, "alpha-live");
}

async function openDashboard(page: Page): Promise<void> {
  await page.goto("/");
  const dashboardHeading = page.getByRole("heading", { name: "What needs attention?" });
  const backToDashboard = page.getByRole("button", { name: "Back to repository dashboard" });
  // A persisted repository selection renders the dashboard until the repository
  // list loads, then switches to that repository. Only trust the dashboard
  // heading once the list has loaded, or the view can change under the test.
  // One locator keeps the heading and loading checks in the same DOM query.
  const loadedDashboardHeading = page
    .locator("main.dashboard:not(:has(.repository-row--loading))")
    .getByRole("heading", { name: "What needs attention?" });
  await expect(loadedDashboardHeading.or(backToDashboard)).toBeVisible();
  if (await backToDashboard.isVisible()) await backToDashboard.click();
  await expect(dashboardHeading).toBeVisible();
}

async function openRepository(page: Page, name: string): Promise<void> {
  await openDashboard(page);
  const search = page.getByPlaceholder(
    "Search name, alias, path, branch, upstream, remote, or group",
  );
  await search.fill(name);
  const row = page
    .locator(".repository-board")
    .getByRole("button", { name: new RegExp(name, "i") });
  await expect(row).toBeVisible();
  await row.click();
  await expect(page.locator(".repository-header").getByText(name, { exact: true })).toBeVisible();
}

async function splitActionGeometry(splitAction: Locator) {
  return splitAction.evaluate((element) => {
    const primary = element.querySelector<HTMLElement>(".split-action__primary");
    const toggle = element.querySelector<HTMLElement>(".split-action__toggle");
    const icon = toggle?.querySelector<SVGElement>("svg");

    if (!primary || !toggle || !icon) throw new Error("Split action is incomplete");

    const rect = (node: Element) => {
      const bounds = node.getBoundingClientRect();
      return {
        x: bounds.x,
        y: bounds.y,
        width: bounds.width,
        height: bounds.height,
      };
    };

    return {
      group: rect(element),
      primary: rect(primary),
      toggle: rect(toggle),
      icon: rect(icon),
    };
  });
}

function runGit(args: string[]): string {
  return runGitAt(alphaPath, args);
}

function runGitAt(repositoryPath: string, args: string[]): string {
  return execFileSync("git", ["-C", repositoryPath, ...args], { encoding: "utf8" }).trim();
}

function commitFile(repositoryPath: string, file: string, contents: string, message: string): void {
  fs.writeFileSync(path.join(repositoryPath, file), `${contents}\n`, "utf8");
  runGitAt(repositoryPath, ["add", "--", file]);
  runGitAt(repositoryPath, ["commit", "-m", message]);
}

async function operationState(
  request: APIRequestContext,
  repositoryId: string,
): Promise<InterruptedOperationState> {
  const response = await request.get(`/api/v1/repositories/${repositoryId}/operation-state`);
  expect(response.ok(), await response.text()).toBeTruthy();
  return (await response.json()) as InterruptedOperationState;
}

test.describe.configure({ mode: "serial" });

test("publishes installable Chrome app metadata and a service worker", async ({
  page,
  request,
}) => {
  await page.goto("/");
  await expect(page.locator('link[rel="manifest"]')).toHaveAttribute(
    "href",
    "/manifest.webmanifest",
  );

  const manifestResponse = await request.get("/manifest.webmanifest");
  expect(manifestResponse.ok()).toBeTruthy();
  const manifest = (await manifestResponse.json()) as {
    name: string;
    display: string;
    icons: Array<{ sizes: string }>;
  };
  expect(manifest.name).toBe("GitViewer");
  expect(manifest.display).toBe("standalone");
  expect(manifest.icons.map((icon) => icon.sizes)).toEqual(
    expect.arrayContaining(["192x192", "512x512"]),
  );

  const serviceWorkerResponse = await request.get("/sw.js");
  expect(serviceWorkerResponse.ok()).toBeTruthy();
  await expect
    .poll(() => page.evaluate(() => navigator.serviceWorker.getRegistration().then(Boolean)))
    .toBe(true);
});

test("discovers, searches, and opens a real repository", async ({ page, request }) => {
  await expect.poll(async () => (await repositories(request)).length).toBeGreaterThanOrEqual(2);
  const diagnosticsResponse = await request.get("/api/v1/diagnostics");
  expect(diagnosticsResponse.ok()).toBeTruthy();
  const diagnostics = (await diagnosticsResponse.json()) as {
    database: { healthy: boolean };
    repositories: { total: number; active: number };
    watcher: { healthy: boolean; activePollers: number };
    sseClients: number;
    operations: { total: number };
  };
  expect(diagnostics.database.healthy).toBe(true);
  expect(diagnostics.repositories.total).toBeGreaterThanOrEqual(2);
  expect(diagnostics.repositories.active).toBeGreaterThanOrEqual(2);
  expect(diagnostics.watcher.healthy).toBe(true);
  expect(diagnostics.watcher.activePollers).toBeGreaterThanOrEqual(0);
  expect(diagnostics.sseClients).toBeGreaterThanOrEqual(0);
  expect(diagnostics.operations.total).toBe(0);

  await page.goto("/");
  await expect(page.getByRole("heading", { name: "What needs attention?" })).toBeVisible();
  await expect(
    page.locator(".repository-board").getByRole("button", { name: /alpha-live/i }),
  ).toBeVisible();
  await expect(
    page.locator(".repository-board").getByRole("button", { name: /beta-clean/i }),
  ).toBeVisible();

  const search = page.getByPlaceholder(
    "Search name, alias, path, branch, upstream, remote, or group",
  );
  await search.fill("alpha-live");
  await expect(
    page.locator(".repository-board").getByRole("button", { name: /alpha-live/i }),
  ).toBeVisible();
  await expect(
    page.locator(".repository-board").getByRole("button", { name: /beta-clean/i }),
  ).toHaveCount(0);

  await page
    .locator(".repository-board")
    .getByRole("button", { name: /alpha-live/i })
    .click();
  await expect(
    page.locator(".repository-header").getByText("alpha-live", { exact: true }),
  ).toBeVisible();
  await expect(page.getByText("Watching working tree and Git metadata")).toBeVisible();
});

test("keeps pull and sync split actions stable while their menus toggle", async ({ page }) => {
  await openAlpha(page);

  for (const action of ["Pull", "Sync"]) {
    const toggle = page.getByRole("button", { name: `${action} options` });
    const splitAction = toggle.locator("xpath=..");
    const closedGeometry = await splitActionGeometry(splitAction);

    await toggle.click();
    await expect(toggle).toHaveAttribute("aria-expanded", "true");
    await expect(splitAction.locator(".action-menu")).toBeVisible();
    expect(await splitActionGeometry(splitAction)).toEqual(closedGeometry);

    await toggle.focus();
    await expect(toggle).toBeFocused();
    expect(await splitActionGeometry(splitAction)).toEqual(closedGeometry);

    await toggle.click();
    await expect(toggle).toHaveAttribute("aria-expanded", "false");
    await expect(splitAction.locator(".action-menu")).toHaveCount(0);
    expect(await splitActionGeometry(splitAction)).toEqual(closedGeometry);
  }
});

test("switches repositories from the top-bar title", async ({ page }) => {
  await openAlpha(page);

  const repositoryHeader = page.locator(".repository-header");
  const alpha = await alphaRepository(page.request);
  const filesystemPath = alpha.filesystemPath ?? path.join(runtimeDirectory, "root", alpha.path);
  await expect(repositoryHeader.getByText(filesystemPath, { exact: true })).toHaveCount(0);
  await expect(
    repositoryHeader.getByRole("button", { name: "Switch repository, current alpha-live" }),
  ).toHaveAttribute("title", filesystemPath);
  await expect(
    page
      .locator(".repository-rail .rail-repository")
      .filter({ hasText: "alpha-live" })
      .getByText(filesystemPath, { exact: true }),
  ).toBeVisible();
  await expect(
    repositoryHeader.getByRole("button", { name: "Copy repository filesystem path" }),
  ).toHaveAttribute("title", `Copy repository filesystem path: ${filesystemPath}`);
  await page.getByRole("button", { name: "Switch repository, current alpha-live" }).click();

  const dialog = page.getByRole("dialog", { name: "Switch repository" });
  await expect(dialog).toBeVisible();
  await expect(dialog.getByRole("button", { name: "All" })).toHaveAttribute("aria-pressed", "true");
  await dialog.getByRole("textbox", { name: "Search repositories" }).fill("beta-clean");
  await dialog.getByRole("button", { name: /beta-clean/ }).click();

  await expect(dialog).toHaveCount(0);
  await expect(repositoryHeader.getByText("beta-clean", { exact: true })).toBeVisible();
});

test("keeps the commit composer compact above the working copy", async ({ page }) => {
  await openAlpha(page);

  const diffPane = page.locator(".changes-diff-pane");
  await expect(page.getByLabel("Commit composer", { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Collapse create commit panel" }).click();
  const commitPane = page.locator(".commit-panel-rail, .commit-panel");
  await expect(page.getByRole("button", { name: /Expand create commit panel/ })).toBeVisible();

  const collapsedDiff = await diffPane.boundingBox();
  const collapsedCommit = await commitPane.boundingBox();
  if (!collapsedDiff || !collapsedCommit) throw new Error("Collapsed panes are unavailable");

  expect(collapsedCommit.height).toBeLessThanOrEqual(36);
  expect(collapsedCommit.y).toBeCloseTo(collapsedDiff.y, 0);
  expect(collapsedCommit.x + collapsedCommit.width).toBeLessThanOrEqual(collapsedDiff.x);

  await page.getByRole("button", { name: /Expand create commit panel/ }).click();
  await expect(page.getByLabel("Commit composer")).toBeVisible();

  const expandedDiff = await diffPane.boundingBox();
  const expandedCommit = await commitPane.boundingBox();
  if (!expandedDiff || !expandedCommit) throw new Error("Expanded panes are unavailable");
  expect(expandedCommit.height).toBeLessThanOrEqual(140);
  expect(expandedCommit.y).toBeCloseTo(expandedDiff.y, 0);
  expect(expandedCommit.x + expandedCommit.width).toBeLessThanOrEqual(expandedDiff.x);
  expect(expandedDiff.height).toBeCloseTo(collapsedDiff.height, 0);
  const fileList = await page.getByLabel("Changed files").boundingBox();
  expect(fileList!.y).toBeCloseTo(expandedCommit.y + expandedCommit.height, 0);
  expect(fileList!.width).toBeCloseTo(expandedCommit.width, 0);
  expect(expandedDiff.width).toBeCloseTo(collapsedDiff.width, 0);

  await page.getByRole("button", { name: "Collapse create commit panel" }).click();
  await expect(page.getByRole("button", { name: /Expand create commit panel/ })).toBeVisible();
});

test("resizes the operations drawer from its top edge", async ({ page }) => {
  await openAlpha(page);
  const drawer = page.getByRole("complementary", { name: "Git operation history" });
  const toggle = drawer.getByRole("button", { name: /Operations/ });
  if ((await toggle.getAttribute("aria-expanded")) === "false") await toggle.click();
  const handle = page.getByRole("separator", { name: "Resize operations drawer" });
  const before = await drawer.boundingBox();
  const grip = await handle.boundingBox();
  if (!before || !grip) throw new Error("Drawer resize handle is unavailable");
  await page.mouse.move(grip.x + grip.width / 2, grip.y + grip.height / 2);
  await page.mouse.down();
  await page.mouse.move(grip.x + grip.width / 2, grip.y + grip.height / 2 - 150, { steps: 8 });
  await page.mouse.up();
  const after = await drawer.boundingBox();
  expect(after!.height).toBeCloseTo(before.height + 150, 0);
  expect(after!.y + after!.height).toBeCloseTo(page.viewportSize()!.height, 0);
  await toggle.click();
  await toggle.click();
  expect((await drawer.boundingBox())!.height).toBeCloseTo(after!.height, 0);
});

test("shows distinct staged and unstaged baselines for one mixed file", async ({ page }) => {
  await openAlpha(page);

  const staged = page.locator(".change-group.is-staged");
  const unstaged = page.locator(".change-group.is-unstaged");
  await expect(staged.getByText("Staged changes", { exact: true })).toBeVisible();
  await expect(unstaged.getByText("Unstaged changes", { exact: true })).toBeVisible();

  await staged.getByText("mixed.txt", { exact: true }).click();
  await expect(page.locator(".baseline-chip")).toHaveText("INDEX");
  await expect(page.locator(".diff-content")).toContainText("staged line");

  await unstaged.getByText("mixed.txt", { exact: true }).click();
  await expect(page.locator(".baseline-chip")).toHaveText("WORKTREE");
  await expect(page.locator(".diff-content")).toContainText("unstaged line");
});

test("wraps long diff lines by default", async ({ page }) => {
  await openAlpha(page);

  const unstaged = page.locator(".change-group.is-unstaged");
  await unstaged.getByText("wrap-long.txt", { exact: true }).click();

  const content = page.locator(".diff-content");
  await expect(content).toHaveClass(/is-wrapped/);
  await expect(page.getByRole("button", { name: "Disable line wrapping" })).toHaveAttribute(
    "aria-pressed",
    "true",
  );

  const longLine = content.locator("code", { hasText: "long-change:" }).last();
  await expect(longLine).toBeVisible();
  expect(await longLine.evaluate((element) => getComputedStyle(element).whiteSpace)).toBe(
    "pre-wrap",
  );
  expect(await longLine.evaluate((element) => element.scrollWidth <= element.clientWidth + 1)).toBe(
    true,
  );
  expect(
    await longLine.evaluate((element) => element.getBoundingClientRect().height),
  ).toBeGreaterThan(30);
});

test("shows complete content for untracked and deleted files", async ({ page }) => {
  await openAlpha(page);

  const unstaged = page.locator(".change-group.is-unstaged");
  await unstaged.getByText("stage-me.txt", { exact: true }).click();
  await expect(page.getByRole("table", { name: "Single-sided file diff" })).toBeVisible();
  await expect(page.locator(".split-diff__heading span")).toHaveCount(1);
  await expect(page.locator(".diff-cell--addition")).toHaveCount(3);
  await expect(page.locator(".diff-cell--empty")).toHaveCount(0);
  await expect(page.locator(".diff-content")).toContainText("new first line");
  await expect(page.locator(".diff-content")).toContainText("new third line");

  await unstaged.getByText("deleted-full.txt", { exact: true }).click();
  await expect(page.getByRole("table", { name: "Single-sided file diff" })).toBeVisible();
  await expect(page.locator(".split-diff__heading span")).toHaveCount(1);
  await expect(page.locator(".diff-cell--deletion")).toHaveCount(3);
  await expect(page.locator(".diff-cell--empty")).toHaveCount(0);
  await expect(page.locator(".diff-content")).toContainText("deleted first line");
  await expect(page.locator(".diff-content")).toContainText("deleted third line");
});

test("browses repository files as a hierarchical tree", async ({ page }) => {
  await openAlpha(page);
  await page.getByRole("button", { name: "Files", exact: true }).click();

  const tree = page.getByRole("tree", { name: "Repository files" });
  await expect(tree).toBeVisible();
  await expect(tree.locator(":scope > .tree-item > .tree-row .tree-row__label")).toHaveText([
    "web",
    "discard-me.txt",
    "mixed.txt",
    "README.md",
    "stage-me.txt",
    "watch.txt",
    "wrap-long.txt",
  ]);
  await expect(tree.getByRole("treeitem", { name: "web", exact: true })).toHaveAttribute(
    "aria-level",
    "1",
  );
  await expect(tree.getByRole("treeitem", { name: "src", exact: true })).toHaveCount(0);

  await tree.getByRole("treeitem", { name: "web", exact: true }).click();
  await expect(tree.getByRole("treeitem", { name: "src", exact: true })).toHaveAttribute(
    "aria-level",
    "2",
  );

  await tree.getByRole("treeitem", { name: "src", exact: true }).click();
  await tree.getByRole("treeitem", { name: "app", exact: true }).click();
  await tree.getByRole("treeitem", { name: "App.tsx", exact: true }).click();
  const breadcrumbs = page.getByRole("navigation", { name: "File breadcrumbs" });
  await expect(breadcrumbs.locator("span")).toHaveCount(4);
  await expect(breadcrumbs).toContainText("App.tsx");
  await expect(page.locator(".monaco-editor")).toBeVisible();
  await expect(page.getByText("Loading...", { exact: true })).toHaveCount(0);

  await page.getByRole("button", { name: "History", exact: true }).click();
  await page.getByRole("button", { name: "Files", exact: true }).click();
  await expect(tree.getByRole("treeitem", { name: "App.tsx", exact: true })).toBeVisible();

  await page.getByRole("button", { name: "Collapse all folders" }).click();
  await expect(tree.getByRole("treeitem", { name: "src", exact: true })).toHaveCount(0);
  await page.getByRole("button", { name: "Expand all folders" }).click();
  await expect(tree.getByRole("treeitem", { name: "App.tsx", exact: true })).toBeVisible();
});

test("captures dashboard screenshot smoke checks at target sizes", async ({ page }, testInfo) => {
  for (const viewport of [
    { width: 1024, height: 768 },
    { width: 1440, height: 900 },
    { width: 1920, height: 1080 },
  ]) {
    await page.setViewportSize(viewport);
    await page.goto("/");
    await expect(page.getByRole("heading", { name: "What needs attention?" })).toBeVisible();
    const screenshot = await page.screenshot({ fullPage: true });
    expect(screenshot.byteLength).toBeGreaterThan(50_000);
    await testInfo.attach(`dashboard-${viewport.width}x${viewport.height}`, {
      body: screenshot,
      contentType: "image/png",
    });
  }
});

test("reflects an external filesystem edit without a page reload", async ({ page }) => {
  await openAlpha(page);
  await expect(page.getByText("watch.txt", { exact: true })).toHaveCount(0);

  fs.appendFileSync(path.join(alphaPath, "watch.txt"), "external agent edit\n", "utf8");

  await expect(
    page.locator(".change-group.is-unstaged").getByText("watch.txt", { exact: true }),
  ).toBeVisible({ timeout: 25_000 });
});

test("stages, unstages, commits, creates a branch, and switches branches", async ({ request }) => {
  const repository = await alphaRepository(request);
  const endpoint = `/api/v1/repositories/${repository.id}`;

  let operation = await mutate(request, `${endpoint}/stage`, {
    scope: "files",
    paths: ["stage-me.txt"],
  });
  await waitForOperation(request, operation.id, "succeeded");
  expect(runGit(["diff", "--cached", "--name-only", "--", "stage-me.txt"])).toBe("stage-me.txt");

  operation = await mutate(request, `${endpoint}/unstage`, {
    scope: "files",
    paths: ["stage-me.txt"],
  });
  await waitForOperation(request, operation.id, "succeeded");
  expect(runGit(["diff", "--cached", "--name-only", "--", "stage-me.txt"])).toBe("");

  operation = await mutate(request, `${endpoint}/unstage`, {
    scope: "files",
    paths: ["mixed.txt"],
  });
  await waitForOperation(request, operation.id, "succeeded");
  operation = await mutate(request, `${endpoint}/stage`, {
    scope: "files",
    paths: ["stage-me.txt"],
  });
  await waitForOperation(request, operation.id, "succeeded");
  operation = await mutate(request, `${endpoint}/commits`, {
    mode: "staged",
    message: { summary: "Exercise GitViewer E2E", body: "Committed through the structured API." },
  });
  await waitForOperation(request, operation.id, "succeeded");
  expect(runGit(["log", "-1", "--pretty=%s"])).toBe("Exercise GitViewer E2E");

  operation = await mutate(request, `${endpoint}/branches`, {
    name: "e2e-created",
    source: "main",
    checkout: false,
  });
  await waitForOperation(request, operation.id, "succeeded");
  operation = await mutate(request, `${endpoint}/checkout`, { branch: "e2e-created" });
  await waitForOperation(request, operation.id, "succeeded");
  expect(runGit(["branch", "--show-current"])).toBe("e2e-created");
});

test("previews and safely discards a tracked working-tree change", async ({ request }) => {
  const repository = await alphaRepository(request);
  const endpoint = `/api/v1/repositories/${repository.id}/discard`;
  const previewResponse = await request.post(`${endpoint}/preview`, {
    headers: mutationHeaders,
    data: { mode: "tracked-to-index", paths: ["discard-me.txt"] },
  });
  expect(previewResponse.ok(), await previewResponse.text()).toBeTruthy();
  const preview = (await previewResponse.json()) as { stateToken: string };
  expect(preview.stateToken).toMatch(/^state_/);

  const operation = await mutate(request, endpoint, {
    mode: "tracked-to-index",
    paths: ["discard-me.txt"],
    confirmation: { confirmed: true, expectedStateToken: preview.stateToken },
  });
  await waitForOperation(request, operation.id, "succeeded");
  expect(fs.readFileSync(path.join(alphaPath, "discard-me.txt"), "utf8")).toBe(
    "discard baseline\n",
  );
});

test("retains actionable details for a failed Git operation", async ({ page, request }) => {
  const repository = await alphaRepository(request);
  const operation = await mutate(request, `/api/v1/repositories/${repository.id}/push`);
  const failed = await waitForOperation(request, operation.id, "failed");

  expect(failed.exitCode).not.toBe(0);
  expect(failed.failureCategory).toBeTruthy();
  expect(failed.stderr).toMatch(/push destination|remote|upstream/i);

  await page.goto("/");
  const drawer = page.getByRole("complementary", { name: "Git operation history" });
  await expect(drawer).toContainText(/1 error · past hour/i);
  const failedPush = drawer
    .getByRole("group")
    .filter({ hasText: /git push/ })
    .first();
  await expect(failedPush.getByText("Git reported", { exact: true })).toBeVisible();
  await expect(failedPush.locator("pre")).toContainText(/push destination|remote|upstream/i);
});

test("discovers and navigates a linked worktree independently", async ({ page, request }) => {
  const main = await alphaRepository(request);
  const linked = await repositoryByPath(request, "alpha-linked");
  expect(linked.id).not.toBe(main.id);

  await openRepository(page, "alpha-linked");
  await expect(page.locator(".repository-header")).toContainText(/linked worktree/i);
  await expect(page.locator(".repository-header")).toContainText("linked-e2e");
});

test("commits all tracked changes, amends once, and deletes an untracked file", async ({
  request,
}) => {
  const repository = await repositoryByPath(request, "commit-workflow");
  const endpoint = `/api/v1/repositories/${repository.id}`;

  let operation = await mutate(request, `${endpoint}/commits`, {
    mode: "all-tracked",
    message: { summary: "Commit all tracked E2E", body: "Exercises explicit all-tracked mode." },
  });
  await waitForOperation(request, operation.id, "succeeded");
  expect(runGitAt(commitWorkflowPath, ["log", "-1", "--pretty=%s"])).toBe("Commit all tracked E2E");
  expect(runGitAt(commitWorkflowPath, ["status", "--short", "--", "tracked.txt"])).toBe("");

  fs.writeFileSync(path.join(commitWorkflowPath, "tracked.txt"), "amended contents\n", "utf8");
  operation = await mutate(request, `${endpoint}/stage`, {
    scope: "files",
    paths: ["tracked.txt"],
  });
  await waitForOperation(request, operation.id, "succeeded");
  const countBeforeAmend = runGitAt(commitWorkflowPath, ["rev-list", "--count", "HEAD"]);
  operation = await mutate(request, `${endpoint}/commits`, {
    mode: "amend",
    message: { summary: "Amended tracked E2E", body: "Rewrites only the latest local commit." },
    acknowledgePublishedAmend: false,
  });
  await waitForOperation(request, operation.id, "succeeded");
  expect(runGitAt(commitWorkflowPath, ["rev-list", "--count", "HEAD"])).toBe(countBeforeAmend);
  expect(runGitAt(commitWorkflowPath, ["log", "-1", "--pretty=%s"])).toBe("Amended tracked E2E");

  const discardEndpoint = `${endpoint}/discard`;
  const previewResponse = await request.post(`${discardEndpoint}/preview`, {
    headers: mutationHeaders,
    data: { mode: "delete-untracked", paths: ["delete-untracked.txt"] },
  });
  expect(previewResponse.ok(), await previewResponse.text()).toBeTruthy();
  const preview = (await previewResponse.json()) as { stateToken: string };
  operation = await mutate(request, discardEndpoint, {
    mode: "delete-untracked",
    paths: ["delete-untracked.txt"],
    confirmation: { confirmed: true, expectedStateToken: preview.stateToken },
  });
  await waitForOperation(request, operation.id, "succeeded");
  expect(fs.existsSync(path.join(commitWorkflowPath, "delete-untracked.txt"))).toBe(false);
});

test("publishes a local branch to an empty configured bare remote", async ({ request }) => {
  const repository = await repositoryByPath(request, "publish-ready");
  const operation = await mutate(request, `/api/v1/repositories/${repository.id}/publish`, {
    remote: "origin",
    upstreamBranch: "main",
  });
  await waitForOperation(request, operation.id, "succeeded");

  expect(
    runGitAt(publishReadyPath, ["rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{u}"]),
  ).toBe("origin/main");
  const localHead = runGitAt(publishReadyPath, ["rev-parse", "HEAD"]);
  const remoteHead = execFileSync(
    "git",
    ["--git-dir", publishRemotePath, "rev-parse", "refs/heads/main"],
    {
      encoding: "utf8",
    },
  ).trim();
  expect(remoteHead).toBe(localHead);
});

test("fetches, pulls, rebases, and syncs against a deterministic local remote", async ({
  request,
}) => {
  const repository = await repositoryByPath(request, "remote-flow");
  const endpoint = `/api/v1/repositories/${repository.id}`;

  commitFile(remoteFlowPeerPath, "remote-one.txt", "first peer change", "Peer fetch update");
  runGitAt(remoteFlowPeerPath, ["push", "origin", "main"]);
  const headBeforeFetch = runGitAt(remoteFlowPath, ["rev-parse", "HEAD"]);
  let operation = await mutate(request, `${endpoint}/fetch`);
  await waitForOperation(request, operation.id, "succeeded");
  expect(runGitAt(remoteFlowPath, ["rev-parse", "HEAD"])).toBe(headBeforeFetch);
  expect(runGitAt(remoteFlowPath, ["rev-parse", "origin/main"])).not.toBe(headBeforeFetch);

  operation = await mutate(request, `${endpoint}/pull`, { mode: "configured" });
  await waitForOperation(request, operation.id, "succeeded");
  expect(fs.readFileSync(path.join(remoteFlowPath, "remote-one.txt"), "utf8")).toContain(
    "first peer change",
  );

  commitFile(remoteFlowPath, "local-only.txt", "local outgoing", "Local outgoing change");
  commitFile(remoteFlowPeerPath, "remote-two.txt", "second peer change", "Peer rebase update");
  runGitAt(remoteFlowPeerPath, ["push", "origin", "main"]);
  operation = await mutate(request, `${endpoint}/pull`, { mode: "rebase" });
  await waitForOperation(request, operation.id, "succeeded");
  expect(runGitAt(remoteFlowPath, ["log", "-1", "--pretty=%s"])).toBe("Local outgoing change");
  expect(fs.existsSync(path.join(remoteFlowPath, "remote-two.txt"))).toBe(true);

  const syncResponse = await request.post(`${endpoint}/sync`, {
    headers: mutationHeaders,
    data: { pullMode: "configured" },
  });
  expect(syncResponse.ok(), await syncResponse.text()).toBeTruthy();
  const sync = (await syncResponse.json()) as SyncOperations;
  await waitForOperation(request, sync.pull.id, "succeeded");
  await waitForOperation(request, sync.push.id, "succeeded");
  const localHead = runGitAt(remoteFlowPath, ["rev-parse", "HEAD"]);
  const remoteHead = execFileSync(
    "git",
    ["--git-dir", remoteFlowRemotePath, "rev-parse", "refs/heads/main"],
    { encoding: "utf8" },
  ).trim();
  expect(remoteHead).toBe(localHead);
});

test("reviews conflict markers, aborts one interrupted operation, and continues another", async ({
  page,
  request,
}, testInfo) => {
  const abortRepository = await repositoryByPath(request, "conflict-abort");
  const continueRepository = await repositoryByPath(request, "conflict-continue");

  await openRepository(page, "conflict-abort");
  await expect(page.getByRole("alert")).toContainText(/cherry.pick in progress/i);
  await page
    .locator(".change-group.is-unstaged")
    .getByText("conflict.txt", { exact: true })
    .click();
  await expect(page.locator(".diff-content")).toContainText(/<<<<<<<|incoming branch|main branch/i);
  const conflictScreenshot = await page.screenshot({ fullPage: true });
  expect(conflictScreenshot.byteLength).toBeGreaterThan(50_000);
  await testInfo.attach("conflict-dark-1440x900", {
    body: conflictScreenshot,
    contentType: "image/png",
  });

  const abortState = await operationState(request, abortRepository.id);
  expect(abortState.active).toBeTruthy();
  expect(abortState.canAbort).toBe(true);
  const abortOperation = await mutate(
    request,
    `/api/v1/repositories/${abortRepository.id}/operation-state/abort`,
    { confirmed: true, expectedStateToken: abortState.stateToken },
  );
  await waitForOperation(request, abortOperation.id, "succeeded");
  expect(runGitAt(conflictAbortPath, ["status", "--porcelain"])).toBe("");
  expect((await operationState(request, abortRepository.id)).active).toBeNull();

  fs.writeFileSync(path.join(conflictContinuePath, "conflict.txt"), "resolved result\n", "utf8");
  let operation = await mutate(request, `/api/v1/repositories/${continueRepository.id}/stage`, {
    scope: "files",
    paths: ["conflict.txt"],
  });
  await waitForOperation(request, operation.id, "succeeded");
  const continueState = await operationState(request, continueRepository.id);
  expect(continueState.canContinue).toBe(true);
  operation = await mutate(
    request,
    `/api/v1/repositories/${continueRepository.id}/operation-state/continue`,
  );
  await waitForOperation(request, operation.id, "succeeded");
  expect(runGitAt(conflictContinuePath, ["log", "-1", "--pretty=%s"])).toBe("Incoming conflict");
  expect((await operationState(request, continueRepository.id)).active).toBeNull();
});

test("persists alias, group, pin, diff layout, and theme preferences", async ({
  page,
  request,
}) => {
  await openRepository(page, "beta-clean");
  await page.getByRole("button", { name: "Edit repository alias and group" }).click();
  const metadataDialog = page.getByRole("dialog", { name: "Edit display metadata" });
  await metadataDialog.getByPlaceholder("beta-clean").fill("Beta Alias");
  await metadataDialog.getByPlaceholder("Active builds").fill("E2E Group");
  await metadataDialog.getByRole("button", { name: "Save metadata" }).click();
  await expect(page.locator(".repository-header")).toContainText("Beta Alias");
  await page.getByRole("button", { name: "Pin repository" }).click();

  await page.getByRole("button", { name: "Use light theme" }).click();
  await expect
    .poll(async () => {
      const response = await request.get("/api/v1/preferences/ui");
      if (!response.ok()) return "";
      const payload = (await response.json()) as { value?: { theme?: string } };
      return payload.value?.theme ?? "";
    })
    .toBe("light");
  await openRepository(page, "alpha-live");
  await page.locator(".change-group.is-unstaged").getByText("mixed.txt", { exact: true }).click();
  const diffLayout = page.getByRole("group", { name: "Diff layout" });
  await diffLayout.getByRole("button", { name: "Inline" }).click();
  await expect
    .poll(async () => {
      const response = await request.get("/api/v1/preferences/ui");
      if (!response.ok()) return false;
      const payload = (await response.json()) as {
        value?: { theme?: string; diffMode?: string };
      };
      return payload.value?.theme === "light" && payload.value.diffMode === "inline";
    })
    .toBe(true);
  await openDashboard(page);
  await expect(page.locator("html")).toHaveAttribute("data-theme", "light");
  await expect(page.locator(".repository-board")).toContainText("Beta Alias");
  await openRepository(page, "alpha-live");
  await page.locator(".change-group.is-unstaged").getByText("mixed.txt", { exact: true }).click();
  await expect(
    page.getByRole("group", { name: "Diff layout" }).getByRole("button", { name: "Inline" }),
  ).toHaveAttribute("aria-pressed", "true");

  const beta = await repositoryByPath(request, "beta-clean");
  expect(beta.alias).toBe("Beta Alias");
  expect(beta.group).toBe("E2E Group");
  expect(beta.pinned).toBe(true);
});

test("restores server-synced UI preferences after browser storage is cleared", async ({
  page,
  request,
}) => {
  await openRepository(page, "alpha-live");
  const darkThemeButton = page.getByRole("button", { name: "Use dark theme" });
  if (await darkThemeButton.isVisible()) await darkThemeButton.click();
  await expect(page.locator("html")).toHaveAttribute("data-theme", "dark");
  await page.getByRole("button", { name: "Use light theme" }).click();
  await expect(page.locator("html")).toHaveAttribute("data-theme", "light");

  await page.locator(".change-group.is-unstaged").getByText("mixed.txt", { exact: true }).click();
  const diffLayout = page.getByRole("group", { name: "Diff layout" });
  await diffLayout.getByRole("button", { name: "Inline" }).click();
  await expect(diffLayout.getByRole("button", { name: "Inline" })).toHaveAttribute(
    "aria-pressed",
    "true",
  );

  await expect
    .poll(async () => {
      const response = await request.get("/api/v1/preferences/ui");
      if (!response.ok()) return "";
      return (await response.text()).toLowerCase();
    })
    .toContain('"theme":"light"');
  await expect
    .poll(async () => {
      const response = await request.get("/api/v1/preferences/ui");
      if (!response.ok()) return "";
      return (await response.text()).toLowerCase();
    })
    .toContain('"diffmode":"inline"');

  await page.evaluate(() => localStorage.clear());
  await page.reload();
  await expect(page.locator("html")).toHaveAttribute("data-theme", "light");

  const repositoryHeader = page.locator(".repository-header");
  const dashboardHeading = page.getByRole("heading", { name: "What needs attention?" });
  await expect
    .poll(
      async () =>
        (await repositoryHeader.getByText("alpha-live", { exact: true }).isVisible()) ||
        (await dashboardHeading.isVisible()),
    )
    .toBe(true);
  if (await dashboardHeading.isVisible()) {
    const search = page.getByPlaceholder(
      "Search name, alias, path, branch, upstream, remote, or group",
    );
    await search.fill("alpha-live");
    await page
      .locator(".repository-board")
      .getByRole("button", { name: /alpha-live/i })
      .click();
  }
  await page.locator(".change-group.is-unstaged").getByText("mixed.txt", { exact: true }).click();
  await expect(
    page.getByRole("group", { name: "Diff layout" }).getByRole("button", { name: "Inline" }),
  ).toHaveAttribute("aria-pressed", "true");
});

test("refreshes unopened repository state on the dashboard", async ({ page }) => {
  await page.goto("/");
  await expect(page.getByRole("heading", { name: "What needs attention?" })).toBeVisible();
  const betaRow = page.locator(".repository-board").getByRole("button", { name: /Beta Alias/i });
  await expect(betaRow).toBeVisible();

  fs.appendFileSync(
    path.join(runtimeDirectory, "root/beta-clean/README.md"),
    "dashboard edit\n",
    "utf8",
  );
  await expect(betaRow).toContainText(/1 changed|dirty|modified/i, { timeout: 25_000 });
});

test("captures light and dark visual smoke for primary and empty/error surfaces", async ({
  page,
}, testInfo) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  const capture = async (name: string) => {
    const screenshot = await page.screenshot({ fullPage: true });
    expect(screenshot.byteLength).toBeGreaterThan(35_000);
    await testInfo.attach(name, { body: screenshot, contentType: "image/png" });
  };

  for (const theme of ["light", "dark"] as const) {
    const preferencesLoaded = page.waitForResponse(
      (response) =>
        response.request().method() === "GET" &&
        new URL(response.url()).pathname === "/api/v1/preferences/ui",
    );
    await page.goto("/");
    await preferencesLoaded;
    await expect(page.getByRole("heading", { name: "What needs attention?" })).toBeVisible();
    if ((await page.locator("html").getAttribute("data-theme")) !== theme) {
      await page
        .getByRole("button", {
          name: theme === "light" ? "Use light theme" : "Use dark theme",
        })
        .click();
    }
    await expect(page.locator("html")).toHaveAttribute("data-theme", theme);
    await capture(`dashboard-${theme}-1440x900`);

    await openRepository(page, "alpha-live");
    await capture(`changes-${theme}-1440x900`);
    await page.getByRole("button", { name: "History", exact: true }).click();
    await expect(page.locator(".history-list")).toBeVisible();
    await capture(`history-${theme}-1440x900`);
    await page.getByRole("button", { name: "Files", exact: true }).click();
    await expect(page.getByRole("tree", { name: "Repository files" })).toBeVisible();
    await capture(`files-${theme}-1440x900`);
    const operationDrawer = page.getByRole("complementary", { name: "Git operation history" });
    const operationToggle = operationDrawer.getByRole("button").first();
    if ((await operationToggle.getAttribute("aria-expanded")) !== "true") {
      await operationToggle.click();
    }
    await expect(operationToggle).toHaveAttribute("aria-expanded", "true");
    await expect(page.locator(".operation-list")).toBeVisible();
    await capture(`operation-drawer-${theme}-1440x900`);

    await page.getByRole("button", { name: "Back to repository dashboard" }).click();
    await page
      .getByPlaceholder("Search name, alias, path, branch, upstream, remote, or group")
      .fill("definitely-no-repository");
    await expect(page.getByText("No repositories in this view")).toBeVisible();
    await capture(`empty-dashboard-${theme}-1440x900`);
  }
});
