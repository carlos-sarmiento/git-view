CREATE TABLE IF NOT EXISTS repositories (
    id TEXT PRIMARY KEY,
    worktree_path TEXT NOT NULL UNIQUE,
    git_dir TEXT NOT NULL,
    common_git_dir TEXT NOT NULL,
    root_id TEXT NOT NULL,
    display_name TEXT NOT NULL,
    alias TEXT NOT NULL DEFAULT '',
    group_name TEXT NOT NULL DEFAULT '',
    pinned INTEGER NOT NULL DEFAULT 0 CHECK (pinned IN (0, 1)),
    discovered_at TEXT NOT NULL,
    last_seen_at TEXT NOT NULL,
    stale INTEGER NOT NULL DEFAULT 0 CHECK (stale IN (0, 1))
);

CREATE INDEX IF NOT EXISTS repositories_root_id_idx ON repositories(root_id);
CREATE INDEX IF NOT EXISTS repositories_common_git_dir_idx ON repositories(common_git_dir);
CREATE INDEX IF NOT EXISTS repositories_attention_idx ON repositories(stale, pinned, last_seen_at);

CREATE TABLE IF NOT EXISTS operations (
    id TEXT PRIMARY KEY,
    repository_id TEXT NOT NULL,
    common_git_dir TEXT NOT NULL,
    kind TEXT NOT NULL,
    parameters_json TEXT NOT NULL,
    state TEXT NOT NULL,
    created_at TEXT NOT NULL,
    started_at TEXT,
    completed_at TEXT,
    display_command TEXT NOT NULL,
    stdout TEXT NOT NULL DEFAULT '',
    stderr TEXT NOT NULL DEFAULT '',
    output_truncated INTEGER NOT NULL DEFAULT 0 CHECK (output_truncated IN (0, 1)),
    exit_code INTEGER,
    failure_category TEXT NOT NULL DEFAULT '',
    state_before_json TEXT NOT NULL DEFAULT '{}',
    state_after_json TEXT NOT NULL DEFAULT '{}',
    follow_up_required INTEGER NOT NULL DEFAULT 0 CHECK (follow_up_required IN (0, 1)),
    FOREIGN KEY (repository_id) REFERENCES repositories(id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS operations_repo_created_idx ON operations(repository_id, created_at DESC);
CREATE INDEX IF NOT EXISTS operations_state_created_idx ON operations(state, created_at DESC);

CREATE TABLE IF NOT EXISTS scans (
    id TEXT PRIMARY KEY,
    started_at TEXT NOT NULL,
    completed_at TEXT,
    state TEXT NOT NULL,
    report_json TEXT NOT NULL DEFAULT '{}'
);

CREATE TABLE IF NOT EXISTS preferences (
    key TEXT PRIMARY KEY,
    value_json TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
