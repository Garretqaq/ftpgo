#!/usr/bin/env python3
"""Builds the update manifest that the desktop client verifies.

The manifest is the only machine-readable description of a release: every asset
carries its platform, architecture, format, install mode, GitHub asset id, size
and SHA-256, and the whole document is signed with a detached Ed25519 signature
by `ftpgo-manifest sign` (see cmd/ftpgo-manifest).

Publishing happens in two steps, because GitHub asset ids only exist after the
upload:

  1. upload the build artifacts to the release,
  2. read the release back from the API, build and sign the manifest here, then
     upload `update-manifest.json` and `update-manifest.json.sig`.

Usage:
  update_manifest.py build --tag v0.3.0 --assets-dir release-assets \
      --release-json release.json --out release-assets/update-manifest.json \
      [--key-id release-1] [--baseline 0.3.0] [--auto-install darwin,linux]
  update_manifest.py verify-vectors
  update_manifest.py canonicalize --file manifest.json
"""

from __future__ import annotations

import argparse
import datetime
import hashlib
import json
import os
import re
import sys

SCHEMA = 1
MAX_ASSET_BYTES = 1 << 30

MANIFEST_NAME = "update-manifest.json"
SIGNATURE_NAME = "update-manifest.json.sig"


# --------------------------------------------------------------------------- #
# RFC 8785 canonicalisation
#
# Implemented independently from the Go client, and cross-checked against the
# shared vectors in internal/updater/testdata/jcs_vectors.json. Both sides must
# agree byte for byte or signatures stop verifying (design Q105).
# --------------------------------------------------------------------------- #
def canonical_json(value) -> str:
    return _write(value)


def _write(value) -> str:
    if value is None:
        return "null"
    if value is True:
        return "true"
    if value is False:
        return "false"
    if isinstance(value, int):
        return str(value)
    if isinstance(value, float):
        raise ValueError("canonical JSON only supports integers")
    if isinstance(value, str):
        return _string(value)
    if isinstance(value, list):
        return "[" + ",".join(_write(item) for item in value) + "]"
    if isinstance(value, dict):
        keys = sorted(value.keys(), key=lambda key: key.encode("utf-16-be"))
        return "{" + ",".join(_string(key) + ":" + _write(value[key]) for key in keys) + "}"
    raise ValueError(f"unsupported value type {type(value)!r}")


def _string(value: str) -> str:
    out = ['"']
    for char in value:
        code = ord(char)
        if char == '"':
            out.append('\\"')
        elif char == "\\":
            out.append("\\\\")
        elif char == "\b":
            out.append("\\b")
        elif char == "\f":
            out.append("\\f")
        elif char == "\n":
            out.append("\\n")
        elif char == "\r":
            out.append("\\r")
        elif char == "\t":
            out.append("\\t")
        elif code < 0x20:
            out.append("\\u%04x" % code)
        else:
            out.append(char)
    out.append('"')
    return "".join(out)


# --------------------------------------------------------------------------- #
# Asset classification
# --------------------------------------------------------------------------- #
# install_mode values are fixed by the protocol; the client never infers a mode
# from a file name, so this table is the single place that decides it.
ASSET_PATTERNS = (
    (re.compile(r"^ftpgo-(?P<version>[0-9][^-]*)-darwin-(?P<arch>arm64|amd64)\.zip$"), "darwin", "zip", "app_bundle"),
    (re.compile(r"^ftpgo-(?P<version>[0-9][^-]*)-darwin-(?P<arch>arm64|amd64)\.dmg$"), "darwin", "dmg", "manual"),
    (re.compile(r"^ftpgo-(?P<version>[0-9][^-]*)-windows-(?P<arch>arm64|amd64)-setup\.exe$"), "windows", "exe", "nsis"),
    (re.compile(r"^ftpgo-(?P<version>[0-9][^-]*)-windows-(?P<arch>arm64|amd64)\.zip$"), "windows", "zip", "manual"),
    (re.compile(r"^ftpgo-(?P<version>[0-9][^-]*)-linux-(?P<arch>arm64|amd64)\.tar\.gz$"), "linux", "tar.gz", "portable"),
    (re.compile(r"^ftpgo-(?P<version>[0-9][^-]*)-linux-(?P<arch>arm64|amd64)\.deb$"), "linux", "deb", "manual"),
    (re.compile(r"^ftpgo-(?P<version>[0-9][^-]*)-linux-(?P<arch>arm64|amd64)\.rpm$"), "linux", "rpm", "manual"),
)

