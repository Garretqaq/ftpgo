package updater

import (
	"context"
	"io"
	"os"
	"runtime"
	"sort"
	"strings"
	"time"

	"ftpgo/internal/version"
)

// CheckerOptions configures update discovery.
type CheckerOptions struct {
	// Source is the release discovery surface. Production uses GitHubClient;
	// tests use a fake.
	Source ReleaseSource
	// Keys is the compiled-in trust root.
	Keys KeyRing
	// CurrentVersion is the running version ("0.2.0" or "dev").
	CurrentVersion string
	// Mode is version.ModeDev, ModeValidation or ModeRelease.
	Mode string
	// GOOS/GOARCH default to the runtime platform; tests override them.
	GOOS   string
	GOARCH string
	// DevManifestPath is the only update source a dev build accepts: a local,
	// signed manifest. Empty means "update checking disabled".
	DevManifestPath string
	// Now is injectable for deterministic tests.
	Now func() time.Time
}

// CheckResult is the outcome of one update check.
type CheckResult struct {
	UpToDate bool
	Manifest *Manifest
	Asset    Asset
	Release  Release
	// ManifestRaw and ManifestSig are the verified bytes the updater stores in a
	// transaction so it can re-verify the manifest on its own.
	ManifestRaw []byte
	ManifestSig []byte
	CheckedAt   time.Time
}

// Checker discovers and verifies the newest release that applies to this build.
type Checker struct {
	opts CheckerOptions
}

