package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// Transaction-local download file names. A file is only installable once it is
// named assetName and its SHA-256 matched (design Q97).
const (
	assetPartName  = "asset.part"
	assetMetaName  = "asset.part.meta"
	assetFinalName = "asset"
	assetDoneName  = "asset.done.json"
)

// partMeta accompanies a partial download so a resume can prove it is the same
// immutable release asset.
type partMeta struct {
	AssetID   int64  `json:"assetId"`
	URL       string `json:"url"`
	Size      int64  `json:"size"`
	ETag      string `json:"etag,omitempty"`
	UpdatedAt string `json:"updatedAt"`
}

// DownloadRequest describes one asset download into a transaction directory.
type DownloadRequest struct {
	Client   *http.Client
	Dir      string
	Asset    Asset
	Progress func(downloaded, total int64)
	// FreeSpace is injectable for tests; nil uses the platform probe.
	FreeSpace func(dir string) (int64, error)
}

// DownloadResult reports the verified artifact.
type DownloadResult struct {
	Path      string
	Bytes     int64
	SHA256    string
	Resumed   bool
	Completed bool
}

// validateDownloadURL is a package seam so tests can point the downloader at a
// local test server. Production code always uses the HTTPS GitHub host check.
var validateDownloadURL = func(raw string) error {
	_, err := parseHTTPSURL(raw, githubAssetHosts)
	return err
}

