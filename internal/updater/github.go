package updater

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// ReleaseAsset is the GitHub API view of one release asset.
type ReleaseAsset struct {
	ID                 int64     `json:"id"`
	Name               string    `json:"name"`
	Size               int64     `json:"size"`
	BrowserDownloadURL string    `json:"browser_download_url"`
	UpdatedAt          time.Time `json:"updated_at"`
}

// Release is the GitHub API view of one release.
type Release struct {
	TagName     string         `json:"tag_name"`
	Name        string         `json:"name"`
	Draft       bool           `json:"draft"`
	Prerelease  bool           `json:"prerelease"`
	PublishedAt time.Time      `json:"published_at"`
	HTMLURL     string         `json:"html_url"`
	Assets      []ReleaseAsset `json:"assets"`
}

// ReleaseSource is the discovery surface the checker depends on. Tests replace
// it with a fake so no test needs the real GitHub API.
type ReleaseSource interface {
	ListReleases(ctx context.Context) ([]Release, error)
	FetchAsset(ctx context.Context, asset ReleaseAsset, limit int64) ([]byte, error)
}

// GitHubClient is the production ReleaseSource: the fixed ftpgo repository only.
type GitHubClient struct {
	HTTP    *http.Client
	APIRoot string
	Owner   string
	Repo    string
}

// NewGitHubClient builds a client for the fixed repository.
func NewGitHubClient() *GitHubClient {
	return &GitHubClient{
		HTTP:    NewGitHubHTTPClient(),
		APIRoot: DefaultAPIRoot,
		Owner:   RepositoryOwner,
		Repo:    RepositoryName,
	}
}

// ListReleases fetches stable and pre-release entries, newest first.
func (c *GitHubClient) ListReleases(ctx context.Context) ([]Release, error) {
	if c.HTTP == nil {
		return nil, newErrorf(CodeInternal, "github client has no HTTP client")
	}
	root := strings.TrimRight(c.APIRoot, "/")
	var out []Release
	for page := 1; page <= MaxReleasePages; page++ {
		url := fmt.Sprintf("%s/repos/%s/%s/releases?per_page=30&page=%d", root, c.Owner, c.Repo, page)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return nil, newErrorf(CodeNetworkUnavailable, "cannot build releases request").WithCause(err)
		}
		req.Header.Set("Accept", "application/vnd.github+json")
		req.Header.Set("User-Agent", "FtpGo-Updater")
		resp, err := c.HTTP.Do(req)
		if err != nil {
			return nil, classifyHTTPError(err)
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, MaxManifestBytes))
		_ = resp.Body.Close()
		if readErr != nil {
			return nil, classifyHTTPError(readErr)
		}
		if resp.StatusCode != http.StatusOK {
			return nil, githubStatusError(resp, body)
		}
		var batch []Release
		if err := json.Unmarshal(body, &batch); err != nil {
			return nil, newErrorf(CodeNetworkUnavailable, "releases response is not valid JSON").WithCause(err)
		}
		out = append(out, batch...)
		if len(batch) < 30 {
			break
		}
	}
	return out, nil
}

// FetchAsset downloads one small API-declared asset (manifest or signature).
func (c *GitHubClient) FetchAsset(ctx context.Context, asset ReleaseAsset, limit int64) ([]byte, error) {
	if c.HTTP == nil {
		return nil, newErrorf(CodeInternal, "github client has no HTTP client")
	}
	if asset.Size > limit {
		return nil, newErrorf(CodeResourceLimit, "asset %q exceeds the size limit", asset.Name)
	}
	if _, err := parseHTTPSURL(asset.BrowserDownloadURL, githubAssetHosts); err != nil {
		return nil, newErrorf(CodeAssetMismatch, "asset %q has an untrusted download URL", asset.Name)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, asset.BrowserDownloadURL, nil)
	if err != nil {
		return nil, newErrorf(CodeNetworkUnavailable, "cannot build asset request").WithCause(err)
	}
	req.Header.Set("User-Agent", "FtpGo-Updater")
	req.Header.Set("Accept", "application/octet-stream")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, classifyHTTPError(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, githubStatusError(resp, nil)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, classifyHTTPError(err)
	}
	if int64(len(data)) > limit {
		return nil, newErrorf(CodeResourceLimit, "asset %q exceeds the size limit", asset.Name)
	}
	if asset.Size > 0 && int64(len(data)) != asset.Size {
		return nil, newErrorf(CodeAssetMismatch, "asset %q size does not match the API metadata", asset.Name)
	}
	return data, nil
}

func classifyHTTPError(err error) error {
	if err == nil {
		return nil
	}
	if _, ok := asUpdaterError(err); ok {
		return err
	}
	if isContextError(err) {
		return newErrorf(CodeCanceled, "update request was canceled").WithCause(err)
	}
	return newErrorf(CodeNetworkUnavailable, "update request failed").WithCause(err)
}

func githubStatusError(resp *http.Response, body []byte) error {
	switch {
	case resp.StatusCode == http.StatusForbidden && resp.Header.Get("X-RateLimit-Remaining") == "0",
		resp.StatusCode == http.StatusTooManyRequests:
		reset := resp.Header.Get("X-RateLimit-Reset")
		if reset != "" {
			if secs, err := strconv.ParseInt(reset, 10, 64); err == nil {
				return newErrorf(CodeRateLimited, "GitHub rate limit reached until %s",
					time.Unix(secs, 0).UTC().Format(time.RFC3339))
			}
		}
		return newErrorf(CodeRateLimited, "GitHub rate limit reached")
	case resp.StatusCode == http.StatusNotFound:
		return newErrorf(CodeNetworkUnavailable, "update source returned 404")
	default:
		return newErrorf(CodeNetworkUnavailable, "update source returned status %d", resp.StatusCode)
	}
}
