package discovery

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/carlos-sarmiento/git-view/internal/config"
	"github.com/carlos-sarmiento/git-view/internal/repository"
)

type stubInspector struct {
	called atomic.Int32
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
