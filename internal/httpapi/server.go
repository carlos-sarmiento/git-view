package httpapi

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/carlos-sarmiento/git-view/internal/config"
	"github.com/carlos-sarmiento/git-view/internal/discovery"
	"github.com/carlos-sarmiento/git-view/internal/gitservice"
	"github.com/carlos-sarmiento/git-view/internal/operations"
	"github.com/carlos-sarmiento/git-view/internal/repository"
	"github.com/carlos-sarmiento/git-view/internal/security"
	"github.com/carlos-sarmiento/git-view/internal/store"
	"github.com/carlos-sarmiento/git-view/internal/watcher"
	webassets "github.com/carlos-sarmiento/git-view/web"
)

type Server struct {
	Config     config.Config
	Store      *store.Store
	Scanner    discovery.Scanner
	Git        gitservice.Service
	Operations *operations.Manager
	Events     *Broker
	Poller     *watcher.Poller
	Version    string

	scansMu              sync.RWMutex
	scans                map[string]*scanRecord
	scanGenerationMu     sync.Mutex
	latestRootGeneration map[string]uint64
	nextRootGeneration   uint64
	watchMu              sync.Mutex
	watched              map[string]string
	watchHealth          map[string]bool
	invalidationMu       sync.Mutex
	lastInvalidation     map[string]time.Time
	statusMu             sync.Mutex
	statusCache          map[string]repositoryStatusCacheEntry
	statusInFlight       map[string]*repositoryStatusCall
	statusReader         func(context.Context, repository.Repository) (gitservice.Status, error)
	watchCtx             context.Context
	watchCancel          context.CancelFunc
	operationUnsubscribe func()
}

const (
	repositoryStatusCacheTTL = time.Minute
	terminalScanRetention    = 500
	// Older terminal scans keep only their skip and error counts, so history
	// does not grow with the size of the scanned trees.
	fullScanReportRetention = 3
	defaultScanListLimit    = 20
)

type repositoryStatusCacheEntry struct {
	status    gitservice.Status
	refreshed time.Time
}

type repositoryStatusCall struct {
	done        chan struct{}
	status      gitservice.Status
	err         error
	invalidated bool
}

type scanRecord struct {
	ID          string            `json:"id"`
	State       string            `json:"state"`
	Scope       string            `json:"scope"`
	CreatedAt   time.Time         `json:"createdAt"`
	StartedAt   *time.Time        `json:"startedAt"`
	CompletedAt *time.Time        `json:"completedAt"`
	ElapsedMS   int64             `json:"elapsedMs"`
	Cancelled   bool              `json:"cancelled"`
	Counters    scanCounters      `json:"counters"`
	Roots       []scanRootResult  `json:"roots"`
	SkipCounts  map[string]int    `json:"skipCounts"`
	ErrorCount  int               `json:"errorCount"`
	Trimmed     bool              `json:"reportTrimmed,omitempty"`
	Skips       []scanSkip        `json:"skips,omitempty"`
	Errors      []scanAPIError    `json:"errors,omitempty"`
	Report      *discovery.Report `json:"-"`
	Generations map[string]uint64 `json:"-"`
}

type scanCounters struct {
	DirectoriesVisited    int64 `json:"directoriesVisited"`
	CandidatesValidated   int64 `json:"candidatesValidated"`
	RepositoriesAdded     int   `json:"repositoriesAdded"`
	RepositoriesChanged   int   `json:"repositoriesChanged"`
	RepositoriesUnchanged int   `json:"repositoriesUnchanged"`
	RepositoriesStale     int   `json:"repositoriesStale"`
	RepositoriesRemoved   int   `json:"repositoriesRemoved"`
}

type scanRootResult struct {
	RootID  string `json:"rootId"`
	State   string `json:"state"`
	Message string `json:"message,omitempty"`
}

type scanSkip struct {
	RootID       string `json:"rootId"`
	RelativePath string `json:"relativePath"`
	Category     string `json:"category"`
	Rule         string `json:"rule,omitempty"`
	Reason       string `json:"reason"`
}

type scanAPIError struct {
	RootID       string `json:"rootId"`
	RelativePath string `json:"relativePath,omitempty"`
	Message      string `json:"message"`
}

type exactScanPath struct {
	Root         config.Root
	RelativePath string
}

type scanExactPathRequest struct {
	RootID       string `json:"rootId"`
	RelativePath string `json:"relativePath"`
}

func New(config config.Config, database *store.Store, scanner discovery.Scanner, git gitservice.Service, operationManager *operations.Manager, version string) *Server {
	watchCtx, watchCancel := context.WithCancel(context.Background())
	pollInterval := config.ActiveRepositoryRefreshDebounce
	if pollInterval < 100*time.Millisecond {
		pollInterval = 100 * time.Millisecond
	}
	if pollInterval > time.Second {
		pollInterval = time.Second
	}
	server := &Server{
		Config: config, Store: database, Scanner: scanner, Git: git, Operations: operationManager,
		Events: NewBroker(), Poller: watcher.NewPoller(pollInterval), Version: version,
		scans: make(map[string]*scanRecord), watched: make(map[string]string), watchHealth: make(map[string]bool),
		lastInvalidation:     make(map[string]time.Time),
		statusCache:          make(map[string]repositoryStatusCacheEntry),
		statusInFlight:       make(map[string]*repositoryStatusCall),
		latestRootGeneration: make(map[string]uint64),
		watchCtx:             watchCtx, watchCancel: watchCancel,
	}
	server.statusReader = server.Git.Status
	server.restoreScans(context.Background())
	if config.OperationLogRetention > 0 && database != nil {
		if _, err := database.DeleteOperationsBefore(context.Background(), time.Now().Add(-config.OperationLogRetention)); err != nil {
			slog.Error("prune expired Git operations", "error", err)
		}
	}
	if operationManager != nil {
		channel, unsubscribe := operationManager.Subscribe(64)
		server.operationUnsubscribe = unsubscribe
		go func() {
			for event := range channel {
				server.forwardOperationEvent(event)
			}
		}()
	}
	return server
}

func (s *Server) forwardOperationEvent(event operations.Event) {
	if event.Type == operations.EventResync {
		s.Events.Publish("resync", "", nil)
		return
	}
	s.invalidateRepositoryStatus(event.Operation.RepositoryID)
	s.Events.Publish("operation", event.Operation.RepositoryID, event)
}

func (s *Server) Close() {
	if s.operationUnsubscribe != nil {
		s.operationUnsubscribe()
	}
	if s.watchCancel != nil {
		s.watchCancel()
	}
	if s.Poller != nil {
		s.Poller.Close()
	}
}

