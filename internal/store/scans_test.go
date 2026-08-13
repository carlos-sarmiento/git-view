package store

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

func TestSaveAndListScansPersistsReport(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "gitviewer.db")
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	completed := now.Add(time.Second)
	if err := s.SaveScan(ctx, Scan{
		ID: "scan", State: "completed", StartedAt: now, CompletedAt: &completed,
		Report: json.RawMessage(`{"found":2,"excluded":1}`),
	}); err != nil {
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
	scans, err := s.ListScans(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(scans) != 1 || scans[0].ID != "scan" || scans[0].State != "completed" || scans[0].CompletedAt == nil || !scans[0].CompletedAt.Equal(completed) || string(scans[0].Report) != `{"found":2,"excluded":1}` {
		t.Fatalf("scans = %+v", scans)
	}
}

func TestPruneScansRetainsNewestTerminalAndEveryActiveScan(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "gitviewer.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	base := time.Date(2026, 8, 13, 12, 0, 0, 0, time.UTC)
	for index := range 4 {
		completed := base.Add(time.Duration(index) * time.Minute)
		if err := s.SaveScan(ctx, Scan{
			ID: fmt.Sprintf("terminal-%d", index), State: "succeeded",
			StartedAt: completed.Add(-time.Second), CompletedAt: &completed,
		}); err != nil {
			t.Fatal(err)
		}
	}
	for _, state := range []string{"queued", "running"} {
		if err := s.SaveScan(ctx, Scan{ID: state, State: state, StartedAt: base.Add(-time.Hour)}); err != nil {
			t.Fatal(err)
		}
	}
	deleted, err := s.PruneScans(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	if deleted != 2 {
		t.Fatalf("deleted = %d, want 2", deleted)
	}
	retained, err := s.ListRetainedScans(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	ids := make(map[string]bool, len(retained))
	for _, scan := range retained {
		ids[scan.ID] = true
	}
	for _, id := range []string{"terminal-2", "terminal-3", "queued", "running"} {
		if !ids[id] {
			t.Fatalf("retained IDs = %#v, missing %q", ids, id)
		}
	}
	if len(ids) != 4 {
		t.Fatalf("retained IDs = %#v", ids)
	}
}

func TestPruneScansUsesDeterministicTerminalTieBreakers(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "gitviewer.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	completed := time.Date(2026, 8, 13, 12, 0, 0, 0, time.UTC)
	for _, scan := range []Scan{
		{ID: "a", State: "succeeded", StartedAt: completed.Add(-2 * time.Minute), CompletedAt: &completed},
		{ID: "b", State: "succeeded", StartedAt: completed.Add(-time.Minute), CompletedAt: &completed},
		{ID: "c", State: "succeeded", StartedAt: completed.Add(-time.Minute), CompletedAt: &completed},
	} {
		if err := s.SaveScan(ctx, scan); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.PruneScans(ctx, 1); err != nil {
		t.Fatal(err)
	}
	retained, err := s.ListRetainedScans(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(retained) != 1 || retained[0].ID != "c" {
		t.Fatalf("retained scans = %+v", retained)
	}
}
