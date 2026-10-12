import { afterEach, describe, expect, it, vi } from "vitest";
import { ApiError, NetworkError, api, describeRequestFailure } from "./client";

function jsonResponse(value: unknown, status = 200) {
  return new Response(JSON.stringify(value), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("live API client", () => {
  it("loads and saves the SQLite-backed UI preference record", async () => {
    const record = {
      key: "ui" as const,
      value: { theme: "light", diffMode: "inline" },
      updatedAt: "2026-07-25T12:00:00Z",
    };
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(jsonResponse(record))
      .mockResolvedValueOnce(jsonResponse(record));
    vi.stubGlobal("fetch", fetchMock);

    await expect(api.uiPreferences()).resolves.toEqual(record);
    await expect(api.saveUIPreferences(record.value)).resolves.toEqual(record);

    expect(fetchMock.mock.calls.map(([url]) => url)).toEqual([
      "/api/v1/preferences/ui",
      "/api/v1/preferences/ui",
    ]);
    const saveInit = fetchMock.mock.calls[1]?.[1] as RequestInit;
    expect(saveInit.method).toBe("PUT");
    expect(saveInit.headers).toMatchObject({ "X-GitViewer-Request": "mutation" });
    expect(JSON.parse(String(saveInit.body))).toEqual({ value: record.value });
  });

  it("treats a missing UI preference as an uninitialized record", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(jsonResponse({ detail: "not found" }, 404)));
    await expect(api.uiPreferences()).resolves.toBeNull();
  });

  it("uses the canonical staged and unstaged diff scope query", async () => {
    const fetchMock = vi.fn().mockResolvedValue(
      jsonResponse({
        path: "web/src/app/App.tsx",
        baseline: "staged",
        binary: false,
        truncated: false,
        hunks: [],
      }),
    );
    vi.stubGlobal("fetch", fetchMock);

    await api.diff("repo-1", "web/src/app/App.tsx", "staged");

    expect(fetchMock).toHaveBeenCalledWith(
      "/api/v1/repositories/repo-1/diff?path=web%2Fsrc%2Fapp%2FApp.tsx&scope=staged&format=structured",
      expect.any(Object),
    );
  });

  it("requests the expanded bounded diff explicitly", async () => {
    const fetchMock = vi.fn().mockResolvedValue(
      jsonResponse({
        path: "README.md",
        baseline: "unstaged",
        binary: false,
        truncated: true,
        hunks: [],
      }),
    );
    vi.stubGlobal("fetch", fetchMock);

    await api.diff("repo-1", "README.md", "unstaged", true);

    expect(fetchMock).toHaveBeenCalledWith(
      "/api/v1/repositories/repo-1/diff?path=README.md&scope=unstaged&format=structured&expanded=true",
      expect.any(Object),
    );
  });

  it("sends an OpenAPI-valid all selection without an empty paths array", async () => {
    const fetchMock = vi.fn().mockResolvedValue(
      jsonResponse(
        {
          id: "op-1",
          repositoryId: "repo-1",
          kind: "stage",
          state: "queued",
          createdAt: "2026-07-25T00:00:00Z",
          displayCommand: ["stage all changes"],
          stdout: "",
          stderr: "",
          followUpRequired: false,
        },
        202,
      ),
    );
    vi.stubGlobal("fetch", fetchMock);

    await api.run("repo-1", "stage", { scope: "all", paths: [] });

    const init = fetchMock.mock.calls[0]?.[1] as RequestInit;
    expect(JSON.parse(String(init.body))).toEqual({ scope: "all" });
    expect(init.headers).toMatchObject({ "X-GitViewer-Request": "mutation" });
  });

  it("normalizes live operation safety and follow-up fields", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn().mockResolvedValue(
        jsonResponse(
          {
            id: "op-2",
            repositoryId: "repo-1",
            kind: "pull",
            state: "failed",
            createdAt: "2026-07-25T00:00:00Z",
            displayCommand: ["pull with rebase"],
            stdout: "",
            stderr: "Resolve conflicts before continuing.",
            failureCategory: "conflict",
            followUpRequired: true,
            cancellable: false,
            stateBefore: {
              capturedAt: "2026-07-25T00:00:00Z",
              headOid: "a".repeat(40),
              branch: {
                name: "main",
                detached: false,
                unborn: false,
                ahead: 0,
                behind: 1,
              },
              counts: { staged: 0, unstaged: 1, untracked: 0, conflicted: 0 },
              interrupted: {
                inProgress: false,
                continueReady: false,
                abortAvailable: false,
              },
            },
          },
          202,
        ),
      ),
    );

    const operation = await api.run("repo-1", "pull", { mode: "rebase" });

    expect(operation).toMatchObject({
      label: "pull with rebase",
      status: "failed",
      cancellable: false,
      followUpRequired: true,
      stateBefore: { branch: { name: "main" } },
    });
  });

  it("passes cancellation through to the operation-history request", async () => {
    const fetchMock = vi.fn().mockResolvedValue(jsonResponse({ operations: [] }));
    vi.stubGlobal("fetch", fetchMock);
    const controller = new AbortController();

    await expect(api.operations(controller.signal)).resolves.toEqual([]);

    expect(fetchMock).toHaveBeenCalledWith("/api/v1/operations?limit=30", expect.any(Object));
    const forwardedSignal = (fetchMock.mock.calls[0]?.[1] as RequestInit).signal as AbortSignal;
    expect(forwardedSignal.aborted).toBe(false);
    controller.abort();
    expect(forwardedSignal.aborted).toBe(true);
  });

  it("propagates a cancelled request instead of substituting mock data", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn().mockRejectedValue(new DOMException("The operation was aborted", "AbortError")),
    );
    await expect(api.operations()).rejects.toMatchObject({ name: "AbortError" });
  });

  it("falls back to the operation kind when displayCommand is null", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn().mockResolvedValue(
        jsonResponse(
          {
            id: "op-null-command",
            repositoryId: "repo-1",
            kind: "checkout",
            state: "succeeded",
            createdAt: "2026-07-25T00:00:00Z",
            completedAt: "2026-07-25T00:00:01Z",
            displayCommand: null,
            stdout: "",
            stderr: "",
          },
          202,
        ),
      ),
    );

    await expect(api.run("repo-1", "checkout", { ref: "main" })).resolves.toMatchObject({
      label: "checkout",
      status: "succeeded",
    });
  });

  it("builds a hierarchical tree from flat API paths", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn().mockResolvedValue(
        jsonResponse({
          entries: [
            { name: "App.tsx", path: "web/src/app/App.tsx", kind: "file" },
            { name: "README.md", path: "README.md", kind: "file" },
          ],
        }),
      ),
    );

    const tree = await api.tree("repo-1");
    expect(tree).toMatchObject([
      {
        name: "web",
        type: "directory",
        children: [
          {
            name: "src",
            children: [{ name: "app", children: [{ name: "App.tsx", type: "file" }] }],
          },
        ],
      },
      { name: "README.md", type: "file" },
    ]);
  });

  it("preserves the nested tree returned by the live service", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn().mockResolvedValue(
        jsonResponse({
          entries: [
            {
              name: "web",
              path: "web",
              type: "directory",
              children: [
                {
                  name: "src",
                  path: "web/src",
                  type: "directory",
                  children: [{ name: "App.tsx", path: "web/src/App.tsx", type: "file" }],
                },
              ],
            },
          ],
        }),
      ),
    );

    await expect(api.tree("repo-1")).resolves.toMatchObject([
      {
        name: "web",
        type: "directory",
        children: [
          {
            name: "src",
            type: "directory",
            children: [{ name: "App.tsx", type: "file" }],
          },
        ],
      },
    ]);
  });

  it("sorts directories before files lexicographically at every tree level", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn().mockResolvedValue(
        jsonResponse({
          entries: [
            { name: "z.txt", path: "z.txt", type: "file" },
            {
              name: "web",
              path: "web",
              type: "directory",
              children: [
                { name: "z.ts", path: "web/z.ts", type: "file" },
                {
                  name: "app",
                  path: "web/app",
                  type: "directory",
                  children: [
                    { name: "B.ts", path: "web/app/B.ts", type: "file" },
                    { name: "A.ts", path: "web/app/A.ts", type: "file" },
                  ],
                },
                { name: "alpha.ts", path: "web/alpha.ts", type: "file" },
              ],
            },
            { name: "api", path: "api", type: "directory", children: [] },
            { name: "A.txt", path: "A.txt", type: "file" },
          ],
        }),
      ),
    );

    const tree = await api.tree("repo-1");
    expect(tree.map((node) => node.name)).toEqual(["api", "web", "A.txt", "z.txt"]);
    expect(tree[1]?.children?.map((node) => node.name)).toEqual(["app", "alpha.ts", "z.ts"]);
    expect(tree[1]?.children?.[0]?.children?.map((node) => node.name)).toEqual(["A.ts", "B.ts"]);
  });

  it("preserves history cursors and fetches live commit detail and file diff", async () => {
    const sha = "a".repeat(40);
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(
        jsonResponse({
          commits: [
            {
              sha,
              shortSha: sha.slice(0, 7),
              message: "Wire history details",
              author: "Avery",
              authoredAt: "2026-07-25T00:00:00Z",
              parents: [],
              lane: 0,
              refs: [],
            },
          ],
          nextCursor: "100",
        }),
      )
      .mockResolvedValueOnce(
        jsonResponse({
          sha,
          shortSha: sha.slice(0, 7),
          message: "Wire history details",
          author: "Avery",
          authoredAt: "2026-07-25T00:00:00Z",
          parents: [],
          lane: 0,
          refs: [],
          body: "Use the live commit endpoint.",
          authorInfo: { name: "Avery", email: "avery@example.test" },
          committer: { name: "Avery", email: "avery@example.test" },
          committedAt: "2026-07-25T00:00:00Z",
          changedFiles: [{ path: "README.md", status: "modified" }],
        }),
      )
      .mockResolvedValueOnce(
        jsonResponse({
          path: "README.md",
          baseline: "commit",
          binary: false,
          truncated: false,
          hunks: [],
        }),
      );
    vi.stubGlobal("fetch", fetchMock);

    const page = await api.commits("repo-1", "50");
    const detail = await api.commit("repo-1", sha);
    const diff = await api.commitDiff("repo-1", sha, "README.md");

    expect(page.nextCursor).toBe("100");
    expect(detail.changedFiles[0]?.path).toBe("README.md");
    expect(diff.baseline).toBe("commit");
    expect(fetchMock.mock.calls.map(([url]) => url)).toEqual([
      "/api/v1/repositories/repo-1/commits?pageSize=100&cursor=50",
      `/api/v1/repositories/repo-1/commits/${sha}`,
      `/api/v1/repositories/repo-1/commits/${sha}/diff?format=structured&path=README.md`,
    ]);
  });

  it("keeps configured remote names when no remote-tracking refs exist", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn().mockResolvedValue(
        jsonResponse({
          items: [{ name: "main", kind: "local", current: true }],
          remotes: ["backup", "origin"],
        }),
      ),
    );

    await expect(api.branches("repo-1")).resolves.toMatchObject({
      items: [{ name: "main", kind: "local", current: true }],
      remotes: ["backup", "origin"],
    });
  });

  it("uses guarded discovery mutation contracts for exclusions and exact registration", async () => {
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(
        jsonResponse({
          id: "exclude-1",
          rootId: "projects",
          relativePath: "vendor/cache",
          reason: "Generated content",
          createdAt: "2026-07-25T00:00:00Z",
        }),
      )
      .mockResolvedValueOnce(new Response(null, { status: 204 }))
      .mockResolvedValueOnce(
        jsonResponse(
          {
            id: "scan-register-1",
            status: "completed",
            found: 1,
            startedAt: "2026-07-25T00:00:00Z",
          },
          202,
        ),
      );
    vi.stubGlobal("fetch", fetchMock);

    await api.createExclusion({
      rootId: "projects",
      relativePath: "vendor/cache",
      reason: "Generated content",
    });
    await api.deleteExclusion("exclude-1");
    const registration = await api.registerRepository("projects", "teams/signal-yard");

    expect(fetchMock.mock.calls.map(([url]) => url)).toEqual([
      "/api/v1/exclusions",
      "/api/v1/exclusions/exclude-1",
      "/api/v1/repositories/register",
    ]);
    const createInit = fetchMock.mock.calls[0]?.[1] as RequestInit;
    const registerInit = fetchMock.mock.calls[2]?.[1] as RequestInit;
    expect(createInit.headers).toMatchObject({ "X-GitViewer-Request": "mutation" });
    expect(JSON.parse(String(registerInit.body))).toEqual({
      rootId: "projects",
      relativePath: "teams/signal-yard",
    });
    expect(registration).toMatchObject({ status: "completed", found: 1, visited: 0 });
  });

  it("requests only the newest scan summary and normalizes its counts", async () => {
    const fetchMock = vi.fn().mockResolvedValue(
      jsonResponse({
        items: [
          {
            id: "scan-2",
            state: "succeeded",
            scope: "all-roots",
            createdAt: "2026-07-25T00:00:00Z",
            startedAt: "2026-07-25T00:00:01Z",
            completedAt: "2026-07-25T00:00:09Z",
            counters: {
              directoriesVisited: 900,
              repositoriesAdded: 0,
              repositoriesChanged: 1,
              repositoriesUnchanged: 40,
            },
            roots: [],
            skipCounts: { excluded: 910, "git-directory": 154, symlink: 48 },
            errorCount: 2,
          },
        ],
      }),
    );
    vi.stubGlobal("fetch", fetchMock);

    const scans = await api.scans();

    expect(fetchMock.mock.calls[0]?.[0]).toBe("/api/v1/scans?limit=1");
    expect(scans).toEqual([
      {
        id: "scan-2",
        status: "completed",
        visited: 900,
        found: 41,
        excluded: 910,
        inaccessible: 2,
        startedAt: "2026-07-25T00:00:01Z",
        completedAt: "2026-07-25T00:00:09Z",
      },
    ]);
  });

  it("keeps a cancelled scan terminal instead of reporting it as running", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn().mockResolvedValue(
        jsonResponse({
          items: [
            {
              id: "scan-3",
              state: "cancelled",
              scope: "all-roots",
              createdAt: "2026-07-25T00:00:00Z",
              startedAt: "2026-07-25T00:00:01Z",
              completedAt: "2026-07-25T00:00:02Z",
              cancelled: true,
              roots: [],
            },
          ],
        }),
      ),
    );

    const [scan] = await api.scans();

    expect(scan?.status).toBe("cancelled");
  });

  it("loads one scan's skip and error report", async () => {
    const fetchMock = vi.fn().mockResolvedValue(
      jsonResponse({
        id: "scan/2",
        state: "succeeded",
        scope: "all-roots",
        createdAt: "2026-07-25T00:00:00Z",
        counters: {
          directoriesVisited: 3,
          repositoriesAdded: 0,
          repositoriesChanged: 0,
          repositoriesUnchanged: 1,
        },
        roots: [],
        skipCounts: { excluded: 1 },
        errorCount: 1,
        skips: [
          { rootId: "projects", relativePath: "vendor", category: "excluded", reason: "rule" },
        ],
        errors: [{ rootId: "projects", relativePath: "locked", message: "permission denied" }],
      }),
    );
    vi.stubGlobal("fetch", fetchMock);

    const scan = await api.scan("scan/2");

    expect(fetchMock.mock.calls[0]?.[0]).toBe("/api/v1/scans/scan%2F2");
    expect(scan).toMatchObject({
      excluded: 1,
      inaccessible: 1,
      report: {
        excluded: [{ rootId: "projects", path: "vendor", reason: "rule", category: "excluded" }],
        errors: [{ rootId: "projects", path: "locked", error: "permission denied" }],
      },
    });
  });

  it("normalizes the OpenAPI scan shape returned by rescan", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn().mockResolvedValue(
        jsonResponse(
          {
            id: "scan-1",
            state: "running",
            scope: "all-roots",
            createdAt: "2026-07-25T00:00:00Z",
            startedAt: "2026-07-25T00:00:01Z",
            completedAt: null,
            counters: {
              directoriesVisited: 42,
              repositoriesAdded: 2,
              repositoriesChanged: 1,
              repositoriesUnchanged: 5,
            },
            roots: [],
            skips: [
              { rootId: "projects", relativePath: "vendor", category: "excluded", reason: "rule" },
            ],
            errors: [],
          },
          202,
        ),
      ),
    );

    await expect(api.rescan()).resolves.toMatchObject({
      id: "scan-1",
      status: "running",
      visited: 42,
      found: 8,
      excluded: 1,
      startedAt: "2026-07-25T00:00:01Z",
    });
  });
});

