package session

import (
	"context"
	"errors"
	"io"
	"path"
	"strings"
	"sync"
	"time"

	"ftpgo/internal/model"
	"ftpgo/internal/protocol"
	"ftpgo/internal/store"

	"github.com/google/uuid"
)

type Options struct {
	Factory           protocol.Factory
	KnownHosts        *store.KnownHostsStore
	KeepAliveInterval time.Duration
	OnState           func(model.SessionStateEvent)
	OnLog             func(model.LogEntry)
	OnDirProgress     func(model.DirLoadProgressEvent)
	OnHostKey         func(context.Context, model.HostKeyPrompt) (bool, error)
}

type SessionInfo struct {
	SessionID    string             `json:"sessionId"`
	Site         model.SiteConfig   `json:"site"`
	RemotePath   string             `json:"remotePath"`
	Capabilities model.Capabilities `json:"capabilities"`
}

type managedSession struct {
	id         string
	site       model.SiteConfig
	secrets    model.SiteSecrets
	pathMu     sync.RWMutex
	remotePath string
	status     model.SessionStatus
	client     protocol.Client
	opMu       sync.Mutex // serializes operations on a single control connection
	dirCache   *dirCache
	listMu     sync.Mutex
	listCancel context.CancelFunc
	listGen    uint64
	stopCh     chan struct{}
	closed     bool
}

func (s *managedSession) getRemotePath() string {
	s.pathMu.RLock()
	p := s.remotePath
	s.pathMu.RUnlock()
	return p
}

func (s *managedSession) setRemotePath(p string) {
	s.pathMu.Lock()
	s.remotePath = p
	s.pathMu.Unlock()
}

func (s *managedSession) isCurrentListGen(gen uint64) bool {
	s.listMu.Lock()
	ok := s.listGen == gen
	s.listMu.Unlock()
	return ok
}

func (s *managedSession) beginList(parent context.Context) (context.Context, uint64, func()) {
	s.listMu.Lock()
	if s.listCancel != nil {
		s.listCancel()
	}
	s.listGen++
	gen := s.listGen
	ctx, cancel := context.WithCancel(parent)
	s.listCancel = cancel
	s.listMu.Unlock()

	cleanup := func() {
		s.listMu.Lock()
		if s.listGen == gen {
			s.listCancel = nil
		}
		s.listMu.Unlock()
		cancel()
	}
	return ctx, gen, cleanup
}

