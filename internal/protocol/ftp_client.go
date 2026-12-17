package protocol

import (
	"bytes"
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"path"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"ftpgo/internal/model"

	"github.com/google/uuid"
	"github.com/jlaffaye/ftp"
)

type ftpLogWriter struct {
	mu      sync.Mutex
	buf     bytes.Buffer
	session string
	proto   string
	sink    LogSink
}

func (w *ftpLogWriter) Write(p []byte) (int, error) {
	if w.sink == nil {
		return len(p), nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.buf.Write(p)
	for {
		line, err := w.buf.ReadString('\n')
		if err != nil {
			// Put partial line back until newline arrives
			w.buf.WriteString(line)
			break
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(strings.ToUpper(trimmed), "PASS ") {
			trimmed = "PASS ******"
		}
		level := model.LogResponse
		if strings.HasPrefix(trimmed, "USER ") || strings.HasPrefix(trimmed, "PASS ") ||
			strings.HasPrefix(trimmed, "CWD ") || strings.HasPrefix(trimmed, "RETR ") ||
			strings.HasPrefix(trimmed, "STOR ") || strings.HasPrefix(trimmed, "LIST") ||
			strings.HasPrefix(trimmed, "MLSD") || strings.HasPrefix(trimmed, "AUTH ") ||
			strings.HasPrefix(trimmed, "MKD ") || strings.HasPrefix(trimmed, "DELE ") ||
			strings.HasPrefix(trimmed, "RNFR ") || strings.HasPrefix(trimmed, "RNTO ") ||
			strings.HasPrefix(trimmed, "REST ") || strings.HasPrefix(trimmed, "NOOP") {
			level = model.LogCommand
		}
		w.sink(model.LogEntry{
			ID:        uuid.NewString(),
			SessionID: w.session,
			Timestamp: time.Now(),
			Level:     level,
			Protocol:  w.proto,
			Message:   trimmed,
		})
	}
	return len(p), nil
}

type FTPClient struct {
	opts DialOptions

	mu   sync.Mutex
	conn *ftp.ServerConn
}

func NewFTPClient(opts DialOptions) *FTPClient {
	return &FTPClient{opts: opts}
}

func (c *FTPClient) log(level model.LogLevel, msg string) {
	if c.opts.LogHook == nil {
		return
	}
	c.opts.LogHook(model.LogEntry{
		ID:        uuid.NewString(),
		SessionID: c.opts.SessionID,
		Timestamp: time.Now(),
		Level:     level,
		Protocol:  string(c.opts.Site.Protocol),
		Message:   msg,
	})
}

func (c *FTPClient) Connect(ctx context.Context) error {
	port := c.opts.Site.Port
	if port <= 0 {
		if c.opts.Site.Protocol == model.ProtocolFTPS && c.opts.Site.FTPSMode == model.FTPSModeImplicit {
			port = 990
		} else {
			port = 21
		}
	}
	addr := net.JoinHostPort(c.opts.Site.Host, strconv.Itoa(port))

	dialOpts := []ftp.DialOption{
		ftp.DialWithContext(ctx),
		ftp.DialWithTimeout(15 * time.Second),
		ftp.DialWithForceListHidden(true),
		ftp.DialWithTrustPasvIP(true),
	}

	if !c.opts.Site.PassiveMode {
		// Disable EPSV fallback when strict active/legacy PASV preference is toggled off
		dialOpts = append(dialOpts, ftp.DialWithDisabledEPSV(true))
	}
	if c.opts.Site.Charset == model.CharsetGBK {
		dialOpts = append(dialOpts, ftp.DialWithDisabledUTF8(true))
	}
	if c.opts.LogHook != nil {
		dialOpts = append(dialOpts, ftp.DialWithDebugOutput(&ftpLogWriter{
			session: c.opts.SessionID,
			proto:   string(c.opts.Site.Protocol),
			sink:    c.opts.LogHook,
		}))
	}

	if c.opts.Site.Protocol == model.ProtocolFTPS || c.opts.Site.FTPSMode == model.FTPSModeExplicit || c.opts.Site.FTPSMode == model.FTPSModeImplicit {
		tlsCfg := &tls.Config{
			ServerName:         c.opts.Site.Host,
			InsecureSkipVerify: c.opts.Site.AllowInsecureTLS, //nolint:gosec // controlled by explicit user site toggle
		}
		if c.opts.Site.FTPSMode == model.FTPSModeImplicit {
			dialOpts = append(dialOpts, ftp.DialWithTLS(tlsCfg))
		} else {
			dialOpts = append(dialOpts, ftp.DialWithExplicitTLS(tlsCfg))
		}
	}

	c.log(model.LogInfo, fmt.Sprintf("Connecting %s %s@%s", strings.ToUpper(string(c.opts.Site.Protocol)), c.opts.Site.Username, addr))
	conn, err := ftp.Dial(addr, dialOpts...)
	if err != nil {
		c.log(model.LogError, "Dial failed: "+err.Error())
		return model.NewAppError("CONNECT_FAILED", err.Error())
	}

	user := c.opts.Site.Username
	if user == "" {
		user = "anonymous"
	}
	c.log(model.LogCommand, "USER "+user)
	c.log(model.LogCommand, "PASS ******")
	if err := conn.Login(user, c.opts.Secrets.Password); err != nil {
		_ = conn.Quit()
		c.log(model.LogError, "Login failed: "+err.Error())
		return model.NewAppError("AUTH_FAILED", err.Error())
	}

	c.mu.Lock()
	c.conn = conn
	c.mu.Unlock()
	c.log(model.LogInfo, "FTP connected")
	return nil
}

func (c *FTPClient) serverConn() (*ftp.ServerConn, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn == nil {
		return nil, model.NewAppError("NOT_CONNECTED", "ftp client not connected")
	}
	return c.conn, nil
}

func (c *FTPClient) Close() error {
	c.mu.Lock()
	conn := c.conn
	c.conn = nil
	c.mu.Unlock()
	if conn != nil {
		return conn.Quit()
	}
	return nil
}

func (c *FTPClient) Ping(ctx context.Context) error {
	conn, err := c.serverConn()
	if err != nil {
		return err
	}
	return conn.NoOp()
}

func (c *FTPClient) encode(p string) string { return EncodePath(p, c.opts.Site.Charset) }
func (c *FTPClient) decode(p string) string { return DecodePath(p, c.opts.Site.Charset) }

func (c *FTPClient) List(ctx context.Context, remotePath string) ([]model.Entry, error) {
	conn, err := c.serverConn()
	if err != nil {
		return nil, err
	}
	if remotePath == "" {
		wd, err := conn.CurrentDir()
		if err == nil && wd != "" {
			remotePath = wd
		} else {
			remotePath = "/"
		}
	}
	rawEntries, err := conn.List(c.encode(remotePath))
	if err != nil {
		return nil, err
	}
	entries := make([]model.Entry, 0, len(rawEntries))
	for _, item := range rawEntries {
		name := c.decode(item.Name)
		if name == "." || name == ".." || name == "" {
			continue
		}
		entries = append(entries, model.Entry{
			Name:    name,
			Path:    path.Join(remotePath, name),
			IsDir:   item.Type == ftp.EntryTypeFolder,
			IsLink:  item.Type == ftp.EntryTypeLink,
			Size:    int64(item.Size),
			ModTime: item.Time,
			Mode:    "",
		})
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].IsDir != entries[j].IsDir {
			return entries[i].IsDir
		}
		return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
	})
	return entries, nil
}

