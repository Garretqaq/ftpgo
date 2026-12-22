#!/usr/bin/env bash
# Verifies that a built platform directory contains the app, the updater helper,
# the expected architecture and the expected version. The release workflow runs
# it before anything is uploaded, so a missing, mis-architected or mis-versioned
# updater fails the release instead of reaching users (design Q121).
#
# Usage: scripts/verify_artifacts.sh <platform> <arch> <build-dir> [version]
#   platform: darwin | linux | windows
set -euo pipefail

platform="${1:?usage: verify_artifacts.sh <platform> <arch> <build-dir> [version]}"
arch="${2:?missing arch}"
dir="${3:?missing build directory}"
version="${4:-}"

fail() { echo "error: $*" >&2; exit 1; }

[ -d "$dir" ] || fail "build directory '${dir}' does not exist"

updater_name="ftpgo-updater"
[ "$platform" = "windows" ] && updater_name="ftpgo-updater.exe"

case "$arch" in
  arm64) arch_pattern='arm64|aarch64|ARM64' ;;
  amd64) arch_pattern='x86_64|x86-64|AMD64' ;;
  *) fail "unsupported arch '${arch}'" ;;
esac

check_binary() {
  local path="$1" label="$2"
  [ -f "$path" ] || fail "${label} is missing at ${path}"
  if [ "$platform" != "windows" ]; then
    [ -x "$path" ] || fail "${label} is not executable: ${path}"
  fi
  if command -v file >/dev/null 2>&1; then
    local info
    info="$(file -b "$path")"
    echo "$info" | grep -Eq "$arch_pattern" || fail "${label} has the wrong architecture: ${info}"
  fi
  echo "ok: ${label} (${path})"
}

case "$platform" in
  darwin)
    app="$(find "$dir" -maxdepth 1 -name '*.app' -type d | head -n 1)"
    [ -n "$app" ] || fail "no .app bundle in ${dir}"
    check_binary "${app}/Contents/Resources/${updater_name}" "macOS updater"
    if command -v codesign >/dev/null 2>&1; then
      codesign --verify --strict --deep "$app" || fail "${app} failed codesign verification"
      echo "ok: codesign valid (${app})"
    fi
    dmg="$(find "$dir" -maxdepth 1 -name '*.dmg' | head -n 1)"
    [ -n "$dmg" ] || fail "no .dmg image in ${dir}"
    echo "ok: disk image (${dmg})"
    ;;
  linux)
    check_binary "${dir}/${updater_name}" "Linux updater"
    # The portable archive is what updates itself, so it must carry the helper.
    archive="$(find "$dir" -maxdepth 1 -name '*.tar.gz' | head -n 1)"
    if [ -n "$archive" ]; then
      # Read the listing into a variable first: under `set -o pipefail`,
      # `tar | grep -q` reports the SIGPIPE grep causes as a tar failure.
      listing="$(tar -tzf "$archive")" || fail "portable archive $(basename "$archive") cannot be read"
      printf '%s\n' "$listing" | grep -Eq '(^|/)ftpgo-updater$' \
        || fail "portable archive $(basename "$archive") does not contain the updater"
      echo "ok: portable archive contains the updater"
    fi
    ;;
  windows)
    check_binary "${dir}/${updater_name}" "Windows updater"
    ;;
  *)
    fail "unsupported platform '${platform}'"
    ;;
esac

# The compiled identity must match the tag the release is built from; otherwise
# the app, the updater and the manifest would disagree about the version.
if [ -n "$version" ]; then
  repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
  grep -q "var Version = \"${version}\"" "${repo_root}/internal/version/version_gen.go" \
    || fail "internal/version/version_gen.go does not declare ${version}; run scripts/apply_version.sh first"
  echo "ok: version ${version}"
fi

echo "artifacts for ${platform}/${arch} look sane"
