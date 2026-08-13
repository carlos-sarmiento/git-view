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

// ErrQueueFull is returned by Enqueue when a repository's pending-operation
// queue is saturated. It lets callers fail fast instead of blocking a request
// goroutine behind an overloaded worker.
var ErrQueueFull = errors.New("operation queue is full")

// ErrManagerClosed is returned by every admission path once shutdown starts.
var ErrManagerClosed = errors.New("operation manager is closed")

// queueDepth bounds the number of operations that may be pending for a single
// common Git directory before Enqueue rejects new work.
const queueDepth = 128

// maxRetainedTerminalRecords bounds the in-memory record cache. Terminal
// records beyond this count are evicted oldest-first; their authoritative copy
// still lives in the persistent store, so callers fall back to it for history.
const maxRetainedTerminalRecords = 1024

// defaultSnapshotTimeout bounds a single repository-state capture so a hung Git
// invocation cannot wedge a per-repository worker indefinitely.
const defaultSnapshotTimeout = 30 * time.Second

// defaultShutdownTimeout is used by tests and embedders that do not supply the
// configured Git operation timeout. The command wires its configured timeout
// explicitly.
const defaultShutdownTimeout = 30 * time.Second

// forceCancelDrainTimeout gives a context-aware callback a bounded opportunity
// to return after the graceful deadline forces cancellation.
const forceCancelDrainTimeout = time.Second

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
	OutputTruncated  bool                `json:"outputTruncated"`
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
	OutputTruncated  bool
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

const EventResync = "resync"

type Manager struct {
	mu            sync.RWMutex
	records       map[string]*entry
	terminalOrder []string
	queues        map[string]chan string
	subscribers   map[uint64]chan Event
	recordHook    func(Record) error
	batchHook     func([]Record) error
	workers       sync.WaitGroup
	snapshotWait  time.Duration
	shutdownWait  time.Duration
	nextID        atomic.Uint64
	nextSubID     atomic.Uint64
	closeOnce     sync.Once
	closeDone     chan struct{}
	closing       atomic.Bool
	closed        bool
}

type entry struct {
	record      Record
	run         func(context.Context) (Result, error)
	cancellable bool
	snapshot    func(context.Context) (RepositorySnapshot, error)
	cancel      context.CancelFunc
	forceCancel bool
}

func NewManager(shutdownTimeout ...time.Duration) *Manager {
	shutdownWait := defaultShutdownTimeout
	if len(shutdownTimeout) > 0 {
		shutdownWait = shutdownTimeout[0]
	}
	return &Manager{
		records:      make(map[string]*entry),
		queues:       make(map[string]chan string),
		subscribers:  make(map[uint64]chan Event),
		snapshotWait: defaultSnapshotTimeout,
		shutdownWait: shutdownWait,
		closeDone:    make(chan struct{}),
	}
}

// SetRecordHook installs a persistence/observability callback invoked after
// each externally visible operation state transition.
func (m *Manager) SetRecordHook(hook func(Record) error) {
	m.mu.Lock()
	m.recordHook = hook
	m.mu.Unlock()
}

// SetRecordBatchHook installs the transactional persistence callback used by
// EnqueuePair. The hook must either persist every supplied queued record or
// persist none of them.
func (m *Manager) SetRecordBatchHook(hook func([]Record) error) {
	m.mu.Lock()
	m.batchHook = hook
	m.mu.Unlock()
}

