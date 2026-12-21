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
	"sync/atomic"
	"time"

	"ftpgo/internal/model"

	"github.com/google/uuid"
	"github.com/jlaffaye/ftp"
)

const ftpIdleIOTimeout = 30 * time.Second

type ftpLogWriter struct {
	mu         sync.Mutex
	buf        bytes.Buffer
	session    string
	proto      string
	sink       LogSink
	inList     atomic.Bool
	listLines  atomic.Int64
	lastEmitMs atomic.Int64
	onProgress func(int)
}

func (w *ftpLogWriter) beginList(onProgress func(int)) {
	w.mu.Lock()
	w.buf.Reset()
	w.onProgress = onProgress
	w.mu.Unlock()
	w.listLines.Store(0)
	w.lastEmitMs.Store(time.Now().UnixMilli())
	w.inList.Store(true)
}

func (w *ftpLogWriter) endList() {
	w.inList.Store(false)
	w.mu.Lock()
	w.buf.Reset()
	w.onProgress = nil
	w.mu.Unlock()
}

func (w *ftpLogWriter) Write(p []byte) (int, error) {
	if w.inList.Load() {
		if nl := bytes.Count(p, []byte{'\n'}); nl > 0 {
			total := w.listLines.Add(int64(nl))
			nowMs := time.Now().UnixMilli()
			last := w.lastEmitMs.Load()
			if nowMs-last >= 150 && w.lastEmitMs.CompareAndSwap(last, nowMs) {
				w.mu.Lock()
				cb := w.onProgress
				w.mu.Unlock()
				if cb != nil {
					cb(int(total))
				}
			}
		}
		return len(p), nil
	}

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

type idleTrackedConn struct {
	net.Conn
	idleTimeout time.Duration
	onClose     func()
	closeOnce   sync.Once
}

func (c *idleTrackedConn) Read(b []byte) (int, error) {
	if c.idleTimeout > 0 {
		_ = c.Conn.SetReadDeadline(time.Now().Add(c.idleTimeout))
	}
	return c.Conn.Read(b)
}

func (c *idleTrackedConn) Write(b []byte) (int, error) {
	if c.idleTimeout > 0 {
		_ = c.Conn.SetWriteDeadline(time.Now().Add(c.idleTimeout))
	}
	return c.Conn.Write(b)
}

func (c *idleTrackedConn) Close() error {
	var err error
	c.closeOnce.Do(func() {
		if c.onClose != nil {
			c.onClose()
		}
		err = c.Conn.Close()
	})
	return err
}

type FTPClient struct {
	opts DialOptions

	mu          sync.Mutex
	conn        *ftp.ServerConn
	logWriter   *ftpLogWriter
	activeConns map[net.Conn]struct{}
	knownDirs   map[string]struct{}
}

func NewFTPClient(opts DialOptions) *FTPClient {
	return &FTPClient{
		opts:        opts,
		activeConns: make(map[net.Conn]struct{}),
		knownDirs:   make(map[string]struct{}),
	}
}

func (c *FTPClient) trackConn(conn net.Conn) {
	c.mu.Lock()
	if c.activeConns == nil {
		c.activeConns = make(map[net.Conn]struct{})
	}
	c.activeConns[conn] = struct{}{}
	c.mu.Unlock()
}

func (c *FTPClient) untrackConn(conn net.Conn) {
	c.mu.Lock()
	delete(c.activeConns, conn)
	c.mu.Unlock()
}

func (c *FTPClient) abortActiveConnection() {
	c.mu.Lock()
	c.conn = nil
	c.knownDirs = make(map[string]struct{})
	conns := make([]net.Conn, 0, len(c.activeConns))
	for conn := range c.activeConns {
		conns = append(conns, conn)
	}
	c.activeConns = make(map[net.Conn]struct{})
	c.mu.Unlock()

	for _, conn := range conns {
		_ = conn.Close()
	}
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

	lw := &ftpLogWriter{
		session: c.opts.SessionID,
		proto:   string(c.opts.Site.Protocol),
		sink:    c.opts.LogHook,
	}

	var tlsCfg *tls.Config
	isFTPS := c.opts.Site.Protocol == model.ProtocolFTPS ||
		c.opts.Site.FTPSMode == model.FTPSModeExplicit ||
		c.opts.Site.FTPSMode == model.FTPSModeImplicit
	if isFTPS {
		tlsCfg = &tls.Config{
			ServerName:         c.opts.Site.Host,
			InsecureSkipVerify: c.opts.Site.AllowInsecureTLS, //nolint:gosec // controlled by explicit user site toggle
		}
	}

	var dialSeq atomic.Int64
	dialer := net.Dialer{Timeout: 15 * time.Second}
	dialFn := func(network, targetAddr string) (net.Conn, error) {
		seq := dialSeq.Add(1)
		dialCtx := context.Background()
		if seq == 1 && ctx != nil {
			dialCtx = ctx
		}
		rawConn, err := dialer.DialContext(dialCtx, network, targetAddr)
		if err != nil {
			return nil, err
		}
		var tracked *idleTrackedConn
		tracked = &idleTrackedConn{
			Conn:        rawConn,
			idleTimeout: ftpIdleIOTimeout,
			onClose: func() {
				c.untrackConn(rawConn)
			},
		}
		c.trackConn(rawConn)

		if tlsCfg != nil {
			if seq == 1 {
				if c.opts.Site.FTPSMode == model.FTPSModeImplicit {
					return tls.Client(tracked, tlsCfg), nil
				}
				return tracked, nil
			}
			// Data connections in FTPS (explicit or implicit) use TLS after PROT P.
			return tls.Client(tracked, tlsCfg), nil
		}
		return tracked, nil
	}

	dialOpts := []ftp.DialOption{
		ftp.DialWithContext(ctx),
		ftp.DialWithTimeout(15 * time.Second),
		ftp.DialWithTrustPasvIP(true),
		ftp.DialWithDebugOutput(lw),
		ftp.DialWithDialFunc(dialFn),
	}

	if c.opts.Site.ForceListHidden {
		dialOpts = append(dialOpts, ftp.DialWithForceListHidden(true))
	}
	if !c.opts.Site.PassiveMode {
		// Disable EPSV fallback when strict active/legacy PASV preference is toggled off
		dialOpts = append(dialOpts, ftp.DialWithDisabledEPSV(true))
	}
	if c.opts.Site.Charset == model.CharsetGBK {
		dialOpts = append(dialOpts, ftp.DialWithDisabledUTF8(true))
	}
	if tlsCfg != nil {
		if c.opts.Site.FTPSMode == model.FTPSModeImplicit {
			dialOpts = append(dialOpts, ftp.DialWithTLS(tlsCfg))
		} else {
			dialOpts = append(dialOpts, ftp.DialWithExplicitTLS(tlsCfg))
		}
	}

	c.log(model.LogInfo, fmt.Sprintf("Connecting %s %s@%s", strings.ToUpper(string(c.opts.Site.Protocol)), c.opts.Site.Username, addr))
	conn, err := ftp.Dial(addr, dialOpts...)
	if err != nil {
		c.abortActiveConnection()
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
		c.abortActiveConnection()
		c.log(model.LogError, "Login failed: "+err.Error())
		return model.NewClassifiedError("AUTH_FAILED", err.Error(), model.ErrAuthentication)
	}

	c.mu.Lock()
	c.conn = conn
	c.logWriter = lw
	c.knownDirs = make(map[string]struct{})
	c.mu.Unlock()
	c.log(model.LogInfo, "FTP connected")
	return nil
}

func (c *FTPClient) serverConn() (*ftp.ServerConn, *ftpLogWriter, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn == nil {
		return nil, nil, model.NewAppError("NOT_CONNECTED", "ftp client not connected")
	}
	return c.conn, c.logWriter, nil
}

func (c *FTPClient) Close() error {
	c.mu.Lock()
	conn := c.conn
	c.conn = nil
	c.logWriter = nil
	c.knownDirs = make(map[string]struct{})
	c.mu.Unlock()

	var err error
	if conn != nil {
		err = conn.Quit()
	}
	c.abortActiveConnection()
	return err
}

func (c *FTPClient) Ping(ctx context.Context) error {
	conn, _, err := c.serverConn()
	if err != nil {
		return err
	}
	return conn.NoOp()
}

func (c *FTPClient) encode(p string) string { return EncodePath(p, c.opts.Site.Charset) }
func (c *FTPClient) decode(p string) string { return DecodePath(p, c.opts.Site.Charset) }

func (c *FTPClient) List(ctx context.Context, remotePath string) ([]model.Entry, error) {
	return c.ListWithProgress(ctx, remotePath, nil)
}

func (c *FTPClient) ListWithProgress(ctx context.Context, remotePath string, onProgress func(loaded int)) ([]model.Entry, error) {
	conn, lw, err := c.serverConn()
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

	start := time.Now()
	c.log(model.LogCommand, "LIST "+remotePath)

	doneCh := make(chan struct{})
	var canceled atomic.Bool
	if ctx != nil {
		go func() {
			select {
			case <-ctx.Done():
				canceled.Store(true)
				c.abortActiveConnection()
			case <-doneCh:
			}
		}()
	}

	if lw != nil {
		lw.beginList(onProgress)
	}
	rawEntries, err := conn.List(c.encode(remotePath))
	if lw != nil {
		lw.endList()
	}
	close(doneCh)

	if canceled.Load() {
		if ctx != nil && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, context.Canceled
	}
	if err != nil {
		c.log(model.LogError, fmt.Sprintf("LIST %s failed: %v", remotePath, err))
		return nil, classifyError(err)
	}

	type sortItem struct {
		entry model.Entry
		lower string
	}
	items := make([]sortItem, 0, len(rawEntries))
	for _, item := range rawEntries {
		name := c.decode(item.Name)
		if name == "." || name == ".." || name == "" {
			continue
		}
		items = append(items, sortItem{
			entry: model.Entry{
				Name:    name,
				Path:    path.Join(remotePath, name),
				IsDir:   item.Type == ftp.EntryTypeFolder,
				IsLink:  item.Type == ftp.EntryTypeLink,
				Size:    int64(item.Size),
				ModTime: item.Time,
				Mode:    "",
			},
			lower: strings.ToLower(name),
		})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].entry.IsDir != items[j].entry.IsDir {
			return items[i].entry.IsDir
		}
		return items[i].lower < items[j].lower
	})
	entries := make([]model.Entry, len(items))
	for i := range items {
		entries[i] = items[i].entry
	}

	c.markKnownDir(remotePath)
	c.log(model.LogResponse, fmt.Sprintf("226 Listed %d entries in %dms", len(entries), time.Since(start).Milliseconds()))
	return entries, nil
}

