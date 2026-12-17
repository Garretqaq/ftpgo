package model

import (
	"fmt"
	"time"
)

type ProtocolType string

const (
	ProtocolFTP  ProtocolType = "ftp"
	ProtocolFTPS ProtocolType = "ftps"
	ProtocolSFTP ProtocolType = "sftp"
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

// SiteConfig stores non-sensitive site metadata. Plaintext secrets are never persisted here.
type SiteConfig struct {
	ID               string       `json:"id"`
	GroupID          string       `json:"groupId"`
	Name             string       `json:"name"`
	Color            string       `json:"color"`
	EnvTag           string       `json:"envTag"`
	Protocol         ProtocolType `json:"protocol"`
	Host             string       `json:"host"`
	Port             int          `json:"port"`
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

func DefaultPort(proto ProtocolType, ftps FTPSMode) int {
	switch proto {
	case ProtocolSFTP:
		return 22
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
}

// AppError provides structured error codes for i18n mapping alongside raw details.
type AppError struct {
	Code       string            `json:"code"`
	Params     map[string]string `json:"params,omitempty"`
	RawMessage string            `json:"rawMessage"`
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
