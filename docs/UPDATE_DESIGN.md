# FtpGo 自动更新设计基线

> 状态：实现契约。本文件是自动更新的正式设计基线（Issue #8）。
> 后续任何实现改动如果影响本文档中的安全假设、协议字段、状态机、平台策略或发布流程，
> 必须先修改本文档，再修改代码。

相关 Issue：

| Issue | 范围 |
| :--- | :--- |
| #8 | 本设计基线 |
| #9 | 版本身份与发布产物契约 |
| #10 | 签名 manifest 与手动检查更新 |
| #11 | 更新设置、后台调度与状态展示 |
| #12 | 下载、断点续传与完整性验证 |
| #13 | updater 事务、健康握手与安全回滚 |
| #14 | macOS 应用包自动更新 |
| #15 | Windows 安装器自动更新 |
| #16 | 三平台生产发布与端到端验收 |

---

## 1. 范围

- 更新对象：FtpGo 桌面应用自身（Go/MyGo 二进制、应用包与随包前端资源）。
- 三种平台：macOS、Windows、Linux。
- 更新源：固定仓库 `Garretqaq/ftpgo` 的 GitHub Releases，稳定版本、SemVer、不降级。
- 用户数据零接触：站点、凭据、设置、传输记录、SSH known-hosts 永不进入更新包或更新逻辑。
- 更新内容包括：检查、下载、校验、安装、启动健康检查、失败回滚、设置与状态 UI、CI 发布流程。

非目标：

- 不实现增量/差分更新（第一版整包替换）。
- 不实现静默安装（安装必须由用户明确确认）。
- 不实现远程开关控制安装能力（能力由构建模式决定）。
- 不支持从任意镜像、任意 URL 或第三方更新服务获取更新。

---

## 2. 版本身份与构建模式

**单一版本输入**：Release tag。`scripts/apply_version.sh <tag> <mode>` 是唯一入口：

- 校验 tag 为 `vX.Y.Z[-pre][+build]`；
- 重写 `internal/version/version_gen.go`（`Version`、`BuildMode`、`Commit`）；
- 打印 `FTPGO_VERSION`，`mygo.config.ts` 从该环境变量读取 `version`，避免 bundle 元数据与 About 面板漂移；
- 未注入版本时，本地构建保持 `dev`。

**构建模式**（编译期常量，远程 manifest 与用户配置都无法改变）：

| 模式 | 更新源 | 信任根 | 安装能力 |
| :--- | :--- | :--- | :--- |
| `dev` | 仅本地测试 manifest（`FTPGO_UPDATE_DEV_MANIFEST`） | `FTPGO_UPDATE_DEV_PUBKEY`（仅非 release 生效） | 禁止真实安装 |
| `validation` | 测试 Release / 本地源 | 编译期公钥集合 | 允许真实测试安装 |
| `release` | 固定官方仓库 | 编译期 `productionPublicKeys` | 允许自动安装 |

版本展示：`internal/version.Display()`；`AppService.GetAppInfo().Version` 读取该值，不再出现多处硬编码。

**首个可自动更新的基线版本**：只有同时携带 updater、内置公钥与 manifest 协议的版本才能自动安装。
更早版本（含 `0.2.0`）只能通过 Release 页面手动升级到基线版本。客户端通过 manifest 的
`baseline_version` 强制这一规则，不会为旧版本开启动态能力。

---

## 3. Manifest 协议

`update-manifest.json`（Release 资产，固定名称）描述一个 Release 的全部可安装资产：

```json
{
  "schema": 1,
  "key_id": "release-1",
  "version": "0.3.0",
  "published_at": "2026-02-01T12:00:00Z",
  "release_url": "https://github.com/Garretqaq/ftpgo/releases/tag/v0.3.0",
  "release_notes_url": "https://github.com/Garretqaq/ftpgo/releases/tag/v0.3.0",
  "baseline_version": "0.3.0",
  "assets": [
    {
      "name": "ftpgo-0.3.0-darwin-arm64.zip",
      "os": "darwin",
      "arch": "arm64",
      "format": "zip",
      "install_mode": "app_bundle",
      "download_url": "https://github.com/Garretqaq/ftpgo/releases/download/v0.3.0/ftpgo-0.3.0-darwin-arm64.zip",
      "github_asset_id": 123456789,
      "size": 12345678,
      "sha256": "64 位小写十六进制"
    }
  ]
}
```

