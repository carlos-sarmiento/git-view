package discovery

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/carlos-sarmiento/git-view/internal/config"
	"github.com/carlos-sarmiento/git-view/internal/repository"
)

type stubInspector struct {
	called atomic.Int32
}

type selectiveInspector struct {
	failPath string
}

func (s selectiveInspector) Inspect(_ context.Context, candidate, rootID string) (repository.Repository, error) {
	if candidate == s.failPath {
		return repository.Repository{}, errors.New("fixture inspection failure")
	}
	return repository.Repository{ID: "repo_" + candidate, WorktreePath: candidate, RootID: rootID}, nil
}

func TestScanTracksIncompleteRootsIndependently(t *testing.T) {
	failingRoot := t.TempDir()
	successfulRoot := t.TempDir()
	failingRepo := filepath.Join(failingRoot, "broken")
	successfulRepo := filepath.Join(successfulRoot, "good")
	for _, path := range []string{failingRepo, successfulRepo} {
		if err := os.MkdirAll(filepath.Join(path, ".git"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	report, err := (Scanner{Inspector: selectiveInspector{failPath: failingRepo}}).Scan(context.Background(), []config.Root{
		{ID: "failing", Path: failingRoot},
		{ID: "successful", Path: successfulRoot},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if report.RootComplete("failing") || !report.RootComplete("successful") {
		t.Fatalf("incomplete roots = %v", report.IncompleteRoots)
	}
	if len(report.Repositories) != 1 || report.Repositories[0].RootID != "successful" {
		t.Fatalf("repositories = %+v", report.Repositories)
	}
}

func (s *stubInspector) Inspect(_ context.Context, candidate, rootID string) (repository.Repository, error) {
	s.called.Add(1)
	return repository.Repository{ID: "repo_" + candidate, WorktreePath: candidate, RootID: rootID}, nil
}

// TestRegisterRejectsPathOutsideRoot covers the discovery.Register containment
// check: a path outside the configured root must be refused before inspection.
func TestRegisterRejectsPathOutsideRoot(t *testing.T) {
	inspector := &stubInspector{}
	scanner := Scanner{Inspector: inspector}
	root := config.Root{ID: "root", Name: "Root", Path: t.TempDir()}
	outside := t.TempDir()

	_, err := scanner.Register(context.Background(), root, outside)
	if err == nil || !strings.Contains(err.Error(), "outside configured root") {
		t.Fatalf("Register error = %v, want outside-root rejection", err)
	}
	if inspector.called.Load() != 0 {
		t.Fatalf("inspector was invoked %d times for an out-of-root path", inspector.called.Load())
	}
}

// TestScanReturnsWhenContextCancelled ensures a cancelled scan tears down its
// worker pipeline and reports cancellation rather than hanging.
func TestScanReturnsWhenContextCancelled(t *testing.T) {
	scanner := Scanner{Inspector: &stubInspector{}, Concurrency: 2}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	report, err := scanner.Scan(ctx, []config.Root{{ID: "root", Name: "Root", Path: t.TempDir()}}, nil)
	if err == nil {
		t.Fatal("Scan returned nil error for a cancelled context")
	}
	if !report.Cancelled {
		t.Fatalf("report.Cancelled = false, want true; report=%+v", report)
	}
}
