package updater

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// fakeOps is a scripted PlatformOps used to test the updater state machine
// without touching a real application directory.
type fakeOps struct {
	root string

	capability       Capability
	probeErr         error
	stageErr         error
	swapErr          error
	restoreErr       error
	launchErr        error
	restoreLaunchErr error

	answerHealth  bool
	answerRestore bool
	newPID        int
	waitsExit     bool

	stages     int
	swaps      int
	restores   int
	launches   int
	relaunches int
}

func (f *fakeOps) Probe(context.Context, Asset, string) (Capability, error) {
	if f.probeErr != nil {
		return Capability{}, f.probeErr
	}
	if f.capability == (Capability{}) {
		return Capability{Supported: true, Mode: InstallAppBundle, TargetPath: "/tmp/FtpGo.app"}, nil
	}
	return f.capability, nil
}

func (f *fakeOps) Stage(ctx context.Context, tx *Transaction, dir string) (StagedInstall, error) {
	f.stages++
	if f.stageErr != nil {
		return StagedInstall{}, f.stageErr
	}
	staged := filepath.Join(dir, "staged.app")
	if err := os.MkdirAll(staged, 0o755); err != nil {
		return StagedInstall{}, err
	}
	return StagedInstall{Path: staged, TargetPath: "/tmp/FtpGo.app", BackupPath: filepath.Join(dir, "backup")}, nil
}

func (f *fakeOps) Swap(ctx context.Context, tx *Transaction, dir string, staged StagedInstall) error {
	f.swaps++
	if f.swapErr != nil {
		return f.swapErr
	}
	if err := os.MkdirAll(staged.BackupPath, 0o700); err != nil {
		return err
	}
	tx.TargetPath = staged.TargetPath
	tx.BackupPath = staged.BackupPath
	return os.RemoveAll(staged.Path)
}

func (f *fakeOps) Restore(ctx context.Context, tx *Transaction, dir string) error {
	f.restores++
	return f.restoreErr
}

func (f *fakeOps) Launch(ctx context.Context, tx *Transaction) (int, error) {
	f.launches++
	if f.launchErr != nil {
		return 0, f.launchErr
	}
	if f.answerHealth {
		f.answer(tx)
	}
	if f.newPID == 0 {
		return 1234, nil
	}
	return f.newPID, nil
}

func (f *fakeOps) LaunchRestored(ctx context.Context, tx *Transaction) (int, error) {
	f.relaunches++
	if f.restoreLaunchErr != nil {
		return 0, f.restoreLaunchErr
	}
	if f.answerRestore {
		f.answer(tx)
	}
	return 5678, nil
}

func (f *fakeOps) answer(tx *Transaction) {
	dir := filepath.Join(f.root, "tx", tx.ID)
	req, err := ReadHandshakeRequest(dir)
	if err != nil || req == nil {
		return
	}
	_ = WriteHandshakeResponse(dir, HandshakeResponse{
		TransactionID: tx.ID,
		Version:       req.TargetVersion,
		PID:           4242,
		Challenge:     req.Challenge,
	})
}

// prepareRunnableTx builds a transaction with a signed manifest and a verified
// asset, ready for RunnerDeps.Run.
func prepareRunnableTx(t *testing.T, root string, keyID string, priv ed25519.PrivateKey) (*Transaction, *TransactionStore) {
	t.Helper()
	store := NewTransactionStore(root)
	id, err := NewTransactionID()
	if err != nil {
		t.Fatalf("id: %v", err)
	}
	token, err := NewToken()
	if err != nil {
		t.Fatalf("token: %v", err)
	}
	dir, err := store.Dir(id)
	if err != nil {
		t.Fatalf("dir: %v", err)
	}
	payload := []byte("verified-update-bytes")
	sum := sha256.Sum256(payload)
	asset := testAsset()
	asset.Size = int64(len(payload))
	asset.SHA256 = hex.EncodeToString(sum[:])
	writeFile(t, filepath.Join(dir, assetFinalName), payload)

	m := testManifest(keyID, "0.3.0")
	m.Assets = []Asset{asset}
	raw, sig := signedManifest(t, m, priv)
	if err := StoreManifestArtifacts(dir, raw, sig); err != nil {
		t.Fatalf("store manifest: %v", err)
	}

	tx := &Transaction{
		ID:             id,
		Token:          token,
		State:          TxPrepared,
		CurrentVersion: "0.2.0",
		TargetVersion:  "0.3.0",
		Asset:          asset,
	}
	if err := store.Create(tx); err != nil {
		t.Fatalf("create: %v", err)
	}
	return tx, store
}