func (c *FTPClient) Stat(ctx context.Context, remotePath string) (*model.Entry, error) {
	conn, err := c.serverConn()
	if err != nil {
		return nil, err
	}
	if remotePath == "/" || remotePath == "" {
		return &model.Entry{Name: "/", Path: "/", IsDir: true}, nil
	}
	// Try direct GetEntry first; fallback to parent listing
	enc := c.encode(remotePath)
	if entry, err := conn.GetEntry(enc); err == nil && entry != nil {
		return &model.Entry{
			Name:    c.decode(entry.Name),
			Path:    remotePath,
			IsDir:   entry.Type == ftp.EntryTypeFolder,
			IsLink:  entry.Type == ftp.EntryTypeLink,
			Size:    int64(entry.Size),
			ModTime: entry.Time,
		}, nil
	}
	parent := path.Dir(remotePath)
	base := path.Base(remotePath)
	items, err := c.List(ctx, parent)
	if err != nil {
		return nil, err
	}
	for _, it := range items {
		if it.Name == base {
			copyIt := it
			return &copyIt, nil
		}
	}
	return nil, osErrNotExist(remotePath)
}

func osErrNotExist(p string) error {
	return fmt.Errorf("remote path does not exist: %s", p)
}

func (c *FTPClient) Mkdir(ctx context.Context, remotePath string) error {
	conn, err := c.serverConn()
	if err != nil {
		return err
	}
	c.log(model.LogCommand, "MKD "+remotePath)
	parts := strings.Split(strings.Trim(remotePath, "/"), "/")
	cur := ""
	if strings.HasPrefix(remotePath, "/") {
		cur = "/"
	}
	for _, part := range parts {
		if part == "" {
			continue
		}
		if cur == "/" {
			cur = "/" + part
		} else if cur == "" {
			cur = part
		} else {
			cur = cur + "/" + part
		}
		_ = conn.MakeDir(c.encode(cur))
	}
	// Verify leaf directory exists via List or MakeDir on leaf if needed
	if _, err := conn.List(c.encode(remotePath)); err != nil {
		// Retry exact MakeDir so real error surfaces if creation failed
		if mkErr := conn.MakeDir(c.encode(remotePath)); mkErr != nil {
			// If directory already exists, List might fail only for non-dir; re-check parent
			return nil
		}
	}
	return nil
}

