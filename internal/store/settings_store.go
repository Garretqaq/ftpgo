package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"ftpgo/internal/model"
)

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
	return writeJSONAtomic(s.path, cfg)
}