func runnerDeps(root string, ring KeyRing, ops PlatformOps) RunnerDeps {
	return RunnerDeps{
		Root:            root,
		Keys:            ring,
		Ops:             ops,
		WaitExit:        func(context.Context, int, time.Duration) bool { return true },
		HealthTimeout:   50 * time.Millisecond,
		RollbackTimeout: 50 * time.Millisecond,
	}
}

func TestRunnerInstallsAndConfirmsHealth(t *testing.T) {
	root := t.TempDir()
	ring, priv, keyID := testKeyPair(t)
	tx, store := prepareRunnableTx(t, root, keyID, priv)
	ops := &fakeOps{root: root, answerHealth: true}

	if err := runnerDeps(root, ring, ops).Run(context.Background(), tx.ID); err != nil {
		t.Fatalf("run: %v", err)
	}
	final, err := store.Load(tx.ID)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if final.State != TxHealthy {
		t.Fatalf("state = %q, want healthy", final.State)
	}
	if final.BackupPath != "" && fileExists(final.BackupPath) {
		t.Fatal("the backup must be removed after a healthy update")
	}
	if ops.stages != 1 || ops.swaps != 1 || ops.launches != 1 {
		t.Fatalf("unexpected ops %+v", ops)
	}

	// Running the same transaction again is a no-op (idempotent recovery).
	if err := runnerDeps(root, ring, ops).Run(context.Background(), tx.ID); err != nil {
		t.Fatalf("second run: %v", err)
	}
	if ops.stages != 1 {
		t.Fatal("a finished transaction must not be installed twice")
	}
}

func TestRunnerRollsBackWhenHealthFails(t *testing.T) {
	root := t.TempDir()
	ring, priv, keyID := testKeyPair(t)
	tx, store := prepareRunnableTx(t, root, keyID, priv)
	ops := &fakeOps{root: root, answerHealth: false, answerRestore: true}

	err := runnerDeps(root, ring, ops).Run(context.Background(), tx.ID)
	if err == nil || !IsCode(err, CodeHealthcheckTimeout) {
		t.Fatalf("expected a health check timeout, got %v", err)
	}
	final, _ := store.Load(tx.ID)
	if final.State != TxRolledBack {
		t.Fatalf("state = %q, want rolled_back", final.State)
	}
	if ops.restores != 1 || ops.relaunches != 1 {
		t.Fatalf("rollback did not run: %+v", ops)
	}
	if final.ErrorCode != CodeHealthcheckTimeout {
		t.Fatalf("error code = %q", final.ErrorCode)
	}
}

func TestRunnerRefusesRollbackWhileTheNewVersionRuns(t *testing.T) {
	root := t.TempDir()
	ring, priv, keyID := testKeyPair(t)
	tx, store := prepareRunnableTx(t, root, keyID, priv)
	ops := &fakeOps{root: root, answerHealth: false, newPID: 999}

	deps := runnerDeps(root, ring, ops)
	deps.WaitExit = func(context.Context, int, time.Duration) bool { return false }
	if err := deps.Run(context.Background(), tx.ID); err == nil {
		t.Fatal("expected the run to fail")
	}
	final, _ := store.Load(tx.ID)
	if final.State != TxManual {
		t.Fatalf("state = %q, want manual_intervention", final.State)
	}
	if ops.restores != 0 {
		t.Fatal("files must not be restored while the process is still running")
	}
}

func TestRunnerReportsRollbackFailure(t *testing.T) {
	root := t.TempDir()
	ring, priv, keyID := testKeyPair(t)
	tx, store := prepareRunnableTx(t, root, keyID, priv)
	ops := &fakeOps{root: root, answerHealth: false, restoreErr: newErrorf(CodeRollbackFailed, "restore failed")}

	_ = runnerDeps(root, ring, ops).Run(context.Background(), tx.ID)
	final, _ := store.Load(tx.ID)
	if final.State != TxManual {
		t.Fatalf("state = %q, want manual_intervention", final.State)
	}
	if final.ErrorCode != CodeRollbackFailed {
		t.Fatalf("error code = %q", final.ErrorCode)
	}
}

func TestRunnerVerifiesArtifactsBeforeInstalling(t *testing.T) {
	root := t.TempDir()
	ring, priv, keyID := testKeyPair(t)
	tx, store := prepareRunnableTx(t, root, keyID, priv)
	dir, _ := store.Dir(tx.ID)
	// Corrupt the downloaded asset after the transaction was prepared.
	writeFile(t, filepath.Join(dir, assetFinalName), []byte("tampered"))
	ops := &fakeOps{root: root, answerHealth: true}

	err := runnerDeps(root, ring, ops).Run(context.Background(), tx.ID)
	if err == nil || !IsCode(err, CodeAssetMismatch) {
		t.Fatalf("expected a mismatch, got %v", err)
	}
	final, _ := store.Load(tx.ID)
	if final.State != TxFailed {
		t.Fatalf("state = %q, want failed", final.State)
	}
	if ops.stages != 0 || ops.swaps != 0 {
		t.Fatal("nothing may be installed when the artifact is invalid")
	}
}