func (m *Manager) Enqueue(request Request) (Record, error) {
	if m.closing.Load() {
		return Record{}, ErrManagerClosed
	}
	record, item, err := m.prepare(request)
	if err != nil {
		return Record{}, err
	}

	m.mu.Lock()
	if m.closing.Load() || m.closed {
		m.mu.Unlock()
		return Record{}, ErrManagerClosed
	}
	queue := m.queues[request.CommonGitDir]
	if queue != nil && len(queue) == cap(queue) {
		m.mu.Unlock()
		return Record{}, ErrQueueFull
	}
	if m.recordHook != nil {
		if err := m.recordHook(cloneRecord(record)); err != nil {
			m.mu.Unlock()
			return Record{}, fmt.Errorf("persist queued operation: %w", err)
		}
	}
	m.records[record.ID] = item
	if queue == nil {
		queue = make(chan string, queueDepth)
		m.queues[request.CommonGitDir] = queue
		m.workers.Add(1)
		go m.worker(request.CommonGitDir, queue)
	}
	// Send under the manager lock so the buffered queue is fully serialized with
	// worker draining; this keeps the idle-reclaim check race-free. Publish the
	// queued event before releasing the lock so it always precedes the running
	// event the worker emits once it can acquire the lock.
	queue <- record.ID
	m.publishLocked(Event{Type: "operation.queued", Operation: cloneRecord(record)})
	m.mu.Unlock()
	return record, nil
}

// EnqueuePair atomically admits two ordered records for one common Git
// directory. The second request builder receives the first record before
// admission so it can safely express an execution-time dependency on its ID.
func (m *Manager) EnqueuePair(first Request, second func(Record) Request) ([2]Record, error) {
	var admitted [2]Record
	if m.closing.Load() {
		return admitted, ErrManagerClosed
	}
	firstRecord, firstItem, err := m.prepare(first)
	if err != nil {
		return admitted, err
	}
	if second == nil {
		return admitted, errors.New("second operation builder is required")
	}
	secondRequest := second(firstRecord)
	secondRecord, secondItem, err := m.prepare(secondRequest)
	if err != nil {
		return admitted, err
	}
	if first.CommonGitDir != secondRequest.CommonGitDir {
		return admitted, errors.New("paired operations must use the same common Git directory")
	}
	admitted = [2]Record{firstRecord, secondRecord}

	m.mu.Lock()
	if m.closing.Load() || m.closed {
		m.mu.Unlock()
		return [2]Record{}, ErrManagerClosed
	}
	queue := m.queues[first.CommonGitDir]
	available := queueDepth
	if queue != nil {
		available = cap(queue) - len(queue)
	}
	if available < len(admitted) {
		m.mu.Unlock()
		return [2]Record{}, ErrQueueFull
	}
	if m.batchHook != nil {
		batch := []Record{cloneRecord(firstRecord), cloneRecord(secondRecord)}
		if err := m.batchHook(batch); err != nil {
			m.mu.Unlock()
			return [2]Record{}, fmt.Errorf("persist paired operations: %w", err)
		}
	} else if m.recordHook != nil {
		m.mu.Unlock()
		return [2]Record{}, errors.New("atomic operation persistence is unavailable")
	}
	m.records[firstRecord.ID] = firstItem
	m.records[secondRecord.ID] = secondItem
	if queue == nil {
		queue = make(chan string, queueDepth)
		m.queues[first.CommonGitDir] = queue
		m.workers.Add(1)
		go m.worker(first.CommonGitDir, queue)
	}
	queue <- firstRecord.ID
	queue <- secondRecord.ID
	m.publishLocked(Event{Type: "operation.queued", Operation: cloneRecord(firstRecord)})
	m.publishLocked(Event{Type: "operation.queued", Operation: cloneRecord(secondRecord)})
	m.mu.Unlock()
	return admitted, nil
}

