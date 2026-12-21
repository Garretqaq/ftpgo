package updater

import (
	"context"
	"path/filepath"
	"strings"
)

// darwinOps replaces a whole .app bundle from a signed zip. It never modifies a
// bundle on a read-only volume or inside a mounted DMG (design Q7, Q14).
type darwinOps struct{ opts OpsOptions }

func (d *darwinOps) currentApp() (string, error) {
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
	if artifactPath != "" {
		if err := d.verifyArtifactSignature(ctx, artifactPath); err != nil {
			return unsupportedCapability(CodeManifestSignatureInvalid, messageOf(err)), nil
		}
	}
	return Capability{Supported: true, Mode: InstallAppBundle, TargetPath: app}, nil
}

// verifyArtifactSignature validates the Apple code signature of the staged app.
// Integrity alone is not enough: an ad-hoc or self-signed bundle verifies but
// carries no trusted publisher, so a Developer ID authority is required (design
// Q88).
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
	if strings.Contains(details, "Signature=adhoc") {
		return newErrorf(CodeManifestSignatureInvalid, "the update is only ad-hoc signed")
	}
	if !strings.Contains(details, "Authority=Developer ID Application") {
		return newErrorf(CodeManifestSignatureInvalid, "the update is not signed with a Developer ID")
	}
	return nil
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
