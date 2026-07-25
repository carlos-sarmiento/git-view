package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/carlos-sarmiento/git-view/internal/config"
	"github.com/carlos-sarmiento/git-view/internal/discovery"
	"github.com/carlos-sarmiento/git-view/internal/gitservice"
	"github.com/carlos-sarmiento/git-view/internal/operations"
	"github.com/carlos-sarmiento/git-view/internal/repository"
	"github.com/carlos-sarmiento/git-view/internal/store"
	"github.com/carlos-sarmiento/git-view/internal/watcher"
)

func TestHealthAndPublicConfig(t *testing.T) {
	state := t.TempDir()
	database, err := store.Open(context.Background(), filepath.Join(state, "gitviewer.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	manager := operations.NewManager()
	defer manager.Close()
	server := New(config.Config{
		DatabasePath: filepath.Join(state, "gitviewer.db"), GitExecutable: "/usr/bin/git",
		RepositoryRoots:  []config.Root{{ID: "root", Name: "Root", Path: state}},
		TrustedProxy:     config.TrustedProxy{Hosts: []string{"gitviewer.test"}, Origins: []string{"https://gitviewer.test"}},
		MaximumDiffBytes: 1, MaximumDiffLines: 1, MaximumFileViewBytes: 1,
		DashboardStatusRefreshInterval: time.Second, ActiveRepositoryRefreshDebounce: time.Millisecond,
	}, database, discovery.Scanner{}, gitservice.Service{}, manager, "test")
	defer server.Close()

	request := httptest.NewRequest(http.MethodGet, "http://gitviewer.test/api/v1/health", nil)
	request.Host = "gitviewer.test"
	response := httptest.NewRecorder()
	server.Handler().ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("health status = %d: %s", response.Code, response.Body.String())
	}

	request = httptest.NewRequest(http.MethodGet, "http://gitviewer.test/api/v1/config/public", nil)
	request.Host = "gitviewer.test"
	response = httptest.NewRecorder()
	server.Handler().ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("config status = %d: %s", response.Code, response.Body.String())
	}
}

