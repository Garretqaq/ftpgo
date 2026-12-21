<p align="center">
  <strong>简体中文</strong> | <a href="./README.en.md">English</a>
</p>

<p align="center">
  <img src="./assets/readme/hero-zh.png" width="100%" alt="FtpGo — 基于纯 Go (MyGo) 与 React 构建的跨平台多连接 FTP、FTPS 与 SFTP 桌面客户端">
</p>

<p align="center">
  基于纯 Go 零 CGO 桌面框架 <a href="https://mygo.run/zh">MyGo</a> 与 React 19 构建的跨平台多连接 <strong>FTP / FTPS / SFTP</strong> 客户端。<br>
  支持双栏与纯远程单栏切换、浏览与传输通道分离、内存目录缓存以及内置 CodeMirror 6 编辑器。
</p>

---

## 界面预览

<p align="center">
  <img src="./assets/readme/screenshot-workspace-zh.png" width="100%" alt="FtpGo 深色主题双栏工作区，展示本地与远程文件窗格、目录缓存状态及底部实时传输队列">
  <br>
  <em>双栏工作区（本地 ↔ 远程）、目录缓存状态与底部实时传输队列</em>
</p>

<table>
  <tr>
    <td width="50%" align="center">
      <img src="./assets/readme/screenshot-sites-zh.png" width="100%" alt="FtpGo 浅色主题站点管理界面，展示分组的 FTP、FTPS 与 SFTP 服务器及环境标签">
      <br>
      <em>多协议站点管理（浅色主题）</em>
    </td>
    <td width="50%" align="center">
      <img src="./assets/readme/screenshot-editor-zh.png" width="100%" alt="FtpGo 内置 CodeMirror 6 编辑器弹窗，支持远程 YAML 配置文件语法高亮与直接保存">
      <br>
      <em>内置 CodeMirror 6 远程代码编辑器</em>
    </td>
  </tr>
</table>

---

## 核心特性

传统文件传输客户端在大文件并发上传时往往会卡住目录浏览，面对数万级文件目录也容易掉帧。FtpGo 将界面、浏览会话与并发传输池解耦，通过 MyGo 零 CGO 桥接协同工作：

- **全协议与安全支持** — 支持 **FTP**、**FTPS**（显式 / 隐式 TLS 及自签名证书开关）、**SFTP**（密码、私钥 + 口令、`ssh-agent` 以及 TOFU 主机指纹校验）与 **WebDAV**（HTTP/HTTPS，服务端挑战自动协商 Basic / Digest，`https://` 才允许携带凭据）。所有协议共享同一 `protocol.Client` 契约与能力声明，内置主动/被动模式切换、UTF-8 / GBK 文件名转码、强制列出隐藏文件（`forceListHidden`）、心跳保活（默认 `30s`）与断线重连。
- **多标签工作区与站点管理** — 支持多连接标签页并行操作、环境色点标识（`prod` / `staging` / `test`）、分组目录树与实时搜索、系统文件拖入上传、远程权限修改（`chmod`），以及脱敏的站点配置导入导出。支持在 **双栏（本地 ↔ 远程）** 与 **纯远程单栏** 之间一键切换。
- **大目录流畅浏览** — 浏览会话与传输连接完全分离；服务端通过内存 `DirCache`（`90s` TTL，最多缓存 `16` 个目录 / `500,000` 条目）提供分页（默认每页 `300` 条）、过滤与排序，前端结合 `@tanstack/react-virtual` 实现流畅虚拟滚动。
- **并发传输引擎** — 按站点维护独立连接池，可配 `1–8` 并发（默认 `3`），支持暂停/继续/断点续传（`REST` / 偏移读写）、退避重试与取消；支持同名冲突决策（询问 / 覆盖 / 跳过 / 自动重命名 / 仅覆盖较新，并可应用到全部），底部抽屉实时展示速率、剩余时间与原始命令日志。
- **内置预览与 CodeMirror 6 编辑器** — 支持直接预览本地与远程图片（上限 `10 MB`）和编辑文本/代码文件（上限 `2 MB`），内置 JSON、YAML、Markdown、HTML/Vue/Svelte、XML/SVG、CSS/SCSS/Less、JS/TS/JSX/TSX 语法高亮、查找替换、跳转行、LF/CRLF 识别、字号与缩进偏好，并在保存前检测远程修改时间冲突。
- **原生桌面细节** — 接入原生应用菜单栏、窗口位置与尺寸记忆、存在活跃传输时退出二次确认、浅色 / 深色 / 跟随系统主题切换，以及中英文双语界面。

---

## 架构设计

<p align="center">
  <img src="./assets/readme/architecture-zh.svg" width="100%" alt="FtpGo 架构图：React WebView 通过 MyGo 零 CGO 绑定连接分离的浏览通道与独立传输连接池，底层结合内存缓存与本地原子化 JSON 存储">
</p>

