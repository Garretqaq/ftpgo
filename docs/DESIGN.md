# FtpGo 桌面端多连接 FTP/SFTP 客户端设计文档

> **文档状态**：设计已对齐，待审阅确认后进入 Phase 0 脚手架与编码实现  
> **目标框架**：[MyGo](https://mygo.run/zh)（纯 Go 零 CGO 桌面应用框架）  
> **应用图标**：[resources/icon.png](../resources/icon.png)（1024×1024 PNG）

---

## 1. 产品定位与设计决策总览

**FtpGo** 是一款面向大众开发者、运维人员与日常网站管理者的**跨平台桌面端多连接文件传输客户端**。基于纯 Go 桌面框架 **MyGo** 构建，兼顾原生桌面应用的轻量启动、系统集成体验与现代双栏文件管理的高效交互。

### 1.1 已对齐的核心设计决策

| 决策维度 | 最终确认方案 | 核心理由与边界 |
| :--- | :--- | :--- |
| **传输协议** | **FTP + FTPS（显式/隐式 TLS）+ SFTP（SSH）+ WebDAV（HTTP/HTTPS）** | 统一 `protocol.Client` 契约，覆盖传统文件服务器与网盘/自建 WebDAV 场景 |
| **框架与 UI 路径** | **MyGo Web 前端模式（React + TypeScript + Tailwind CSS + Vite）** | 复杂文件表格、多选、右键菜单、拖拽与主题系统成熟，同时复用 `mygo generate` 生成的类型安全 TS 绑定 |
| **主界面布局** | **现代双栏 + 可折叠连接侧边栏 + 顶部多连接标签页 + 底部可折叠传输队列/日志** | 支持一键切换纯远程单栏；兼顾左右对照互传与现代清爽观感 |
| **配置与凭证存储** | **站点元数据本地 JSON + 密码/私钥口令存系统原生钥匙串** | 支持分组、颜色标签、环境标记、默认目录与脱敏配置导入导出 |
| **文件预览与编辑** | **轻量内置预览/编辑弹窗 + 外部编辑器监听自动回传** | 图片与常规文本可直接弹窗处理，大文件或专业编辑可唤起 VS Code 等本地应用并监听回传 |
| **传输引擎策略** | **浏览与传输连接分离、可配并发（默认 3）、暂停/断点续传/失败重试、同名冲突决策、命令日志** | 上传/下载不阻塞目录浏览，支持覆盖/跳过/重命名/仅覆盖较新及“应用到全部” |
| **目标平台集成** | **跨平台优先 macOS + Windows（架构兼容 Linux）** | 接入 MyGo 原生菜单、系统文件弹窗、外部拖拽上传、窗口状态记忆与 `Cmd`/`Ctrl` 快捷键适配 |
| **视觉与语言** | **清爽现代原生桌面风（呼应图标配色），浅色/深色/跟随系统主题，中英文双语（默认中文）** | 天蓝主色 + 暖黄文件夹 + 绿上传/蓝下载状态色，契合 FtpGo 品牌视觉 |
| **安全与网络选项** | **UTF-8/GBK 编码切换、主动/被动模式、FTPS 自签名证书开关、SFTP TOFU 主机指纹确认、心跳保活与断线自动重连** | 覆盖国内服务器常见编码与内网证书场景，同时保持连接配置清晰易懂 |

### 1.2 第一版（MVP）非目标（后续版本演进）

为确保第一版交付聚焦稳定与流畅，以下能力明确**不纳入第一版实现范围**，在架构上保留扩展点，留待后续版本迭代：

1. **对象存储协议**：暂不支持 S3 / OSS / COS / Google Drive 等对象存储协议（WebDAV 已纳入支持范围）。
2. **企业网络隧道**：暂不内置 SOCKS5 / HTTP 代理以及 SFTP 跳板机（Jump Host / Bastion）。
3. **高级传输功能**：暂不含目录差异对比同步（Compare & Sync）、全局/单任务限速、定时任务调度。
4. **后台托盘驻留**：第一版关闭主窗口即退出（若有未完成传输任务会弹窗二次确认），暂不提供系统托盘常驻与后台保活。

---

### 1.3 自动更新（补充设计）

应用内自动更新（签名 manifest、下载校验、独立 updater、健康握手与回滚、三平台发布流程）由
[UPDATE_DESIGN.md](./UPDATE_DESIGN.md) 作为正式设计基线，本文件不再重复其协议与安全细节。

---

## 2. 技术栈选型与环境前置条件

### 2.1 框架与环境检查（重要前置条件）

- **核心框架**：`github.com/egoist/mygo`（纯 Go，无需 `cgo`，`CGO_ENABLED=0` 即可交叉编译）。
- **前置环境检查记录**（本地开发机实测）：
  - 当前本地 Go 版本：`go1.24.0 darwin/arm64`
  - 当前本地 JS 工具链：`bun 1.3.14`、`node v24.1.0`
  - **关键提醒**：MyGo 官方要求 **Go 1.27 或更高版本**。在进入 Phase 0 初始化项目之前，**必须先将本地 Go 升级至 1.27+**，并执行 `mygo doctor` 验证系统 WebView 与构建环境就绪。
- **系统运行依赖（Web 前端模式）**：
  - **macOS**：内置 `WKWebView`（要求 macOS 13+）。
  - **Windows**：`WebView2 Runtime`（Windows 11 已内置，Windows 10 按需引导安装）。
  - **Linux**：`GTK 4.14+` 与 `WebKitGTK 6.0`（开发阶段保持架构兼容，不做特定发行版差异化调优）。

### 2.2 零 CGO Go 后端依赖选型

为充分发挥 MyGo 零 CGO 交叉编译优势，所有后端依赖均选用**纯 Go 实现**：

| 能力域 | 选型库 | 说明 |
| :--- | :--- | :--- |
| **FTP / FTPS** | `github.com/jlaffaye/ftp` | 支持主动/被动模式、显式/隐式 FTPS、`REST` 断点续传、MLSD/LIST 解析与原始命令调试日志钩子 |
| **字符集转码** | `golang.org/x/text/encoding/simplifiedchinese` | 处理传统中文 Windows/IIS FTP 服务器的 GBK / GB18030 文件名与路径编码 |
| **SFTP / SSH** | `golang.org/x/crypto/ssh` + `github.com/pkg/sftp` | 支持密码、私钥+口令、私钥免密、`ssh-agent`、主机指纹校验与流式偏移读写 |
| **系统钥匙串** | `github.com/zalando/go-keyring` | 零 CGO：macOS 调用系统 `security` CLI、Windows 调用 Win32 CredRead/CredWrite API、Linux 走纯 Go D-Bus Secret Service |
| **文件变更监听** | `github.com/fsnotify/fsnotify` | 监听外部编辑器打开的临时文件保存事件，配合防抖触发自动回传 |
| **本地配置存储** | Go 标准库 `encoding/json` + 原子写文件（写临时文件后 `os.Rename`） | 避免引入需 CGO 的 `go-sqlite3` 或过重的纯 Go SQLite，读写配置与历史记录毫秒级完成 |

### 2.3 前端技术栈选型

- **构建工具**：Vite + TypeScript（由 Bun 驱动包管理与构建，输出供 MyGo 嵌入的 `frontendDist`）。
- **UI 框架**：React 19 + Tailwind CSS + Lucide Icons（线性轻量图标，与桌面端高信息密度面板契合）。
- **状态管理**：Zustand（管理多标签页状态、侧边栏站点、传输队列增量更新与主题/语言偏好）。
- **虚拟列表与表格**：`@tanstack/react-virtual`（确保单个远程目录存在上万个文件时，滚动与多选依然保持 60fps 流畅）。
- **内置轻量代码/文本编辑**：CodeMirror 6（按常见格式如 JSON / YAML / Nginx / Shell / Markdown / INI / XML 按需动态加载语言包）。

---

## 3. 信息架构与界面交互设计

### 3.1 主窗口线框图与区域职责

```text
┌─────────────────────────────────────────────────────────────────────────────────────┐
│ [FtpGo]  ● 生产Web-SFTP × | ● 测试文件-FTP × | +   [快速连接] [双栏/单栏] [主题] [中文] [⚙] │
├──────────────────┬──────────────────────────────────────────────────────────────────┤
│ 站点管理       [×] │ [←][→][↑][↻] [本地路径: /Users/sgz/Projects] [🔍过滤] [+新建] │
│ ┌──────────────┐ │ ┌────────────────────────────┬───────────────────────────────┐ │
│ │ 🔍 搜索站点   │ │ │ 📁 本地文件 (Local)          │ 🌐 远程文件 (生产Web-SFTP)    │ │
│ └──────────────┘ │ │ [名称 ▾ | 大小 | 修改时间]   │ [名称 ▾ | 大小 | 权限 | 修改时间]│ │
│ ▼ ★ 最近连接      │ │ ├────────────────────────────┼───────────────────────────────┤ │
│   ● 生产Web (SFTP)│ │ │ 📁 dist/        --   今天  │ 📁 public/     --  0755  今天 │ │
│ ▼ 📁 公司项目     │ │ │ 📁 src/         --   今天  │ 📁 config/     --  0755  昨天 │ │
│   ● 测试FTP (FTP) │ │ │ 📄 .env       1.2KB 今天  │ 📄 nginx.conf 2.4KB 0644 昨天 │ │
│   ● 静态资源(FTPS)│ │ │ 📄 index.html 4.8KB 今天  │ 📄 app.tar.gz 12MB  0644 前天 │ │
│                  │ │ │                            │                               │ │
│ [+ 新建站点]      │ │ │   (支持左右双向拖拽传输)     │  (支持从系统 Finder 直接拖入)  │ │
│ [导入]    [导出]  │ │ └────────────────────────────┴───────────────────────────────┘ │
├──────────────────┴──────────────────────────────────────────────────────────────────┤
│ [传输队列 (2)] [命令日志]                       运行中: 2 | 速率: 4.6 MB/s | 剩余 12s [⌃] │
│  ⬆ app.tar.gz   [████████████░░░░] 72%   3.1 MB/s   [暂停] [取消]                    │
│  ⬇ nginx.conf   [████████████████] 100%  已完成     [打开位置]                       │
└─────────────────────────────────────────────────────────────────────────────────────┘
```

### 3.2 各区域交互细节

1. **顶部标签栏与工具条**：
   - **多连接标签页**：每个 Tab 独立持有 `sessionId`、当前本地目录、当前远程目录、导航历史栈（前进/后退）以及筛选条件；支持拖拽重排、右键菜单（关闭当前 / 关闭其他 / 复制标签 / 重新连接）。
   - **环境色点标识**：站点可配置颜色标签（如生产红、预发橙、测试绿、默认蓝），在侧边栏和标签页同步显示小圆点，防止误操作生产文件。
   - **轻量快速连接（可收起/弹窗）**：支持直接输入 `协议 / 主机 / 端口 / 用户名 / 密码` 一键直连，连上后可顺手点击“保存为站点”。
   - **视图切换**：一键在「左右双栏（本地 ↔ 远程）」与「纯远程单栏」之间切换；侧边栏可随时折叠释放横向空间。

2. **左侧连接管理侧边栏**：
   - **分组树 + 搜索 + 最近连接**：支持文件夹分组管理站点，实时关键字模糊搜索（按名称、主机、用户名、标签）。
   - **直觉操作**：双击站点直接在新标签页发起连接（若当前为空白引导页则在当前标签连接）；右键支持「连接 / 编辑 / 复制站点 / 删除 / 导出选中」。
   - **空状态引导**：首次打开且无站点时，主区展示清晰的“新建第一个连接”与“导入已有配置”卡片。

3. **中央双栏文件浏览区**：
   - **路径导航**：支持“可点击面包屑”视图，点击空白处或按快捷键立即切换为“可编辑路径输入框”（支持回车跳转与常见路径补全）。
   - **工具条**：后退、前进、返回上级、刷新、新建文件夹/文件、显示/隐藏以 `.` 开头的隐藏文件、本地文件名实时过滤框。
   - **文件表格交互**：
     - 支持按名称、大小、类型、修改时间、权限列排序（目录始终置顶）。
     - 支持鼠标单击选中、双击进入目录/触发默认操作（本地打开、远程预览或下载）、`Cmd/Ctrl + 单击` 多选、`Shift + 单击` 连续多选、空白处框选。
     - 支持**内联重命名**与**右键完整上下文菜单**。
   - **拖拽传输**：
     - 双栏内部：从左栏拖文件/文件夹到右栏（上传），或从右栏拖到左栏（下载），高亮目标目录以支持精准投递到子目录。
     - 系统外部拖入：支持直接从 macOS Finder / Windows 资源管理器拖拽文件或目录到远程文件区触发上传（单栏模式下同样流畅）。

4. **底部可折叠抽屉（传输队列 & 命令日志）**：
   - **收起状态**：保留一行紧凑状态栏，展示活跃连接数、进行中/等待中任务数、实时总速率、预计剩余时间，点击即可展开抽屉。
   - **Tab 1 — 传输队列**：分组展示进行中、等待中、需要处理（如冲突）、失败与已完成任务；支持单条/批量暂停、继续、重试、取消、清空已完成记录、打开本地所在目录。
   - **Tab 2 — 命令日志**：按连接标签页筛选实时 FTP/FTPS 原始指令响应（隐藏密码明文如 `PASS ******`）和 SFTP 连接生命周期事件，支持级别过滤、一键复制与清空。

### 3.3 基础文件操作清单

| 操作类别 | 本地栏支持 | 远程栏支持 | 说明 |
| :--- | :--- | :--- | :--- |
| **浏览与导航** | 是 | 是 | 前进/后退/上级/刷新/面包屑/路径直达/隐藏文件开关/列表实时过滤 |
| **上传与下载** | 选中右键“上传” | 选中右键“下载” | 支持多选文件与目录递归传输，支持拖拽投递到指定目录 |
| **新建** | 新建文件夹 / 新建空文件 | 新建文件夹 / 新建空文件 | 弹出轻量输入或行内创建，自动校验非法字符 |
| **重命名** | 是 | 是 | 支持内联输入框重命名，按 `Esc` 取消 |
| **删除** | 移入废纸篓或确认删除 | 二次确认递归删除 | 删除远程非空目录时明确提示将递归删除内部文件；生产环境标签加强红色警示 |
| **权限修改** | 只读查看 | `chmod` 权限弹窗 | 提供所有者/用户组/其他人的 `R/W/X` 勾选矩阵与八进制数字（如 `0755`）双向联动，仅 SFTP 及支持 `SITE CHMOD` 的 FTP 服务器启用 |
| **预览与编辑** | 系统默认应用打开 | 内置预览编辑 / 外部编辑器打开 | 双击或右键可选“预览/编辑”或“使用外部应用编辑” |
| **快捷复制** | 复制本地路径 | 复制远程路径 / 复制连接 URL | 远程 URL 格式如 `sftp://user@host:port/path`（不含密码） |

### 3.4 双平台快捷键映射表

自动根据运行平台映射 `Cmd`（macOS）与 `Ctrl`（Windows/Linux）：

| 功能 | macOS 快捷键 | Windows / Linux 快捷键 |
| :--- | :--- | :--- |
| 新建连接标签页 | `Cmd + T` | `Ctrl + T` |
| 关闭当前标签页 | `Cmd + W` | `Ctrl + W` |
| 刷新当前聚焦栏 | `Cmd + R` 或 `F5` | `Ctrl + R` 或 `F5` |
| 聚焦当前栏过滤框 | `Cmd + F` | `Ctrl + F` |
| 聚焦路径输入框 | `Cmd + L` | `Ctrl + L` |
| 切换侧边栏显示/隐藏 | `Cmd + B` | `Ctrl + B` |
| 切换底部队列抽屉 | `Cmd + J` | `Ctrl + J` |
| 切换双栏 / 单栏模式 | `Cmd + \` | `Ctrl + \` |
| 新建文件夹 | `Cmd + Shift + N` | `Ctrl + Shift + N` |
| 重命名选中项 | `Enter` 或 `F2` | `F2` |
| 删除选中项（需确认） | `Cmd + Backspace` 或 `Delete` | `Delete` |
| 快速预览选中文件 | `Space` | `Space` |
| 返回上级目录 | `Cmd + ↑` 或 `Backspace` | `Alt + ↑` 或 `Backspace` |
| 切换左右栏焦点 | `Tab` | `Tab` |

### 3.5 远程文件预览与编辑双轨交互

1. **轨道一：轻量内置预览 / 编辑弹窗**
   - **适用场景**：快速查看图片（PNG/JPG/GIF/WebP/SVG）及快速修改配置文件（`.env`、`.conf`、`.json`、`.yaml`、`.txt`、`.md`、日志、脚本等）。
   - **防护限制**：默认检测文件大小（例如文本限制 `2MB`、图片限制 `10MB`），超出阈值提示“文件较大，建议下载到本地或使用外部编辑器打开”。
   - **保存流程**：内置编辑器修改后显示“未保存”红点，`Cmd/Ctrl + S` 直接写回远程文件并提示保存成功；若原文件在打开后远程发生变更，弹出覆盖确认。

2. **轨道二：外部编辑器打开与监听自动回传**
   - **工作流**：
     1. 用户在远程文件右键选择「使用外部编辑器打开」（支持系统默认应用或指定如 VS Code）。
     2. 后端在系统临时目录创建隔离会话路径（如 `<TempDir>/ftpgo-edit/<sessionId>/<hash>/<filename>`）并下载文件。
     3. 后端调用系统打开文件，同时由 `fsnotify` 注册文件修改监听（加入 `500ms` 写入防抖，兼容编辑器原子保存时的 `Rename/Create` 事件）。
     4. 当检测到本地保存时：
        - 若开启“保存自动回传”（默认开启），直接加入高优先级上传覆盖原远程文件，并在界面顶部/底栏给出轻量 Toast 提示“已自动同步 `<filename>` 到远程”；
        - 若关闭自动回传，弹出操作条询问是否立即上传。
     5. 当连接标签关闭或应用退出时，自动清理关联的临时目录（若仍有未同步变更先提醒用户）。

---

## 4. 视觉设计系统、图标与国际化

### 4.1 品牌色板与视觉 Token

提取自应用图标 [resources/icon.png](../resources/icon.png)（天蓝背景、深海军蓝企鹅、暖黄文件夹、绿上传/蓝下载箭头），构建清晰一致的语义色板：

| 语义用途 | 浅色模式 (Light) | 深色模式 (Dark) | 来源与说明 |
| :--- | :--- | :--- | :--- |
| **品牌主色 (Primary)** | `#257BFF` | `#4D94FF` | 呼应图标天蓝渐变，用于主按钮、激活标签、选中高亮 |
| **深色辅助 / 图标文字** | `#2B3252` | `#E2E8F0` | 呼应图标深海军蓝轮廓与 `FtpGo` 字样 |
| **文件夹暖黄 (Folder)** | `#F5B700` / `#FFC93C` | `#FFD15C` | 呼应图标手抱文件夹颜色，用于所有目录图标 |
| **上传状态绿 (Upload)** | `#16A34A` / `#22C55E` | `#4ADE80` | 呼应图标绿色向上箭头，用于上传进度与徽标 |
| **下载状态蓝 (Download)** | `#0284C7` / `#38BDF8` | `#38BDF8` | 呼应图标蓝色向下箭头，用于下载进度与徽标 |
| **生产环境警示 (Danger)** | `#DC2626` | `#F87171` | 删改确认、连接错误、生产标签警示 |
| **主背景 / 面板表面** | `#F8FAFC` / `#FFFFFF` | `#0F172A` / `#1E293B` | 保持高可读性与柔和层次对比 |
| **边框与分割线** | `#E2E8F0` | `#334155` | 1px 细分割线，避免厚重阴影 |

### 4.2 主题切换策略

- 提供三种模式：**跟随系统（默认）**、**浅色模式**、**深色模式**。
- 通过 CSS Variables 定义全部颜色 Token，切换时即时生效，并将用户选择持久化到 `settings.json`，同时响应系统外观变化事件。

### 4.3 国际化（i18n）设计

- **支持语言**：简体中文（`zh-CN`，默认）、英文（`en-US`）。
- **分层策略**：
  - **前端 UI 文案**：使用轻量型安全 i18n JSON 字典（React Context / Hook），切换语言后界面零重启实时刷新。
  - **后端错误提示**：Go 服务返回结构化的 `AppError{Code, Params, RawMessage}`，由前端根据错误码映射为友好的中英文可读提示（同时保留底层原始错误详情供展开排查）。
  - **原生菜单同步**：语言切换后通过 MyGo 通知后端重建应用原生菜单文案。

### 4.4 应用图标说明

- 当前已将用户提供的图标无损转换为标准 `1024×1024` PNG 放置于 [resources/icon.png](../resources/icon.png)，满足 MyGo 默认资源路径约定。
- **打包提示**：原图自带圆角外侧的白色底角。在 macOS `.app` 图标规范中圆角裁切较友好；若后续在 Windows（`.ico`）或 Linux 任务栏中希望呈现完全透明圆角外框，只需将 `resources/icon.png` 四角替换为透明通道即可，无需改动任何代码。

---

## 5. Go 后端架构与核心子系统设计

### 5.1 推荐项目目录结构

```text
ftpgo/
├── main.go                     # MyGo 入口：初始化窗口、原生菜单、绑定服务与生命周期
├── mygo.config.ts              # MyGo 应用配置（name/slug/identifier/version/图标/打包参数）
├── go.mod
├── go.sum
├── resources/
│   └── icon.png                # 1024×1024 应用图标
├── docs/
│   └── DESIGN.md               # 本设计文档
├── internal/
│   ├── model/                  # 公共数据结构：SiteConfig、Entry、TransferTask、AppError
│   ├── protocol/               # 统一远程协议抽象层
│   │   ├── client.go           # Client 接口与工厂方法
│   │   ├── ftp_client.go       # FTP / FTPS 实现（含主动/被动、TLS、GBK 转码、日志钩子）
│   │   └── sftp_client.go      # SFTP 实现（含密码/私钥/Agent、TOFU known_hosts）
│   ├── session/                # 多标签连接会话管理、心跳保活与断线自动重连
│   ├── transfer/               # 传输队列调度器、站点独立连接池、断点续传、冲突协同
│   ├── store/                  # 配置原子持久化（sites/settings/known_hosts）+ 系统钥匙串封装
│   ├── editor/                 # 临时目录管理、外部应用唤起与 fsnotify 监听回传
│   └── service/                # 暴露给 MyGo IPC 的聚合服务结构体（Site/Session/LocalFS/Transfer/Editor/App）
└── frontend/                   # Vite + React + TypeScript + Tailwind CSS 前端工程
    ├── package.json
    ├── index.html
    └── src/
        ├── mygo.ts             # 由 `mygo generate` 自动生成的类型安全 TS 客户端与事件订阅
        ├── stores/             # Zustand 状态（tabs/sites/transfers/logs/settings）
        ├── i18n/               # zh-CN / en-US 语言包
        ├── components/         # 侧边栏、双栏文件浏览器、队列抽屉、预览编辑弹窗、站点表单等
        └── App.tsx
```

### 5.2 统一协议抽象接口（`internal/protocol`）

通过统一的 `Client` 接口屏蔽 FTP、FTPS 与 SFTP 的底层协议差异，使上层会话管理与传输引擎保持一致：

```go
type ProtocolType string

const (
    ProtocolFTP  ProtocolType = "ftp"
    ProtocolFTPS ProtocolType = "ftps"
    ProtocolSFTP ProtocolType = "sftp"
)

type Entry struct {
    Name    string    `json:"name"`
    Path    string    `json:"path"`
    IsDir   bool      `json:"isDir"`
    IsLink  bool      `json:"isLink"`
    Size    int64     `json:"size"`
    ModTime time.Time `json:"modTime"`
    Mode    string    `json:"mode"` // 如 "0755"
}

// Capabilities 是协议级保证的静态声明，不是单次请求的探测结果。
type Capabilities struct {
    Chmod          bool `json:"chmod"`
    DownloadResume bool `json:"downloadResume"`
    UploadResume   bool `json:"uploadResume"`
    AtomicRename   bool `json:"atomicRename"`
}

type Client interface {
    Connect(ctx context.Context) error
    Close() error
    Ping(ctx context.Context) error
    Capabilities() Capabilities

    List(ctx context.Context, remotePath string) ([]Entry, error)
    Stat(ctx context.Context, remotePath string) (*Entry, error)
    Mkdir(ctx context.Context, remotePath string) error
    Rename(ctx context.Context, oldPath, newPath string) error
    Remove(ctx context.Context, remotePath string, recursive bool) error
    Chmod(ctx context.Context, remotePath string, mode uint32) error

    // 流式传输支持 offset 断点续传
    OpenRead(ctx context.Context, remotePath string, offset int64) (io.ReadCloser, error)
    OpenWrite(ctx context.Context, remotePath string, offset int64) (io.WriteCloser, error)
}
```

#### 协议适配要点

- **FTP / FTPS 适配器**：
  - **加密模式**：支持纯 FTP、显式 TLS（`AUTH TLS`，通常端口 21）、隐式 TLS（直接 TLS 握手，通常端口 990）。
  - **自签名证书**：支持站点级开关“允许自签名/未受信任证书”（映射 `tls.Config{InsecureSkipVerify: true}`），默认关闭以保证安全。
  - **数据连接模式**：默认被动模式（PASV），可按站点切换为主动模式（PORT）。
  - **编码转换**：支持 `UTF-8`（默认）与 `GBK/GB18030` 切换，在路径编码、目录列表解析与文件名展示层统一双向转码。
  - **日志钩子**：拦截控制通道指令与状态码，脱敏 `PASS` 参数后推送到命令日志。
- **WebDAV 适配器**：详见 §5.6。
- **SFTP 适配器**：
  - **认证方式**：支持密码认证、SSH 私钥文件（支持带口令或不带口令，兼容 OpenSSH / RSA / Ed25519 / ECDSA）、系统 `ssh-agent` 认证。
  - **主机指纹校验（TOFU）**：首次连接未知主机时，暂停握手并通过事件弹窗向用户展示主机、端口、密钥算法与 SHA256 指纹；用户确认信任后持久化写入应用私有的 `known_hosts` 文件。若后续服务端指纹发生变化，发出高危变更告警并阻断连接，防止中间人攻击。

### 5.3 会话管理、保活与自动重连（`internal/session`）

- **连接隔离**：每个打开的远程标签页拥有独立的**浏览控制连接**，确保浏览目录、重命名、刷新等操作响应迅速，不会被大文件上传/下载堵死。
- **心跳保活**：后台定时器每隔固定间隔（默认 `30s`，可配置）发送轻量心跳（FTP `NOOP` / SFTP `Getwd` 或 `KeepAlive` 请求），防止服务端空闲超时踢出。
- **自动重连**：当浏览操作遇到连接重置或超时错误时，尝试按退避策略自动重建会话并恢复到最后所在的远程工作目录；同时通过事件同步标签页连接状态（`connecting` / `connected` / `reconnecting` / `disconnected` / `error`）。

### 5.4 传输引擎与队列架构（`internal/transfer`）

1. **浏览与传输分离架构**：
   - 每个正在执行传输的站点由传输调度器按需维护独立**传输工作连接池**（容量受该站点并发上限限制，全局默认并发数 `3`，可在设置或站点高级项调整 `1~8`）。
   - 若某些老旧 FTP 服务器限制单 IP 最大连接数，用户可在站点高级选项将并发数设为 `1`。

2. **目录递归与任务拆分**：
   - 当用户拖入或选择文件夹上传/下载时，先以 `scanning` 状态递归展开目标文件树，统计总文件数与总字节数后拆分为独立子任务或聚合任务进度，支持整组暂停/取消。

3. **任务状态机**：
   ```text
   queued ──▶ scanning ──▶ running ──▶ completed
     ▲                       │  ▲
     │                       ▼  │
     └──── retry ◀─────── paused / conflict / failed / canceled
   ```

4. **断点续传与失败重试**：
   - **断点续传**：暂停或意外断线后重新开始时，检查目标已存在长度并校验可用性（FTP 发送 `REST <offset>`、SFTP `OpenFile` 并 `Seek(offset)`），若服务器不支持 `REST` 则自动退化为从头重传。
   - **失败重试**：网络抖动或临时超时错误自动触发最多 3 次指数退避重试（如 `1s -> 3s -> 8s`），认证失败或权限不足等不可恢复错误直接标为 `failed` 并给出明确原因。

5. **同名冲突处理闭环**：
   - 传输启动前检查目标文件是否存在。若存在且未设置默认规则，当前文件进入 `conflict` 状态并推送 `transfer:conflict` 事件到前端弹窗（展示源文件与目标文件的大小、修改时间对比）。
   - 用户可选择：**覆盖** / **跳过** / **自动重命名（如 `file (1).txt`）** / **仅当源文件较新时覆盖**，并可勾选**“应用到本次批量后续冲突”**。

### 5.5 配置与凭证安全存储（`internal/store`）

所有本地持久化数据均置于系统标准应用配置目录（`os.UserConfigDir()/FtpGo/`）：

- **`sites.json`**：存储站点分组与站点元信息（名称、颜色标签、环境标识、协议、主机、端口、用户名、认证类型、私钥路径、编码、TLS/PASV 选项、默认本地/远程目录、最近连接时间等），**绝不写入明文密码或私钥口令**，仅存 `credentialRef`（如 `ftpgo:site:<uuid>:password`、`ftpgo:site:<uuid>:passphrase`）。
- **系统原生钥匙串**：通过 `go-keyring` 按 `credentialRef` 读写密码与私钥口令。
- **`settings.json`**：全局主题、语言、并发传输数、默认冲突策略、隐藏文件显示、外置编辑器路径、保存自动回传开关、窗口尺寸与位置记忆。
- **`known_hosts`**：SFTP 主机公钥指纹记录文件。
- **配置导入导出（默认脱敏）**：
  - 导出为可移植的 `.ftpgo.json`（含版本号与分组/站点结构），**剔除所有密码和私钥口令**，私钥文件仅保留路径引用提醒。
  - 导入时自动校验格式与冲突站点处理（跳过或重命名导入），对缺失密码的站点在首次连接时弹窗提示补充密码并可选择存入系统钥匙串。

---

## 6. MyGo IPC 绑定与事件推送契约

### 6.1 Go 后端服务绑定（`mygo.Bind` + `mygo generate`）

在 `main.go` 中通过 `mygo.Bind(...)` 注册以下 6 个核心服务结构体，由 `mygo generate` 自动生成对应的 TypeScript 异步调用客户端（`frontend/src/mygo.ts`）：

| Go 服务名 | 核心方法职责 |
| :--- | :--- |
| **`SiteService`** | `ListSites()`、`SaveSite(site, secrets)`、`DeleteSite(id)`、`SaveGroup(...)`、`TestConnection(site, secrets)`、`ImportSites(filePath)`、`ExportSites(siteIds, filePath)` |
| **`SessionService`** | `Connect(siteOrQuickConfig)`、`Disconnect(sessionId)`、`Reconnect(sessionId)`、`ListRemoteDir(sessionId, path)`、`Mkdir(sessionId, path)`、`CreateFile(sessionId, path)`、`Rename(sessionId, oldPath, newPath)`、`Delete(sessionId, paths)`、`Chmod(sessionId, paths, mode)`、`RespondHostKey(promptId, trust)` |
| **`LocalFSService`** | `GetHomeDir()`、`ListLocalDir(path)`、`Mkdir(path)`、`CreateFile(path)`、`Rename(oldPath, newPath)`、`Delete(paths, toTrash)`、`OpenInOS(path)`、`RevealInFileManager(path)` |
| **`TransferService`** | `EnqueueUpload(sessionId, localPaths, remoteDir)`、`EnqueueDownload(sessionId, remotePaths, localDir)`、`PauseTask(taskId)`、`ResumeTask(taskId)`、`RetryTask(taskId)`、`CancelTask(taskId)`、`ClearFinished()`、`ResolveConflict(conflictId, action, applyAll)` |
| **`EditorService`** | `ReadRemotePreview(sessionId, remotePath)`、`SaveRemoteText(sessionId, remotePath, content)`、`OpenWithExternalEditor(sessionId, remotePath, appPath)`、`UploadEditedTempFile(editId)`、`DiscardTempEdit(editId)` |
| **`AppService`** | `GetSettings()`、`UpdateSettings(settings)`、`PickFiles(opts)`、`PickDirectory(opts)`、`PickSavePath(opts)`、`SetLanguage(lang)`、`SetTheme(theme)`、`GetAppInfo()` |

### 6.2 后端实时事件推送（`mygo.NewEvent[T]`）

后端通过 `mygo.NewEvent[T]` 向窗口推送实时状态，前端通过 `events.<name>.on(...)` 订阅：

| 事件名称 | 负载关键字段 | 推送策略与说明 |
| :--- | :--- | :--- |
| **`transfer:progress`** | 批量进度数组：`taskId`、`status`、`transferredBytes`、`totalBytes`、`speedBps`、`etaSeconds`、`error` | **150ms 节流合并推送**，避免高频 IO 回调导致 WebView 渲染卡顿 |
| **`transfer:conflict`** | `conflictId`、`taskId`、`fileName`、`sourceStat`、`targetStat`、`direction` | 触发前端同名冲突决策弹窗 |
| **`session:state`** | `sessionId`、`state`、`remotePath`、`message` | 同步顶部连接标签页指示灯与状态提示 |
| **`session:hostkey`** | `promptId`、`sessionId`、`host`、`port`、`algorithm`、`fingerprint`、`isChanged` | 触发 SFTP 首次主机指纹确认或指纹变更告警弹窗 |
| **`log:entry`** | `sessionId`、`timestamp`、`level`、`protocol`、`message` | 实时写入底部命令日志面板 |
| **`editor:changed`** | `editId`、`sessionId`、`remotePath`、`syncStatus`、`message` | 通知前端外部编辑器本地保存与自动回传结果 |

### 6.3 MyGo 原生桌面能力接入

- **原生对话框（`mygo.Dialog`）**：用于选择本地上传文件/目录、选择 SSH 私钥文件、选择外置编辑器应用以及选择配置导入/导出路径，所有对话框调用均在绑定方法 goroutine 中执行以免阻塞 UI。
- **原生应用菜单**：配置 macOS 顶部菜单栏与 Windows 窗口菜单（文件：新建连接/导入导出；视图：切换侧边栏/切换双栏/刷新；传输：暂停全部/继续全部；帮助：关于 FtpGo/检查环境）。
- **系统文件拖放**：接入 MyGo 原生拖放文件列表读取能力，获取从 Finder / Windows 资源管理器拖入系统的真实文件绝对路径列表并投递至 `TransferService.EnqueueUpload`。
- **窗口状态记忆**：启动时恢复上次关闭时的窗口宽高、坐标与最大化状态，并配置 `mygo.config.ts` 中的 `resources/icon.png` 打包属性。

---

## 7. 分阶段开发计划与验收标准

### Phase 0：环境升级与 MyGo 工程初始化
- **工作内容**：
  1. 将本机 Go 升级至 `1.27+`，运行 `mygo doctor` 确认依赖无误。
  2. 初始化 MyGo 项目骨架与 `mygo.config.ts`，配置应用名 `FtpGo`、Bundle Identifier 及图标 `resources/icon.png`。
  3. 搭建 `frontend/`（Vite + React + TypeScript + Tailwind CSS）并跑通 `mygo generate` 前后端双向调用与事件推送最小 Demo。
- **验收标准**：`go tool mygo dev` 可正常拉起带有 FtpGo 图标的桌面窗口，前端可调用 Go 测试方法并接收实时事件。

### Phase 1：多连接管理与双栏浏览（MVP 核心可用）
- **工作内容**：
  1. 实现 `internal/store`（原子 JSON 站点/分组 CRUD + `go-keyring` 系统钥匙串存取 + 脱敏导入导出）。
  2. 实现 `internal/protocol`（FTP / FTPS / SFTP 连接、列目录、新建、重命名、删除、chmod、GBK 转码、TOFU 主机指纹确认）。
  3. 实现 `internal/session`（多标签独立连接会话、30s 心跳保活、断线自动重连）。
  4. 实现 `LocalFSService` 与前端主界面（站点侧边栏、多连接标签页、快速连接、双栏/单栏切换、虚拟滚动文件列表、路径面包屑、基础右键操作）。
- **验收标准**：可管理多个 FTP/FTPS/SFTP 站点并在多个标签页同时连接，完成左右双栏目录浏览与文件基础增删改。

### Phase 2：高并发传输引擎与命令日志
- **工作内容**：
  1. 实现 `internal/transfer`（浏览与传输连接池分离、并发调度、目录递归展开、断点续传、指数退避重试）。
  2. 实现同名冲突交互闭环（后端挂起等待 + 前端对比弹窗 + “应用到全部”）。
  3. 接入前端双栏内部拖拽投递与系统外部文件拖入上传。
  4. 完成底部可折叠抽屉（传输队列面板 + 实时命令日志面板）。
- **验收标准**：大文件与多级目录批量上传/下载稳定不卡顿目录浏览；暂停/恢复与断线续传可用；外部拖入与同名冲突策略符合预期。

### Phase 3：预览编辑、视觉打磨与跨平台打包
- **工作内容**：
  1. 实现内置轻量图片预览与文本/代码编辑弹窗（CodeMirror 6）。
  2. 实现 `internal/editor`（临时工作区 + `fsnotify` 防抖监听外部编辑器保存自动回传 + 退出清理）。
  3. 完善浅色/深色/跟随系统三态主题、中英文双语切换、macOS/Windows 原生菜单与全套快捷键。
  4. 完善单元测试与集成测试，执行 `go tool mygo build` 完成 macOS（arm64/amd64）与 Windows（amd64）安装包构建与真机冒烟验证。
- **验收标准**：内置与外部编辑回传顺畅无临时文件残留；主题/语言实时切换无错位；macOS 与 Windows 打包产物图标、连接、传输全链路验收通过。

---

## 5.6 统一协议契约与 WebDAV 适配

本节记录一次性的架构决策，后续新增协议应直接复用，不再重复设计。

### 5.6.1 统一契约

- `protocol.Client` 是**唯一**的远程文件系统抽象；会话层、传输层、连接池都不感知具体协议，也不出现 `protocol == "sftp"` 之类的能力判断。
- `Capabilities()` 是接口的正式方法，代表**协议级保证**：单次服务端拒绝不能让能力声明永久变化，服务端差异通过错误返回。
- 所有可能阻塞的操作（含 `Connect`）都接收 `context.Context`，取消信号从 IPC → Service → Session/Transfer → 适配器 → 网络请求全程贯通；前端 TypeScript API 不暴露 `context.Context`。
- 读写流契约：`OpenRead/OpenWrite` 返回的流在 `Close` 时释放底层资源；上下文取消后必须尽快返回取消错误；适配器不得把整个文件缓冲到内存。
- 可选接口：适配器若需要上传总长度（例如 WebDAV 的 `PUT` 必须带 `Content-Length`），实现 `WriteSizeAware.OpenWriteSized(ctx, path, offset, size)`；传输引擎在存在该接口时优先使用，否则退回 `OpenWrite`。
- `offset` 语义固定：`OpenRead(path, offset)` 从指定字节读，`OpenWrite(path, offset)` 从指定字节续写；不支持的能力必须返回 `ErrUnsupportedOperation`，**禁止**伪装成从头写入成功。

| 适配器 | `Chmod` | `DownloadResume` | `UploadResume` | `AtomicRename` |
| :--- | :--- | :--- | :--- | :--- |
| FTP / FTPS | 否 | 是（`REST`） | 是（`REST` + `STOR`） | 是（`RNFR`/`RNTO`） |
| SFTP | 是 | 是 | 是 | 是 |
| WebDAV | 否 | 是（`Range` + `206` 确认） | 否 | 是（`MOVE`） |

### 5.6.2 统一错误分类

`internal/model/errors.go` 定义可 `errors.Is` 判定的哨兵错误，`AppError` 通过 `Unwrap()` 同时保留 i18n 错误码：

```go
errors.Is(err, model.ErrUnsupportedOperation)
errors.Is(err, model.ErrAuthentication)
errors.Is(err, model.ErrPermissionDenied)
errors.Is(err, model.ErrNotFound)
errors.Is(err, model.ErrConflict)
errors.Is(err, model.ErrLocked)
errors.Is(err, model.ErrTimeout)
errors.Is(err, model.ErrProtocol)
errors.Is(err, context.Canceled)
```

`ErrProtocol` 用于「响应格式异常 / 非预期的协议状态」等无法归入上述分类的场景。传输引擎把 `ErrAuthentication`、`ErrPermissionDenied`、`ErrUnsupportedOperation` 视为不可重试，其余错误按退避策略重试。

上层按分类展示本地化文案，日志只记录协议、操作与状态码，不记录 URL 查询串、响应体或认证头。

### 5.6.3 连接池与取消

- 借用、健康检查、操作执行与归还共享同一个上下文；操作被取消或客户端状态不确定时，连接直接销毁而不放回复用池。
- WebDAV 的 `Close()` 关闭空闲 HTTP 连接；已关闭实例不会再被复用。

### 5.6.4 WebDAV 适配边界

- **配置**：站点新增非敏感字段 `WebDAVURL`（完整基础 URL）。`Host`/`Port` 由该 URL 派生，仅用于兼容公共站点模型；旧 FTP/FTPS/SFTP 配置完全不变。
- **连接探测**：`Connect(ctx)` 执行一次只读 `PROPFIND Depth: 0`。只有 `207 Multi-Status` 且 XML 有效才算连接成功；普通 `200` 页面、`405/501` 分别报「非 WebDAV」「不支持」。
- **认证**：HTTPS 下按服务端 `WWW-Authenticate` 挑战自动协商 Basic / Digest（`github.com/icholy/digest`），单个请求最多重试一次；认证成功后仅在**同一主机**内复用，跨主机重定向不携带凭据。`http://` 只允许匿名访问，填写用户名或密码时直接拒绝连接（`AllowInsecureTLS` 只表达跳过证书校验，不表达允许明文凭据）。
- **TLS**：默认严格校验证书；仅站点级「允许自签名证书」开关可跳过。
- **路径边界**：客户端路径始终相对基础 URL 根部；`path.Clean` 归一化，`href` 与重定向都必须落在根路径内，否则忽略或拒绝。
- **能力映射**：`PROPFIND` → 列表/元数据，`GET`（可选 `Range`）→ 下载，`PUT` → 上传，`MKCOL` → 建目录，`DELETE` → 删除，`MOVE`（`Overwrite: F`）→ 重命名；不实现 `LOCK/UNLOCK`，`Chmod` 返回 `ErrUnsupportedOperation`。
- **XML 安全**：识别 `{DAV:}` 命名空间而不依赖 `d:` 前缀；限制响应总字节数（8 MiB）、成员数量与嵌套深度；`encoding/xml` 不解析外部实体。
- **写入策略**：默认直接 `PUT`；上传续传一律拒绝；重命名默认不覆盖目标（`412` → `ErrConflict`）。

### 5.6.5 测试分层

| 层次 | 位置 | 覆盖内容 |
| :--- | :--- | :--- |
| 统一契约测试 | `internal/protocol/client_contract_test.go` | 同一组断言跑 FTP / SFTP / WebDAV：能力声明、增删改查、offset 语义、不支持操作 |
| 协议专属测试 | `internal/protocol/*_test.go` | GBK、FTPS 自签名、TOFU 指纹、WebDAV XML/认证/重定向/路径越界 |
| 上层集成测试 | `internal/session`、`internal/transfer`、`internal/store`、`internal/service` | 会话隔离、断线重连、能力驱动的操作拦截、配置规范化 |

### 5.6.6 新增协议的扩展步骤

1. 在 `model` 增加 `ProtocolType` 常量，并在 `DefaultPort`、`SiteConfig` 中登记协议专用非敏感字段。
2. 新建 `internal/protocol/<proto>_client.go`，实现 `Client` 全部方法与 `Capabilities()`；不支持的能力返回 `ErrUnsupportedOperation`。
3. 在 `DefaultFactory.NewClient` 注册；为站点配置增加 `normalizeSiteDefaults` 归一化。
4. 复用 `model` 的哨兵错误做分类，映射状态码/错误码，禁止把凭据写入日志或配置。
5. 在 `internal/protocol/client_contract_test.go` 增加一个 case，并补充协议专属测试。
6. 前端只通过 `Capabilities()` 控制功能可见性；协议名判断仅保留在协议选择、图标和专属配置区域。
