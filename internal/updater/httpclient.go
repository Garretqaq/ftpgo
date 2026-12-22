package updater

import (
	"net/http"
	"strings"
	"time"
)

// Resource limits. Even a trusted official source can be misconfigured, so all
// remote input is bounded (design Q80).
const (
	MaxManifestBytes      = 1 << 20 // 1 MiB for update-manifest.json
	MaxManifestSigBytes   = 8 << 10 // 8 KiB for the detached signature
	MaxAssetBytes         = 1 << 30 // 1 GiB hard ceiling for one update asset
	MaxReleasePages       = 3       // Releases API pages scanned per check
	MaxRedirects          = 5       // redirect hops per request
	CheckRequestTimeout   = 30 * time.Second
	DownloadIdleTimeout   = 60 * time.Second
	MaxDownloadAttempts   = 3
	MaxExtractedBytes     = 4 << 30 // decompression bomb guard
	MaxExtractedEntries   = 50_000
	MaxExtractedPathDepth = 32
)

// NewGitHubHTTPClient builds the HTTP client used for update traffic: bounded
// redirects, https everywhere, GitHub hosts only, and a default request timeout.
func NewGitHubHTTPClient() *http.Client {
	allowed := append(append([]string{}, githubAPIHosts...), githubAssetHosts...)
	return &http.Client{
		Timeout: CheckRequestTimeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= MaxRedirects {
				return newErrorf(CodeNetworkUnavailable, "too many redirects")
			}
			if req.URL.Scheme != "https" {
				return newErrorf(CodeNetworkUnavailable, "redirect must keep using https")
			}
			host := strings.ToLower(req.URL.Hostname())
			for _, h := range allowed {
				if host == h {
					return nil
				}
			}
			return newErrorf(CodeNetworkUnavailable, "redirect to untrusted host %q", host)
		},
	}
}