func (m *Manager) prepare(request Request) (Record, *entry, error) {
	if request.RepositoryID == "" || request.CommonGitDir == "" || request.Kind == "" || request.Run == nil {
		return Record{}, nil, errors.New("repository ID, common Git directory, kind, and run callback are required")
	}
	parameters, err := json.Marshal(request.Parameters)
	if err != nil {
		return Record{}, nil, fmt.Errorf("encode operation parameters: %w", err)
	}
	now := time.Now().UTC()
	record := Record{
		ID:           fmt.Sprintf("op_%d_%d", now.UnixNano(), m.nextID.Add(1)),
		RepositoryID: request.RepositoryID,
		CommonGitDir: request.CommonGitDir,
		Kind:         request.Kind,
		Parameters:   parameters,
		State:        StateQueued,
		CreatedAt:    now,
		Cancellable:  true,
	}
	return record, &entry{
		record: record, run: request.Run, cancellable: request.Cancellable,
		snapshot: request.Snapshot,
	}, nil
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
	if queuedCancellation {
		m.retireTerminalLocked(id)
	}
	m.mu.Unlock()
	if queuedCancellation && snapshot != nil {
		before := captureSnapshot(context.Background(), m.snapshotWait, snapshot)
		after := before
		m.mu.Lock()
		if current, exists := m.records[id]; exists && current.record.State == StateCancelled {
			current.record.StateBefore = &before
			current.record.StateAfter = &after
			record = cloneRecord(current.record)
		}
		m.mu.Unlock()
	}
	m.record(record)
	m.publish(Event{Type: "operation.cancelled", Operation: record})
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

// Close rejects new work, cancels queued and safely cancellable operations,
// allows non-cancellable work to finish until the configured graceful
// deadline, then force-cancels anything still running. Multiple callers share
// one bounded shutdown lifecycle.
func (m *Manager) Close() {
	m.closeOnce.Do(func() {
		m.closing.Store(true)
		m.close()
	})
	<-m.closeDone
}

func (m *Manager) close() {
	defer close(m.closeDone)
	var cancelled []Record
	m.mu.Lock()
	m.closed = true
	for id, item := range m.records {
		switch item.record.State {
		case StateQueued:
			now := time.Now().UTC()
			item.record.State = StateCancelled
			item.record.CompletedAt = &now
			item.record.Cancellable = false
			if item.cancel != nil {
				item.cancel()
			}
			cancelled = append(cancelled, cloneRecord(item.record))
			m.retireTerminalLocked(id)
		case StateRunning:
			if item.cancellable && item.cancel != nil {
				item.record.Cancellable = false
				item.cancel()
			}
		}
	}
	m.mu.Unlock()
	for _, record := range cancelled {
		m.record(record)
		m.publish(Event{Type: "operation.cancelled", Operation: record})
	}

	workersDone := make(chan struct{})
	go func() {
		m.workers.Wait()
		close(workersDone)
	}()
	if m.shutdownWait <= 0 {
		m.forceCancelRunning()
		m.waitForForcedCancellation(workersDone)
		return
	}
	timer := time.NewTimer(m.shutdownWait)
	defer timer.Stop()
	select {
	case <-workersDone:
		return
	case <-timer.C:
		m.forceCancelRunning()
		m.waitForForcedCancellation(workersDone)
	}
}

func (m *Manager) forceCancelRunning() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, item := range m.records {
		if item.record.State == StateRunning && item.cancel != nil {
			item.forceCancel = true
			item.record.Cancellable = false
			item.cancel()
		}
	}
}

func (m *Manager) waitForForcedCancellation(workersDone <-chan struct{}) {
	timer := time.NewTimer(forceCancelDrainTimeout)
	defer timer.Stop()
	select {
	case <-workersDone:
	case <-timer.C:
	}
}

