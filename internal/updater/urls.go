package updater

import (
	"net/url"
	"strings"
)

// Repository identity is fixed at build time: the updater may only ever talk to
// this repository's Releases API. A remote manifest can never widen it.
const (
	RepositoryOwner = "Garretqaq"
	RepositoryName  = "ftpgo"
	RepositorySlug  = RepositoryOwner + "/" + RepositoryName

	ManifestAssetName    = "update-manifest.json"
	ManifestSigAssetName = "update-manifest.json.sig"
)

// DefaultAPIRoot is the only API origin the updater trusts.
const DefaultAPIRoot = "https://api.github.com"

// githubAPIHosts are the hosts allowed for API requests.
var githubAPIHosts = []string{"api.github.com"}

// githubAssetHosts are the hosts allowed for update asset downloads. GitHub
// serves release assets from github.com and redirects to its CDN.
var githubAssetHosts = []string{
	"github.com",
	"objects.githubusercontent.com",
	"release-assets.githubusercontent.com",
	"codeload.github.com",
}

// allowedReleasePageHosts are the hosts a manifest's human-facing URLs may use.
var allowedReleasePageHosts = []string{"github.com"}

// parseHTTPSURL validates that raw is an absolute https URL on one of the
// allowed hosts and returns the parsed URL.
func parseHTTPSURL(raw string, allowedHosts []string) (*url.URL, error) {
	if strings.TrimSpace(raw) != raw || raw == "" {
		return nil, newErrorf(CodeManifestInvalid, "URL is empty or has surrounding whitespace")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, newErrorf(CodeManifestInvalid, "URL cannot be parsed").WithCause(err)
	}
	if u.Scheme != "https" {
		return nil, newErrorf(CodeManifestInvalid, "URL must use https, got %q", u.Scheme)
	}
	host := strings.ToLower(u.Hostname())
	for _, h := range allowedHosts {
		if host == h {
			return u, nil
		}
	}
	return nil, newErrorf(CodeManifestInvalid, "URL host %q is not allowed", host)
}

// ValidateReleasePageURL checks the human-facing release/notes URLs, which must
// live in this repository's releases path.
func ValidateReleasePageURL(raw string) error {
	u, err := parseHTTPSURL(raw, allowedReleasePageHosts)
	if err != nil {
		return err
	}
	want := "/" + RepositorySlug + "/releases"
	if !strings.HasPrefix(u.Path, want) {
		return newErrorf(CodeManifestInvalid, "release URL must point at %s", want)
	}
	return nil
}

// ValidateAssetURL checks a download URL declared in the manifest. Only GitHub
// release asset hosts are accepted, and the path must end with the asset name.
func ValidateAssetURL(raw, assetName string) error {
	u, err := parseHTTPSURL(raw, githubAssetHosts)
	if err != nil {
		return err
	}
	if assetName != "" && !strings.HasSuffix(u.Path, "/"+assetName) {
		return newErrorf(CodeManifestInvalid, "download URL does not end with asset name %q", assetName)
	}
	return nil
}

// ValidateAPIRoot checks the configured Releases API root.
func ValidateAPIRoot(raw string) (string, error) {
	u, err := parseHTTPSURL(raw, githubAPIHosts)
	if err != nil {
		return "", err
	}
	return strings.TrimRight(u.String(), "/"), nil
}
