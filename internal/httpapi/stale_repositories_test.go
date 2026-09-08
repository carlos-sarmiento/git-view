package httpapi

import (
	"context"
	"net/http"
	"testing"

	"github.com/carlos-sarmiento/git-view/internal/repository"
)

func TestStaleRepositoriesAreHiddenUntilRediscovered(t *testing.T) {
	f := newAPIFixture(t)
	ctx := context.Background()
	repo, err := (repository.IdentityInspector{Runner: f.runner}).Inspect(ctx, f.repoPath, "root")
	if err != nil {
		t.Fatal(err)
	}
	reconcile := func(repos []repository.Repository) {
		t.Helper()
		if _, err := f.database.ReconcileRepositories(ctx, []string{"root"}, repos); err != nil {
			t.Fatal(err)
		}
	}
	handler := f.server.Handler()
	check := func(wantCount, wantStatus int) {
		t.Helper()
		for _, query := range []string{"", "?includeStale=true", "?search=" + repo.DisplayName} {
			response := serve(t, handler, requestFor(t, http.MethodGet, "/api/v1/repositories"+query, nil, apiHost, apiOrigin, false))
			var list struct {
				Repositories []struct {
					ID string `json:"id"`
				} `json:"repositories"`
			}
			decodeResponse(t, response, &list)
			if response.Code != http.StatusOK || len(list.Repositories) != wantCount {
				t.Fatalf("list %s: status=%d body=%s", query, response.Code, response.Body.String())
			}
		}
		for _, suffix := range []string{"", "/status"} {
			assertHTTPStatus(t, handler, requestFor(t, http.MethodGet, "/api/v1/repositories/"+repo.ID+suffix, nil, apiHost, apiOrigin, false), wantStatus)
		}
	}
	reconcile([]repository.Repository{repo})
	check(1, http.StatusOK)
	reconcile(nil)
	check(0, http.StatusNotFound)
	stored, err := f.database.GetRepository(ctx, repo.ID)
	if err != nil || !stored.Repository.Stale {
		t.Fatalf("stale record was not retained: %+v, %v", stored, err)
	}
	reconcile([]repository.Repository{repo})
	check(1, http.StatusOK)
}
