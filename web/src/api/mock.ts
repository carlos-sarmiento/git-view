import type {
  Branch,
  CommitDetail,
  CommitSummary,
  FileContent,
  FileDiff,
  GitOperation,
  Exclusion,
  PublicConfig,
  RepositoryDetail,
  RepositoryStatus,
  RepositorySummary,
  ScanDetail,
  ScanSummary,
  TreeNode,
} from "./types";

const minutesAgo = (minutes: number) => new Date(Date.now() - minutes * 60_000).toISOString();

export const mockRepositories: RepositorySummary[] = [
  {
    id: "gitviewer",
    name: "gitviewer",
    alias: "GitViewer",
    path: "/home/dev/projects/gitviewer",
    rootName: "Projects",
    group: "Active builds",
    pinned: true,
    branch: "feature/frontend-shell",
    upstream: "origin/feature/frontend-shell",
    ahead: 3,
    behind: 0,
    health: "dirty",
    counts: { staged: 4, unstaged: 7, untracked: 2, conflicted: 0 },
    operationState: null,
    lastActivity: minutesAgo(4),
    remote: "origin",
    lastOperation: { kind: "fetch", state: "succeeded", completedAt: minutesAgo(7) },
  },
  {
    id: "orchard",
    name: "orchard",
    path: "/home/dev/projects/orchard",
    rootName: "Projects",
    group: "Active builds",
    pinned: true,
    branch: "main",
    upstream: "origin/main",
    ahead: 0,
    behind: 5,
    health: "attention",
    counts: { staged: 0, unstaged: 1, untracked: 0, conflicted: 2 },
    operationState: "rebase",
    lastActivity: minutesAgo(18),
    remote: "origin",
    lastOperation: { kind: "pull --rebase", state: "failed", completedAt: minutesAgo(18) },
  },
  {
    id: "site",
    name: "site-config",
    alias: "Site",
    path: "/home/dev/infra/site-config",
    rootName: "Infrastructure",
    group: "Infrastructure",
    pinned: true,
    branch: "main",
    upstream: "origin/main",
    ahead: 1,
    behind: 2,
    health: "attention",
    counts: { staged: 2, unstaged: 0, untracked: 0, conflicted: 0 },
    operationState: null,
    lastActivity: minutesAgo(43),
    remote: "origin",
    lastOperation: { kind: "push", state: "failed", completedAt: minutesAgo(43) },
  },
  {
    id: "dotfiles",
    name: "dotfiles",
    path: "/home/dev/.dotfiles",
    rootName: "Home",
    group: "Personal",
    pinned: false,
    branch: "main",
    upstream: "origin/main",
    ahead: 0,
    behind: 0,
    health: "clean",
    counts: { staged: 0, unstaged: 0, untracked: 0, conflicted: 0 },
    operationState: null,
    lastActivity: minutesAgo(128),
    remote: "origin",
    lastOperation: { kind: "fetch", state: "succeeded", completedAt: minutesAgo(29) },
  },
  {
    id: "console-worktree",
    name: "console-performance",
    path: "/home/dev/projects/orchard-worktrees/console-performance",
    rootName: "Worktrees",
    group: "Worktrees",
    pinned: false,
    branch: "perf/console-stream",
    upstream: "origin/perf/console-stream",
    ahead: 6,
    behind: 0,
    health: "dirty",
    counts: { staged: 0, unstaged: 3, untracked: 1, conflicted: 0 },
    operationState: null,
    lastActivity: minutesAgo(8),
    remote: "origin",
    lastOperation: { kind: "commit", state: "succeeded", completedAt: minutesAgo(12) },
    worktree: { isLinked: true, mainRepositoryId: "orchard" },
  },
  {
    id: "archive",
    name: "legacy-api",
    path: "/home/dev/archive/legacy-api",
    rootName: "Archive",
    group: "Archive",
    pinned: false,
    branch: "master",
    upstream: "origin/master",
    ahead: 0,
    behind: 0,
    health: "stale",
    counts: { staged: 0, unstaged: 0, untracked: 0, conflicted: 0 },
    operationState: null,
    lastActivity: minutesAgo(4600),
  },
];

