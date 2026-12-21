package updater

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"
)

// Health handshake files. The updater writes a request with a random challenge,
// the freshly installed app answers once it is genuinely usable, and the updater
// validates the answer before declaring the update healthy (design Q76, Q113).
const (
	handshakeRequestName  = "handshake.request.json"
	handshakeResponseName = "handshake.response.json"

	// HealthCheckTimeout bounds how long the updater waits for the new version.
	HealthCheckTimeout = 60 * time.Second
	// RollbackHealthCheckTimeout bounds the wait for the restored version.
	RollbackHealthCheckTimeout = 60 * time.Second

	handshakePollInterval = 100 * time.Millisecond
)

// HandshakeRequest asks the newly started app to prove it is healthy.
type HandshakeRequest struct {
	Schema        int    `json:"schema"`
	TransactionID string `json:"transactionId"`
	TargetVersion string `json:"targetVersion"`
	Challenge     string `json:"challenge"`
	CreatedAt     string `json:"createdAt"`
}

// HandshakeResponse is written by the running app once its core services and IPC
// are ready.
type HandshakeResponse struct {
	Schema        int    `json:"schema"`
	TransactionID string `json:"transactionId"`
	Version       string `json:"version"`
	PID           int    `json:"pid"`
	Challenge     string `json:"challenge"`
	RespondedAt   string `json:"respondedAt"`
}

// NewChallenge returns a random one-time challenge.
func NewChallenge() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", newErrorf(CodeInternal, "cannot generate a health challenge").WithCause(err)
	}
	return hex.EncodeToString(buf), nil
}

// WriteHandshakeRequest writes the request inside a transaction directory.
func WriteHandshakeRequest(dir string, req HandshakeRequest) error {
	req.Schema = TransactionSchema
	if req.CreatedAt == "" {
		req.CreatedAt = nowRFC3339(time.Now())
	}
	_ = os.Remove(filepath.Join(dir, handshakeResponseName))
	return writeJSONAtomicPrivate(filepath.Join(dir, handshakeRequestName), req)
}

// ReadHandshakeRequest reads a pending request, or returns nil when there is none.
func ReadHandshakeRequest(dir string) (*HandshakeRequest, error) {
	raw, err := os.ReadFile(filepath.Join(dir, handshakeRequestName))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var req HandshakeRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return nil, err
	}
	return &req, nil
}

// WriteHandshakeResponse answers a request.
func WriteHandshakeResponse(dir string, resp HandshakeResponse) error {
	resp.Schema = TransactionSchema
	if resp.RespondedAt == "" {
		resp.RespondedAt = nowRFC3339(time.Now())
	}
	return writeJSONAtomicPrivate(filepath.Join(dir, handshakeResponseName), resp)
}

// ReadHandshakeResponse reads an answer, or returns nil when there is none.
func ReadHandshakeResponse(dir string) (*HandshakeResponse, error) {
	raw, err := os.ReadFile(filepath.Join(dir, handshakeResponseName))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var resp HandshakeResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// WaitForHandshake blocks until a matching response appears, the timeout
// expires or ctx is canceled.
func WaitForHandshake(ctx context.Context, dir, transactionID, challenge, wantVersion string, timeout time.Duration) (*HandshakeResponse, error) {
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	ticker := time.NewTicker(handshakePollInterval)
	defer ticker.Stop()
	for {
		resp, err := ReadHandshakeResponse(dir)
		if err == nil && resp != nil {
			if resp.TransactionID != transactionID || resp.Challenge != challenge {
				return nil, newErrorf(CodeHealthcheckTimeout, "the new version answered with the wrong transaction challenge")
			}
			if resp.Version != wantVersion {
				return nil, newErrorf(CodeHealthcheckTimeout, "the new version answered with an unexpected version")
			}
			return resp, nil
		}
		select {
		case <-ctx.Done():
			return nil, newErrorf(CodeCanceled, "waiting for the health handshake was canceled").WithCause(ctx.Err())
		case <-deadline.C:
			return nil, newErrorf(CodeHealthcheckTimeout, "the new version did not confirm it started")
		case <-ticker.C:
		}
	}
}

// RespondToPendingHandshake answers a pending handshake request when this process
// is the version the updater is waiting for. It returns the transaction id it
// answered, or "" when nothing was pending. It is called once the app's services
// and IPC are ready, so a positive answer means the app is actually usable.
func RespondToPendingHandshake(updateRoot, runningVersion string) (string, error) {
	txStore := NewTransactionStore(updateRoot)
	list, err := txStore.List()
	if err != nil {
		return "", err
	}
	running, parsed := ParseSemVer(runningVersion)
	for _, tx := range list {
		// A new version answers a pending-health request; the restored previous
		// version answers while a rollback is being verified.
		if tx.State != TxPendingHealth && tx.State != TxRollingBack {
			continue
		}
		dir := filepath.Join(updateRoot, "tx", tx.ID)
		req, readErr := ReadHandshakeRequest(dir)
		if readErr != nil || req == nil {
			continue
		}
		if parsed != nil {
			target, targetErr := ParseSemVer(req.TargetVersion)
			if targetErr != nil || target.Compare(running) != 0 {
				continue
			}
		} else if req.TargetVersion != runningVersion {
			continue
		}
		resp := HandshakeResponse{
			TransactionID: tx.ID,
			Version:       runningVersion,
			PID:           os.Getpid(),
			Challenge:     req.Challenge,
		}
		if err := WriteHandshakeResponse(dir, resp); err != nil {
			return "", err
		}
		return tx.ID, nil
	}
	return "", nil
}
