package httpapi

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/carlos-sarmiento/git-view/internal/config"
	"github.com/carlos-sarmiento/git-view/internal/discovery"
	"github.com/carlos-sarmiento/git-view/internal/gitexec"
	"github.com/carlos-sarmiento/git-view/internal/gitservice"
	"github.com/carlos-sarmiento/git-view/internal/gitstate"
	"github.com/carlos-sarmiento/git-view/internal/operations"
	"github.com/carlos-sarmiento/git-view/internal/repository"
	"github.com/carlos-sarmiento/git-view/internal/security"
	"github.com/carlos-sarmiento/git-view/internal/store"
)

func TestAPIRealRepositoryLifecycleSecurityLimitsAndInvalidation(t *testing.T) {
	fixture := newAPIFixture(t)
	handler := fixture.server.Handler()

	assertHTTPStatus(t, handler, requestFor(t, http.MethodGet, "/api/v1/health", nil, "evil.test", "", false), http.StatusBadRequest)
	assertHTTPStatus(t, handler, requestFor(t, http.MethodPost, "/api/v1/scans", `{"scope":"all-roots"}`, apiHost, "https://evil.test", true), http.StatusForbidden)
	assertHTTPStatus(t, handler, requestFor(t, http.MethodPost, "/api/v1/scans", `{"scope":"all-roots"}`, apiHost, apiOrigin, false), http.StatusForbidden)
	assertHTTPStatus(t, handler, requestFor(t, http.MethodPost, "/api/v1/scans", `{"scope":"all-roots","rawArgs":["--force"]}`, apiHost, apiOrigin, true), http.StatusBadRequest)
	assertHTTPStatus(t, handler, requestFor(t, http.MethodPost, "/api/v1/scans", `{"scope":"all-roots"} {"scope":"all-roots"}`, apiHost, apiOrigin, true), http.StatusBadRequest)

	scanResponse := serve(t, handler, requestFor(t, http.MethodPost, "/api/v1/scans", `{"scope":"all-roots"}`, apiHost, apiOrigin, true))
	if scanResponse.Code != http.StatusAccepted {
		t.Fatalf("scan status=%d body=%s", scanResponse.Code, scanResponse.Body.String())
	}
	var scan scanRecord
	decodeResponse(t, scanResponse, &scan)
	waitForScan(t, fixture.server, scan.ID)
	repositories, err := fixture.database.ListRepositories(context.Background(), false)
	if err != nil || len(repositories) != 1 {
		t.Fatalf("reconciled repositories=%#v err=%v", repositories, err)
	}
	fixture.repo = repositories[0].Repository
	detailResponse := serve(t, handler, requestFor(t, http.MethodGet, "/api/v1/repositories/"+fixture.repo.ID, nil, apiHost, apiOrigin, false))
	var detail struct {
		FilesystemPath string `json:"filesystemPath"`
	}
	decodeResponse(t, detailResponse, &detail)
	if detailResponse.Code != http.StatusOK || detail.FilesystemPath != fixture.repoPath {
		t.Fatalf("repository detail filesystem path: status=%d path=%q body=%s", detailResponse.Code, detail.FilesystemPath, detailResponse.Body.String())
	}

	statusResponse := serve(t, handler, requestFor(t, http.MethodGet, "/api/v1/repositories/"+fixture.repo.ID+"/status", nil, apiHost, apiOrigin, false))
	if statusResponse.Code != http.StatusOK {
		t.Fatalf("status endpoint=%d body=%s", statusResponse.Code, statusResponse.Body.String())
	}
	if fixture.server.Poller.ActiveCount() != 1 {
		t.Fatalf("selected repository did not start polling: %d", fixture.server.Poller.ActiveCount())
	}

	fileResponse := serve(t, handler, requestFor(t, http.MethodGet, "/api/v1/repositories/"+fixture.repo.ID+"/files/content?path=tracked.txt", nil, apiHost, apiOrigin, false))
	var file gitservice.FileContent
	decodeResponse(t, fileResponse, &file)
	if fileResponse.Code != http.StatusOK || !file.Truncated || len(file.Content) != int(fixture.config.MaximumFileViewBytes) {
		t.Fatalf("file output was not bounded: status=%d file=%+v", fileResponse.Code, file)
	}
	revisionResponse := serve(t, handler, requestFor(t, http.MethodGet, "/api/v1/repositories/"+fixture.repo.ID+"/files/content?path=tracked.txt&source=revision&revision=HEAD", nil, apiHost, apiOrigin, false))
	var revisionFile gitservice.FileContent
	decodeResponse(t, revisionResponse, &revisionFile)
	if revisionResponse.Code != http.StatusOK || !revisionFile.Truncated || len(revisionFile.Content) != int(fixture.config.MaximumFileViewBytes) {
		t.Fatalf("revision file output was not bounded: status=%d file=%+v", revisionResponse.Code, revisionFile)
	}

	for _, escaped := range []string{"../secret.txt", "escape"} {
		path := "/api/v1/repositories/" + fixture.repo.ID + "/files/content?path=" + url.QueryEscape(escaped)
		response := serve(t, handler, requestFor(t, http.MethodGet, path, nil, apiHost, apiOrigin, false))
		if response.Code != http.StatusBadRequest || strings.Contains(response.Body.String(), "outside secret") {
			t.Fatalf("escaped read %q status=%d body=%s", escaped, response.Code, response.Body.String())
		}
	}

	writeAPIFile(t, fixture.repoPath, "tracked.txt", manyLines("changed", 400))
	summariesResponse := serve(t, handler, requestFor(t, http.MethodGet, "/api/v1/repositories", nil, apiHost, apiOrigin, false))
	var summaries struct {
		Repositories []struct {
			Counts         map[string]int `json:"counts"`
			FilesystemPath string         `json:"filesystemPath"`
		} `json:"repositories"`
	}
	decodeResponse(t, summariesResponse, &summaries)
	if summariesResponse.Code != http.StatusOK || len(summaries.Repositories) != 1 {
		t.Fatalf("repository summaries: status=%d body=%s", summariesResponse.Code, summariesResponse.Body.String())
	}
	if _, ok := summaries.Repositories[0].Counts["conflicted"]; !ok {
		t.Fatalf("repository summary omitted conflicted count: %+v", summaries.Repositories[0].Counts)
	}
	if _, legacy := summaries.Repositories[0].Counts["conflicts"]; legacy {
		t.Fatalf("repository summary exposed legacy conflicts key: %+v", summaries.Repositories[0].Counts)
	}
	if summaries.Repositories[0].FilesystemPath != fixture.repoPath {
		t.Fatalf("repository summary filesystem path=%q want=%q", summaries.Repositories[0].FilesystemPath, fixture.repoPath)
	}
	diffResponse := serve(t, handler, requestFor(t, http.MethodGet, "/api/v1/repositories/"+fixture.repo.ID+"/diff?path=tracked.txt&scope=unstaged", nil, apiHost, apiOrigin, false))
	var diff gitservice.Diff
	decodeResponse(t, diffResponse, &diff)
	lineCount := 0
	for _, hunk := range diff.Hunks {
		lineCount += len(hunk.Lines)
	}
	if diffResponse.Code != http.StatusOK || !diff.Truncated || lineCount > fixture.config.MaximumDiffLines {
		t.Fatalf("diff output was not bounded: status=%d lines=%d diff=%+v", diffResponse.Code, lineCount, diff)
	}
	expandedResponse := serve(t, handler, requestFor(t, http.MethodGet, "/api/v1/repositories/"+fixture.repo.ID+"/diff?path=tracked.txt&scope=unstaged&expanded=true", nil, apiHost, apiOrigin, false))
	var expandedDiff gitservice.Diff
	decodeResponse(t, expandedResponse, &expandedDiff)
	expandedLineCount := 0
	for _, hunk := range expandedDiff.Hunks {
		expandedLineCount += len(hunk.Lines)
	}
	if expandedResponse.Code != http.StatusOK || expandedLineCount <= lineCount || expandedLineCount > fixture.config.MaximumDiffLines*4 {
		t.Fatalf("expanded diff bounds: status=%d lines=%d base=%d diff=%+v", expandedResponse.Code, expandedLineCount, lineCount, expandedDiff)
	}
	assertHTTPStatus(t, handler, requestFor(t, http.MethodGet, "/api/v1/repositories/"+fixture.repo.ID+"/diff?path=tracked.txt&scope=unstaged&expanded=maybe", nil, apiHost, apiOrigin, false), http.StatusBadRequest)

	stagePath := "/api/v1/repositories/" + fixture.repo.ID + "/stage"
	assertHTTPStatus(t, handler, requestFor(t, http.MethodPost, stagePath, `{"scope":"files","paths":["tracked.txt"],"args":["--intent-to-add"]}`, apiHost, apiOrigin, true), http.StatusBadRequest)
	stageResponse := serve(t, handler, requestFor(t, http.MethodPost, stagePath, `{"scope":"files","paths":["tracked.txt"]}`, apiHost, apiOrigin, true))
	var staged operations.Record
	decodeResponse(t, stageResponse, &staged)
	waitAPIOperation(t, fixture.manager, staged.ID, operations.StateSucceeded)

	commitPath := "/api/v1/repositories/" + fixture.repo.ID + "/commits"
	commitResponse := serve(t, handler, requestFor(t, http.MethodPost, commitPath, `{"mode":"staged","message":{"summary":"API commit","body":"integration"}}`, apiHost, apiOrigin, true))
	var committed operations.Record
	decodeResponse(t, commitResponse, &committed)
	waitAPIOperation(t, fixture.manager, committed.ID, operations.StateSucceeded)
	if got := strings.TrimSpace(fixture.git("log", "-1", "--format=%s")); got != "API commit" {
		t.Fatalf("API commit was not created: %q", got)
	}
	persisted := waitPersistedAPIOperation(t, fixture.database, committed.ID, operations.StateSucceeded)
	if persisted.StateBefore == nil || persisted.StateAfter == nil {
		t.Fatalf("operation snapshots were not persisted: %+v", persisted)
	}
	failed, err := fixture.server.Git.Push(fixture.repo)
	if err != nil {
		t.Fatal(err)
	}
	waitAPIOperation(t, fixture.manager, failed.ID, operations.StateFailed)
	persistedFailure := waitPersistedAPIOperation(t, fixture.database, failed.ID, operations.StateFailed)
	if persistedFailure.StateBefore == nil || persistedFailure.StateAfter == nil {
		t.Fatalf("failed operation snapshots were not persisted: %+v", persistedFailure)
	}

	restartedManager := operations.NewManager()
	restartedGit := fixture.gitService(restartedManager)
	restarted := New(fixture.config, fixture.database, fixture.scanner, restartedGit, restartedManager, "restart")
	t.Cleanup(restarted.Close)
	restartedResponse := serve(t, restarted.Handler(), requestFor(t, http.MethodGet, "/api/v1/operations/"+committed.ID, nil, apiHost, apiOrigin, false))
	if restartedResponse.Code != http.StatusOK || !strings.Contains(restartedResponse.Body.String(), committed.ID) {
		t.Fatalf("persisted operation was not visible after restart: %d %s", restartedResponse.Code, restartedResponse.Body.String())
	}

	time.Sleep(250 * time.Millisecond)
	assertExternalEditSSE(t, fixture, handler)
	statusResponse = serve(t, handler, requestFor(t, http.MethodGet, "/api/v1/repositories/"+fixture.repo.ID+"/status", nil, apiHost, apiOrigin, false))
	if statusResponse.Code != http.StatusOK || !strings.Contains(statusResponse.Body.String(), "tracked.txt") {
		t.Fatalf("authoritative status did not reflect external edit: %d %s", statusResponse.Code, statusResponse.Body.String())
	}

	fixture.git("add", "--", "tracked.txt")
	fixture.git("commit", "-m", "external edit")
	createAPIMergeConflict(t, fixture)
	operationState := serve(t, restarted.Handler(), requestFor(t, http.MethodGet, "/api/v1/repositories/"+fixture.repo.ID+"/operation-state", nil, apiHost, apiOrigin, false))
	if operationState.Code != http.StatusOK || !strings.Contains(operationState.Body.String(), `"active":"merge"`) {
		t.Fatalf("interrupted state was not visible after restart: %d %s", operationState.Code, operationState.Body.String())
	}

	removed := filepath.Join(fixture.base, "removed-repository")
	if err := os.Rename(fixture.repoPath, removed); err != nil {
		t.Fatal(err)
	}
	staleScan := serve(t, handler, requestFor(t, http.MethodPost, "/api/v1/scans", `{"scope":"all-roots"}`, apiHost, apiOrigin, true))
	decodeResponse(t, staleScan, &scan)
	waitForScan(t, fixture.server, scan.ID)
	staleSummary, err := fixture.database.GetRepository(context.Background(), fixture.repo.ID)
	if err != nil || !staleSummary.Repository.Stale {
		t.Fatalf("missing repository metadata was not marked stale: %+v err=%v", staleSummary, err)
	}
}

