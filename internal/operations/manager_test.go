package operations

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestManagerCapturesSnapshotsForSuccessAndFailure(t *testing.T) {
	manager := NewManager()
	defer manager.Close()
	var captures atomic.Int32
	snapshot := func(context.Context) (RepositorySnapshot, error) {
		index := captures.Add(1)
		return RepositorySnapshot{HeadOID: string(rune('a' + index - 1))}, nil
	}
	for _, test := range []struct {
		kind string
		err  error
		want State
	}{
		{kind: "success", want: StateSucceeded},
		{kind: "failure", err: errors.New("failed"), want: StateFailed},
	} {
		record, err := manager.Enqueue(Request{
			RepositoryID: "repo", CommonGitDir: "/git/common", Kind: test.kind,
			Cancellable: true, Snapshot: snapshot,
			Run: func(context.Context) (Result, error) { return Result{ExitCode: 1}, test.err },
		})
		if err != nil {
			t.Fatal(err)
		}
		waitForCompletion(t, manager, record.ID)
		finished, _ := manager.Get(record.ID)
		if finished.State != test.want || finished.StateBefore == nil || finished.StateAfter == nil {
			t.Fatalf("%s operation = %+v", test.kind, finished)
		}
		if finished.StateBefore.HeadOID == finished.StateAfter.HeadOID {
			t.Fatalf("%s snapshots were not captured independently: %+v", test.kind, finished)
		}
		if finished.Cancellable {
			t.Fatalf("completed operation remained cancellable: %+v", finished)
		}
	}
}

