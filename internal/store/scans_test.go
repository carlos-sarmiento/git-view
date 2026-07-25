package store

import (
	"context"
	"encoding/json"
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
