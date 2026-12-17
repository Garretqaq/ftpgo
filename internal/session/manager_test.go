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
	mu       sync.Mutex
	closed   bool
	pingErr  error
	entries  map[string][]model.Entry
	lastList string
	pingHits atomic.Int32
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
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastList = p
	return f.entries[p], nil
}
func (f *fakeClient) Stat(ctx context.Context, p string) (*model.Entry, error) {
	return &model.Entry{Name: "x", Path: p}, nil
}
func (f *fakeClient) Mkdir(ctx context.Context, p string) error            { return nil }
func (f *fakeClient) Rename(ctx context.Context, o, n string) error        { return nil }
func (f *fakeClient) Remove(ctx context.Context, p string, r bool) error { return nil }
func (f *fakeClient) Chmod(ctx context.Context, p string, m uint32) error { return nil }
func (f *fakeClient) OpenRead(ctx context.Context, p string, o int64) (io.ReadCloser, error) {
	return nil, nil
}
func (f *fakeClient) OpenWrite(ctx context.Context, p string, o int64) (io.WriteCloser, error) {
	return nil, nil
}

type fakeFactory struct {
	mu      sync.Mutex
	clients []*fakeClient
}

func (ff *fakeFactory) NewClient(opts protocol.DialOptions) (protocol.Client, error) {
	c := &fakeClient{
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

	if err := mgr.Disconnect(s1.SessionID); err != nil {
		t.Fatalf("Disconnect failed: %v", err)
	}
	if _, err := mgr.List(context.Background(), s1.SessionID, "/"); err == nil {
		t.Fatalf("expected error listing disconnected session")
	}
}
