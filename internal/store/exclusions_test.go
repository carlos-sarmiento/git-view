package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestExclusionsPersistAcrossRestart(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "gitviewer.db")
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	want := Exclusion{ID: "ex_1", RootID: "root", RelativePath: "vendor/cache", Reason: "too large", CreatedAt: time.Now().UTC()}
	if _, err := s.CreateExclusion(ctx, want); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	got, err := s.ListExclusions(ctx)
	if err != nil || len(got) != 1 || got[0].RootID != want.RootID || got[0].RelativePath != want.RelativePath || got[0].Reason != want.Reason {
		t.Fatalf("exclusions = %+v err=%v", got, err)
	}
	if err := s.DeleteExclusion(ctx, want.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteExclusion(ctx, want.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("second delete error = %v", err)
	}
}
