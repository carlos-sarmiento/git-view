package httpapi

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/carlos-sarmiento/git-view/internal/gitservice"
	"github.com/carlos-sarmiento/git-view/internal/operations"
	"github.com/carlos-sarmiento/git-view/internal/repository"
	"github.com/carlos-sarmiento/git-view/internal/security"
)

// TestCachedStatusReadSurvivesInitiatorCancellation covers M2: a coalesced status
// read is detached from the initiating caller's context, so that caller
// disconnecting does not poison the result handed to concurrent waiters.
func TestCachedStatusReadSurvivesInitiatorCancellation(t *testing.T) {
	readerStarted := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int32
	server := &Server{
		statusReader: func(ctx context.Context, _ repository.Repository) (gitservice.Status, error) {
			calls.Add(1)
			close(readerStarted)
			<-release
			if err := ctx.Err(); err != nil {
				return gitservice.Status{}, err
			}
			return gitservice.Status{RepositoryID: "repo"}, nil
		},
	}
	repo := repository.Repository{ID: "repo", WorktreePath: "/repos/repo"}

	leaderCtx, cancelLeader := context.WithCancel(context.Background())
	leaderResult := make(chan error, 1)
	go func() {
		_, err := server.cachedRepositoryStatus(leaderCtx, repo)
		leaderResult <- err
	}()

	select {
	case <-readerStarted:
	case <-time.After(time.Second):
		t.Fatal("status reader did not start")
	}

	// A second caller coalesces onto the in-flight read.
	waiterResult := make(chan error, 1)
	go func() {
		_, err := server.cachedRepositoryStatus(context.Background(), repo)
		waiterResult <- err
	}()
	time.Sleep(50 * time.Millisecond)

	// The initiating caller goes away mid-read; the detached read must continue.
	cancelLeader()
	close(release)

	if err := <-leaderResult; err != nil {
		t.Fatalf("leader read returned error after its own cancellation: %v", err)
	}
	if err := <-waiterResult; err != nil {
		t.Fatalf("waiter read was poisoned by initiator cancellation: %v", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("status reader calls = %d, want 1 (reads must coalesce)", calls.Load())
	}
}

// TestBrokerReplaysMissedEvents covers M3: a reconnecting subscriber presenting a
// Last-Event-ID within the retained window receives exactly the events it missed.
func TestBrokerReplaysMissedEvents(t *testing.T) {
	broker := NewBroker()
	broker.Publish("scan", "", nil)        // event_1
	broker.Publish("repository", "r", nil) // event_2
	broker.Publish("operation", "r", nil)  // event_3

	id, channel, replay, complete := broker.subscribe(eventNumber("event_1"))
	defer broker.unsubscribe(id)
	_ = channel
	if !complete {
		t.Fatal("replay reported an unexpected gap for a retained Last-Event-ID")
	}
	if len(replay) != 2 || replay[0].ID != "event_2" || replay[1].ID != "event_3" {
		t.Fatalf("replay = %+v, want event_2 and event_3", replay)
	}
}

// TestBrokerSignalsResyncAfterEviction covers M3: when the requested Last-Event-ID
// predates the retained window, the caller is told the gap is unrecoverable so it
// can emit a resync sentinel.
func TestBrokerSignalsResyncAfterEviction(t *testing.T) {
	broker := NewBroker()
	for range sseHistoryLimit + 10 {
		broker.Publish("scan", "", nil)
	}
	id, _, _, complete := broker.subscribe(1)
	defer broker.unsubscribe(id)
	if complete {
		t.Fatal("expected an unrecoverable gap after eviction, got complete replay")
	}
}

func TestEventNumberParsing(t *testing.T) {
	cases := map[string]uint64{"": 0, "event_7": 7, "7": 7, "garbage": 0, "event_": 0}
	for input, want := range cases {
		if got := eventNumber(input); got != want {
			t.Fatalf("eventNumber(%q) = %d, want %d", input, got, want)
		}
	}
}

// TestDecodeOptionalJSON covers L4 (optional body) and I2 (Content-Type guard).
func TestDecodeOptionalJSON(t *testing.T) {
	type payload struct {
		Remote string `json:"remote"`
	}

	empty := httptest.NewRequest(http.MethodPost, "/x", strings.NewReader(""))
	var dst payload
	if err := decodeOptionalJSON(empty, &dst); err != nil {
		t.Fatalf("empty body should decode to zero value, got %v", err)
	}

	missingType := httptest.NewRequest(http.MethodPost, "/x", strings.NewReader(`{"remote":"origin"}`))
	if err := decodeOptionalJSON(missingType, &dst); err == nil {
		t.Fatal("a body without a JSON Content-Type must be rejected")
	}

	valid := httptest.NewRequest(http.MethodPost, "/x", strings.NewReader(`{"remote":"origin"}`))
	valid.Header.Set("Content-Type", "application/json; charset=utf-8")
	if err := decodeOptionalJSON(valid, &dst); err != nil {
		t.Fatalf("valid JSON body rejected: %v", err)
	}
	if dst.Remote != "origin" {
		t.Fatalf("decoded remote = %q, want origin", dst.Remote)
	}
}

func TestDecodeJSONRequiresJSONContentType(t *testing.T) {
	request := httptest.NewRequest(http.MethodPost, "/x", strings.NewReader(`{}`))
	if err := decodeJSON(request, &struct{}{}); err == nil {
		t.Fatal("decodeJSON must require an application/json Content-Type")
	}
}

// TestWriteMutationErrorMapsQueueFull covers the operations.ErrQueueFull mapping:
// a full per-repository queue is transient backpressure, so the enqueue handlers
// answer 503 with a Retry-After hint (and a descriptive problem detail) rather
// than falling through to a generic 400/500. Any other error stays a 400. The
// sentinel is matched through errors.Is so a wrapped return still maps correctly.
func TestWriteMutationErrorMapsQueueFull(t *testing.T) {
	full := httptest.NewRecorder()
	writeMutationError(full, fmt.Errorf("enqueue stage: %w", operations.ErrQueueFull))
	if full.Code != http.StatusServiceUnavailable {
		t.Fatalf("queue-full status = %d, want 503", full.Code)
	}
	if full.Header().Get("Retry-After") == "" {
		t.Fatal("queue-full response is missing the Retry-After header")
	}
	if ct := full.Header().Get("Content-Type"); ct != "application/problem+json" {
		t.Fatalf("queue-full content type = %q, want application/problem+json", ct)
	}
	if !strings.Contains(full.Body.String(), "queue is full") {
		t.Fatalf("queue-full detail missing a retry hint, body=%s", full.Body.String())
	}

	other := httptest.NewRecorder()
	writeMutationError(other, errors.New("bad request payload"))
	if other.Code != http.StatusBadRequest {
		t.Fatalf("generic mutation error status = %d, want 400", other.Code)
	}
}

// TestCreateExclusionConflict covers the store.ErrExclusionExists mapping: a
// second exclusion for the same root and relative path is a 409 conflict, not a
// generic 400, and carries a problem+json body.
func TestCreateExclusionConflict(t *testing.T) {
	fixture := newAPIFixture(t)
	handler := fixture.server.Handler()
	body := map[string]string{"rootId": "root", "relativePath": "vendor", "reason": "duplicate guard"}

	first := serve(t, handler, requestFor(t, http.MethodPost, "/api/v1/exclusions", body, apiHost, apiOrigin, true))
	if first.Code != http.StatusCreated {
		t.Fatalf("first create status=%d body=%s", first.Code, first.Body.String())
	}
	second := serve(t, handler, requestFor(t, http.MethodPost, "/api/v1/exclusions", body, apiHost, apiOrigin, true))
	if second.Code != http.StatusConflict {
		t.Fatalf("duplicate create status=%d want=409 body=%s", second.Code, second.Body.String())
	}
	if ct := second.Result().Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/problem+json") {
		t.Fatalf("conflict content type = %q, want problem+json", ct)
	}
}