func TestListScansNewestFirst(t *testing.T) {
	server := &Server{scans: map[string]*scanRecord{
		"old": {ID: "old", CreatedAt: time.Date(2026, 7, 25, 10, 0, 0, 0, time.UTC)},
		"new": {ID: "new", CreatedAt: time.Date(2026, 7, 25, 11, 0, 0, 0, time.UTC)},
	}}
	response := httptest.NewRecorder()
	server.listScans(response, httptest.NewRequest(http.MethodGet, "/api/v1/scans", nil))
	var payload struct {
		Items []scanRecord `json:"items"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Items) != 2 || payload.Items[0].ID != "new" || payload.Items[1].ID != "old" {
		t.Fatalf("scans = %+v", payload.Items)
	}
}

func TestValidateScanRequestIsStrict(t *testing.T) {
	rootPath := t.TempDir()
	server := &Server{Config: config.Config{RepositoryRoots: []config.Root{{ID: "root", Name: "Root", Path: rootPath}}}}
	for _, test := range []struct {
		name       string
		scope      string
		rootIDs    []string
		exactPaths []scanExactPathRequest
	}{
		{name: "all roots with IDs", scope: "all-roots", rootIDs: []string{"root"}},
		{name: "roots empty", scope: "roots"},
		{name: "roots duplicate", scope: "roots", rootIDs: []string{"root", "root"}},
		{name: "unknown root", scope: "roots", rootIDs: []string{"missing"}},
		{name: "exact empty", scope: "exact-paths"},
		{name: "exact escape", scope: "exact-paths", exactPaths: []scanExactPathRequest{{RootID: "root", RelativePath: "../escape"}}},
		{name: "unknown scope", scope: "everything"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, _, err := server.validateScanRequest(test.scope, test.rootIDs, test.exactPaths); err == nil {
				t.Fatal("validation unexpectedly succeeded")
			}
		})
	}
}

func TestParallelRepositorySummariesBoundsConcurrencyAndPreservesOrder(t *testing.T) {
	repositories := make([]repository.RepositorySummary, 20)
	for index := range repositories {
		repositories[index].Repository.ID = strconv.Itoa(index)
	}
	var active atomic.Int32
	var maximum atomic.Int32
	items := parallelRepositorySummaries(context.Background(), repositories, 4, func(_ context.Context, summary repository.RepositorySummary) map[string]any {
		current := active.Add(1)
		for {
			seen := maximum.Load()
			if current <= seen || maximum.CompareAndSwap(seen, current) {
				break
			}
		}
		time.Sleep(time.Millisecond)
		active.Add(-1)
		return map[string]any{"id": summary.Repository.ID}
	})
	if maximum.Load() > 4 || maximum.Load() < 2 {
		t.Fatalf("maximum concurrency = %d, want 2..4", maximum.Load())
	}
	for index, item := range items {
		if item["id"] != strconv.Itoa(index) {
			t.Fatalf("item %d = %#v", index, item)
		}
	}
}

func TestNewRestoresPersistedScanAndMarksInterruptedRunFailed(t *testing.T) {
	ctx := context.Background()
	state := t.TempDir()
	database, err := store.Open(ctx, filepath.Join(state, "gitviewer.db"))
	if err != nil {
		t.Fatal(err)
	}
	started := time.Now().UTC().Add(-time.Minute)
	record := scanRecord{ID: "scan_interrupted", State: "running", Scope: "all-roots", CreatedAt: started, StartedAt: &started, Counters: scanCounters{RepositoriesAdded: 2}}
	raw, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.SaveScan(ctx, store.Scan{ID: record.ID, State: record.State, StartedAt: started, Report: raw}); err != nil {
		t.Fatal(err)
	}
	manager := operations.NewManager()
	defer manager.Close()
	server := New(config.Config{ActiveRepositoryRefreshDebounce: time.Second}, database, discovery.Scanner{}, gitservice.Service{}, manager, "test")
	defer server.Close()
	defer database.Close()

	restored := server.scans[record.ID]
	if restored == nil || restored.State != "failed" || restored.CompletedAt == nil || len(restored.Errors) != 1 || restored.Errors[0].Message != "service restarted while scan was running" || restored.Counters.RepositoriesAdded != 2 {
		t.Fatalf("restored scan = %+v", restored)
	}
	persisted, err := database.ListScans(ctx, 10)
	if err != nil || len(persisted) != 1 || persisted[0].State != "failed" || persisted[0].CompletedAt == nil {
		t.Fatalf("persisted scans = %+v err=%v", persisted, err)
	}
}

func TestRepositoryInvalidationFansOutAcrossLinkedWorktrees(t *testing.T) {
	ctx := context.Background()
	database, err := store.Open(ctx, filepath.Join(t.TempDir(), "gitviewer.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	now := time.Now().UTC()
	repositories := []repository.Repository{
		{ID: "main", WorktreePath: "/repo", GitDir: "/repo/.git", CommonGitDir: "/repo/.git", RootID: "root", DisplayName: "main", DiscoveredAt: now, LastSeenAt: now},
		{ID: "linked", WorktreePath: "/linked", GitDir: "/repo/.git/worktrees/linked", CommonGitDir: "/repo/.git", RootID: "root", DisplayName: "linked", DiscoveredAt: now, LastSeenAt: now},
	}
	if _, err := database.ReconcileRepositories(ctx, nil, repositories); err != nil {
		t.Fatal(err)
	}
	server := &Server{Store: database, Events: NewBroker()}
	events := make(chan Event, 2)
	server.Events.subscribers[1] = events
	server.publishRepositoryInvalidation(repositories[0], watcher.Invalidation{RepositoryID: "main", Reason: "filesystem_change", At: now})
	seen := make(map[string]bool)
	for range 2 {
		select {
		case event := <-events:
			seen[event.RepositoryID] = true
		case <-time.After(time.Second):
			t.Fatal("timed out waiting for linked-worktree invalidation fanout")
		}
	}
	if !seen["main"] || !seen["linked"] {
		t.Fatalf("invalidation repository IDs = %#v", seen)
	}
}

func TestDiagnosticsReportsQueuesSSEWatcherAndLatestScan(t *testing.T) {
	state := t.TempDir()
	database, err := store.Open(context.Background(), filepath.Join(state, "gitviewer.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	manager := operations.NewManager()
	defer manager.Close()
	server := New(config.Config{
		DatabasePath: filepath.Join(state, "gitviewer.db"), GitExecutable: "/usr/bin/git",
		RepositoryRoots:                 []config.Root{{ID: "root", Name: "Root", Path: state}},
		TrustedProxy:                    config.TrustedProxy{Hosts: []string{"gitviewer.test"}, Origins: []string{"https://gitviewer.test"}},
		ActiveRepositoryRefreshDebounce: time.Second,
	}, database, discovery.Scanner{}, gitservice.Service{}, manager, "test")
	defer server.Close()
	startedAt := time.Date(2026, 7, 25, 12, 0, 0, 0, time.UTC)
	completedAt := startedAt.Add(2 * time.Second)
	server.scans["scan_latest"] = &scanRecord{ID: "scan_latest", State: "succeeded", CreatedAt: startedAt, StartedAt: &startedAt, CompletedAt: &completedAt, Counters: scanCounters{RepositoriesAdded: 3}, Errors: []scanAPIError{{Message: "fixture"}}}

	started := make(chan struct{})
	release := make(chan struct{})
	_, err = manager.Enqueue(operations.Request{
		RepositoryID: "repo", CommonGitDir: "/repo/.git", Kind: "fetch",
		Run: func(context.Context) (operations.Result, error) {
			close(started)
			<-release
			return operations.Result{ExitCode: 0}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("operation did not start")
	}

	request := httptest.NewRequest(http.MethodGet, "http://gitviewer.test/api/v1/diagnostics", nil)
	request.Host = "gitviewer.test"
	response := httptest.NewRecorder()
	server.Handler().ServeHTTP(response, request)
	close(release)
	if response.Code != http.StatusOK {
		t.Fatalf("diagnostics status=%d body=%s", response.Code, response.Body.String())
	}
	var payload struct {
		SSEClients int            `json:"sseClients"`
		Operations map[string]int `json:"operations"`
		Watcher    struct {
			ActivePollers int `json:"activePollers"`
		} `json:"watcher"`
		LatestScan struct {
			ID         string `json:"id"`
			Status     string `json:"status"`
			DurationMS int64  `json:"durationMs"`
			Found      int    `json:"found"`
			Errors     int    `json:"errors"`
		} `json:"latestScan"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.SSEClients != 0 || payload.Watcher.ActivePollers != 0 || payload.Operations["running"] != 1 || payload.Operations["total"] != 1 {
		t.Fatalf("unexpected live diagnostics: %+v", payload)
	}
	if payload.LatestScan.ID != "scan_latest" || payload.LatestScan.Status != "succeeded" || payload.LatestScan.DurationMS != 2000 || payload.LatestScan.Found != 3 || payload.LatestScan.Errors != 1 {
		t.Fatalf("unexpected scan diagnostics: %+v", payload.LatestScan)
	}
}
