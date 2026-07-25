package httpapi

import (
	"context"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/carlos-sarmiento/git-view/internal/gitservice"
	"github.com/carlos-sarmiento/git-view/internal/repository"
)

func TestBranchesResponseIncludesConfiguredRemotesWithoutTrackingRefs(t *testing.T) {
	fixture := newAPIFixture(t)
	repo, err := (repository.IdentityInspector{Runner: fixture.runner}).Inspect(context.Background(), fixture.repoPath, "root")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.database.ReconcileRepositories(context.Background(), nil, []repository.Repository{repo}); err != nil {
		t.Fatal(err)
	}
	remote := filepath.Join(fixture.base, "empty.git")
	runAPIGit(t, fixture.gitPath, fixture.base, "init", "--bare", remote)
	fixture.git("remote", "add", "empty", remote)

	response := serve(t, fixture.server.Handler(), requestFor(
		t, http.MethodGet, "/api/v1/repositories/"+repo.ID+"/branches", nil, apiHost, apiOrigin, false,
	))
	if response.Code != http.StatusOK {
		t.Fatalf("branches status=%d body=%s", response.Code, response.Body.String())
	}
	var payload struct {
		Items   []gitservice.Branch `json:"items"`
		Remotes []string            `json:"remotes"`
	}
	decodeResponse(t, response, &payload)
	if len(payload.Remotes) != 1 || payload.Remotes[0] != "empty" {
		t.Fatalf("configured remotes = %#v", payload.Remotes)
	}
	if len(payload.Items) != 1 || payload.Items[0].Name != "main" || payload.Items[0].Kind != "local" || !payload.Items[0].Current {
		t.Fatalf("branch refs changed = %#v", payload.Items)
	}
}
