package updater

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
	"time"

	"ftpgo/internal/version"
)

type fakeSource struct {
	releases []Release
	blobs    map[int64][]byte
	listErr  error
	fetchErr error
	fetched  int
}

func (f *fakeSource) ListReleases(ctx context.Context) ([]Release, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	return f.releases, nil
}

func (f *fakeSource) FetchAsset(ctx context.Context, asset ReleaseAsset, limit int64) ([]byte, error) {
	f.fetched++
	if f.fetchErr != nil {
		return nil, f.fetchErr
	}
	blob, ok := f.blobs[asset.ID]
	if !ok {
		return nil, newErrorf(CodeAssetNotFound, "asset %q is missing", asset.Name)
	}
	if int64(len(blob)) > limit {
		return nil, newErrorf(CodeResourceLimit, "asset %q is too large", asset.Name)
	}
	return blob, nil
}

// releaseFixture is a fully signed release with one macOS asset.
type releaseFixture struct {
	release  Release
	manifest *Manifest
	ring     KeyRing
	priv     ed25519.PrivateKey
	keyID    string
	blobs    map[int64][]byte
}

func newReleaseFixture(t *testing.T, ver string) *releaseFixture {
	t.Helper()
	ring, priv, keyID := testKeyPair(t)
	payload := []byte("zip-bytes-for-" + ver)
	sum := sha256.Sum256(payload)
	asset := testAsset()
	asset.Name = "ftpgo-" + ver + "-darwin-arm64.zip"
	asset.DownloadURL = "https://github.com/Garretqaq/ftpgo/releases/download/v" + ver + "/" + asset.Name
	asset.Size = int64(len(payload))
	asset.SHA256 = hex.EncodeToString(sum[:])

	m := testManifest(keyID, ver)
	m.BaselineVersion = "0.2.0"
	m.Assets = []Asset{asset}
	raw, sig := signedManifest(t, m, priv)

	manifestAsset := ReleaseAsset{
		ID:                 1,
		Name:               ManifestAssetName,
		Size:               int64(len(raw)),
		BrowserDownloadURL: "https://github.com/Garretqaq/ftpgo/releases/download/v" + ver + "/" + ManifestAssetName,
	}
	sigAsset := ReleaseAsset{
		ID:                 2,
		Name:               ManifestSigAssetName,
		Size:               int64(len(sig)),
		BrowserDownloadURL: "https://github.com/Garretqaq/ftpgo/releases/download/v" + ver + "/" + ManifestSigAssetName,
	}
	appAsset := ReleaseAsset{
		ID:                 asset.GitHubAssetID,
		Name:               asset.Name,
		Size:               asset.Size,
		BrowserDownloadURL: asset.DownloadURL,
	}
	return &releaseFixture{
		release: Release{
			TagName:     "v" + ver,
			Name:        "FtpGo v" + ver,
			PublishedAt: time.Date(2026, 2, 1, 12, 0, 0, 0, time.UTC),
			HTMLURL:     "https://github.com/Garretqaq/ftpgo/releases/tag/v" + ver,
			Assets:      []ReleaseAsset{manifestAsset, sigAsset, appAsset},
		},
		manifest: m,
		ring:     ring,
		priv:     priv,
		keyID:    keyID,
		blobs:    map[int64][]byte{1: raw, 2: sig},
	}
}

func (f *releaseFixture) source() *fakeSource {
	return &fakeSource{releases: []Release{f.release}, blobs: f.blobs}
}

func newCheckerForTest(ring KeyRing, src ReleaseSource, current string) *Checker {
	return NewChecker(CheckerOptions{
		Source:         src,
		Keys:           ring,
		CurrentVersion: current,
		Mode:           version.ModeRelease,
		GOOS:           "darwin",
		GOARCH:         "arm64",
		Now:            func() time.Time { return time.Date(2026, 2, 2, 0, 0, 0, 0, time.UTC) },
	})
}

func TestCheckerFindsNewerStableRelease(t *testing.T) {
	fixture := newReleaseFixture(t, "0.3.0")
	result, err := newCheckerForTest(fixture.ring, fixture.source(), "0.2.0").Check(context.Background())
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if result.UpToDate {
		t.Fatal("expected an update")
	}
	if result.Manifest.Version != "0.3.0" {
		t.Fatalf("unexpected manifest version %q", result.Manifest.Version)
	}
	if result.Asset.InstallMode != InstallAppBundle {
		t.Fatalf("unexpected asset mode %q", result.Asset.InstallMode)
	}
	if len(result.ManifestRaw) == 0 || len(result.ManifestSig) == 0 {
		t.Fatal("check must return the verified manifest bytes")
	}
}

