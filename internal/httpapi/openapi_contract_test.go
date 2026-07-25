package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/carlos-sarmiento/git-view/internal/operations"
	"github.com/carlos-sarmiento/git-view/internal/repository"
)

func TestRepresentativeResponsesConformToOpenAPI(t *testing.T) {
	fixture := newAPIFixture(t)
	repo, err := (repository.IdentityInspector{Runner: fixture.runner}).Inspect(context.Background(), fixture.repoPath, "root")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.database.ReconcileRepositories(context.Background(), nil, []repository.Repository{repo}); err != nil {
		t.Fatal(err)
	}
	fixture.repo = repo

	remote := filepath.Join(fixture.base, "empty.git")
	runAPIGit(t, fixture.gitPath, fixture.base, "init", "--bare", remote)
	fixture.git("remote", "add", "empty", remote)
	writeAPIFile(t, fixture.repoPath, "tracked.txt", manyLines("changed", 20))
	if err := os.WriteFile(filepath.Join(fixture.repoPath, "new.txt"), []byte("new\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	document := loadOpenAPI(t)
	handler := fixture.server.Handler()
	repoBase := "/api/v1/repositories/" + repo.ID
	sha := strings.TrimSpace(fixture.git("rev-parse", "HEAD"))

	cases := []struct {
		name     string
		method   string
		path     string
		template string
		body     any
		mutation bool
		want     int
	}{
		{name: "health", method: http.MethodGet, path: "/api/v1/health", template: "/api/v1/health"},
		{name: "public config", method: http.MethodGet, path: "/api/v1/config/public", template: "/api/v1/config/public"},
		{name: "diagnostics", method: http.MethodGet, path: "/api/v1/diagnostics", template: "/api/v1/diagnostics"},
		{name: "preferences absent", method: http.MethodGet, path: "/api/v1/preferences/ui", template: "/api/v1/preferences/ui", want: http.StatusNotFound},
		{name: "repositories", method: http.MethodGet, path: "/api/v1/repositories", template: "/api/v1/repositories"},
		{name: "repository", method: http.MethodGet, path: repoBase, template: "/api/v1/repositories/{repoId}"},
		{name: "status", method: http.MethodGet, path: repoBase + "/status", template: "/api/v1/repositories/{repoId}/status"},
		{name: "tree", method: http.MethodGet, path: repoBase + "/tree", template: "/api/v1/repositories/{repoId}/tree"},
		{name: "file", method: http.MethodGet, path: repoBase + "/files/content?path=tracked.txt", template: "/api/v1/repositories/{repoId}/files/content"},
		{name: "diff", method: http.MethodGet, path: repoBase + "/diff?path=tracked.txt&scope=unstaged", template: "/api/v1/repositories/{repoId}/diff"},
		{name: "history", method: http.MethodGet, path: repoBase + "/commits?pageSize=20", template: "/api/v1/repositories/{repoId}/commits"},
		{name: "commit detail", method: http.MethodGet, path: repoBase + "/commits/" + sha, template: "/api/v1/repositories/{repoId}/commits/{sha}"},
		{name: "commit diff", method: http.MethodGet, path: repoBase + "/commits/" + sha + "/diff?path=tracked.txt", template: "/api/v1/repositories/{repoId}/commits/{sha}/diff"},
		{name: "branches and remotes", method: http.MethodGet, path: repoBase + "/branches", template: "/api/v1/repositories/{repoId}/branches"},
		{name: "interrupted operation", method: http.MethodGet, path: repoBase + "/operation-state", template: "/api/v1/repositories/{repoId}/operation-state"},
		{name: "operations", method: http.MethodGet, path: "/api/v1/operations", template: "/api/v1/operations"},
		{name: "not found problem", method: http.MethodGet, path: "/api/v1/repositories/repo_missing", template: "/api/v1/repositories/{repoId}"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			response := serve(t, handler, requestFor(t, test.method, test.path, test.body, apiHost, apiOrigin, test.mutation))
			if test.want != 0 && response.Code != test.want {
				t.Fatalf("status=%d want=%d body=%s", response.Code, test.want, response.Body.String())
			}
			assertOpenAPIResponse(t, document, test.template, test.method, response)
		})
	}

	putPreference := serve(t, handler, requestFor(t, http.MethodPut, "/api/v1/preferences/ui", map[string]any{
		"value": map[string]any{"theme": "dark", "sidebarWidth": 312},
	}, apiHost, apiOrigin, true))
	if putPreference.Code != http.StatusOK {
		t.Fatalf("preference PUT status=%d body=%s", putPreference.Code, putPreference.Body.String())
	}
	assertOpenAPIResponse(t, document, "/api/v1/preferences/ui", http.MethodPut, putPreference)
	getPreference := serve(t, handler, requestFor(t, http.MethodGet, "/api/v1/preferences/ui", nil, apiHost, apiOrigin, false))
	if getPreference.Code != http.StatusOK {
		t.Fatalf("preference GET status=%d body=%s", getPreference.Code, getPreference.Body.String())
	}
	assertOpenAPIResponse(t, document, "/api/v1/preferences/ui", http.MethodGet, getPreference)

	registerResponse := serve(t, handler, requestFor(t, http.MethodPost, "/api/v1/repositories/register", map[string]string{
		"rootId": "root", "relativePath": "project",
	}, apiHost, apiOrigin, true))
	assertOpenAPIResponse(t, document, "/api/v1/repositories/register", http.MethodPost, registerResponse)
	var registered scanRecord
	decodeResponse(t, registerResponse, &registered)
	waitForScan(t, fixture.server, registered.ID)
	getScanResponse := serve(t, handler, requestFor(t, http.MethodGet, "/api/v1/scans/"+registered.ID, nil, apiHost, apiOrigin, false))
	assertOpenAPIResponse(t, document, "/api/v1/scans/{scanId}", http.MethodGet, getScanResponse)
	listScansResponse := serve(t, handler, requestFor(t, http.MethodGet, "/api/v1/scans", nil, apiHost, apiOrigin, false))
	assertOpenAPIResponse(t, document, "/api/v1/scans", http.MethodGet, listScansResponse)

	stageResponse := serve(t, handler, requestFor(t, http.MethodPost, repoBase+"/stage", map[string]any{
		"scope": "files", "paths": []string{"new.txt"},
	}, apiHost, apiOrigin, true))
	assertOpenAPIResponse(t, document, "/api/v1/repositories/{repoId}/stage", http.MethodPost, stageResponse)
	var queued struct {
		ID string `json:"id"`
	}
	decodeResponse(t, stageResponse, &queued)
	waitAPIOperation(t, fixture.manager, queued.ID, operations.StateSucceeded)
	operationResponse := serve(t, handler, requestFor(t, http.MethodGet, "/api/v1/operations/"+queued.ID, nil, apiHost, apiOrigin, false))
	assertOpenAPIResponse(t, document, "/api/v1/operations/{operationId}", http.MethodGet, operationResponse)
}

func TestSSEEventPayloadConformsToOpenAPI(t *testing.T) {
	document := loadOpenAPI(t)
	schema := document.Components.Schemas["Event"]
	if schema == nil || schema.Value == nil {
		t.Fatal("OpenAPI Event schema is missing")
	}
	raw, err := json.Marshal(Event{
		ID: "event_1", Type: "repository", At: time.Now().UTC(), RepositoryID: "repo_1",
		Payload: map[string]any{"reason": "filesystem_change"},
	})
	if err != nil {
		t.Fatal(err)
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatal(err)
	}
	if err := schema.Value.VisitJSON(payload, openapi3.EnableJSONSchema2020()); err != nil {
		t.Fatalf("SSE event violates OpenAPI schema: %v\npayload: %s", err, raw)
	}
}

func loadOpenAPI(t *testing.T) *openapi3.T {
	t.Helper()
	loader := openapi3.NewLoader()
	document, err := loader.LoadFromFile(filepath.Join("..", "..", "api", "openapi.yaml"))
	if err != nil {
		t.Fatalf("load OpenAPI document: %v", err)
	}
	if err := document.Validate(context.Background()); err != nil {
		t.Fatalf("validate OpenAPI document: %v", err)
	}
	return document
}

func assertOpenAPIResponse(t *testing.T, document *openapi3.T, path, method string, response interface {
	Result() *http.Response
}) {
	t.Helper()
	result := response.Result()
	defer result.Body.Close()
	operation := document.Paths.Find(path).GetOperation(method)
	if operation == nil {
		t.Fatalf("OpenAPI operation is missing for %s %s", method, path)
	}
	responseRef := operation.Responses.Status(result.StatusCode)
	if responseRef == nil {
		responseRef = operation.Responses.Default()
	}
	if responseRef == nil || responseRef.Value == nil {
		t.Fatalf("OpenAPI response is missing for %s %s status %d", method, path, result.StatusCode)
	}
	contentType := strings.TrimSpace(strings.Split(result.Header.Get("Content-Type"), ";")[0])
	mediaType := responseRef.Value.Content[contentType]
	if mediaType == nil || mediaType.Schema == nil || mediaType.Schema.Value == nil {
		t.Fatalf("OpenAPI response %s %s status %d does not declare content type %q", method, path, result.StatusCode, contentType)
	}
	var payload any
	if err := json.NewDecoder(result.Body).Decode(&payload); err != nil {
		t.Fatalf("decode %s %s response: %v", method, path, err)
	}
	if err := mediaType.Schema.Value.VisitJSON(payload, openapi3.EnableJSONSchema2020()); err != nil {
		raw, _ := json.Marshal(payload)
		t.Fatalf("%s %s status %d violates OpenAPI response schema: %v\nresponse: %s", method, path, result.StatusCode, err, raw)
	}
}
