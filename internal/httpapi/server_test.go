package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"sync"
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

func TestRepositoryStatusCacheLimitsAutomaticReadsToOncePerMinute(t *testing.T) {
	var calls atomic.Int32
	readerStarted := make(chan struct{}, 1)
	releaseReader := make(chan struct{})
	server := &Server{
		statusReader: func(context.Context, repository.Repository) (gitservice.Status, error) {
			calls.Add(1)
			select {
			case readerStarted <- struct{}{}:
			default:
			}
			<-releaseReader
			return gitservice.Status{RepositoryID: "repo"}, nil
		},
	}
	repo := repository.Repository{ID: "repo", WorktreePath: "/repos/repo"}

	const readers = 8
	start := make(chan struct{})
	errors := make(chan error, readers)
	var wait sync.WaitGroup
	wait.Add(readers)
	for range readers {
		go func() {
			defer wait.Done()
			<-start
			_, err := server.cachedRepositoryStatus(context.Background(), repo)
			errors <- err
		}()
	}
	close(start)
	select {
	case <-readerStarted:
	case <-time.After(time.Second):
		t.Fatal("status reader did not start")
	}
	if calls.Load() != 1 {
		t.Fatalf("concurrent status reads = %d, want 1", calls.Load())
	}
	close(releaseReader)
	wait.Wait()
	close(errors)
	for err := range errors {
		if err != nil {
			t.Fatal(err)
		}
	}

	if _, err := server.cachedRepositoryStatus(context.Background(), repo); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 {
		t.Fatalf("cached status reads = %d, want 1", calls.Load())
	}

	server.invalidateRepositoryStatus(repo.ID)
	if _, err := server.cachedRepositoryStatus(context.Background(), repo); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 2 {
		t.Fatalf("status reads after invalidation = %d, want 2", calls.Load())
	}
}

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

func TestListScansReturnsSummariesWithoutReportLists(t *testing.T) {
	server := &Server{scans: map[string]*scanRecord{
		"scan": {
			ID: "scan", State: "succeeded", CreatedAt: time.Date(2026, 7, 25, 10, 0, 0, 0, time.UTC),
			Roots: []scanRootResult{{RootID: "root", State: "completed"}},
			Skips: []scanSkip{
				{RootID: "root", RelativePath: "node_modules", Category: "excluded"},
				{RootID: "root", RelativePath: "vendor", Category: "excluded"},
				{RootID: "root", RelativePath: "link", Category: "symlink"},
			},
			Errors: []scanAPIError{{RootID: "root", Message: "permission denied"}},
		},
	}}
	response := httptest.NewRecorder()
	server.listScans(response, httptest.NewRequest(http.MethodGet, "/api/v1/scans", nil))
	var payload struct {
		Items []map[string]json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Items) != 1 {
		t.Fatalf("scans = %s", response.Body.String())
	}
	item := payload.Items[0]
	if _, ok := item["skips"]; ok {
		t.Fatalf("summary includes skips: %s", response.Body.String())
	}
	if _, ok := item["errors"]; ok {
		t.Fatalf("summary includes errors: %s", response.Body.String())
	}
	if string(item["skipCounts"]) != `{"excluded":2,"symlink":1}` || string(item["errorCount"]) != "1" || string(item["roots"]) != `[{"rootId":"root","state":"completed"}]` {
		t.Fatalf("summary = %s", response.Body.String())
	}
}

