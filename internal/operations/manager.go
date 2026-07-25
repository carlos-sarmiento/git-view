package operations

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"
)

type State string

const (
	StateQueued    State = "queued"
	StateRunning   State = "running"
	StateSucceeded State = "succeeded"
	StateFailed    State = "failed"
	StateCancelled State = "cancelled"
)

type Record struct {
	ID               string              `json:"id"`
	RepositoryID     string              `json:"repositoryId"`
	CommonGitDir     string              `json:"commonGitDir"`
	Kind             string              `json:"kind"`
	Parameters       json.RawMessage     `json:"parameters"`
	State            State               `json:"state"`
	CreatedAt        time.Time           `json:"createdAt"`
	StartedAt        *time.Time          `json:"startedAt,omitempty"`
	CompletedAt      *time.Time          `json:"completedAt,omitempty"`
	DisplayCommand   []string            `json:"displayCommand"`
	Stdout           string              `json:"stdout"`
	Stderr           string              `json:"stderr"`
	ExitCode         *int                `json:"exitCode,omitempty"`
	FailureCategory  string              `json:"failureCategory,omitempty"`
	FollowUpRequired bool                `json:"followUpRequired"`
	Cancellable      bool                `json:"cancellable"`
	StateBefore      *RepositorySnapshot `json:"stateBefore,omitempty"`
	StateAfter       *RepositorySnapshot `json:"stateAfter,omitempty"`
}

// RepositorySnapshot is the authoritative repository state captured around a
// Git mutation. CaptureError keeps recovery records useful when state cannot
// be read without making the operation itself fail.
type RepositorySnapshot struct {
	CapturedAt   time.Time           `json:"capturedAt"`
	HeadOID      string              `json:"headOid,omitempty"`
	Branch       BranchSnapshot      `json:"branch"`
	Counts       CountsSnapshot      `json:"counts"`
	Interrupted  InterruptedSnapshot `json:"interrupted"`
	CaptureError string              `json:"captureError,omitempty"`
}

type BranchSnapshot struct {
	Name     string `json:"name,omitempty"`
	Upstream string `json:"upstream,omitempty"`
	Detached bool   `json:"detached"`
	Unborn   bool   `json:"unborn"`
	Ahead    int    `json:"ahead"`
	Behind   int    `json:"behind"`
}

type CountsSnapshot struct {
	Staged     int `json:"staged"`
	Unstaged   int `json:"unstaged"`
	Untracked  int `json:"untracked"`
	Conflicted int `json:"conflicted"`
}

type InterruptedSnapshot struct {
	Type           string `json:"type,omitempty"`
	InProgress     bool   `json:"inProgress"`
	ContinueReady  bool   `json:"continueReady"`
	AbortAvailable bool   `json:"abortAvailable"`
	CurrentStep    int    `json:"currentStep,omitempty"`
	TotalSteps     int    `json:"totalSteps,omitempty"`
	HeadOID        string `json:"headOid,omitempty"`
}

type Result struct {
	DisplayCommand   []string
	Stdout           string
	Stderr           string
	ExitCode         int
	FailureCategory  string
	FollowUpRequired bool
}

type Request struct {
	RepositoryID string
	CommonGitDir string
	Kind         string
	Parameters   any
	Cancellable  bool
	Snapshot     func(context.Context) (RepositorySnapshot, error)
	Run          func(context.Context) (Result, error)
}

type Event struct {
	Type      string `json:"type"`
	Operation Record `json:"operation"`
}

type Manager struct {
	mu          sync.RWMutex
	records     map[string]*entry
	queues      map[string]chan string
	subscribers map[uint64]chan Event
	recordHook  func(Record)
	nextID      atomic.Uint64
	nextSubID   atomic.Uint64
	closed      bool
}

type entry struct {
	record      Record
	run         func(context.Context) (Result, error)
	cancellable bool
	snapshot    func(context.Context) (RepositorySnapshot, error)
	cancel      context.CancelFunc
}

func NewManager() *Manager {
	return &Manager{
		records:     make(map[string]*entry),
		queues:      make(map[string]chan string),
		subscribers: make(map[uint64]chan Event),
	}
}

// SetRecordHook installs a persistence/observability callback invoked after
// each externally visible operation state transition.
func (m *Manager) SetRecordHook(hook func(Record)) {
	m.mu.Lock()
	m.recordHook = hook
	m.mu.Unlock()
}

func (m *Manager) Enqueue(request Request) (Record, error) {
	if request.RepositoryID == "" || request.CommonGitDir == "" || request.Kind == "" || request.Run == nil {
		return Record{}, errors.New("repository ID, common Git directory, kind, and run callback are required")
	}
	parameters, err := json.Marshal(request.Parameters)
	if err != nil {
		return Record{}, fmt.Errorf("encode operation parameters: %w", err)
	}
	now := time.Now().UTC()
	id := fmt.Sprintf("op_%d_%d", now.UnixNano(), m.nextID.Add(1))
	record := Record{
		ID:           id,
		RepositoryID: request.RepositoryID,
		CommonGitDir: request.CommonGitDir,
		Kind:         request.Kind,
		Parameters:   parameters,
		State:        StateQueued,
		CreatedAt:    now,
		Cancellable:  true,
	}

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return Record{}, errors.New("operation manager is closed")
	}
	m.records[id] = &entry{record: record, run: request.Run, cancellable: request.Cancellable, snapshot: request.Snapshot}
	queue := m.queues[request.CommonGitDir]
	if queue == nil {
		queue = make(chan string, 128)
		m.queues[request.CommonGitDir] = queue
		go m.worker(request.CommonGitDir, queue)
	}
	m.mu.Unlock()
	m.publish(Event{Type: "operation.queued", Operation: record})
	m.record(record)
	queue <- id
	return record, nil
}

