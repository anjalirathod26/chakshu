package pidfile

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPIDFileLifecycle(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)

	expectedPath := filepath.Join(tempHome, ".chakshu", "chakshu.pid")
	p, err := Path()
	if err != nil {
		t.Fatalf("unexpected error getting path: %v", err)
	}
	if p != expectedPath {
		t.Fatalf("expected path %s, got %s", expectedPath, p)
	}

	// Initially not running
	running, err := Running()
	if err != nil {
		t.Fatalf("unexpected error checking running: %v", err)
	}
	if running {
		t.Fatalf("expected not running initially")
	}

	// Acquire lock
	if err := Acquire(); err != nil {
		t.Fatalf("failed to acquire pidfile: %v", err)
	}

	// Now running
	running, err = Running()
	if err != nil {
		t.Fatalf("unexpected error checking running after acquire: %v", err)
	}
	if !running {
		t.Fatalf("expected running after acquire")
	}

	// Second acquire should fail because this process is alive
	if err := Acquire(); err == nil {
		t.Fatalf("expected acquire to fail when already held by alive process")
	}

	// Release
	Release()

	// Should not be running
	running, err = Running()
	if err != nil {
		t.Fatalf("unexpected error checking running after release: %v", err)
	}
	if running {
		t.Fatalf("expected not running after release")
	}
}

func TestPIDFileStaleReplacement(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)

	pidPath := filepath.Join(tempHome, ".chakshu", "chakshu.pid")
	if err := os.MkdirAll(filepath.Dir(pidPath), 0o700); err != nil {
		t.Fatal(err)
	}

	// Write a dead PID (e.g. 999999999)
	if err := os.WriteFile(pidPath, []byte("999999999"), 0o600); err != nil {
		t.Fatal(err)
	}

	running, err := Running()
	if err != nil {
		t.Fatalf("unexpected error checking running on stale pid: %v", err)
	}
	if running {
		t.Fatalf("expected running=false for dead pid")
	}

	// Acquire should cleanly replace the stale pidfile
	if err := Acquire(); err != nil {
		t.Fatalf("failed to acquire stale pidfile: %v", err)
	}
	defer Release()

	running, err = Running()
	if err != nil || !running {
		t.Fatalf("expected running=true after replacing stale pid")
	}
}

func TestPIDFileStopNotRunning(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)

	_, err := Stop(100 * time.Millisecond)
	if err != ErrNotRunning {
		t.Fatalf("expected ErrNotRunning, got %v", err)
	}
}
