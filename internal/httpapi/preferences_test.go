package httpapi

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/carlos-sarmiento/git-view/internal/operations"
	"github.com/carlos-sarmiento/git-view/internal/store"
)

func TestUIPreferenceValidationGuardAndRestartPersistence(t *testing.T) {
	fixture := newAPIFixture(t)
	handler := fixture.server.Handler()

	absent := serve(t, handler, requestFor(t, http.MethodGet, "/api/v1/preferences/ui", nil, apiHost, apiOrigin, false))
	if absent.Code != http.StatusNotFound || !strings.HasPrefix(absent.Header().Get("Content-Type"), "application/problem+json") {
		t.Fatalf("absent preference status=%d content-type=%q body=%s", absent.Code, absent.Header().Get("Content-Type"), absent.Body.String())
	}

	unguarded := serve(t, handler, requestFor(t, http.MethodPut, "/api/v1/preferences/ui", `{"value":{}}`, apiHost, apiOrigin, false))
	if unguarded.Code != http.StatusForbidden {
		t.Fatalf("unguarded preference update status=%d body=%s", unguarded.Code, unguarded.Body.String())
	}

	for _, body := range []string{
		`{"value":null}`,
		`{"value":[]}`,
		`{"value":"dark"}`,
		`{"value":42}`,
		`{"value":true}`,
		`{"value":{},"unknown":true}`,
	} {
		response := serve(t, handler, requestFor(t, http.MethodPut, "/api/v1/preferences/ui", body, apiHost, apiOrigin, true))
		if response.Code != http.StatusBadRequest || !strings.HasPrefix(response.Header().Get("Content-Type"), "application/problem+json") {
			t.Errorf("invalid preference %s status=%d content-type=%q body=%s", body, response.Code, response.Header().Get("Content-Type"), response.Body.String())
		}
	}
	oversized := `{"value":{"padding":"` + strings.Repeat("x", 1<<20) + `"}}`
	response := serve(t, handler, requestFor(t, http.MethodPut, "/api/v1/preferences/ui", oversized, apiHost, apiOrigin, true))
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "exceeds 1 MiB") {
		t.Fatalf("oversized preference status=%d body=%s", response.Code, response.Body.String())
	}

	put := serve(t, handler, requestFor(t, http.MethodPut, "/api/v1/preferences/ui", `{"value":{"z":1,"nested":{"b":true,"a":false},"a":"signal"}}`, apiHost, apiOrigin, true))
	if put.Code != http.StatusOK {
		t.Fatalf("put preference status=%d body=%s", put.Code, put.Body.String())
	}
	var saved store.Preference
	decodeResponse(t, put, &saved)
	const canonical = `{"a":"signal","nested":{"a":false,"b":true},"z":1}`
	if saved.Key != "ui" || string(saved.Value) != canonical || saved.UpdatedAt.IsZero() {
		t.Fatalf("saved preference = %+v", saved)
	}

	get := serve(t, handler, requestFor(t, http.MethodGet, "/api/v1/preferences/ui", nil, apiHost, apiOrigin, false))
	if get.Code != http.StatusOK {
		t.Fatalf("get preference status=%d body=%s", get.Code, get.Body.String())
	}
	var loaded store.Preference
	decodeResponse(t, get, &loaded)
	if loaded.Key != saved.Key || string(loaded.Value) != string(saved.Value) || !loaded.UpdatedAt.Equal(saved.UpdatedAt) {
		t.Fatalf("loaded preference = %+v, want %+v", loaded, saved)
	}

	fixture.server.Close()
	if err := fixture.database.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := store.Open(context.Background(), fixture.config.DatabasePath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	manager := operations.NewManager()
	t.Cleanup(manager.Close)
	restarted := New(fixture.config, reopened, fixture.scanner, fixture.gitService(manager), manager, "restart")
	t.Cleanup(restarted.Close)
	afterRestart := serve(t, restarted.Handler(), requestFor(t, http.MethodGet, "/api/v1/preferences/ui", nil, apiHost, apiOrigin, false))
	if afterRestart.Code != http.StatusOK {
		t.Fatalf("restart preference status=%d body=%s", afterRestart.Code, afterRestart.Body.String())
	}
	var persisted store.Preference
	decodeResponse(t, afterRestart, &persisted)
	if persisted.Key != saved.Key || string(persisted.Value) != string(saved.Value) || !persisted.UpdatedAt.Equal(saved.UpdatedAt) {
		t.Fatalf("restart preference = %+v, want %+v", persisted, saved)
	}
}
