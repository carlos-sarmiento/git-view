package operations

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"
)

func noopRun(context.Context) (Result, error) { return Result{ExitCode: 0}, nil }

// TestManagerCloseReclaimsWorkersAndQueues covers H1: Close is a real teardown
// and idle workers reclaim their queues, so nothing leaks.
func TestManagerCloseReclaimsWorkersAndQueues(t *testing.T) {
	baseline := runtime.NumGoroutine()
	manager := NewManager()
	for i := range 6 {
		record, err := manager.Enqueue(Request{
			RepositoryID: "repo", CommonGitDir: fmt.Sprintf("/git/%d", i), Kind: "noop",
			Run: noopRun,
		})
		if err != nil {
			t.Fatal(err)
		}
		waitForCompletion(t, manager, record.ID)
	}

	// Idle workers reclaim their queues once their work drains.
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		manager.mu.Lock()
		queues := len(manager.queues)
		manager.mu.Unlock()
		if queues == 0 {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	manager.mu.Lock()
	queues := len(manager.queues)
	manager.mu.Unlock()
	if queues != 0 {
		t.Fatalf("idle queues were not reclaimed: %d remain", queues)
	}

	manager.Close()
	for time.Now().Before(deadline.Add(time.Second)) {
		if runtime.NumGoroutine() <= baseline+2 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if leaked := runtime.NumGoroutine(); leaked > baseline+2 {
		t.Fatalf("worker goroutines leaked: baseline=%d after=%d", baseline, leaked)
	}
}

// TestManagerCloseStopsWorkersWithPendingWork ensures Close returns even when
// operations are still queued behind a running one, and cancels the running op.
func TestManagerCloseStopsWorkersWithPendingWork(t *testing.T) {
	manager := NewManager()
	started := make(chan struct{})
	release := make(chan struct{})
	defer close(release)
	if _, err := manager.Enqueue(Request{
		RepositoryID: "repo", CommonGitDir: "/git/common", Kind: "blocker", Cancellable: true,
		Run: func(ctx context.Context) (Result, error) {
			close(started)
			<-ctx.Done()
			return Result{ExitCode: 1}, ctx.Err()
		},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.Enqueue(Request{
		RepositoryID: "repo", CommonGitDir: "/git/common", Kind: "pending", Run: noopRun,
	}); err != nil {
		t.Fatal(err)
	}
	<-started

	done := make(chan struct{})
	go func() { manager.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Close did not return; worker teardown deadlocked")
	}
	manager.mu.Lock()
	queues := len(manager.queues)
	manager.mu.Unlock()
	if queues != 0 {
		t.Fatalf("queues not reclaimed after Close: %d", queues)
	}
}

func TestManagerCloseCancelsQueuedAndRunningCancellableWork(t *testing.T) {
	manager := NewManager(time.Second)
	started := make(chan struct{})
	running, err := manager.Enqueue(Request{
		RepositoryID: "repo", CommonGitDir: "/git/common", Kind: "running",
		Cancellable: true,
		Run: func(ctx context.Context) (Result, error) {
			close(started)
			<-ctx.Done()
			return Result{ExitCode: -1}, ctx.Err()
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	queued, err := manager.Enqueue(Request{
		RepositoryID: "repo", CommonGitDir: "/git/common", Kind: "queued", Run: noopRun,
	})
	if err != nil {
		t.Fatal(err)
	}
	<-started
	manager.Close()

	for _, id := range []string{running.ID, queued.ID} {
		record, ok := manager.Get(id)
		if !ok || record.State != StateCancelled {
			t.Fatalf("shutdown record %s = %+v, present=%v", id, record, ok)
		}
	}
}

func TestManagerCloseAllowsNonCancellableWorkToFinish(t *testing.T) {
	manager := NewManager(time.Second)
	started := make(chan struct{})
	release := make(chan struct{})
	record, err := manager.Enqueue(Request{
		RepositoryID: "repo", CommonGitDir: "/git/common", Kind: "commit",
		Run: func(context.Context) (Result, error) {
			close(started)
			<-release
			return Result{ExitCode: 0}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	<-started
	done := make(chan struct{})
	go func() {
		manager.Close()
		close(done)
	}()

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		manager.mu.RLock()
		closed := manager.closed
		manager.mu.RUnlock()
		if closed {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if _, err := manager.Enqueue(Request{
		RepositoryID: "repo", CommonGitDir: "/git/common", Kind: "late", Run: noopRun,
	}); !errors.Is(err, ErrManagerClosed) {
		t.Fatalf("Enqueue during shutdown error = %v, want ErrManagerClosed", err)
	}
	select {
	case <-done:
		t.Fatal("Close returned before non-cancellable work finished")
	case <-time.After(20 * time.Millisecond):
	}
	close(release)
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Close did not return after non-cancellable work finished")
	}
	finished, _ := manager.Get(record.ID)
	if finished.State != StateSucceeded {
		t.Fatalf("non-cancellable operation state = %s, want succeeded", finished.State)
	}
}

func TestManagerCloseForceCancelsNonCancellableWorkAtDeadline(t *testing.T) {
	manager := NewManager(20 * time.Millisecond)
	started := make(chan struct{})
	record, err := manager.Enqueue(Request{
		RepositoryID: "repo", CommonGitDir: "/git/common", Kind: "commit",
		Run: func(ctx context.Context) (Result, error) {
			close(started)
			<-ctx.Done()
			return Result{ExitCode: -1}, ctx.Err()
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	<-started
	startedClose := time.Now()
	manager.Close()
	if elapsed := time.Since(startedClose); elapsed < 15*time.Millisecond || elapsed > time.Second {
		t.Fatalf("Close elapsed = %s, want deadline-bounded cancellation", elapsed)
	}
	finished, _ := manager.Get(record.ID)
	if finished.State != StateCancelled {
		t.Fatalf("force-cancelled operation state = %s, want cancelled", finished.State)
	}
}

func TestManagerCloseIsIdempotent(t *testing.T) {
	manager := NewManager()
	done := make(chan struct{}, 2)
	for range 2 {
		go func() {
			manager.Close()
			done <- struct{}{}
		}()
	}
	for range 2 {
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Fatal("concurrent Close call did not return")
		}
	}
}

func TestManagerEnqueuePairIsAtomic(t *testing.T) {
	request := func(kind string) Request {
		return Request{RepositoryID: "repo", CommonGitDir: "/git/common", Kind: kind, Run: noopRun}
	}
	t.Run("queue full", func(t *testing.T) {
		manager := NewManager()
		started := make(chan struct{})
		release := make(chan struct{})
		defer manager.Close()
		defer close(release)
		if _, err := manager.Enqueue(Request{
			RepositoryID: "repo", CommonGitDir: "/git/common", Kind: "blocker",
			Run: func(context.Context) (Result, error) {
				close(started)
				<-release
				return Result{ExitCode: 0}, nil
			},
		}); err != nil {
			t.Fatal(err)
		}
		<-started
		for i := 0; i < queueDepth-1; i++ {
			if _, err := manager.Enqueue(request("pending")); err != nil {
				t.Fatal(err)
			}
		}
		before := len(manager.List())
		if _, err := manager.EnqueuePair(request("pull"), func(Record) Request {
			return request("push")
		}); !errors.Is(err, ErrQueueFull) {
			t.Fatalf("EnqueuePair error = %v, want ErrQueueFull", err)
		}
		if after := len(manager.List()); after != before {
			t.Fatalf("record count after rejected pair = %d, want %d", after, before)
		}
	})

	t.Run("persistence error", func(t *testing.T) {
		manager := NewManager()
		defer manager.Close()
		manager.SetRecordBatchHook(func([]Record) error { return errors.New("store unavailable") })
		if _, err := manager.EnqueuePair(request("pull"), func(Record) Request {
			return request("push")
		}); err == nil || !strings.Contains(err.Error(), "store unavailable") {
			t.Fatalf("EnqueuePair error = %v, want persistence error", err)
		}
		if records := manager.List(); len(records) != 0 {
			t.Fatalf("records admitted after persistence error: %+v", records)
		}
	})

	t.Run("success persists one batch", func(t *testing.T) {
		manager := NewManager()
		defer manager.Close()
		var persisted []Record
		manager.SetRecordBatchHook(func(records []Record) error {
			persisted = append(persisted, records...)
			return nil
		})
		admitted, err := manager.EnqueuePair(request("pull"), func(Record) Request {
			return request("push")
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(persisted) != 2 || persisted[0].ID != admitted[0].ID || persisted[1].ID != admitted[1].ID {
			t.Fatalf("persisted batch = %+v, admitted = %+v", persisted, admitted)
		}
	})

	t.Run("shutdown", func(t *testing.T) {
		manager := NewManager()
		manager.Close()
		if _, err := manager.EnqueuePair(request("pull"), func(Record) Request {
			return request("push")
		}); !errors.Is(err, ErrManagerClosed) {
			t.Fatalf("EnqueuePair error = %v, want ErrManagerClosed", err)
		}
		if records := manager.List(); len(records) != 0 {
			t.Fatalf("records admitted after shutdown: %+v", records)
		}
	})
}

// TestManagerEnqueueRejectsWhenQueueFull covers M5: a saturated per-repository
// queue fails fast instead of blocking the caller.
func TestManagerEnqueueRejectsWhenQueueFull(t *testing.T) {
	manager := NewManager()
	defer manager.Close()
	started := make(chan struct{})
	release := make(chan struct{})
	defer close(release)
	if _, err := manager.Enqueue(Request{
		RepositoryID: "repo", CommonGitDir: "/git/common", Kind: "blocker",
		Run: func(context.Context) (Result, error) {
			close(started)
			<-release
			return Result{ExitCode: 0}, nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	<-started

	for i := range queueDepth {
		if _, err := manager.Enqueue(Request{
			RepositoryID: "repo", CommonGitDir: "/git/common", Kind: "pending", Run: noopRun,
		}); err != nil {
			t.Fatalf("unexpected error filling queue at %d: %v", i, err)
		}
	}
	if _, err := manager.Enqueue(Request{
		RepositoryID: "repo", CommonGitDir: "/git/common", Kind: "overflow", Run: noopRun,
	}); !errors.Is(err, ErrQueueFull) {
		t.Fatalf("Enqueue error = %v, want ErrQueueFull", err)
	}
}

// TestManagerRejectsEnqueueAfterClose covers L6.
func TestManagerRejectsEnqueueAfterClose(t *testing.T) {
	manager := NewManager()
	manager.Close()
	if _, err := manager.Enqueue(Request{
		RepositoryID: "repo", CommonGitDir: "/git/common", Kind: "noop", Run: noopRun,
	}); err == nil {
		t.Fatal("Enqueue succeeded after Close")
	}
}

func TestManagerRejectsEnqueueWhenQueuedPersistenceFails(t *testing.T) {
	manager := NewManager()
	defer manager.Close()
	manager.SetRecordHook(func(Record) error { return errors.New("store unavailable") })
	if record, err := manager.Enqueue(Request{
		RepositoryID: "repo", CommonGitDir: "/git/common", Kind: "noop", Run: noopRun,
	}); err == nil || !strings.Contains(err.Error(), "store unavailable") {
		t.Fatalf("Enqueue record=%+v error=%v, want persistence error", record, err)
	}
	if records := manager.List(); len(records) != 0 {
		t.Fatalf("record admitted after persistence failure: %+v", records)
	}
}

// TestManagerBoundsSnapshotCapture covers M2: a hung snapshot is bounded by a
// timeout instead of wedging the worker forever.
func TestManagerBoundsSnapshotCapture(t *testing.T) {
	manager := NewManager()
	manager.snapshotWait = 20 * time.Millisecond
	defer manager.Close()
	snapshot := func(ctx context.Context) (RepositorySnapshot, error) {
		<-ctx.Done()
		return RepositorySnapshot{}, ctx.Err()
	}
	record, err := manager.Enqueue(Request{
		RepositoryID: "repo", CommonGitDir: "/git/common", Kind: "fetch", Cancellable: true,
		Snapshot: snapshot, Run: noopRun,
	})
	if err != nil {
		t.Fatal(err)
	}
	waitForCompletion(t, manager, record.ID)
	finished, _ := manager.Get(record.ID)
	if finished.State != StateSucceeded {
		t.Fatalf("operation state = %s, want succeeded", finished.State)
	}
	if finished.StateBefore == nil || finished.StateBefore.CaptureError == "" {
		t.Fatalf("before-snapshot capture was not bounded: %+v", finished.StateBefore)
	}
	if finished.StateAfter == nil || finished.StateAfter.CaptureError == "" {
		t.Fatalf("after-snapshot capture was not bounded: %+v", finished.StateAfter)
	}
}

// TestManagerEvictsOldestTerminalRecords covers the H1 record-cache bound.
func TestManagerEvictsOldestTerminalRecords(t *testing.T) {
	manager := NewManager()
	defer manager.Close()
	first, err := manager.Enqueue(Request{
		RepositoryID: "repo", CommonGitDir: "/git/common", Kind: "noop", Run: noopRun,
	})
	if err != nil {
		t.Fatal(err)
	}
	waitForCompletion(t, manager, first.ID)

	// Add a full cache worth of terminal records; the oldest (first) is evicted.
	manager.mu.Lock()
	for i := range maxRetainedTerminalRecords {
		id := fmt.Sprintf("synthetic_%d", i)
		manager.records[id] = &entry{record: Record{ID: id, State: StateSucceeded}}
		manager.retireTerminalLocked(id)
	}
	_, present := manager.records[first.ID]
	manager.mu.Unlock()
	if present {
		t.Fatal("oldest terminal record was not evicted once the cache was full")
	}
	if _, ok := manager.Get(first.ID); ok {
		t.Fatal("evicted record is still retrievable in memory")
	}
}
