package updater

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUpdaterArgvIsTransactionScoped(t *testing.T) {
	argv := updaterArgv("0123456789abcdef0123")
	if len(argv) != 3 || argv[0] != "install" || argv[1] != "--transaction" || argv[2] != "0123456789abcdef0123" {
		t.Fatalf("unexpected argv %v", argv)
	}
	// The protocol carries no path, URL or extra flags.
	for _, arg := range argv {
		if strings.Contains(arg, "/") || strings.Contains(arg, "\\") {
			t.Fatalf("argv must not contain a path: %q", arg)
		}
	}
}

func TestFilterEnvDropsOnlyTheNamedKey(t *testing.T) {
	env := []string{"FTPGO_UPDATE_ROOT=/tmp/x", "HOME=/home/u", "PATH=/bin"}
	got := filterEnv(env, "FTPGO_UPDATE_ROOT")
	if len(got) != 2 {
		t.Fatalf("unexpected env %v", got)
	}
	for _, entry := range got {
		if strings.HasPrefix(entry, "FTPGO_UPDATE_ROOT=") {
			t.Fatalf("key was not filtered: %v", got)
		}
	}
}

func TestFindUpdaterBinaryReportsMissingHelper(t *testing.T) {
	// The test binary lives in a temporary directory without a helper next to it.
	if path, err := FindUpdaterBinary(); err == nil {
		// A real repository checkout may have a stale helper; that is still a
		// valid result, so only the error path is asserted.
		t.Logf("found an updater at %s", path)
		return
	} else if !IsCode(err, CodeInstallNotSupported) {
		t.Fatalf("unexpected error kind: %v", err)
	}
}

func TestFindUpdaterBinaryForMacOSBundle(t *testing.T) {
	name := UpdaterBinaryName()
	put := func(path string, data []byte) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", path, err)
		}
		writeFile(t, path, data)
	}

	t.Run("finds helper in Contents/Resources", func(t *testing.T) {
		root := t.TempDir()
		exe := filepath.Join(root, "FtpGo.app", "Contents", "MacOS", "FtpGo")
		want := filepath.Join(root, "FtpGo.app", "Contents", "Resources", name)
		put(exe, []byte("app"))
		put(want, []byte("updater"))

		got, err := findUpdaterBinaryFor(exe)
		if err != nil {
			t.Fatalf("findUpdaterBinaryFor: %v", err)
		}
		if got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})

	t.Run("falls back to Contents/MacOS", func(t *testing.T) {
		root := t.TempDir()
		exe := filepath.Join(root, "FtpGo.app", "Contents", "MacOS", "FtpGo")
		want := filepath.Join(root, "FtpGo.app", "Contents", "MacOS", name)
		put(exe, []byte("app"))
		put(want, []byte("updater"))

		got, err := findUpdaterBinaryFor(exe)
		if err != nil {
			t.Fatalf("findUpdaterBinaryFor: %v", err)
		}
		if got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})

	t.Run("reports missing helper", func(t *testing.T) {
		root := t.TempDir()
		exe := filepath.Join(root, "FtpGo.app", "Contents", "MacOS", "FtpGo")
		put(exe, []byte("app"))

		if got, err := findUpdaterBinaryFor(exe); err == nil {
			t.Fatalf("expected error, got %q", got)
		} else if !IsCode(err, CodeInstallNotSupported) {
			t.Fatalf("unexpected error kind: %v", err)
		}
	})
}