export const mockStatus: RepositoryStatus = {
  repositoryId: "gitviewer",
  refreshedAt: minutesAgo(1),
  files: [
    {
      path: "web/src/app/App.tsx",
      status: "modified",
      staged: true,
      unstaged: true,
      additions: 82,
      deletions: 18,
    },
    {
      path: "web/src/styles.css",
      status: "modified",
      staged: true,
      unstaged: false,
      additions: 215,
      deletions: 42,
    },
    {
      path: "web/src/features/history/HistoryWorkspace.tsx",
      status: "added",
      staged: true,
      unstaged: false,
      additions: 146,
      deletions: 0,
    },
    {
      path: "docs/design-reference.md",
      status: "added",
      staged: true,
      unstaged: false,
      additions: 96,
      deletions: 0,
    },
    {
      path: "internal/gitstate/status.go",
      status: "modified",
      staged: false,
      unstaged: true,
      additions: 24,
      deletions: 7,
    },
    {
      path: "internal/discovery/scanner.go",
      status: "modified",
      staged: false,
      unstaged: true,
      additions: 18,
      deletions: 4,
    },
    {
      path: "api/openapi.yaml",
      status: "modified",
      staged: false,
      unstaged: true,
      additions: 44,
      deletions: 3,
    },
    {
      path: "web/src/features/files/SourceViewer.tsx",
      status: "modified",
      staged: false,
      unstaged: true,
      additions: 31,
      deletions: 12,
    },
    {
      path: "notes/fixture-edge-cases.md",
      status: "untracked",
      staged: false,
      unstaged: true,
      additions: 38,
      deletions: 0,
    },
    {
      path: "web/src/assets/grid-texture.png",
      status: "untracked",
      staged: false,
      unstaged: true,
      binary: true,
    },
  ],
};

export const mockTree: TreeNode[] = [
  {
    name: "web",
    path: "web",
    type: "directory",
    children: [
      {
        name: "src",
        path: "web/src",
        type: "directory",
        children: [
          {
            name: "app",
            path: "web/src/app",
            type: "directory",
            children: [
              { name: "App.tsx", path: "web/src/app/App.tsx", type: "file", status: "modified" },
            ],
          },
          { name: "styles.css", path: "web/src/styles.css", type: "file", status: "modified" },
          { name: "main.tsx", path: "web/src/main.tsx", type: "file" },
        ],
      },
      { name: "package.json", path: "web/package.json", type: "file" },
    ],
  },
  {
    name: "api",
    path: "api",
    type: "directory",
    children: [
      { name: "openapi.yaml", path: "api/openapi.yaml", type: "file", status: "modified" },
    ],
  },
  {
    name: "docs",
    path: "docs",
    type: "directory",
    children: [
      {
        name: "design-reference.md",
        path: "docs/design-reference.md",
        type: "file",
        status: "added",
      },
    ],
  },
  {
    name: "internal",
    path: "internal",
    type: "directory",
    children: [
      {
        name: "discovery",
        path: "internal/discovery",
        type: "directory",
        children: [
          {
            name: "scanner.go",
            path: "internal/discovery/scanner.go",
            type: "file",
            status: "modified",
          },
        ],
      },
    ],
  },
  { name: "README.md", path: "README.md", type: "file" },
];

const oldContent = `export function Workspace() {\n  return <main className="workspace">Loading...</main>;\n}\n`;
const newContent = `export function Workspace() {\n  const { selectedRepositoryId } = useUIStore();\n\n  if (!selectedRepositoryId) {\n    return <Dashboard />;\n  }\n\n  return <RepositoryWorkspace repositoryId={selectedRepositoryId} />;\n}\n`;