func (s *Server) Handler() http.Handler {
	api := http.NewServeMux()
	api.HandleFunc("GET /api/v1/health", s.health)
	api.HandleFunc("GET /api/v1/config/public", s.publicConfig)
	api.HandleFunc("GET /api/v1/diagnostics", s.diagnostics)
	api.HandleFunc("GET /api/v1/preferences/ui", s.getUIPreference)
	api.HandleFunc("PUT /api/v1/preferences/ui", s.putUIPreference)
	api.Handle("GET /api/v1/events", s.Events)
	api.HandleFunc("GET /api/v1/scans", s.listScans)
	api.HandleFunc("POST /api/v1/scans", s.createScan)
	api.HandleFunc("GET /api/v1/scans/{scanId}", s.getScan)
	api.HandleFunc("GET /api/v1/exclusions", s.listExclusions)
	api.HandleFunc("POST /api/v1/exclusions", s.createExclusion)
	api.HandleFunc("DELETE /api/v1/exclusions/{exclusionId}", s.deleteExclusion)
	api.HandleFunc("GET /api/v1/repositories", s.listRepositories)
	api.HandleFunc("POST /api/v1/repositories/register", s.registerRepository)
	api.HandleFunc("GET /api/v1/repositories/{repoId}", s.getRepository)
	api.HandleFunc("PATCH /api/v1/repositories/{repoId}/metadata", s.patchRepository)
	api.HandleFunc("GET /api/v1/repositories/{repoId}/status", s.repositoryStatus)
	api.HandleFunc("GET /api/v1/repositories/{repoId}/tree", s.repositoryTree)
	api.HandleFunc("GET /api/v1/repositories/{repoId}/files/content", s.fileContent)
	api.HandleFunc("GET /api/v1/repositories/{repoId}/diff", s.diff)
	api.HandleFunc("POST /api/v1/repositories/{repoId}/stage", s.stage)
	api.HandleFunc("POST /api/v1/repositories/{repoId}/unstage", s.unstage)
	api.HandleFunc("POST /api/v1/repositories/{repoId}/discard/preview", s.discardPreview)
	api.HandleFunc("POST /api/v1/repositories/{repoId}/discard", s.discard)
	api.HandleFunc("GET /api/v1/repositories/{repoId}/commits", s.commits)
	api.HandleFunc("POST /api/v1/repositories/{repoId}/commits", s.createCommit)
	api.HandleFunc("GET /api/v1/repositories/{repoId}/commits/{sha}", s.commitDetail)
	api.HandleFunc("GET /api/v1/repositories/{repoId}/commits/{sha}/diff", s.commitDiff)
	api.HandleFunc("POST /api/v1/repositories/{repoId}/fetch", s.fetch)
	api.HandleFunc("POST /api/v1/repositories/{repoId}/pull", s.pull)
	api.HandleFunc("POST /api/v1/repositories/{repoId}/push", s.push)
	api.HandleFunc("POST /api/v1/repositories/{repoId}/publish", s.publish)
	api.HandleFunc("POST /api/v1/repositories/{repoId}/sync", s.syncRepository)
	api.HandleFunc("GET /api/v1/repositories/{repoId}/branches", s.branches)
	api.HandleFunc("POST /api/v1/repositories/{repoId}/branches", s.createBranch)
	api.HandleFunc("POST /api/v1/repositories/{repoId}/checkout", s.checkout)
	api.HandleFunc("GET /api/v1/repositories/{repoId}/operation-state", s.operationState)
	api.HandleFunc("POST /api/v1/repositories/{repoId}/operation-state/continue", s.continueOperation)
	api.HandleFunc("POST /api/v1/repositories/{repoId}/operation-state/abort", s.abortOperation)
	api.HandleFunc("GET /api/v1/operations", s.listOperations)
	api.HandleFunc("GET /api/v1/operations/{operationId}", s.getOperation)
	api.HandleFunc("POST /api/v1/operations/{operationId}/cancel", s.cancelOperation)

	guardedAPI := security.SecureHeaders(security.BrowserGuard(s.Config.TrustedProxy.Hosts, s.Config.TrustedProxy.Origins, api))
	spa := security.SecureHeaders(security.BrowserGuard(s.Config.TrustedProxy.Hosts, s.Config.TrustedProxy.Origins, spaHandler(webassets.Files())))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			guardedAPI.ServeHTTP(w, r)
			return
		}
		spa.ServeHTTP(w, r)
	})
}

func (s *Server) StartInitialScan(ctx context.Context) string {
	return s.startScan(ctx, "all-roots", s.Config.RepositoryRoots, s.Config.Exclusions, nil)
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	databaseError := s.Store.Ping(r.Context())
	dataDirectoryError := directoryAvailable(filepath.Dir(s.Config.DatabasePath))
	status := "healthy"
	code := http.StatusOK
	if databaseError != nil || dataDirectoryError != nil || s.Config.GitExecutable == "" {
		status, code = "unhealthy", http.StatusServiceUnavailable
	}
	gitMessage := "configured"
	if s.Config.GitExecutable == "" {
		gitMessage = "not configured"
	}
	writeJSON(w, code, map[string]any{
		"status": status, "version": s.Version,
		"git":           map[string]any{"healthy": s.Config.GitExecutable != "", "message": gitMessage},
		"database":      map[string]any{"healthy": databaseError == nil, "message": errorString(databaseError)},
		"dataDirectory": map[string]any{"healthy": dataDirectoryError == nil, "message": errorString(dataDirectoryError)},
	})
}

func (s *Server) publicConfig(w http.ResponseWriter, _ *http.Request) {
	roots := make([]map[string]string, 0, len(s.Config.RepositoryRoots))
	for _, root := range s.Config.RepositoryRoots {
		roots = append(roots, map[string]string{"id": root.ID, "name": root.Name})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"roots":   roots,
		"limits":  map[string]any{"maxDiffBytes": s.Config.MaximumDiffBytes, "maxDiffLines": s.Config.MaximumDiffLines, "maxFileViewBytes": s.Config.MaximumFileViewBytes},
		"refresh": map[string]any{"dashboardIntervalMs": s.Config.DashboardStatusRefreshInterval.Milliseconds(), "activeRepositoryDebounceMs": s.Config.ActiveRepositoryRefreshDebounce.Milliseconds()},
	})
}

func (s *Server) diagnostics(w http.ResponseWriter, r *http.Request) {
	repositories, repositoryErr := s.Store.ListRepositories(r.Context(), true)
	databaseErr := s.Store.Ping(r.Context())
	repositoryCounts := map[string]int{"total": len(repositories), "active": 0, "stale": 0}
	for _, summary := range repositories {
		if summary.Repository.Stale {
			repositoryCounts["stale"]++
		} else {
			repositoryCounts["active"]++
		}
	}
	operationCounts := map[string]int{
		"total": 0, "queued": 0, "running": 0, "succeeded": 0, "failed": 0, "cancelled": 0,
	}
	for _, record := range s.Operations.List() {
		operationCounts["total"]++
		operationCounts[string(record.State)]++
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"database":        map[string]any{"healthy": databaseErr == nil, "message": errorString(databaseErr)},
		"repositories":    repositoryCounts,
		"repositoryError": errorString(repositoryErr),
		"watcher":         map[string]any{"healthy": s.watcherHealthy(), "activePollers": s.Poller.ActiveCount(), "fallback": "polling"},
		"sseClients":      s.Events.SubscriberCount(),
		"operations":      operationCounts,
		"latestScan":      s.latestScanDiagnostics(time.Now().UTC()),
	})
}

func (s *Server) latestScanDiagnostics(now time.Time) any {
	s.scansMu.RLock()
	defer s.scansMu.RUnlock()
	var latest *scanRecord
	for _, scan := range s.scans {
		if latest == nil || scan.CreatedAt.After(latest.CreatedAt) {
			latest = scan
		}
	}
	if latest == nil {
		return nil
	}
	_, errorCount := scanReportCounts(latest)
	end := now
	if latest.CompletedAt != nil {
		end = *latest.CompletedAt
	}
	started := latest.CreatedAt
	if latest.StartedAt != nil {
		started = *latest.StartedAt
	}
	return map[string]any{
		"id": latest.ID, "status": latest.State,
		"durationMs": end.Sub(started).Milliseconds(),
		"found":      latest.Counters.RepositoriesAdded + latest.Counters.RepositoriesChanged + latest.Counters.RepositoriesUnchanged,
		"errors":     errorCount,
	}
}

func (s *Server) watcherHealthy() bool {
	s.watchMu.Lock()
	defer s.watchMu.Unlock()
	for _, healthy := range s.watchHealth {
		if !healthy {
			return false
		}
	}
	return true
}

func (s *Server) listScans(w http.ResponseWriter, r *http.Request) {
	limit := defaultScanListLimit
	if raw := r.URL.Query().Get("limit"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 || value > terminalScanRetention {
			writeProblem(w, http.StatusBadRequest, fmt.Errorf("limit must be an integer from 1 to %d", terminalScanRetention))
			return
		}
		limit = value
	}
	now := time.Now().UTC()
	s.scansMu.RLock()
	scans := make([]*scanRecord, 0, len(s.scans))
	for _, scan := range s.scans {
		scans = append(scans, scan)
	}
	sort.Slice(scans, func(i, j int) bool {
		if scans[i].CreatedAt.Equal(scans[j].CreatedAt) {
			return scans[i].ID > scans[j].ID
		}
		return scans[i].CreatedAt.After(scans[j].CreatedAt)
	})
	items := make([]scanRecord, 0, min(limit, len(scans)))
	for index, scan := range scans {
		// Active scans stay listed beyond the limit so clients always see that a
		// scan is in progress.
		if index < limit || store.ScanIsActive(scan.State) {
			items = append(items, summarizeScan(scan, now))
		}
	}
	s.scansMu.RUnlock()
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) createScan(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Scope      string                 `json:"scope"`
		RootIDs    []string               `json:"rootIds"`
		ExactPaths []scanExactPathRequest `json:"exactPaths"`
	}
	if err := decodeJSON(r, &request); err != nil {
		writeProblem(w, http.StatusBadRequest, err)
		return
	}
	roots, exactPaths, err := s.validateScanRequest(request.Scope, request.RootIDs, request.ExactPaths)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, err)
		return
	}
	id := s.startScan(context.Background(), request.Scope, roots, s.Config.Exclusions, exactPaths)
	s.scansMu.RLock()
	record := cloneScanRecord(s.scans[id], time.Now().UTC())
	s.scansMu.RUnlock()
	writeJSON(w, http.StatusAccepted, record)
}

