// Package pidfile lets `chakshu stop` find and signal a running daemon, and
// stops a second daemon from starting. Unix only (Linux/macOS).
package pidfile

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// ErrNotRunning means no live daemon was found.
var ErrNotRunning = errors.New("daemon is not running")

// Path is ~/.chakshu/chakshu.pid.
func Path() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".chakshu", "chakshu.pid"), nil
}

func read(path string) (int, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(strings.TrimSpace(string(b)))
}

func alive(pid int) bool {
	p, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	return p.Signal(syscall.Signal(0)) == nil
}

// Running reports whether the pid file points to a live daemon.
func Running() (bool, error) {
	path, err := Path()
	if err != nil {
		return false, err
	}
	pid, err := read(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("unreadable pid file %s: %w", path, err)
	}
	return alive(pid), nil
}

// Acquire records this process as the daemon. It fails if another live daemon
// already holds the pid file, and replaces a stale file left by a crash.
func Acquire() error {
	path, err := Path()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	for i := 0; i < 2; i++ {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			fmt.Fprint(f, os.Getpid())
			return f.Close()
		}
		if !errors.Is(err, os.ErrExist) {
			return err
		}
		if pid, rerr := read(path); rerr == nil && alive(pid) {
			return fmt.Errorf("daemon already running (pid %d)", pid)
		}
		os.Remove(path) // stale
	}
	return errors.New("could not acquire pid file")
}

// Release removes the pid file if it still belongs to this process.
func Release() {
	path, err := Path()
	if err != nil {
		return
	}
	if pid, err := read(path); err == nil && pid == os.Getpid() {
		os.Remove(path)
	}
}

// Stop asks the running daemon to shut down (SIGTERM) and waits up to timeout
// for it to exit. It returns the pid it stopped.
func Stop(timeout time.Duration) (int, error) {
	path, err := Path()
	if err != nil {
		return 0, err
	}
	pid, err := read(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return 0, ErrNotRunning
		}
		return 0, fmt.Errorf("unreadable pid file %s: %w", path, err)
	}
	if !alive(pid) {
		os.Remove(path)
		return pid, ErrNotRunning
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		return pid, err
	}
	if err := p.Signal(syscall.SIGTERM); err != nil {
		return pid, err
	}
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if !alive(pid) {
			return pid, nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return pid, fmt.Errorf("daemon (pid %d) did not exit within %s", pid, timeout)
}