func (s *managedSession) cancelActiveList() {
	s.listMu.Lock()
	cancel := s.listCancel
	s.listCancel = nil
	s.listMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// Manager owns per-tab browsing sessions, heartbeat keepalive, and reconnect recovery.
type Manager struct {
	opts Options

	mu       sync.RWMutex
	sessions map[string]*managedSession

	pendingMu      sync.Mutex
	pendingHostKey map[string]chan bool
}

func NewManager(opts Options) *Manager {
	if opts.Factory == nil {
		opts.Factory = protocol.DefaultFactory{}
	}
	if opts.KeepAliveInterval <= 0 {
		opts.KeepAliveInterval = 30 * time.Second
	}
	return &Manager{
		opts:           opts,
		sessions:       make(map[string]*managedSession),
		pendingHostKey: make(map[string]chan bool),
	}
}

func (m *Manager) VerifyHostKey(ctx context.Context, prompt model.HostKeyPrompt) (bool, error) {
	if m.opts.OnHostKey == nil {
		return false, model.NewAppError("HOST_KEY_HOOK_MISSING", "no host key prompt handler")
	}
	return m.opts.OnHostKey(ctx, prompt)
}

// PromptHostKeyViaChannel coordinates interactive UI approval for TOFU prompts.
func (m *Manager) PromptHostKeyViaChannel(ctx context.Context, emit func(model.HostKeyPrompt), prompt model.HostKeyPrompt) (bool, error) {
	ch := make(chan bool, 1)
	m.pendingMu.Lock()
	m.pendingHostKey[prompt.PromptID] = ch
	m.pendingMu.Unlock()

	defer func() {
		m.pendingMu.Lock()
		delete(m.pendingHostKey, prompt.PromptID)
		m.pendingMu.Unlock()
	}()

	emit(prompt)
	if prompt.IsChanged {
		return false, nil
	}

	select {
	case trust := <-ch:
		return trust, nil
	case <-ctx.Done():
		return false, ctx.Err()
	}
}

func (m *Manager) RespondHostKey(promptID string, trust bool) error {
	m.pendingMu.Lock()
	ch, ok := m.pendingHostKey[promptID]
	m.pendingMu.Unlock()
	if !ok {
		return model.NewAppError("PROMPT_NOT_FOUND", promptID)
	}
	select {
	case ch <- trust:
	default:
	}
	return nil
}

func (m *Manager) emitState(s *managedSession, status model.SessionStatus, msg string) {
	if m.opts.OnState == nil {
		return
	}
	m.opts.OnState(model.SessionStateEvent{
		SessionID:  s.id,
		SiteID:     s.site.ID,
		SiteName:   s.site.Name,
		Status:     status,
		RemotePath: s.getRemotePath(),
		Message:    msg,
	})
}

func (m *Manager) dialClient(ctx context.Context, sessionID string, site model.SiteConfig, secrets model.SiteSecrets) (protocol.Client, error) {
	client, err := m.opts.Factory.NewClient(protocol.DialOptions{
		SessionID:   sessionID,
		Site:        site,
		Secrets:     secrets,
		KnownHosts:  m.opts.KnownHosts,
		HostKeyHook: m,
		LogHook:     m.opts.OnLog,
	})
	if err != nil {
		return nil, err
	}
	if err := client.Connect(ctx); err != nil {
		_ = client.Close()
		return nil, err
	}
	return client, nil
}

func (m *Manager) Connect(ctx context.Context, site model.SiteConfig, secrets model.SiteSecrets) (*SessionInfo, error) {
	sessionID := uuid.NewString()
	initialPath := site.DefaultRemoteDir
	if initialPath == "" {
		initialPath = "/"
	}

	ms := &managedSession{
		id:         sessionID,
		site:       site,
		secrets:    secrets,
		remotePath: initialPath,
		status:     model.SessionConnecting,
		dirCache:   newDirCache(),
		stopCh:     make(chan struct{}),
	}
	m.emitState(ms, model.SessionConnecting, "")

	client, err := m.dialClient(ctx, sessionID, site, secrets)
	if err != nil {
		m.emitState(ms, model.SessionError, err.Error())
		return nil, err
	}
	ms.client = client
	ms.status = model.SessionConnected

	m.mu.Lock()
	m.sessions[sessionID] = ms
	m.mu.Unlock()

	m.emitState(ms, model.SessionConnected, "")
	if site.Protocol != model.ProtocolWebDAV {
		go m.keepAliveLoop(ms)
	}

	return &SessionInfo{
		SessionID:    sessionID,
		Site:         site,
		RemotePath:   initialPath,
		Capabilities: client.Capabilities(),
	}, nil
}

func (m *Manager) keepAliveLoop(ms *managedSession) {
	ticker := time.NewTicker(m.opts.KeepAliveInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ms.stopCh:
			return
		case <-ticker.C:
			ms.opMu.Lock()
			if ms.closed || ms.client == nil {
				ms.opMu.Unlock()
				return
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			err := ms.client.Ping(ctx)
			cancel()
			if err == nil {
				ms.opMu.Unlock()
				continue
			}

			// Attempt automatic reconnect and restore working directory
			ms.status = model.SessionReconnecting
			m.emitState(ms, model.SessionReconnecting, err.Error())
			_ = ms.client.Close()
			ms.client = nil

			recCtx, recCancel := context.WithTimeout(context.Background(), 15*time.Second)
			newClient, recErr := m.dialClient(recCtx, ms.id, ms.site, ms.secrets)
			if recErr != nil {
				recCancel()
				ms.status = model.SessionError
				m.emitState(ms, model.SessionError, recErr.Error())
				ms.opMu.Unlock()
				continue
			}
			recCancel()
			ms.client = newClient
			ms.status = model.SessionConnected
			m.emitState(ms, model.SessionConnected, "reconnected")
			ms.opMu.Unlock()
		}
	}
}

func (m *Manager) getSession(sessionID string) (*managedSession, error) {
	m.mu.RLock()
	ms, ok := m.sessions[sessionID]
	m.mu.RUnlock()
	if !ok || ms.closed {
		return nil, model.NewAppError("SESSION_NOT_FOUND", sessionID)
	}
	return ms, nil
}

func (m *Manager) GetDialOptions(sessionID string) (protocol.DialOptions, error) {
	ms, err := m.getSession(sessionID)
	if err != nil {
		return protocol.DialOptions{}, err
	}
	return protocol.DialOptions{
		SessionID:   ms.id,
		Site:        ms.site,
		Secrets:     ms.secrets,
		KnownHosts:  m.opts.KnownHosts,
		HostKeyHook: m,
		LogHook:     m.opts.OnLog,
	}, nil
}

func (m *Manager) Reconnect(ctx context.Context, sessionID string) error {
	ms, err := m.getSession(sessionID)
	if err != nil {
		return err
	}
	ms.cancelActiveList()
	ms.opMu.Lock()
	defer ms.opMu.Unlock()
	if ms.closed {
		return model.NewAppError("SESSION_CLOSED", sessionID)
	}
	ms.dirCache.Clear()
	m.emitState(ms, model.SessionReconnecting, "")
	if ms.client != nil {
		_ = ms.client.Close()
		ms.client = nil
	}
	nc, err := m.dialClient(ctx, ms.id, ms.site, ms.secrets)
	if err != nil {
		ms.status = model.SessionError
		m.emitState(ms, model.SessionError, err.Error())
		return err
	}
	ms.client = nc
	ms.status = model.SessionConnected
	m.emitState(ms, model.SessionConnected, "")
	return nil
}

func (m *Manager) Disconnect(sessionID string) error {
	m.mu.Lock()
	ms, ok := m.sessions[sessionID]
	if ok {
		delete(m.sessions, sessionID)
	}
	m.mu.Unlock()
	if !ok {
		return nil
	}

	ms.cancelActiveList()
	ms.opMu.Lock()
	if !ms.closed {
		ms.closed = true
		close(ms.stopCh)
	}
	ms.dirCache.Clear()
	c := ms.client
	ms.client = nil
	ms.status = model.SessionDisconnected
	ms.opMu.Unlock()

	if c != nil {
		_ = c.Close()
	}
	m.emitState(ms, model.SessionDisconnected, "")
	return nil
}

func (m *Manager) CloseAll() {
	m.mu.RLock()
	ids := make([]string, 0, len(m.sessions))
	for id := range m.sessions {
		ids = append(ids, id)
	}
	m.mu.RUnlock()
	for _, id := range ids {
		_ = m.Disconnect(id)
	}
}

func isTransientConnErr(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "broken pipe") ||
		strings.Contains(msg, "connection reset") ||
		strings.Contains(msg, "use of closed network connection") ||
		strings.Contains(msg, "not_connected") ||
		strings.Contains(msg, "not connected") ||
		strings.Contains(msg, "eof")
}