func TestAPIExclusionsPersistApplyToScansAndPreserveMetadata(t *testing.T) {
	fixture := newAPIFixture(t)
	handler := fixture.server.Handler()

	initial := serve(t, handler, requestFor(t, http.MethodPost, "/api/v1/scans", `{"scope":"all-roots"}`, apiHost, apiOrigin, true))
	var scan scanRecord
	decodeResponse(t, initial, &scan)
	waitForScan(t, fixture.server, scan.ID)
	repositories, err := fixture.database.ListRepositories(context.Background(), false)
	if err != nil || len(repositories) != 1 {
		t.Fatalf("initial repositories=%+v err=%v", repositories, err)
	}
	alias, group, pinned := "Kept alias", "kept group", true
	if err := fixture.database.UpdateRepositoryMetadata(context.Background(), repositories[0].Repository.ID, store.RepositoryMetadataPatch{Alias: &alias, Group: &group, Pinned: &pinned}); err != nil {
		t.Fatal(err)
	}

	excludedRepo := filepath.Join(fixture.root, "large", "nested")
	if err := os.MkdirAll(excludedRepo, 0o755); err != nil {
		t.Fatal(err)
	}
	runAPIGit(t, fixture.gitPath, excludedRepo, "init", "-b", "main")
	create := serve(t, handler, requestFor(t, http.MethodPost, "/api/v1/exclusions", map[string]string{
		"rootId": "root", "relativePath": "large", "reason": "manual test exclusion",
	}, apiHost, apiOrigin, true))
	if create.Code != http.StatusCreated {
		t.Fatalf("create exclusion status=%d body=%s", create.Code, create.Body.String())
	}
	var exclusion store.Exclusion
	decodeResponse(t, create, &exclusion)

	for _, invalid := range []string{"../outside", "/absolute", "."} {
		response := serve(t, handler, requestFor(t, http.MethodPost, "/api/v1/exclusions", map[string]string{
			"rootId": "root", "relativePath": invalid, "reason": "invalid",
		}, apiHost, apiOrigin, true))
		if response.Code != http.StatusBadRequest {
			t.Fatalf("invalid exclusion %q status=%d body=%s", invalid, response.Code, response.Body.String())
		}
	}

	rescan := serve(t, handler, requestFor(t, http.MethodPost, "/api/v1/scans", `{"scope":"all-roots"}`, apiHost, apiOrigin, true))
	decodeResponse(t, rescan, &scan)
	waitForScan(t, fixture.server, scan.ID)
	fixture.server.scansMu.RLock()
	record := *fixture.server.scans[scan.ID]
	fixture.server.scansMu.RUnlock()
	foundManualExclusion := false
	if record.Report != nil {
		for _, skipped := range record.Report.Excluded {
			if skipped.Category == "excluded" && skipped.Reason == "manual test exclusion" {
				foundManualExclusion = true
				break
			}
		}
	}
	if !foundManualExclusion {
		t.Fatalf("scan exclusions = %+v", record.Report)
	}
	repositories, err = fixture.database.ListRepositories(context.Background(), false)
	if err != nil || len(repositories) != 1 || repositories[0].Repository.Alias != alias || repositories[0].Group != group || !repositories[0].Pinned {
		t.Fatalf("repositories after rescan=%+v err=%v", repositories, err)
	}

	restartedManager := operations.NewManager()
	defer restartedManager.Close()
	restarted := New(fixture.config, fixture.database, fixture.scanner, fixture.gitService(restartedManager), restartedManager, "restart")
	defer restarted.Close()
	listed := serve(t, restarted.Handler(), requestFor(t, http.MethodGet, "/api/v1/exclusions", nil, apiHost, apiOrigin, false))
	if listed.Code != http.StatusOK || !strings.Contains(listed.Body.String(), exclusion.ID) || !strings.Contains(listed.Body.String(), "manual test exclusion") {
		t.Fatalf("persisted exclusions status=%d body=%s", listed.Code, listed.Body.String())
	}
	deleted := serve(t, restarted.Handler(), requestFor(t, http.MethodDelete, "/api/v1/exclusions/"+exclusion.ID, nil, apiHost, apiOrigin, true))
	if deleted.Code != http.StatusNoContent {
		t.Fatalf("delete exclusion status=%d body=%s", deleted.Code, deleted.Body.String())
	}
}