func (c *FTPClient) Stat(ctx context.Context, remotePath string) (*model.Entry, error) {
	conn, _, err := c.serverConn()
	if err != nil {
		return nil, err
	}
	if remotePath == "/" || remotePath == "" {
		return &model.Entry{Name: "/", Path: "/", IsDir: true}, nil
	}
	enc := c.encode(remotePath)
	if entry, err := conn.GetEntry(enc); err == nil && entry != nil {
		return &model.Entry{
			Name:    path.Base(remotePath),
			Path:    remotePath,
			IsDir:   entry.Type == ftp.EntryTypeFolder,
			IsLink:  entry.Type == ftp.EntryTypeLink,
			Size:    int64(entry.Size),
			ModTime: entry.Time,
		}, nil
	}

	// Lightweight directory/file probe without falling back to full directory LIST.
	// Check ChangeDir BEFORE FileSize because some servers respond 213 to SIZE on directories.
	if cwd, cwdErr := conn.CurrentDir(); cwdErr == nil {
		if cdErr := conn.ChangeDir(enc); cdErr == nil {
			if cwd != "" {
				_ = conn.ChangeDir(cwd)
			}
			c.markKnownDir(remotePath)
			return &model.Entry{
				Name:  path.Base(remotePath),
				Path:  remotePath,
				IsDir: true,
			}, nil
		}
		if size, sizeErr := conn.FileSize(enc); sizeErr == nil {
			var modTime time.Time
			if conn.IsGetTimeSupported() {
				if mt, mtErr := conn.GetTime(enc); mtErr == nil {
					modTime = mt
				}
			}
			return &model.Entry{
				Name:    path.Base(remotePath),
				Path:    remotePath,
				IsDir:   false,
				Size:    size,
				ModTime: modTime,
			}, nil
		}
		return nil, notFoundError(remotePath)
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
	return nil, notFoundError(remotePath)
}

func notFoundError(p string) error {
	return model.NewClassifiedError("REMOTE_NOT_FOUND", fmt.Sprintf("remote path does not exist: %s", p), model.ErrNotFound)
}

func (c *FTPClient) isKnownDir(p string) bool {
	clean := path.Clean(p)
	c.mu.Lock()
	_, ok := c.knownDirs[clean]
	c.mu.Unlock()
	return ok
}

func (c *FTPClient) markKnownDir(p string) {
	clean := path.Clean(p)
	if clean == "." || clean == "" {
		return
	}
	c.mu.Lock()
	if c.knownDirs == nil {
		c.knownDirs = make(map[string]struct{})
	}
	if len(c.knownDirs) > 4096 {
		c.knownDirs = make(map[string]struct{})
	}
	c.knownDirs[clean] = struct{}{}
	c.mu.Unlock()
}

func (c *FTPClient) forgetKnownPrefix(p string) {
	clean := path.Clean(p)
	prefix := clean + "/"
	c.mu.Lock()
	for k := range c.knownDirs {
		if k == clean || strings.HasPrefix(k, prefix) {
			delete(c.knownDirs, k)
		}
	}
	c.mu.Unlock()
}

func (c *FTPClient) Mkdir(ctx context.Context, remotePath string) error {
	clean := path.Clean(remotePath)
	if c.isKnownDir(clean) {
		return nil
	}
	conn, _, err := c.serverConn()
	if err != nil {
		return err
	}
	c.log(model.LogCommand, "MKD "+remotePath)
	parts := strings.Split(strings.Trim(clean, "/"), "/")
	cur := ""
	if strings.HasPrefix(clean, "/") {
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
		if c.isKnownDir(cur) {
			continue
		}
		if mkErr := conn.MakeDir(c.encode(cur)); mkErr == nil {
			c.markKnownDir(cur)
		}
	}
	if c.isKnownDir(clean) {
		return nil
	}
	if st, err := c.Stat(ctx, clean); err == nil && st.IsDir {
		c.markKnownDir(clean)
		return nil
	}
	if err := conn.MakeDir(c.encode(clean)); err != nil {
		return classifyError(err)
	}
	c.markKnownDir(clean)
	return nil
}

func (c *FTPClient) Rename(ctx context.Context, oldPath, newPath string) error {
	conn, _, err := c.serverConn()
	if err != nil {
		return err
	}
	c.log(model.LogCommand, fmt.Sprintf("RNFR/RNTO %s -> %s", oldPath, newPath))
	if err := conn.Rename(c.encode(oldPath), c.encode(newPath)); err != nil {
		return classifyError(err)
	}
	c.forgetKnownPrefix(oldPath)
	return nil
}

func (c *FTPClient) Remove(ctx context.Context, remotePath string, recursive bool) error {
	conn, _, err := c.serverConn()
	if err != nil {
		return err
	}
	c.log(model.LogCommand, "REMOVE "+remotePath)
	enc := c.encode(remotePath)
	st, statErr := c.Stat(ctx, remotePath)
	if statErr == nil && st.IsDir {
		var rmErr error
		if recursive {
			rmErr = conn.RemoveDirRecur(enc)
		} else {
			rmErr = conn.RemoveDir(enc)
		}
		if rmErr == nil {
			c.forgetKnownPrefix(remotePath)
		}
		return classifyError(rmErr)
	}
	if err := conn.Delete(enc); err != nil {
		if recursive {
			if rmErr := conn.RemoveDirRecur(enc); rmErr != nil {
				return classifyError(rmErr)
			}
			c.forgetKnownPrefix(remotePath)
			return nil
		}
		return classifyError(err)
	}
	c.forgetKnownPrefix(remotePath)
	return nil
}

func (c *FTPClient) Chmod(ctx context.Context, remotePath string, mode uint32) error {
	return model.UnsupportedError("CHMOD_UNSUPPORTED", "SITE CHMOD is not supported on this FTP connection").WithParam("protocol", string(c.opts.Site.Protocol))
}

// Capabilities describes FTP/FTPS guarantees: REST based resume in both
// directions, RNFR/RNTO rename, and no permission-bit support.
func (c *FTPClient) Capabilities() model.Capabilities {
	return model.Capabilities{
		Chmod:          false,
		DownloadResume: true,
		UploadResume:   true,
		AtomicRename:   true,
	}
}

func (c *FTPClient) OpenRead(ctx context.Context, remotePath string, offset int64) (io.ReadCloser, error) {
	conn, _, err := c.serverConn()
	if err != nil {
		return nil, err
	}
	enc := c.encode(remotePath)
	var reader io.ReadCloser
	var openErr error
	if offset > 0 {
		reader, openErr = conn.RetrFrom(enc, uint64(offset))
	} else {
		reader, openErr = conn.Retr(enc)
	}
	return reader, classifyError(openErr)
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
	conn, _, err := c.serverConn()
	if err != nil {
		return nil, err
	}
	if dir := path.Dir(remotePath); dir != "." && dir != "/" && !c.isKnownDir(dir) {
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