func (m *Manager) withClient(ctx context.Context, sessionID string, fn func(ms *managedSession, c protocol.Client) error) error {
	ms, err := m.getSession(sessionID)
	if err != nil {
		return err
	}
	if ms.site.Protocol == model.ProtocolWebDAV {
		ms.opMu.Lock()
		if ms.closed || ms.client == nil {
			ms.opMu.Unlock()
			return model.NewAppError("NOT_CONNECTED", sessionID)
		}
		c := ms.client
		ms.opMu.Unlock()

		err = fn(ms, c)
		if err != nil && ctx.Err() == nil && isTransientConnErr(err) {
			ms.opMu.Lock()
			if ms.closed {
				ms.opMu.Unlock()
				return model.NewAppError("SESSION_CLOSED", sessionID)
			}
			var retryClient protocol.Client
			if ms.client != c && ms.client != nil {
				retryClient = ms.client
				ms.opMu.Unlock()
				return fn(ms, retryClient)
			}
			ms.status = model.SessionReconnecting
			m.emitState(ms, model.SessionReconnecting, err.Error())
			if ms.client != nil {
				_ = ms.client.Close()
				ms.client = nil
			}
			nc, recErr := m.dialClient(ctx, ms.id, ms.site, ms.secrets)
			if recErr != nil {
				ms.status = model.SessionError
				m.emitState(ms, model.SessionError, recErr.Error())
				ms.opMu.Unlock()
				return err
			}
			ms.client = nc
			ms.status = model.SessionConnected
			m.emitState(ms, model.SessionConnected, "reconnected")
			ms.opMu.Unlock()
			return fn(ms, nc)
		}
		return err
	}

	ms.opMu.Lock()
	defer ms.opMu.Unlock()
	if ms.closed || ms.client == nil {
		return model.NewAppError("NOT_CONNECTED", sessionID)
	}
	err = fn(ms, ms.client)
	if err != nil && ctx.Err() == nil && isTransientConnErr(err) {
		ms.status = model.SessionReconnecting
		m.emitState(ms, model.SessionReconnecting, err.Error())
		_ = ms.client.Close()
		ms.client = nil
		nc, recErr := m.dialClient(ctx, ms.id, ms.site, ms.secrets)
		if recErr != nil {
			ms.status = model.SessionError
			m.emitState(ms, model.SessionError, recErr.Error())
			return err
		}
		ms.client = nc
		ms.status = model.SessionConnected
		m.emitState(ms, model.SessionConnected, "reconnected")
		return fn(ms, ms.client)
	}
	return err
}