func (m *Manager) worker(commonGitDir string, queue chan string) {
	defer m.workers.Done()
	for {
		m.mu.Lock()
		if m.closed {
			delete(m.queues, commonGitDir)
			m.mu.Unlock()
			return
		}
		var id string
		select {
		case id = <-queue:
		default:
			// The queue is drained and, because sends only happen under the
			// same lock, no new work can arrive before we release it. Reclaim
			// the worker and its queue; a later Enqueue recreates both.
			delete(m.queues, commonGitDir)
			m.mu.Unlock()
			return
		}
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
			value := captureSnapshot(ctx, m.snapshotWait, snapshot)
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
		m.record(running)
		m.publish(Event{Type: "operation.running", Operation: running})

		result, runErr := item.run(ctx)
		wasCancelled := errors.Is(ctx.Err(), context.Canceled)
		cancel()
		var after *RepositorySnapshot
		if snapshot != nil {
			value := captureSnapshot(context.Background(), m.snapshotWait, snapshot)
			after = &value
		}
		m.mu.Lock()
		completed := time.Now().UTC()
		item.record.CompletedAt = &completed
		item.record.DisplayCommand = append([]string(nil), result.DisplayCommand...)
		item.record.Stdout = result.Stdout
		item.record.Stderr = result.Stderr
		item.record.OutputTruncated = result.OutputTruncated
		item.record.ExitCode = &result.ExitCode
		item.record.FailureCategory = result.FailureCategory
		item.record.FollowUpRequired = result.FollowUpRequired
		item.record.StateAfter = after
		item.record.Cancellable = false
		if wasCancelled && (item.cancellable || item.forceCancel) {
			item.record.State = StateCancelled
		} else if runErr != nil {
			item.record.State = StateFailed
		} else {
			item.record.State = StateSucceeded
		}
		item.cancel = nil
		finished := cloneRecord(item.record)
		m.retireTerminalLocked(id)
		m.mu.Unlock()
		m.record(finished)
		m.publish(Event{Type: "operation." + string(finished.State), Operation: finished})
	}
}

// retireTerminalLocked records a terminal operation for eviction bookkeeping and
// drops the oldest terminal records once the cache exceeds its bound. Callers
// must hold m.mu. Non-terminal records are never evicted.
func (m *Manager) retireTerminalLocked(id string) {
	m.terminalOrder = append(m.terminalOrder, id)
	for len(m.terminalOrder) > maxRetainedTerminalRecords {
		oldest := m.terminalOrder[0]
		m.terminalOrder = m.terminalOrder[1:]
		if item, ok := m.records[oldest]; ok && isTerminal(item.record.State) {
			delete(m.records, oldest)
		}
	}
	// Reclaim the backing array once the live window empties.
	if len(m.terminalOrder) == 0 && cap(m.terminalOrder) > maxRetainedTerminalRecords {
		m.terminalOrder = nil
	}
}

func isTerminal(state State) bool {
	switch state {
	case StateSucceeded, StateFailed, StateCancelled:
		return true
	default:
		return false
	}
}

func captureSnapshot(ctx context.Context, timeout time.Duration, snapshot func(context.Context) (RepositorySnapshot, error)) RepositorySnapshot {
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	value, err := snapshot(ctx)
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
	m.publishLocked(event)
}

// publishLocked fans an event out to subscribers. The caller must hold either
// the read or write lock; sends are non-blocking so a slow subscriber cannot
// stall a transition.
func (m *Manager) publishLocked(event Event) {
	for _, subscriber := range m.subscribers {
		select {
		case subscriber <- event:
		default:
			replaceWithOperationResync(subscriber)
		}
	}
}

// replaceWithOperationResync collapses a full subscriber backlog to one
// explicit gap boundary. Any normal event accepted afterward is ordered behind
// this sentinel; another overflow merely replaces it with a newer sentinel.
func replaceWithOperationResync(subscriber chan Event) {
	for {
		select {
		case <-subscriber:
		default:
			subscriber <- Event{Type: EventResync}
			return
		}
	}
}

func (m *Manager) record(record Record) {
	m.mu.RLock()
	hook := m.recordHook
	m.mu.RUnlock()
	if hook != nil {
		_ = hook(cloneRecord(record))
	}
}

func cloneRecord(record Record) Record {
	record.Parameters = append(json.RawMessage(nil), record.Parameters...)
	record.DisplayCommand = append([]string(nil), record.DisplayCommand...)
	return record
}
