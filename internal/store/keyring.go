package store

import (
	"errors"
	"sync"

	"github.com/zalando/go-keyring"
)

const keyringService = "run.mygo.ftpgo"

// Keyring abstracts secret storage over OS keychain or in-memory test doubles.
type Keyring interface {
	Set(key, value string) error
	Get(key string) (string, error)
	Delete(key string) error
}

// OSKeyring delegates secret persistence to the host operating system keychain.
type OSKeyring struct{}

func NewOSKeyring() *OSKeyring {
	return &OSKeyring{}
}

func (k *OSKeyring) Set(key, value string) error {
	return keyring.Set(keyringService, key, value)
}

func (k *OSKeyring) Get(key string) (string, error) {
	val, err := keyring.Get(keyringService, key)
	if errors.Is(err, keyring.ErrNotFound) {
		return "", nil
	}
	return val, err
}

func (k *OSKeyring) Delete(key string) error {
	err := keyring.Delete(keyringService, key)
	if errors.Is(err, keyring.ErrNotFound) {
		return nil
	}
	return err
}

// MemoryKeyring stores secrets in memory for deterministic tests.
type MemoryKeyring struct {
	mu   sync.RWMutex
	data map[string]string
}

func NewMemoryKeyring() *MemoryKeyring {
	return &MemoryKeyring{data: make(map[string]string)}
}

func (k *MemoryKeyring) Set(key, value string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.data[key] = value
	return nil
}

func (k *MemoryKeyring) Get(key string) (string, error) {
	k.mu.RLock()
	defer k.mu.RUnlock()
	return k.data[key], nil
}

func (k *MemoryKeyring) Delete(key string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	delete(k.data, key)
	return nil
}