func (s *Server) getScan(w http.ResponseWriter, r *http.Request) {
	s.scansMu.RLock()
	record, ok := s.scans[r.PathValue("scanId")]
	if ok {
		copy := cloneScanRecord(record, time.Now().UTC())
		record = &copy
	}
	s.scansMu.RUnlock()
	if !ok {
		writeProblem(w, http.StatusNotFound, errors.New("scan not found"))
		return
	}
	writeJSON(w, http.StatusOK, record)
}

func (s *Server) startScan(ctx context.Context, scope string, roots []config.Root, exclusions []config.Exclusion, exactPaths []exactScanPath) string {
	now := time.Now().UTC()
	id := fmt.Sprintf("scan_%d", now.UnixNano())
	record := &scanRecord{
		ID: id, State: "queued", Scope: scope, CreatedAt: now,
		Roots: make([]scanRootResult, len(roots)), Generations: make(map[string]uint64, len(roots)),
	}
	s.scanGenerationMu.Lock()
	if s.latestRootGeneration == nil {
		s.latestRootGeneration = make(map[string]uint64)
	}
	for index, root := range roots {
		record.Roots[index] = scanRootResult{RootID: root.ID, State: "queued"}
		s.nextRootGeneration++
		record.Generations[root.ID] = s.nextRootGeneration
		s.latestRootGeneration[root.ID] = s.nextRootGeneration
	}
	s.scanGenerationMu.Unlock()
	s.scansMu.Lock()
	s.scans[id] = record
	queued := cloneScanRecord(record, now)
	s.scansMu.Unlock()
	s.persistScan(&queued)
	s.Events.Publish("scan", "", summarizeScan(&queued, now))
	mergedExclusions, exclusionErr := s.mergedExclusions(ctx, exclusions)
	go func() {
		if exclusionErr != nil {
			s.finishFailedScan(record, exclusionErr)
			return
		}
		s.runScan(ctx, record, roots, mergedExclusions, exactPaths)
	}()
	return id
}

func (s *Server) validateScanRequest(scope string, rootIDs []string, requestedExactPaths []scanExactPathRequest) ([]config.Root, []exactScanPath, error) {
	switch scope {
	case "all-roots":
		if len(rootIDs) != 0 || len(requestedExactPaths) != 0 {
			return nil, nil, errors.New("all-roots scope does not accept rootIds or exactPaths")
		}
		return append([]config.Root(nil), s.Config.RepositoryRoots...), nil, nil
	case "roots":
		if len(rootIDs) == 0 || len(requestedExactPaths) != 0 {
			return nil, nil, errors.New("roots scope requires rootIds and does not accept exactPaths")
		}
		seen := make(map[string]struct{}, len(rootIDs))
		roots := make([]config.Root, 0, len(rootIDs))
		for _, id := range rootIDs {
			if _, duplicate := seen[id]; duplicate {
				return nil, nil, errors.New("rootIds must be unique")
			}
			root, ok := s.root(id)
			if !ok {
				return nil, nil, fmt.Errorf("unknown configured root %q", id)
			}
			seen[id] = struct{}{}
			roots = append(roots, root)
		}
		return roots, nil, nil
	case "exact-paths":
		if len(requestedExactPaths) == 0 || len(rootIDs) != 0 {
			return nil, nil, errors.New("exact-paths scope requires exactPaths and does not accept rootIds")
		}
		seenPaths := make(map[string]struct{}, len(requestedExactPaths))
		seenRoots := make(map[string]struct{})
		var roots []config.Root
		exactPaths := make([]exactScanPath, 0, len(requestedExactPaths))
		for _, requested := range requestedExactPaths {
			root, ok := s.root(requested.RootID)
			if !ok {
				return nil, nil, fmt.Errorf("unknown configured root %q", requested.RootID)
			}
			relativePath, err := exclusionRelativePath(root.Path, requested.RelativePath)
			if err != nil {
				return nil, nil, err
			}
			key := root.ID + "\x00" + relativePath
			if _, duplicate := seenPaths[key]; duplicate {
				return nil, nil, errors.New("exactPaths must be unique")
			}
			seenPaths[key] = struct{}{}
			exactPaths = append(exactPaths, exactScanPath{Root: root, RelativePath: relativePath})
			if _, exists := seenRoots[root.ID]; !exists {
				seenRoots[root.ID] = struct{}{}
				roots = append(roots, root)
			}
		}
		return roots, exactPaths, nil
	default:
		return nil, nil, errors.New("scope must be all-roots, roots, or exact-paths")
	}
}

func (s *Server) mergedExclusions(ctx context.Context, configured []config.Exclusion) ([]config.Exclusion, error) {
	merged := append([]config.Exclusion(nil), configured...)
	if s.Store == nil {
		return merged, nil
	}
	persisted, err := s.Store.ListExclusions(ctx)
	if err != nil {
		return nil, err
	}
	for _, exclusion := range persisted {
		merged = append(merged, config.Exclusion{
			RootID: exclusion.RootID, Path: exclusion.RelativePath, Reason: exclusion.Reason,
		})
	}
	return merged, nil
}

func (s *Server) runScan(ctx context.Context, record *scanRecord, roots []config.Root, exclusions []config.Exclusion, exactPaths []exactScanPath) {
	started := time.Now().UTC()
	s.updateScan(record, func(current *scanRecord) {
		current.State = "running"
		current.StartedAt = &started
	})

	report := discovery.Report{ID: record.ID, StartedAt: started}
	var scanErr error
	rootFailures := make(map[string]error)
	reconciledAny := false
	if record.Scope == "exact-paths" {
		rootFailures = s.runExactPathScan(ctx, record, exactPaths, &report)
		if ctx.Err() != nil {
			scanErr = ctx.Err()
		}
	} else {
		for index, root := range roots {
			if ctx.Err() != nil {
				scanErr = ctx.Err()
				break
			}
			s.updateScan(record, func(current *scanRecord) { current.Roots[index].State = "scanning" })
			rootReport, err := s.Scanner.Scan(ctx, []config.Root{root}, exclusions)
			mergeDiscoveryReport(&report, rootReport)
			rootErr := err
			if rootErr == nil && !rootReport.RootComplete(root.ID) {
				rootErr = fmt.Errorf("repository root scan was incomplete")
			}
			s.updateScan(record, func(current *scanRecord) {
				current.Counters.DirectoriesVisited = report.DirectoriesVisited
				current.Counters.CandidatesValidated = report.CandidatesValidated
				current.Skips = s.scanSkips(report.Excluded)
				current.Errors = s.scanErrors(report.Errors)
				if rootErr != nil {
					current.Roots[index].State = "failed"
					current.Roots[index].Message = rootErr.Error()
				} else {
					current.Roots[index].State = "completed"
				}
			})
			if err != nil {
				scanErr = err
				break
			}
			if rootErr != nil {
				rootFailures[root.ID] = rootErr
				continue
			}
			rootRepositories := repositoriesForRoot(rootReport.Repositories, root.ID)
			reconciled, applied, reconcileErr := s.reconcileRootSnapshot(record, root.ID, rootRepositories, true)
			if reconcileErr != nil {
				scanErr = reconcileErr
				rootFailures[root.ID] = reconcileErr
				s.updateScan(record, func(current *scanRecord) {
					current.Roots[index].State = "failed"
					current.Roots[index].Message = reconcileErr.Error()
				})
				break
			}
			if applied {
				reconciledAny = true
				s.addReconcileCounters(record, reconciled)
			}
		}
	}

	completed := time.Now().UTC()
	report.CompletedAt = completed
	report.Cancelled = errors.Is(scanErr, context.Canceled) || errors.Is(scanErr, context.DeadlineExceeded)
	if scanErr == nil && record.Scope == "exact-paths" {
		for _, root := range roots {
			if _, failed := rootFailures[root.ID]; failed {
				continue
			}
			rootRepositories := repositoriesForRoot(report.Repositories, root.ID)
			reconciled, applied, err := s.reconcileRootSnapshot(record, root.ID, rootRepositories, false)
			if err != nil {
				scanErr = err
				break
			}
			if applied {
				reconciledAny = true
				s.addReconcileCounters(record, reconciled)
			}
		}
	}
	if reconciledAny {
		s.pruneStaleWatchers(context.Background())
	}

	s.updateScan(record, func(current *scanRecord) {
		current.CompletedAt = &completed
		current.ElapsedMS = completed.Sub(started).Milliseconds()
		current.Report = &report
		current.Counters.DirectoriesVisited = report.DirectoriesVisited
		current.Counters.CandidatesValidated = report.CandidatesValidated
		current.Skips = s.scanSkips(report.Excluded)
		current.Errors = s.scanErrors(report.Errors)
		switch {
		case report.Cancelled:
			current.State = "cancelled"
			current.Cancelled = true
		case scanErr != nil || len(rootFailures) > 0:
			current.State = "failed"
			if scanErr != nil {
				current.Errors = append(current.Errors, scanAPIError{RootID: firstScanRootID(current), Message: scanErr.Error()})
			}
		default:
			current.State = "succeeded"
		}
	})
	s.pruneScanHistory(context.Background())
}