固定枚举：

- `os`：`darwin` | `windows` | `linux`
- `arch`：`arm64` | `amd64`
- `format`：`zip` | `tar.gz` | `exe` | `dmg` | `deb` | `rpm`
- `install_mode`：
  - `app_bundle`（macOS `.zip` 内的 `.app`）
  - `nsis`（Windows 已签名安装器 `.exe`）
  - `portable`（Linux 用户可写目录里的 `.tar.gz`）
  - `manual`（只提供下载，不自动安装）

校验规则（`internal/updater/manifest.go`）：

- `schema` 必须为 `1`，未知 schema 直接拒绝；
- `version`、`baseline_version` 必须是合法 SemVer；
- `published_at` 为空时允许（draft 演练场景，发布脚本会补当前 UTC 时间）；非空时必须是 RFC3339；
- `release_url` / `release_notes_url` 必须是 `https://github.com/Garretqaq/ftpgo/releases/...`；
- 资产名必须是安全文件名（无路径分隔符、无 `..`、字符白名单）；
- `install_mode` 与 `format` 必须匹配上表；
- `size` 必须 `> 0` 且不超过 `MaxAssetBytes`（1 GiB）；
- `sha256` 必须是 64 位小写十六进制；
- `download_url` 必须是 GitHub Release 资产域名下的 HTTPS URL，且路径以资产名结尾；
- 资产名唯一；`(os, arch, install_mode)` 唯一（禁止歧义）；
- 同一平台同架构的 `manual` 资产只发布一个（发布脚本按格式优先级挑选：macOS `dmg` → `zip`，Windows `exe` → `zip`，
  Linux `tar.gz` → `deb` → `rpm`），其余文件仅留在 Release 页面供人工下载；macOS 磁盘镜像无论是否签名都会发布。

**规范化与签名**：

- 待签名字节 = manifest 的 RFC 8785 规范化 JSON（键按 UTF-16 code unit 排序，无空白，转义规则与 RFC 8785 一致）。
- 规范化实现刻意限定：只支持整数数字。manifest 没有小数，拒绝浮点可避免 Go 与 Python 在浮点格式化上出现分歧。
- 签名：Ed25519 分离签名，写入 `update-manifest.json.sig`（base64 单行）。
- 客户端只使用编译期内置公钥；manifest 的 `key_id` 必须在已知集合中，未知 key id 直接拒绝。
- 发布侧签名由 `cmd/ftpgo-manifest sign`（Go）完成，与客户端共用同一份规范化代码；Python 发布脚本负责生成 manifest 文档，其规范化实现通过 `internal/updater/testdata/jcs_vectors.json` 与 Go 侧互验。

**密钥轮换**（`key_id` + 编译期公钥集合）：

- 新公钥通过正式版本加入 `productionPublicKeys`，至少保留一个版本的重叠窗口；
- 私钥只存在于受保护的 CI Environment Secret 或外部密钥系统；
- 私钥泄露时，发布携带新信任根的紧急版本，并从远程删除受影响 Release；
- 任何情况下都不从远程下载或替换公钥。

---

## 4. 发现与校验流程

固定顺序，任何一步失败即终止：

