package model

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type ProtocolType string

const (
	ProtocolFTP    ProtocolType = "ftp"
	ProtocolFTPS   ProtocolType = "ftps"
	ProtocolSFTP   ProtocolType = "sftp"
	ProtocolWebDAV ProtocolType = "webdav"
)

type FTPSMode string

const (
	FTPSModeNone     FTPSMode = "none"
	FTPSModeExplicit FTPSMode = "explicit"
	FTPSModeImplicit FTPSMode = "implicit"
)

type AuthType string

const (
	AuthPassword   AuthType = "password"
	AuthPrivateKey AuthType = "private_key"
	AuthSSHAgent   AuthType = "ssh_agent"
)

type Charset string

const (
	CharsetUTF8 Charset = "utf-8"
	CharsetGBK  Charset = "gbk"
)

type SiteGroup struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	SortOrder int    `json:"sortOrder"`
}

// SiteConfig stores non-sensitive site metadata. Plaintext secrets are never
// persisted here. WebDAVURL is the canonical WebDAV base URL; Host/Port are
// derived from it and kept so the rest of the app can use one site model.
type SiteConfig struct {
	ID               string       `json:"id"`
	GroupID          string       `json:"groupId"`
	Name             string       `json:"name"`
	Color            string       `json:"color"`
	EnvTag           string       `json:"envTag"`
	Protocol         ProtocolType `json:"protocol"`
	Host             string       `json:"host"`
	Port             int          `json:"port"`
	WebDAVURL        string       `json:"webdavUrl,omitempty"`
	Username         string       `json:"username"`
	AuthType         AuthType     `json:"authType"`
	PrivateKeyPath   string       `json:"privateKeyPath"`
	FTPSMode         FTPSMode     `json:"ftpsMode"`
	AllowInsecureTLS bool         `json:"allowInsecureTls"`
	PassiveMode      bool         `json:"passiveMode"`
	Charset          Charset      `json:"charset"`
	DefaultLocalDir  string       `json:"defaultLocalDir"`
	DefaultRemoteDir string       `json:"defaultRemoteDir"`
	MaxConcurrency   int          `json:"maxConcurrency"`
	ForceListHidden  bool         `json:"forceListHidden,omitempty"`
	LastConnectedAt  *time.Time   `json:"lastConnectedAt,omitempty"`
	CredentialRef    string       `json:"credentialRef,omitempty"`
	HasPassword      bool         `json:"hasPassword"`
	HasPassphrase    bool         `json:"hasPassphrase"`
}

// SiteSecrets holds secret material passed between UI, memory, and local credentials storage.
type SiteSecrets struct {
	Password   string `json:"password,omitempty"`
	Passphrase string `json:"passphrase,omitempty"`
}

type Entry struct {
	Name    string    `json:"name"`
	Path    string    `json:"path"`
	IsDir   bool      `json:"isDir"`
	IsLink  bool      `json:"isLink"`
	Size    int64     `json:"size"`
	ModTime time.Time `json:"modTime"`
	Mode    string    `json:"mode"`
}

type TransferDirection string

const (
	TransferUpload   TransferDirection = "upload"
	TransferDownload TransferDirection = "download"
)

type TransferStatus string

const (
	TransferQueued    TransferStatus = "queued"
	TransferScanning  TransferStatus = "scanning"
	TransferRunning   TransferStatus = "running"
	TransferPaused    TransferStatus = "paused"
	TransferConflict  TransferStatus = "conflict"
	TransferCompleted TransferStatus = "completed"
	TransferFailed    TransferStatus = "failed"
	TransferCanceled  TransferStatus = "canceled"
)

type ConflictAction string

const (
	ConflictAsk            ConflictAction = "ask"
	ConflictOverwrite      ConflictAction = "overwrite"
	ConflictSkip           ConflictAction = "skip"
	ConflictRename         ConflictAction = "rename"
	ConflictOverwriteNewer ConflictAction = "overwrite_newer"
)

type TransferTask struct {
	ID               string            `json:"id"`
	BatchID          string            `json:"batchId"`
	SessionID        string            `json:"sessionId"`
	SiteID           string            `json:"siteId"`
	Direction        TransferDirection `json:"direction"`
	FileName         string            `json:"fileName"`
	LocalPath        string            `json:"localPath"`
	RemotePath       string            `json:"remotePath"`
	Status           TransferStatus    `json:"status"`
	TransferredBytes int64             `json:"transferredBytes"`
	TotalBytes       int64             `json:"totalBytes"`
	SpeedBps         int64             `json:"speedBps"`
	EtaSeconds       int64             `json:"etaSeconds"`
	Retries          int               `json:"retries"`
	Error            string            `json:"error,omitempty"`
	CreatedAt        time.Time         `json:"createdAt"`
	UpdatedAt        time.Time         `json:"updatedAt"`
}

type TransferProgressBatch struct {
	Tasks      []TransferTask `json:"tasks"`
	RemovedIDs []string       `json:"removedIds,omitempty"`
}