// Download writes the updated asset into req.Dir, resuming a previous partial
// download when it provably refers to the same asset.
func Download(ctx context.Context, req DownloadRequest) (DownloadResult, error) {
	if err := ensurePrivateDir(req.Dir); err != nil {
		return DownloadResult{}, newErrorf(CodePermissionDenied, "cannot prepare the update directory").WithCause(err)
	}
	client := req.Client
	if client == nil {
		client = NewGitHubHTTPClient()
	}
	// The HTTP client carries a 30 second request timeout that suits API calls but
	// would abort a large asset transfer. Downloads rely on the caller's context
	// for cancellation instead.
	downloadClient := *client
	downloadClient.Timeout = 0
	client = &downloadClient
	asset := req.Asset
	if err := validateDownloadURL(asset.DownloadURL); err != nil {
		return DownloadResult{}, newErrorf(CodeAssetMismatch, "asset has an untrusted download URL")
	}
	if asset.Size <= 0 || asset.Size > MaxAssetBytes {
		return DownloadResult{}, newErrorf(CodeResourceLimit, "asset size is outside the supported range")
	}

	finalPath := filepath.Join(req.Dir, assetFinalName)
	if done, err := readDoneMarker(req.Dir, asset); err == nil && done {
		if info, statErr := os.Stat(finalPath); statErr == nil && info.Size() == asset.Size {
			if sum, hashErr := fileSHA256(finalPath); hashErr == nil && sum == asset.SHA256 {
				if req.Progress != nil {
					req.Progress(asset.Size, asset.Size)
				}
				return DownloadResult{Path: finalPath, Bytes: asset.Size, SHA256: sum, Completed: true}, nil
			}
		}
		_ = os.Remove(finalPath)
	}

	partPath := filepath.Join(req.Dir, assetPartName)
	metaPath := filepath.Join(req.Dir, assetMetaName)

	offset, etag, resumed, err := prepareResume(req.Dir, asset)
	if err != nil {
		return DownloadResult{}, err
	}
	if resumed && offset == asset.Size {
		// A previous run already wrote every byte; only verification is left.
		return finishDownload(req, partPath, metaPath, asset)
	}
	if err := checkFreeSpace(req, asset.Size-offset); err != nil {
		return DownloadResult{}, err
	}

	hasher := sha256.New()
	if offset > 0 {
		if err := hashExisting(hasher, partPath); err != nil {
			return DownloadResult{}, err
		}
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, asset.DownloadURL, nil)
	if err != nil {
		return DownloadResult{}, newErrorf(CodeNetworkUnavailable, "cannot build the download request").WithCause(err)
	}
	httpReq.Header.Set("User-Agent", "FtpGo-Updater")
	httpReq.Header.Set("Accept", "application/octet-stream")
	if offset > 0 {
		httpReq.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
		if etag != "" {
			httpReq.Header.Set("If-Range", etag)
		}
	}

	resp, err := client.Do(httpReq)
	if err != nil {
		return DownloadResult{}, classifyHTTPError(err)
	}
	defer func() { _ = resp.Body.Close() }()

	switch resp.StatusCode {
	case http.StatusOK:
		// Full body: either a fresh download or the server refused the range.
		offset = 0
		hasher = sha256.New()
	case http.StatusPartialContent:
		if offset == 0 {
			return DownloadResult{}, newErrorf(CodeAssetMismatch, "server sent a partial body for a full request")
		}
		if cr := resp.Header.Get("Content-Range"); cr != "" {
			want := fmt.Sprintf("bytes %d-", offset)
			if len(cr) < len(want) || cr[:len(want)] != want {
				return DownloadResult{}, newErrorf(CodeAssetMismatch, "server resumed at an unexpected offset")
			}
		}
	case http.StatusRequestedRangeNotSatisfiable:
		_ = os.Remove(partPath)
		_ = os.Remove(metaPath)
		return DownloadResult{}, newErrorf(CodeAssetMismatch, "server rejected the resume offset; the download will start over")
	default:
		if resp.StatusCode == http.StatusNotFound {
			return DownloadResult{}, newErrorf(CodeAssetNotFound, "the update asset is no longer available")
		}
		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusForbidden {
			return DownloadResult{}, newErrorf(CodeRateLimited, "the update source is rate limiting downloads")
		}
		return DownloadResult{}, newErrorf(CodeNetworkUnavailable, "download failed with status %d", resp.StatusCode)
	}

	nextETag := resp.Header.Get("ETag")
	if nextETag == "" {
		nextETag = etag
	}
	meta := partMeta{AssetID: asset.GitHubAssetID, URL: asset.DownloadURL, Size: asset.Size, ETag: nextETag, UpdatedAt: nowRFC3339(time.Now())}
	if err := writeJSONAtomicPrivate(metaPath, meta); err != nil {
		return DownloadResult{}, newErrorf(CodePermissionDenied, "cannot record download progress").WithCause(err)
	}

	flags := os.O_CREATE | os.O_WRONLY
	if offset > 0 {
		flags |= os.O_APPEND
	} else {
		flags |= os.O_TRUNC
	}
	f, err := os.OpenFile(partPath, flags, 0o600)
	if err != nil {
		return DownloadResult{}, mapIOError(err, "cannot write the update file")
	}
	written := offset
	buf := make([]byte, 256*1024)
	lastReport := time.Time{}
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, err := f.Write(buf[:n]); err != nil {
				_ = f.Close()
				return DownloadResult{}, mapIOError(err, "cannot write the update file")
			}
			_, _ = hasher.Write(buf[:n])
			written += int64(n)
			if written > asset.Size {
				_ = f.Close()
				return DownloadResult{}, newErrorf(CodeResourceLimit, "download exceeded the declared asset size")
			}
			if req.Progress != nil && time.Since(lastReport) > 200*time.Millisecond {
				lastReport = time.Now()
				req.Progress(written, asset.Size)
			}
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				break
			}
			_ = f.Close()
			if ctx.Err() != nil {
				if req.Progress != nil {
					req.Progress(written, asset.Size)
				}
				return DownloadResult{Bytes: written, Resumed: offset > 0},
					newErrorf(CodeCanceled, "download canceled; partial data is kept for resume").WithCause(readErr)
			}
			return DownloadResult{}, classifyHTTPError(readErr)
		}
	}
	if err := f.Close(); err != nil {
		return DownloadResult{}, mapIOError(err, "cannot finish the update file")
	}
	if written != asset.Size {
		return DownloadResult{}, newErrorf(CodeAssetMismatch, "downloaded size does not match the manifest")
	}
	if req.Progress != nil {
		req.Progress(written, asset.Size)
	}

	result, err := finishDownload(req, partPath, metaPath, asset)
	if err != nil {
		return DownloadResult{}, err
	}
	result.Resumed = offset > 0
	return result, nil
}

