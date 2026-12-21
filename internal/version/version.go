// Package version carries the version identity and capability mode compiled
// into FtpGo and its updater.
//
// Release tag is the single source of truth: scripts/apply_version.sh rewrites
// this file from the tag before a release build, so the About screen, the
// update protocol, the updater binary and the release manifest all agree.
package version

import "strings"

// Build capability modes. A release manifest can never change these: they are
// decided by the compile step (design Q106).
const (
	// ModeDev is a local development build. It never talks to the production
	// update source and never installs anything for real.
	ModeDev = "dev"
	// ModeValidation is a pre-release build that uses the validation signing
	// key and test releases, and may perform real test installs.
	ModeValidation = "validation"
	// ModeRelease is a production build: fixed official source, production
	// public key, automatic installation allowed.
	ModeRelease = "release"
)

// Version, BuildMode and Commit are declared in version_gen.go, which
// scripts/apply_version.sh rewrites from the Release tag before a release build.

// IsDev reports whether this is an unrereleased development build.
func IsDev() bool { return Version == ModeDev || BuildMode == ModeDev }

// IsRelease reports whether this build may use the production update source.
func IsRelease() bool { return BuildMode == ModeRelease }

// Display returns the version string shown in the About panel.
func Display() string {
	v := strings.TrimSpace(Version)
	if v == "" {
		v = ModeDev
	}
	if Commit != "" && (v == ModeDev || BuildMode == ModeDev) {
		return v + "+" + Commit
	}
	return v
}

// Mode normalises BuildMode to one of the three known modes.
func Mode() string {
	switch BuildMode {
	case ModeRelease, ModeValidation:
		return BuildMode
	default:
		return ModeDev
	}
}
