package protocol

import (
	"context"
	"io"

	"ftpgo/internal/model"
	"ftpgo/internal/store"
)

// HostKeyVerifier resolves unknown or mismatched SSH host keys via TOFU callback.
type HostKeyVerifier interface {
	VerifyHostKey(ctx context.Context, prompt model.HostKeyPrompt) (trust bool, err error)
}

// LogSink receives protocol command/response lines with secrets already redacted.
type LogSink func(entry model.LogEntry)

// Client defines the unified remote file protocol abstraction for FTP, FTPS, SFTP, and WebDAV.
type Client interface {
	Connect(ctx context.Context) error
	Close() error
	Ping(ctx context.Context) error

	// Capabilities reports the protocol-level guarantees of this adapter.
	Capabilities() model.Capabilities

	List(ctx context.Context, remotePath string) ([]model.Entry, error)
	Stat(ctx context.Context, remotePath string) (*model.Entry, error)
	Mkdir(ctx context.Context, remotePath string) error
	Rename(ctx context.Context, oldPath, newPath string) error
	Remove(ctx context.Context, remotePath string, recursive bool) error
	Chmod(ctx context.Context, remotePath string, mode uint32) error

	OpenRead(ctx context.Context, remotePath string, offset int64) (io.ReadCloser, error)
	OpenWrite(ctx context.Context, remotePath string, offset int64) (io.WriteCloser, error)
}

// WriteSizeAware is optionally implemented by adapters that need the total size
// up front for streaming uploads (some WebDAV servers reject chunked PUT).
type WriteSizeAware interface {
	OpenWriteSized(ctx context.Context, remotePath string, offset, size int64) (io.WriteCloser, error)
}

// ListProgressClient is optionally implemented by protocol clients that support
// progress reporting and cancellation during large directory listings.
type ListProgressClient interface {
	ListWithProgress(ctx context.Context, remotePath string, onProgress func(loaded int)) ([]model.Entry, error)
}

type DialOptions struct {
	SessionID   string
	Site        model.SiteConfig
	Secrets     model.SiteSecrets
	KnownHosts  *store.KnownHostsStore
	HostKeyHook HostKeyVerifier
	LogHook     LogSink
}

// Factory builds protocol clients for browsing and isolated transfer pools.
type Factory interface {
	NewClient(opts DialOptions) (Client, error)
}

type DefaultFactory struct{}

func (DefaultFactory) NewClient(opts DialOptions) (Client, error) {
	switch opts.Site.Protocol {
	case model.ProtocolSFTP:
		return NewSFTPClient(opts), nil
	case model.ProtocolWebDAV:
		return NewWebDAVClient(opts), nil
	case model.ProtocolFTP, model.ProtocolFTPS:
		return NewFTPClient(opts), nil
	default:
		return nil, model.NewAppError("UNSUPPORTED_PROTOCOL", string(opts.Site.Protocol))
	}
}