func TestCheckerIgnoresDraftsPrereleasesAndOlderVersions(t *testing.T) {
	fixture := newReleaseFixture(t, "0.3.0")
	draft := fixture.release
	draft.Draft = true
	draft.TagName = "v0.4.0"
	prerelease := fixture.release
	prerelease.Prerelease = true
	prerelease.TagName = "v0.5.0"
	older := fixture.release
	older.TagName = "v0.1.0"
	bogus := fixture.release
	bogus.TagName = "nightly"

	src := &fakeSource{
		releases: []Release{draft, prerelease, older, bogus, fixture.release},
		blobs:    fixture.blobs,
	}
	result, err := newCheckerForTest(fixture.ring, src, "0.2.0").Check(context.Background())
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if result.Manifest.Version != "0.3.0" {
		t.Fatalf("expected 0.3.0, got %q", result.Manifest.Version)
	}
}

func TestCheckerReportsUpToDate(t *testing.T) {
	fixture := newReleaseFixture(t, "0.3.0")
	result, err := newCheckerForTest(fixture.ring, fixture.source(), "0.3.0").Check(context.Background())
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if !result.UpToDate {
		t.Fatal("expected an up-to-date result")
	}
}

func TestCheckerRejectsTamperedManifest(t *testing.T) {
	fixture := newReleaseFixture(t, "0.3.0")
	tampered := testManifest(fixture.keyID, "0.3.0")
	tampered.Assets[0].SHA256 = "0000000000000000000000000000000000000000000000000000000000000000"
	blobs := map[int64][]byte{1: mustMarshal(t, tampered), 2: fixture.blobs[2]}
	src := &fakeSource{releases: []Release{fixture.release}, blobs: blobs}
	_, err := newCheckerForTest(fixture.ring, src, "0.2.0").Check(context.Background())
	if err == nil || !IsCode(err, CodeManifestSignatureInvalid) {
		t.Fatalf("expected a signature failure, got %v", err)
	}
}

func TestCheckerRejectsUnknownKeyAndMissingTrustRoot(t *testing.T) {
	fixture := newReleaseFixture(t, "0.3.0")
	otherRing, _, _ := testKeyPair(t)
	if _, err := newCheckerForTest(otherRing, fixture.source(), "0.2.0").Check(context.Background()); err == nil || !IsCode(err, CodeManifestSignatureInvalid) {
		t.Fatalf("expected an unknown key failure, got %v", err)
	}
	if _, err := newCheckerForTest(KeyRing{}, fixture.source(), "0.2.0").Check(context.Background()); err == nil || !IsCode(err, CodeTrustRootMissing) {
		t.Fatalf("expected a missing trust root failure, got %v", err)
	}
}

func TestCheckerRejectsVersionMismatch(t *testing.T) {
	fixture := newReleaseFixture(t, "0.3.0")
	mismatched := testManifest(fixture.keyID, "0.4.0")
	raw, sig := signedManifest(t, mismatched, fixture.priv)
	blobs := map[int64][]byte{1: raw, 2: sig}
	release := fixture.release
	release.Assets[0].Size = int64(len(raw))
	release.Assets[1].Size = int64(len(sig))
	src := &fakeSource{releases: []Release{release}, blobs: blobs}
	if _, err := newCheckerForTest(fixture.ring, src, "0.2.0").Check(context.Background()); err == nil || !IsCode(err, CodeManifestInvalid) {
		t.Fatalf("expected a version mismatch failure, got %v", err)
	}
}

func TestCheckerRejectsMissingManifestAssets(t *testing.T) {
	fixture := newReleaseFixture(t, "0.3.0")
	release := fixture.release
	release.Assets = release.Assets[2:]
	src := &fakeSource{releases: []Release{release}, blobs: fixture.blobs}
	if _, err := newCheckerForTest(fixture.ring, src, "0.2.0").Check(context.Background()); err == nil || !IsCode(err, CodeAssetNotFound) {
		t.Fatalf("expected a missing manifest asset failure, got %v", err)
	}
}

func TestCheckerRejectsAssetThatIsNotInTheRelease(t *testing.T) {
	fixture := newReleaseFixture(t, "0.3.0")
	release := fixture.release
	release.Assets[2].Size = 1
	src := &fakeSource{releases: []Release{release}, blobs: fixture.blobs}
	if _, err := newCheckerForTest(fixture.ring, src, "0.2.0").Check(context.Background()); err == nil || !IsCode(err, CodeAssetMismatch) {
		t.Fatalf("expected an asset mismatch, got %v", err)
	}
}

func TestCheckerEnforcesBaselineVersion(t *testing.T) {
	fixture := newReleaseFixture(t, "0.4.0")
	fixture.manifest.BaselineVersion = "0.4.0"
	raw, sig := signedManifest(t, fixture.manifest, fixture.priv)
	fixture.blobs[1] = raw
	fixture.blobs[2] = sig
	fixture.release.Assets[0].Size = int64(len(raw))
	fixture.release.Assets[1].Size = int64(len(sig))
	if _, err := newCheckerForTest(fixture.ring, fixture.source(), "0.2.0").Check(context.Background()); err == nil || !IsCode(err, CodeVersionUnsupported) {
		t.Fatalf("expected a baseline failure for 0.2.0, got %v", err)
	}
	if result, err := newCheckerForTest(fixture.ring, fixture.source(), "0.4.0").Check(context.Background()); err != nil || !result.UpToDate {
		t.Fatalf("the baseline version itself must be allowed: %v", err)
	}
}

