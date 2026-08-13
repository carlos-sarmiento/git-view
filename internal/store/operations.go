package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/carlos-sarmiento/git-view/internal/operations"
)

type OperationSummary struct {
	ID          string           `json:"id"`
	Kind        string           `json:"kind"`
	State       operations.State `json:"state"`
	CompletedAt *time.Time       `json:"completedAt,omitempty"`
}

const interruptedOperationMessage = "service restarted before operation completed; refresh repository state before retrying"

func (s *Store) SaveOperation(ctx context.Context, record operations.Record) error {
	if err := saveOperation(ctx, s.db, record); err != nil {
		return fmt.Errorf("save operation %q: %w", record.ID, err)
	}
	return nil
}

// SaveOperations atomically persists a set of operation records. It is used
// when multiple queued phases must become externally visible together or not
// at all.
func (s *Store) SaveOperations(ctx context.Context, records []operations.Record) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin operation batch: %w", err)
	}
	defer tx.Rollback()
	for _, record := range records {
		if err := saveOperation(ctx, tx, record); err != nil {
			return fmt.Errorf("save operation %q in batch: %w", record.ID, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit operation batch: %w", err)
	}
	return nil
}

type operationExecutor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func saveOperation(ctx context.Context, executor operationExecutor, record operations.Record) error {
	parameters := record.Parameters
	if len(parameters) == 0 {
		parameters = json.RawMessage(`{}`)
	}
	_, err := executor.ExecContext(ctx, `
		INSERT INTO operations (
			id, repository_id, common_git_dir, kind, parameters_json, state,
			created_at, started_at, completed_at, display_command, stdout, stderr,
			output_truncated, exit_code, failure_category, state_before_json,
			state_after_json, follow_up_required, cancellable
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			state = excluded.state,
			started_at = excluded.started_at,
			completed_at = excluded.completed_at,
			display_command = excluded.display_command,
			stdout = excluded.stdout,
			stderr = excluded.stderr,
			output_truncated = excluded.output_truncated,
			exit_code = excluded.exit_code,
			failure_category = excluded.failure_category,
			state_before_json = excluded.state_before_json,
			state_after_json = excluded.state_after_json,
			follow_up_required = excluded.follow_up_required,
			cancellable = excluded.cancellable`,
		record.ID, record.RepositoryID, record.CommonGitDir, record.Kind, string(parameters), record.State,
		formatTime(record.CreatedAt), nullableTime(record.StartedAt), nullableTime(record.CompletedAt),
		mustJSON(record.DisplayCommand), record.Stdout, record.Stderr, record.OutputTruncated, record.ExitCode,
		record.FailureCategory, snapshotJSON(record.StateBefore), snapshotJSON(record.StateAfter),
		record.FollowUpRequired, record.Cancellable,
	)
	return err
}

func (s *Store) ListOperations(ctx context.Context, limit int) ([]operations.Record, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, repository_id, common_git_dir, kind, parameters_json, state,
		       created_at, started_at, completed_at, display_command, stdout, stderr,
		       output_truncated, exit_code, failure_category, state_before_json,
		       state_after_json, follow_up_required, cancellable
		FROM operations ORDER BY created_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("list operations: %w", err)
	}
	defer rows.Close()
	records := make([]operations.Record, 0)
	for rows.Next() {
		var record operations.Record
		var parameters, displayCommand, createdAt, stateBefore, stateAfter string
		var startedAt, completedAt sql.NullString
		var exitCode sql.NullInt64
		if err := rows.Scan(
			&record.ID, &record.RepositoryID, &record.CommonGitDir, &record.Kind,
			&parameters, &record.State, &createdAt, &startedAt, &completedAt,
			&displayCommand, &record.Stdout, &record.Stderr, &record.OutputTruncated, &exitCode,
			&record.FailureCategory, &stateBefore, &stateAfter,
			&record.FollowUpRequired, &record.Cancellable,
		); err != nil {
			return nil, fmt.Errorf("scan operation row: %w", err)
		}
		record.Parameters = json.RawMessage(parameters)
		record.CreatedAt, err = time.Parse(time.RFC3339Nano, createdAt)
		if err != nil {
			return nil, fmt.Errorf("parse operation created_at: %w", err)
		}
		if startedAt.Valid {
			value, parseErr := time.Parse(time.RFC3339Nano, startedAt.String)
			if parseErr != nil {
				return nil, parseErr
			}
			record.StartedAt = &value
		}
		if completedAt.Valid {
			value, parseErr := time.Parse(time.RFC3339Nano, completedAt.String)
			if parseErr != nil {
				return nil, parseErr
			}
			record.CompletedAt = &value
		}
		if exitCode.Valid {
			value := int(exitCode.Int64)
			record.ExitCode = &value
		}
		if err := json.Unmarshal([]byte(displayCommand), &record.DisplayCommand); err != nil {
			return nil, fmt.Errorf("decode operation display command: %w", err)
		}
		if err := decodeSnapshot(stateBefore, &record.StateBefore); err != nil {
			return nil, fmt.Errorf("decode operation state before: %w", err)
		}
		if err := decodeSnapshot(stateAfter, &record.StateAfter); err != nil {
			return nil, fmt.Errorf("decode operation state after: %w", err)
		}
		records = append(records, record)
	}
	return records, rows.Err()
}

