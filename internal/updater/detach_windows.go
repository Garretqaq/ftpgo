//go:build windows

package updater

import (
	"context"
	"os/exec"
	"syscall"
	"time"
	"unsafe"
)

// detachCmd puts a child process in its own process group so it survives the
// parent exiting.
func detachCmd(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP | 0x00000008, // DETACHED_PROCESS
	}
}

// startDetached starts a new process with its own process group so it survives
// the updater exiting.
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

var (
	kernel32Handle     = syscall.NewLazyDLL("kernel32.dll")
	openProcessProc    = kernel32Handle.NewProc("OpenProcess")
	getExitCodeProcess = kernel32Handle.NewProc("GetExitCodeProcess")
	closeHandleProc    = kernel32Handle.NewProc("CloseHandle")
)

const (
	processQueryLimitedInfo = 0x1000
	stillActive             = 259
)

// processAlive reports whether pid still exists.
func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	handle, _, _ := openProcessProc.Call(processQueryLimitedInfo, 0, uintptr(uint32(pid)))
	if handle == 0 {
		return false
	}
	defer func() { _, _, _ = closeHandleProc.Call(handle) }()
	var code uint32
	ok, _, _ := getExitCodeProcess.Call(handle, uintptr(unsafe.Pointer(&code)))
	if ok == 0 {
		return false
	}
	return code == stillActive
}
