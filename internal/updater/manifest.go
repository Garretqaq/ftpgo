package updater

import (
	"encoding/json"
	"strings"
	"time"
)

// ManifestSchema is the only manifest schema this client understands. A newer
// schema is rejected with CodeManifestInvalid instead of being guessed at.
const ManifestSchema = 1

// Install modes describe how an asset is installed. The client never infers a
// mode from a file name (design Q69).
const (
	InstallAppBundle = "app_bundle" // macOS .app inside a zip
	InstallNSIS      = "nsis"       // signed Windows NSIS installer
	InstallPortable  = "portable"   // Linux .tar.gz the user can write to
	InstallManual    = "manual"     // download only, no automatic install
)

// Archive/asset formats.
const (
	FormatZip   = "zip"
	FormatTarGz = "tar.gz"
	FormatExe   = "exe"
	FormatDMG   = "dmg"
	FormatDeb   = "deb"
	FormatRPM   = "rpm"
)

var supportedOS = map[string]bool{"darwin": true, "windows": true, "linux": true}
var supportedArch = map[string]bool{"arm64": true, "amd64": true}

var installModeFormats = map[string]map[string]bool{
	InstallAppBundle: {FormatZip: true},
	InstallNSIS:      {FormatExe: true},
	InstallPortable:  {FormatTarGz: true},
	InstallManual:    {FormatZip: true, FormatTarGz: true, FormatDMG: true, FormatDeb: true, FormatRPM: true, FormatExe: true},
}

// installPreference is the order in which a platform prefers an install mode.
// The first mode with a matching asset wins; two assets with the same mode are
// treated as ambiguous and refused.
var installPreference = map[string][]string{
	"darwin":  {InstallAppBundle, InstallManual},
	"windows": {InstallNSIS, InstallManual},
	"linux":   {InstallPortable, InstallManual},
}

// manifestAssetURLValidator is a package seam so tests can describe assets served
// by a local test server. Production always uses ValidateAssetURL, which only
// accepts HTTPS GitHub release hosts.
var manifestAssetURLValidator = ValidateAssetURL

// Asset is one immutable, fully described release artifact.
type Asset struct {
	Name          string `json:"name"`
	OS            string `json:"os"`
	Arch          string `json:"arch"`
	Format        string `json:"format"`
	InstallMode   string `json:"install_mode"`
	DownloadURL   string `json:"download_url"`
	GitHubAssetID int64  `json:"github_asset_id"`
	Size          int64  `json:"size"`
	SHA256        string `json:"sha256"`
}

// Manifest is the signed description of one release.
type Manifest struct {
	Schema          int     `json:"schema"`
	KeyID           string  `json:"key_id"`
	Version         string  `json:"version"`
	PublishedAt     string  `json:"published_at"`
	ReleaseURL      string  `json:"release_url"`
	ReleaseNotesURL string  `json:"release_notes_url"`
	BaselineVersion string  `json:"baseline_version"`
	Assets          []Asset `json:"assets"`
}

// ParseManifest decodes and validates a manifest document. Unknown top-level
// fields are ignored so later versions can add data without breaking older
// clients, but every known field is validated strictly.
func ParseManifest(raw []byte) (*Manifest, error) {
	if len(raw) == 0 {
		return nil, newErrorf(CodeManifestInvalid, "manifest is empty")
	}
	if len(raw) > MaxManifestBytes {
		return nil, newErrorf(CodeResourceLimit, "manifest is larger than %d bytes", MaxManifestBytes)
	}
	var m Manifest
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	if err := dec.Decode(&m); err != nil {
		return nil, newErrorf(CodeManifestInvalid, "manifest is not valid JSON").WithCause(err)
	}
	if err := m.Validate(); err != nil {
		return nil, err
	}
	return &m, nil
}

// Validate enforces every protocol invariant of the manifest.
func (m *Manifest) Validate() error {
	if m.Schema != ManifestSchema {
		return newErrorf(CodeManifestInvalid, "unsupported manifest schema %d", m.Schema)
	}
	if _, err := ParseSemVer(m.Version); err != nil {
		return newErrorf(CodeManifestInvalid, "manifest version is invalid: %v", err)
	}
	if _, err := ParseSemVer(m.BaselineVersion); err != nil {
		return newErrorf(CodeManifestInvalid, "baseline_version is invalid: %v", err)
	}
	// A draft release has no publication timestamp yet; when present it must be
	// RFC3339 so the UI can render it without guessing.
	if m.PublishedAt != "" {
		if _, err := time.Parse(time.RFC3339, m.PublishedAt); err != nil {
			return newErrorf(CodeManifestInvalid, "published_at must be RFC3339").WithCause(err)
		}
	}
	if err := ValidateReleasePageURL(m.ReleaseURL); err != nil {
		return newErrorf(CodeManifestInvalid, "release_url: %s", messageOf(err))
	}
	if m.ReleaseNotesURL != "" {
		if err := ValidateReleasePageURL(m.ReleaseNotesURL); err != nil {
			return newErrorf(CodeManifestInvalid, "release_notes_url: %s", messageOf(err))
		}
	}
	if len(m.Assets) == 0 {
		return newErrorf(CodeManifestInvalid, "manifest lists no assets")
	}

	names := map[string]bool{}
	tuples := map[string]bool{}
	for i := range m.Assets {
		if err := m.Assets[i].validate(); err != nil {
			return err
		}
		if names[m.Assets[i].Name] {
			return newErrorf(CodeManifestInvalid, "duplicate asset name %q", m.Assets[i].Name)
		}
		names[m.Assets[i].Name] = true
		tuple := m.Assets[i].OS + "/" + m.Assets[i].Arch + "/" + m.Assets[i].InstallMode
		if tuples[tuple] {
			return newErrorf(CodeManifestInvalid, "duplicate asset for %s", tuple)
		}
		tuples[tuple] = true
	}
	return nil
}

