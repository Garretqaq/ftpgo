package updater

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

// Manifest copies are stored inside the transaction so the updater can re-verify
// everything without trusting the app that spawned it (design Q74).
const (
	manifestCopyName = "manifest.json"
	manifestSigName  = "manifest.json.sig"

	// ExitTimeout bounds how long the updater waits for a failing new version to
	// exit before it refuses to overwrite files still in use (design Q114).
	ExitTimeout = 30 * time.Second
)

// RunnerDeps are the injectable seams of the updater process.
type RunnerDeps struct {
	Root            string
	Keys            KeyRing
	Ops             PlatformOps
	WaitExit        func(ctx context.Context, pid int, timeout time.Duration) bool
	Log             func(message string)
	HealthTimeout   time.Duration
	RollbackTimeout time.Duration
}

// NewRunnerDeps builds production defaults for the updater process.
func NewRunnerDeps(root string, keys KeyRing) RunnerDeps {
	return RunnerDeps{
		Root:            root,
		Keys:            keys,
		WaitExit:        waitProcessExit,
		HealthTimeout:   HealthCheckTimeout,
		RollbackTimeout: RollbackHealthCheckTimeout,
	}
}

func (d RunnerDeps) opsFor(tx *Transaction) PlatformOps {
	if d.Ops != nil {
		return d.Ops
	}
	var opts OpsOptions
	if tx != nil {
		opts.TargetPath = tx.TargetPath
	}
	return NewPlatformOps(runtime.GOOS, opts)
}

func (d RunnerDeps) waitExit() func(context.Context, int, time.Duration) bool {
	if d.WaitExit != nil {
		return d.WaitExit
	}
	return waitProcessExit
}

func (d RunnerDeps) healthTimeout() time.Duration {
	if d.HealthTimeout > 0 {
		return d.HealthTimeout
	}
	return HealthCheckTimeout
}

func (d RunnerDeps) rollbackTimeout() time.Duration {
	if d.RollbackTimeout > 0 {
		return d.RollbackTimeout
	}
	return RollbackHealthCheckTimeout
}

func (d RunnerDeps) logf(format string, args ...any) {
	if d.Log != nil {
		d.Log(fmt.Sprintf(format, args...))
	}
}

// Run drives one transaction to a terminal state. It is idempotent: calling it
// again for a finished transaction is a no-op, and a transaction interrupted by
// a crash is resumed or rolled back.
func (d RunnerDeps) Run(ctx context.Context, txID string) error {
	store := NewTransactionStore(d.Root)
	if _, err := store.Dir(txID); err != nil {
		return err
	}
	release, err := store.Lock(txID)
	if err != nil {
		return err
	}
	defer release()

	tx, err := store.Load(txID)
	if err != nil {
		return err
	}
	if tx.State.IsTerminal() {
		return nil
	}
	switch tx.State {
	case TxPendingHealth:
		return d.resumePendingHealth(ctx, store, tx)
	case TxInstalling, TxRollingBack:
		return d.rollback(ctx, store, tx, 0, newErrorf(CodeManualIntervention, "the update was interrupted; restoring the previous version"))
	case TxManual:
		msg := tx.ErrorMessage
		if msg == "" {
			msg = "the update requires manual intervention"
		}
		return newErrorf(CodeManualIntervention, "%s", msg)
	}
	return d.install(ctx, store, tx)
}

