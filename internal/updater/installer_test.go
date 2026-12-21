package updater

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fakeRunner struct {
	calls  [][]string
	output string
	err    error
}

func (f *fakeRunner) Run(ctx context.Context, name string, args ...string) (string, error) {
	f.calls = append(f.calls, append([]string{name}, args...))
	return f.output, f.err
}

// makeApp creates a fake macOS application bundle whose executable contains marker.
func makeApp(t *testing.T, path, marker string) {
	t.Helper()
	bin := filepath.Join(path, "Contents", "MacOS")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatalf("mkdir app: %v", err)
	}
	writeFile(t, filepath.Join(bin, "ftpgo"), []byte("#!/bin/sh\necho "+marker+"\n"))
	if err := os.Chmod(filepath.Join(bin, "ftpgo"), 0o755); err != nil {
		t.Fatalf("chmod: %v", err)
	}
}

func appMarker(t *testing.T, app string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(app, "Contents", "MacOS", "ftpgo"))
	if err != nil {
		t.Fatalf("read app binary: %v", err)
	}
	return strings.TrimSpace(string(raw))
}

func TestDarwinProbeAndSwap(t *testing.T) {
	root := t.TempDir()
	appPath := filepath.Join(root, "FtpGo.app")
	makeApp(t, appPath, "old")
	runner := &fakeRunner{}
	ops := NewPlatformOps("darwin", OpsOptions{
		ExecutablePath: filepath.Join(appPath, "Contents", "MacOS", "ftpgo"),
		Runner:         runner,
		StartProcess:   func(string, ...string) (int, error) { return 4242, nil },
	})

	capability, err := ops.Probe(context.Background(), testAsset(), "")
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if !capability.Supported || capability.TargetPath != appPath {
		t.Fatalf("unexpected capability %+v", capability)
	}

	// Stage a new bundle from a zip in the transaction directory.
	txDir := t.TempDir()
	zipPath := filepath.Join(txDir, assetFinalName)
	stagingZip := filepath.Join(t.TempDir(), "update.zip")
	newApp := filepath.Join(t.TempDir(), "FtpGo.app")
	makeApp(t, newApp, "new")
	if err := zipDir(stagingZip, filepath.Dir(newApp), filepath.Base(newApp)); err != nil {
		t.Fatalf("zip: %v", err)
	}
	raw, err := os.ReadFile(stagingZip)
	if err != nil {
		t.Fatalf("read zip: %v", err)
	}
	writeFile(t, zipPath, raw)

	tx := &Transaction{ID: "tx", TargetVersion: "0.3.0", Asset: testAsset()}
	staged, err := ops.Stage(context.Background(), tx, txDir)
	if err != nil {
		t.Fatalf("stage: %v", err)
	}
	if appMarker(t, staged.Path) != "#!/bin/sh\necho new" {
		t.Fatalf("staged app has the wrong contents: %q", appMarker(t, staged.Path))
	}
	if len(runner.calls) == 0 || runner.calls[0][0] != "codesign" {
		t.Fatalf("expected a codesign verification, got %v", runner.calls)
	}

	if err := ops.Swap(context.Background(), tx, txDir, staged); err != nil {
		t.Fatalf("swap: %v", err)
	}
	if appMarker(t, appPath) != "#!/bin/sh\necho new" {
		t.Fatalf("the new app was not installed: %q", appMarker(t, appPath))
	}
	if err := ops.Restore(context.Background(), tx, txDir); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if appMarker(t, appPath) != "#!/bin/sh\necho old" {
		t.Fatal("the previous app was not restored")
	}
}