func repositoriesForRoot(repositories []repository.Repository, rootID string) []repository.Repository {
	filtered := make([]repository.Repository, 0)
	for _, repo := range repositories {
		if repo.RootID == rootID {
			filtered = append(filtered, repo)
		}
	}
	return filtered
}

func (s *Server) reconcileRootSnapshot(record *scanRecord, rootID string, repositories []repository.Repository, authoritative bool) (store.ReconcileResult, bool, error) {
	generation := record.Generations[rootID]
	s.scanGenerationMu.Lock()
	defer s.scanGenerationMu.Unlock()
	if generation == 0 || generation < s.latestRootGeneration[rootID] {
		return store.ReconcileResult{}, false, nil
	}
	var scannedRootIDs []string
	if authoritative {
		scannedRootIDs = []string{rootID}
	}
	result, err := s.Store.ReconcileRepositories(context.Background(), scannedRootIDs, repositories)
	if err != nil {
		return store.ReconcileResult{}, false, err
	}
	return result, true, nil
}

func (s *Server) addReconcileCounters(record *scanRecord, reconciled store.ReconcileResult) {
	s.updateScan(record, func(current *scanRecord) {
		current.Counters.RepositoriesAdded += reconciled.Added
		current.Counters.RepositoriesChanged += reconciled.Updated
		current.Counters.RepositoriesUnchanged += reconciled.Unchanged
		current.Counters.RepositoriesStale += reconciled.Stale
	})
}

func (s *Server) runExactPathScan(ctx context.Context, record *scanRecord, exactPaths []exactScanPath, report *discovery.Report) map[string]error {
	rootIndexes := make(map[string]int, len(record.Roots))
	for index, root := range record.Roots {
		rootIndexes[root.RootID] = index
	}
	rootFailures := make(map[string]error)
	seenRepositories := make(map[string]struct{})
	for _, exact := range exactPaths {
		if ctx.Err() != nil {
			return rootFailures
		}
		index := rootIndexes[exact.Root.ID]
		s.updateScan(record, func(current *scanRecord) { current.Roots[index].State = "scanning" })
		path := filepath.Join(exact.Root.Path, filepath.FromSlash(exact.RelativePath))
		repo, err := s.Scanner.Register(ctx, exact.Root, path)
		report.CandidatesValidated++
		if err != nil {
			report.Errors = append(report.Errors, discovery.ScanError{RootID: exact.Root.ID, Path: path, Error: err.Error()})
			rootFailures[exact.Root.ID] = err
		} else if _, duplicate := seenRepositories[repo.ID]; !duplicate {
			seenRepositories[repo.ID] = struct{}{}
			report.Repositories = append(report.Repositories, repo)
		}
		s.updateScan(record, func(current *scanRecord) {
			current.Counters.CandidatesValidated = report.CandidatesValidated
			current.Errors = s.scanErrors(report.Errors)
		})
	}
	for index := range record.Roots {
		rootID := record.Roots[index].RootID
		s.updateScan(record, func(current *scanRecord) {
			if err, failed := rootFailures[rootID]; failed {
				current.Roots[index].State = "failed"
				current.Roots[index].Message = err.Error()
			} else {
				current.Roots[index].State = "completed"
			}
		})
	}
	for rootID := range rootFailures {
		report.IncompleteRoots = append(report.IncompleteRoots, rootID)
	}
	sort.Strings(report.IncompleteRoots)
	return rootFailures
}

func mergeDiscoveryReport(destination *discovery.Report, source discovery.Report) {
	destination.RootsScanned = append(destination.RootsScanned, source.RootsScanned...)
	destination.IncompleteRoots = append(destination.IncompleteRoots, source.IncompleteRoots...)
	destination.DirectoriesVisited += source.DirectoriesVisited
	destination.CandidatesValidated += source.CandidatesValidated
	destination.Repositories = append(destination.Repositories, source.Repositories...)
	destination.Excluded = append(destination.Excluded, source.Excluded...)
	destination.Errors = append(destination.Errors, source.Errors...)
}

func (s *Server) scanSkips(skips []discovery.Skip) []scanSkip {
	result := make([]scanSkip, 0, len(skips))
	for _, skipped := range skips {
		category := skipped.Category
		if category == "" {
			category = "excluded"
			if strings.HasPrefix(skipped.Reason, "symlink not followed") {
				category = "symlink"
			}
		}
		result = append(result, scanSkip{
			RootID: skipped.RootID, RelativePath: s.relativeScanPath(skipped.RootID, skipped.Path),
			Category: category, Rule: skipped.Reason, Reason: skipped.Reason,
		})
	}
	return result
}

func (s *Server) scanErrors(scanErrors []discovery.ScanError) []scanAPIError {
	result := make([]scanAPIError, 0, len(scanErrors))
	for _, scanError := range scanErrors {
		result = append(result, scanAPIError{
			RootID: scanError.RootID, RelativePath: s.relativeScanPath(scanError.RootID, scanError.Path), Message: scanError.Error,
		})
	}
	return result
}

func (s *Server) relativeScanPath(rootID, path string) string {
	root, ok := s.root(rootID)
	if !ok || path == "" {
		return filepath.ToSlash(path)
	}
	relative, err := filepath.Rel(root.Path, path)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return filepath.ToSlash(path)
	}
	return filepath.ToSlash(relative)
}

func (s *Server) updateScan(record *scanRecord, update func(*scanRecord)) {
	now := time.Now().UTC()
	s.scansMu.Lock()
	update(record)
	copy := cloneScanRecord(record, now)
	s.scansMu.Unlock()
	s.persistScan(&copy)
	s.Events.Publish("scan", "", summarizeScan(&copy, now))
}

func (s *Server) finishFailedScan(record *scanRecord, scanErr error) {
	completed := time.Now().UTC()
	s.updateScan(record, func(current *scanRecord) {
		current.State = "failed"
		current.CompletedAt = &completed
		current.Errors = append(current.Errors, scanAPIError{RootID: firstScanRootID(current), Message: scanErr.Error()})
	})
	s.pruneScanHistory(context.Background())
}

func firstScanRootID(record *scanRecord) string {
	if len(record.Roots) == 0 {
		return "scan"
	}
	return record.Roots[0].RootID
}