1. **浏览与传输隔离** — `SessionManager` 持有目录浏览控制连接，负责列表、`stat`、`chmod`、重命名与删除；`TransferEngine` 按站点维护独立并发池，大文件传输不会阻塞目录切换。
2. **类型安全的 Go ↔ TypeScript 通信** — `SiteService`、`SessionService`、`LocalFSService`、`TransferService`、`EditorService`、`AppService` 通过 `mygo generate` 生成 `src/mygo.ts` 绑定，并将限流后的传输进度、冲突询问、主机指纹确认和命令日志实时推送至 Zustand 状态库。
3. **本地原子化存储** — 配置持久化采用“写临时文件 + `os.Rename` 原子替换”，保存在系统用户配置目录（`os.UserConfigDir()/FtpGo`）下：`sites.json`、`credentials.json`、`known_hosts.json` 与 `settings.json`。

---

## 快速开始

### 环境要求

- **Go 1.27+**（当前 `go.mod` 指定 `go 1.27.5`）
- **Bun**（包管理与前端构建）
- **MyGo 运行环境**（`mygo-cli` 已在 `devDependencies` 中；系统需具备 WebView 运行时：macOS 13+ WKWebView、Windows WebView2 或 Linux GTK 4.14+ / WebKitGTK 6.0）

### 启动开发模式

```bash
git clone https://github.com/Garretqaq/ftpgo.git
cd ftpgo
bun install
bun run dev
```

### 常用命令

| 命令 | 说明 |
| --- | --- |
| `bun run dev` | 启动 Vite 开发服务并拉起 FtpGo 原生桌面窗口 |
| `bun run build` | 类型检查、打包 `dist/` 并将独立桌面应用构建至 `build/` |
| `bun run generate` | 根据 Go Service 重新生成 `src/mygo.ts` 类型绑定 |
| `bun run typecheck` | 执行 TypeScript 类型检查（`tsc --noEmit`） |
| `go test ./...` | 运行协议、会话、存储、传输与服务层单元测试 |

---

## 快捷键

<details>
<summary>展开完整桌面快捷键列表（macOS 使用 <code>Cmd</code>，Windows/Linux 使用 <code>Ctrl</code>）</summary>

| 快捷键 | 功能 |
| --- | --- |
| `Cmd/Ctrl + T` | 新建连接标签页 |
| `Cmd/Ctrl + W` | 关闭当前标签页 |
| `Cmd/Ctrl + R` / `F5` | 刷新当前焦点窗格 |
| `Cmd/Ctrl + F` | 聚焦文件名过滤框 |
| `Cmd/Ctrl + L` | 编辑当前路径栏 |
| `Cmd/Ctrl + B` | 展开 / 收起站点侧边栏 |
| `Cmd/Ctrl + \` | 切换双栏 / 纯远程单栏 |
| `Cmd/Ctrl + J` | 展开 / 收起底部传输与日志抽屉 |
| `Cmd/Ctrl + ,` | 打开设置 |
| `Cmd/Ctrl + Shift + N` | 在当前焦点窗格新建文件夹 |
| `Cmd/Ctrl + A` | 全选当前窗格文件 |
| `Tab` | 在本地与远程窗格之间切换焦点（双栏模式） |
| `Space` | 预览 / 编辑当前选中文件 |
| `F2` / `Enter`（macOS） | 重命名选中项 |
| `Delete` / `Cmd + Backspace`（macOS） | 删除选中项 |
| `Backspace` / `Cmd + ↑` / `Alt + ↑` | 返回上级目录 |

</details>

---

## 目录结构与当前边界

```text
ftpgo/
├── main.go                 # MyGo 入口、原生菜单、文件拖放与退出确认
├── mygo.config.ts          # MyGo 构建与绑定配置
├── internal/
│   ├── model/              # 站点、目录条目、传输任务、预览与设置模型
│   ├── protocol/           # 统一 Client 契约：FTP/FTPS、SFTP 与 WebDAV 适配器
│   ├── session/            # 浏览会话生命周期与内存目录缓存 DirCache
│   ├── transfer/           # 按站点并发传输连接池、断点续传与冲突策略引擎
│   ├── service/            # MyGo 绑定服务层与实时事件推送
│   └── store/              # 原子化 JSON 存储与脱敏站点导入导出
├── src/                    # React 19 + Tailwind CSS + Zustand + CodeMirror 6 前端
├── assets/readme/          # README 专用原生 SVG 视觉素材
└── docs/DESIGN.md          # 初始架构与界面设计文档
```

### 当前边界说明

- **协议与网络范围**：当前支持 FTP、FTPS（显式/隐式）、SFTP 与 WebDAV（不支持上传断点续传与 `LOCK/UNLOCK`）；暂不支持对象存储（S3/OSS）、SOCKS5/HTTP 代理、SSH 跳板机、目录差异同步以及系统托盘驻留模式。
- **凭据保存方式**：站点密码与私钥口令本地保存在用户配置目录下的独立 `credentials.json` 文件中，导出站点配置时会自动移除敏感凭据字段。