func (s *Store) GetOperation(ctx context.Context, id string) (operations.Record, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, repository_id, common_git_dir, kind, parameters_json, state,
		       created_at, started_at, completed_at, display_command, stdout, stderr,
		       output_truncated, exit_code, failure_category, state_before_json,
		       state_after_json, follow_up_required, cancellable
		FROM operations WHERE id = ?`, id)
	var record operations.Record
	var parameters, displayCommand, createdAt, stateBefore, stateAfter string
	var startedAt, completedAt sql.NullString
	var exitCode sql.NullInt64
	if err := row.Scan(
		&record.ID, &record.RepositoryID, &record.CommonGitDir, &record.Kind,
		&parameters, &record.State, &createdAt, &startedAt, &completedAt,
		&displayCommand, &record.Stdout, &record.Stderr, &record.OutputTruncated, &exitCode,
		&record.FailureCategory, &stateBefore, &stateAfter,
		&record.FollowUpRequired, &record.Cancellable,
	); err != nil {
		return operations.Record{}, err
	}
	record.Parameters = json.RawMessage(parameters)
	created, err := time.Parse(time.RFC3339Nano, createdAt)
	if err != nil {
		return operations.Record{}, fmt.Errorf("parse operation created_at: %w", err)
	}
	record.CreatedAt = created
	if startedAt.Valid {
		value, parseErr := time.Parse(time.RFC3339Nano, startedAt.String)
		if parseErr != nil {
			return operations.Record{}, fmt.Errorf("parse operation started_at: %w", parseErr)
		}
		record.StartedAt = &value
	}
	if completedAt.Valid {
		value, parseErr := time.Parse(time.RFC3339Nano, completedAt.String)
		if parseErr != nil {
			return operations.Record{}, fmt.Errorf("parse operation completed_at: %w", parseErr)
		}
		record.CompletedAt = &value
	}
	if exitCode.Valid {
		value := int(exitCode.Int64)
		record.ExitCode = &value
	}
	if err := json.Unmarshal([]byte(displayCommand), &record.DisplayCommand); err != nil {
		return operations.Record{}, fmt.Errorf("decode operation display command: %w", err)
	}
	if err := decodeSnapshot(stateBefore, &record.StateBefore); err != nil {
		return operations.Record{}, fmt.Errorf("decode operation state before: %w", err)
	}
	if err := decodeSnapshot(stateAfter, &record.StateAfter); err != nil {
		return operations.Record{}, fmt.Errorf("decode operation state after: %w", err)
	}
	return record, nil
}

// LatestTerminalOperations returns one persisted terminal operation per
// repository without introducing a dashboard N+1 query.
func (s *Store) LatestTerminalOperations(ctx context.Context) (map[string]OperationSummary, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT repository_id, id, kind, state, completed_at
		FROM (
			SELECT repository_id, id, kind, state, completed_at,
			       ROW_NUMBER() OVER (
				   PARTITION BY repository_id
				   ORDER BY COALESCE(completed_at, created_at) DESC, created_at DESC, id DESC
			       ) AS rank
			FROM operations
			WHERE state IN (?, ?, ?)
		) WHERE rank = 1`, operations.StateSucceeded, operations.StateFailed, operations.StateCancelled)
	if err != nil {
		return nil, fmt.Errorf("list latest terminal operations: %w", err)
	}
	defer rows.Close()
	result := make(map[string]OperationSummary)
	for rows.Next() {
		var repositoryID string
		var summary OperationSummary
		var completedAt sql.NullString
		if err := rows.Scan(&repositoryID, &summary.ID, &summary.Kind, &summary.State, &completedAt); err != nil {
			return nil, fmt.Errorf("scan latest terminal operation: %w", err)
		}
		if completedAt.Valid {
			value, err := time.Parse(time.RFC3339Nano, completedAt.String)
			if err != nil {
				return nil, fmt.Errorf("parse latest terminal operation completed_at: %w", err)
			}
			summary.CompletedAt = &value
		}
		result[repositoryID] = summary
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate latest terminal operations: %w", err)
	}
	return result, nil
}

