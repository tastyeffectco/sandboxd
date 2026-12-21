package cgroup

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

func TestSetMemoryHighRejectsAMissingPID(t *testing.T) {
	for _, pid := range []int{0, -1} {
		if _, err := SetMemoryHigh(context.Background(), pid, "4G"); err == nil {
			t.Errorf("pid %d: want an error", pid)
		}
	}
}

func TestDiscoverReadsThisProcess(t *testing.T) {
	rel, err := Discover(os.Getpid())
	if err != nil {
		t.Fatalf("Discover(self): %v", err)
	}
	// cgroup v2 hosts report an absolute path ("/" or deeper); v1-only hosts
	// have no "0::" line and report "".
	if rel != "" && !strings.HasPrefix(rel, "/") {
		t.Fatalf("relative path %q should start with /", rel)
	}
}

func TestDiscoverFailsForAProcessThatDoesNotExist(t *testing.T) {
	if _, err := Discover(1 << 30); err == nil {
		t.Fatal("want an error for a pid with no /proc entry")
	}
}

func TestSetMemoryHighStopsWhenCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	start := time.Now()
	_, err := SetMemoryHigh(ctx, 1<<30, "4G")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("want context.Canceled, got %v", err)
	}
	if time.Since(start) > time.Second {
		t.Fatal("kept retrying after the context was cancelled")
	}
}
