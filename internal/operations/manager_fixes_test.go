package operations

import (
	"context"
	"errors"
	"fmt"
	"runtime"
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
