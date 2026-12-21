<p align="center">
  <a href="./README.md">简体中文</a> | <strong>English</strong>
</p>

<p align="center">
  <img src="./assets/readme/hero.png" width="100%" alt="FtpGo — Zero-CGO cross-platform multi-session FTP, FTPS, and SFTP desktop client built with Go (MyGo) and React">
</p>

<p align="center">
  Multi-session <strong>FTP</strong>, <strong>FTPS</strong>, and <strong>SFTP</strong> desktop client built with pure Go (<a href="https://mygo.run">MyGo</a>) and React 19.<br>
  Dual-pane transfers, isolated browse/transfer pools, server-side directory caching, and a built-in CodeMirror 6 editor.
</p>

---

## Screenshots

<p align="center">
  <img src="./assets/readme/screenshot-workspace.png" width="100%" alt="FtpGo dual-pane local and remote workspace in dark theme with live transfer queue progress">
  <br>
  <em>Dual-pane workspace (Local ↔ Remote) with cached directory browsing and live transfer queue</em>
</p>

<table>
  <tr>
    <td width="50%" align="center">
      <img src="./assets/readme/screenshot-sites.png" width="100%" alt="FtpGo site manager in light theme showing grouped FTP, FTPS, and SFTP hosts with environment tags">
      <br>
      <em>Multi-protocol Site Manager (Light Theme)</em>
    </td>
    <td width="50%" align="center">
      <img src="./assets/readme/screenshot-editor.png" width="100%" alt="FtpGo built-in CodeMirror 6 modal editing a remote YAML deployment file with syntax highlighting">
      <br>
      <em>Built-in CodeMirror 6 Remote Editor</em>
    </td>
  </tr>
</table>

---

## Why FtpGo

Most lightweight file transfer tools freeze directory navigation during large uploads or choke on directories with tens of thousands of entries. FtpGo separates the UI, control sessions, and transfer pools into clean Go services bridged over MyGo's zero-CGO WebView runtime:

- **Protocols & Security** — Supports **FTP**, **FTPS** (explicit & implicit TLS, optional self-signed certificate toggle), **SFTP** (password, private key + passphrase, `ssh-agent`, and TOFU host key verification), and **WebDAV** (HTTP/HTTPS with Basic/Digest negotiated from the server challenge; credentials are only sent over `https://`). Every protocol shares one `protocol.Client` contract and capability declaration, with active/passive mode, UTF-8 / GBK filename transcoding, hidden-file listing toggle (`forceListHidden`), and configurable keepalive + auto-reconnect.
- **Multi-Session Workspace** — Manage multiple servers in independent tabs with environment color tags (`prod`, `staging`, `test`), collapsible site groups, quick search, drag-and-drop file upload from the OS, remote permission editing (`chmod`), and sanitized site import/export. Switch between **Dual Pane** (local ↔ remote) and **Single Pane** (remote-only) anytime.
- **Smooth Large-Directory Browsing** — Browse sessions run independently from transfer workers and pass through an in-memory `DirCache` (`90s` TTL, up to `16` directories / `500,000` entries) with server-side pagination (`300` entries/page), filtering, and sorting, paired with `@tanstack/react-virtual` in the UI.
- **Concurrent Transfer Engine** — Per-site connection pools with configurable concurrency (`1–8`, default `3`), pause/resume (`REST`/offset), automatic retry with backoff, and duplicate conflict policies (`ask`, `overwrite`, `skip`, `rename`, `overwrite_newer`, with apply-to-all). Inspect live speed, ETA, and raw FTP/SFTP command logs in the bottom drawer.
- **Built-in Preview & CodeMirror 6 Editor** — Preview local and remote images (up to `10 MB`) and edit text/code files (up to `2 MB`) directly in-app with syntax highlighting for JSON, YAML, Markdown, HTML/Vue/Svelte, XML/SVG, CSS/SCSS/Less, and JS/TS/JSX/TSX, search & replace, go-to-line, LF/CRLF detection, and pre-save modification time conflict checks.
- **Native Desktop Integration** — Native app menus, window bounds persistence, quit confirmation when transfers are active, Light / Dark / System themes, and bilingual UI (Chinese & English).

---

## How It Works

<p align="center">
  <img src="./assets/readme/architecture.svg" width="100%" alt="FtpGo architecture showing React WebView UI connected through MyGo typed bindings to separated Browse and Transfer connection pools and atomic JSON storage">
</p>

