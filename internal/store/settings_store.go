package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"ftpgo/internal/model"
)

// DefaultUpdateCheckInterval is used when the stored value is missing or invalid.
const DefaultUpdateCheckInterval = "24h"

// minUpdateCheckInterval keeps background checks from hammering GitHub.
const minUpdateCheckInterval = 15 * time.Minute

// NormalizeUpdateInterval validates the configured interval without discarding
// unrelated settings when the value is unusable.
func NormalizeUpdateInterval(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return DefaultUpdateCheckInterval
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d < minUpdateCheckInterval {
		return DefaultUpdateCheckInterval
	}
	if d > 30*24*time.Hour {
		return "720h"
	}
	return raw
}

// UpdateCheckIntervalDuration returns the effective background check interval.
// It is the single source of truth for both the stored value and the scheduler,
// so the UI can never configure something the scheduler silently ignores.
func UpdateCheckIntervalDuration(raw string) time.Duration {
	d, err := time.ParseDuration(NormalizeUpdateInterval(raw))
	if err != nil {
		return 24 * time.Hour
	}
	return d
}

// SettingsStore persists user preferences and window geometry.
type SettingsStore struct {
	mu   sync.RWMutex
	path string
}

func NewSettingsStore(dir string) *SettingsStore {
	return &SettingsStore{path: filepath.Join(dir, "settings.json")}
}

func DefaultSettings() model.AppSettings {
	return model.AppSettings{
		Theme:                 "system",
		Language:              "zh-CN",
		MaxConcurrency:        3,
		DefaultConflictAction: model.ConflictAsk,
		ShowHiddenFiles:       false,
		KeepAliveSeconds:      30,
		UpdateCheckEnabled:    true,
		UpdateAutoDownload:    false,
		UpdateCheckInterval:   DefaultUpdateCheckInterval,
		UpdateIgnoredVersion:  "",
		WindowBounds: model.WindowBounds{
			Width:  1280,
			Height: 820,
		},
	}
}

func (s *SettingsStore) Load() (model.AppSettings, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	def := DefaultSettings()
	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return def, nil
	}
	if err != nil {
		return def, err
	}
	if err := json.Unmarshal(data, &def); err != nil {
		return DefaultSettings(), err
	}
	if def.MaxConcurrency < 1 {
		def.MaxConcurrency = 3
	} else if def.MaxConcurrency > 8 {
		def.MaxConcurrency = 8
	}
	if def.KeepAliveSeconds <= 0 {
		def.KeepAliveSeconds = 30
	}
	if def.Theme == "" {
		def.Theme = "system"
	}
	if def.Language == "" {
		def.Language = "zh-CN"
	}
	if def.DefaultConflictAction == "" {
		def.DefaultConflictAction = model.ConflictAsk
	}
	def.UpdateCheckInterval = NormalizeUpdateInterval(def.UpdateCheckInterval)
	def.UpdateIgnoredVersion = strings.TrimSpace(def.UpdateIgnoredVersion)
	def.DefaultDownloadDir = strings.TrimSpace(def.DefaultDownloadDir)
	return def, nil
}

func (s *SettingsStore) Save(cfg model.AppSettings) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if cfg.MaxConcurrency < 1 {
		cfg.MaxConcurrency = 1
	} else if cfg.MaxConcurrency > 8 {
		cfg.MaxConcurrency = 8
	}
	if cfg.KeepAliveSeconds <= 0 {
		cfg.KeepAliveSeconds = 30
	}
	cfg.DefaultDownloadDir = strings.TrimSpace(cfg.DefaultDownloadDir)
	cfg.UpdateCheckInterval = NormalizeUpdateInterval(cfg.UpdateCheckInterval)
	cfg.UpdateIgnoredVersion = strings.TrimSpace(cfg.UpdateIgnoredVersion)
	return s.savePreservingUnknown(cfg)
}

// savePreservingUnknown writes the known fields while keeping any top-level field
// this build does not know about. A newer version's setting must survive an older
// version saving the file, and a forward-compatible downgrade must not lose data
// (design Q91).
func (s *SettingsStore) savePreservingUnknown(cfg model.AppSettings) error {
	known, err := structToRawMap(cfg)
	if err != nil {
		return err
	}
	for key, raw := range s.readUnknownFields() {
		if _, exists := known[key]; !exists {
			known[key] = raw
		}
	}
	return writeJSONAtomic(s.path, known)
}

func structToRawMap(cfg model.AppSettings) (map[string]json.RawMessage, error) {
	data, err := json.Marshal(cfg)
	if err != nil {
		return nil, err
	}
	var out map[string]json.RawMessage
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// readUnknownFields returns the raw document; known keys are overwritten when the
// known settings are merged on top.
func (s *SettingsStore) readUnknownFields() map[string]json.RawMessage {
	data, err := os.ReadFile(s.path)
	if err != nil {
		return nil
	}
	var out map[string]json.RawMessage
	if err := json.Unmarshal(data, &out); err != nil {
		// A corrupt file must not block saving corrected settings.
		return nil
	}
	return out
}