PLATFORMS = ("darwin", "windows", "linux")
ARCHES = ("arm64", "amd64")
AUTO_INSTALL_MODES = {"app_bundle", "nsis", "portable"}

# When a platform cannot install automatically, the manifest still advertises one
# download per platform/arch so the UI can offer a manual install. The manifest is
# never ambiguous: exactly one manual asset is published per platform/arch, picked
# in this order. Everything else stays on the release page for humans.
MANUAL_PREFERENCE = {
    # macOS users expect a disk image; the zip stays available on the release page.
    ("darwin", "dmg"): 0,
    ("darwin", "zip"): 1,
    ("windows", "exe"): 0,
    ("windows", "zip"): 1,
    ("linux", "tar.gz"): 0,
    ("linux", "deb"): 1,
    ("linux", "rpm"): 2,
}


def classify_asset(name: str, version: str):
    """Returns (os, arch, format, install_mode) or None for ignored files."""
    for pattern, platform, fmt, mode in ASSET_PATTERNS:
        match = pattern.match(name)
        if not match:
            continue
        if match.group("version") != version:
            raise SystemExit(f"error: asset {name!r} is not versioned {version}")
        return platform, match.group("arch"), fmt, mode
    return None


def parse_sha256_sums(path: str) -> dict:
    """Reads a sha256sum-style file into {name: digest}."""
    sums = {}
    with open(path, encoding="utf-8") as handle:
        for line in handle:
            parts = line.strip().split()
            if len(parts) != 2:
                continue
            digest, name = parts[0].lower(), parts[1].lstrip("*")
            if re.fullmatch(r"[0-9a-f]{64}", digest):
                sums[name] = digest
    return sums


def sha256_file(path: str) -> str:
    digest = hashlib.sha256()
    with open(path, "rb") as handle:
        for chunk in iter(lambda: handle.read(1 << 20), b""):
            digest.update(chunk)
    return digest.hexdigest()


def load_release(path: str) -> dict:
    with open(path, encoding="utf-8") as handle:
        return json.load(handle)


def build_manifest(args) -> dict:
    version = args.version or args.tag.lstrip("v")
    release = load_release(args.release_json)
    api_assets = {asset["name"]: asset for asset in release.get("assets", [])}
    auto_install = {p.strip() for p in args.auto_install.split(",") if p.strip()}
    # A rebuild of an already published release has no local artifacts; the
    # checksums then come from the published SHA256SUMS.txt.
    sums = parse_sha256_sums(args.sha256_sums) if args.sha256_sums else {}

    candidates = []
    seen = set()
    for name in sorted(api_assets):
        if name in (MANIFEST_NAME, SIGNATURE_NAME):
            continue
        classified = classify_asset(name, version)
        if classified is None:
            continue
        platform, arch, fmt, mode = classified
        if mode in AUTO_INSTALL_MODES and platform not in auto_install:
            # No platform signing material is configured, so this asset can only
            # be installed by hand: fail closed (design Q16).
            mode = "manual"
        api_asset = api_assets[name]
        api_size = int(api_asset["size"])
        local_path = os.path.join(args.assets_dir, name)
        digest = sums.get(name)
        if os.path.exists(local_path):
            size = os.path.getsize(local_path)
            local_digest = sha256_file(local_path)
            if digest and digest != local_digest:
                raise SystemExit(f"error: {name} does not match SHA256SUMS.txt")
            digest = local_digest
        else:
            size = api_size
            if not digest:
                raise SystemExit(f"error: {name} is neither next to the script nor in SHA256SUMS.txt")
        if size <= 0 or size > MAX_ASSET_BYTES:
            raise SystemExit(f"error: {name} has an unsupported size {size}")
        if api_size != size:
            raise SystemExit(f"error: {name} size differs from the uploaded asset")
        candidates.append(
            {
                "name": name,
                "os": platform,
                "arch": arch,
                "format": fmt,
                "install_mode": mode,
                "download_url": api_asset["browser_download_url"],
                "github_asset_id": int(api_asset["id"]),
                "size": size,
                "sha256": digest,
            }
        )

    # Automatic modes are unique by construction; manual downloads are narrowed to
    # the single preferred format per platform/arch.
    assets = [asset for asset in candidates if asset["install_mode"] != "manual"]
    manual_groups = {}
    for asset in candidates:
        if asset["install_mode"] != "manual":
            continue
        key = (asset["os"], asset["arch"])
        manual_groups.setdefault(key, []).append(asset)
    for (platform, arch), group in manual_groups.items():
        group.sort(key=lambda a: MANUAL_PREFERENCE.get((a["os"], a["format"]), 99))
        assets.append(group[0])

    keys = set()
    for asset in assets:
        key = (asset["os"], asset["arch"], asset["install_mode"])
        if key in keys:
            raise SystemExit(f"error: two assets claim {asset['os']}/{asset['arch']}/{asset['install_mode']}")
        keys.add(key)

    if not assets:
        raise SystemExit("error: no update assets were found")

    missing = [
        f"{platform}/{arch}"
        for platform in PLATFORMS
        for arch in ARCHES
        if not any(a["os"] == platform and a["arch"] == arch for a in assets)
    ]
    if missing:
        raise SystemExit("error: release is missing assets for " + ", ".join(missing))

    html_url = release.get("html_url") or f"https://github.com/Garretqaq/ftpgo/releases/tag/{args.tag}"
    published_at = release.get("published_at") or ""
    if not published_at:
        # A draft release has no publication timestamp yet; record when the
        # manifest was built so the field stays a valid RFC3339 timestamp.
        published_at = datetime.datetime.now(datetime.timezone.utc).replace(microsecond=0).isoformat().replace("+00:00", "Z")
    return {
        "schema": SCHEMA,
        "key_id": args.key_id,
        "version": version,
        "published_at": published_at,
        "release_url": html_url,
        "release_notes_url": html_url,
        "baseline_version": args.baseline or version,
        "assets": assets,
    }