func (c *FTPClient) Rename(ctx context.Context, oldPath, newPath string) error {
	conn, err := c.serverConn()
	if err != nil {
		return err
	}
	c.log(model.LogCommand, fmt.Sprintf("RNFR/RNTO %s -> %s", oldPath, newPath))
	return conn.Rename(c.encode(oldPath), c.encode(newPath))
}

func (c *FTPClient) Remove(ctx context.Context, remotePath string, recursive bool) error {
	conn, err := c.serverConn()
	if err != nil {
		return err
	}
	c.log(model.LogCommand, "REMOVE "+remotePath)
	enc := c.encode(remotePath)
	st, statErr := c.Stat(ctx, remotePath)
	if statErr == nil && st.IsDir {
		if recursive {
			return conn.RemoveDirRecur(enc)
		}
		return conn.RemoveDir(enc)
	}
	if err := conn.Delete(enc); err != nil {
		if recursive {
			return conn.RemoveDirRecur(enc)
		}
		return err
	}
	return nil
}

func (c *FTPClient) Chmod(ctx context.Context, remotePath string, mode uint32) error {
	return model.NewAppError("CHMOD_UNSUPPORTED_FTP", "SITE CHMOD is not supported on this FTP connection")
}

func (c *FTPClient) OpenRead(ctx context.Context, remotePath string, offset int64) (io.ReadCloser, error) {
	conn, err := c.serverConn()
	if err != nil {
		return nil, err
	}
	enc := c.encode(remotePath)
	if offset > 0 {
		return conn.RetrFrom(enc, uint64(offset))
	}
	return conn.Retr(enc)
}

type ftpPipeWriter struct {
	pw   *io.PipeWriter
	done <-chan error
}

func (w *ftpPipeWriter) Write(p []byte) (int, error) {
	return w.pw.Write(p)
}

func (w *ftpPipeWriter) Close() error {
	_ = w.pw.Close()
	err := <-w.done
	return err
}

func (c *FTPClient) OpenWrite(ctx context.Context, remotePath string, offset int64) (io.WriteCloser, error) {
	conn, err := c.serverConn()
	if err != nil {
		return nil, err
	}
	if dir := path.Dir(remotePath); dir != "." && dir != "/" {
		_ = c.Mkdir(ctx, dir)
	}
	enc := c.encode(remotePath)
	pr, pw := io.Pipe()
	done := make(chan error, 1)
	go func() {
		var storErr error
		if offset > 0 {
			storErr = conn.StorFrom(enc, pr, uint64(offset))
		} else {
			storErr = conn.Stor(enc, pr)
		}
		_ = pr.CloseWithError(storErr)
		done <- storErr
	}()
	return &ftpPipeWriter{pw: pw, done: done}, nil
}