func TestListScansLimitKeepsActiveScansVisible(t *testing.T) {
	base := time.Date(2026, 7, 25, 10, 0, 0, 0, time.UTC)
	server := &Server{scans: map[string]*scanRecord{
		"running": {ID: "running", State: "running", CreatedAt: base},
		"older":   {ID: "older", State: "succeeded", CreatedAt: base.Add(-time.Minute)},
		"newer":   {ID: "newer", State: "succeeded", CreatedAt: base.Add(time.Minute)},
	}}
	response := httptest.NewRecorder()
	server.listScans(response, httptest.NewRequest(http.MethodGet, "/api/v1/scans?limit=1", nil))
	var payload struct {
		Items []scanRecord `json:"items"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Items) != 2 || payload.Items[0].ID != "newer" || payload.Items[1].ID != "running" {
		t.Fatalf("scans = %+v", payload.Items)
	}
}

func TestListScansRejectsInvalidLimit(t *testing.T) {
	server := &Server{scans: make(map[string]*scanRecord)}
	for _, limit := range []string{"0", "-1", "501", "ten", "1.5"} {
		response := httptest.NewRecorder()
		server.listScans(response, httptest.NewRequest(http.MethodGet, "/api/v1/scans?limit="+limit, nil))
		if response.Code != http.StatusBadRequest {
			t.Fatalf("limit=%s status = %d", limit, response.Code)
		}
	}
	response := httptest.NewRecorder()
	server.listScans(response, httptest.NewRequest(http.MethodGet, "/api/v1/scans?limit=500", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("limit=500 status = %d", response.Code)
	}
}

func TestListScansDefaultsToBoundedPage(t *testing.T) {
	server := &Server{scans: make(map[string]*scanRecord)}
	base := time.Date(2026, 7, 25, 10, 0, 0, 0, time.UTC)
	for index := range defaultScanListLimit + 5 {
		id := fmt.Sprintf("scan-%03d", index)
		server.scans[id] = &scanRecord{ID: id, State: "succeeded", CreatedAt: base.Add(time.Duration(index) * time.Minute)}
	}
	response := httptest.NewRecorder()
	server.listScans(response, httptest.NewRequest(http.MethodGet, "/api/v1/scans", nil))
	var payload struct {
		Items []scanRecord `json:"items"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Items) != defaultScanListLimit || payload.Items[0].ID != fmt.Sprintf("scan-%03d", defaultScanListLimit+4) {
		t.Fatalf("scan count = %d first = %+v", len(payload.Items), payload.Items[0])
	}
}

