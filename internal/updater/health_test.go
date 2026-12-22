package updater

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestHandshakeRoundTrip(t *testing.T) {
	dir := t.TempDir()
	req := HandshakeRequest{TransactionID: "abc", TargetVersion: "0.3.0", Challenge: "challenge"}
	if err := WriteHandshakeRequest(dir, req); err != nil {
		t.Fatalf("write request: %v", err)
	}
	loaded, err := ReadHandshakeRequest(dir)
	if err != nil || loaded == nil {
		t.Fatalf("read request: %v %v", loaded, err)
	}
	if loaded.Challenge != "challenge" || loaded.TargetVersion != "0.3.0" {
		t.Fatalf("unexpected request %+v", loaded)
	}
	if loaded.Schema != TransactionSchema || loaded.CreatedAt == "" {
		t.Fatalf("request is missing schema or timestamp: %+v", loaded)
	}
}

func TestWaitForHandshake(t *testing.T) {
	dir := t.TempDir()
	go func() {
		time.Sleep(20 * time.Millisecond)
		_ = WriteHandshakeResponse(dir, HandshakeResponse{
			TransactionID: "abc",
			Version:       "0.3.0",
			PID:           42,
			Challenge:     "challenge",
		})
	}()
	resp, err := WaitForHandshake(context.Background(), dir, "abc", "challenge", "0.3.0", 2*time.Second)
	if err != nil {
		t.Fatalf("wait: %v", err)
	}
	if resp.PID != 42 {
		t.Fatalf("unexpected response %+v", resp)
	}
}

func TestWaitForHandshakeRejectsWrongChallenge(t *testing.T) {
	dir := t.TempDir()
	_ = WriteHandshakeResponse(dir, HandshakeResponse{
		TransactionID: "abc",
		Version:       "0.3.0",
		Challenge:     "someone-else",
	})
	if _, err := WaitForHandshake(context.Background(), dir, "abc", "challenge", "0.3.0", time.Second); err == nil || !IsCode(err, CodeHealthcheckTimeout) {
		t.Fatalf("expected a challenge failure, got %v", err)
	}
}

func TestWaitForHandshakeRejectsWrongVersion(t *testing.T) {
	dir := t.TempDir()
	_ = WriteHandshakeResponse(dir, HandshakeResponse{
		TransactionID: "abc",
		Version:       "0.2.0",
		Challenge:     "challenge",
	})
	if _, err := WaitForHandshake(context.Background(), dir, "abc", "challenge", "0.3.0", time.Second); err == nil {
		t.Fatal("expected a version mismatch")
	}
}

func TestWaitForHandshakeTimesOut(t *testing.T) {
	dir := t.TempDir()
	start := time.Now()
	_, err := WaitForHandshake(context.Background(), dir, "abc", "challenge", "0.3.0", 60*time.Millisecond)
	if err == nil || !IsCode(err, CodeHealthcheckTimeout) {
		t.Fatalf("expected a timeout, got %v", err)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("timeout took too long: %s", elapsed)
	}
}

func TestRespondToPendingHandshake(t *testing.T) {
	root := t.TempDir()
	store := NewTransactionStore(root)
	tx := newTestTx(t, store, TxPendingHealth)
	if _, err := store.Update(tx.ID, func(t *Transaction) error {
		t.TargetVersion = "0.3.0"
		return nil
	}); err != nil {
		t.Fatalf("update: %v", err)
	}
	dir, _ := store.Dir(tx.ID)
	if err := WriteHandshakeRequest(dir, HandshakeRequest{
		TransactionID: tx.ID,
		TargetVersion: "0.3.0",
		Challenge:     "chal",
	}); err != nil {
		t.Fatalf("write request: %v", err)
	}

	// A different running version must not answer.
	answered, err := RespondToPendingHandshake(root, "0.2.0")
	if err != nil || answered != "" {
		t.Fatalf("expected no answer for 0.2.0, got %q %v", answered, err)
	}

	answered, err = RespondToPendingHandshake(root, "0.3.0")
	if err != nil || answered != tx.ID {
		t.Fatalf("expected the transaction to be answered, got %q %v", answered, err)
	}
	resp, err := ReadHandshakeResponse(dir)
	if err != nil || resp == nil {
		t.Fatalf("read response: %v %v", resp, err)
	}
	if resp.Challenge != "chal" || resp.Version != "0.3.0" {
		t.Fatalf("unexpected response %+v", resp)
	}
	if resp.PID != os.Getpid() {
		t.Fatalf("response pid = %d", resp.PID)
	}
}

func TestRespondToPendingHandshakeIgnoresOtherStates(t *testing.T) {
	root := t.TempDir()
	store := NewTransactionStore(root)
	tx := newTestTx(t, store, TxInstalling)
	dir, _ := store.Dir(tx.ID)
	_ = WriteHandshakeRequest(dir, HandshakeRequest{TransactionID: tx.ID, TargetVersion: "0.3.0", Challenge: "chal"})
	answered, err := RespondToPendingHandshake(root, "0.3.0")
	if err != nil || answered != "" {
		t.Fatalf("expected no answer, got %q %v", answered, err)
	}
	if _, err := os.Stat(filepath.Join(dir, handshakeResponseName)); err == nil {
		t.Fatal("no response file should be written")
	}
}

func TestRespondToPendingHandshakeDuringRollback(t *testing.T) {
	root := t.TempDir()
	store := NewTransactionStore(root)
	tx := newTestTx(t, store, TxRollingBack)
	if _, err := store.Update(tx.ID, func(t *Transaction) error {
		t.CurrentVersion = "0.2.0"
		t.TargetVersion = "0.3.0"
		return nil
	}); err != nil {
		t.Fatalf("update: %v", err)
	}
	dir, _ := store.Dir(tx.ID)
	if err := WriteHandshakeRequest(dir, HandshakeRequest{
		TransactionID: tx.ID,
		TargetVersion: "0.2.0",
		Challenge:     "rollback-chal",
	}); err != nil {
		t.Fatalf("write request: %v", err)
	}
	answered, err := RespondToPendingHandshake(root, "0.2.0")
	if err != nil || answered != tx.ID {
		t.Fatalf("the restored version must answer its handshake, got %q %v", answered, err)
	}
	// The new version must not answer a request meant for the restored one.
	if answered, _ := RespondToPendingHandshake(root, "0.3.0"); answered != "" {
		t.Fatalf("the new version wrongly answered: %q", answered)
	}
}