describe("request failure reporting", () => {
  // uiPreferences goes straight to the live request path with no mock fallback.
  async function failureFrom(response: Response | Error) {
    vi.stubGlobal(
      "fetch",
      response instanceof Error
        ? vi.fn().mockRejectedValue(response)
        : vi.fn().mockResolvedValue(response),
    );
    return api.uiPreferences().then(
      () => {
        throw new Error("expected the request to fail");
      },
      (error: unknown) => error,
    );
  }

  it("reports a rejected fetch as an unreachable server, not an HTTP error", async () => {
    const error = await failureFrom(new TypeError("Failed to fetch"));

    expect(error).toBeInstanceOf(NetworkError);
    expect((error as Error).cause).toBeInstanceOf(TypeError);
    expect(describeRequestFailure(error)).toMatchObject({
      kind: "unreachable",
      title: "GitViewer server unreachable",
    });
  });

  it("reports the browser offline state ahead of a generic network failure", async () => {
    vi.stubGlobal("navigator", { ...navigator, onLine: false });
    const error = await failureFrom(new TypeError("Failed to fetch"));

    expect(describeRequestFailure(error)).toMatchObject({
      kind: "offline",
      title: "You are offline",
    });
  });

  it("keeps a short plain-text server rejection such as an untrusted host", async () => {
    const error = await failureFrom(new Response("untrusted host\n", { status: 400 }));

    expect(error).toBeInstanceOf(ApiError);
    expect(error).toMatchObject({ status: 400, message: "untrusted host" });
    expect(describeRequestFailure(error)).toMatchObject({
      kind: "rejected",
      status: 400,
      title: "Request rejected (HTTP 400)",
      detail: "Server response: untrusted host",
    });
  });

  it("classifies authentication proxy refusals separately", async () => {
    const error = await failureFrom(
      new Response("<html><body>Sign in</body></html>", {
        status: 401,
        statusText: "Unauthorized",
      }),
    );

    expect(error).toMatchObject({ status: 401, message: "Unauthorized" });
    expect(describeRequestFailure(error)).toMatchObject({
      kind: "auth",
      title: "Access denied (HTTP 401)",
    });
  });

  it("never surfaces an HTML error page or an empty message for a server error", async () => {
    const error = await failureFrom(
      new Response("<!DOCTYPE html><html><body>Bad Gateway</body></html>", { status: 502 }),
    );

    expect(error).toMatchObject({ status: 502, message: "HTTP 502" });
    expect(describeRequestFailure(error)).toMatchObject({
      kind: "server",
      title: "Server error (HTTP 502)",
    });
  });

  it("rejects a successful non-JSON response instead of failing with a parse error", async () => {
    const error = await failureFrom(
      new Response("<html>login</html>", {
        status: 200,
        headers: { "Content-Type": "text/html; charset=utf-8" },
      }),
    );

    expect(error).toBeInstanceOf(ApiError);
    expect((error as Error).message).toBe(
      "The server returned text/html instead of GitViewer data.",
    );
  });

  it("describes a timed-out request", () => {
    expect(
      describeRequestFailure(new DOMException("Request timed out", "AbortError")),
    ).toMatchObject({ kind: "timeout", title: "GitViewer server did not respond" });
  });
});