func (m *Manager) emitDirProgress(sessionID, dirPath string, loaded int, done bool) {
	if m.opts.OnDirProgress == nil {
		return
	}
	m.opts.OnDirProgress(model.DirLoadProgressEvent{
		SessionID: sessionID,
		Path:      dirPath,
		Loaded:    loaded,
		Done:      done,
	})
}

func (m *Manager) CancelList(sessionID string) error {
	ms, err := m.getSession(sessionID)
	if err != nil {
		return err
	}
	ms.cancelActiveList()
	return nil
}

func (m *Manager) InvalidateDir(sessionID, remotePath string) error {
	ms, err := m.getSession(sessionID)
	if err != nil {
		return err
	}
	if remotePath == "" {
		remotePath = ms.getRemotePath()
	}
	ms.dirCache.Invalidate(remotePath)
	return nil
}

func (m *Manager) fetchRemoteDir(ctx context.Context, sessionID, remotePath string) (string, []model.Entry, int64, error) {
	ms, err := m.getSession(sessionID)
	if err != nil {
		return "", nil, 0, err
	}

	listCtx, gen, cleanup := ms.beginList(ctx)
	defer cleanup()

	start := time.Now()
	var resolvedPath string
	var out []model.Entry

	err = m.withClient(listCtx, sessionID, func(ms *managedSession, c protocol.Client) error {
		target := remotePath
		if target == "" {
			target = ms.getRemotePath()
		}
		target = cleanDirPath(target)

		var entries []model.Entry
		var listErr error
		if lpc, ok := c.(protocol.ListProgressClient); ok {
			entries, listErr = lpc.ListWithProgress(listCtx, target, func(loaded int) {
				m.emitDirProgress(sessionID, target, loaded, false)
			})
		} else {
			entries, listErr = c.List(listCtx, target)
		}
		if listErr != nil {
			return listErr
		}
		if ms.isCurrentListGen(gen) {
			ms.setRemotePath(target)
		}
		ms.dirCache.Put(target, entries)
		resolvedPath = target
		out = entries
		return nil
	})
	if err != nil {
		return "", nil, 0, err
	}
	elapsed := time.Since(start).Milliseconds()
	m.emitDirProgress(sessionID, resolvedPath, len(out), true)
	return resolvedPath, out, elapsed, nil
}

