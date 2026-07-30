-- Normalize previously stored RFC3339 timestamps to a fixed-width, nine-digit
-- fractional UTC form so text, numeric, and julianday() orderings all agree.
-- The rewrite is lossless (it only zero-pads the fractional part) and idempotent
-- (re-running on already-normalized rows is a no-op). Rows are matched only when
-- they end in 'Z' and carry the expected 19-character date-time prefix, so any
-- unexpected value is left untouched. NULL columns do not match and are skipped.

UPDATE repositories SET discovered_at =
    substr(discovered_at, 1, 19) || '.' || substr(
        CASE WHEN substr(discovered_at, 20, 1) = '.'
             THEN substr(discovered_at, 21, length(discovered_at) - 21)
             ELSE '' END || '000000000', 1, 9) || 'Z'
WHERE substr(discovered_at, length(discovered_at), 1) = 'Z'
  AND substr(discovered_at, 20, 1) IN ('.', 'Z');

UPDATE repositories SET last_seen_at =
    substr(last_seen_at, 1, 19) || '.' || substr(
        CASE WHEN substr(last_seen_at, 20, 1) = '.'
             THEN substr(last_seen_at, 21, length(last_seen_at) - 21)
             ELSE '' END || '000000000', 1, 9) || 'Z'
WHERE substr(last_seen_at, length(last_seen_at), 1) = 'Z'
  AND substr(last_seen_at, 20, 1) IN ('.', 'Z');

UPDATE operations SET created_at =
    substr(created_at, 1, 19) || '.' || substr(
        CASE WHEN substr(created_at, 20, 1) = '.'
             THEN substr(created_at, 21, length(created_at) - 21)
             ELSE '' END || '000000000', 1, 9) || 'Z'
WHERE substr(created_at, length(created_at), 1) = 'Z'
  AND substr(created_at, 20, 1) IN ('.', 'Z');

UPDATE operations SET started_at =
    substr(started_at, 1, 19) || '.' || substr(
        CASE WHEN substr(started_at, 20, 1) = '.'
             THEN substr(started_at, 21, length(started_at) - 21)
             ELSE '' END || '000000000', 1, 9) || 'Z'
WHERE substr(started_at, length(started_at), 1) = 'Z'
  AND substr(started_at, 20, 1) IN ('.', 'Z');

UPDATE operations SET completed_at =
    substr(completed_at, 1, 19) || '.' || substr(
        CASE WHEN substr(completed_at, 20, 1) = '.'
             THEN substr(completed_at, 21, length(completed_at) - 21)
             ELSE '' END || '000000000', 1, 9) || 'Z'
WHERE substr(completed_at, length(completed_at), 1) = 'Z'
  AND substr(completed_at, 20, 1) IN ('.', 'Z');

UPDATE scans SET started_at =
    substr(started_at, 1, 19) || '.' || substr(
        CASE WHEN substr(started_at, 20, 1) = '.'
             THEN substr(started_at, 21, length(started_at) - 21)
             ELSE '' END || '000000000', 1, 9) || 'Z'
WHERE substr(started_at, length(started_at), 1) = 'Z'
  AND substr(started_at, 20, 1) IN ('.', 'Z');

UPDATE scans SET completed_at =
    substr(completed_at, 1, 19) || '.' || substr(
        CASE WHEN substr(completed_at, 20, 1) = '.'
             THEN substr(completed_at, 21, length(completed_at) - 21)
             ELSE '' END || '000000000', 1, 9) || 'Z'
WHERE substr(completed_at, length(completed_at), 1) = 'Z'
  AND substr(completed_at, 20, 1) IN ('.', 'Z');

UPDATE preferences SET updated_at =
    substr(updated_at, 1, 19) || '.' || substr(
        CASE WHEN substr(updated_at, 20, 1) = '.'
             THEN substr(updated_at, 21, length(updated_at) - 21)
             ELSE '' END || '000000000', 1, 9) || 'Z'
WHERE substr(updated_at, length(updated_at), 1) = 'Z'
  AND substr(updated_at, 20, 1) IN ('.', 'Z');

UPDATE discovery_exclusions SET created_at =
    substr(created_at, 1, 19) || '.' || substr(
        CASE WHEN substr(created_at, 20, 1) = '.'
             THEN substr(created_at, 21, length(created_at) - 21)
             ELSE '' END || '000000000', 1, 9) || 'Z'
WHERE substr(created_at, length(created_at), 1) = 'Z'
  AND substr(created_at, 20, 1) IN ('.', 'Z');

-- Support LatestTerminalOperations' per-repository "newest terminal" lookup so
-- it does not fall back to scanning every terminal row.
CREATE INDEX IF NOT EXISTS operations_repo_completed_idx
    ON operations(repository_id, completed_at DESC, created_at DESC);