export const mockDiff: FileDiff = {
  path: "web/src/app/App.tsx",
  baseline: "unstaged",
  binary: false,
  truncated: false,
  oldContent,
  newContent,
  hunks: [
    {
      id: "hunk-1",
      header: "@@ -1,3 +1,11 @@",
      lines: [
        { oldNumber: 1, newNumber: 1, kind: "context", content: "export function Workspace() {" },
        {
          oldNumber: 2,
          kind: "deletion",
          content: '  return <main className="workspace">Loading...</main>;',
        },
        {
          newNumber: 2,
          kind: "addition",
          content: "  const { selectedRepositoryId } = useUIStore();",
        },
        { newNumber: 3, kind: "addition", content: "" },
        { newNumber: 4, kind: "addition", content: "  if (!selectedRepositoryId) {" },
        { newNumber: 5, kind: "addition", content: "    return <Dashboard />;" },
        { newNumber: 6, kind: "addition", content: "  }" },
        { newNumber: 7, kind: "addition", content: "" },
        {
          newNumber: 8,
          kind: "addition",
          content: "  return <RepositoryWorkspace repositoryId={selectedRepositoryId} />;",
        },
        { oldNumber: 3, newNumber: 9, kind: "context", content: "}" },
      ],
    },
  ],
};

export const mockFileContent: FileContent = {
  path: "web/src/app/App.tsx",
  language: "typescript",
  size: newContent.length,
  truncated: false,
  content: newContent,
};

export const mockCommits: CommitSummary[] = [
  {
    sha: "e684d281a0",
    shortSha: "e684d28",
    message: "Build repository discovery scanner",
    description: "Reconcile nested worktrees and explicit exclusions",
    author: "Carlos",
    authoredAt: minutesAgo(34),
    parents: ["3c917de"],
    lane: 0,
    refs: [{ name: "feature/frontend-shell", kind: "current" }],
    state: "outgoing",
    additions: 214,
    deletions: 28,
  },
  {
    sha: "3c917de6fb",
    shortSha: "3c917de",
    message: "Define strict public API contracts",
    author: "Avery",
    authoredAt: minutesAgo(96),
    parents: ["96d133a"],
    lane: 0,
    refs: [],
    state: "outgoing",
    additions: 173,
    deletions: 9,
  },
  {
    sha: "96d133afc1",
    shortSha: "96d133a",
    message: "Add Git fixture harness",
    author: "Avery",
    authoredAt: minutesAgo(220),
    parents: ["771c2ab", "28b31f0"],
    lane: 0,
    refs: [{ name: "origin/feature/frontend-shell", kind: "remote" }],
    additions: 301,
    deletions: 17,
  },
  {
    sha: "771c2ab183",
    shortSha: "771c2ab",
    message: "Scaffold GitViewer service",
    author: "Carlos",
    authoredAt: minutesAgo(540),
    parents: ["814ac00"],
    lane: 0,
    refs: [],
    additions: 458,
    deletions: 0,
  },
  {
    sha: "28b31f02ca",
    shortSha: "28b31f0",
    message: "Document discovery edge cases",
    author: "Carlos",
    authoredAt: minutesAgo(610),
    parents: ["814ac00"],
    lane: 1,
    refs: [{ name: "research/discovery", kind: "local" }],
    additions: 92,
    deletions: 2,
  },
  {
    sha: "814ac00d91",
    shortSha: "814ac00",
    message: "Initial project structure",
    author: "Carlos",
    authoredAt: minutesAgo(1440),
    parents: [],
    lane: 0,
    refs: [
      { name: "main", kind: "local" },
      { name: "origin/main", kind: "remote" },
    ],
    additions: 186,
    deletions: 0,
  },
];

export function getMockCommitDetail(sha: string): CommitDetail {
  const commit = mockCommits.find((item) => item.sha === sha) ?? mockCommits[0];
  return {
    ...commit,
    body: commit.description ?? "",
    authorInfo: { name: commit.author, email: "developer@example.test" },
    committer: { name: commit.author, email: "developer@example.test" },
    committedAt: commit.authoredAt,
    changedFiles: [
      {
        path: "web/src/app/App.tsx",
        status: "modified",
        additions: commit.additions ?? 12,
        deletions: commit.deletions ?? 3,
      },
      { path: "docs/design-reference.md", status: "added", additions: 18, deletions: 0 },
    ],
  };
}

