package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"ftpgo/internal/model"
)

type knownHostEntry struct {
	HostKey     string    `json:"hostKey"`
	Algorithm   string    `json:"algorithm"`
	Fingerprint string    `json:"fingerprint"`
	TrustedAt   time.Time `json:"trustedAt"`
}

// KnownHostsStore persists trusted SSH host key fingerprints for TOFU verification.
type KnownHostsStore struct {
	mu   sync.RWMutex
	path string
}

func NewKnownHostsStore(dir string) *KnownHostsStore {
	return &KnownHostsStore{path: filepath.Join(dir, "known_hosts.json")}
}

func hostKeyID(host string, port int) string {
	return fmt.Sprintf("%s:%d", host, port)
}

func (k *KnownHostsStore) readAllLocked() (map[string]knownHostEntry, error) {
	data, err := os.ReadFile(k.path)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]knownHostEntry{}, nil
	}
	if err != nil {
		return nil, err
	}
	var m map[string]knownHostEntry
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	if m == nil {
		m = map[string]knownHostEntry{}
	}
	return m, nil
}

func (k *KnownHostsStore) Check(host string, port int, algorithm, fingerprint string) (model.HostKeyStatus, error) {
	k.mu.RLock()
	defer k.mu.RUnlock()
	m, err := k.readAllLocked()
	if err != nil {
		return model.HostKeyUnknown, err
	}
	entry, ok := m[hostKeyID(host, port)]
	if !ok {
		return model.HostKeyUnknown, nil
	}
	if entry.Algorithm == algorithm && entry.Fingerprint == fingerprint {
		return model.HostKeyMatch, nil
	}
	return model.HostKeyMismatch, nil
}

func (k *KnownHostsStore) Trust(host string, port int, algorithm, fingerprint string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	m, err := k.readAllLocked()
	if err != nil {
		return err
	}
	key := hostKeyID(host, port)
	m[key] = knownHostEntry{
		HostKey:     key,
		Algorithm:   algorithm,
		Fingerprint: fingerprint,
		TrustedAt:   time.Now().UTC(),
	}
	return writeJSONAtomic(k.path, m)
}
