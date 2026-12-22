package updater

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func newTestTx(t *testing.T, store *TransactionStore, state TxState) *Transaction {
	t.Helper()
	id, err := NewTransactionID()
	if err != nil {
		t.Fatalf("new id: %v", err)
	}
	token, err := NewToken()
	if err != nil {
		t.Fatalf("new token: %v", err)
	}
	tx := &Transaction{
		ID:             id,
		Token:          token,
		State:          state,
		CurrentVersion: "0.2.0",
		TargetVersion:  "0.3.0",
		Asset:          testAsset(),
	}
	if err := store.Create(tx); err != nil {
		t.Fatalf("create: %v", err)
	}
	return tx
}

func TestTransactionStoreRoundTrip(t *testing.T) {
	store := NewTransactionStore(t.TempDir())
	tx := newTestTx(t, store, TxPrepared)

	loaded, err := store.Load(tx.ID)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if loaded.TargetVersion != "0.3.0" || loaded.State != TxPrepared {
		t.Fatalf("unexpected transaction %+v", loaded)
	}
	if loaded.Schema != TransactionSchema {
		t.Fatalf("schema = %d", loaded.Schema)
	}

	updated, err := store.Update(tx.ID, func(t *Transaction) error {
		t.State = TxInstalling
		return nil
	})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if updated.State != TxInstalling {
		t.Fatalf("state = %q", updated.State)
	}
	latest, err := store.Latest()
	if err != nil || latest == nil || latest.ID != tx.ID {
		t.Fatalf("latest = %+v, err = %v", latest, err)
	}
}

func TestTransactionPermissionIsOwnerOnly(t *testing.T) {
	root := t.TempDir()
	store := NewTransactionStore(root)
	tx := newTestTx(t, store, TxPrepared)
	dir, err := store.Dir(tx.ID)
	if err != nil {
		t.Fatalf("dir: %v", err)
	}
	for _, path := range []string{dir, filepath.Join(dir, txFileName)} {
		info, statErr := os.Stat(path)
		if statErr != nil {
			t.Fatalf("stat %s: %v", path, statErr)
		}
		if perm := info.Mode().Perm(); perm&0o077 != 0 {
			t.Fatalf("%s has too-open permissions %o", path, perm)
		}
	}
}

func TestValidateTxID(t *testing.T) {
	valid := []string{"abc", "a-b_c-123", "0123456789abcdef"}
	for _, id := range valid {
		if err := ValidateTxID(id); err != nil {
			t.Errorf("ValidateTxID(%q) = %v", id, err)
		}
	}
	invalid := []string{"", "../escape", "a/b", "-flag", "with space", string(make([]byte, 100))}
	for _, id := range invalid {
		if err := ValidateTxID(id); err == nil {
			t.Errorf("ValidateTxID(%q) should fail", id)
		}
	}
	if _, err := NewTransactionStore(t.TempDir()).Dir("../x"); err == nil {
		t.Fatal("Dir must reject traversal ids")
	}
}

func TestTransactionLockIsExclusiveAndRecoverable(t *testing.T) {
	store := NewTransactionStore(t.TempDir())
	tx := newTestTx(t, store, TxPrepared)

	release, err := store.Lock(tx.ID)
	if err != nil {
		t.Fatalf("lock: %v", err)
	}
	if _, err := store.Lock(tx.ID); err == nil || !IsCode(err, CodeTransactionLocked) {
		t.Fatalf("expected a locked error, got %v", err)
	}
	release()
	if store.Locked(tx.ID) {
		t.Fatal("lock was not released")
	}

	// A stale lock left by a crashed process is reclaimed.
	dir, _ := store.Dir(tx.ID)
	lockPath := filepath.Join(dir, txLockName)
	writeFile(t, lockPath, []byte("999999:old"))
	old := time.Now().Add(-2 * staleLockAge)
	if err := os.Chtimes(lockPath, old, old); err != nil {
		t.Fatalf("chtimes: %v", err)
	}
	release2, err := store.Lock(tx.ID)
	if err != nil {
		t.Fatalf("expected the stale lock to be reclaimed: %v", err)
	}
	release2()
}

func TestTransactionCleanup(t *testing.T) {
	store := NewTransactionStore(t.TempDir())
	healthy := newTestTx(t, store, TxHealthy)

	failed := newTestTx(t, store, TxFailed)
	if _, err := store.Update(failed.ID, func(t *Transaction) error {
		t.CreatedAt = time.Now().Add(-8 * 24 * time.Hour).UTC().Format(time.RFC3339)
		return nil
	}); err != nil {
		t.Fatalf("age transaction: %v", err)
	}

	recent := newTestTx(t, store, TxFailed)

	locked := newTestTx(t, store, TxHealthy)
	release, err := store.Lock(locked.ID)
	if err != nil {
		t.Fatalf("lock: %v", err)
	}
	defer release()

	if err := store.Cleanup(time.Now()); err != nil {
		t.Fatalf("cleanup: %v", err)
	}

	remaining, err := store.List()
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	ids := map[string]bool{}
	for _, tx := range remaining {
		ids[tx.ID] = true
	}
	if ids[healthy.ID] {
		t.Error("healthy transactions must be cleaned up")
	}
	if ids[failed.ID] {
		t.Error("old failed transactions must be cleaned up")
	}
	if !ids[recent.ID] {
		t.Error("recent failures must be kept for diagnostics")
	}
	if !ids[locked.ID] {
		t.Error("a locked transaction must never be deleted")
	}
}

func TestTransactionStoreRejectsCorruptFiles(t *testing.T) {
	store := NewTransactionStore(t.TempDir())
	tx := newTestTx(t, store, TxPrepared)
	dir, _ := store.Dir(tx.ID)
	writeFile(t, filepath.Join(dir, txFileName), []byte("{not json"))
	if _, err := store.Load(tx.ID); err == nil || !IsCode(err, CodeTransactionInvalid) {
		t.Fatalf("expected a corrupt transaction error, got %v", err)
	}
}

func TestTransactionStateTerminal(t *testing.T) {
	terminal := []TxState{TxHealthy, TxRolledBack, TxFailed}
	for _, state := range terminal {
		if !state.IsTerminal() {
			t.Errorf("%q should be terminal", state)
		}
	}
	for _, state := range []TxState{TxPrepared, TxInstalling, TxPendingHealth, TxRollingBack, TxManual} {
		if state.IsTerminal() {
			t.Errorf("%q should not be terminal", state)
		}
	}
}

func TestValidateToken(t *testing.T) {
	token, err := NewToken()
	if err != nil {
		t.Fatalf("new token: %v", err)
	}
	if err := ValidateToken(token); err != nil {
		t.Fatalf("generated token must be valid: %v", err)
	}
	for _, bad := range []string{"", "short", strings.Repeat("Z", 64), strings.Repeat("a", 63)} {
		if err := ValidateToken(bad); err == nil {
			t.Fatalf("token %q should be rejected", bad)
		}
	}
}
