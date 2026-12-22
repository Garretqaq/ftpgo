package session_test

import (
	"context"
	"errors"
	"io"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"ftpgo/internal/model"
	"ftpgo/internal/protocol"
	"ftpgo/internal/session"
)

type fakeClient struct {
	mu        sync.Mutex
	closed    bool
	pingErr   error
	entries   map[string][]model.Entry
	lastList  string
	listDelay time.Duration
	delayPath string
	listCalls atomic.Int32
	pingHits  atomic.Int32
	caps      model.Capabilities
}

func (f *fakeClient) Connect(ctx context.Context) error { return nil }
func (f *fakeClient) Close() error {
	f.mu.Lock()
	f.closed = true
	f.mu.Unlock()
	return nil
}
func (f *fakeClient) Ping(ctx context.Context) error {
	f.pingHits.Add(1)
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.pingErr
}
func (f *fakeClient) List(ctx context.Context, p string) ([]model.Entry, error) {
	f.listCalls.Add(1)
	f.mu.Lock()
	delay := f.listDelay
	delayPath := f.delayPath
	entries := f.entries[p]
	f.lastList = p
	f.mu.Unlock()
	if delay > 0 && (delayPath == "" || delayPath == p) {
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return entries, nil
}
func (f *fakeClient) Stat(ctx context.Context, p string) (*model.Entry, error) {
	return &model.Entry{Name: "x", Path: p}, nil
}
func (f *fakeClient) Mkdir(ctx context.Context, p string) error           { return nil }
func (f *fakeClient) Rename(ctx context.Context, o, n string) error       { return nil }
func (f *fakeClient) Remove(ctx context.Context, p string, r bool) error  { return nil }
func (f *fakeClient) Chmod(ctx context.Context, p string, m uint32) error { return nil }

func (f *fakeClient) Capabilities() model.Capabilities {
	if f.caps == (model.Capabilities{}) {
		return model.Capabilities{Chmod: true, DownloadResume: true, UploadResume: true, AtomicRename: true}
	}
	return f.caps
}
func (f *fakeClient) OpenRead(ctx context.Context, p string, o int64) (io.ReadCloser, error) {
	return nil, nil
}
func (f *fakeClient) OpenWrite(ctx context.Context, p string, o int64) (io.WriteCloser, error) {
	return nil, nil
}

type fakeFactory struct {
	mu           sync.Mutex
	clients      []*fakeClient
	overrideCaps *model.Capabilities
}

func (ff *fakeFactory) NewClient(opts protocol.DialOptions) (protocol.Client, error) {
	c := &fakeClient{
		caps: func() model.Capabilities {
			if ff.overrideCaps != nil {
				return *ff.overrideCaps
			}
			return model.Capabilities{Chmod: true, DownloadResume: true, UploadResume: true, AtomicRename: true}
		}(),
		entries: map[string][]model.Entry{
			"/":     {{Name: "srv", Path: "/srv", IsDir: true}},
			"/srv":  {{Name: "app.conf", Path: "/srv/app.conf"}},
			"/home": {{Name: "user.txt", Path: "/home/user.txt"}},
		},
	}
	ff.mu.Lock()
	ff.clients = append(ff.clients, c)
	ff.mu.Unlock()
	return c, nil
}

func TestSessionManager_MultiSessionIsolation_And_KeepAliveReconnect(t *testing.T) {
	ff := &fakeFactory{}
	var statesMu sync.Mutex
	var events []model.SessionStateEvent

	mgr := session.NewManager(session.Options{
		Factory:           ff,
		KeepAliveInterval: 25 * time.Millisecond,
		OnState: func(ev model.SessionStateEvent) {
			statesMu.Lock()
			events = append(events, ev)
			statesMu.Unlock()
		},
	})
	defer mgr.CloseAll()

	s1, err := mgr.Connect(context.Background(), model.SiteConfig{ID: "site-1", Name: "Site 1", Protocol: model.ProtocolSFTP, Host: "h1", DefaultRemoteDir: "/srv"}, model.SiteSecrets{})
	if err != nil {
		t.Fatalf("Connect s1 failed: %v", err)
	}
	s2, err := mgr.Connect(context.Background(), model.SiteConfig{ID: "site-2", Name: "Site 2", Protocol: model.ProtocolFTP, Host: "h2", DefaultRemoteDir: "/home"}, model.SiteSecrets{})
	if err != nil {
		t.Fatalf("Connect s2 failed: %v", err)
	}
	if s1.SessionID == s2.SessionID {
		t.Fatalf("sessions must have distinct IDs")
	}

	e1, err := mgr.List(context.Background(), s1.SessionID, "/srv")
	if err != nil || len(e1) != 1 || e1[0].Name != "app.conf" {
		t.Fatalf("s1 list mismatch: %+v err=%v", e1, err)
	}
	e2, err := mgr.List(context.Background(), s2.SessionID, "/home")
	if err != nil || len(e2) != 1 || e2[0].Name != "user.txt" {
		t.Fatalf("s2 list mismatch: %+v err=%v", e2, err)
	}

	// Simulate ping failure on session 1's first client -> must trigger reconnect & keep working directory
	ff.mu.Lock()
	firstClient := ff.clients[0]
	ff.mu.Unlock()
	firstClient.mu.Lock()
	firstClient.pingErr = errors.New("connection reset by peer")
	firstClient.mu.Unlock()

	deadline := time.Now().Add(2 * time.Second)
	reconnected := false
	for time.Now().Before(deadline) {
		ff.mu.Lock()
		n := len(ff.clients)
		ff.mu.Unlock()
		if n >= 3 { // 2 initial + 1 reconnected
			reconnected = true
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !reconnected {
		t.Fatalf("expected session 1 to auto-reconnect on keepalive failure")
	}

	statesMu.Lock()
	sawReconnecting := false
	for _, ev := range events {
		if ev.SessionID == s1.SessionID && ev.Status == model.SessionReconnecting {
			sawReconnecting = true
			break
		}
	}
	statesMu.Unlock()
	if !sawReconnecting {
		t.Fatalf("expected SessionReconnecting event for s1")
	}

	// Verify keepalive reconnect did NOT trigger redundant List calls
	ff.mu.Lock()
	reconnectedClient := ff.clients[2]
	ff.mu.Unlock()
	if calls := reconnectedClient.listCalls.Load(); calls != 0 {
		t.Fatalf("expected 0 List calls on keepalive reconnect, got %d", calls)
	}

	if err := mgr.Disconnect(s1.SessionID); err != nil {
		t.Fatalf("Disconnect failed: %v", err)
	}
	if _, err := mgr.List(context.Background(), s1.SessionID, "/"); err == nil {
		t.Fatalf("expected error listing disconnected session")
	}
}

func TestSessionManager_QueryDir_Cache_And_CancelList(t *testing.T) {
	ff := &fakeFactory{}
	mgr := session.NewManager(session.Options{
		Factory:           ff,
		KeepAliveInterval: time.Minute,
	})
	defer mgr.CloseAll()

	s1, err := mgr.Connect(context.Background(), model.SiteConfig{ID: "site-1", Name: "Site 1", Protocol: model.ProtocolSFTP, Host: "h1", DefaultRemoteDir: "/srv"}, model.SiteSecrets{})
	if err != nil {
		t.Fatalf("Connect failed: %v", err)
	}

	// First query fetches from remote
	p1, err := mgr.QueryDir(context.Background(), model.RemoteDirQuery{SessionID: s1.SessionID, Path: "/srv", Limit: 50})
	if err != nil || p1.FromCache || len(p1.Items) != 1 {
		t.Fatalf("first QueryDir mismatch: page=%+v err=%v", p1, err)
	}

	// Second query hits cache
	p2, err := mgr.QueryDir(context.Background(), model.RemoteDirQuery{SessionID: s1.SessionID, Path: "/srv", Limit: 50})
	if err != nil || !p2.FromCache || len(p2.Items) != 1 {
		t.Fatalf("cached QueryDir mismatch: page=%+v err=%v", p2, err)
	}

	ff.mu.Lock()
	fc := ff.clients[0]
	ff.mu.Unlock()
	if fc.listCalls.Load() != 1 {
		t.Fatalf("expected exactly 1 remote List call after cache hit, got %d", fc.listCalls.Load())
	}

	// Cancel slow list mid-flight
	fc.mu.Lock()
	fc.listDelay = 2 * time.Second
	fc.mu.Unlock()

	errCh := make(chan error, 1)
	go func() {
		_, qErr := mgr.QueryDir(context.Background(), model.RemoteDirQuery{
			SessionID:    s1.SessionID,
			Path:         "/home",
			ForceRefresh: true,
			Limit:        50,
		})
		errCh <- qErr
	}()

	time.Sleep(40 * time.Millisecond)
	if err := mgr.CancelList(s1.SessionID); err != nil {
		t.Fatalf("CancelList failed: %v", err)
	}

	select {
	case qErr := <-errCh:
		if !errors.Is(qErr, context.Canceled) {
			t.Fatalf("expected context.Canceled after CancelList, got %v", qErr)
		}
	case <-time.After(time.Second):
		t.Fatalf("QueryDir did not abort promptly on CancelList")
	}
}

// TestSessionManager_CapabilitiesGateUnsupportedOperations verifies that the
// session surface reports adapter capabilities and refuses unsupported chmod
// instead of delegating to the protocol layer.
func TestSessionManager_CapabilitiesGateUnsupportedOperations(t *testing.T) {
	ff := &fakeFactory{overrideCaps: &model.Capabilities{Chmod: false, DownloadResume: true}}
	mgr := session.NewManager(session.Options{Factory: ff})
	defer mgr.CloseAll()

	info, err := mgr.Connect(context.Background(), model.SiteConfig{ID: "dav", Name: "DAV", Protocol: model.ProtocolWebDAV, DefaultRemoteDir: "/"}, model.SiteSecrets{})
	if err != nil {
		t.Fatalf("Connect failed: %v", err)
	}
	if info.Capabilities.Chmod {
		t.Fatalf("expected Chmod capability to be false, got %+v", info.Capabilities)
	}

	caps, err := mgr.Capabilities(info.SessionID)
	if err != nil {
		t.Fatalf("Capabilities failed: %v", err)
	}
	if caps.Chmod || !caps.DownloadResume {
		t.Fatalf("unexpected capabilities: %+v", caps)
	}

	if err := mgr.Chmod(context.Background(), info.SessionID, "/a.txt", 0o644); !errors.Is(err, model.ErrUnsupportedOperation) {
		t.Fatalf("expected ErrUnsupportedOperation from Chmod, got %v", err)
	}
}

func TestSessionManager_WebDAV_SkipsKeepAlivePolling(t *testing.T) {
	ff := &fakeFactory{}
	mgr := session.NewManager(session.Options{
		Factory:           ff,
		KeepAliveInterval: 20 * time.Millisecond,
	})
	defer mgr.CloseAll()

	_, err := mgr.Connect(context.Background(), model.SiteConfig{
		ID:               "dav-1",
		Name:             "DAV",
		Protocol:         model.ProtocolWebDAV,
		DefaultRemoteDir: "/",
	}, model.SiteSecrets{})
	if err != nil {
		t.Fatalf("Connect failed: %v", err)
	}

	time.Sleep(80 * time.Millisecond)

	ff.mu.Lock()
	fc := ff.clients[0]
	ff.mu.Unlock()
	if hits := fc.pingHits.Load(); hits != 0 {
		t.Fatalf("expected 0 keepalive Ping calls for WebDAV, got %d", hits)
	}
}

func TestSessionManager_WebDAV_CacheHitAndCancelDoNotBlock(t *testing.T) {
	ff := &fakeFactory{}
	mgr := session.NewManager(session.Options{
		Factory:           ff,
		KeepAliveInterval: time.Minute,
	})
	defer mgr.CloseAll()

	s1, err := mgr.Connect(context.Background(), model.SiteConfig{
		ID:               "dav-2",
		Name:             "DAV",
		Protocol:         model.ProtocolWebDAV,
		DefaultRemoteDir: "/",
	}, model.SiteSecrets{})
	if err != nil {
		t.Fatalf("Connect failed: %v", err)
	}

	// Prime cache for "/".
	if _, err := mgr.QueryDir(context.Background(), model.RemoteDirQuery{
		SessionID: s1.SessionID,
		Path:      "/",
		Limit:     50,
	}); err != nil {
		t.Fatalf("prime cache failed: %v", err)
	}

	ff.mu.Lock()
	fc := ff.clients[0]
	ff.mu.Unlock()
	fc.mu.Lock()
	fc.listDelay = 2 * time.Second
	fc.delayPath = "/srv"
	fc.mu.Unlock()

	slowDone := make(chan error, 1)
	go func() {
		_, qErr := mgr.QueryDir(context.Background(), model.RemoteDirQuery{
			SessionID:    s1.SessionID,
			Path:         "/srv",
			ForceRefresh: true,
			Limit:        50,
		})
		slowDone <- qErr
	}()

	time.Sleep(30 * time.Millisecond)

	// Cache hit for "/" must return immediately without waiting on "/srv".
	start := time.Now()
	p, err := mgr.QueryDir(context.Background(), model.RemoteDirQuery{
		SessionID: s1.SessionID,
		Path:      "/",
		Limit:     50,
	})
	if err != nil || !p.FromCache {
		t.Fatalf("expected immediate cache hit for /, got page=%+v err=%v", p, err)
	}
	if elapsed := time.Since(start); elapsed > 200*time.Millisecond {
		t.Fatalf("cache hit blocked too long: %v", elapsed)
	}

	// Switching to "/home" must cancel "/srv" and complete promptly without opMu contention.
	start = time.Now()
	pHome, err := mgr.QueryDir(context.Background(), model.RemoteDirQuery{
		SessionID:    s1.SessionID,
		Path:         "/home",
		ForceRefresh: true,
		Limit:        50,
	})
	if err != nil || len(pHome.Items) != 1 || pHome.Items[0].Name != "user.txt" {
		t.Fatalf("QueryDir(/home) failed: page=%+v err=%v", pHome, err)
	}
	if elapsed := time.Since(start); elapsed > 300*time.Millisecond {
		t.Fatalf("QueryDir(/home) blocked too long: %v", elapsed)
	}

	select {
	case slowErr := <-slowDone:
		if !errors.Is(slowErr, context.Canceled) {
			t.Fatalf("expected slow /srv query to be canceled, got %v", slowErr)
		}
	case <-time.After(time.Second):
		t.Fatalf("slow /srv query did not exit promptly")
	}
}