type FileStatInfo struct {
	Name    string    `json:"name"`
	Size    int64     `json:"size"`
	ModTime time.Time `json:"modTime"`
}

type ConflictPrompt struct {
	ConflictID string            `json:"conflictId"`
	TaskID     string            `json:"taskId"`
	BatchID    string            `json:"batchId"`
	FileName   string            `json:"fileName"`
	Direction  TransferDirection `json:"direction"`
	SourceStat FileStatInfo      `json:"sourceStat"`
	TargetStat FileStatInfo      `json:"targetStat"`
}

type HostKeyStatus string

const (
	HostKeyUnknown  HostKeyStatus = "unknown"
	HostKeyMatch    HostKeyStatus = "match"
	HostKeyMismatch HostKeyStatus = "mismatch"
)

type HostKeyPrompt struct {
	PromptID    string `json:"promptId"`
	SessionID   string `json:"sessionId"`
	Host        string `json:"host"`
	Port        int    `json:"port"`
	Algorithm   string `json:"algorithm"`
	Fingerprint string `json:"fingerprint"`
	IsChanged   bool   `json:"isChanged"`
}

type SessionStatus string

const (
	SessionConnecting   SessionStatus = "connecting"
	SessionConnected    SessionStatus = "connected"
	SessionReconnecting SessionStatus = "reconnecting"
	SessionDisconnected SessionStatus = "disconnected"
	SessionError        SessionStatus = "error"
)

type SessionStateEvent struct {
	SessionID  string        `json:"sessionId"`
	SiteID     string        `json:"siteId"`
	SiteName   string        `json:"siteName"`
	Status     SessionStatus `json:"status"`
	RemotePath string        `json:"remotePath"`
	Message    string        `json:"message,omitempty"`
}

type LogLevel string

const (
	LogInfo     LogLevel = "info"
	LogCommand  LogLevel = "command"
	LogResponse LogLevel = "response"
	LogError    LogLevel = "error"
)

type LogEntry struct {
	ID        string    `json:"id"`
	SessionID string    `json:"sessionId"`
	Timestamp time.Time `json:"timestamp"`
	Level     LogLevel  `json:"level"`
	Protocol  string    `json:"protocol"`
	Message   string    `json:"message"`
}

type PreviewResult struct {
	Kind     string    `json:"kind"` // text | image | too_large | binary
	FileName string    `json:"fileName"`
	MimeType string    `json:"mimeType"`
	Size     int64     `json:"size"`
	ModTime  time.Time `json:"modTime"`
	Content  string    `json:"content,omitempty"`
}

type SaveTextResult struct {
	Size    int64     `json:"size"`
	ModTime time.Time `json:"modTime"`
}

// NormalizeWebDAVURL validates and canonicalises a WebDAV base URL. The result
// always uses a lowercase scheme, has no credentials/query/fragment, and ends
// with a slash so relative path joins stay inside the configured root.
func NormalizeWebDAVURL(raw string) (*url.URL, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, errWebDAVURLRequired
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return nil, errWebDAVURLInvalid
	}
	u.Scheme = strings.ToLower(u.Scheme)
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, errWebDAVURLInvalid
	}
	if u.Hostname() == "" {
		return nil, errWebDAVURLInvalid
	}
	u.User = nil
	u.RawQuery = ""
	u.Fragment = ""
	u.RawPath = ""
	if u.Path == "" {
		u.Path = "/"
	}
	if !strings.HasSuffix(u.Path, "/") {
		u.Path += "/"
	}
	return u, nil
}

var (
	errWebDAVURLRequired = fmt.Errorf("webdav url is empty")
	errWebDAVURLInvalid  = fmt.Errorf("webdav url must be an absolute http:// or https:// url")
)

// WebDAVURLRequiredError reports a missing WebDAV URL.
func WebDAVURLRequiredError() error { return errWebDAVURLRequired }

// WebDAVURLInvalidError reports a malformed WebDAV URL.
func WebDAVURLInvalidError() error { return errWebDAVURLInvalid }

// ApplyWebDAVURL fills Host/Port from WebDAVURL for the webdav protocol so the
// rest of the app can keep using the shared site model.
func ApplyWebDAVURL(site SiteConfig) SiteConfig {
	if site.Protocol != ProtocolWebDAV {
		return site
	}
	site.FTPSMode = FTPSModeNone
	u, err := NormalizeWebDAVURL(site.WebDAVURL)
	if err != nil {
		return site
	}
	site.WebDAVURL = u.String()
	site.Host = u.Hostname()
	if portStr := u.Port(); portStr != "" {
		if p, convErr := strconv.Atoi(portStr); convErr == nil {
			site.Port = p
		}
	} else if u.Scheme == "http" {
		site.Port = 80
	} else {
		site.Port = 443
	}
	return site
}