// NewChecker builds a checker, filling platform and clock defaults.
func NewChecker(opts CheckerOptions) *Checker {
	if opts.GOOS == "" {
		opts.GOOS = runtime.GOOS
	}
	if opts.GOARCH == "" {
		opts.GOARCH = runtime.GOARCH
	}
	if opts.Mode == "" {
		opts.Mode = version.ModeDev
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	return &Checker{opts: opts}
}

// Check performs one update check. It never downloads an update asset, only the
// signed manifest and its signature.
func (c *Checker) Check(ctx context.Context) (CheckResult, error) {
	now := c.opts.Now().UTC()
	current, err := ParseSemVer(c.opts.CurrentVersion)
	if err != nil {
		return CheckResult{}, newErrorf(CodeDisabled, "this build has no release version and cannot check for updates")
	}
	if len(c.opts.Keys) == 0 {
		return CheckResult{}, newErrorf(CodeTrustRootMissing, "no update signing key is compiled into this build")
	}
	if c.opts.Mode == version.ModeDev {
		return c.checkDevManifest(current, now)
	}
	if c.opts.Source == nil {
		return CheckResult{}, newErrorf(CodeInternal, "update checker has no release source")
	}

	releases, err := c.opts.Source.ListReleases(ctx)
	if err != nil {
		return CheckResult{}, err
	}
	candidates := stableReleasesNewerThan(releases, current)
	if len(candidates) == 0 {
		return CheckResult{UpToDate: true, CheckedAt: now}, nil
	}
	// Newest first: a release without a signed manifest cannot drive an update,
	// so it is skipped instead of being guessed at. Any other defect (bad
	// signature, mismatched asset) is reported immediately.
	for _, candidate := range candidates {
		if err := ctx.Err(); err != nil {
			return CheckResult{}, newErrorf(CodeCanceled, "update check was canceled").WithCause(err)
		}
		manifestAsset, sigAsset, ok := findManifestAssets(candidate.release)
		if !ok {
			continue
		}
		rawManifest, err := c.opts.Source.FetchAsset(ctx, manifestAsset, MaxManifestBytes)
		if err != nil {
			return CheckResult{}, err
		}
		rawSig, err := c.opts.Source.FetchAsset(ctx, sigAsset, MaxManifestSigBytes)
		if err != nil {
			return CheckResult{}, err
		}
		if err := VerifySignature(c.opts.Keys, rawManifest, string(rawSig)); err != nil {
			return CheckResult{}, err
		}
		manifest, err := ParseManifest(rawManifest)
		if err != nil {
			return CheckResult{}, err
		}
		manifestVersion, err := ParseSemVer(manifest.Version)
		if err != nil {
			return CheckResult{}, err
		}
		if manifestVersion.Compare(candidate.version) != 0 {
			return CheckResult{}, newErrorf(CodeManifestInvalid, "manifest version %s does not match release %s", manifest.Version, candidate.release.TagName)
		}
		asset, err := manifest.SelectAsset(c.opts.GOOS, c.opts.GOARCH)
		if err != nil {
			return CheckResult{}, err
		}
		if err := c.crossCheckAsset(candidate.release, asset); err != nil {
			return CheckResult{}, err
		}
		baseline, err := ParseSemVer(manifest.BaselineVersion)
		if err != nil {
			return CheckResult{}, err
		}
		if current.Compare(baseline) < 0 {
			return CheckResult{}, newErrorf(CodeVersionUnsupported,
				"versions older than %s must be upgraded manually from the release page", manifest.BaselineVersion)
		}
		return CheckResult{
			UpToDate:    false,
			Manifest:    manifest,
			Asset:       asset,
			Release:     candidate.release,
			ManifestRaw: rawManifest,
			ManifestSig: rawSig,
			CheckedAt:   now,
		}, nil
	}
	return CheckResult{}, newErrorf(CodeAssetNotFound,
		"the newest release %s ships no signed %s", candidates[0].release.TagName, ManifestAssetName)
}

// checkDevManifest loads a locally signed manifest. Dev builds never contact the
// production update source (design Q90).
func (c *Checker) checkDevManifest(current SemVer, now time.Time) (CheckResult, error) {
	path := strings.TrimSpace(c.opts.DevManifestPath)
	if path == "" {
		return CheckResult{}, newErrorf(CodeDisabled, "development builds do not check the official update source")
	}
	raw, err := readLimitedFile(path, MaxManifestBytes)
	if err != nil {
		return CheckResult{}, err
	}
	rawSig, err := readLimitedFile(path+".sig", MaxManifestSigBytes)
	if err != nil {
		return CheckResult{}, err
	}
	if err := VerifySignature(c.opts.Keys, raw, string(rawSig)); err != nil {
		return CheckResult{}, err
	}
	manifest, err := ParseManifest(raw)
	if err != nil {
		return CheckResult{}, err
	}
	manifestVersion, err := ParseSemVer(manifest.Version)
	if err != nil {
		return CheckResult{}, err
	}
	asset, err := manifest.SelectAsset(c.opts.GOOS, c.opts.GOARCH)
	if err != nil {
		return CheckResult{}, err
	}
	release := Release{
		TagName:     "v" + manifest.Version,
		Name:        manifest.Version,
		PublishedAt: parseTimeOrZero(manifest.PublishedAt),
		HTMLURL:     manifest.ReleaseURL,
		Assets: []ReleaseAsset{{
			ID:                 asset.GitHubAssetID,
			Name:               asset.Name,
			Size:               asset.Size,
			BrowserDownloadURL: asset.DownloadURL,
		}},
	}
	return CheckResult{
		UpToDate:    manifestVersion.Compare(current) <= 0,
		Manifest:    manifest,
		Asset:       asset,
		Release:     release,
		ManifestRaw: raw,
		ManifestSig: rawSig,
		CheckedAt:   now,
	}, nil
}

func (c *Checker) crossCheckAsset(release Release, asset Asset) error {
	var apiAsset *ReleaseAsset
	for i := range release.Assets {
		if release.Assets[i].ID == asset.GitHubAssetID {
			apiAsset = &release.Assets[i]
			break
		}
	}
	if apiAsset == nil {
		return newErrorf(CodeAssetMismatch, "manifest asset %q is not part of release %s", asset.Name, release.TagName)
	}
	if apiAsset.Name != asset.Name {
		return newErrorf(CodeAssetMismatch, "asset name %q does not match the release asset", asset.Name)
	}
	if apiAsset.Size != asset.Size {
		return newErrorf(CodeAssetMismatch, "asset %q size does not match the release asset", asset.Name)
	}
	if apiAsset.BrowserDownloadURL != asset.DownloadURL {
		return newErrorf(CodeAssetMismatch, "asset %q download URL does not match the release asset", asset.Name)
	}
	if !assetBelongsToRelease(asset.DownloadURL, release.TagName) {
		return newErrorf(CodeAssetMismatch, "asset %q does not belong to release %s", asset.Name, release.TagName)
	}
	return nil
}

// assetBelongsToRelease is a package seam for tests that serve assets from a
// local test server. Production builds require the exact GitHub release download
// path, so an asset can only come from this repository's release.
var assetBelongsToRelease = func(downloadURL, tag string) bool {
	return strings.HasPrefix(downloadURL, "https://github.com/"+RepositorySlug+"/releases/download/"+tag+"/")
}

// releaseCandidate pairs a release with its parsed version.
type releaseCandidate struct {
	release Release
	version SemVer
}

// stableReleasesNewerThan returns published, non-prerelease releases newer than
// current, newest first.
func stableReleasesNewerThan(releases []Release, current SemVer) []releaseCandidate {
	var out []releaseCandidate
	for _, rel := range releases {
		if rel.Draft || rel.Prerelease {
			continue
		}
		v, err := ParseSemVer(rel.TagName)
		if err != nil || v.IsPrerelease() {
			continue
		}
		if v.Compare(current) <= 0 {
			continue
		}
		out = append(out, releaseCandidate{release: rel, version: v})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].version.Compare(out[j].version) > 0 })
	return out
}

// findManifestAssets locates the exact manifest and signature assets.
func findManifestAssets(release Release) (ReleaseAsset, ReleaseAsset, bool) {
	var manifest, sig *ReleaseAsset
	for i := range release.Assets {
		switch release.Assets[i].Name {
		case ManifestAssetName:
			manifest = &release.Assets[i]
		case ManifestSigAssetName:
			sig = &release.Assets[i]
		}
	}
	if manifest == nil || sig == nil {
		return ReleaseAsset{}, ReleaseAsset{}, false
	}
	return *manifest, *sig, true
}

func readLimitedFile(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, newErrorf(CodeManifestInvalid, "cannot read %s", path).WithCause(err)
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, newErrorf(CodeManifestInvalid, "cannot read %s", path).WithCause(err)
	}
	if int64(len(data)) > limit {
		return nil, newErrorf(CodeResourceLimit, "%s exceeds the size limit", path)
	}
	return data, nil
}

func parseTimeOrZero(raw string) time.Time {
	t, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return time.Time{}
	}
	return t
}