func TestAPIExactPathScanUsesContainedRegistrationAndReportsCounters(t *testing.T) {
	fixture := newAPIFixture(t)
	handler := fixture.server.Handler()
	response := serve(t, handler, requestFor(t, http.MethodPost, "/api/v1/scans", map[string]any{
		"scope":      "exact-paths",
		"exactPaths": []map[string]string{{"rootId": "root", "relativePath": "project"}},
	}, apiHost, apiOrigin, true))
	if response.Code != http.StatusAccepted {
		t.Fatalf("exact scan status=%d body=%s", response.Code, response.Body.String())
	}
	var accepted scanRecord
	decodeResponse(t, response, &accepted)
	waitForScan(t, fixture.server, accepted.ID)

	get := serve(t, handler, requestFor(t, http.MethodGet, "/api/v1/scans/"+accepted.ID, nil, apiHost, apiOrigin, false))
	var completed scanRecord
	decodeResponse(t, get, &completed)
	if get.Code != http.StatusOK || completed.Scope != "exact-paths" || completed.State != "succeeded" || completed.StartedAt == nil || completed.CompletedAt == nil {
		t.Fatalf("completed exact scan = %+v status=%d", completed, get.Code)
	}
	if completed.Counters.CandidatesValidated != 1 || completed.Counters.RepositoriesAdded != 1 || len(completed.Roots) != 1 || completed.Roots[0].State != "completed" {
		t.Fatalf("exact scan progress/counters = %+v", completed)
	}
	repositories, err := fixture.database.ListRepositories(context.Background(), false)
	if err != nil || len(repositories) != 1 || repositories[0].Repository.WorktreePath != fixture.repoPath {
		t.Fatalf("exact scan repositories=%+v err=%v", repositories, err)
	}

	escape := serve(t, handler, requestFor(t, http.MethodPost, "/api/v1/scans", map[string]any{
		"scope":      "exact-paths",
		"exactPaths": []map[string]string{{"rootId": "root", "relativePath": "project/escape"}},
	}, apiHost, apiOrigin, true))
	decodeResponse(t, escape, &accepted)
	waitForTerminalScan(t, fixture.server, accepted.ID, "failed")
	fixture.server.scansMu.RLock()
	escapedScan := cloneScanRecord(fixture.server.scans[accepted.ID], time.Now().UTC())
	fixture.server.scansMu.RUnlock()
	if len(escapedScan.Errors) != 1 || !strings.Contains(escapedScan.Errors[0].Message, "outside configured root") {
		t.Fatalf("escaped exact path was not visibly rejected: %+v", escapedScan)
	}
}