func TestRunnerRejectsTamperedManifestAndMissingKeys(t *testing.T) {
	root := t.TempDir()
	ring, priv, keyID := testKeyPair(t)
	tx, store := prepareRunnableTx(t, root, keyID, priv)
	dir, _ := store.Dir(tx.ID)
	writeFile(t, filepath.Join(dir, manifestSigName), []byte(EncodeSignature(make([]byte, 64))))
	ops := &fakeOps{root: root, answerHealth: true}
	err := runnerDeps(root, ring, ops).Run(context.Background(), tx.ID)
	if err == nil || !IsCode(err, CodeManifestSignatureInvalid) {
		t.Fatalf("expected a signature failure, got %v", err)
	}

	root2 := t.TempDir()
	tx2, store2 := prepareRunnableTx(t, root2, keyID, priv)
	err = runnerDeps(root2, KeyRing{}, &fakeOps{root: root2, answerHealth: true}).Run(context.Background(), tx2.ID)
	if err == nil || !IsCode(err, CodeTrustRootMissing) {
		t.Fatalf("expected a missing trust root failure, got %v", err)
	}
	final, _ := store2.Load(tx2.ID)
	if final.State != TxFailed {
		t.Fatalf("state = %q, want failed", final.State)
	}
}

func TestRunnerRequiresProbeSupport(t *testing.T) {
	root := t.TempDir()
	ring, priv, keyID := testKeyPair(t)
	tx, store := prepareRunnableTx(t, root, keyID, priv)
	ops := &fakeOps{root: root, capability: Capability{Supported: false, ReasonCode: CodeInstallNotSupported, Reason: "manual only"}}
	err := runnerDeps(root, ring, ops).Run(context.Background(), tx.ID)
	if err == nil || !IsCode(err, CodeInstallNotSupported) {
		t.Fatalf("expected a not-supported failure, got %v", err)
	}
	final, _ := store.Load(tx.ID)
	if final.State != TxFailed {
		t.Fatalf("state = %q, want failed", final.State)
	}
}

func TestRunnerRollsBackWhenLaunchFails(t *testing.T) {
	root := t.TempDir()
	ring, priv, keyID := testKeyPair(t)
	tx, store := prepareRunnableTx(t, root, keyID, priv)
	ops := &fakeOps{root: root, launchErr: newErrorf(CodeInstallNotSupported, "cannot start"), answerRestore: true}
	_ = runnerDeps(root, ring, ops).Run(context.Background(), tx.ID)
	final, _ := store.Load(tx.ID)
	if final.State != TxRolledBack {
		t.Fatalf("state = %q, want rolled_back", final.State)
	}
}

func TestRunnerManualWhenRestoredVersionDoesNotStart(t *testing.T) {
	root := t.TempDir()
	ring, priv, keyID := testKeyPair(t)
	tx, store := prepareRunnableTx(t, root, keyID, priv)
	ops := &fakeOps{root: root, answerHealth: false, answerRestore: false}
	_ = runnerDeps(root, ring, ops).Run(context.Background(), tx.ID)
	final, _ := store.Load(tx.ID)
	if final.State != TxManual {
		t.Fatalf("state = %q, want manual_intervention", final.State)
	}
}

func TestRunnerResumesPendingHealthTransaction(t *testing.T) {
	root := t.TempDir()
	ring, priv, keyID := testKeyPair(t)
	tx, store := prepareRunnableTx(t, root, keyID, priv)
	if _, err := store.Update(tx.ID, func(t *Transaction) error {
		t.State = TxPendingHealth
		t.Challenge = "chal"
		return nil
	}); err != nil {
		t.Fatalf("update: %v", err)
	}
	dir, _ := store.Dir(tx.ID)
	_ = WriteHandshakeRequest(dir, HandshakeRequest{TransactionID: tx.ID, TargetVersion: "0.3.0", Challenge: "chal"})

	ops := &fakeOps{root: root, answerHealth: true}
	if err := runnerDeps(root, ring, ops).Run(context.Background(), tx.ID); err != nil {
		t.Fatalf("run: %v", err)
	}
	final, _ := store.Load(tx.ID)
	if final.State != TxHealthy {
		t.Fatalf("state = %q, want healthy", final.State)
	}
	if ops.stages != 0 || ops.swaps != 0 {
		t.Fatal("a pending-health transaction must not be swapped again")
	}
}

