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
	OnHostKey         func(context.Context, model.HostKeyPrompt) (bool, error)
}

type SessionInfo struct {
	SessionID  string           `json:"sessionId"`
	Site       model.SiteConfig `json:"site"`
	RemotePath string           `json:"remotePath"`
}

type managedSession struct {
	id         string
	site       model.SiteConfig
	secrets    model.SiteSecrets
	remotePath string
	status     model.SessionStatus
	client     protocol.Client
	opMu       sync.Mutex // serializes operations on a single control connection
	stopCh     chan struct{}
	closed     bool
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
		RemotePath: s.remotePath,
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
	go m.keepAliveLoop(ms)

	return &SessionInfo{
		SessionID:  sessionID,
		Site:       site,
		RemotePath: initialPath,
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
			if ms.remotePath != "" {
				_, _ = newClient.List(recCtx, ms.remotePath)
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
	ms.opMu.Lock()
	defer ms.opMu.Unlock()
	if ms.closed {
		return model.NewAppError("SESSION_CLOSED", sessionID)
	}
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

	ms.opMu.Lock()
	if !ms.closed {
		ms.closed = true
		close(ms.stopCh)
	}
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
		strings.Contains(msg, "eof")
}

func (m *Manager) withClient(ctx context.Context, sessionID string, fn func(ms *managedSession, c protocol.Client) error) error {
	ms, err := m.getSession(sessionID)
	if err != nil {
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

func (m *Manager) List(ctx context.Context, sessionID, remotePath string) ([]model.Entry, error) {
	var out []model.Entry
	err := m.withClient(ctx, sessionID, func(ms *managedSession, c protocol.Client) error {
		if remotePath == "" {
			remotePath = ms.remotePath
		}
		entries, err := c.List(ctx, remotePath)
		if err != nil {
			return err
		}
		ms.remotePath = path.Clean(remotePath)
		out = entries
		return nil
	})
	return out, err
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
	return m.withClient(ctx, sessionID, func(_ *managedSession, c protocol.Client) error {
		return c.Mkdir(ctx, remotePath)
	})
}

func (m *Manager) Rename(ctx context.Context, sessionID, oldPath, newPath string) error {
	return m.withClient(ctx, sessionID, func(_ *managedSession, c protocol.Client) error {
		return c.Rename(ctx, oldPath, newPath)
	})
}

func (m *Manager) Remove(ctx context.Context, sessionID, remotePath string, recursive bool) error {
	return m.withClient(ctx, sessionID, func(_ *managedSession, c protocol.Client) error {
		return c.Remove(ctx, remotePath, recursive)
	})
}

func (m *Manager) Chmod(ctx context.Context, sessionID, remotePath string, mode uint32) error {
	return m.withClient(ctx, sessionID, func(_ *managedSession, c protocol.Client) error {
		return c.Chmod(ctx, remotePath, mode)
	})
}

func (m *Manager) CreateEmptyFile(ctx context.Context, sessionID, remotePath string) error {
	return m.withClient(ctx, sessionID, func(_ *managedSession, c protocol.Client) error {
		w, err := c.OpenWrite(ctx, remotePath, 0)
		if err != nil {
			return err
		}
		return w.Close()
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
	return m.withClient(ctx, sessionID, func(_ *managedSession, c protocol.Client) error {
		w, err := c.OpenWrite(ctx, remotePath, 0)
		if err != nil {
			return err
		}
		if _, err := w.Write(content); err != nil {
			_ = w.Close()
			return err
		}
		return w.Close()
	})
}

func (m *Manager) ActiveCount() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.sessions)
}

func (m *Manager) ListSessions() []SessionInfo {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]SessionInfo, 0, len(m.sessions))
	for _, s := range m.sessions {
		out = append(out, SessionInfo{
			SessionID:  s.id,
			Site:       s.site,
			RemotePath: s.remotePath,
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
