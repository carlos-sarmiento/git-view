ALTER TABLE operations ADD COLUMN cancellable INTEGER NOT NULL DEFAULT 0 CHECK (cancellable IN (0, 1));

CREATE TABLE IF NOT EXISTS discovery_exclusions (
    id TEXT PRIMARY KEY,
    root_id TEXT NOT NULL,
    relative_path TEXT NOT NULL,
    reason TEXT NOT NULL,
    created_at TEXT NOT NULL,
    UNIQUE (root_id, relative_path)
);

CREATE INDEX IF NOT EXISTS discovery_exclusions_root_idx
    ON discovery_exclusions(root_id, relative_path);
