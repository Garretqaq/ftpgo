#!/usr/bin/env python3
"""Generate Motty-style Chinese GitHub Release notes for FtpGo.

Usage:
  python3 scripts/gen_release_notes.py <tag> [assets_dir]

Behavior:
  1. If docs/releases/<tag>.md exists, uses its body as the changelog section.
  2. Otherwise, auto-categorizes commits since the previous v* tag into:
     新功能 (feat) / 改进 (perf, refactor, style, docs, chore, build, ci) / 修复 (fix).
  3. Appends the platform installation table matched against actual files in assets_dir
     (or standard expected filenames when assets_dir is omitted) plus Go/MyGo build metadata.
"""

from __future__ import annotations

import pathlib
import re
import subprocess
import sys


ROOT = pathlib.Path(__file__).resolve().parent.parent


def run_git(*args: str) -> str:
    res = subprocess.run(
        ["git", *args],
        cwd=ROOT,
        capture_output=True,
        text=True,
        check=False,
    )
    return res.stdout.strip() if res.returncode == 0 else ""


def find_prev_tag(current_tag: str) -> str:
    tags_raw = run_git("tag", "--list", "v*", "--sort=-v:refname")
    tags = [t.strip() for t in tags_raw.splitlines() if t.strip()]
    for tag in tags:
        if tag != current_tag:
            return tag
    return ""


def parse_commits(prev_tag: str, current_tag: str) -> tuple[list[str], list[str], list[str]]:
    rev_range = f"{prev_tag}..HEAD" if prev_tag else "HEAD"
    if current_tag and run_git("rev-parse", "--verify", f"refs/tags/{current_tag}"):
        rev_range = f"{prev_tag}..{current_tag}" if prev_tag else current_tag

    raw = run_git("log", rev_range, "--no-merges", "--pretty=format:%s")
    features: list[str] = []
    improvements: list[str] = []
    fixes: list[str] = []

    cc_re = re.compile(r"^([a-zA-Z]+)(?:\(([^)]+)\))?(!)?:\s*(.+)$")

    for line in raw.splitlines():
        subject = line.strip()
        if not subject:
            continue
        m = cc_re.match(subject)
        if m:
            kind = m.group(1).lower()
            scope = m.group(2)
            desc = m.group(4).strip()
            entry = f"{scope}：{desc}" if scope else desc
            if kind == "feat":
                features.append(entry)
            elif kind == "fix":
                fixes.append(entry)
            elif kind in {"perf", "refactor", "style", "improve", "docs", "build", "chore", "ci"}:
                improvements.append(entry)
            else:
                improvements.append(entry)
        else:
            improvements.append(subject)

    return features, improvements, fixes


def detect_mygo_and_go() -> tuple[str, str]:
    go_mod = ROOT / "go.mod"
    go_ver = ""
    mygo_ver = ""
    if go_mod.is_file():
        text = go_mod.read_text(encoding="utf-8")
        m_go = re.search(r"^go\s+(\S+)", text, re.M)
        if m_go:
            go_ver = m_go.group(1)
        m_mygo = re.search(r"github\.com/egoist/mygo\s+(\S+)", text)
        if m_mygo:
            mygo_ver = m_mygo.group(1)
    return mygo_ver, go_ver


def find_matching(files: list[str], *patterns: str) -> list[str]:
    matched: list[str] = []
    for pat in patterns:
        rx = re.compile(pat)
        for name in sorted(files):
            if rx.search(name) and name not in matched:
                matched.append(name)
    return matched


def build_install_table(version: str, assets_dir: pathlib.Path | None) -> str:
    files: list[str] = []
    if assets_dir and assets_dir.is_dir():
        files = [p.name for p in assets_dir.iterdir() if p.is_file()]

    rows: list[tuple[str, list[str]]] = [
        (
            "macOS (Apple Silicon)",
            find_matching(files, r"darwin-arm64\.dmg$") or [f"ftpgo-{version}-darwin-arm64.dmg"],
        ),
        (
            "macOS (Intel)",
            find_matching(files, r"darwin-amd64\.dmg$") or [f"ftpgo-{version}-darwin-amd64.dmg"],
        ),
        (
            "Windows (x64)",
            find_matching(files, r"windows-amd64-setup\.exe$") or [f"ftpgo-{version}-windows-amd64-setup.exe"],
        ),
        (
            "Windows (ARM64)",
            find_matching(files, r"windows-arm64-setup\.exe$") or [f"ftpgo-{version}-windows-arm64-setup.exe"],
        ),
        (
            "Linux (x64)",
            find_matching(files, r"amd64\.deb$", r"x86_64\.rpm$")
            or [f"ftpgo_{version}_amd64.deb", f"ftpgo-{version}-1.x86_64.rpm"],
        ),
        (
            "Linux (ARM64)",
            find_matching(files, r"arm64\.deb$", r"aarch64\.rpm$")
            or [f"ftpgo_{version}_arm64.deb", f"ftpgo-{version}-1.aarch64.rpm"],
        ),
    ]

    lines = [
        "### 安装",
        "",
        "| 平台 | 包 |",
        "| --- | --- |",
    ]
    for platform_label, pkgs in rows:
        pkg_cell = "、".join(f"`{p}`" for p in pkgs)
        lines.append(f"| {platform_label} | {pkg_cell} |")
    return "\n".join(lines)


def main() -> int:
    if len(sys.argv) < 2:
        print("usage: gen_release_notes.py <tag> [assets_dir]", file=sys.stderr)
        return 2

    tag = sys.argv[1].strip()
    version = tag[1:] if tag.startswith("v") else tag
    assets_dir = pathlib.Path(sys.argv[2]).resolve() if len(sys.argv) >= 3 else None

    manual_file = ROOT / "docs" / "releases" / f"{tag}.md"
    sections: list[str] = []

    if manual_file.is_file():
        body = manual_file.read_text(encoding="utf-8").strip()
        if body:
            sections.append(body)
    else:
        prev_tag = find_prev_tag(tag)
        features, improvements, fixes = parse_commits(prev_tag, tag)

        if features:
            sections.append("### 新功能\n\n" + "\n".join(f"- {item}" for item in features))
        if improvements:
            sections.append("### 改进\n\n" + "\n".join(f"- {item}" for item in improvements))
        if fixes:
            sections.append("### 修复\n\n" + "\n".join(f"- {item}" for item in fixes))
        if not sections:
            sections.append(f"### 变更\n\n- 发布 FtpGo {tag} 正式版本。")

    sections.append(build_install_table(version, assets_dir))

    mygo_ver, go_ver = detect_mygo_and_go()
    meta_parts: list[str] = []
    if mygo_ver:
        meta_parts.append(f"`egoist/mygo {mygo_ver}`")
    if go_ver:
        meta_parts.append(f"`Go {go_ver}`")
    if meta_parts:
        sections.append(f"Built against {' · '.join(meta_parts)}.")

    print("\n\n".join(sections))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
