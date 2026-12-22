//go:build !windows

package updater

import (
	"context"
	"errors"
	"os/exec"
	"syscall"
	"time"
)

// detachCmd puts a child process in its own session so it survives the parent
// exiting.
func detachCmd(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}

// startDetached starts a new process in its own session so it survives the
// updater exiting.
func startDetached(path string, args ...string) (int, error) {
	cmd := exec.Command(path, args...)
	detachCmd(cmd)
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	pid := cmd.Process.Pid
	go func() { _ = cmd.Wait() }()
	return pid, nil
}

// waitProcessExit waits until the process is gone, the timeout expires or ctx is
// canceled. It never kills the process (design Q114).
func waitProcessExit(ctx context.Context, pid int, timeout time.Duration) bool {
	if pid <= 0 {
		return true
	}
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	for {
		if !processAlive(pid) {
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-deadline.C:
			return false
		case <-ticker.C:
		}
	}
}

// processAlive reports whether pid still exists.
func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}