func (a *Asset) validate() error {
	if a.Name == "" || len(a.Name) > 160 || !safeAssetName(a.Name) {
		return newErrorf(CodeManifestInvalid, "asset name %q is not a safe file name", a.Name)
	}
	if !supportedOS[a.OS] {
		return newErrorf(CodeManifestInvalid, "asset %q has unsupported os %q", a.Name, a.OS)
	}
	if !supportedArch[a.Arch] {
		return newErrorf(CodeManifestInvalid, "asset %q has unsupported arch %q", a.Name, a.Arch)
	}
	formats, ok := installModeFormats[a.InstallMode]
	if !ok {
		return newErrorf(CodeManifestInvalid, "asset %q has unknown install_mode %q", a.Name, a.InstallMode)
	}
	if !formats[a.Format] {
		return newErrorf(CodeManifestInvalid, "asset %q combines install_mode %q with format %q", a.Name, a.InstallMode, a.Format)
	}
	if a.GitHubAssetID <= 0 {
		return newErrorf(CodeManifestInvalid, "asset %q has no github_asset_id", a.Name)
	}
	if a.Size <= 0 || a.Size > MaxAssetBytes {
		return newErrorf(CodeManifestInvalid, "asset %q declares an unsupported size", a.Name)
	}
	if !validSHA256Hex(a.SHA256) {
		return newErrorf(CodeManifestInvalid, "asset %q has an invalid sha256", a.Name)
	}
	if err := manifestAssetURLValidator(a.DownloadURL, a.Name); err != nil {
		return newErrorf(CodeManifestInvalid, "asset %q download_url is invalid", a.Name)
	}
	return nil
}

func safeAssetName(name string) bool {
	if !isSafeFileName(name) {
		return false
	}
	allowed := "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789._-+"
	for _, r := range name {
		if !strings.ContainsRune(allowed, r) {
			return false
		}
	}
	return true
}

func validSHA256Hex(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, r := range s {
		if !(r >= '0' && r <= '9') && !(r >= 'a' && r <= 'f') {
			return false
		}
	}
	return true
}

// Canonical returns the exact bytes covered by the detached signature.
func (m *Manifest) Canonical() ([]byte, error) {
	raw, err := json.Marshal(m)
	if err != nil {
		return nil, newErrorf(CodeManifestInvalid, "manifest cannot be encoded").WithCause(err)
	}
	return CanonicalizeRawJSON(raw)
}

// VerifySignature validates a detached base64 signature over the canonical
// manifest bytes using the compiled-in key ring.
func VerifySignature(ring KeyRing, raw []byte, sigB64 string) error {
	if len(ring) == 0 {
		return newErrorf(CodeTrustRootMissing, "no update signing key is compiled into this build")
	}
	m, err := ParseManifest(raw)
	if err != nil {
		return err
	}
	sig, err := DecodeSignature([]byte(sigB64))
	if err != nil {
		return err
	}
	canonical, err := CanonicalizeRawJSON(raw)
	if err != nil {
		return err
	}
	return ring.Verify(m.KeyID, canonical, sig)
}

// SelectAsset picks the single asset for a platform. Ambiguity is an error: the
// updater never guesses between two candidates that claim the same role.
func (m *Manifest) SelectAsset(goos, goarch string) (Asset, error) {
	prefs, ok := installPreference[goos]
	if !ok {
		return Asset{}, newErrorf(CodeInstallNotSupported, "platform %q is not supported", goos)
	}
	for _, mode := range prefs {
		var matches []Asset
		for _, a := range m.Assets {
			if a.OS == goos && a.Arch == goarch && a.InstallMode == mode {
				matches = append(matches, a)
			}
		}
		switch len(matches) {
		case 0:
			continue
		case 1:
			return matches[0], nil
		default:
			return Asset{}, newErrorf(CodeAssetMismatch, "multiple %s/%s assets claim install_mode %q", goos, goarch, mode)
		}
	}
	return Asset{}, newErrorf(CodeAssetNotFound, "no asset for %s/%s", goos, goarch)
}

// SupportsAutoInstall reports whether an install mode allows in-app installation.
func SupportsAutoInstall(mode string) bool {
	return mode == InstallAppBundle || mode == InstallNSIS || mode == InstallPortable
}