func (d RunnerDeps) install(ctx context.Context, store *TransactionStore, tx *Transaction) error {
	dir, err := store.Dir(tx.ID)
	if err != nil {
		return err
	}
	if err := verifyTransaction(dir, tx, d.Keys); err != nil {
		return d.fail(store, tx, err)
	}
	if d.Ops == nil && tx.TargetPath != "" && IsWithin(d.Root, tx.TargetPath) {
		return d.fail(store, tx, newErrorf(CodeTransactionInvalid, "target path cannot reside inside the update directory"))
	}
	ops := d.opsFor(tx)
	cap, err := ops.Probe(ctx, tx.Asset, filepath.Join(dir, assetFinalName))
	if err != nil {
		return d.fail(store, tx, err)
	}
	if !cap.Supported {
		return d.fail(store, tx, NewError(cap.ReasonCode, cap.Reason))
	}
	staged, err := ops.Stage(ctx, tx, dir)
	if err != nil {
		return d.fail(store, tx, err)
	}
	if tx.CallerPID > 0 && tx.CallerPID != os.Getpid() {
		if !d.waitExit()(ctx, tx.CallerPID, ExitTimeout) {
			return d.fail(store, tx, newErrorf(CodeBusy, "the running application did not exit in time"))
		}
	}
	tx.TargetPath = staged.TargetPath
	tx.BackupPath = staged.BackupPath
	if err := d.setState(store, tx, TxInstalling); err != nil {
		return err
	}
	if err := ops.Swap(ctx, tx, dir, staged); err != nil {
		return d.rollback(ctx, store, tx, 0, err)
	}
	challenge, err := NewChallenge()
	if err != nil {
		return d.rollback(ctx, store, tx, 0, err)
	}
	tx.Challenge = challenge
	if err := d.setState(store, tx, TxPendingHealth); err != nil {
		return err
	}
	if err := WriteHandshakeRequest(dir, HandshakeRequest{
		TransactionID: tx.ID,
		TargetVersion: tx.TargetVersion,
		Challenge:     challenge,
	}); err != nil {
		return d.rollback(ctx, store, tx, 0, err)
	}
	pid, err := ops.Launch(ctx, tx)
	if err != nil {
		return d.rollback(ctx, store, tx, 0, err)
	}
	return d.awaitHealth(ctx, store, tx, dir, pid)
}

// resumePendingHealth handles an updater restarted after the swap: either the new
// version already answered, or it is launched again and given one more chance.
func (d RunnerDeps) resumePendingHealth(ctx context.Context, store *TransactionStore, tx *Transaction) error {
	dir, err := store.Dir(tx.ID)
	if err != nil {
		return err
	}
	pid, launchErr := d.opsFor(tx).Launch(ctx, tx)
	if launchErr != nil {
		return d.rollback(ctx, store, tx, 0, launchErr)
	}
	return d.awaitHealth(ctx, store, tx, dir, pid)
}

func (d RunnerDeps) awaitHealth(ctx context.Context, store *TransactionStore, tx *Transaction, dir string, pid int) error {
	resp, err := WaitForHandshake(ctx, dir, tx.ID, tx.Challenge, tx.TargetVersion, d.healthTimeout())
	if err != nil {
		d.logf("health check failed for transaction %s: %s", tx.ID, CodeOf(err))
		return d.rollback(ctx, store, tx, pid, err)
	}
	d.logf("transaction %s reported healthy from pid %d", tx.ID, resp.PID)
	_ = os.Remove(filepath.Join(dir, handshakeRequestName))
	_ = os.Remove(filepath.Join(dir, handshakeResponseName))
	_ = removePath(tx.BackupPath)
	return d.setState(store, tx, TxHealthy)
}

// rollback restores the previous version and verifies it starts. When the failed
// process is still running the updater refuses to touch its files.
func (d RunnerDeps) rollback(ctx context.Context, store *TransactionStore, tx *Transaction, pid int, cause error) error {
	dir, dirErr := store.Dir(tx.ID)
	if dirErr != nil {
		return dirErr
	}
	tx.ErrorCode = CodeOf(cause)
	tx.ErrorMessage = messageOf(cause)
	if pid > 0 {
		if !d.waitExit()(ctx, pid, ExitTimeout) {
			tx.ErrorMessage = "the new version is still running; close it and start FtpGo again"
			if err := d.setState(store, tx, TxManual); err != nil {
				return err
			}
			// Report the failure that triggered the rollback attempt so the caller
			// exits non-zero even though the transaction is now terminal.
			return cause
		}
	}
	if err := d.setState(store, tx, TxRollingBack); err != nil {
		return err
	}
	if err := d.opsFor(tx).Restore(ctx, tx, dir); err != nil {
		tx.ErrorCode = CodeRollbackFailed
		tx.ErrorMessage = messageOf(err)
		if saveErr := d.setState(store, tx, TxManual); saveErr != nil {
			return saveErr
		}
		return err
	}
	// The restored version has to prove it starts before the rollback counts.
	// The transaction stays in TxRollingBack so the restored app answers the
	// handshake for its own version.
	if err := d.verifyRestored(ctx, store, tx, dir); err != nil {
		tx.ErrorCode = CodeManualIntervention
		tx.ErrorMessage = messageOf(err)
		if saveErr := d.setState(store, tx, TxManual); saveErr != nil {
			return saveErr
		}
		return err
	}
	if err := d.setState(store, tx, TxRolledBack); err != nil {
		return err
	}
	return cause
}