export const mockBranches: Branch[] = [
  {
    name: "feature/frontend-shell",
    kind: "local",
    current: true,
    upstream: "origin/feature/frontend-shell",
    ahead: 3,
    behind: 0,
  },
  { name: "main", kind: "local", current: false, upstream: "origin/main", ahead: 0, behind: 0 },
  { name: "research/discovery", kind: "local", current: false, ahead: 1, behind: 0 },
  { name: "origin/main", kind: "remote", current: false, ahead: 0, behind: 0 },
  { name: "origin/feature/frontend-shell", kind: "remote", current: false, ahead: 0, behind: 0 },
];

export const mockOperations: GitOperation[] = [
  {
    id: "op-fetch",
    repositoryId: "gitviewer",
    repositoryName: "GitViewer",
    kind: "fetch",
    label: "Fetch origin",
    status: "running",
    createdAt: minutesAgo(0.2),
    phase: "Receiving objects",
    summary: "42% · 184 KiB",
  },
  {
    id: "op-push",
    repositoryId: "site",
    repositoryName: "Site",
    kind: "push",
    label: "Push main",
    status: "failed",
    createdAt: minutesAgo(43),
    completedAt: minutesAgo(43),
    durationMs: 2841,
    summary: "Remote rejected the update",
    stderr:
      "! [rejected] main -> main (non-fast-forward)\nFetch and integrate the remote changes before pushing again.",
  },
  {
    id: "op-commit",
    repositoryId: "console-worktree",
    repositoryName: "console-performance",
    kind: "commit",
    label: "Commit staged changes",
    status: "succeeded",
    createdAt: minutesAgo(12),
    completedAt: minutesAgo(12),
    durationMs: 732,
    summary: "perf: stream console output incrementally",
    stateBefore: {
      capturedAt: minutesAgo(12.1),
      headOid: "96d133afc1e3f9e3c61374f004ab67586cc32d3c",
      branch: "perf/console-stream",
      counts: { staged: 2, unstaged: 1, untracked: 0, conflicted: 0 },
      interrupted: null,
    },
    stateAfter: {
      capturedAt: minutesAgo(12),
      headOid: "e684d281a0bbf489d85ccaa5d47b1bdd727b7701",
      branch: "perf/console-stream",
      counts: { staged: 0, unstaged: 1, untracked: 0, conflicted: 0 },
      interrupted: null,
    },
  },
];

export const mockScans: ScanSummary[] = [
  {
    id: "scan-42",
    status: "completed",
    visited: 12_842,
    found: 46,
    excluded: 7,
    inaccessible: 1,
    startedAt: minutesAgo(11),
    completedAt: minutesAgo(10),
  },
];

export function getMockScanDetail(id: string): ScanDetail {
  const scan = mockScans.find((item) => item.id === id) ?? mockScans[0];
  return {
    ...scan,
    report: {
      excluded: [
        {
          rootId: "projects",
          path: "vendor/archived-sdk",
          reason: "Large generated dependency tree",
          category: "excluded",
        },
      ],
      errors: [
        {
          rootId: "infrastructure",
          path: "offline-mount",
          error: "permission denied while reading directory",
        },
      ],
    },
  };
}

export const mockPublicConfig: PublicConfig = {
  roots: [
    { id: "projects", name: "Projects" },
    { id: "infrastructure", name: "Infrastructure" },
  ],
  limits: { maxDiffBytes: 2_097_152, maxDiffLines: 20_000, maxFileViewBytes: 2_097_152 },
  refresh: { dashboardIntervalMs: 60_000, activeRepositoryDebounceMs: 250 },
};

export const mockExclusions: Exclusion[] = [
  {
    id: "exclusion-vendor",
    rootId: "projects",
    relativePath: "vendor/archived-sdk",
    reason: "Large generated dependency tree",
    createdAt: minutesAgo(1440),
  },
];

export function getMockRepository(id: string): RepositoryDetail {
  const repository = mockRepositories.find((item) => item.id === id) ?? mockRepositories[0];
  return {
    ...repository,
    gitDirectory: `${repository.path}/.git`,
    commonGitDirectory: `${repository.path}/.git`,
    worktreeLabel: id.includes("worktree") ? "Linked worktree" : undefined,
  };
}
