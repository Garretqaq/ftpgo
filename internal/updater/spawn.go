package updater

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"ftpgo/internal/version"
)

// UpdaterBinaryName is the file name of the helper the app spawns.
func UpdaterBinaryName() string {
	if runtime.GOOS == "windows" {
		return "ftpgo-updater.exe"
	}
	return "ftpgo-updater"
}

// FindUpdaterBinary returns the updater shipped next to the running app. The
// updater is always part of the signed application bundle; it is never
// downloaded at runtime (design Q56, Q121).
func FindUpdaterBinary() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", newErrorf(CodeInternal, "cannot resolve the application path").WithCause(err)
	}
	if resolved, resolveErr := filepath.EvalSymlinks(exe); resolveErr == nil {
		exe = resolved
	}
	return findUpdaterBinaryFor(exe)
}

func findUpdaterBinaryFor(exe string) (string, error) {
	candidates := []string{filepath.Join(filepath.Dir(exe), UpdaterBinaryName())}
	// Windows and Linux ship helper binaries next to the app executable. On
	// macOS, mygo stages platform resources into Contents/Resources (and signs
	// executables there); Contents/MacOS stays as a fallback.
	if bundle := appBundleOf(exe); bundle != "" {
		candidates = append(
			candidates,
			filepath.Join(bundle, "Contents", "Resources", UpdaterBinaryName()),
			filepath.Join(bundle, "Contents", "MacOS", UpdaterBinaryName()),
		)
	}
	for _, candidate := range candidates {
		if fileExists(candidate) {
			return candidate, nil
		}
	}
	return "", newErrorf(CodeInstallNotSupported, "this build does not ship an updater binary")
}

// SpawnUpdater copies the shipped updater into the transaction directory and
// starts it detached. Running the copy means the helper never replaces its own
// executable while the installation is in progress (design Q85).
func SpawnUpdater(ctx context.Context, updateRoot, txID, updaterPath string) error {
	store := NewTransactionStore(updateRoot)
	dir, err := store.Dir(txID)
	if err != nil {
		return err
	}
	if !fileExists(updaterPath) {
		return newErrorf(CodeInstallNotSupported, "the updater binary is missing")
	}
	local := filepath.Join(dir, "updater-"+UpdaterBinaryName())
	if err := copyFile(updaterPath, local, 0o755); err != nil {
		return newErrorf(CodePermissionDenied, "cannot stage the updater binary").WithCause(err)
	}
	if err := os.Chmod(local, 0o755); err != nil {
		return newErrorf(CodePermissionDenied, "cannot make the updater executable").WithCause(err)
	}
	cmd := updaterCommand(local, txID)
	detachCmd(cmd)
	cmd.Env = updaterEnv()
	if err := cmd.Start(); err != nil {
		return newErrorf(CodeInternal, "cannot start the updater process").WithCause(err)
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// updaterArgv is the entire command protocol: a fixed subcommand and a
// transaction id, never a path (design Q86).
func updaterArgv(txID string) []string {
	return []string{"install", "--transaction", txID}
}

// updaterEnv lets validation builds point at a test update root. Release builds
// ignore the environment so their data directory is never redirected.
func updaterEnv() []string {
	env := os.Environ()
	if version.Mode() == version.ModeRelease {
		return filterEnv(env, "FTPGO_UPDATE_ROOT")
	}
	return env
}

func filterEnv(env []string, key string) []string {
	prefix := key + "="
	out := env[:0]
	for _, entry := range env {
		if !strings.HasPrefix(entry, prefix) {
			out = append(out, entry)
		}
	}
	return out
}

// updaterCommand is replaceable in tests.
var updaterCommand = func(path, txID string) *exec.Cmd {
	return exec.Command(path, updaterArgv(txID)...)
}