func (m *Manager) QueryDir(ctx context.Context, q model.RemoteDirQuery) (model.RemoteDirPage, error) {
	ms, err := m.getSession(q.SessionID)
	if err != nil {
		return model.RemoteDirPage{}, err
	}

	target := q.Path
	if target == "" {
		target = ms.getRemotePath()
	}
	target = cleanDirPath(target)
	q.Path = target

	if !q.ForceRefresh {
		if page, ok := ms.dirCache.Query(q); ok {
			ms.setRemotePath(target)
			return page, nil
		}
	}

	resolvedPath, _, elapsed, err := m.fetchRemoteDir(ctx, q.SessionID, target)
	if err != nil {
		return model.RemoteDirPage{}, err
	}
	q.Path = resolvedPath
	if page, ok := ms.dirCache.Query(q); ok {
		page.FromCache = false
		page.LoadElapsedMs = elapsed
		return page, nil
	}
	return model.RemoteDirPage{
		Path:          resolvedPath,
		Items:         []model.Entry{},
		FromCache:     false,
		LoadElapsedMs: elapsed,
	}, nil
}

func (m *Manager) ResolveSelection(ctx context.Context, sessionID, remotePath, filter string, showHidden bool, excludePaths []string) ([]string, error) {
	ms, err := m.getSession(sessionID)
	if err != nil {
		return nil, err
	}
	target := remotePath
	if target == "" {
		target = ms.getRemotePath()
	}
	target = cleanDirPath(target)

	exclude := make(map[string]struct{}, len(excludePaths))
	for _, p := range excludePaths {
		exclude[cleanDirPath(p)] = struct{}{}
	}

	if paths, ok := ms.dirCache.AllMatchingPaths(target, filter, showHidden, exclude); ok {
		return paths, nil
	}
	if _, _, _, err := m.fetchRemoteDir(ctx, sessionID, target); err != nil {
		return nil, err
	}
	paths, _ := ms.dirCache.AllMatchingPaths(target, filter, showHidden, exclude)
	return paths, nil
}

func (m *Manager) List(ctx context.Context, sessionID, remotePath string) ([]model.Entry, error) {
	_, entries, _, err := m.fetchRemoteDir(ctx, sessionID, remotePath)
	return entries, err
}

func (m *Manager) Stat(ctx context.Context, sessionID, remotePath string) (*model.Entry, error) {
	var out *model.Entry
	err := m.withClient(ctx, sessionID, func(_ *managedSession, c protocol.Client) error {
		st, err := c.Stat(ctx, remotePath)
		out = st
		return err
	})
	return out, err
}

func (m *Manager) Mkdir(ctx context.Context, sessionID, remotePath string) error {
	return m.withClient(ctx, sessionID, func(ms *managedSession, c protocol.Client) error {
		if err := c.Mkdir(ctx, remotePath); err != nil {
			return err
		}
		clean := cleanDirPath(remotePath)
		ms.dirCache.PatchCreate(path.Dir(clean), model.Entry{
			Name:    path.Base(clean),
			Path:    clean,
			IsDir:   true,
			ModTime: time.Now(),
		})
		return nil
	})
}

func (m *Manager) Rename(ctx context.Context, sessionID, oldPath, newPath string) error {
	return m.withClient(ctx, sessionID, func(ms *managedSession, c protocol.Client) error {
		if err := c.Rename(ctx, oldPath, newPath); err != nil {
			return err
		}
		ms.dirCache.PatchRename(oldPath, newPath)
		return nil
	})
}

func (m *Manager) Remove(ctx context.Context, sessionID, remotePath string, recursive bool) error {
	return m.withClient(ctx, sessionID, func(ms *managedSession, c protocol.Client) error {
		if err := c.Remove(ctx, remotePath, recursive); err != nil {
			return err
		}
		ms.dirCache.PatchRemove([]string{remotePath})
		return nil
	})
}

