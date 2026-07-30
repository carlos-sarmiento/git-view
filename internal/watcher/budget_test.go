package watcher

import (
	"testing"

	"github.com/fsnotify/fsnotify"
)

// TestWatchBudgetCapsAdditions covers L5: native watch registration stops once
// the budget is exhausted instead of growing without bound.
func TestWatchBudgetCapsAdditions(t *testing.T) {
	native, err := fsnotify.NewBufferedWatcher(16)
	if err != nil {
		t.Fatal(err)
	}
	defer native.Close()

	budget := &watchBudget{native: native, max: 1}
	capped, err := budget.add(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if !capped {
		t.Fatal("budget should report capped once it reaches its maximum")
	}
	capped, err = budget.add(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if !capped {
		t.Fatal("budget should remain capped past its maximum")
	}
	if budget.count != 1 {
		t.Fatalf("watch count = %d, want 1 (second add skipped)", budget.count)
	}
}
