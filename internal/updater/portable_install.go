package updater

import (
	"context"
	"os"
	"path/filepath"
	"strings"
)

// linuxOps updates portable installs only: a .tar.gz extracted over a directory
// the user can write to. Distribution packages stay manual (design Q3, Q13).
type linuxOps struct{ opts OpsOptions }

func (l *linuxOps) currentDir() (string, error) {
	if l.opts.TargetPath != "" {
		clean := filepath.Clean(l.opts.TargetPath)
		if !filepath.IsAbs(clean) || !dirExists(clean) {
			return "", newErrorf(CodeTransactionInvalid, "target path is not a valid installation directory")
		}
		if resolved, err := filepath.EvalSymlinks(clean); err == nil {
			return resolved, nil
		}
		return clean, nil
	}
	exe := l.opts.ExecutablePath
	if exe == "" {
		return "", newErrorf(CodeInstallNotSupported, "the running executable is unknown")
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return filepath.Dir(exe), nil
}

func (l *linuxOps) Probe(ctx context.Context, asset Asset, artifactPath string) (Capability, error) {
	if asset.OS != "linux" {
		return unsupportedCapability(CodeAssetMismatch, "this asset was not built for Linux"), nil
	}
	if asset.InstallMode != InstallPortable {
		return unsupportedCapability(CodeInstallNotSupported, "distribution packages must be installed manually"), nil
	}
	dir, err := l.currentDir()
	if err != nil {
		return unsupportedCapability(CodeInstallNotSupported, messageOf(err)), nil
	}
	if isSystemPath(dir) {
		return unsupportedCapability(CodeInstallNotSupported, "this is a system-wide install; update it with your package manager"), nil
	}
	if l.opts.HomeDir != "" && !IsWithin(l.opts.HomeDir, dir) {
		return unsupportedCapability(CodePermissionDenied, "the installation directory is not inside the user's home directory"), nil
	}
	if !DirWritable(filepath.Dir(dir)) || !DirWritable(dir) {
		return unsupportedCapability(CodePermissionDenied, "the installation directory is not writable by this user"), nil
	}
	return Capability{Supported: true, Mode: InstallPortable, TargetPath: dir}, nil
}

func (l *linuxOps) Stage(ctx context.Context, tx *Transaction, dir string) (StagedInstall, error) {
	target, err := l.currentDir()
	if err != nil {
		return StagedInstall{}, err
	}
	staging := filepath.Join(dir, "staging")
	if err := removePath(staging); err != nil {
		return StagedInstall{}, newErrorf(CodePermissionDenied, "cannot clear the staging directory").WithCause(err)
	}
	if err := ExtractTarGz(filepath.Join(dir, assetFinalName), staging); err != nil {
		return StagedInstall{}, err
	}
	root, err := resolvePortableRoot(staging)
	if err != nil {
		return StagedInstall{}, err
	}
	if err := verifyStagedBundle(root, true); err != nil {
		return StagedInstall{}, err
	}
	binary, err := executableIn(root)
	if err != nil {
		return StagedInstall{}, err
	}
	if !strings.HasPrefix(binary, root) {
		return StagedInstall{}, newErrorf(CodeAssetMismatch, "staged executable is outside the package")
	}
	return StagedInstall{Path: root, TargetPath: target, BackupPath: filepath.Join(dir, "backup")}, nil
}

func (l *linuxOps) Swap(ctx context.Context, tx *Transaction, dir string, staged StagedInstall) error {
	if err := swapInstallation(staged); err != nil {
		return err
	}
	tx.TargetPath = staged.TargetPath
	tx.BackupPath = staged.BackupPath
	return nil
}

func (l *linuxOps) Restore(ctx context.Context, tx *Transaction, dir string) error {
	backup := tx.BackupPath
	if backup == "" {
		backup = filepath.Join(dir, "backup")
	}
	target := tx.TargetPath
	if target == "" {
		var err error
		if target, err = l.currentDir(); err != nil {
			return err
		}
	}
	return restoreInstallation(target, backup)
}

func (l *linuxOps) Launch(ctx context.Context, tx *Transaction) (int, error) {
	return l.launch(tx)
}

func (l *linuxOps) LaunchRestored(ctx context.Context, tx *Transaction) (int, error) {
	return l.launch(tx)
}

func (l *linuxOps) launch(tx *Transaction) (int, error) {
	target := tx.TargetPath
	if target == "" {
		var err error
		if target, err = l.currentDir(); err != nil {
			return 0, err
		}
	}
	return launchInstalled(l.opts, target)
}

// resolvePortableRoot supports both wrapped portable tarballs (single top-level
// directory) and flat mygo archives where the binary sits directly at root.
func resolvePortableRoot(staging string) (string, error) {
	entries, err := os.ReadDir(staging)
	if err != nil {
		return "", newErrorf(CodeAssetMismatch, "staging directory cannot be read").WithCause(err)
	}
	var meaningful []os.DirEntry
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "__MACOSX") || entry.Name() == ".DS_Store" {
			continue
		}
		meaningful = append(meaningful, entry)
	}
	if len(meaningful) == 0 {
		return "", newErrorf(CodeAssetMismatch, "update package is empty")
	}
	if len(meaningful) == 1 && meaningful[0].IsDir() {
		return filepath.Join(staging, meaningful[0].Name()), nil
	}
	return staging, nil
}