func TestManagerPublishesImmediateFailureTransitionsInOrder(t *testing.T) {
	manager := NewManager()
	defer manager.Close()
	events, unsubscribe := manager.Subscribe(8)
	defer unsubscribe()

	record, err := manager.Enqueue(Request{
		RepositoryID: "repo", CommonGitDir: "/git/common", Kind: "stage",
		Run: func(context.Context) (Result, error) {
			return Result{ExitCode: 128, Stderr: "index.lock exists"}, errors.New("failed")
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	want := []struct {
		typeName string
		state    State
	}{
		{typeName: "operation.queued", state: StateQueued},
		{typeName: "operation.running", state: StateRunning},
		{typeName: "operation.failed", state: StateFailed},
	}
	for _, expected := range want {
		select {
		case event := <-events:
			if event.Type != expected.typeName || event.Operation.ID != record.ID || event.Operation.State != expected.state {
				t.Fatalf("operation event = %+v, want type=%s id=%s state=%s", event, expected.typeName, record.ID, expected.state)
			}
			if expected.state == StateFailed && (event.Operation.CompletedAt == nil || event.Operation.Cancellable) {
				t.Fatalf("terminal operation event = %+v", event.Operation)
			}
		case <-time.After(time.Second):
			t.Fatalf("timed out waiting for %s", expected.typeName)
		}
	}
}

func TestManagerRecordsTerminalTransitionBeforePublishing(t *testing.T) {
	manager := NewManager()
	defer manager.Close()
	events, unsubscribe := manager.Subscribe(8)
	defer unsubscribe()

	terminalHookStarted := make(chan struct{})
	releaseTerminalHook := make(chan struct{})
	defer func() {
		select {
		case <-releaseTerminalHook:
		default:
			close(releaseTerminalHook)
		}
	}()
	manager.SetRecordHook(func(record Record) error {
		if record.State != StateFailed {
			return nil
		}
		close(terminalHookStarted)
		<-releaseTerminalHook
		return nil
	})

	_, err := manager.Enqueue(Request{
		RepositoryID: "repo", CommonGitDir: "/git/common", Kind: "stage",
		Run: func(context.Context) (Result, error) {
			return Result{ExitCode: 128}, errors.New("failed")
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	for _, wantType := range []string{"operation.queued", "operation.running"} {
		select {
		case event := <-events:
			if event.Type != wantType {
				t.Fatalf("operation event type = %q, want %q", event.Type, wantType)
			}
		case <-time.After(time.Second):
			t.Fatalf("timed out waiting for %s", wantType)
		}
	}

	select {
	case <-terminalHookStarted:
	case <-time.After(time.Second):
		t.Fatal("terminal record hook was not called")
	}
	select {
	case event := <-events:
		close(releaseTerminalHook)
		t.Fatalf("terminal event was published before its record hook completed: %+v", event)
	case <-time.After(50 * time.Millisecond):
	}

	close(releaseTerminalHook)
	select {
	case event := <-events:
		if event.Type != "operation.failed" || event.Operation.State != StateFailed {
			t.Fatalf("terminal operation event = %+v", event)
		}
	case <-time.After(time.Second):
		t.Fatal("terminal event was not published after its record hook completed")
	}
}

func TestManagerExposesCancellableByState(t *testing.T) {
	manager := NewManager()
	defer manager.Close()
	started := make(chan struct{})
	release := make(chan struct{})
	record, err := manager.Enqueue(Request{
		RepositoryID: "repo", CommonGitDir: "/git/common", Kind: "fetch", Cancellable: true,
		Run: func(context.Context) (Result, error) {
			close(started)
			<-release
			return Result{ExitCode: 0}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !record.Cancellable {
		t.Fatal("queued operation must be cancellable")
	}
	<-started
	running, _ := manager.Get(record.ID)
	if running.State != StateRunning || !running.Cancellable {
		t.Fatalf("running operation = %+v", running)
	}
	close(release)
	waitForCompletion(t, manager, record.ID)
	finished, _ := manager.Get(record.ID)
	if finished.Cancellable {
		t.Fatalf("terminal operation = %+v", finished)
	}
}

func TestManagerSerializesSameCommonGitDirectory(t *testing.T) {
	manager := NewManager()
	defer manager.Close()
	var active atomic.Int32
	var maximum atomic.Int32
	var orderMu sync.Mutex
	var order []string
	run := func(name string) func(context.Context) (Result, error) {
		return func(context.Context) (Result, error) {
			current := active.Add(1)
			for current > maximum.Load() && !maximum.CompareAndSwap(maximum.Load(), current) {
			}
			orderMu.Lock()
			order = append(order, "start:"+name)
			orderMu.Unlock()
			time.Sleep(25 * time.Millisecond)
			orderMu.Lock()
			order = append(order, "end:"+name)
			orderMu.Unlock()
			active.Add(-1)
			return Result{ExitCode: 0}, nil
		}
	}
	first, err := manager.Enqueue(Request{RepositoryID: "repo", CommonGitDir: "/git/common", Kind: "stage", Run: run("first")})
	if err != nil {
		t.Fatal(err)
	}
	second, err := manager.Enqueue(Request{RepositoryID: "repo", CommonGitDir: "/git/common", Kind: "commit", Run: run("second")})
	if err != nil {
		t.Fatal(err)
	}
	waitForCompletion(t, manager, first.ID)
	waitForCompletion(t, manager, second.ID)
	if maximum.Load() != 1 {
		t.Fatalf("maximum concurrent operations = %d, want 1", maximum.Load())
	}
	orderMu.Lock()
	defer orderMu.Unlock()
	if len(order) != 4 || order[0] != "start:first" || order[1] != "end:first" || order[2] != "start:second" {
		t.Fatalf("operation order = %#v", order)
	}
}

func TestManagerCancelsQueuedOperation(t *testing.T) {
	manager := NewManager()
	defer manager.Close()
	block := make(chan struct{})
	first, _ := manager.Enqueue(Request{RepositoryID: "repo", CommonGitDir: "/git/common", Kind: "first", Run: func(context.Context) (Result, error) {
		<-block
		return Result{ExitCode: 0}, nil
	}})
	second, _ := manager.Enqueue(Request{RepositoryID: "repo", CommonGitDir: "/git/common", Kind: "second", Run: func(context.Context) (Result, error) {
		t.Fatal("cancelled queued operation ran")
		return Result{}, nil
	}})
	if _, err := manager.Cancel(second.ID); err != nil {
		t.Fatal(err)
	}
	close(block)
	waitForCompletion(t, manager, first.ID)
	record, ok := manager.Get(second.ID)
	if !ok || record.State != StateCancelled {
		t.Fatalf("cancelled record = %#v", record)
	}
}

func TestManagerSubscriberOverflowRequiresResyncBeforeNormalDelivery(t *testing.T) {
	manager := NewManager()
	defer manager.Close()
	events, unsubscribe := manager.Subscribe(1)
	defer unsubscribe()

	manager.publish(Event{Type: "operation.queued"})
	manager.publish(Event{Type: "operation.running"})
	manager.publish(Event{Type: "operation.succeeded"})

	select {
	case event := <-events:
		if event.Type != EventResync {
			t.Fatalf("first event after overflow = %q, want %q", event.Type, EventResync)
		}
	case <-time.After(time.Second):
		t.Fatal("subscriber did not receive a resync boundary")
	}

	manager.publish(Event{Type: "operation.failed"})
	select {
	case event := <-events:
		if event.Type != "operation.failed" {
			t.Fatalf("event after resync = %q, want operation.failed", event.Type)
		}
	case <-time.After(time.Second):
		t.Fatal("subscriber did not resume normal ordered delivery")
	}
}

func waitForCompletion(t *testing.T, manager *Manager, id string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		record, ok := manager.Get(id)
		if ok && (record.State == StateSucceeded || record.State == StateFailed || record.State == StateCancelled) {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("operation %s did not complete", id)
}