def cmd_build(args) -> int:
    manifest = build_manifest(args)
    payload = json.dumps(manifest, ensure_ascii=False, indent=2) + "\n"
    with open(args.out, "w", encoding="utf-8") as handle:
        handle.write(payload)
    print(f"wrote {args.out} with {len(manifest['assets'])} assets")
    for asset in manifest["assets"]:
        print(f"  {asset['os']}/{asset['arch']:<5} {asset['install_mode']:<11} {asset['name']}")
    return 0


def cmd_verify_vectors(args) -> int:
    repo_root = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
    path = os.path.join(repo_root, "internal", "updater", "testdata", "jcs_vectors.json")
    with open(path, encoding="utf-8") as handle:
        vectors = json.load(handle)
    failures = 0
    for vector in vectors:
        got = canonical_json(vector["input"])
        if got != vector["canonical"]:
            failures += 1
            print(f"FAIL {vector['name']}\n  got:  {got}\n  want: {vector['canonical']}", file=sys.stderr)
    if failures:
        print(f"{failures} canonicalisation vector(s) failed", file=sys.stderr)
        return 1
    print(f"ok: {len(vectors)} canonicalisation vectors")
    return 0


def cmd_canonicalize(args) -> int:
    with open(args.file, encoding="utf-8") as handle:
        document = json.load(handle)
    print(canonical_json(document))
    return 0


def main(argv) -> int:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    subparsers = parser.add_subparsers(dest="command", required=True)

    build = subparsers.add_parser("build", help="build the update manifest")
    build.add_argument("--tag", required=True)
    build.add_argument("--version", default=None)
    build.add_argument("--assets-dir", required=True)
    build.add_argument("--release-json", required=True, help="gh api output for the release")
    build.add_argument("--out", required=True)
    build.add_argument("--key-id", default="release-1")
    build.add_argument("--baseline", default=None)
    build.add_argument("--auto-install", default="", help="platforms with verified native signatures")
    build.add_argument("--sha256-sums", default=None, help="sha256sum file for published assets")
    build.set_defaults(func=cmd_build)

    vectors = subparsers.add_parser("verify-vectors", help="check the shared canonicalisation vectors")
    vectors.set_defaults(func=cmd_verify_vectors)

    canonicalize = subparsers.add_parser("canonicalize", help="print the canonical form of a document")
    canonicalize.add_argument("--file", required=True)
    canonicalize.set_defaults(func=cmd_canonicalize)

    args = parser.parse_args(argv)
    return args.func(args)


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