1. **Separated Lanes** — `SessionManager` holds control connections dedicated to directory listing, `stat`, `chmod`, rename, and delete, while `TransferEngine` maintains per-site worker pools so transfers never stall browsing.
2. **Typed Go ↔ TypeScript Bridge** — Go services (`SiteService`, `SessionService`, `LocalFSService`, `TransferService`, `EditorService`, `AppService`) bind directly to `src/mygo.ts` via `mygo generate`, streaming throttled progress, conflict prompts, host-key verification, and command logs to Zustand stores.
3. **Atomic Local Storage** — Persistent data is written atomically via temp-file + rename under your OS user config directory (`os.UserConfigDir()/FtpGo`): `sites.json`, `credentials.json`, `known_hosts.json`, and `settings.json`.

---

## Quick Start

### Prerequisites

- **Go 1.27+** (module targets `go 1.27.5`)
- **Bun** (package manager & frontend build)
- **MyGo CLI** (`mygo-cli` is included in `devDependencies`; ensure system WebView requirements are met: macOS 13+ WKWebView, Windows WebView2, or Linux GTK 4.14+ / WebKitGTK 6.0)

### Run in Development

```bash
git clone https://github.com/Garretqaq/ftpgo.git
cd ftpgo
bun install
bun run dev
```

### Common Commands

| Command | Purpose |
| --- | --- |
| `bun run dev` | Start Vite dev server and launch the FtpGo MyGo desktop window |
| `bun run build` | Type-check, build `dist/`, and bundle the standalone desktop app into `build/` |
| `bun run generate` | Regenerate TypeScript bindings in `src/mygo.ts` from Go services |
| `bun run typecheck` | Run TypeScript type checking (`tsc --noEmit`) |
| `go test ./...` | Run Go unit tests across protocol, session, store, transfer, and service packages |

---

## Keyboard Shortcuts

<details>
<summary>Expand full desktop shortcut table (macOS uses <code>Cmd</code>, Windows/Linux use <code>Ctrl</code>)</summary>

| Shortcut | Action |
| --- | --- |
| `Cmd/Ctrl + T` | Open new connection tab |
| `Cmd/Ctrl + W` | Close current tab |
| `Cmd/Ctrl + R` / `F5` | Refresh focused pane |
| `Cmd/Ctrl + F` | Focus file filter input |
| `Cmd/Ctrl + L` | Edit current path bar |
| `Cmd/Ctrl + B` | Toggle sites sidebar |
| `Cmd/Ctrl + \` | Switch Dual Pane / Single Pane |
| `Cmd/Ctrl + J` | Toggle bottom transfer & log drawer |
| `Cmd/Ctrl + ,` | Open settings |
| `Cmd/Ctrl + Shift + N` | Create new folder in focused pane |
| `Cmd/Ctrl + A` | Select all items in focused pane |
| `Tab` | Switch focus between Local and Remote panes (Dual mode) |
| `Space` | Preview / edit selected file |
| `F2` / `Enter` (macOS) | Rename selected item |
| `Delete` / `Cmd + Backspace` (macOS) | Delete selected items |
| `Backspace` / `Cmd + ↑` / `Alt + ↑` | Navigate to parent directory |

</details>

---

## Project Structure & Scope

```text
ftpgo/
├── main.go                 # MyGo app entry, native menus, file drop & quit guards
├── mygo.config.ts          # MyGo build & binding configuration
├── internal/
│   ├── model/              # Shared site, entry, transfer, preview & settings structs
│   ├── protocol/           # FTP/FTPS (jlaffaye/ftp + GBK) & SFTP (pkg/sftp) clients
│   ├── session/            # Browse session lifecycle & in-memory DirCache
│   ├── transfer/           # Per-site concurrent transfer pool, resume & conflict handling
│   ├── service/            # MyGo-bound Go services & real-time event emitters
│   └── store/              # Atomic JSON persistence & sanitized site import/export
├── src/                    # React 19 + Tailwind CSS + Zustand + CodeMirror 6 UI
├── assets/readme/          # Project-native SVG assets for README
└── docs/DESIGN.md          # Original architecture & UI design specification
```

### Current Scope & Notes

- **Supported protocols**: FTP, FTPS (explicit/implicit), SFTP, and WebDAV (no resumable uploads or `LOCK/UNLOCK`). Object storage (S3/OSS), HTTP/SOCKS5 proxies, SSH jump hosts, directory sync diffing, and background tray mode are not included yet.
- **Credential storage**: Passwords and passphrases are stored locally in `credentials.json` inside the user config directory and automatically stripped when exporting site configs.