1. 请求 `GET https://api.github.com/repos/Garretqaq/ftpgo/releases`（最多 3 页）；
2. 过滤 Draft、Prerelease、非法 SemVer、预发布版本、`<=` 当前版本；
3. 按 SemVer 从新到旧遍历候选；缺少 `update-manifest.json` 或 `.sig` 的 Release 直接跳过（它可能是纯手工修复版本），全部候选都缺少 manifest 时返回 `UPDATE_ASSET_NOT_FOUND`；
4. 通过 API 元数据读取 manifest 与签名资产（校验声明大小上限）；
5. 校验 Ed25519 签名；
6. 解析并校验 manifest；manifest 的 `version` 必须与 Release tag 的 SemVer 相等；
7. 按平台选择唯一资产（`SelectAsset`）：按 `app_bundle` / `nsis` / `portable` / `manual` 优先级，同一优先级出现多条即报 `UPDATE_ASSET_MISMATCH`；
8. 与 GitHub API 的资产列表交叉校验：`github_asset_id`、名称、大小、`download_url` 必须完全一致，且 download URL 必须属于该 tag 的 Release 路径；
9. 校验 `baseline_version`：低于基线的版本只能手动升级（`UPDATE_VERSION_UNSUPPORTED`）。

网络约束：

- 只允许 HTTPS；
- 最多 5 次重定向，禁止降级到 HTTP；
- API 只允许 `api.github.com`，资产只允许 `github.com` 与 GitHub CDN 域名；
- manifest 上限 1 MiB，签名上限 8 KiB；不记录查询参数。

Dev 构建：不访问官方 API，只读取 `FTPGO_UPDATE_DEV_MANIFEST` 指定的本地 manifest（同名 `.sig`），仍然完整校验签名与资产结构，安装能力关闭。

---

## 5. 下载与完整性

目录：`<dataDir>/updates/download/`（权限 0700）。

文件语义：

| 文件 | 含义 |
| :--- | :--- |
| `asset.part` | 下载中的字节，可断点续传 |
| `asset.part.meta` | 断点身份：`assetId`、`url`、`size`、`etag` |
| `asset` | 已通过大小与 SHA-256 校验的完整文件 |
| `asset.done.json` | 完成标记，绑定 `assetId`、`size`、`sha256` |

规则：

- 只有 `asset` + 完成标记同时匹配当前资产时，才视为可安装；
- 续传仅在同一不可变资产上生效：`assetId`、URL、声明大小、ETag 任一变化即丢弃 `.part` 重新下载；
- 服务器返回 `200`（忽略 Range）时从头写；`416` 时清空断点并报错；
- 写入超过声明大小时立即中止（`UPDATE_RESOURCE_LIMIT`）；
- 下载前做磁盘空间预检（`availableDiskBytes`，保留 32 MiB 余量）；
- 取消（用户操作或应用退出）保留 `.part` 与 meta，状态置为 `paused`；用户明确“清除下载”时才删除；
- 用户取消后再次下载复用同一 `.part`，不重复创建任务；
- 失败重试次数上限 3，无无限自动重试。

---

## 6. 事务、状态机、健康握手与回滚

目录：`<dataDir>/updates/tx/<txID>/`（0700），单文件 0600。

事务文件 `transaction.json` 字段：`schema`、`id`、`token`、`createdAt`、`updatedAt`、
`state`、`currentVersion`、`targetVersion`、`asset`、`targetPath`、`backupPath`、
`challenge`、`attempts`、`errorCode`、`errorMessage`。

状态机：

```text
prepared ──► installing ──► installed_pending_healthcheck ──► healthy
                 │                        │
                 │                        ├──► rolling_back ──► rolled_back
                 └──────────────► failed  └──► manual_intervention
```

- 每个状态在动作发生前先落盘（原子写 + 重命名）；
- `healthy` 后立即删除备份；`rolled_back` / `failed` / `manual_intervention` 保留日志、状态与必要备份，超过 7 天且未被占用时清理；
- 锁文件 `lock`（0600，内容 pid + 时间）；15 分钟视为过期可回收；有锁的事务绝不被删除或并发安装。

**updater 进程协议**：只接受固定子命令

```text
ftpgo-updater install --transaction <id>
```

不接受任何路径参数；`txID` 必须匹配字符集 `[A-Za-z0-9_-]{1,64}`，且不能以 `-` 开头。
所有路径都从私有更新根目录派生，不来自命令行。