func TestRootScanFailureDoesNotReconcileWhileSuccessfulRootDoes(t *testing.T) {
	ctx := context.Background()
	database, err := store.Open(ctx, filepath.Join(t.TempDir(), "gitviewer.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	now := time.Now().UTC()
	repositories := []repository.Repository{
		{ID: "keep", WorktreePath: "/failing/keep", GitDir: "/failing/keep/.git", CommonGitDir: "/failing/keep/.git", RootID: "failing", DisplayName: "keep", DiscoveredAt: now, LastSeenAt: now},
		{ID: "remove", WorktreePath: "/successful/remove", GitDir: "/successful/remove/.git", CommonGitDir: "/successful/remove/.git", RootID: "successful", DisplayName: "remove", DiscoveredAt: now, LastSeenAt: now},
	}
	if _, err := database.ReconcileRepositories(ctx, []string{"failing", "successful"}, repositories); err != nil {
		t.Fatal(err)
	}
	record := &scanRecord{
		ID: "scan", State: "running", Scope: "all-roots", CreatedAt: now,
		Roots:       []scanRootResult{{RootID: "failing"}, {RootID: "successful"}},
		Generations: map[string]uint64{"failing": 1, "successful": 2},
	}
	failingRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(failingRoot, "broken", ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	successfulRoot := t.TempDir()
	server := &Server{
		Store: database, Events: NewBroker(), scans: map[string]*scanRecord{"scan": record},
		latestRootGeneration: map[string]uint64{"failing": 1, "successful": 2},
		Scanner:              discovery.Scanner{Inspector: rootAwareInspector{failRoot: "failing"}},
	}
	server.runScan(ctx, record, []config.Root{{ID: "failing", Path: failingRoot}, {ID: "successful", Path: successfulRoot}}, nil, nil)
	kept, err := database.GetRepository(ctx, "keep")
	if err != nil || kept.Repository.Stale {
		t.Fatalf("failed-root repository = %+v err=%v", kept, err)
	}
	removed, err := database.GetRepository(ctx, "remove")
	if err != nil || !removed.Repository.Stale {
		t.Fatalf("successful-root repository = %+v err=%v", removed, err)
	}
	if record.State != "failed" || record.Roots[0].State != "failed" || record.Roots[1].State != "completed" {
		t.Fatalf("scan record = %+v", record)
	}
}

type rootAwareInspector struct {
	failRoot string
}

func (i rootAwareInspector) Inspect(_ context.Context, candidate, rootID string) (repository.Repository, error) {
	if rootID == i.failRoot {
		return repository.Repository{}, fmt.Errorf("inspection failed")
	}
	return repository.Repository{ID: rootID + candidate, WorktreePath: candidate, RootID: rootID}, nil
}

func TestRootGenerationsRejectOlderFullAndRootScopedSnapshots(t *testing.T) {
	ctx := context.Background()
	database, err := store.Open(ctx, filepath.Join(t.TempDir(), "gitviewer.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	server := &Server{Store: database, latestRootGeneration: map[string]uint64{"root": 2}}
	newer := &scanRecord{Generations: map[string]uint64{"root": 2}}
	older := &scanRecord{Generations: map[string]uint64{"root": 1}}
	now := time.Now().UTC()
	newRepo := repository.Repository{ID: "new", WorktreePath: "/new", GitDir: "/new/.git", CommonGitDir: "/new/.git", RootID: "root", DisplayName: "new", DiscoveredAt: now, LastSeenAt: now}
	oldRepo := repository.Repository{ID: "old", WorktreePath: "/old", GitDir: "/old/.git", CommonGitDir: "/old/.git", RootID: "root", DisplayName: "old", DiscoveredAt: now, LastSeenAt: now}
	if _, applied, err := server.reconcileRootSnapshot(newer, "root", []repository.Repository{newRepo}, true); err != nil || !applied {
		t.Fatalf("newer reconcile applied=%v err=%v", applied, err)
	}
	if _, applied, err := server.reconcileRootSnapshot(older, "root", []repository.Repository{oldRepo}, true); err != nil || applied {
		t.Fatalf("older full reconcile applied=%v err=%v", applied, err)
	}
	if _, applied, err := server.reconcileRootSnapshot(older, "root", []repository.Repository{oldRepo}, false); err != nil || applied {
		t.Fatalf("older root-scoped reconcile applied=%v err=%v", applied, err)
	}
	listed, err := database.ListRepositories(ctx, true)
	if err != nil || len(listed) != 1 || listed[0].Repository.ID != "new" {
		t.Fatalf("repositories = %+v err=%v", listed, err)
	}
}

type overlappingScanInspector struct {
	primaryRoot  string
	firstSeen    chan struct{}
	releaseFirst chan struct{}
	primaryCalls atomic.Int32
}

func (i *overlappingScanInspector) Inspect(_ context.Context, candidate, rootID string) (repository.Repository, error) {
	id := rootID
	if rootID == i.primaryRoot {
		call := i.primaryCalls.Add(1)
		if call == 1 {
			close(i.firstSeen)
			<-i.releaseFirst
			id = "older"
		} else {
			id = "newer"
		}
	}
	now := time.Now().UTC()
	return repository.Repository{
		ID: id, WorktreePath: candidate, GitDir: filepath.Join(candidate, ".git"),
		CommonGitDir: filepath.Join(candidate, ".git"), RootID: rootID, DisplayName: id,
		DiscoveredAt: now, LastSeenAt: now,
	}, nil
}

func TestOverlappingFullScansRejectOlderCompletion(t *testing.T) {
	ctx := context.Background()
	database, err := store.Open(ctx, filepath.Join(t.TempDir(), "gitviewer.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	rootPath := t.TempDir()
	if err := os.MkdirAll(filepath.Join(rootPath, "repo", ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	inspector := &overlappingScanInspector{
		primaryRoot: "root", firstSeen: make(chan struct{}), releaseFirst: make(chan struct{}),
	}
	server := &Server{
		Store: database, Scanner: discovery.Scanner{Inspector: inspector, Concurrency: 1},
		Events: NewBroker(), scans: make(map[string]*scanRecord), latestRootGeneration: make(map[string]uint64),
	}
	root := config.Root{ID: "root", Path: rootPath}
	olderID := server.startScan(ctx, "all-roots", []config.Root{root}, nil, nil)
	select {
	case <-inspector.firstSeen:
	case <-time.After(5 * time.Second):
		t.Fatal("older full scan did not reach inspection")
	}
	newerID := server.startScan(ctx, "all-roots", []config.Root{root}, nil, nil)
	waitForScan(t, server, newerID)
	close(inspector.releaseFirst)
	waitForScan(t, server, olderID)

	listed, err := database.ListRepositories(ctx, true)
	if err != nil || len(listed) != 1 || listed[0].Repository.ID != "newer" || listed[0].Repository.Stale {
		t.Fatalf("repositories = %+v err=%v", listed, err)
	}
}

func TestOverlappingFullAndRootScopedScansRejectOlderCompletion(t *testing.T) {
	ctx := context.Background()
	database, err := store.Open(ctx, filepath.Join(t.TempDir(), "gitviewer.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	primaryPath := t.TempDir()
	secondaryPath := t.TempDir()
	for _, rootPath := range []string{primaryPath, secondaryPath} {
		if err := os.MkdirAll(filepath.Join(rootPath, "repo", ".git"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	inspector := &overlappingScanInspector{
		primaryRoot: "primary", firstSeen: make(chan struct{}), releaseFirst: make(chan struct{}),
	}
	server := &Server{
		Store: database, Scanner: discovery.Scanner{Inspector: inspector, Concurrency: 1},
		Events: NewBroker(), scans: make(map[string]*scanRecord), latestRootGeneration: make(map[string]uint64),
	}
	primary := config.Root{ID: "primary", Path: primaryPath}
	secondary := config.Root{ID: "secondary", Path: secondaryPath}
	olderID := server.startScan(ctx, "all-roots", []config.Root{primary, secondary}, nil, nil)
	select {
	case <-inspector.firstSeen:
	case <-time.After(5 * time.Second):
		t.Fatal("older full scan did not reach primary inspection")
	}
	newerID := server.startScan(ctx, "roots", []config.Root{primary}, nil, nil)
	waitForScan(t, server, newerID)
	close(inspector.releaseFirst)
	waitForScan(t, server, olderID)

	listed, err := database.ListRepositories(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	ids := make(map[string]bool, len(listed))
	for _, summary := range listed {
		ids[summary.Repository.ID] = !summary.Repository.Stale
	}
	if len(ids) != 2 || !ids["newer"] || !ids["secondary"] || ids["older"] {
		t.Fatalf("active repositories = %#v", ids)
	}
}

type exactPathFailureInspector struct{}

func (exactPathFailureInspector) Inspect(_ context.Context, candidate, rootID string) (repository.Repository, error) {
	if filepath.Base(candidate) == "broken" {
		return repository.Repository{}, fmt.Errorf("inspection failed")
	}
	now := time.Now().UTC()
	id := rootID + "-" + filepath.Base(candidate)
	return repository.Repository{
		ID: id, WorktreePath: candidate, GitDir: filepath.Join(candidate, ".git"),
		CommonGitDir: filepath.Join(candidate, ".git"), RootID: rootID, DisplayName: id,
		DiscoveredAt: now, LastSeenAt: now,
	}, nil
}

func TestExactPathFailurePreventsOnlyItsRootFromReconciling(t *testing.T) {
	ctx := context.Background()
	database, err := store.Open(ctx, filepath.Join(t.TempDir(), "gitviewer.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	failingPath := t.TempDir()
	successfulPath := t.TempDir()
	for _, path := range []string{
		filepath.Join(failingPath, "good"), filepath.Join(failingPath, "broken"),
		filepath.Join(successfulPath, "good"),
	} {
		if err := os.MkdirAll(filepath.Join(path, ".git"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().UTC()
	record := &scanRecord{
		ID: "exact", State: "queued", Scope: "exact-paths", CreatedAt: now,
		Roots:       []scanRootResult{{RootID: "failing"}, {RootID: "successful"}},
		Generations: map[string]uint64{"failing": 1, "successful": 2},
	}
	server := &Server{
		Store: database, Scanner: discovery.Scanner{Inspector: exactPathFailureInspector{}},
		Events: NewBroker(), scans: map[string]*scanRecord{record.ID: record},
		latestRootGeneration: map[string]uint64{"failing": 1, "successful": 2},
	}
	server.runScan(ctx, record, []config.Root{
		{ID: "failing", Path: failingPath}, {ID: "successful", Path: successfulPath},
	}, nil, []exactScanPath{
		{Root: config.Root{ID: "failing", Path: failingPath}, RelativePath: "good"},
		{Root: config.Root{ID: "failing", Path: failingPath}, RelativePath: "broken"},
		{Root: config.Root{ID: "successful", Path: successfulPath}, RelativePath: "good"},
	})

	listed, err := database.ListRepositories(ctx, true)
	if err != nil || len(listed) != 1 || listed[0].Repository.ID != "successful-good" {
		t.Fatalf("repositories = %+v err=%v", listed, err)
	}
	if record.State != "failed" || record.Roots[0].State != "failed" || record.Roots[1].State != "completed" {
		t.Fatalf("scan record = %+v", record)
	}
	if record.Report == nil || record.Report.RootComplete("failing") || !record.Report.RootComplete("successful") {
		t.Fatalf("report = %+v", record.Report)
	}
}

func TestPruneScanHistoryRetainsNewestTerminalAndAllActive(t *testing.T) {
	server := &Server{scans: make(map[string]*scanRecord)}
	base := time.Date(2026, 8, 13, 12, 0, 0, 0, time.UTC)
	for index := range terminalScanRetention + 2 {
		completed := base.Add(time.Duration(index) * time.Second)
		id := fmt.Sprintf("terminal-%03d", index)
		server.scans[id] = &scanRecord{ID: id, State: "succeeded", CreatedAt: completed, CompletedAt: &completed}
	}
	server.scans["queued"] = &scanRecord{ID: "queued", State: "queued", CreatedAt: base.Add(-time.Hour)}
	server.scans["running"] = &scanRecord{ID: "running", State: "running", CreatedAt: base.Add(-time.Hour)}
	server.pruneScanHistory(context.Background())
	if len(server.scans) != terminalScanRetention+2 || server.scans["queued"] == nil || server.scans["running"] == nil {
		t.Fatalf("retained scan count = %d", len(server.scans))
	}
	if server.scans["terminal-000"] != nil || server.scans["terminal-001"] != nil {
		t.Fatalf("oldest terminal scans were retained")
	}
}

func TestPruneScanHistoryTrimsOlderReportsInMemoryAndStore(t *testing.T) {
	ctx := context.Background()
	database, err := store.Open(ctx, filepath.Join(t.TempDir(), "gitviewer.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	server := &Server{Store: database, scans: make(map[string]*scanRecord)}
	base := time.Date(2026, 8, 13, 12, 0, 0, 0, time.UTC)
	report := func(record *scanRecord) {
		record.Skips = []scanSkip{{RootID: "root", RelativePath: "node_modules", Category: "excluded"}, {RootID: "root", RelativePath: ".git", Category: "git-directory"}}
		record.Errors = []scanAPIError{{RootID: "root", Message: "permission denied"}}
		record.Report = &discovery.Report{}
	}
	for index := range fullScanReportRetention + 2 {
		completed := base.Add(time.Duration(index) * time.Minute)
		id := fmt.Sprintf("terminal-%d", index)
		record := &scanRecord{ID: id, State: "succeeded", CreatedAt: completed, CompletedAt: &completed}
		report(record)
		server.scans[id] = record
		copy := cloneScanRecord(record, completed)
		server.persistScan(&copy)
	}
	running := &scanRecord{ID: "running", State: "running", CreatedAt: base.Add(-time.Hour)}
	report(running)
	server.scans[running.ID] = running

	server.pruneScanHistory(ctx)

	for index := range fullScanReportRetention + 2 {
		record := server.scans[fmt.Sprintf("terminal-%d", index)]
		trimmed := index < 2
		if record.Trimmed != trimmed || (len(record.Skips) == 0) != trimmed || (record.Report == nil) != trimmed {
			t.Fatalf("%s trimmed=%v skips=%d report=%v", record.ID, record.Trimmed, len(record.Skips), record.Report != nil)
		}
		counts, errorCount := scanReportCounts(record)
		if counts["excluded"] != 1 || counts["git-directory"] != 1 || errorCount != 1 {
			t.Fatalf("%s counts = %v errors = %d", record.ID, counts, errorCount)
		}
	}
	if running.Trimmed || len(running.Skips) != 2 {
		t.Fatalf("active scan report was trimmed: %+v", running)
	}

	persisted, err := database.ListScans(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range persisted {
		var stored scanRecord
		if err := json.Unmarshal(item.Report, &stored); err != nil {
			t.Fatal(err)
		}
		trimmed := item.ID == "terminal-0" || item.ID == "terminal-1"
		if stored.Trimmed != trimmed || (len(stored.Skips) == 0) != trimmed {
			t.Fatalf("persisted %s trimmed=%v skips=%d", item.ID, stored.Trimmed, len(stored.Skips))
		}
		if stored.SkipCounts["excluded"] != 1 || stored.ErrorCount != 1 {
			t.Fatalf("persisted %s counts = %v errors = %d", item.ID, stored.SkipCounts, stored.ErrorCount)
		}
	}

	// A trimmed report restored from the store keeps its counts.
	restored := &Server{Store: database, scans: make(map[string]*scanRecord)}
	restored.restoreScans(ctx)
	record := restored.scans["terminal-0"]
	if record == nil || !record.Trimmed {
		t.Fatalf("restored scan = %+v", record)
	}
	detail := cloneScanRecord(record, time.Now().UTC())
	if detail.SkipCounts["excluded"] != 1 || detail.SkipCounts["git-directory"] != 1 || detail.ErrorCount != 1 || len(detail.Skips) != 0 {
		t.Fatalf("restored detail = %+v", detail)
	}
}

func TestPruneScanHistoryUsesStartTimeAndIDTieBreakers(t *testing.T) {
	server := &Server{scans: make(map[string]*scanRecord)}
	completed := time.Date(2026, 8, 13, 12, 0, 0, 0, time.UTC)
	for _, fixture := range []struct {
		id      string
		started time.Time
	}{
		{id: "a", started: completed.Add(-2 * time.Minute)},
		{id: "b", started: completed.Add(-time.Minute)},
		{id: "c", started: completed.Add(-time.Minute)},
	} {
		started := fixture.started
		server.scans[fixture.id] = &scanRecord{
			ID: fixture.id, State: "succeeded", CreatedAt: started.Add(-time.Hour),
			StartedAt: &started, CompletedAt: &completed,
		}
	}
	for index := 3; index < terminalScanRetention+2; index++ {
		finished := completed.Add(time.Duration(index) * time.Minute)
		id := fmt.Sprintf("newer-%03d", index)
		server.scans[id] = &scanRecord{ID: id, State: "succeeded", CreatedAt: finished, CompletedAt: &finished}
	}
	server.pruneScanHistory(context.Background())
	if server.scans["a"] != nil || server.scans["b"] != nil || server.scans["c"] == nil {
		t.Fatalf("tie-breaker retention a=%v b=%v c=%v", server.scans["a"] != nil, server.scans["b"] != nil, server.scans["c"] != nil)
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

func TestRepositoryWorktreeRelationshipsResolveIndexedMainRepository(t *testing.T) {
	repositories := []repository.RepositorySummary{
		{Repository: repository.Repository{
			ID: "main", GitDir: "/repos/main/.git", CommonGitDir: "/repos/main/.git",
		}},
		{Repository: repository.Repository{
			ID: "linked", GitDir: "/repos/main/.git/worktrees/feature", CommonGitDir: "/repos/main/.git",
		}},
		{Repository: repository.Repository{
			ID: "orphan", GitDir: "/outside/main.git/worktrees/orphan", CommonGitDir: "/outside/main.git",
		}},
	}

	relationships := repositoryWorktreeRelationships(repositories)
	if relationships["main"].IsLinked || relationships["main"].MainRepositoryID != "" {
		t.Fatalf("main relationship = %+v", relationships["main"])
	}
	if !relationships["linked"].IsLinked || relationships["linked"].MainRepositoryID != "main" {
		t.Fatalf("linked relationship = %+v", relationships["linked"])
	}
	if !relationships["orphan"].IsLinked || relationships["orphan"].MainRepositoryID != "" {
		t.Fatalf("orphan relationship = %+v", relationships["orphan"])
	}
}

func TestRepositorySubmoduleRelationshipsResolveNearestIndexedParent(t *testing.T) {
	repositories := []repository.RepositorySummary{
		{Repository: repository.Repository{
			ID: "superproject", GitDir: "/repos/super/.git", CommonGitDir: "/repos/super/.git",
		}},
		{Repository: repository.Repository{
			ID: "submodule", GitDir: "/repos/super/.git/modules/components/sub", CommonGitDir: "/repos/super/.git/modules/components/sub",
		}},
		{Repository: repository.Repository{
			ID: "nested", GitDir: "/repos/super/.git/modules/components/sub/modules/vendor/nested", CommonGitDir: "/repos/super/.git/modules/components/sub/modules/vendor/nested",
		}},
		{Repository: repository.Repository{
			ID: "linked-submodule-worktree", GitDir: "/repos/super/.git/modules/components/sub/worktrees/feature", CommonGitDir: "/repos/super/.git/modules/components/sub",
		}},
		{Repository: repository.Repository{
			ID: "standalone", GitDir: "/repos/standalone/.git", CommonGitDir: "/repos/standalone/.git",
		}},
	}

	relationships := repositorySubmoduleRelationships(repositories)
	if relationship := relationships["submodule"]; !relationship.IsSubmodule || relationship.ParentRepositoryID != "superproject" {
		t.Fatalf("submodule relationship = %+v", relationship)
	}
	if relationship := relationships["nested"]; !relationship.IsSubmodule || relationship.ParentRepositoryID != "submodule" {
		t.Fatalf("nested submodule relationship = %+v", relationship)
	}
	if relationship := relationships["linked-submodule-worktree"]; relationship.IsSubmodule || relationship.ParentRepositoryID != "" {
		t.Fatalf("linked submodule worktree relationship = %+v", relationship)
	}
	if relationship := relationships["standalone"]; relationship.IsSubmodule || relationship.ParentRepositoryID != "" {
		t.Fatalf("standalone relationship = %+v", relationship)
	}
}

func TestGetRepositoryIncludesResolvedWorktreeRelationship(t *testing.T) {
	ctx := context.Background()
	database, err := store.Open(ctx, filepath.Join(t.TempDir(), "gitviewer.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	now := time.Now().UTC()
	repositories := []repository.Repository{
		{
			ID: "main", WorktreePath: "/repos/main", GitDir: "/repos/main/.git",
			CommonGitDir: "/repos/main/.git", RootID: "root", DisplayName: "main",
			DiscoveredAt: now, LastSeenAt: now,
		},
		{
			ID: "linked", WorktreePath: "/repos/feature", GitDir: "/repos/main/.git/worktrees/feature",
			CommonGitDir: "/repos/main/.git", RootID: "root", DisplayName: "feature",
			DiscoveredAt: now, LastSeenAt: now,
		},
	}
	if _, err := database.ReconcileRepositories(ctx, nil, repositories); err != nil {
		t.Fatal(err)
	}
	server := &Server{
		Config: config.Config{RepositoryRoots: []config.Root{{ID: "root", Name: "Root", Path: "/repos"}}},
		Store:  database,
	}
	request := httptest.NewRequest(http.MethodGet, "/api/v1/repositories/linked", nil)
	request.SetPathValue("repoId", "linked")
	response := httptest.NewRecorder()
	server.getRepository(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", response.Code, response.Body.String())
	}
	var payload struct {
		Worktree repositoryWorktreeRelationship `json:"worktree"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if !payload.Worktree.IsLinked || payload.Worktree.MainRepositoryID != "main" {
		t.Fatalf("worktree relationship = %+v", payload.Worktree)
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
	server.publishRepositoryInvalidation(repositories[1], watcher.Invalidation{RepositoryID: "linked", Reason: "filesystem_change", At: now.Add(time.Millisecond)})
	select {
	case duplicate := <-events:
		t.Fatalf("shared Git directory invalidation was not coalesced: %+v", duplicate)
	case <-time.After(150 * time.Millisecond):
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
