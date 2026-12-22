package updater

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Capability is the result of a platform probe. The app shows the install button
// only when Supported is true, and always re-probes right before installing
// (design Q102).
type Capability struct {
	Supported  bool   `json:"supported"`
	Mode       string `json:"mode"`
	TargetPath string `json:"-"`
	ReasonCode string `json:"reasonCode,omitempty"`
	Reason     string `json:"reason,omitempty"`
}

func unsupportedCapability(code, reason string) Capability {
	return Capability{Supported: false, ReasonCode: code, Reason: reason}
}

// StagedInstall describes where a verified new version was staged and where it
// must end up.
type StagedInstall struct {
	Path       string
	TargetPath string
	BackupPath string
}

// CommandRunner abstracts external verification commands (codesign, powershell)
// so tests never execute platform tools.
type CommandRunner interface {
	Run(ctx context.Context, name string, args ...string) (string, error)
}

type execRunner struct{}

func (execRunner) Run(ctx context.Context, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// OpsOptions carries the injectable seams of the platform installers.
type OpsOptions struct {
	ExecutablePath string
	TargetPath     string
	Runner         CommandRunner
	StartProcess   func(path string, args ...string) (int, error)
	WaitProcess    func(ctx context.Context, pid int, timeout time.Duration) bool
	HomeDir        string
}

func (o OpsOptions) withDefaults() OpsOptions {
	if o.ExecutablePath == "" {
		if exe, err := os.Executable(); err == nil {
			o.ExecutablePath = exe
		}
	}
	if o.Runner == nil {
		o.Runner = execRunner{}
	}
	if o.StartProcess == nil {
		o.StartProcess = startDetached
	}
	if o.WaitProcess == nil {
		o.WaitProcess = waitProcessExit
	}
	if o.HomeDir == "" {
		if home, err := os.UserHomeDir(); err == nil {
			o.HomeDir = home
		}
	}
	return o
}

// PlatformOps are the platform primitives the updater orchestration needs.
type PlatformOps interface {
	// Probe decides whether this installation may be replaced in place.
	Probe(ctx context.Context, asset Asset, artifactPath string) (Capability, error)
	// Stage verifies the downloaded artifact and prepares the new installation.
	Stage(ctx context.Context, tx *Transaction, dir string) (StagedInstall, error)
	// Swap moves the current installation aside and the staged one into place.
	Swap(ctx context.Context, tx *Transaction, dir string, staged StagedInstall) error
	// Restore puts the previous installation back after a failed update.
	Restore(ctx context.Context, tx *Transaction, dir string) error
	// Launch starts the freshly installed application.
	Launch(ctx context.Context, tx *Transaction) (int, error)
	// LaunchRestored starts the application that Restore put back.
	LaunchRestored(ctx context.Context, tx *Transaction) (int, error)
}

// NewPlatformOps returns the ops for goos. Unknown platforms get a stub that
// refuses every action.
func NewPlatformOps(goos string, opts OpsOptions) PlatformOps {
	opts = opts.withDefaults()
	switch goos {
	case "darwin":
		return &darwinOps{opts: opts}
	case "linux":
		return &linuxOps{opts: opts}
	case "windows":
		return &windowsOps{opts: opts}
	default:
		return &unsupportedOps{goos: goos}
	}
}

// CurrentPlatform returns the ops for the running platform.
func CurrentPlatform() PlatformOps { return NewPlatformOps(runtime.GOOS, OpsOptions{}) }

type unsupportedOps struct{ goos string }

func (u *unsupportedOps) Probe(context.Context, Asset, string) (Capability, error) {
	return unsupportedCapability(CodeInstallNotSupported, "automatic updates are not supported on "+u.goos), nil
}
func (u *unsupportedOps) Stage(context.Context, *Transaction, string) (StagedInstall, error) {
	return StagedInstall{}, newErrorf(CodeInstallNotSupported, "automatic installation is not supported on %s", u.goos)
}
func (u *unsupportedOps) Swap(context.Context, *Transaction, string, StagedInstall) error {
	return newErrorf(CodeInstallNotSupported, "automatic installation is not supported on %s", u.goos)
}
func (u *unsupportedOps) Restore(context.Context, *Transaction, string) error {
	return newErrorf(CodeInstallNotSupported, "automatic installation is not supported on %s", u.goos)
}
func (u *unsupportedOps) Launch(context.Context, *Transaction) (int, error) {
	return 0, newErrorf(CodeInstallNotSupported, "automatic installation is not supported on %s", u.goos)
}
func (u *unsupportedOps) LaunchRestored(context.Context, *Transaction) (int, error) {
	return 0, newErrorf(CodeInstallNotSupported, "automatic installation is not supported on %s", u.goos)
}

// swapInstallation moves the current installation into the transaction backup and
// the staged one into its place. If the second move fails the first is undone
// immediately, so an interrupted swap never leaves the app missing.
func swapInstallation(staged StagedInstall) error {
	if err := removePath(staged.BackupPath); err != nil {
		return newErrorf(CodePermissionDenied, "cannot clear the previous backup").WithCause(err)
	}
	if err := movePath(staged.TargetPath, staged.BackupPath); err != nil {
		return newErrorf(CodePermissionDenied, "cannot move the current installation aside").WithCause(err)
	}
	if err := movePath(staged.Path, staged.TargetPath); err != nil {
		_ = movePath(staged.BackupPath, staged.TargetPath)
		return newErrorf(CodePermissionDenied, "cannot place the new installation").WithCause(err)
	}
	return nil
}

// restoreInstallation removes a failed installation and puts the backup back. It
// is idempotent: a rollback that already ran leaves no backup, and the existing
// installation is then left untouched so a crash mid-rollback can be retried.
func restoreInstallation(target, backup string) error {
	if !fileExists(backup) && !dirExists(backup) {
		if fileExists(target) || dirExists(target) {
			return nil
		}
		return newErrorf(CodeRollbackFailed, "the previous version is no longer available")
	}
	if err := removePath(target); err != nil {
		return newErrorf(CodePermissionDenied, "cannot clear the failed update").WithCause(err)
	}
	if err := movePath(backup, target); err != nil {
		return newErrorf(CodeRollbackFailed, "cannot restore the previous version").WithCause(err)
	}
	return nil
}

// launchInstalled starts the executable inside an installed directory, detached
// from the updater process.
func launchInstalled(opts OpsOptions, target string) (int, error) {
	binary, err := executableIn(target)
	if err != nil {
		return 0, newErrorf(CodeInstallNotSupported, "the installation has no executable").WithCause(err)
	}
	pid, err := opts.StartProcess(binary)
	if err != nil {
		return 0, newErrorf(CodeInstallNotSupported, "cannot start the installed version").WithCause(err)
	}
	return pid, nil
}

// movePath renames src to dst, falling back to a copy when they live on
// different filesystems (the update root and /Applications often do).
func movePath(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	if err := copyTree(src, dst); err != nil {
		return err
	}
	return os.RemoveAll(src)
}

func copyTree(src, dst string) error {
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return copyFile(src, dst, info.Mode())
	}
	if err := os.MkdirAll(dst, info.Mode().Perm()); err != nil {
		return err
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if err := copyTree(filepath.Join(src, entry.Name()), filepath.Join(dst, entry.Name())); err != nil {
			return err
		}
	}
	return nil
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode.Perm())
	if err != nil {
		return err
	}
	if _, err := out.ReadFrom(in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

// dirExists reports whether path exists and is a directory.
func dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// removePath deletes a path if it exists, ignoring a missing path.
func removePath(path string) error {
	if err := os.RemoveAll(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// isSystemPath reports whether dir belongs to a location the updater must never
// modify without elevation.
func isSystemPath(dir string) bool {
	prefixes := []string{"/usr", "/opt", "/snap", "/nix", "/lib", "/bin", "/sbin", "/etc", "/var"}
	for _, prefix := range prefixes {
		if dir == prefix || strings.HasPrefix(dir, prefix+"/") {
			return true
		}
	}
	return false
}

// looksLikeAppBundle reports whether path is a macOS .app bundle directory.
func looksLikeAppBundle(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir() && strings.HasSuffix(path, ".app")
}

// appBundleOf walks up from a binary path to the enclosing .app bundle.
func appBundleOf(executable string) string {
	dir := executable
	for i := 0; i < 8; i++ {
		dir = filepath.Dir(dir)
		if strings.HasSuffix(dir, ".app") {
			return dir
		}
		if dir == "/" || dir == "." {
			break
		}
	}
	return ""
}

// executableIn finds the runnable app binary inside an app bundle or portable
// dir, skipping updater helpers and shell scripts and preferring FtpGo/ftpgo.
func executableIn(root string) (string, error) {
	candidates := []string{
		filepath.Join(root, "Contents", "MacOS"),
		filepath.Join(root, "usr", "bin"),
		root,
	}
	for _, dir := range candidates {
		entries, err := os.ReadDir(dir)
		if err != nil {
			if dir == root {
				return "", newErrorf(CodeAssetMismatch, "staged update cannot be read").WithCause(err)
			}
			continue
		}
		var fallback string
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			name := entry.Name()
			lower := strings.ToLower(name)
			if lower == "ftpgo-updater" || lower == "ftpgo-updater.exe" || strings.HasSuffix(lower, ".sh") {
				continue
			}
			info, infoErr := entry.Info()
			if infoErr != nil || info.Mode()&0o111 == 0 {
				continue
			}
			full := filepath.Join(dir, name)
			if lower == "ftpgo" || lower == "ftpgo.exe" {
				return full, nil
			}
			if fallback == "" {
				fallback = full
			}
		}
		if fallback != "" {
			return fallback, nil
		}
	}
	return "", newErrorf(CodeAssetMismatch, "staged update has no executable")
}