func (m *Manager) Chmod(ctx context.Context, sessionID, remotePath string, mode uint32) error {
	return m.withClient(ctx, sessionID, func(ms *managedSession, c protocol.Client) error {
		if !c.Capabilities().Chmod {
			return model.UnsupportedError("CHMOD_UNSUPPORTED", "the current connection does not support changing permissions").
				WithParam("protocol", string(ms.site.Protocol))
		}
		if err := c.Chmod(ctx, remotePath, mode); err != nil {
			return err
		}
		ms.dirCache.Invalidate(path.Dir(cleanDirPath(remotePath)))
		return nil
	})
}

func (m *Manager) CreateEmptyFile(ctx context.Context, sessionID, remotePath string) error {
	return m.withClient(ctx, sessionID, func(ms *managedSession, c protocol.Client) error {
		w, err := c.OpenWrite(ctx, remotePath, 0)
		if err != nil {
			return err
		}
		if err := w.Close(); err != nil {
			return err
		}
		clean := cleanDirPath(remotePath)
		ms.dirCache.PatchCreate(path.Dir(clean), model.Entry{
			Name:    path.Base(clean),
			Path:    clean,
			IsDir:   false,
			Size:    0,
			ModTime: time.Now(),
		})
		return nil
	})
}

func (m *Manager) ReadBytes(ctx context.Context, sessionID, remotePath string, maxBytes int64) ([]byte, error) {
	var data []byte
	err := m.withClient(ctx, sessionID, func(_ *managedSession, c protocol.Client) error {
		r, err := c.OpenRead(ctx, remotePath, 0)
		if err != nil {
			return err
		}
		defer r.Close()
		var buf []byte
		if maxBytes > 0 {
			buf = make([]byte, maxBytes+1)
			n, readErr := readFullUpTo(r, buf)
			if readErr != nil {
				return readErr
			}
			data = buf[:n]
		} else {
			var readErr error
			data, readErr = readAllBytes(r)
			if readErr != nil {
				return readErr
			}
		}
		return nil
	})
	return data, err
}

func (m *Manager) WriteBytes(ctx context.Context, sessionID, remotePath string, content []byte) error {
	return m.withClient(ctx, sessionID, func(ms *managedSession, c protocol.Client) error {
		w, err := c.OpenWrite(ctx, remotePath, 0)
		if err != nil {
			return err
		}
		if _, err := w.Write(content); err != nil {
			_ = w.Close()
			return err
		}
		if err := w.Close(); err != nil {
			return err
		}
		ms.dirCache.Invalidate(path.Dir(cleanDirPath(remotePath)))
		return nil
	})
}

func (m *Manager) ActiveCount() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.sessions)
}

// Capabilities reports the unified capability declaration of a live session.
func (m *Manager) Capabilities(sessionID string) (model.Capabilities, error) {
	ms, err := m.getSession(sessionID)
	if err != nil {
		return model.Capabilities{}, err
	}
	ms.opMu.Lock()
	defer ms.opMu.Unlock()
	if ms.client == nil {
		return model.Capabilities{}, model.NewAppError("NOT_CONNECTED", sessionID)
	}
	return ms.client.Capabilities(), nil
}

func (m *Manager) ListSessions() []SessionInfo {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]SessionInfo, 0, len(m.sessions))
	for _, s := range m.sessions {
		out = append(out, SessionInfo{
			SessionID:  s.id,
			Site:       s.site,
			RemotePath: s.getRemotePath(),
		})
	}
	return out
}

func readFullUpTo(r io.Reader, buf []byte) (int, error) {
	total := 0
	for total < len(buf) {
		n, err := r.Read(buf[total:])
		total += n
		if err != nil {
			if errors.Is(err, io.EOF) {
				return total, nil
			}
			return total, err
		}
	}
	return total, nil
}

func readAllBytes(r io.Reader) ([]byte, error) {
	return io.ReadAll(r)
}
