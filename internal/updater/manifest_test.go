package updater

import (
	"crypto/ed25519"
	"encoding/base64"
	"strings"
	"testing"
)

func TestManifestValidateAcceptsWellFormedManifest(t *testing.T) {
	m := testManifest("release-1", "0.3.0")
	if err := m.Validate(); err != nil {
		t.Fatalf("validate: %v", err)
	}
}

func TestManifestAllowsMissingPublishedAt(t *testing.T) {
	// A draft release has no publication timestamp when its manifest is built.
	m := testManifest("release-1", "0.3.0")
	m.PublishedAt = ""
	if err := m.Validate(); err != nil {
		t.Fatalf("an empty published_at must be accepted for drafts: %v", err)
	}
}

func TestManifestValidateRejects(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*Manifest)
	}{
		{"schema", func(m *Manifest) { m.Schema = 2 }},
		{"version", func(m *Manifest) { m.Version = "latest" }},
		{"baseline", func(m *Manifest) { m.BaselineVersion = "" }},
		{"published_at", func(m *Manifest) { m.PublishedAt = "2026-02-01" }},
		{"published_at_garbage", func(m *Manifest) { m.PublishedAt = "yesterday" }},
		{"release_url_host", func(m *Manifest) { m.ReleaseURL = "https://example.com/Garretqaq/ftpgo/releases/tag/v0.3.0" }},
		{"release_url_path", func(m *Manifest) { m.ReleaseURL = "https://github.com/other/repo/releases/tag/v0.3.0" }},
		{"release_url_scheme", func(m *Manifest) { m.ReleaseURL = "http://github.com/Garretqaq/ftpgo/releases/tag/v0.3.0" }},
		{"no_assets", func(m *Manifest) { m.Assets = nil }},
		{"asset_name_traversal", func(m *Manifest) {
			m.Assets[0].Name = "../evil.zip"
			m.Assets[0].DownloadURL = "https://github.com/Garretqaq/ftpgo/releases/download/v0.3.0/../evil.zip"
		}},
		{"asset_os", func(m *Manifest) { m.Assets[0].OS = "plan9" }},
		{"asset_arch", func(m *Manifest) { m.Assets[0].Arch = "riscv" }},
		{"asset_mode", func(m *Manifest) { m.Assets[0].InstallMode = "auto" }},
		{"asset_mode_format", func(m *Manifest) { m.Assets[0].Format = FormatDMG }},
		{"asset_size", func(m *Manifest) { m.Assets[0].Size = 0 }},
		{"asset_size_cap", func(m *Manifest) { m.Assets[0].Size = MaxAssetBytes + 1 }},
		{"asset_sha", func(m *Manifest) { m.Assets[0].SHA256 = strings.Repeat("Z", 64) }},
		{"asset_sha_len", func(m *Manifest) { m.Assets[0].SHA256 = "abcd" }},
		{"asset_url_host", func(m *Manifest) {
			m.Assets[0].DownloadURL = "https://evil.example.com/ftpgo-0.3.0-darwin-arm64.zip"
		}},
		{"asset_url_name", func(m *Manifest) {
			m.Assets[0].DownloadURL = "https://github.com/Garretqaq/ftpgo/releases/download/v0.3.0/other.zip"
		}},
		{"asset_id", func(m *Manifest) { m.Assets[0].GitHubAssetID = 0 }},
		{"duplicate_name", func(m *Manifest) { m.Assets = append(m.Assets, m.Assets[0]) }},
		{"duplicate_tuple", func(m *Manifest) {
			copyAsset := m.Assets[0]
			copyAsset.Name = "other-name.zip"
			copyAsset.DownloadURL = "https://github.com/Garretqaq/ftpgo/releases/download/v0.3.0/other-name.zip"
			m.Assets = append(m.Assets, copyAsset)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := testManifest("release-1", "0.3.0")
			tc.mutate(m)
			if err := m.Validate(); err == nil {
				t.Fatal("expected validation to fail")
			}
		})
	}
}

func TestSelectAssetPrefersPlatformMode(t *testing.T) {
	m := testManifest("release-1", "0.3.0")
	manual := Asset{
		Name:          "ftpgo-0.3.0-darwin-arm64.dmg",
		OS:            "darwin",
		Arch:          "arm64",
		Format:        FormatDMG,
		InstallMode:   InstallManual,
		DownloadURL:   "https://github.com/Garretqaq/ftpgo/releases/download/v0.3.0/ftpgo-0.3.0-darwin-arm64.dmg",
		GitHubAssetID: 99,
		Size:          2048,
		SHA256:        strings.Repeat("a", 64),
	}
	m.Assets = append(m.Assets, manual)
	asset, err := m.SelectAsset("darwin", "arm64")
	if err != nil {
		t.Fatalf("select: %v", err)
	}
	if asset.InstallMode != InstallAppBundle {
		t.Fatalf("expected the app bundle asset, got %q", asset.InstallMode)
	}

	// Only a manual asset on another platform falls back to it.
	if _, err := m.SelectAsset("linux", "amd64"); err == nil || !IsCode(err, CodeAssetNotFound) {
		t.Fatalf("expected not found for linux/amd64, got %v", err)
	}
}

