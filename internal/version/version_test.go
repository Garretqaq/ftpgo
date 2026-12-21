package version

import "testing"

func withBuild(t *testing.T, ver, mode, commit string) {
	t.Helper()
	prevVer, prevMode, prevCommit := Version, BuildMode, Commit
	Version, BuildMode, Commit = ver, mode, commit
	t.Cleanup(func() { Version, BuildMode, Commit = prevVer, prevMode, prevCommit })
}

func TestDisplay(t *testing.T) {
	withBuild(t, "0.3.0", ModeRelease, "abc1234")
	if got := Display(); got != "0.3.0" {
		t.Errorf("release display = %q", got)
	}
	withBuild(t, "dev", ModeDev, "abc1234")
	if got := Display(); got != "dev+abc1234" {
		t.Errorf("dev display = %q", got)
	}
	withBuild(t, "", ModeDev, "")
	if got := Display(); got != ModeDev {
		t.Errorf("empty display = %q", got)
	}
}

func TestModeAndCapabilities(t *testing.T) {
	withBuild(t, "0.3.0", ModeRelease, "")
	if !IsRelease() || IsDev() {
		t.Fatal("a release build must report release capabilities")
	}
	withBuild(t, "0.3.0-rc.1", ModeValidation, "")
	if IsRelease() || IsDev() || Mode() != ModeValidation {
		t.Fatal("a validation build must not claim release capabilities")
	}
	withBuild(t, "0.3.0", "unexpected", "")
	if Mode() != ModeDev {
		t.Fatal("unknown build modes must fail closed to dev")
	}
	withBuild(t, "dev", ModeRelease, "")
	if !IsDev() {
		t.Fatal("a dev version is a dev build regardless of the mode")
	}
}
