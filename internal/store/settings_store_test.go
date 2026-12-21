package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"ftpgo/internal/model"
)

func writeSettingsFile(t *testing.T, dir string, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(body), 0o600); err != nil {
		t.Fatalf("write settings: %v", err)
	}
}

func TestSettingsDefaultsForOlderFiles(t *testing.T) {
	dir := t.TempDir()
	// A pre-update settings file has none of the update fields.
	writeSettingsFile(t, dir, `{"theme":"dark","language":"en-US","maxConcurrency":5}`)
	cfg, err := NewSettingsStore(dir).Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.Theme != "dark" || cfg.MaxConcurrency != 5 {
		t.Fatalf("existing settings were not preserved: %+v", cfg)
	}
	if !cfg.UpdateCheckEnabled {
		t.Error("automatic update checks must default to enabled")
	}
	if cfg.UpdateAutoDownload {
		t.Error("automatic download must default to disabled")
	}
	if cfg.UpdateCheckInterval != DefaultUpdateCheckInterval {
		t.Errorf("interval = %q", cfg.UpdateCheckInterval)
	}
	if cfg.UpdateIgnoredVersion != "" {
		t.Errorf("ignored version = %q", cfg.UpdateIgnoredVersion)
	}
}

func TestSettingsSavePreservesUnknownFields(t *testing.T) {
	dir := t.TempDir()
	writeSettingsFile(t, dir, `{"theme":"dark","futureFlag":{"nested":true},"futureList":[1,2]}`)
	store := NewSettingsStore(dir)
	cfg, err := store.Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	cfg.UpdateIgnoredVersion = "0.3.0"
	if err := store.Save(cfg); err != nil {
		t.Fatalf("save: %v", err)
	}

	raw, err := os.ReadFile(filepath.Join(dir, "settings.json"))
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("parse: %v", err)
	}
	if _, ok := doc["futureFlag"]; !ok {
		t.Error("unknown object field was dropped")
	}
	if _, ok := doc["futureList"]; !ok {
		t.Error("unknown array field was dropped")
	}
	if _, ok := doc["updateIgnoredVersion"]; !ok {
		t.Error("updateIgnoredVersion was not written")
	}

	reloaded, err := store.Load()
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if reloaded.UpdateIgnoredVersion != "0.3.0" {
		t.Fatalf("ignored version round trip failed: %q", reloaded.UpdateIgnoredVersion)
	}
	if reloaded.Theme != "dark" {
		t.Fatalf("theme was lost: %q", reloaded.Theme)
	}
}

func TestSettingsIntervalNormalization(t *testing.T) {
	dir := t.TempDir()
	writeSettingsFile(t, dir, `{"updateCheckInterval":"30s"}`)
	store := NewSettingsStore(dir)
	cfg, err := store.Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.UpdateCheckInterval != DefaultUpdateCheckInterval {
		t.Fatalf("interval = %q, want the default for an unsafe value", cfg.UpdateCheckInterval)
	}
	cfg.UpdateCheckInterval = "6h"
	if err := store.Save(cfg); err != nil {
		t.Fatalf("save: %v", err)
	}
	if got := UpdateCheckIntervalDuration("6h"); got != 6*time.Hour {
		t.Fatalf("duration = %s", got)
	}
}

func TestSettingsSaveRepairsCorruptFile(t *testing.T) {
	dir := t.TempDir()
	writeSettingsFile(t, dir, `{not json`)
	store := NewSettingsStore(dir)
	cfg, err := store.Load()
	if err == nil {
		t.Fatal("expected the corrupt file to be reported")
	}
	if cfg.Theme != "system" {
		t.Fatalf("expected defaults, got %+v", cfg)
	}
	if err := store.Save(model.AppSettings{Theme: "light", Language: "zh-CN", MaxConcurrency: 3}); err != nil {
		t.Fatalf("save: %v", err)
	}
	fixed, err := store.Load()
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if fixed.Theme != "light" {
		t.Fatalf("settings were not repaired: %+v", fixed)
	}
}
