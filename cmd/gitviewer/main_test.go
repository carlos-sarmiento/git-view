package main

import (
	"strings"
	"testing"
)

func TestRunRequiresConfig(t *testing.T) {
	err := run(nil)
	if err == nil || !strings.Contains(err.Error(), "--config") {
		t.Fatalf("expected required config error, got %v", err)
	}
}

func TestRunVersionNeedsNoConfig(t *testing.T) {
	if err := run([]string{"--version"}); err != nil {
		t.Fatal(err)
	}
}

func TestRunHelpNeedsNoConfig(t *testing.T) {
	if err := run([]string{"--help"}); err != nil {
		t.Fatal(err)
	}
}