func (m *Manager) Get(id string) (Record, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	item, ok := m.records[id]
	if !ok {
		return Record{}, false
	}
	return cloneRecord(item.record), true
}

func (m *Manager) List() []Record {
	m.mu.RLock()
	defer m.mu.RUnlock()
	records := make([]Record, 0, len(m.records))
	for _, item := range m.records {
		records = append(records, cloneRecord(item.record))
	}
	return records
}

func (m *Manager) Cancel(id string) (Record, error) {
	m.mu.Lock()
	item, ok := m.records[id]
	if !ok {
		m.mu.Unlock()
		return Record{}, errors.New("operation not found")
	}
	switch item.record.State {
	case StateQueued:
		now := time.Now().UTC()
		item.record.State = StateCancelled
		item.record.CompletedAt = &now
		item.record.Cancellable = false
	case StateRunning:
		if !item.cancellable || item.cancel == nil {
			m.mu.Unlock()
			return Record{}, errors.New("running operation cannot be cancelled safely")
		}
		item.cancel()
		item.record.Cancellable = false
	default:
		m.mu.Unlock()
		return Record{}, errors.New("operation is already complete")
	}
	queuedCancellation := item.record.State == StateCancelled
	snapshot := item.snapshot
	record := cloneRecord(item.record)
	m.mu.Unlock()
	if queuedCancellation && snapshot != nil {
		before := captureSnapshot(snapshot)
		after := before
		m.mu.Lock()
		if current, exists := m.records[id]; exists && current.record.State == StateCancelled {
			current.record.StateBefore = &before
			current.record.StateAfter = &after
			record = cloneRecord(current.record)
		}
		m.mu.Unlock()
	}
	m.publish(Event{Type: "operation.cancelled", Operation: record})
	m.record(record)
	return record, nil
}

func (m *Manager) Subscribe(buffer int) (<-chan Event, func()) {
	if buffer <= 0 {
		buffer = 16
	}
	id := m.nextSubID.Add(1)
	channel := make(chan Event, buffer)
	m.mu.Lock()
	m.subscribers[id] = channel
	m.mu.Unlock()
	return channel, func() {
		m.mu.Lock()
		if existing, ok := m.subscribers[id]; ok {
			delete(m.subscribers, id)
			close(existing)
		}
		m.mu.Unlock()
	}
}

func (m *Manager) Close() {
	m.mu.Lock()
	m.closed = true
	for _, item := range m.records {
		if item.cancel != nil {
			item.cancel()
		}
	}
	m.mu.Unlock()
}

func (m *Manager) worker(_ string, queue <-chan string) {
	for id := range queue {
		m.mu.Lock()
		item, ok := m.records[id]
		if !ok || item.record.State == StateCancelled {
			m.mu.Unlock()
			continue
		}
		ctx, cancel := context.WithCancel(context.Background())
		item.cancel = cancel
		snapshot := item.snapshot
		m.mu.Unlock()

		var before *RepositorySnapshot
		if snapshot != nil {
			value := captureSnapshot(snapshot)
			before = &value
		}

		m.mu.Lock()
		item, ok = m.records[id]
		if !ok || item.record.State == StateCancelled {
			cancel()
			m.mu.Unlock()
			continue
		}
		now := time.Now().UTC()
		item.record.State = StateRunning
		item.record.StartedAt = &now
		item.record.Cancellable = item.cancellable
		item.record.StateBefore = before
		running := cloneRecord(item.record)
		m.mu.Unlock()
		m.publish(Event{Type: "operation.running", Operation: running})
		m.record(running)

		result, runErr := item.run(ctx)
		wasCancelled := errors.Is(ctx.Err(), context.Canceled)
		cancel()
		var after *RepositorySnapshot
		if snapshot != nil {
			value := captureSnapshot(snapshot)
			after = &value
		}
		m.mu.Lock()
		completed := time.Now().UTC()
		item.record.CompletedAt = &completed
		item.record.DisplayCommand = append([]string(nil), result.DisplayCommand...)
		item.record.Stdout = result.Stdout
		item.record.Stderr = result.Stderr
		item.record.ExitCode = &result.ExitCode
		item.record.FailureCategory = result.FailureCategory
		item.record.FollowUpRequired = result.FollowUpRequired
		item.record.StateAfter = after
		item.record.Cancellable = false
		if wasCancelled && item.cancellable {
			item.record.State = StateCancelled
		} else if runErr != nil {
			item.record.State = StateFailed
		} else {
			item.record.State = StateSucceeded
		}
		item.cancel = nil
		finished := cloneRecord(item.record)
		m.mu.Unlock()
		m.publish(Event{Type: "operation." + string(finished.State), Operation: finished})
		m.record(finished)
	}
}

func captureSnapshot(snapshot func(context.Context) (RepositorySnapshot, error)) RepositorySnapshot {
	value, err := snapshot(context.Background())
	if value.CapturedAt.IsZero() {
		value.CapturedAt = time.Now().UTC()
	}
	if err != nil {
		value.CaptureError = err.Error()
	}
	return value
}

func (m *Manager) publish(event Event) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, subscriber := range m.subscribers {
		select {
		case subscriber <- event:
		default:
		}
	}
}

func (m *Manager) record(record Record) {
	m.mu.RLock()
	hook := m.recordHook
	m.mu.RUnlock()
	if hook != nil {
		hook(cloneRecord(record))
	}
}

func cloneRecord(record Record) Record {
	record.Parameters = append(json.RawMessage(nil), record.Parameters...)
	record.DisplayCommand = append([]string(nil), record.DisplayCommand...)
	return record
}