func TestSelectAssetRejectsAmbiguity(t *testing.T) {
	m := testManifest("release-1", "0.3.0")
	second := m.Assets[0]
	second.Name = "ftpgo-0.3.0-darwin-arm64-other.zip"
	second.DownloadURL = "https://github.com/Garretqaq/ftpgo/releases/download/v0.3.0/" + second.Name
	second.GitHubAssetID = 5
	m.Assets = append(m.Assets, second)
	// Bypass duplicate detection to exercise the selection guard directly.
	_, err := m.SelectAsset("darwin", "arm64")
	if err == nil || !IsCode(err, CodeAssetMismatch) {
		t.Fatalf("expected an ambiguity error, got %v", err)
	}
}

func TestVerifySignature(t *testing.T) {
	ring, priv, keyID := testKeyPair(t)
	m := testManifest(keyID, "0.3.0")
	raw, sig := signedManifest(t, m, priv)

	if err := VerifySignature(ring, raw, string(sig)); err != nil {
		t.Fatalf("verify: %v", err)
	}
	// Tampering with any field breaks the signature.
	tampered := testManifest(keyID, "0.3.0")
	tampered.BaselineVersion = "0.2.0"
	if err := VerifySignature(ring, mustMarshal(t, tampered), string(sig)); err == nil {
		t.Fatal("expected a signature failure for a tampered manifest")
	}
	// Unknown key ids are rejected.
	otherRing, _, _ := testKeyPair(t)
	if err := VerifySignature(otherRing, raw, string(sig)); err == nil || !IsCode(err, CodeManifestSignatureInvalid) {
		t.Fatalf("expected an unknown key error, got %v", err)
	}
	// An empty trust root fails closed.
	if err := VerifySignature(KeyRing{}, raw, string(sig)); err == nil || !IsCode(err, CodeTrustRootMissing) {
		t.Fatalf("expected a missing trust root error, got %v", err)
	}
	// Malformed signatures are rejected.
	if err := VerifySignature(ring, raw, base64.StdEncoding.EncodeToString([]byte("short"))); err == nil {
		t.Fatal("expected a malformed signature error")
	}
}

func TestProductionKeyRing(t *testing.T) {
	ring, err := ProductionKeyRing()
	if err != nil {
		t.Fatalf("production key ring: %v", err)
	}
	// An empty key ring is the fail-closed default before the first release; once
	// a key is configured it must be a well-formed Ed25519 key under a known id.
	if len(ring) == 0 {
		t.Log("no production trust root configured; release builds fail closed")
		return
	}
	key, ok := ring[KeyIDProduction]
	if !ok {
		t.Fatalf("expected key id %q, got %v", KeyIDProduction, keysOf(ring))
	}
	if len(key) != ed25519.PublicKeySize {
		t.Fatalf("production key has the wrong size: %d", len(key))
	}
}

func keysOf(ring KeyRing) []string {
	out := make([]string, 0, len(ring))
	for id := range ring {
		out = append(out, id)
	}
	return out
}

func TestKeyRingRejectsBadKeys(t *testing.T) {
	if _, err := NewKeyRing(map[string]string{"k": "not base64"}); err == nil {
		t.Fatal("expected an error for invalid base64")
	}
	if _, err := NewKeyRing(map[string]string{"k": base64.StdEncoding.EncodeToString([]byte("short"))}); err == nil {
		t.Fatal("expected an error for a wrong-size key")
	}
	// Empty entries mean "no key configured" and are skipped, never trusted.
	ring, err := NewKeyRing(map[string]string{"k": ""})
	if err != nil {
		t.Fatalf("empty keys must be skipped, got %v", err)
	}
	if len(ring) != 0 {
		t.Fatalf("expected an empty ring, got %v", ring)
	}
	var pub ed25519.PublicKey
	if _, err := NewKeyRing(map[string]string{"k": base64.StdEncoding.EncodeToString(pub)}); err != nil {
		t.Fatalf("a 32-byte key is well formed, got %v", err)
	}
}