func (s *Server) persistScan(record *scanRecord) {
	if s.Store == nil || record == nil {
		return
	}
	raw, err := json.Marshal(record)
	if err != nil {
		slog.Error("encode scan report", "scanId", record.ID, "error", err)
		return
	}
	if err := s.Store.SaveScan(context.Background(), store.Scan{
		ID: record.ID, State: record.State, StartedAt: scanStartedAt(record),
		CompletedAt: record.CompletedAt, Report: raw,
	}); err != nil {
		slog.Error("persist scan report", "scanId", record.ID, "error", err)
	}
}

func (s *Server) restoreScans(ctx context.Context) {
	if s.Store == nil {
		return
	}
	persisted, err := s.Store.ListRetainedScans(ctx, terminalScanRetention)
	if err != nil {
		slog.Error("restore scan reports", "error", err)
		return
	}
	for _, item := range persisted {
		var record scanRecord
		if err := json.Unmarshal(item.Report, &record); err != nil {
			slog.Error("decode persisted scan report", "scanId", item.ID, "error", err)
			continue
		}
		record.ID = item.ID
		record.State = item.State
		if record.State == "completed" {
			record.State = "succeeded"
		}
		if record.CreatedAt.IsZero() {
			record.CreatedAt = item.StartedAt
		}
		if record.StartedAt == nil {
			started := item.StartedAt
			record.StartedAt = &started
		}
		record.CompletedAt = item.CompletedAt
		if record.State == "queued" || record.State == "running" {
			completed := time.Now().UTC()
			record.State = "failed"
			record.CompletedAt = &completed
			record.Errors = append(record.Errors, scanAPIError{Message: "service restarted while scan was running"})
			s.persistScan(&record)
		}
		copy := record
		s.scans[record.ID] = &copy
	}
	s.pruneScanHistory(ctx)
}

func (s *Server) pruneScanHistory(ctx context.Context) {
	now := time.Now().UTC()
	s.scansMu.Lock()
	terminal := make([]*scanRecord, 0, len(s.scans))
	for _, record := range s.scans {
		if !store.ScanIsActive(record.State) {
			terminal = append(terminal, record)
		}
	}
	sort.Slice(terminal, func(i, j int) bool {
		left, right := terminalScanOrderTime(terminal[i]), terminalScanOrderTime(terminal[j])
		if left.Equal(right) {
			leftStarted, rightStarted := scanStartedAt(terminal[i]), scanStartedAt(terminal[j])
			if leftStarted.Equal(rightStarted) {
				return terminal[i].ID > terminal[j].ID
			}
			return leftStarted.After(rightStarted)
		}
		return left.After(right)
	})
	var trimmed []scanRecord
	for index, record := range terminal {
		switch {
		case index >= terminalScanRetention:
			delete(s.scans, record.ID)
		case index >= fullScanReportRetention && !record.Trimmed:
			trimScanReport(record)
			trimmed = append(trimmed, cloneScanRecord(record, now))
		}
	}
	s.scansMu.Unlock()
	// Persisting trimmed records rewrites their stored reports, including rows
	// restored from before trimming existed, ahead of the store's own prune.
	for index := range trimmed {
		s.persistScan(&trimmed[index])
	}
	if s.Store != nil {
		if _, err := s.Store.PruneScans(ctx, terminalScanRetention); err != nil {
			slog.Error("prune scan history", "error", err)
		}
	}
}

// trimScanReport drops a record's skip and error lists, keeping their counts.
// SkipCounts and ErrorCount are authoritative only for a trimmed record.
func trimScanReport(record *scanRecord) {
	record.SkipCounts, record.ErrorCount = scanReportCounts(record)
	record.Skips, record.Errors, record.Report = nil, nil, nil
	record.Trimmed = true
}

// scanReportCounts returns the skip counts by category and the error count,
// derived from the lists unless the record's report has been trimmed.
func scanReportCounts(record *scanRecord) (map[string]int, int) {
	counts := make(map[string]int)
	if record.Trimmed {
		for category, count := range record.SkipCounts {
			counts[category] = count
		}
		return counts, record.ErrorCount
	}
	for _, skipped := range record.Skips {
		counts[skipped.Category]++
	}
	return counts, len(record.Errors)
}

func terminalScanOrderTime(record *scanRecord) time.Time {
	if record.CompletedAt != nil {
		return *record.CompletedAt
	}
	if record.StartedAt != nil {
		return *record.StartedAt
	}
	return record.CreatedAt
}

func scanStartedAt(record *scanRecord) time.Time {
	if record.StartedAt != nil {
		return *record.StartedAt
	}
	return record.CreatedAt
}

// summarizeScan copies a scan with its skip and error lists reduced to counts,
// the shape used by the scan list and scan events.
func summarizeScan(record *scanRecord, now time.Time) scanRecord {
	summary := *record
	summary.SkipCounts, summary.ErrorCount = scanReportCounts(record)
	summary.Trimmed = false
	summary.Skips, summary.Errors, summary.Report, summary.Generations = nil, nil, nil, nil
	summary.Roots = append([]scanRootResult(nil), record.Roots...)
	if summary.StartedAt != nil {
		started := *summary.StartedAt
		summary.StartedAt = &started
		end := now
		if summary.CompletedAt != nil {
			end = *summary.CompletedAt
		}
		summary.ElapsedMS = end.Sub(started).Milliseconds()
	}
	if summary.CompletedAt != nil {
		completed := *summary.CompletedAt
		summary.CompletedAt = &completed
	}
	return summary
}

func cloneScanRecord(record *scanRecord, now time.Time) scanRecord {
	copy := summarizeScan(record, now)
	copy.Trimmed = record.Trimmed
	copy.Skips = append([]scanSkip(nil), record.Skips...)
	copy.Errors = append([]scanAPIError(nil), record.Errors...)
	copy.Report = record.Report
	if record.Generations != nil {
		copy.Generations = make(map[string]uint64, len(record.Generations))
		for rootID, generation := range record.Generations {
			copy.Generations[rootID] = generation
		}
	}
	return copy
}

func (s *Server) listRepositories(w http.ResponseWriter, r *http.Request) {
	stored, err := s.Store.ListRepositories(r.Context(), false)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, err)
		return
	}
	latestOperations, err := s.Store.LatestTerminalOperations(r.Context())
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, err)
		return
	}
	worktrees := repositoryWorktreeRelationships(stored)
	submodules := repositorySubmoduleRelationships(stored)
	search := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("search")))
	filtered := make([]repository.RepositorySummary, 0, len(stored))
	for _, summary := range stored {
		if search != "" && !strings.Contains(strings.ToLower(summary.Repository.DisplayName+" "+summary.Repository.Alias+" "+summary.Repository.WorktreePath), search) {
			continue
		}
		filtered = append(filtered, summary)
	}
	items := parallelRepositorySummaries(r.Context(), filtered, 8, func(ctx context.Context, summary repository.RepositorySummary) map[string]any {
		latest, ok := latestOperations[summary.Repository.ID]
		if !ok {
			return s.repositorySummary(ctx, summary, nil, worktrees[summary.Repository.ID], submodules[summary.Repository.ID])
		}
		return s.repositorySummary(ctx, summary, &latest, worktrees[summary.Repository.ID], submodules[summary.Repository.ID])
	})
	writeJSON(w, http.StatusOK, map[string]any{"repositories": items})
}

func (s *Server) getRepository(w http.ResponseWriter, r *http.Request) {
	summary, err := s.Store.GetRepository(r.Context(), r.PathValue("repoId"))
	if errors.Is(err, sql.ErrNoRows) || (err == nil && summary.Repository.Stale) {
		writeProblem(w, http.StatusNotFound, errors.New("repository not found"))
		return
	}
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, err)
		return
	}
	s.watchRepository(summary.Repository)
	latestOperations, err := s.Store.LatestTerminalOperations(r.Context())
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, err)
		return
	}
	latest, hasLatest := latestOperations[summary.Repository.ID]
	var latestPointer *store.OperationSummary
	if hasLatest {
		latestPointer = &latest
	}
	repositories, err := s.Store.ListRepositories(r.Context(), false)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, err)
		return
	}
	response := s.repositorySummary(
		r.Context(),
		summary,
		latestPointer,
		repositoryWorktreeRelationships(repositories)[summary.Repository.ID],
		repositorySubmoduleRelationships(repositories)[summary.Repository.ID],
	)
	response["filesystemPath"] = summary.Repository.WorktreePath
	response["gitDirectory"] = summary.Repository.GitDir
	response["commonGitDirectory"] = summary.Repository.CommonGitDir
	if summary.Repository.GitDir != summary.Repository.CommonGitDir {
		response["worktreeLabel"] = "Linked worktree"
	}
	writeJSON(w, http.StatusOK, response)
}