// TestWriteReadErrorSeparatesInputFromExecution covers L3: caller-input failures
// map to 4xx (missing path 404, invalid selector/escape 400) while a genuine
// internal Git/filesystem failure maps to 500 instead of a misleading 400.
func TestWriteReadErrorSeparatesInputFromExecution(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want int
	}{
		{"path not found", security.ErrPathNotFound, http.StatusNotFound},
		{"fs not exist", fmt.Errorf("open: %w", fs.ErrNotExist), http.StatusNotFound},
		{"invalid argument", fmt.Errorf("bad source: %w", gitservice.ErrInvalidArgument), http.StatusBadRequest},
		{"path escape", security.ErrPathEscape, http.StatusBadRequest},
		{"internal git failure", errors.New("git cat-file: exit status 128"), http.StatusInternalServerError},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			writeReadError(recorder, tc.err)
			if recorder.Code != tc.want {
				t.Fatalf("status = %d, want %d", recorder.Code, tc.want)
			}
			if tc.want >= http.StatusInternalServerError &&
				strings.Contains(recorder.Body.String(), "cat-file") {
				t.Fatalf("5xx body leaked internal detail: %s", recorder.Body.String())
			}
		})
	}
}

// TestFileContentReadErrorStatuses covers L3: a missing in-repo path is a 404 and
// an escaping path is a 400, consistently across the file read endpoint.
func TestFileContentReadErrorStatuses(t *testing.T) {
	fixture := newAPIFixture(t)
	repo, err := (repository.IdentityInspector{Runner: fixture.runner}).Inspect(context.Background(), fixture.repoPath, "root")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.database.ReconcileRepositories(context.Background(), nil, []repository.Repository{repo}); err != nil {
		t.Fatal(err)
	}
	handler := fixture.server.Handler()
	base := "/api/v1/repositories/" + repo.ID + "/files/content?path="

	cases := map[string]int{
		"missing.txt":   http.StatusNotFound,
		"../secret.txt": http.StatusBadRequest,
		"escape":        http.StatusBadRequest,
	}
	for path, want := range cases {
		response := serve(t, handler, requestFor(t, http.MethodGet, base+path, nil, apiHost, apiOrigin, false))
		if response.Code != want {
			t.Fatalf("GET file %q status=%d want=%d body=%s", path, response.Code, want, response.Body.String())
		}
		if strings.Contains(response.Body.String(), "outside secret") {
			t.Fatalf("GET file %q leaked out-of-tree content: %s", path, response.Body.String())
		}
	}
}