**启动方式**：主程序把随包的 `ftpgo-updater` 复制到事务目录后再执行该副本，避免替换自身可执行文件；随后退出应用。

**安装前二次校验**（不信任主程序传来的“已验证”）：

1. 事务 token 非空，信任根非空；
2. 事务目录中的 `manifest.json` + `manifest.json.sig` 签名有效；
3. manifest 版本等于 `targetVersion`，其中资产记录与事务资产逐字段相等；
4. `asset` 文件大小与 SHA-256 匹配；
5. 平台能力重新探测（`Probe`）。

**健康握手**：

1. updater 生成一次性 challenge，写入 `handshake.request.json`（事务 ID、目标版本、challenge）；
2. 启动新版本；
3. 新版本在“容器与 IPC 就绪”时调用 `MarkReady`，扫描待处理事务并写入 `handshake.response.json`（事务 ID、版本、PID、challenge 应答）；
4. updater 在 60 秒内校验 challenge、事务与版本；超时、版本不符或 challenge 不符即失败；
5. 成功：删除握手文件与备份，状态 `healthy`。

**失败回滚**：

1. 先确认新版本进程已退出（最多等 30 秒）；仍存活则进入 `manual_intervention`，绝不覆盖运行中的文件；
2. `Restore` 恢复备份；
3. 重新启动旧版本并再次走握手（60 秒）；
4. 旧版本也起不来或恢复失败 → `manual_intervention` / `UPDATE_ROLLBACK_FAILED`。

**崩溃恢复**：`pending_health` 会重新启动并等待握手；`installing` / `rolling_back` 直接回滚；`prepared` 重新安装；终态重复调用为幂等空操作。

**用户数据边界**：updater 只读写 `<dataDir>/updates` 与应用安装位置；不读取 `settings.json`、`sites.json`、凭据、传输记录、SSH known-hosts。

---

## 7. 平台安装策略

统一接口 `PlatformOps`：`Probe` / `Stage` / `Swap` / `Restore` / `Launch` / `LaunchRestored`，
实现分别在 `mac_install.go`、`nsis_install.go`、`portable_install.go`，不使用单函数堆叠 `runtime.GOOS` 分支。

**macOS**（`app_bundle`）

- 只接受解压后含唯一 `.app` 的 `.zip`；
- 拒绝 `/Volumes/` 路径（DMG、只读卷）与父目录不可写的安装位置；
- 安装前执行 `codesign --verify --strict --deep` 并校验 `Identifier=run.mygo.ftpgo`；接受 Developer ID Authority，在已通过发布清单 Ed25519 签名与 SHA-256 校验的前提下也接受 ad-hoc 签名（但不允许把已签名的 Developer ID 安装降级为 ad-hoc），拒绝其他自签/未知签名；
- 替换整个 `.app`：旧包移动到事务备份，新包移动到目标路径，失败立即恢复；
- 成功后重启新版本并等待握手。

**Linux**（`portable`）

- 仅更新用户可写目录中的便携版（必须位于 `$HOME` 内，且不在 `/usr`、`/opt`、`/snap`、`/nix` 等系统路径）；
- 系统包（`.deb` / `.rpm`）与不可写目录一律 `manual`，绝不自动提权；
- `.tar.gz` 必须只有一个顶层目录且包含可执行文件；替换该目录，失败恢复。

**Windows**（`nsis`）

- 只接受精确架构的 `setup.exe`，并用 Authenticode（`Get-AuthenticodeSignature`）验证签名；
- UAC 只能由系统安装器向用户正常展示，updater 不模拟、不静默提权；
- 当前 NSIS 包无法提供可验证的回滚，因此 `windowsRollbackSupported=false`：Windows 自动安装保持关闭，UI 只提供手动下载（`UPDATE_INSTALL_NOT_SUPPORTED`）；
- 只有在安装器具备可验证备份/恢复能力并通过 Windows E2E 后才能打开该开关。

**updater 如何进入各平台产物**：