// finishDownload verifies the complete partial file, promotes it to the final
// name and records a done marker that binds the bytes to the asset identity.
func finishDownload(req DownloadRequest, partPath, metaPath string, asset Asset) (DownloadResult, error) {
	sum, err := fileSHA256(partPath)
	if err != nil {
		return DownloadResult{}, mapIOError(err, "cannot verify the update file")
	}
	if sum != asset.SHA256 {
		_ = os.Remove(partPath)
		_ = os.Remove(metaPath)
		return DownloadResult{}, newErrorf(CodeAssetHashMismatch, "the downloaded update failed its SHA-256 check")
	}
	finalPath := filepath.Join(req.Dir, assetFinalName)
	if err := os.Rename(partPath, finalPath); err != nil {
		return DownloadResult{}, mapIOError(err, "cannot finalize the update file")
	}
	_ = os.Remove(metaPath)
	marker := map[string]any{
		"assetId": asset.GitHubAssetID,
		"size":    asset.Size,
		"sha256":  asset.SHA256,
	}
	if err := writeJSONAtomicPrivate(filepath.Join(req.Dir, assetDoneName), marker); err != nil {
		return DownloadResult{}, newErrorf(CodePermissionDenied, "cannot record the verified download").WithCause(err)
	}
	return DownloadResult{Path: finalPath, Bytes: asset.Size, SHA256: sum, Completed: true}, nil
}

func prepareResume(dir string, asset Asset) (offset int64, etag string, resumed bool, err error) {
	partPath := filepath.Join(dir, assetPartName)
	metaPath := filepath.Join(dir, assetMetaName)
	info, statErr := os.Stat(partPath)
	if statErr != nil || info.Size() == 0 {
		_ = os.Remove(partPath)
		_ = os.Remove(metaPath)
		return 0, "", false, nil
	}
	raw, readErr := os.ReadFile(metaPath)
	if readErr != nil {
		_ = os.Remove(partPath)
		_ = os.Remove(metaPath)
		return 0, "", false, nil
	}
	var meta partMeta
	if jsonErr := json.Unmarshal(raw, &meta); jsonErr != nil {
		_ = os.Remove(partPath)
		_ = os.Remove(metaPath)
		return 0, "", false, nil
	}
	if meta.AssetID != asset.GitHubAssetID || meta.URL != asset.DownloadURL || meta.Size != asset.Size {
		// A different asset (or a re-published one) must never be spliced onto
		// the old bytes (design Q117).
		_ = os.Remove(partPath)
		_ = os.Remove(metaPath)
		return 0, "", false, nil
	}
	if info.Size() > asset.Size {
		_ = os.Remove(partPath)
		_ = os.Remove(metaPath)
		return 0, "", false, nil
	}
	return info.Size(), meta.ETag, true, nil
}

// readDoneMarker reports whether dir already holds a verified download for asset.
func readDoneMarker(dir string, asset Asset) (bool, error) {
	raw, err := os.ReadFile(filepath.Join(dir, assetDoneName))
	if err != nil {
		return false, err
	}
	var marker struct {
		AssetID int64  `json:"assetId"`
		Size    int64  `json:"size"`
		SHA256  string `json:"sha256"`
	}
	if err := json.Unmarshal(raw, &marker); err != nil {
		return false, err
	}
	return marker.AssetID == asset.GitHubAssetID && marker.Size == asset.Size && marker.SHA256 == asset.SHA256, nil
}

func hashExisting(h hash.Hash, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	_, err = io.Copy(h, f)
	return err
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// ClearDownload removes any partial or verified download from dir.
func ClearDownload(dir string) error {
	for _, name := range []string{assetPartName, assetMetaName, assetFinalName, assetDoneName} {
		if err := os.Remove(filepath.Join(dir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func checkFreeSpace(req DownloadRequest, needed int64) error {
	probe := req.FreeSpace
	if probe == nil {
		probe = availableDiskBytes
	}
	free, err := probe(req.Dir)
	if err != nil {
		// A failed probe must not block the download; write errors still surface.
		return nil
	}
	const reserve = 32 << 20
	if free < needed+reserve {
		return newErrorf(CodeDiskSpaceInsufficient, "not enough free disk space for the update")
	}
	return nil
}

func mapIOError(err error, msg string) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, syscall.ENOSPC) {
		return newErrorf(CodeDiskSpaceInsufficient, "the disk is full").WithCause(err)
	}
	if errors.Is(err, os.ErrPermission) {
		return newErrorf(CodePermissionDenied, "%s", msg).WithCause(err)
	}
	return newErrorf(CodeInternal, "%s", msg).WithCause(err)
}
