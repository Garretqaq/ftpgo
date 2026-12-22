package updater

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// testKeyPair returns a fresh key ring and its private key. Keys are generated
// per test so no signing material ever lives in the repository.
func testKeyPair(t *testing.T) (KeyRing, ed25519.PrivateKey, string) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	const keyID = "test-key"
	return KeyRing{keyID: pub}, priv, keyID
}

func testAsset() Asset {
	return Asset{
		Name:          "ftpgo-0.3.0-darwin-arm64.zip",
		OS:            "darwin",
		Arch:          "arm64",
		Format:        FormatZip,
		InstallMode:   InstallAppBundle,
		DownloadURL:   "https://github.com/Garretqaq/ftpgo/releases/download/v0.3.0/ftpgo-0.3.0-darwin-arm64.zip",
		GitHubAssetID: 4242,
		Size:          1024,
		SHA256:        "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
	}
}

func testManifest(keyID, version string) *Manifest {
	asset := testAsset()
	asset.Name = "ftpgo-" + version + "-darwin-arm64.zip"
	asset.DownloadURL = "https://github.com/Garretqaq/ftpgo/releases/download/v" + version + "/" + asset.Name
	return &Manifest{
		Schema:          ManifestSchema,
		KeyID:           keyID,
		Version:         version,
		PublishedAt:     "2026-02-01T12:00:00Z",
		ReleaseURL:      "https://github.com/Garretqaq/ftpgo/releases/tag/v" + version,
		ReleaseNotesURL: "https://github.com/Garretqaq/ftpgo/releases/tag/v" + version,
		BaselineVersion: "0.3.0",
		Assets:          []Asset{asset},
	}
}

func mustMarshal(t *testing.T, v any) []byte {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return raw
}

// signedManifest returns the manifest bytes and the detached signature for them.
func signedManifest(t *testing.T, m *Manifest, priv ed25519.PrivateKey) ([]byte, []byte) {
	t.Helper()
	raw := mustMarshal(t, m)
	canonical, err := CanonicalizeRawJSON(raw)
	if err != nil {
		t.Fatalf("canonicalize: %v", err)
	}
	sig := ed25519.Sign(priv, canonical)
	return raw, []byte(EncodeSignature(sig))
}

func writeFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

// zipDir writes baseDir/entry as a single top-level archive entry.
func zipDir(zipPath, baseDir, entry string) error {
	f, err := os.Create(zipPath)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	zw := zip.NewWriter(f)
	root := filepath.Join(baseDir, entry)
	err = filepath.Walk(root, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(baseDir, path)
		if err != nil {
			return err
		}
		name := filepath.ToSlash(rel)
		if info.IsDir() {
			header := &zip.FileHeader{Name: name + "/", Method: zip.Deflate}
			header.SetMode(0o755 | os.ModeDir)
			_, err := zw.CreateHeader(header)
			return err
		}
		dir := filepath.Dir(name)
		if dir != "." {
			dirHeader := &zip.FileHeader{Name: dir + "/", Method: zip.Deflate}
			dirHeader.SetMode(0o755 | os.ModeDir)
			if _, err := zw.CreateHeader(dirHeader); err != nil {
				return err
			}
		}
		header := &zip.FileHeader{Name: name, Method: zip.Deflate}
		header.SetMode(info.Mode().Perm())
		w, err := zw.CreateHeader(header)
		if err != nil {
			return err
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		_, err = w.Write(raw)
		return err
	})
	if err != nil {
		_ = zw.Close()
		return err
	}
	return zw.Close()
}

// tarGzDir archives srcDir as a single top-level directory named rootName.
func tarGzDir(tarPath, rootName, srcDir string) error {
	f, err := os.Create(tarPath)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	err = filepath.Walk(srcDir, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(srcDir, path)
		if err != nil {
			return err
		}
		name := rootName
		if rel == "." {
			if rootName == "" {
				return nil
			}
		} else if rootName == "" {
			name = filepath.ToSlash(rel)
		} else {
			name = rootName + "/" + filepath.ToSlash(rel)
		}
		if info.IsDir() {
			if err := tw.WriteHeader(&tar.Header{Name: name + "/", Mode: 0o755, Typeflag: tar.TypeDir}); err != nil {
				return err
			}
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		header := &tar.Header{Name: name, Mode: int64(info.Mode().Perm()), Size: int64(len(raw)), Typeflag: tar.TypeReg}
		if err := tw.WriteHeader(header); err != nil {
			return err
		}
		_, err = tw.Write(raw)
		return err
	})
	if err != nil {
		_ = tw.Close()
		_ = gz.Close()
		return err
	}
	if err := tw.Close(); err != nil {
		_ = gz.Close()
		return err
	}
	return gz.Close()
}