func TestCheckerDevBuildUsesLocalManifestOnly(t *testing.T) {
	fixture := newReleaseFixture(t, "0.3.0")
	dir := t.TempDir()
	manifestPath := filepath.Join(dir, "update-manifest.json")
	writeFile(t, manifestPath, fixture.blobs[1])
	writeFile(t, manifestPath+".sig", fixture.blobs[2])

	checker := NewChecker(CheckerOptions{
		Keys:            fixture.ring,
		CurrentVersion:  "0.2.0",
		Mode:            version.ModeDev,
		GOOS:            "darwin",
		GOARCH:          "arm64",
		DevManifestPath: manifestPath,
	})
	result, err := checker.Check(context.Background())
	if err != nil {
		t.Fatalf("dev check: %v", err)
	}
	if result.Manifest.Version != "0.3.0" {
		t.Fatalf("unexpected version %q", result.Manifest.Version)
	}

	disabled := NewChecker(CheckerOptions{
		Keys:           fixture.ring,
		CurrentVersion: "0.2.0",
		Mode:           version.ModeDev,
		GOOS:           "darwin",
		GOARCH:         "arm64",
	})
	if _, err := disabled.Check(context.Background()); err == nil || !IsCode(err, CodeDisabled) {
		t.Fatalf("expected dev checks to be disabled without a local manifest, got %v", err)
	}

	// The development path must still verify the signature.
	writeFile(t, manifestPath+".sig", []byte(EncodeSignature(make([]byte, 64))))
	if _, err := checker.Check(context.Background()); err == nil || !IsCode(err, CodeManifestSignatureInvalid) {
		t.Fatalf("expected a signature failure, got %v", err)
	}
}

func TestCheckerRejectsNonVersionedBuild(t *testing.T) {
	fixture := newReleaseFixture(t, "0.3.0")
	_, err := newCheckerForTest(fixture.ring, fixture.source(), "dev").Check(context.Background())
	if err == nil || !IsCode(err, CodeDisabled) {
		t.Fatalf("expected a disabled error for an unversioned build, got %v", err)
	}
}

func TestDevKeyRingFromEnv(t *testing.T) {
	ring, _, _ := testKeyPair(t)
	var encoded string
	for _, key := range ring {
		encoded = base64.StdEncoding.EncodeToString(key)
	}
	t.Setenv("FTPGO_UPDATE_DEV_PUBKEY", encoded)
	t.Setenv("FTPGO_UPDATE_DEV_KEY_ID", "dev-test")
	got := DevKeyRingFromEnv()
	if len(got) != 1 {
		t.Fatalf("expected one dev key, got %d", len(got))
	}
	if _, ok := got["dev-test"]; !ok {
		t.Fatal("dev key id was not honoured")
	}
}

func TestManifestReadFromDiskIsLimited(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "big.json")
	big := make([]byte, MaxManifestBytes+10)
	for i := range big {
		big[i] = ' '
	}
	if err := os.WriteFile(path, big, 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	if _, err := readLimitedFile(path, MaxManifestBytes); err == nil || !IsCode(err, CodeResourceLimit) {
		t.Fatalf("expected a resource limit error, got %v", err)
	}
}

func TestCheckerSkipsReleaseWithoutManifest(t *testing.T) {
	fixture := newReleaseFixture(t, "0.3.0")
	// A newer release that only ships binaries (for example a hotfix published by
	// hand) must not break update checks for the previous release.
	manual := fixture.release
	manual.TagName = "v0.4.0"
	manual.Assets = manual.Assets[2:]
	src := &fakeSource{releases: []Release{manual, fixture.release}, blobs: fixture.blobs}
	result, err := newCheckerForTest(fixture.ring, src, "0.2.0").Check(context.Background())
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if result.Manifest.Version != "0.3.0" {
		t.Fatalf("expected 0.3.0, got %q", result.Manifest.Version)
	}
}

func TestCheckerPrefersNewestRelease(t *testing.T) {
	older := newReleaseFixture(t, "0.3.0")
	newer := newReleaseFixture(t, "0.5.0")
	src := &fakeSource{
		releases: []Release{older.release, newer.release},
		blobs:    map[int64][]byte{},
	}
	for id, blob := range older.blobs {
		src.blobs[id] = blob
	}
	for id, blob := range newer.blobs {
		src.blobs[id] = blob
	}
	result, err := newCheckerForTest(newer.ring, src, "0.2.0").Check(context.Background())
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if result.Manifest.Version != "0.5.0" {
		t.Fatalf("expected 0.5.0, got %q", result.Manifest.Version)
	}
}