// ReconcileInterruptedOperations converts operations which were persisted as
// queued or running into durable failures. In-memory callbacks and process
// state cannot survive a service restart, so leaving these rows active would
// make them permanently misleading and cancellable only in appearance.
func (s *Store) ReconcileInterruptedOperations(ctx context.Context, completedAt time.Time) (int64, error) {
	completedAt = completedAt.UTC()
	recoverySnapshot := snapshotJSON(&operations.RepositorySnapshot{
		CapturedAt:   completedAt,
		CaptureError: interruptedOperationMessage,
	})
	result, err := s.db.ExecContext(ctx, `
		UPDATE operations
		SET state = ?,
		    completed_at = ?,
		    stderr = CASE
		        WHEN stderr = '' THEN ?
		        ELSE stderr || char(10) || ?
		    END,
		    exit_code = -1,
		    failure_category = 'service_restarted',
		    state_after_json = ?,
		    follow_up_required = 1,
		    cancellable = 0
		WHERE state IN (?, ?)`,
		operations.StateFailed, formatTime(completedAt),
		interruptedOperationMessage, interruptedOperationMessage,
		recoverySnapshot, operations.StateQueued, operations.StateRunning,
	)
	if err != nil {
		return 0, fmt.Errorf("reconcile interrupted operations: %w", err)
	}
	updated, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("count reconciled interrupted operations: %w", err)
	}
	return updated, nil
}

// DeleteOperationsBefore applies configured retention only to terminal
// records. Queued/running rows are recovery evidence and are never aged out.
func (s *Store) DeleteOperationsBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	result, err := s.db.ExecContext(ctx, `
		DELETE FROM operations
		WHERE julianday(created_at) < julianday(?) AND state IN (?, ?, ?)`,
		formatStoredTime(cutoff),
		operations.StateSucceeded, operations.StateFailed, operations.StateCancelled,
	)
	if err != nil {
		return 0, fmt.Errorf("delete expired operations: %w", err)
	}
	deleted, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("count expired operations: %w", err)
	}
	return deleted, nil
}

func nullableTime(value *time.Time) any {
	if value == nil {
		return nil
	}
	return formatStoredTime(*value)
}

func mustJSON(value any) string {
	raw, err := json.Marshal(value)
	if err != nil {
		return "[]"
	}
	return string(raw)
}

func snapshotJSON(value *operations.RepositorySnapshot) string {
	if value == nil {
		return "{}"
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return "{}"
	}
	return string(raw)
}

func decodeSnapshot(raw string, destination **operations.RepositorySnapshot) error {
	if raw == "" || raw == "{}" || raw == "null" {
		return nil
	}
	var value operations.RepositorySnapshot
	if err := json.Unmarshal([]byte(raw), &value); err != nil {
		return err
	}
	*destination = &value
	return nil
}