| 平台 | 打包方式 |
| :--- | :--- |
| Linux | 预置 `resources/linux-<arch>/ftpgo-updater`：mygo 复制到可执行文件目录并写入 `.mygo-files`，因此 portable `.tar.gz`、`.deb`、`.rpm` 都携带 |
| Windows | 预置 `resources/windows-<arch>/ftpgo-updater.exe`：进入 portable zip 与 NSIS 安装包 |
| macOS | 预置 `resources/darwin-<arch>/ftpgo-updater`：mygo 复制到 `FtpGo.app/Contents/Resources/ftpgo-updater`，并在打包 DMG 前完成嵌套可执行文件与 `.app` 的整体签名/公证（同时保留 `Contents/MacOS` 作为查找回退） |

`scripts/verify_artifacts.sh` 在发布前校验：产物目录含正确架构的 updater、版本与 tag 一致、Linux portable 归档内含 updater、macOS `.app` 通过 `codesign --verify --strict --deep` 且已生成 `.dmg`。

**归档安全检查**（`archive.go`）：拒绝绝对路径、`..`、符号链接/硬链接/设备文件、NUL 字节、过深路径、过多条目、解压总量超限（4 GiB）；压缩包必须只有一个顶层条目；不执行包内任何脚本。

---

## 8. 设置、UI、事件与日志

**设置**（`AppSettings`，沿用 `settings.json`，缺失字段取默认值，不破坏未知字段）：

```text
updateCheckEnabled   true
updateAutoDownload   false
updateCheckInterval  "24h"（最小 15m，最大 30d）
updateIgnoredVersion ""
```

**IPC 接口**（只暴露稳定、无路径、无凭据的数据）：

```text
GetUpdateStatus()        CheckForUpdate()      StartUpdateDownload()
CancelUpdateDownload()   ClearUpdateDownload() PrepareUpdateInstall()
InstallUpdate()          IgnoreUpdate(version) ClearIgnoredUpdate()
OpenReleasePage()
```

事件：`update:status`（状态快照）、`update:notify`（每个版本每个运行周期一次）。

**状态**（持久化在 `<dataDir>/updates/status.json`）：

`phase`（`idle`/`checking`/`update_available`/`up_to_date`/`downloading`/`ready_to_install`/`installing`/`installed`/`failed`/`manual_only`/`disabled`/`manual_intervention`）、
`currentVersion`、`targetVersion`、`releaseUrl`、`releaseNotesUrl`、`publishedAt`、
`installSupported`、`installBlockedReason`、`ignored`、`download{state,downloadedBytes,totalBytes,resumable}`、
`errorCode`、`errorMessage`、`checkedAt`。

- 状态先落盘再发事件；事件丢失后前端用 `GetUpdateStatus()` 恢复；
- 禁止返回 token、私钥、本地完整路径、Authorization、站点或传输信息。

**调度**：由应用生命周期启动唯一调度器（`StartBackgroundChecks`），启动后延迟 5 秒首检，之后按设置间隔；设置修改后下一轮自动生效；检查失败不阻塞启动；同一时刻最多一个检查与一个下载任务。

**错误码**（机器可读，UI 负责本地化）：`UPDATE_DISABLED`、`UPDATE_TRUST_ROOT_MISSING`、
`UPDATE_NETWORK_UNAVAILABLE`、`UPDATE_RATE_LIMITED`、`UPDATE_MANIFEST_INVALID`、
`UPDATE_MANIFEST_SIGNATURE_INVALID`、`UPDATE_ASSET_NOT_FOUND`、`UPDATE_ASSET_MISMATCH`、
`UPDATE_ASSET_HASH_MISMATCH`、`UPDATE_RESOURCE_LIMIT`、`UPDATE_DISK_SPACE_INSUFFICIENT`、
`UPDATE_INSTALL_NOT_SUPPORTED`、`UPDATE_PERMISSION_DENIED`、`UPDATE_TRANSACTION_LOCKED`、
`UPDATE_TRANSACTION_INVALID`、`UPDATE_HEALTHCHECK_TIMEOUT`、`UPDATE_ROLLBACK_FAILED`、
`UPDATE_MANUAL_INTERVENTION`、`UPDATE_VERSION_UNSUPPORTED`、`UPDATE_ALREADY_UP_TO_DATE`、
`UPDATE_BUSY`、`UPDATE_CANCELED`、`UPDATE_INTERNAL`。

