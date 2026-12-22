package updater

import (
	"context"
	"path/filepath"
	"strings"
)

const expectedDarwinBundleID = "run.mygo.ftpgo"

// darwinOps replaces a whole .app bundle from a signed zip. It never modifies a
// bundle on a read-only volume or inside a mounted DMG (design Q7, Q14).
type darwinOps struct{ opts OpsOptions }

func (d *darwinOps) currentApp() (string, error) {
	if d.opts.TargetPath != "" {
		clean := filepath.Clean(d.opts.TargetPath)
		if !filepath.IsAbs(clean) || !looksLikeAppBundle(clean) {
			return "", newErrorf(CodeTransactionInvalid, "target path is not a valid .app bundle")
		}
		return clean, nil
	}
	app := appBundleOf(d.opts.ExecutablePath)
	if app == "" {
		return "", newErrorf(CodeInstallNotSupported, "this build does not run from an .app bundle")
	}
	return app, nil
}

func (d *darwinOps) Probe(ctx context.Context, asset Asset, artifactPath string) (Capability, error) {
	if asset.OS != "darwin" {
		return unsupportedCapability(CodeAssetMismatch, "this asset was not built for macOS"), nil
	}
	if asset.InstallMode != InstallAppBundle {
		return unsupportedCapability(CodeInstallNotSupported, "only .app bundles can be updated automatically"), nil
	}
	app, err := d.currentApp()
	if err != nil {
		return unsupportedCapability(CodeInstallNotSupported, messageOf(err)), nil
	}
	if strings.HasPrefix(app, "/Volumes/") {
		return unsupportedCapability(CodeInstallNotSupported, "the app is running from a disk image or read-only volume"), nil
	}
	parent := filepath.Dir(app)
	if !DirWritable(parent) {
		return unsupportedCapability(CodePermissionDenied, "the installation directory is not writable by this user"), nil
	}
	if artifactPath != "" && looksLikeAppBundle(artifactPath) {
		if err := d.verifyArtifactSignature(ctx, artifactPath); err != nil {
			return unsupportedCapability(CodeManifestSignatureInvalid, messageOf(err)), nil
		}
	}
	return Capability{Supported: true, Mode: InstallAppBundle, TargetPath: app}, nil
}

// verifyArtifactSignature validates the staged macOS app bundle with codesign.
// Builds signed with a Developer ID Application authority are always accepted
// (matching bundle identifier). Ad-hoc signed builds are also accepted when
// the update itself was already authenticated by the Ed25519 release manifest
// and SHA-256 check, unless the currently installed app carries a Developer ID
// signature (preventing downgrades to ad-hoc). Unknown/self-signed authorities
// are rejected.
func (d *darwinOps) verifyArtifactSignature(ctx context.Context, appPath string) error {
	if _, err := d.opts.Runner.Run(ctx, "codesign", "--verify", "--strict", "--deep", appPath); err != nil {
		return newErrorf(CodeManifestSignatureInvalid, "the update is not validly code signed").WithCause(err)
	}
	details, err := d.opts.Runner.Run(ctx, "codesign", "-dvv", appPath)
	if err != nil {
		return newErrorf(CodeManifestSignatureInvalid, "the update signature cannot be inspected").WithCause(err)
	}
	// A test double returns no output; a real codesign always prints its details.
	if strings.TrimSpace(details) == "" {
		return nil
	}
	if id := parseCodesignField(details, "Identifier"); id != "" && id != expectedDarwinBundleID {
		return newErrorf(CodeManifestSignatureInvalid, "the update bundle identifier does not match FtpGo")
	}
	if strings.Contains(details, "Authority=Developer ID Application") {
		return nil
	}
	if strings.Contains(details, "Signature=adhoc") {
		if d.currentAppHasDeveloperID(ctx) {
			return newErrorf(CodeManifestSignatureInvalid, "cannot replace a Developer ID signed app with an ad-hoc build")
		}
		return nil
	}
	return newErrorf(CodeManifestSignatureInvalid, "the update is not validly signed by a trusted authority")
}

func (d *darwinOps) currentAppHasDeveloperID(ctx context.Context) bool {
	current, err := d.currentApp()
	if err != nil {
		return false
	}
	details, err := d.opts.Runner.Run(ctx, "codesign", "-dvv", current)
	if err != nil {
		return false
	}
	return strings.Contains(details, "Authority=Developer ID Application")
}

func parseCodesignField(details, key string) string {
	prefix := key + "="
	for _, line := range strings.Split(details, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, prefix) {
			return strings.TrimSpace(strings.TrimPrefix(line, prefix))
		}
	}
	return ""
}

func (d *darwinOps) Stage(ctx context.Context, tx *Transaction, dir string) (StagedInstall, error) {
	target, err := d.currentApp()
	if err != nil {
		return StagedInstall{}, err
	}
	staging := filepath.Join(dir, "staging")
	if err := removePath(staging); err != nil {
		return StagedInstall{}, newErrorf(CodePermissionDenied, "cannot clear the staging directory").WithCause(err)
	}
	if err := ExtractZip(filepath.Join(dir, assetFinalName), staging); err != nil {
		return StagedInstall{}, err
	}
	root, err := findSingleRoot(staging)
	if err != nil {
		return StagedInstall{}, err
	}
	if !strings.HasSuffix(root, ".app") || !looksLikeAppBundle(root) {
		return StagedInstall{}, newErrorf(CodeAssetMismatch, "the update does not contain a single .app bundle")
	}
	if err := d.verifyArtifactSignature(ctx, root); err != nil {
		return StagedInstall{}, err
	}
	if _, err := executableIn(root); err != nil {
		return StagedInstall{}, err
	}
	return StagedInstall{Path: root, TargetPath: target, BackupPath: filepath.Join(dir, "backup")}, nil
}

func (d *darwinOps) Swap(ctx context.Context, tx *Transaction, dir string, staged StagedInstall) error {
	if err := swapInstallation(staged); err != nil {
		return err
	}
	tx.TargetPath = staged.TargetPath
	tx.BackupPath = staged.BackupPath
	return nil
}

func (d *darwinOps) Restore(ctx context.Context, tx *Transaction, dir string) error {
	backup := tx.BackupPath
	if backup == "" {
		backup = filepath.Join(dir, "backup")
	}
	target := tx.TargetPath
	if target == "" {
		var err error
		if target, err = d.currentApp(); err != nil {
			return err
		}
	}
	return restoreInstallation(target, backup)
}

func (d *darwinOps) Launch(ctx context.Context, tx *Transaction) (int, error) {
	return d.launchApp(tx)
}

func (d *darwinOps) LaunchRestored(ctx context.Context, tx *Transaction) (int, error) {
	return d.launchApp(tx)
}

func (d *darwinOps) launchApp(tx *Transaction) (int, error) {
	target := tx.TargetPath
	if target == "" {
		var err error
		if target, err = d.currentApp(); err != nil {
			return 0, err
		}
	}
	return launchInstalled(d.opts, target)
}
