package updater

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// Transaction states. Every transition is persisted before it is acted on, so a
// crash, a forced quit or a power loss always leaves a state the next process can
// resume from (design Q75, Q115).
type TxState string

const (
	TxPrepared      TxState = "prepared"
	TxInstalling    TxState = "installing"
	TxPendingHealth TxState = "installed_pending_healthcheck"
	TxHealthy       TxState = "healthy"
	TxRollingBack   TxState = "rolling_back"
	TxRolledBack    TxState = "rolled_back"
	TxFailed        TxState = "failed"
	TxManual        TxState = "manual_intervention"
)

// IsTerminal reports whether no further work is expected for the state.
func (s TxState) IsTerminal() bool {
	switch s {
	case TxHealthy, TxRolledBack, TxFailed:
		return true
	}
	return false
}

// TransactionSchema is the on-disk transaction schema version.
const TransactionSchema = 1

// Transaction is the protected record shared by the app and the updater process.
type Transaction struct {
	Schema         int     `json:"schema"`
	ID             string  `json:"id"`
	Token          string  `json:"token"`
	CreatedAt      string  `json:"createdAt"`
	UpdatedAt      string  `json:"updatedAt"`
	State          TxState `json:"state"`
	CurrentVersion string  `json:"currentVersion"`
	TargetVersion  string  `json:"targetVersion"`
	Asset          Asset   `json:"asset"`
	// TargetPath is the application location the installer resolved. The updater
	// re-validates it before touching the file system.
	TargetPath string `json:"targetPath,omitempty"`
	// CallerPID is the PID of the app process that launched this update so the
	// updater waits for it to exit before swapping files.
	CallerPID int `json:"callerPid,omitempty"`
	// BackupPath is the transaction-relative name of the previous installation.
	BackupPath   string `json:"backupPath,omitempty"`
	Challenge    string `json:"challenge,omitempty"`
	Attempts     int    `json:"attempts"`
	ErrorCode    string `json:"errorCode,omitempty"`
	ErrorMessage string `json:"errorMessage,omitempty"`
}

const (
	txFileName     = "transaction.json"
	txLockName     = "lock"
	staleLockAge   = 15 * time.Minute
	failedTxRetain = 7 * 24 * time.Hour
)

// TransactionStore owns <dataDir>/updates/tx.
type TransactionStore struct {
	root string
	dir  string
}

// NewTransactionStore roots the store at <dataDir>/updates.
func NewTransactionStore(root string) *TransactionStore {
	return &TransactionStore{root: root, dir: filepath.Join(root, "tx")}
}

// Root is the update root directory.
func (s *TransactionStore) Root() string { return s.root }

// NewTransactionID returns a random, path-safe identifier.
func NewTransactionID() (string, error) {
	buf := make([]byte, 10)
	if _, err := rand.Read(buf); err != nil {
		return "", newErrorf(CodeInternal, "cannot generate a transaction id").WithCause(err)
	}
	return hex.EncodeToString(buf), nil
}

// ValidateToken enforces the one-time token format: 32 random bytes, hex encoded.
func ValidateToken(token string) error {
	if len(token) != 64 {
		return newErrorf(CodeTransactionInvalid, "transaction token has an invalid length")
	}
	for _, r := range token {
		if !(r >= '0' && r <= '9') && !(r >= 'a' && r <= 'f') {
			return newErrorf(CodeTransactionInvalid, "transaction token is not hex encoded")
		}
	}
	return nil
}

// NewToken returns a random one-time token for a transaction.
func NewToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", newErrorf(CodeInternal, "cannot generate a transaction token").WithCause(err)
	}
	return hex.EncodeToString(buf), nil
}

// Dir returns the directory for one transaction, creating it privately.
func (s *TransactionStore) Dir(id string) (string, error) {
	if err := ValidateTxID(id); err != nil {
		return "", err
	}
	dir := filepath.Join(s.dir, id)
	if !IsWithin(s.dir, dir) {
		return "", newErrorf(CodeTransactionInvalid, "transaction directory escapes the update root")
	}
	if err := ensurePrivateDir(dir); err != nil {
		return "", newErrorf(CodePermissionDenied, "cannot create the transaction directory").WithCause(err)
	}
	return dir, nil
}

// Create persists a new transaction and takes its lock.
func (s *TransactionStore) Create(tx *Transaction) error {
	if tx == nil {
		return newErrorf(CodeTransactionInvalid, "transaction is nil")
	}
	if tx.Schema == 0 {
		tx.Schema = TransactionSchema
	}
	if tx.Schema != TransactionSchema {
		return newErrorf(CodeTransactionInvalid, "unsupported transaction schema")
	}
	now := nowRFC3339(time.Now())
	if tx.CreatedAt == "" {
		tx.CreatedAt = now
	}
	tx.UpdatedAt = now
	if tx.State == "" {
		tx.State = TxPrepared
	}
	if _, err := s.Dir(tx.ID); err != nil {
		return err
	}
	return s.Save(tx)
}