**日志**：只记录错误码、阶段与安全上下文；不记录 URL 查询参数、token、完整本地路径中的用户名、站点与凭据。

---

## 9. CI 发布流程与密钥管理

固定顺序（` .github/workflows/release.yml`）：

1. `prepare`：解析 tag，`go vet`、`go test`、`tsc --noEmit`、规范化向量互验；
2. 各平台构建：`scripts/apply_version.sh` → 前端构建 → `mygo build` → `go build ./cmd/ftpgo-updater` → `scripts/verify_artifacts.sh`（每个产物必须含正确架构的 updater）；
3. 平台原生签名/公证（macOS：配置证书时使用 Developer ID + notarytool，未配置时使用 ad-hoc 签名；Windows：Authenticode 由证书提供，未配置则自动安装保持关闭）；
4. 打包最终资产（macOS 在签名后再生成 `.dmg`/`.zip`）；
5. 上传 Release 资产（GitHub 分配 asset id）；
6. 读取 Release API → `scripts/update_manifest.py build` 生成 manifest（`--auto-install linux,darwin`，由 Ed25519 清单签名与 SHA-256 共同保护）；
7. `go run ./cmd/ftpgo-manifest sign` 用 Ed25519 私钥签名；
8. `gh release upload update-manifest.json update-manifest.json.sig`。

**manifest 可单独重建**：`workflow_dispatch` 的 `manifest_only=true` 会跳过三平台构建，只按已发布 Release 的
`SHA256SUMS.txt` 重新生成、签名并覆盖 manifest。draft 演练期间资产 URL 形如 `releases/download/untagged-…`，
转正后会变成 `releases/download/<tag>/…`，因此首次正式发布后必须用该模式重建一次 manifest，
否则客户端与 GitHub API 的资产 URL 交叉校验会失败。

密钥：

| Secret | 用途 |
| :--- | :--- |
| `UPDATE_SIGNING_KEY` | base64 Ed25519 私钥（32 字节 seed），缺失则不发布 manifest（自动更新保持关闭，只提供手动下载） |
| `UPDATE_SIGNING_KEY_ID` | 默认 `release-1` |
| `MACOS_SIGNING_IDENTITY` / `MACOS_SIGNING_CERT_P12` / `MACOS_SIGNING_CERT_PASSWORD` | Developer ID 签名 |
| `APPLE_ID` / `APPLE_TEAM_ID` / `APPLE_APP_PASSWORD` | notarization |

**当前信任根**（已写入 `internal/updater/keys.go`）：

| key_id | 公钥指纹（SHA-256 前 16 位） | 状态 |
| :--- | :--- | :--- |
| `release-1` | `7b303a31ac433d04` | 自 `0.3.0` 起生效 |

私钥只存在于 GitHub Actions Secret `UPDATE_SIGNING_KEY`（base64 的 32 字节 seed），
`UPDATE_SIGNING_KEY_ID` 为 `release-1`。本地不保留私钥副本。轮换时用
`go run ./cmd/ftpgo-manifest pubkey --key-file <新密钥>` 取新公钥，新增 key id 并保留旧 id 至少一个版本。
在此之前或凭据缺失时，release 构建 fail-closed（无可信信根 → 拒绝更新）。

测试源与生产源严格隔离：dev 构建只读本地 manifest；validation 构建使用测试密钥；release 构建只信任编译期公钥与固定仓库。

---

## 10. 测试矩阵与验收门槛

已在单元/集成层覆盖（`go test ./...`）：

