package updater

import (
	"context"
	"strings"
)

// windowsRollbackSupported records whether the Windows installer we publish can
// demonstrably restore the previous version after a failed health check. The
// current NSIS package cannot, so automatic installation stays disabled and the
// UI offers a manual download instead (design Q87, Q15).
//
// Enable this only together with an installer that exposes a verifiable
// backup/restore step and passing Windows end-to-end tests.
const windowsRollbackSupported = false

type windowsOps struct{ opts OpsOptions }

func (w *windowsOps) Probe(ctx context.Context, asset Asset, artifactPath string) (Capability, error) {
	if asset.OS != "windows" {
		return unsupportedCapability(CodeAssetMismatch, "this asset was not built for Windows"), nil
	}
	if asset.InstallMode != InstallNSIS {
		return unsupportedCapability(CodeInstallNotSupported, "this package must be installed manually"), nil
	}
	if artifactPath != "" {
		if err := w.verifyAuthenticode(ctx, artifactPath); err != nil {
			return unsupportedCapability(CodeManifestSignatureInvalid, messageOf(err)), nil
		}
	}
	if !windowsRollbackSupported {
		return unsupportedCapability(CodeInstallNotSupported,
			"the Windows installer cannot guarantee a verified rollback yet, so the update must be installed manually"), nil
	}
	return Capability{Supported: true, Mode: InstallNSIS, TargetPath: w.opts.ExecutablePath}, nil
}

// verifyAuthenticode checks the Authenticode signature of the downloaded setup.
func (w *windowsOps) verifyAuthenticode(ctx context.Context, setupPath string) error {
	script := "(Get-AuthenticodeSignature -LiteralPath " + psQuote(setupPath) + ").Status"
	out, err := w.opts.Runner.Run(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script)
	if err != nil {
		return newErrorf(CodeManifestSignatureInvalid, "the installer signature could not be verified").WithCause(err)
	}
	if strings.TrimSpace(out) != "Valid" {
		return newErrorf(CodeManifestSignatureInvalid, "the installer is not validly signed")
	}
	return nil
}

// psQuote quotes a path for a single-quoted PowerShell string literal.
func psQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

func (w *windowsOps) Stage(context.Context, *Transaction, string) (StagedInstall, error) {
	return StagedInstall{}, newErrorf(CodeInstallNotSupported, "automatic installation is disabled on Windows")
}

func (w *windowsOps) Swap(context.Context, *Transaction, string, StagedInstall) error {
	return newErrorf(CodeInstallNotSupported, "automatic installation is disabled on Windows")
}

func (w *windowsOps) Restore(context.Context, *Transaction, string) error {
	return newErrorf(CodeInstallNotSupported, "automatic installation is disabled on Windows")
}

func (w *windowsOps) Launch(context.Context, *Transaction) (int, error) {
	return 0, newErrorf(CodeInstallNotSupported, "automatic installation is disabled on Windows")
}

func (w *windowsOps) LaunchRestored(context.Context, *Transaction) (int, error) {
	return 0, newErrorf(CodeInstallNotSupported, "automatic installation is disabled on Windows")
}