func TestDarwinProbeRejectsUnsupportedLayouts(t *testing.T) {
	ops := NewPlatformOps("darwin", OpsOptions{
		ExecutablePath: "/Volumes/FtpGoInstall/FtpGo.app/Contents/MacOS/ftpgo",
		Runner:         &fakeRunner{},
	})
	capability, err := ops.Probe(context.Background(), testAsset(), "")
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if capability.Supported {
		t.Fatal("an app on a mounted disk image must not be updated")
	}

	manual := testAsset()
	manual.InstallMode = InstallManual
	manual.Format = FormatDMG
	manual.Name = "ftpgo-0.3.0-darwin-arm64.dmg"
	manual.DownloadURL = "https://github.com/Garretqaq/ftpgo/releases/download/v0.3.0/" + manual.Name
	capability, err = ops.Probe(context.Background(), manual, "")
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if capability.Supported {
		t.Fatal("manual assets must never be installed automatically")
	}

	// A build that runs outside an .app bundle (for example `mygo dev`) is manual.
	development := NewPlatformOps("darwin", OpsOptions{ExecutablePath: "/tmp/go-build/ftpgo", Runner: &fakeRunner{}})
	capability, err = development.Probe(context.Background(), testAsset(), "")
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if capability.Supported {
		t.Fatal("a non-bundle build must not be updated automatically")
	}
}

func TestDarwinStageRejectsBadSignature(t *testing.T) {
	root := t.TempDir()
	appPath := filepath.Join(root, "FtpGo.app")
	makeApp(t, appPath, "old")
	txDir := t.TempDir()
	stagingZip := filepath.Join(t.TempDir(), "update.zip")
	newApp := filepath.Join(t.TempDir(), "FtpGo.app")
	makeApp(t, newApp, "new")
	if err := zipDir(stagingZip, filepath.Dir(newApp), filepath.Base(newApp)); err != nil {
		t.Fatalf("zip: %v", err)
	}
	raw, _ := os.ReadFile(stagingZip)
	writeFile(t, filepath.Join(txDir, assetFinalName), raw)

	ops := NewPlatformOps("darwin", OpsOptions{
		ExecutablePath: filepath.Join(appPath, "Contents", "MacOS", "ftpgo"),
		Runner:         &fakeRunner{err: os.ErrPermission, output: "invalid signature"},
	})
	tx := &Transaction{ID: "tx", Asset: testAsset()}
	if _, err := ops.Stage(context.Background(), tx, txDir); err == nil || !IsCode(err, CodeManifestSignatureInvalid) {
		t.Fatalf("expected a signature failure, got %v", err)
	}
}