// verifyRestored relaunches the restored version and waits for its handshake so a
// rollback is never assumed to have worked.
func (d RunnerDeps) verifyRestored(ctx context.Context, store *TransactionStore, tx *Transaction, dir string) error {
	challenge, err := NewChallenge()
	if err != nil {
		return err
	}
	_ = os.Remove(filepath.Join(dir, handshakeResponseName))
	if err := WriteHandshakeRequest(dir, HandshakeRequest{
		TransactionID: tx.ID,
		TargetVersion: tx.CurrentVersion,
		Challenge:     challenge,
	}); err != nil {
		return err
	}
	pid, err := d.opsFor(tx).LaunchRestored(ctx, tx)
	if err != nil {
		return err
	}
	_, waitErr := WaitForHandshake(ctx, dir, tx.ID, challenge, tx.CurrentVersion, d.rollbackTimeout())
	if waitErr != nil {
		_ = d.waitExit()(ctx, pid, ExitTimeout)
		return waitErr
	}
	_ = os.Remove(filepath.Join(dir, handshakeRequestName))
	_ = os.Remove(filepath.Join(dir, handshakeResponseName))
	return nil
}

func (d RunnerDeps) setState(store *TransactionStore, tx *Transaction, state TxState) error {
	tx.State = state
	return store.Save(tx)
}

func (d RunnerDeps) fail(store *TransactionStore, tx *Transaction, cause error) error {
	tx.ErrorCode = CodeOf(cause)
	tx.ErrorMessage = messageOf(cause)
	d.logf("transaction %s failed: %s", tx.ID, tx.ErrorCode)
	if err := d.setState(store, tx, TxFailed); err != nil {
		return err
	}
	return cause
}

// verifyTransaction re-validates the manifest signature, the asset identity, the
// downloaded bytes and the transaction token before anything is replaced.
func verifyTransaction(dir string, tx *Transaction, keys KeyRing) error {
	if err := ValidateToken(tx.Token); err != nil {
		return err
	}
	if len(keys) == 0 {
		return newErrorf(CodeTrustRootMissing, "the updater has no signing key")
	}
	raw, err := readLimitedFile(filepath.Join(dir, manifestCopyName), MaxManifestBytes)
	if err != nil {
		return err
	}
	sig, err := readLimitedFile(filepath.Join(dir, manifestSigName), MaxManifestSigBytes)
	if err != nil {
		return err
	}
	if err := VerifySignature(keys, raw, string(sig)); err != nil {
		return err
	}
	manifest, err := ParseManifest(raw)
	if err != nil {
		return err
	}
	if manifest.Version != tx.TargetVersion {
		return newErrorf(CodeManifestInvalid, "the manifest does not describe the target version")
	}
	var declared *Asset
	for i := range manifest.Assets {
		if manifest.Assets[i].Name == tx.Asset.Name {
			declared = &manifest.Assets[i]
			break
		}
	}
	if declared == nil {
		return newErrorf(CodeAssetNotFound, "the manifest no longer lists the update asset")
	}
	if *declared != tx.Asset {
		return newErrorf(CodeAssetMismatch, "the transaction asset does not match the signed manifest")
	}
	artifact := filepath.Join(dir, assetFinalName)
	info, err := os.Stat(artifact)
	if err != nil {
		return newErrorf(CodeAssetNotFound, "the downloaded update is missing").WithCause(err)
	}
	if info.Size() != tx.Asset.Size {
		return newErrorf(CodeAssetMismatch, "the downloaded update has the wrong size")
	}
	sum, err := fileSHA256(artifact)
	if err != nil {
		return newErrorf(CodeInternal, "the downloaded update cannot be verified").WithCause(err)
	}
	if sum != tx.Asset.SHA256 {
		return newErrorf(CodeAssetHashMismatch, "the downloaded update failed its SHA-256 check")
	}
	return nil
}

// StoreManifestArtifacts copies the verified manifest and signature into the
// transaction directory. The app calls it when it creates the transaction.
func StoreManifestArtifacts(dir string, rawManifest, rawSig []byte) error {
	if len(rawManifest) == 0 || len(rawSig) == 0 {
		return newErrorf(CodeManifestInvalid, "manifest artifacts are empty")
	}
	if err := os.WriteFile(filepath.Join(dir, manifestCopyName), rawManifest, 0o600); err != nil {
		return newErrorf(CodePermissionDenied, "cannot store the update manifest").WithCause(err)
	}
	if err := os.WriteFile(filepath.Join(dir, manifestSigName), rawSig, 0o600); err != nil {
		return newErrorf(CodePermissionDenied, "cannot store the manifest signature").WithCause(err)
	}
	return nil
}