func TestRunnerRecoversInterruptedInstall(t *testing.T) {
	root := t.TempDir()
	ring, priv, keyID := testKeyPair(t)
	tx, store := prepareRunnableTx(t, root, keyID, priv)
	if _, err := store.Update(tx.ID, func(t *Transaction) error {
		t.State = TxInstalling
		t.BackupPath = filepath.Join(root, "tx", t.ID, "backup")
		return nil
	}); err != nil {
		t.Fatalf("update: %v", err)
	}
	ops := &fakeOps{root: root, answerRestore: true}
	_ = runnerDeps(root, ring, ops).Run(context.Background(), tx.ID)
	final, _ := store.Load(tx.ID)
	if final.State != TxRolledBack {
		t.Fatalf("state = %q, want rolled_back", final.State)
	}
	if ops.swaps != 0 {
		t.Fatal("an interrupted install must not swap again")
	}
}

func TestRunnerLockPreventsConcurrentInstall(t *testing.T) {
	root := t.TempDir()
	ring, priv, keyID := testKeyPair(t)
	tx, store := prepareRunnableTx(t, root, keyID, priv)
	release, err := store.Lock(tx.ID)
	if err != nil {
		t.Fatalf("lock: %v", err)
	}
	defer release()
	ops := &fakeOps{root: root, answerHealth: true}
	err = runnerDeps(root, ring, ops).Run(context.Background(), tx.ID)
	if err == nil || !IsCode(err, CodeTransactionLocked) {
		t.Fatalf("expected a lock error, got %v", err)
	}
	if ops.swaps != 0 {
		t.Fatal("a locked transaction must not be installed")
	}
}

func TestRunnerWaitsForCallerPIDBeforeSwap(t *testing.T) {
	root := t.TempDir()
	ring, priv, keyID := testKeyPair(t)
	tx, store := prepareRunnableTx(t, root, keyID, priv)
	if _, err := store.Update(tx.ID, func(t *Transaction) error {
		t.CallerPID = 99999
		return nil
	}); err != nil {
		t.Fatalf("update: %v", err)
	}

	t.Run("proceeds once caller exits", func(t *testing.T) {
		ops := &fakeOps{root: root, answerHealth: true}
		deps := runnerDeps(root, ring, ops)
		waitedPID := 0
		deps.WaitExit = func(_ context.Context, pid int, _ time.Duration) bool {
			waitedPID = pid
			return true
		}
		if err := deps.Run(context.Background(), tx.ID); err != nil {
			t.Fatalf("run: %v", err)
		}
		if waitedPID != 99999 {
			t.Fatalf("waited pid = %d, want 99999", waitedPID)
		}
		if ops.swaps != 1 {
			t.Fatalf("swaps = %d, want 1", ops.swaps)
		}
	})

	t.Run("fails cleanly when caller stays alive", func(t *testing.T) {
		tx2, store2 := prepareRunnableTx(t, root, keyID, priv)
		if _, err := store2.Update(tx2.ID, func(t *Transaction) error {
			t.CallerPID = 99998
			return nil
		}); err != nil {
			t.Fatalf("update: %v", err)
		}
		ops := &fakeOps{root: root, answerHealth: true}
		deps := runnerDeps(root, ring, ops)
		deps.WaitExit = func(context.Context, int, time.Duration) bool { return false }
		err := deps.Run(context.Background(), tx2.ID)
		if err == nil || !IsCode(err, CodeBusy) {
			t.Fatalf("expected busy error, got %v", err)
		}
		if ops.swaps != 0 {
			t.Fatal("must not swap while caller process is still alive")
		}
		final, _ := store2.Load(tx2.ID)
		if final.State != TxFailed || final.ErrorCode != CodeBusy {
			t.Fatalf("unexpected final state %+v", final)
		}
	})
}

func TestRunnerRefusesToReinstallManualTransaction(t *testing.T) {
	root := t.TempDir()
	ring, priv, keyID := testKeyPair(t)
	tx, store := prepareRunnableTx(t, root, keyID, priv)
	if _, err := store.Update(tx.ID, func(t *Transaction) error {
		t.State = TxManual
		t.ErrorMessage = "needs manual reinstall"
		return nil
	}); err != nil {
		t.Fatalf("update: %v", err)
	}
	ops := &fakeOps{root: root, answerHealth: true}
	err := runnerDeps(root, ring, ops).Run(context.Background(), tx.ID)
	if err == nil || !IsCode(err, CodeManualIntervention) {
		t.Fatalf("expected manual intervention error, got %v", err)
	}
	if ops.stages != 0 || ops.swaps != 0 {
		t.Fatal("manual transaction must not be re-installed")
	}
}