// Capabilities describes protocol-level guarantees for a client adapter. It is a
// stable adapter declaration, not the result of probing a single request.
type Capabilities struct {
	Chmod          bool `json:"chmod"`
	DownloadResume bool `json:"downloadResume"`
	UploadResume   bool `json:"uploadResume"`
	AtomicRename   bool `json:"atomicRename"`
}

func DefaultPort(proto ProtocolType, ftps FTPSMode) int {
	switch proto {
	case ProtocolSFTP:
		return 22
	case ProtocolWebDAV:
		return 443
	case ProtocolFTPS:
		if ftps == FTPSModeImplicit {
			return 990
		}
		return 21
	default:
		return 21
	}
}

type WindowBounds struct {
	Width  int  `json:"width"`
	Height int  `json:"height"`
	X      int  `json:"x,omitempty"`
	Y      int  `json:"y,omitempty"`
	Saved  bool `json:"saved,omitempty"`
}

type AppSettings struct {
	Theme                 string         `json:"theme"`                 // system | light | dark
	Language              string         `json:"language"`              // zh-CN | en-US
	MaxConcurrency        int            `json:"maxConcurrency"`        // 1..8, default 3
	DefaultConflictAction ConflictAction `json:"defaultConflictAction"` // ask | overwrite | skip | rename | overwrite_newer
	DefaultDownloadDir    string         `json:"defaultDownloadDir"`
	ShowHiddenFiles       bool           `json:"showHiddenFiles"`
	KeepAliveSeconds      int            `json:"keepAliveSeconds"`
	WindowBounds          WindowBounds   `json:"windowBounds"`

	// Update settings. Field names are stable: older versions ignore them and
	// newer versions default missing fields instead of rewriting the file
	// (design Q91).
	UpdateCheckEnabled   bool   `json:"updateCheckEnabled"`
	UpdateAutoDownload   bool   `json:"updateAutoDownload"`
	UpdateCheckInterval  string `json:"updateCheckInterval"` // Go duration, e.g. "24h"
	UpdateIgnoredVersion string `json:"updateIgnoredVersion"`
}

// AppError provides structured error codes for i18n mapping alongside raw details.
// It may wrap one of the unified sentinel errors so callers can classify it with
// errors.Is while the UI still maps Code to a localized message.
type AppError struct {
	Code       string            `json:"code"`
	Params     map[string]string `json:"params,omitempty"`
	RawMessage string            `json:"rawMessage"`
	cause      error
}

// Unwrap exposes the classified sentinel error for errors.Is/errors.As.
func (e *AppError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.cause
}

// WithCause attaches a classified sentinel error to the application error.
func (e *AppError) WithCause(cause error) *AppError {
	if e != nil {
		e.cause = cause
	}
	return e
}

// WithParam records a safe, non-sensitive diagnostic value (for example a
// protocol name or HTTP status code) for logging and tests.
func (e *AppError) WithParam(key, value string) *AppError {
	if e == nil {
		return e
	}
	if e.Params == nil {
		e.Params = map[string]string{}
	}
	e.Params[key] = value
	return e
}

func (e *AppError) Error() string {
	if e == nil {
		return ""
	}
	if e.RawMessage != "" {
		return fmt.Sprintf("[%s] %s", e.Code, e.RawMessage)
	}
	return e.Code
}

func NewAppError(code, raw string) *AppError {
	return &AppError{Code: code, RawMessage: raw}
}

// NewClassifiedError builds an AppError that classifies as the given sentinel.
func NewClassifiedError(code, raw string, cause error) *AppError {
	return &AppError{Code: code, RawMessage: raw, cause: cause}
}

// UnsupportedError builds an AppError classified as ErrUnsupportedOperation.
func UnsupportedError(code, raw string) *AppError {
	return NewClassifiedError(code, raw, ErrUnsupportedOperation)
}

type RemoteDirQuery struct {
	SessionID    string `json:"sessionId"`
	Path         string `json:"path"`
	ForceRefresh bool   `json:"forceRefresh"`
	Filter       string `json:"filter"`
	ShowHidden   bool   `json:"showHidden"`
	SortField    string `json:"sortField"` // name | size | mode | modTime
	SortDir      string `json:"sortDir"`   // asc | desc
	Offset       int    `json:"offset"`
	Limit        int    `json:"limit"`
}

type RemoteDirPage struct {
	Path          string  `json:"path"`
	TotalCount    int     `json:"totalCount"`
	MatchCount    int     `json:"matchCount"`
	Offset        int     `json:"offset"`
	Items         []Entry `json:"items"`
	FromCache     bool    `json:"fromCache"`
	LoadElapsedMs int64   `json:"loadElapsedMs"`
}

type DirLoadProgressEvent struct {
	SessionID string `json:"sessionId"`
	Path      string `json:"path"`
	Loaded    int    `json:"loaded"`
	Done      bool   `json:"done"`
}

type LogEntryBatch struct {
	Entries []LogEntry `json:"entries"`
}