func TestLinuxPortableProbe(t *testing.T) {
	home := t.TempDir()
	installDir := filepath.Join(home, "apps", "ftpgo")
	if err := os.MkdirAll(installDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	writeFile(t, filepath.Join(installDir, "ftpgo"), []byte("#!/bin/sh\n"))
	if err := os.Chmod(filepath.Join(installDir, "ftpgo"), 0o755); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	ops := NewPlatformOps("linux", OpsOptions{
		ExecutablePath: filepath.Join(installDir, "ftpgo"),
		HomeDir:        home,
	})
	asset := testAsset()
	asset.OS = "linux"
	asset.Format = FormatTarGz
	asset.InstallMode = InstallPortable
	asset.Name = "ftpgo-0.3.0-linux-arm64.tar.gz"
	asset.DownloadURL = "https://github.com/Garretqaq/ftpgo/releases/download/v0.3.0/" + asset.Name

	capability, err := ops.Probe(context.Background(), asset, "")
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	resolvedInstallDir, evalErr := filepath.EvalSymlinks(installDir)
	if evalErr != nil {
		t.Fatalf("eval symlinks: %v", evalErr)
	}
	if !capability.Supported || capability.TargetPath != resolvedInstallDir {
		t.Fatalf("unexpected capability %+v", capability)
	}

	// System installs are never modified without elevation.
	system := NewPlatformOps("linux", OpsOptions{ExecutablePath: "/usr/bin/ftpgo", HomeDir: home})
	capability, err = system.Probe(context.Background(), asset, "")
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if capability.Supported {
		t.Fatal("system installs must stay manual")
	}

	// Distribution packages are manual.
	deb := asset
	deb.Format = FormatDeb
	deb.InstallMode = InstallManual
	deb.Name = "ftpgo-0.3.0-linux-arm64.deb"
	deb.DownloadURL = "https://github.com/Garretqaq/ftpgo/releases/download/v0.3.0/" + deb.Name
	capability, err = ops.Probe(context.Background(), deb, "")
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if capability.Supported {
		t.Fatal("distribution packages must stay manual")
	}
}

func TestLinuxPortableStageSwapRestore(t *testing.T) {
	home := t.TempDir()
	installDir := filepath.Join(home, "apps", "ftpgo")
	if err := os.MkdirAll(installDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	writeFile(t, filepath.Join(installDir, "ftpgo"), []byte("old"))
	if err := os.Chmod(filepath.Join(installDir, "ftpgo"), 0o755); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	ops := NewPlatformOps("linux", OpsOptions{ExecutablePath: filepath.Join(installDir, "ftpgo"), HomeDir: home})

	txDir := t.TempDir()
	archivePath := filepath.Join(txDir, assetFinalName)
	staging := filepath.Join(t.TempDir(), "ftpgo")
	if err := os.MkdirAll(staging, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	writeFile(t, filepath.Join(staging, "ftpgo"), []byte("new"))
	if err := os.Chmod(filepath.Join(staging, "ftpgo"), 0o755); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	if err := tarGzDir(archivePath, filepath.Base(staging), staging); err != nil {
		t.Fatalf("tar: %v", err)
	}

	asset := testAsset()
	asset.OS = "linux"
	asset.Format = FormatTarGz
	asset.InstallMode = InstallPortable
	tx := &Transaction{ID: "tx", Asset: asset}
	staged, err := ops.Stage(context.Background(), tx, txDir)
	if err != nil {
		t.Fatalf("stage: %v", err)
	}
	if err := ops.Swap(context.Background(), tx, txDir, staged); err != nil {
		t.Fatalf("swap: %v", err)
	}
	raw, _ := os.ReadFile(filepath.Join(installDir, "ftpgo"))
	if string(raw) != "new" {
		t.Fatalf("install dir has %q", raw)
	}
	if err := ops.Restore(context.Background(), tx, txDir); err != nil {
		t.Fatalf("restore: %v", err)
	}
	raw, _ = os.ReadFile(filepath.Join(installDir, "ftpgo"))
	if string(raw) != "old" {
		t.Fatalf("restore left %q", raw)
	}
}

func TestWindowsInstallStaysManualWithoutVerifiedRollback(t *testing.T) {
	runner := &fakeRunner{output: "Valid"}
	ops := NewPlatformOps("windows", OpsOptions{Runner: runner, ExecutablePath: `C:\Program Files\FtpGo\ftpgo.exe`})
	asset := testAsset()
	asset.OS = "windows"
	asset.Format = FormatExe
	asset.InstallMode = InstallNSIS
	asset.Name = "ftpgo-0.3.0-windows-arm64-setup.exe"
	asset.DownloadURL = "https://github.com/Garretqaq/ftpgo/releases/download/v0.3.0/" + asset.Name

	artifact := filepath.Join(t.TempDir(), asset.Name)
	writeFile(t, artifact, []byte("setup"))
	capability, err := ops.Probe(context.Background(), asset, artifact)
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if capability.Supported {
		t.Fatal("Windows installation must stay disabled until a verified rollback exists")
	}
	if capability.ReasonCode != CodeInstallNotSupported {
		t.Fatalf("unexpected reason %q", capability.ReasonCode)
	}
	if len(runner.calls) == 0 || !strings.Contains(strings.Join(runner.calls[0], " "), "Get-AuthenticodeSignature") {
		t.Fatalf("expected Authenticode verification, got %v", runner.calls)
	}

	// An invalid signature is reported even though installation is disabled.
	bad := NewPlatformOps("windows", OpsOptions{Runner: &fakeRunner{output: "NotSigned"}, ExecutablePath: `C:\ftpgo.exe`})
	capability, err = bad.Probe(context.Background(), asset, artifact)
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if capability.ReasonCode != CodeManifestSignatureInvalid {
		t.Fatalf("expected a signature reason, got %q", capability.ReasonCode)
	}
}

func TestUnsupportedPlatformRefusesEverything(t *testing.T) {
	ops := NewPlatformOps("plan9", OpsOptions{})
	capability, err := ops.Probe(context.Background(), testAsset(), "")
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if capability.Supported {
		t.Fatal("unknown platforms must not support installation")
	}
	if _, err := ops.Stage(context.Background(), &Transaction{}, t.TempDir()); err == nil || !IsCode(err, CodeInstallNotSupported) {
		t.Fatalf("expected a not-supported error, got %v", err)
	}
}

func TestIsSystemPath(t *testing.T) {
	for _, path := range []string{"/usr/bin", "/opt/ftpgo", "/snap/x", "/usr", "/etc/ftpgo"} {
		if !isSystemPath(path) {
			t.Errorf("%q should be a system path", path)
		}
	}
	for _, path := range []string{"/home/user/apps/ftpgo", "/Users/x/Applications", "/usrlocal"} {
		if isSystemPath(path) {
			t.Errorf("%q should not be a system path", path)
		}
	}
}

// scriptedRunner answers each command with a canned output.
type scriptedRunner struct {
	outputs map[string]string
	errs    map[string]error
	seen    []string
}

func (s *scriptedRunner) Run(ctx context.Context, name string, args ...string) (string, error) {
	key := name + " " + strings.Join(args[:len(args)-1], " ")
	s.seen = append(s.seen, key)
	if err, ok := s.errs[key]; ok {
		return "", err
	}
	return s.outputs[key], nil
}

func TestDarwinSignatureRequiresDeveloperID(t *testing.T) {
	root := t.TempDir()
	appPath := filepath.Join(root, "FtpGo.app")
	makeApp(t, appPath, "old")
	txDir := t.TempDir()
	stagingZip := filepath.Join(t.TempDir(), "update.zip")
	newApp := filepath.Join(t.TempDir(), "FtpGo.app")
	makeApp(t, newApp, "new")
	if err := zipDir(stagingZip, filepath.Dir(newApp), filepath.Base(newApp)); err != nil {
		t.Fatalf("zip: %v", err)
	}
	raw, _ := os.ReadFile(stagingZip)
	writeFile(t, filepath.Join(txDir, assetFinalName), raw)

	cases := []struct {
		name    string
		details string
		wantErr bool
	}{
		{"developer-id", "Authority=Developer ID Application: Example (TEAMID)\n", false},
		{"ad-hoc", "Signature=adhoc\nAuthority=(unavailable)\n", true},
		{"self-signed", "Authority=Example Self Signed\n", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			runner := &scriptedRunner{outputs: map[string]string{
				"codesign --verify --strict --deep": "",
				"codesign -dvv":                     tc.details,
			}}
			ops := NewPlatformOps("darwin", OpsOptions{
				ExecutablePath: filepath.Join(appPath, "Contents", "MacOS", "ftpgo"),
				Runner:         runner,
			})
			tx := &Transaction{ID: "tx", Asset: testAsset()}
			_, err := ops.Stage(context.Background(), tx, txDir)
			if tc.wantErr && (err == nil || !IsCode(err, CodeManifestSignatureInvalid)) {
				t.Fatalf("expected a signature rejection, got %v", err)
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("expected the Developer ID bundle to be accepted: %v", err)
			}
		})
	}
}

func TestRestoreInstallationIsIdempotent(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "FtpGo.app")
	backup := filepath.Join(root, "backup")
	makeApp(t, target, "current")

	// No backup yet: the current installation is left alone and no error is
	// raised, so a retried rollback never deletes the only remaining copy.
	if err := restoreInstallation(target, backup); err != nil {
		t.Fatalf("restore without a backup: %v", err)
	}
	if !looksLikeAppBundle(target) {
		t.Fatal("the existing installation must be preserved")
	}

	if err := os.MkdirAll(filepath.Join(backup, "Contents", "MacOS"), 0o755); err != nil {
		t.Fatalf("mkdir backup: %v", err)
	}
	writeFile(t, filepath.Join(backup, "Contents", "MacOS", "ftpgo"), []byte("old"))
	if err := restoreInstallation(target, backup); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if appMarker(t, target) != "old" {
		t.Fatalf("restore left %q", appMarker(t, target))
	}
	// Restoring again must not fail: the backup is already consumed.
	if err := restoreInstallation(target, backup); err != nil {
		t.Fatalf("second restore: %v", err)
	}
}