// Load reads one transaction.
func (s *TransactionStore) Load(id string) (*Transaction, error) {
	dir, err := s.Dir(id)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(filepath.Join(dir, txFileName))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, newErrorf(CodeTransactionInvalid, "transaction %s does not exist", id)
		}
		return nil, newErrorf(CodeInternal, "cannot read transaction %s", id).WithCause(err)
	}
	var tx Transaction
	if err := json.Unmarshal(raw, &tx); err != nil {
		return nil, newErrorf(CodeTransactionInvalid, "transaction %s is corrupt", id).WithCause(err)
	}
	if tx.Schema != TransactionSchema {
		return nil, newErrorf(CodeTransactionInvalid, "transaction %s has an unsupported schema", id)
	}
	if tx.ID != id {
		return nil, newErrorf(CodeTransactionInvalid, "transaction %s has a mismatched id", id)
	}
	return &tx, nil
}

// Save persists a transaction with owner-only permissions.
func (s *TransactionStore) Save(tx *Transaction) error {
	if tx == nil {
		return newErrorf(CodeTransactionInvalid, "transaction is nil")
	}
	dir, err := s.Dir(tx.ID)
	if err != nil {
		return err
	}
	tx.UpdatedAt = nowRFC3339(time.Now())
	return writeJSONAtomicPrivate(filepath.Join(dir, txFileName), tx)
}

// Update loads, mutates and saves a transaction atomically enough for the single
// writer that owns it.
func (s *TransactionStore) Update(id string, mutate func(*Transaction) error) (*Transaction, error) {
	tx, err := s.Load(id)
	if err != nil {
		return nil, err
	}
	if mutate != nil {
		if err := mutate(tx); err != nil {
			return nil, err
		}
	}
	if err := s.Save(tx); err != nil {
		return nil, err
	}
	return tx, nil
}

// List returns all transactions, newest first.
func (s *TransactionStore) List() ([]*Transaction, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var out []*Transaction
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		tx, loadErr := s.Load(entry.Name())
		if loadErr != nil {
			continue
		}
		out = append(out, tx)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt > out[j].CreatedAt })
	return out, nil
}

// Latest returns the newest transaction, or nil when none exists.
func (s *TransactionStore) Latest() (*Transaction, error) {
	list, err := s.List()
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return list[0], nil
}

// Lock marks a transaction as owned by the current process. A lock left behind
// by a crashed process is reclaimed after staleLockAge.
func (s *TransactionStore) Lock(id string) (func(), error) {
	dir, err := s.Dir(id)
	if err != nil {
		return nil, err
	}
	path := filepath.Join(dir, txLockName)
	payload := fmt.Sprintf("%d:%s", os.Getpid(), nowRFC3339(time.Now()))
	for attempt := 0; attempt < 2; attempt++ {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			_, _ = f.WriteString(payload)
			_ = f.Close()
			return func() { _ = os.Remove(path) }, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, newErrorf(CodePermissionDenied, "cannot lock the transaction").WithCause(err)
		}
		info, statErr := os.Stat(path)
		if statErr == nil && time.Since(info.ModTime()) < staleLockAge {
			return nil, newErrorf(CodeTransactionLocked, "another process is already handling this update")
		}
		_ = os.Remove(path)
	}
	return nil, newErrorf(CodeTransactionLocked, "cannot acquire the transaction lock")
}

// Locked reports whether a fresh lock exists for the transaction.
func (s *TransactionStore) Locked(id string) bool {
	dir, err := s.Dir(id)
	if err != nil {
		return true
	}
	info, statErr := os.Stat(filepath.Join(dir, txLockName))
	if statErr != nil {
		return false
	}
	return time.Since(info.ModTime()) < staleLockAge
}

// Cleanup removes directories that can no longer be resumed and are older than
// failedTxRetain. Active and recent failures keep their evidence (design Q115).
func (s *TransactionStore) Cleanup(now time.Time) error {
	list, err := s.List()
	if err != nil {
		return err
	}
	for _, tx := range list {
		dir := filepath.Join(s.dir, tx.ID)
		if s.Locked(tx.ID) {
			continue
		}
		remove := false
		switch tx.State {
		case TxHealthy:
			remove = true
		case TxRolledBack, TxFailed, TxManual:
			created, parseErr := time.Parse(time.RFC3339, tx.CreatedAt)
			remove = parseErr == nil && now.Sub(created) > failedTxRetain
		}
		if remove {
			if err := os.RemoveAll(dir); err != nil {
				// Cleanup failures are logged by the caller; user data is never touched.
				continue
			}
		}
	}
	return nil
}

// RemoveDirectory deletes a transaction directory after validating its id.
func (s *TransactionStore) RemoveDirectory(id string) error {
	dir, err := s.Dir(id)
	if err != nil {
		return err
	}
	if s.Locked(id) {
		return newErrorf(CodeTransactionLocked, "the transaction is in use")
	}
	return os.RemoveAll(dir)
}