const (
	apiHost   = "gitviewer.test"
	apiOrigin = "https://gitviewer.test"
)

type apiFixture struct {
	t        *testing.T
	base     string
	root     string
	repoPath string
	gitPath  string
	config   config.Config
	database *store.Store
	manager  *operations.Manager
	server   *Server
	scanner  discovery.Scanner
	runner   *gitexec.Runner
	repo     repository.Repository
}

func newAPIFixture(t *testing.T) *apiFixture {
	t.Helper()
	gitPath, err := exec.LookPath("git")
	if err != nil {
		t.Skip("installed Git is required")
	}
	base := t.TempDir()
	root := filepath.Join(base, "repositories")
	repoPath := filepath.Join(root, "project")
	if err := os.MkdirAll(repoPath, 0o755); err != nil {
		t.Fatal(err)
	}
	runAPIGit(t, gitPath, repoPath, "init", "-b", "main")
	runAPIGit(t, gitPath, repoPath, "config", "user.name", "GitViewer API Tests")
	runAPIGit(t, gitPath, repoPath, "config", "user.email", "gitviewer@example.test")
	runAPIGit(t, gitPath, repoPath, "config", "commit.gpgSign", "false")
	writeAPIFile(t, repoPath, "tracked.txt", manyLines("base", 20))
	runAPIGit(t, gitPath, repoPath, "add", "--", "tracked.txt")
	runAPIGit(t, gitPath, repoPath, "commit", "-m", "initial")
	outside := filepath.Join(base, "secret.txt")
	if err := os.WriteFile(outside, []byte("outside secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(repoPath, "escape")); err != nil {
		t.Fatal(err)
	}

	state := filepath.Join(base, "state")
	if err := os.Mkdir(state, 0o700); err != nil {
		t.Fatal(err)
	}
	databasePath := filepath.Join(state, "gitviewer.db")
	database, err := store.Open(context.Background(), databasePath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	runner, err := gitexec.NewRunner(gitPath, 5*time.Second, 4096, 4096)
	if err != nil {
		t.Fatal(err)
	}
	manager := operations.NewManager()
	t.Cleanup(manager.Close)
	manager.SetRecordHook(func(record operations.Record) error {
		if err := database.SaveOperation(context.Background(), record); err != nil {
			t.Errorf("persist operation: %v", err)
			return err
		}
		return nil
	})
	manager.SetRecordBatchHook(func(records []operations.Record) error {
		return database.SaveOperations(context.Background(), records)
	})
	cfg := config.Config{
		ListenAddress: "127.0.0.1:0", DatabasePath: databasePath, GitExecutable: gitPath,
		RepositoryRoots: []config.Root{{ID: "root", Name: "Repositories", Path: root}}, Exclusions: []config.Exclusion{},
		TrustedProxy:     config.TrustedProxy{Hosts: []string{apiHost}, Origins: []string{apiOrigin}},
		MaximumDiffBytes: 4096, MaximumDiffLines: 4, MaximumFileViewBytes: 8,
		ActiveRepositoryRefreshDebounce: 10 * time.Millisecond, DashboardStatusRefreshInterval: time.Second,
		OperationLogRetention: time.Hour,
	}
	scanner := discovery.Scanner{Inspector: repository.IdentityInspector{Runner: runner}, Concurrency: 2}
	gitService := gitservice.Service{
		Runner: runner, Reader: gitstate.Reader{Runner: runner}, Detector: gitstate.OperationDetector{}, Operations: manager,
		MaximumDiffBytes: cfg.MaximumDiffBytes, MaximumDiffLines: cfg.MaximumDiffLines, MaximumFileBytes: cfg.MaximumFileViewBytes,
	}
	server := New(cfg, database, scanner, gitService, manager, "test")
	t.Cleanup(server.Close)
	return &apiFixture{t: t, base: base, root: root, repoPath: repoPath, gitPath: gitPath, config: cfg, database: database, manager: manager, server: server, scanner: scanner, runner: runner}
}

func (f *apiFixture) git(args ...string) string {
	return runAPIGit(f.t, f.gitPath, f.repoPath, args...)
}

func (f *apiFixture) gitService(manager *operations.Manager) gitservice.Service {
	return gitservice.Service{
		Runner: f.runner, Reader: gitstate.Reader{Runner: f.runner}, Detector: gitstate.OperationDetector{}, Operations: manager,
		MaximumDiffBytes: f.config.MaximumDiffBytes, MaximumDiffLines: f.config.MaximumDiffLines, MaximumFileBytes: f.config.MaximumFileViewBytes,
	}
}

func requestFor(t *testing.T, method, path string, body any, host, origin string, mutation bool) *http.Request {
	t.Helper()
	var reader *strings.Reader
	switch value := body.(type) {
	case nil:
		reader = strings.NewReader("")
	case string:
		reader = strings.NewReader(value)
	default:
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		reader = strings.NewReader(string(raw))
	}
	request := httptest.NewRequest(method, "http://"+apiHost+path, reader)
	request.Host = host
	if origin != "" {
		request.Header.Set("Origin", origin)
	}
	if mutation {
		request.Header.Set(security.RequestHeader, security.RequestMarker)
		request.Header.Set("Content-Type", "application/json")
	}
	return request
}

func serve(t *testing.T, handler http.Handler, request *http.Request) *httptest.ResponseRecorder {
	t.Helper()
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func assertHTTPStatus(t *testing.T, handler http.Handler, request *http.Request, want int) {
	t.Helper()
	response := serve(t, handler, request)
	if response.Code != want {
		t.Fatalf("%s %s status=%d want=%d body=%s", request.Method, request.URL.Path, response.Code, want, response.Body.String())
	}
}

func decodeResponse(t *testing.T, response *httptest.ResponseRecorder, destination any) {
	t.Helper()
	if err := json.Unmarshal(response.Body.Bytes(), destination); err != nil {
		t.Fatalf("decode response status=%d body=%s: %v", response.Code, response.Body.String(), err)
	}
}

func waitForScan(t *testing.T, server *Server, id string) {
	waitForTerminalScan(t, server, id, "succeeded")
}

func waitForTerminalScan(t *testing.T, server *Server, id, want string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		server.scansMu.RLock()
		record := server.scans[id]
		state := ""
		if record != nil {
			state = record.State
		}
		server.scansMu.RUnlock()
		if state == want {
			return
		}
		if state == "failed" || state == "cancelled" {
			t.Fatalf("scan %s state=%s want=%s", id, state, want)
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("scan %s did not reach state=%s", id, want)
}

func waitAPIOperation(t *testing.T, manager *operations.Manager, id string, want operations.State) operations.Record {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		record, ok := manager.Get(id)
		if ok && (record.State == operations.StateSucceeded || record.State == operations.StateFailed || record.State == operations.StateCancelled) {
			if record.State != want {
				t.Fatalf("operation %s state=%s want=%s stderr=%s", id, record.State, want, record.Stderr)
			}
			return record
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("operation %s did not complete", id)
	return operations.Record{}
}

func waitPersistedAPIOperation(t *testing.T, database *store.Store, id string, want operations.State) operations.Record {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	var last operations.Record
	var lastErr error
	for time.Now().Before(deadline) {
		last, lastErr = database.GetOperation(context.Background(), id)
		if lastErr == nil && (last.State == operations.StateSucceeded || last.State == operations.StateFailed || last.State == operations.StateCancelled) {
			if last.State != want {
				t.Fatalf("persisted operation %s state=%s want=%s stderr=%s", id, last.State, want, last.Stderr)
			}
			return last
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("persisted operation %s did not complete: last=%+v err=%v", id, last, lastErr)
	return operations.Record{}
}

func assertExternalEditSSE(t *testing.T, fixture *apiFixture, handler http.Handler) {
	t.Helper()
	httpServer := httptest.NewServer(handler)
	defer httpServer.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, httpServer.URL+"/api/v1/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Host = apiHost
	request.Header.Set("Origin", apiOrigin)
	response, err := httpServer.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("SSE status=%d", response.StatusCode)
	}
	events := make(chan string, 1)
	go func() {
		scanner := bufio.NewScanner(response.Body)
		for scanner.Scan() {
			if strings.HasPrefix(scanner.Text(), "event: ") {
				events <- strings.TrimPrefix(scanner.Text(), "event: ")
				return
			}
		}
	}()
	writeAPIFile(t, fixture.repoPath, "tracked.txt", manyLines("external", 12))
	select {
	case event := <-events:
		if event != "repository" {
			t.Fatalf("SSE event=%q, want repository", event)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for external-edit invalidation")
	}
}

func createAPIMergeConflict(t *testing.T, fixture *apiFixture) {
	t.Helper()
	fixture.git("switch", "-c", "other")
	writeAPIFile(t, fixture.repoPath, "tracked.txt", "other\n")
	fixture.git("commit", "-am", "other")
	fixture.git("switch", "main")
	writeAPIFile(t, fixture.repoPath, "tracked.txt", "main\n")
	fixture.git("commit", "-am", "main")
	cmd := exec.Command(fixture.gitPath, "merge", "other")
	cmd.Dir = fixture.repoPath
	cmd.Env = append(os.Environ(), "GIT_EDITOR=true", "LC_ALL=C")
	if output, err := cmd.CombinedOutput(); err == nil {
		t.Fatalf("merge unexpectedly succeeded: %s", output)
	}
}

func runAPIGit(t *testing.T, gitPath, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command(gitPath, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_EDITOR=true", "GIT_SEQUENCE_EDITOR=true", "LC_ALL=C")
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, output)
	}
	return string(output)
}

func writeAPIFile(t *testing.T, root, path, content string) {
	t.Helper()
	full := filepath.Join(root, path)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func manyLines(prefix string, count int) string {
	var buffer bytes.Buffer
	for index := range count {
		_, _ = fmt.Fprintf(&buffer, "%s-%02d value value value\n", prefix, index)
	}
	return buffer.String()
}