func (s *Server) patchRepository(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Alias  *string `json:"alias"`
		Group  *string `json:"group"`
		Pinned *bool   `json:"pinned"`
	}
	if err := decodeJSON(r, &request); err != nil {
		writeProblem(w, http.StatusBadRequest, err)
		return
	}
	if err := s.Store.UpdateRepositoryMetadata(r.Context(), r.PathValue("repoId"), store.RepositoryMetadataPatch{Alias: request.Alias, Group: request.Group, Pinned: request.Pinned}); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeProblem(w, http.StatusNotFound, errors.New("repository not found"))
		} else {
			writeProblem(w, http.StatusBadRequest, err)
		}
		return
	}
	s.getRepository(w, r)
}

func (s *Server) registerRepository(w http.ResponseWriter, r *http.Request) {
	var request struct {
		RootID       string `json:"rootId"`
		RelativePath string `json:"relativePath"`
	}
	if err := decodeJSON(r, &request); err != nil {
		writeProblem(w, http.StatusBadRequest, err)
		return
	}
	roots, exactPaths, err := s.validateScanRequest("exact-paths", nil, []scanExactPathRequest{{
		RootID: request.RootID, RelativePath: request.RelativePath,
	}})
	if err != nil {
		writeProblem(w, http.StatusBadRequest, err)
		return
	}
	id := s.startScan(context.Background(), "exact-paths", roots, s.Config.Exclusions, exactPaths)
	s.scansMu.RLock()
	record := cloneScanRecord(s.scans[id], time.Now().UTC())
	s.scansMu.RUnlock()
	writeJSON(w, http.StatusAccepted, record)
}

func (s *Server) repositoryStatus(w http.ResponseWriter, r *http.Request) {
	repo, ok := s.loadRepo(w, r)
	if !ok {
		return
	}
	status, err := s.cachedRepositoryStatus(r.Context(), repo)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (s *Server) repositoryTree(w http.ResponseWriter, r *http.Request) {
	repo, ok := s.loadRepo(w, r)
	if !ok {
		return
	}
	entries, err := s.Git.Tree(r.Context(), repo)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": entries})
}

func (s *Server) fileContent(w http.ResponseWriter, r *http.Request) {
	repo, ok := s.loadRepo(w, r)
	if !ok {
		return
	}
	content, err := s.Git.FileWithOptions(r.Context(), repo, r.URL.Query().Get("path"), gitservice.FileOptions{
		Source: r.URL.Query().Get("source"), Revision: r.URL.Query().Get("revision"),
	})
	if err != nil {
		writeReadError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, content)
}

func (s *Server) diff(w http.ResponseWriter, r *http.Request) {
	repo, ok := s.loadRepo(w, r)
	if !ok {
		return
	}
	baseline := r.URL.Query().Get("scope")
	if baseline == "" {
		baseline = r.URL.Query().Get("baseline")
	}
	expanded := false
	if raw := r.URL.Query().Get("expanded"); raw != "" {
		var err error
		expanded, err = strconv.ParseBool(raw)
		if err != nil {
			writeProblem(w, http.StatusBadRequest, errors.New("expanded must be true or false"))
			return
		}
	}
	diff, err := s.Git.DiffWithOptions(r.Context(), repo, r.URL.Query().Get("path"), baseline, gitservice.DiffOptions{Expanded: expanded})
	if err != nil {
		writeReadError(w, err)
		return
	}
	if !expanded {
		diff = s.boundedDiff(diff)
	}
	writeJSON(w, http.StatusOK, diff)
}

func (s *Server) commits(w http.ResponseWriter, r *http.Request) {
	repo, ok := s.loadRepo(w, r)
	if !ok {
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit == 0 {
		limit, _ = strconv.Atoi(r.URL.Query().Get("pageSize"))
	}
	page, err := s.Git.History(r.Context(), repo, gitservice.HistoryOptions{Cursor: r.URL.Query().Get("cursor"), PageSize: limit, Branch: r.URL.Query().Get("branch")})
	if err != nil {
		if errors.Is(err, gitservice.ErrInvalidArgument) {
			writeProblem(w, http.StatusBadRequest, err)
			return
		}
		writeProblem(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"commits": page.Items, "nextCursor": page.NextCursor})
}

func (s *Server) branches(w http.ResponseWriter, r *http.Request) {
	repo, ok := s.loadRepo(w, r)
	if !ok {
		return
	}
	branches, err := s.Git.Branches(r.Context(), repo)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, err)
		return
	}
	remotes, err := s.Git.Remotes(r.Context(), repo)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": branches, "remotes": remotes})
}

func (s *Server) listOperations(w http.ResponseWriter, r *http.Request) {
	if s.Config.OperationLogRetention > 0 {
		if _, err := s.Store.DeleteOperationsBefore(r.Context(), time.Now().Add(-s.Config.OperationLogRetention)); err != nil {
			writeProblem(w, http.StatusInternalServerError, err)
			return
		}
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	records, err := s.Store.ListOperations(r.Context(), limit)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"operations": records})
}

func (s *Server) getOperation(w http.ResponseWriter, r *http.Request) {
	record, ok := s.Operations.Get(r.PathValue("operationId"))
	if !ok {
		persisted, err := s.Store.GetOperation(r.Context(), r.PathValue("operationId"))
		if errors.Is(err, sql.ErrNoRows) {
			writeProblem(w, http.StatusNotFound, errors.New("operation not found"))
			return
		}
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, err)
			return
		}
		record = persisted
	}
	writeJSON(w, http.StatusOK, record)
}

func (s *Server) cancelOperation(w http.ResponseWriter, r *http.Request) {
	record, err := s.Operations.Cancel(r.PathValue("operationId"))
	if err != nil {
		writeProblem(w, http.StatusConflict, err)
		return
	}
	writeJSON(w, http.StatusAccepted, record)
}

type repositoryWorktreeRelationship struct {
	IsLinked         bool   `json:"isLinked"`
	MainRepositoryID string `json:"mainRepositoryId,omitempty"`
}

type repositorySubmoduleRelationship struct {
	IsSubmodule        bool   `json:"isSubmodule"`
	ParentRepositoryID string `json:"parentRepositoryId,omitempty"`
}

func repositoryWorktreeRelationships(repositories []repository.RepositorySummary) map[string]repositoryWorktreeRelationship {
	mainByCommonGitDir := make(map[string]string, len(repositories))
	for _, summary := range repositories {
		repo := summary.Repository
		if repo.GitDir == repo.CommonGitDir {
			mainByCommonGitDir[repo.CommonGitDir] = repo.ID
		}
	}

	relationships := make(map[string]repositoryWorktreeRelationship, len(repositories))
	for _, summary := range repositories {
		repo := summary.Repository
		relationship := repositoryWorktreeRelationship{IsLinked: repo.GitDir != repo.CommonGitDir}
		if relationship.IsLinked {
			relationship.MainRepositoryID = mainByCommonGitDir[repo.CommonGitDir]
		}
		relationships[repo.ID] = relationship
	}
	return relationships
}

