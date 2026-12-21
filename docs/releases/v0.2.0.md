### 新功能

- **WebDAV 协议支持**：新增 `webdav` 站点类型，用完整基础 URL（如 `https://cloud.example.com/remote.php/dav/files/alice/`）配置连接，支持目录浏览、元数据读取、流式下载、流式上传、新建目录、删除与重命名。旧 FTP / FTPS / SFTP 站点配置与行为保持不变。
- **统一协议契约**：`protocol.Client` 新增 `Capabilities()` 与统一的错误分类（`ErrUnsupportedOperation`、`ErrAuthentication`、`ErrNotFound`、`ErrConflict` 等），会话层、传输层与 UI 依据能力声明工作，不再散落协议名称判断。
- **能力驱动的界面**：`chmod` 菜单、断点续传等能力由会话能力决定；不支持的操作用统一的 `ErrUnsupportedOperation` 本地化提示，而不是静默失败。
- **WebDAV 快速连接**：支持 `webdav://` 与 `webdavs://` 快速连接别名，解析后内部统一保存为 WebDAV + HTTP(S) URL。

### 安全说明

- WebDAV 用户名密码认证仅在 `https://` 下发送；`http://` 只允许匿名访问，填写凭据会直接拒绝连接。
- 认证按服务端 `WWW-Authenticate` 挑战自动协商 Basic / Digest，单个请求最多重试一次；跨主机重定向不携带凭据，重定向不得超出配置的 WebDAV 根路径。
- 默认严格校验 TLS 证书；自签名证书需在站点高级选项中显式开启「允许自签名 / 未受信任 TLS 证书」。
- PROPFIND 响应限制总大小、成员数量与嵌套深度，XML 外部实体不会被解析；日志与错误信息不包含密码或 `Authorization` 头。

### 已知限制

- WebDAV 不支持上传断点续传（`offset != 0` 会返回明确错误），也不实现 `LOCK/UNLOCK` 与 `chmod`。
- 下载断点续传要求服务端返回 `206 Partial Content`；忽略 `Range` 的服务器会返回「服务器不支持断点下载」。
- 原子上传（临时文件 + `MOVE`）暂未默认启用。

### 测试

- 新增统一协议契约测试，同一组断言覆盖 FTP、SFTP 与 WebDAV。
- 新增 WebDAV 专属测试：匿名 HTTP CRUD、Range 下载、HTTPS Basic/Digest 挑战、明文 HTTP 凭据拒绝、非 WebDAV 端点识别与跨根路径重定向拒绝。
