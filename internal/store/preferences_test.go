package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestPreferenceUpsertCanonicalizesAndPersistsAcrossRestart(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "gitviewer.db")
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetPreference(ctx, "ui"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("absent preference error = %v", err)
	}
	created, err := s.UpsertPreference(ctx, "ui", json.RawMessage(` { "z": 1, "nested": { "b": true, "a": false }, "a": "signal" } `))
	if err != nil {
		t.Fatal(err)
	}
	const canonical = `{"a":"signal","nested":{"a":false,"b":true},"z":1}`
	if created.Key != "ui" || string(created.Value) != canonical || created.UpdatedAt.IsZero() {
		t.Fatalf("created preference = %+v", created)
	}
	updated, err := s.UpsertPreference(ctx, "ui", json.RawMessage(`{"theme":"dark"}`))
	if err != nil {
		t.Fatal(err)
	}
	if string(updated.Value) != `{"theme":"dark"}` || updated.UpdatedAt.Before(created.UpdatedAt) {
		t.Fatalf("updated preference = %+v", updated)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	s, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.GetPreference(ctx, "ui")
	if err != nil {
		t.Fatal(err)
	}
	if got.Key != updated.Key || string(got.Value) != string(updated.Value) || !got.UpdatedAt.Equal(updated.UpdatedAt) {
		t.Fatalf("persisted preference = %+v, want %+v", got, updated)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetPreference(ctx, "ui"); err == nil || !strings.Contains(err.Error(), "get preference") {
		t.Fatalf("closed database get error = %v", err)
	}
	if _, err := s.UpsertPreference(ctx, "ui", json.RawMessage(`{}`)); err == nil || !strings.Contains(err.Error(), "upsert preference") {
		t.Fatalf("closed database upsert error = %v", err)
	}
}

func TestPreferenceRejectsNonObjectAndInvalidJSON(t *testing.T) {
	s, err := Open(context.Background(), filepath.Join(t.TempDir(), "gitviewer.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, raw := range []string{"", "null", "[]", `"dark"`, "42", "true", "{", `{} {}`} {
		if _, err := s.UpsertPreference(context.Background(), "ui", json.RawMessage(raw)); !errors.Is(err, ErrPreferenceValueNotObject) {
			t.Errorf("UpsertPreference(%q) error = %v", raw, err)
		}
	}
}