func repositorySubmoduleRelationships(repositories []repository.RepositorySummary) map[string]repositorySubmoduleRelationship {
	relationships := make(map[string]repositorySubmoduleRelationship, len(repositories))
	for _, summary := range repositories {
		relationships[summary.Repository.ID] = repositorySubmoduleRelationship{}
	}

	for _, childSummary := range repositories {
		child := childSummary.Repository
		// A linked worktree of a submodule still belongs beneath its main
		// worktree. Treating its Git directory as another submodule checkout
		// would skip that more useful and authoritative relationship.
		if child.GitDir != child.CommonGitDir {
			continue
		}

		bestParentID := ""
		bestModulesPathLength := -1
		for _, parentSummary := range repositories {
			parent := parentSummary.Repository
			if parent.ID == child.ID {
				continue
			}
			modulesPath := filepath.Join(parent.GitDir, "modules")
			if !pathIsWithin(child.GitDir, modulesPath) || len(modulesPath) <= bestModulesPathLength {
				continue
			}
			bestParentID = parent.ID
			bestModulesPathLength = len(modulesPath)
		}
		if bestParentID != "" {
			relationships[child.ID] = repositorySubmoduleRelationship{
				IsSubmodule:        true,
				ParentRepositoryID: bestParentID,
			}
		}
	}
	return relationships
}

func pathIsWithin(path, parent string) bool {
	relative, err := filepath.Rel(parent, path)
	if err != nil || relative == "." || relative == ".." {
		return false
	}
	return !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}

func (s *Server) repositorySummary(
	ctx context.Context,
	stored repository.RepositorySummary,
	latestOperation *store.OperationSummary,
	worktree repositoryWorktreeRelationship,
	submodule repositorySubmoduleRelationship,
) map[string]any {
	repo := stored.Repository
	name := repo.DisplayName
	if repo.Alias != "" {
		name = repo.Alias
	}
	root, _ := s.root(repo.RootID)
	relative, _ := filepath.Rel(root.Path, repo.WorktreePath)
	response := map[string]any{
		"id": repo.ID, "name": name, "alias": repo.Alias, "path": filepath.ToSlash(relative),
		"filesystemPath": repo.WorktreePath,
		"rootName":       root.Name, "group": stored.Group, "pinned": stored.Pinned,
		"branch": nil, "ahead": 0, "behind": 0, "health": "clean",
		"counts":         map[string]int{"staged": 0, "unstaged": 0, "untracked": 0, "conflicted": 0},
		"operationState": nil, "lastOperation": latestOperation, "lastActivity": repo.LastSeenAt, "stale": repo.Stale,
		"worktree":  worktree,
		"submodule": submodule,
	}
	if repo.Stale {
		response["health"] = "stale"
		return response
	}
	status, err := s.cachedRepositoryStatus(ctx, repo)
	if err != nil {
		response["health"] = "attention"
		return response
	}
	if status.Branch.Name != "" {
		response["branch"] = status.Branch.Name
	}
	response["upstream"] = status.Branch.Upstream
	response["ahead"], response["behind"] = status.Branch.Ahead, status.Branch.Behind
	response["counts"] = map[string]int{
		"staged": status.Counts.Staged, "unstaged": status.Counts.Unstaged,
		"untracked": status.Counts.Untracked, "conflicted": status.Counts.Conflicted,
	}
	if status.Operation.InProgress {
		response["operationState"] = strings.ReplaceAll(string(status.Operation.Type), "_", "-")
		response["health"] = "attention"
	} else if status.Counts.Conflicted > 0 {
		response["health"] = "attention"
	} else if status.Counts.Staged+status.Counts.Unstaged+status.Counts.Untracked > 0 {
		response["health"] = "dirty"
	}
	return response
}

func parallelRepositorySummaries(
	ctx context.Context,
	repositories []repository.RepositorySummary,
	workerLimit int,
	summarize func(context.Context, repository.RepositorySummary) map[string]any,
) []map[string]any {
	items := make([]map[string]any, len(repositories))
	if len(repositories) == 0 {
		return items
	}
	if workerLimit < 1 {
		workerLimit = 1
	}
	if workerLimit > len(repositories) {
		workerLimit = len(repositories)
	}
	jobs := make(chan int)
	var workers sync.WaitGroup
	workers.Add(workerLimit)
	for range workerLimit {
		go func() {
			defer workers.Done()
			for index := range jobs {
				items[index] = summarize(ctx, repositories[index])
			}
		}()
	}
	for index := range repositories {
		jobs <- index
	}
	close(jobs)
	workers.Wait()
	return items
}

func (s *Server) loadRepo(w http.ResponseWriter, r *http.Request) (repository.Repository, bool) {
	summary, err := s.Store.GetRepository(r.Context(), r.PathValue("repoId"))
	if errors.Is(err, sql.ErrNoRows) || (err == nil && summary.Repository.Stale) {
		writeProblem(w, http.StatusNotFound, errors.New("repository not found"))
		return repository.Repository{}, false
	}
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, err)
		return repository.Repository{}, false
	}
	s.watchRepository(summary.Repository)
	return summary.Repository, true
}

func (s *Server) watchRepository(repo repository.Repository) {
	if s.Poller == nil || repo.Stale {
		return
	}
	key := repo.WorktreePath + "\x00" + repo.GitDir + "\x00" + repo.CommonGitDir
	s.watchMu.Lock()
	if s.watched[repo.ID] == key {
		s.watchMu.Unlock()
		return
	}
	s.watched[repo.ID] = key
	s.watchHealth[repo.ID] = true
	s.watchMu.Unlock()
	if err := s.Poller.WatchShared(s.watchCtx, repo.ID, repo.WorktreePath, repo.GitDir, repo.CommonGitDir, func(invalidation watcher.Invalidation) {
		s.watchMu.Lock()
		s.watchHealth[repo.ID] = invalidation.Reason != "poll_error" && invalidation.Reason != "watch_error"
		s.watchMu.Unlock()
		s.publishRepositoryInvalidation(repo, invalidation)
	}); err != nil {
		s.watchMu.Lock()
		delete(s.watched, repo.ID)
		s.watchHealth[repo.ID] = false
		s.watchMu.Unlock()
		s.Events.Publish("repository", repo.ID, map[string]any{"reason": "poll_error", "error": err.Error()})
	}
}

// pruneStaleWatchers stops polling and releases the per-repository bookkeeping
// (watch state, health, and cached status) for repositories that are no longer
// active, so these maps and the poller do not grow without bound as
// repositories are removed or go stale across rescans.
func (s *Server) pruneStaleWatchers(ctx context.Context) {
	if s.Poller == nil {
		return
	}
	summaries, err := s.Store.ListRepositories(ctx, true)
	if err != nil {
		return
	}
	active := make(map[string]struct{}, len(summaries))
	for _, summary := range summaries {
		if !summary.Repository.Stale {
			active[summary.Repository.ID] = struct{}{}
		}
	}
	s.watchMu.Lock()
	stale := make([]string, 0)
	for id := range s.watched {
		if _, ok := active[id]; !ok {
			stale = append(stale, id)
		}
	}
	for _, id := range stale {
		delete(s.watched, id)
		delete(s.watchHealth, id)
	}
	s.watchMu.Unlock()
	for _, id := range stale {
		s.Poller.Stop(id)
		s.invalidateRepositoryStatus(id)
	}
}

func (s *Server) publishRepositoryInvalidation(source repository.Repository, invalidation watcher.Invalidation) {
	s.invalidateRepositoryStatus(source.ID)
	if s.coalesceRepositoryInvalidation(source.CommonGitDir, time.Now()) {
		return
	}
	payload := map[string]any{"reason": invalidation.Reason, "at": invalidation.At}
	repositories, err := s.Store.ListRepositories(context.Background(), false)
	if err != nil {
		payload["error"] = err.Error()
		s.Events.Publish("repository", source.ID, payload)
		return
	}
	published := false
	for _, summary := range repositories {
		if summary.Repository.CommonGitDir != source.CommonGitDir {
			continue
		}
		s.invalidateRepositoryStatus(summary.Repository.ID)
		s.Events.Publish("repository", summary.Repository.ID, payload)
		published = true
	}
	if !published {
		s.Events.Publish("repository", source.ID, payload)
	}
}

