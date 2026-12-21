package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// allowTestServer makes the downloader accept the local httptest origin.
func allowTestServer(t *testing.T) {
	t.Helper()
	previous := validateDownloadURL
	validateDownloadURL = func(string) error { return nil }
	previousBelongs := assetBelongsToRelease
	assetBelongsToRelease = func(string, string) bool { return true }
	previousManifest := manifestAssetURLValidator
	manifestAssetURLValidator = func(raw, name string) error {
		if raw == "" {
			return newErrorf(CodeManifestInvalid, "empty URL")
		}
		return nil
	}
	t.Cleanup(func() {
		validateDownloadURL = previous
		manifestAssetURLValidator = previousManifest
		assetBelongsToRelease = previousBelongs
	})
}

func downloadAssetServer(t *testing.T, payload []byte) (*httptest.Server, Asset) {
	t.Helper()
	sum := sha256.Sum256(payload)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"v1"`)
		rangeHeader := r.Header.Get("Range")
		if rangeHeader == "" {
			w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
			_, _ = w.Write(payload)
			return
		}
		start := 0
		if _, err := fmt.Sscanf(rangeHeader, "bytes=%d-", &start); err != nil || start >= len(payload) {
			w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
			return
		}
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, len(payload)-1, len(payload)))
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(payload[start:])
	}))
	t.Cleanup(server.Close)
	asset := testAsset()
	asset.Name = "update.zip"
	asset.DownloadURL = server.URL + "/update.zip"
	asset.Size = int64(len(payload))
	asset.SHA256 = hex.EncodeToString(sum[:])
	return server, asset
}

func TestDownloadWritesVerifiedAsset(t *testing.T) {
	allowTestServer(t)
	payload := []byte(strings.Repeat("ftpgo-update-", 512))
	_, asset := downloadAssetServer(t, payload)
	dir := t.TempDir()

	var lastProgress int64
	result, err := Download(context.Background(), DownloadRequest{
		Dir:   dir,
		Asset: asset,
		Progress: func(downloaded, total int64) {
			if total != asset.Size {
				t.Fatalf("progress total = %d, want %d", total, asset.Size)
			}
			lastProgress = downloaded
		},
	})
	if err != nil {
		t.Fatalf("download: %v", err)
	}
	if !result.Completed || result.Bytes != asset.Size {
		t.Fatalf("unexpected result %+v", result)
	}
	if lastProgress != asset.Size {
		t.Fatalf("final progress = %d, want %d", lastProgress, asset.Size)
	}
	if _, err := os.Stat(filepath.Join(dir, assetFinalName)); err != nil {
		t.Fatalf("final asset missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, assetPartName)); err == nil {
		t.Fatal("partial file should be gone after verification")
	}

	// Repeating the download reuses the verified file instead of downloading again.
	again, err := Download(context.Background(), DownloadRequest{Dir: dir, Asset: asset})
	if err != nil {
		t.Fatalf("second download: %v", err)
	}
	if !again.Completed {
		t.Fatal("second download should report a completed asset")
	}
}

func TestDownloadResumesPartialFile(t *testing.T) {
	allowTestServer(t)
	payload := []byte(strings.Repeat("0123456789", 400))
	sum := sha256.Sum256(payload)
	sawRange := ""
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawRange = r.Header.Get("Range")
		w.Header().Set("ETag", `"v1"`)
		start := 0
		if sawRange != "" {
			_, _ = fmt.Sscanf(sawRange, "bytes=%d-", &start)
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, len(payload)-1, len(payload)))
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(payload[start:])
			return
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
		_, _ = w.Write(payload)
	}))
	defer server.Close()

	asset := testAsset()
	asset.Name = "update.zip"
	asset.DownloadURL = server.URL + "/update.zip"
	asset.Size = int64(len(payload))
	asset.SHA256 = hex.EncodeToString(sum[:])

	dir := t.TempDir()
	split := int64(1000)
	part, err := os.OpenFile(filepath.Join(dir, assetPartName), os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatalf("create partial: %v", err)
	}
	if _, err := part.Write(payload[:split]); err != nil {
		t.Fatalf("write partial: %v", err)
	}
	_ = part.Close()
	metaRaw, _ := json.Marshal(partMeta{AssetID: asset.GitHubAssetID, URL: asset.DownloadURL, Size: asset.Size, ETag: `"v1"`})
	writeFile(t, filepath.Join(dir, assetMetaName), metaRaw)

	result, err := Download(context.Background(), DownloadRequest{Dir: dir, Asset: asset})
	if err != nil {
		t.Fatalf("resume: %v", err)
	}
	if sawRange != "bytes=1000-" {
		t.Fatalf("expected a ranged request, got %q", sawRange)
	}
	if !result.Resumed {
		t.Fatal("expected the result to be marked as resumed")
	}
	final, err := os.ReadFile(filepath.Join(dir, assetFinalName))
	if err != nil {
		t.Fatalf("read final: %v", err)
	}
	if string(final) != string(payload) {
		t.Fatal("resumed file does not match the payload")
	}
}

func TestDownloadRestartsWhenAssetIdentityChanges(t *testing.T) {
	allowTestServer(t)
	payload := []byte(strings.Repeat("abcdef", 300))
	_, asset := downloadAssetServer(t, payload)
	dir := t.TempDir()

	part, err := os.OpenFile(filepath.Join(dir, assetPartName), os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatalf("create partial: %v", err)
	}
	if _, err := part.Write([]byte("stale-bytes")); err != nil {
		t.Fatalf("write partial: %v", err)
	}
	_ = part.Close()
	// A meta file that describes a different release asset must be discarded.
	meta, _ := json.Marshal(partMeta{AssetID: asset.GitHubAssetID + 1, URL: asset.DownloadURL, Size: asset.Size})
	writeFile(t, filepath.Join(dir, assetMetaName), meta)

	if _, err := Download(context.Background(), DownloadRequest{Dir: dir, Asset: asset}); err != nil {
		t.Fatalf("download: %v", err)
	}
	final, err := os.ReadFile(filepath.Join(dir, assetFinalName))
	if err != nil {
		t.Fatalf("read final: %v", err)
	}
	if string(final) != string(payload) {
		t.Fatal("stale partial bytes leaked into the final asset")
	}
}

func TestDownloadRejectsHashMismatch(t *testing.T) {
	allowTestServer(t)
	payload := []byte("contents")
	_, asset := downloadAssetServer(t, payload)
	asset.SHA256 = strings.Repeat("0", 64)
	dir := t.TempDir()
	_, err := Download(context.Background(), DownloadRequest{Dir: dir, Asset: asset})
	if err == nil || !IsCode(err, CodeAssetHashMismatch) {
		t.Fatalf("expected a hash mismatch, got %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(dir, assetPartName)); statErr == nil {
		t.Fatal("a corrupted download must be removed")
	}
}

func TestDownloadKeepsPartialFileOnCancel(t *testing.T) {
	allowTestServer(t)
	payload := []byte(strings.Repeat("x", 1024))
	block := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(payload[:100])
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
		<-block
	}))
	defer server.Close()
	defer close(block)
	asset := testAsset()
	asset.DownloadURL = server.URL + "/update.zip"
	asset.Size = int64(len(payload))
	sum := sha256.Sum256(payload)
	asset.SHA256 = hex.EncodeToString(sum[:])

	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		<-time.After(50 * time.Millisecond)
		cancel()
	}()
	if _, err := Download(ctx, DownloadRequest{Dir: dir, Asset: asset}); err == nil || !IsCode(err, CodeCanceled) {
		t.Fatalf("expected a canceled download, got %v", err)
	}
	if info, err := os.Stat(filepath.Join(dir, assetPartName)); err != nil || info.Size() == 0 {
		t.Fatalf("partial data must be kept for resume: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, assetMetaName)); err != nil {
		t.Fatalf("resume metadata must be kept: %v", err)
	}
}

func TestDownloadChecksFreeSpace(t *testing.T) {
	allowTestServer(t)
	payload := []byte("small")
	_, asset := downloadAssetServer(t, payload)
	dir := t.TempDir()
	_, err := Download(context.Background(), DownloadRequest{
		Dir:       dir,
		Asset:     asset,
		FreeSpace: func(string) (int64, error) { return 0, nil },
	})
	if err == nil || !IsCode(err, CodeDiskSpaceInsufficient) {
		t.Fatalf("expected a disk space error, got %v", err)
	}
}

func TestDownloadRejectsUntrustedURLAndOversizedAsset(t *testing.T) {
	asset := testAsset()
	asset.DownloadURL = "https://example.com/update.zip"
	if _, err := Download(context.Background(), DownloadRequest{Dir: t.TempDir(), Asset: asset}); err == nil || !IsCode(err, CodeAssetMismatch) {
		t.Fatalf("expected an untrusted URL error, got %v", err)
	}
	asset = testAsset()
	asset.Size = MaxAssetBytes + 1
	if _, err := Download(context.Background(), DownloadRequest{Dir: t.TempDir(), Asset: asset}); err == nil || !IsCode(err, CodeResourceLimit) {
		t.Fatalf("expected a resource limit error, got %v", err)
	}
}

func TestClearDownloadRemovesEverything(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{assetPartName, assetMetaName, assetFinalName, assetDoneName} {
		writeFile(t, filepath.Join(dir, name), []byte("x"))
	}
	if err := ClearDownload(dir); err != nil {
		t.Fatalf("clear: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read dir: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected an empty directory, found %d entries", len(entries))
	}
}