- SemVer 解析与比较（含预发布顺序、构建元数据忽略）；
- RFC 8785 规范化 + 跨语言向量（Go 与 Python）；
- manifest 全字段校验、资产选择与歧义拒绝、签名验证、未知 key id、信任根缺失；
- 发现流程：跳过 draft/prerelease/旧版本/无 manifest 的 Release、版本不匹配、资产交叉校验、baseline；
- 下载：整包、断点续传、身份变化重下、哈希失败、取消保留断点、空间不足、大小上限；
- 归档：路径穿越、符号链接、绝对路径、深度/条目/总量限制；
- 事务：创建/读取/权限/锁互斥与过期回收/清理策略/损坏文件；
- 握手：正常、错误 challenge、错误版本、超时、应用侧应答；
- updater 状态机：成功、健康超时回滚、进程仍运行拒绝回滚、恢复失败、工件被篡改、探测不支持、幂等重放、中断恢复、锁冲突；
- manager：检查/忽略/下载/安装/重启对账；
- 平台探测与替换：macOS 探针与签名校验、Linux 便携版替换、Windows 签名校验与回滚门槛；
- 前端类型检查与设置界面状态映射。

必须在真实环境完成（当前开发环境为 macOS，本地无法证明）：

- Windows amd64/arm64：NSIS 安装、UAC、Authenticode、权限失败、回滚；
- Linux amd64/arm64：真实便携版目录替换、权限与只读场景；
- macOS amd64：Developer ID 签名 + notarization + 真实替换与回滚；
- 三平台断电/强杀后的实际恢复行为；
- 生产签名凭据与 manifest 发布的首次演练。

验收门槛（fail-closed）：

- 未配置 `UPDATE_SIGNING_KEY`：不发布 manifest，自动安装不可用；
- 任一平台原生签名缺失：该平台资产在 manifest 中降级为 `manual`；
- 任一平台 E2E 未通过：该平台不开启自动安装；
- 先发布“检查/下载可用、安装未启用”的验证版本，再根据测试结果开启安装能力。

---

## 11. 本地联调更新流程

不需要真实 Release 也能验证签名、下载与状态链路（安装能力在 dev 构建中关闭）：

```bash
# 1. 生成本地测试密钥（只用于本地，绝不提交）
cat > /tmp/genkey.go <<'GO'
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"os"
)

func main() {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	os.WriteFile("/tmp/dev.key", []byte(base64.StdEncoding.EncodeToString(priv.Seed())+"\n"), 0o600)
	fmt.Println(base64.StdEncoding.EncodeToString(pub))
}
GO
PUBKEY=$(go run /tmp/genkey.go)

# 2. 用本地打包目录生成并签名 manifest（release.json 可用 gh api 输出）
python3 scripts/update_manifest.py build --tag v0.9.0 --assets-dir /tmp/assets \
  --release-json /tmp/release.json --out /tmp/assets/update-manifest.json --auto-install linux
go run ./cmd/ftpgo-manifest sign --manifest /tmp/assets/update-manifest.json \
  --key-file /tmp/dev.key --out /tmp/assets/update-manifest.json.sig

# 3. 以 dev 模式启动应用，指向本地 manifest
FTPGO_UPDATE_DEV_MANIFEST=/tmp/assets/update-manifest.json \
FTPGO_UPDATE_DEV_PUBKEY="$PUBKEY" \
FTPGO_UPDATE_DEV_KEY_ID=release-1 \
bun run dev
```

dev 构建只做检查与状态展示；`InstallUpdate` 会返回 `UPDATE_DISABLED`，不会触碰真实安装目录。

## 12. 变更规则

1. 影响安全假设（信任根、签名、URL 白名单、权限边界）的改动必须先改本文件；
2. 新增 manifest 字段必须先提升 `schema` 或确认向后兼容（旧客户端忽略未知字段）；
3. 任何新的自动安装能力必须以可验证回滚与真实平台 E2E 为前提；
4. 本文档与代码不一致时，以本文档为契约、以测试为证据，两者都要修。