func (s *Server) cachedRepositoryStatus(ctx context.Context, repo repository.Repository) (gitservice.Status, error) {
	for {
		now := time.Now()
		s.statusMu.Lock()
		if cached, ok := s.statusCache[repo.ID]; ok && now.Sub(cached.refreshed) < repositoryStatusCacheTTL {
			s.statusMu.Unlock()
			return cached.status, nil
		}
		if call := s.statusInFlight[repo.ID]; call != nil {
			done := call.done
			s.statusMu.Unlock()
			select {
			case <-ctx.Done():
				return gitservice.Status{}, ctx.Err()
			case <-done:
			}
			s.statusMu.Lock()
			status, err, invalidated := call.status, call.err, call.invalidated
			s.statusMu.Unlock()
			if invalidated {
				continue
			}
			return status, err
		}

		call := &repositoryStatusCall{done: make(chan struct{})}
		if s.statusInFlight == nil {
			s.statusInFlight = make(map[string]*repositoryStatusCall)
		}
		s.statusInFlight[repo.ID] = call
		reader := s.statusReader
		if reader == nil {
			reader = s.Git.Status
		}
		s.statusMu.Unlock()

		// Detach the shared read from the initiating caller's context so a single
		// client disconnecting cannot poison every coalesced waiter. The Git
		// operation timeout still bounds the read.
		readCtx := context.WithoutCancel(ctx)
		var cancel context.CancelFunc
		if s.Config.GitOperationTimeout > 0 {
			readCtx, cancel = context.WithTimeout(readCtx, s.Config.GitOperationTimeout)
		}
		status, err := reader(readCtx, repo)
		if cancel != nil {
			cancel()
		}
		s.statusMu.Lock()
		call.status = status
		call.err = err
		invalidated := call.invalidated
		if err == nil && !invalidated {
			if s.statusCache == nil {
				s.statusCache = make(map[string]repositoryStatusCacheEntry)
			}
			s.statusCache[repo.ID] = repositoryStatusCacheEntry{status: status, refreshed: time.Now()}
		}
		delete(s.statusInFlight, repo.ID)
		close(call.done)
		s.statusMu.Unlock()
		if invalidated {
			continue
		}
		return status, err
	}
}

func (s *Server) invalidateRepositoryStatus(repositoryID string) {
	if repositoryID == "" {
		return
	}
	s.statusMu.Lock()
	delete(s.statusCache, repositoryID)
	if call := s.statusInFlight[repositoryID]; call != nil {
		call.invalidated = true
	}
	s.statusMu.Unlock()
}

func (s *Server) coalesceRepositoryInvalidation(commonGitDir string, now time.Time) bool {
	window := s.Config.ActiveRepositoryRefreshDebounce
	if window < 100*time.Millisecond {
		window = 100 * time.Millisecond
	}
	if window > time.Second {
		window = time.Second
	}
	key := filepath.Clean(commonGitDir)
	s.invalidationMu.Lock()
	defer s.invalidationMu.Unlock()
	if s.lastInvalidation == nil {
		s.lastInvalidation = make(map[string]time.Time)
	}
	if last := s.lastInvalidation[key]; !last.IsZero() && now.Sub(last) < window {
		return true
	}
	s.lastInvalidation[key] = now
	return false
}

func (s *Server) boundedDiff(diff gitservice.Diff) gitservice.Diff {
	limit := s.Config.MaximumDiffLines
	if limit <= 0 {
		return diff
	}
	remaining := limit
	bounded := make([]gitservice.Hunk, 0, len(diff.Hunks))
	for _, hunk := range diff.Hunks {
		if remaining == 0 {
			diff.Truncated = true
			break
		}
		copy := hunk
		if len(copy.Lines) > remaining {
			copy.Lines = append([]gitservice.DiffLine(nil), copy.Lines[:remaining]...)
			diff.Truncated = true
			remaining = 0
		} else {
			copy.Lines = append([]gitservice.DiffLine(nil), copy.Lines...)
			remaining -= len(copy.Lines)
		}
		bounded = append(bounded, copy)
	}
	diff.Hunks = bounded
	return diff
}

func (s *Server) root(id string) (config.Root, bool) {
	for _, root := range s.Config.RepositoryRoots {
		if root.ID == id {
			return root, true
		}
	}
	return config.Root{}, false
}

func spaHandler(files fs.FS) http.Handler {
	fileServer := http.FileServer(http.FS(files))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(filepath.Clean(r.URL.Path), "/")
		if path == "." || path == "" {
			path = "index.html"
		}
		if _, err := fs.Stat(files, path); err != nil {
			r.URL.Path = "/index.html"
		}
		fileServer.ServeHTTP(w, r)
	})
}

const maximumRequestBytes = 1 << 20

// decodeJSON strictly decodes a required JSON request body.
func decodeJSON(r *http.Request, destination any) error {
	raw, err := readLimitedBody(r)
	if err != nil {
		return err
	}
	return decodeJSONBody(r.Header.Get("Content-Type"), raw, destination)
}

// decodeOptionalJSON behaves like decodeJSON but treats an empty body as an
// absent value (leaving destination at its zero value), independent of whether
// the client used Content-Length or chunked transfer encoding.
func decodeOptionalJSON(r *http.Request, destination any) error {
	raw, err := readLimitedBody(r)
	if err != nil {
		return err
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	return decodeJSONBody(r.Header.Get("Content-Type"), raw, destination)
}

func readLimitedBody(r *http.Request) ([]byte, error) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, maximumRequestBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read JSON request: %w", err)
	}
	if len(raw) > maximumRequestBytes {
		return nil, errors.New("json request exceeds 1 MiB")
	}
	return raw, nil
}

func decodeJSONBody(contentType string, raw []byte, destination any) error {
	if mediaType, _, err := mime.ParseMediaType(contentType); err != nil || mediaType != "application/json" {
		return errors.New("request Content-Type must be application/json")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(destination); err != nil {
		return fmt.Errorf("invalid JSON request: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		if err == nil {
			return errors.New("json request must contain exactly one value")
		}
		return fmt.Errorf("invalid trailing JSON request data: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

// writeReadError maps a failure from a path- or ref-scoped read endpoint
// (file content, diff, commit detail/diff) to the right status by distinguishing
// caller input from internal failure: a missing path is 404; an escaping or
// otherwise invalid selector (bad path, revision, sha, baseline, or file source,
// surfaced by gitservice as ErrInvalidArgument or by security as ErrPathEscape)
// is 400; and any remaining failure — a genuine Git or filesystem error — is a
// 500 so an internal fault is no longer reported as a bad request.
func writeReadError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, security.ErrPathNotFound) || errors.Is(err, fs.ErrNotExist):
		writeProblem(w, http.StatusNotFound, err)
	case errors.Is(err, gitservice.ErrInvalidArgument) || errors.Is(err, security.ErrPathEscape):
		writeProblem(w, http.StatusBadRequest, err)
	default:
		writeProblem(w, http.StatusInternalServerError, err)
	}
}

func writeProblem(w http.ResponseWriter, status int, err error) {
	detail := err.Error()
	// Server-side failures may embed internal paths, database driver text, or Git
	// stderr. Log the specifics and return a generic detail; client (4xx) errors
	// remain descriptive so callers can correct their request.
	if status >= http.StatusInternalServerError {
		slog.Error("request failed", "status", status, "error", err)
		detail = http.StatusText(status)
	}
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"type": "about:blank", "status": status,
		"title": http.StatusText(status), "detail": detail,
	})
}

// writeMutationError maps an operation-enqueue failure to an HTTP status.
// operations.ErrQueueFull is transient per-repository backpressure rather than a
// bad request or an internal fault, so it becomes 503 with a Retry-After hint
// and a descriptive (non-sensitive) detail telling the client to back off and
// retry; every other failure stays a 400 as before.
func writeMutationError(w http.ResponseWriter, err error) {
	if errors.Is(err, operations.ErrQueueFull) {
		w.Header().Set("Retry-After", "1")
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"type": "about:blank", "status": http.StatusServiceUnavailable,
			"title":  http.StatusText(http.StatusServiceUnavailable),
			"detail": "the repository's operation queue is full; retry shortly",
		})
		return
	}
	writeProblem(w, http.StatusBadRequest, err)
}

func directoryAvailable(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("path is not a directory")
	}
	return nil
}

func errorString(err error) string {
	if err == nil {
		return "ok"
	}
	return err.Error()
}
