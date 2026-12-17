package service

import (
	"context"
	"sync"
	"time"

	"ftpgo/internal/model"
	"ftpgo/internal/protocol"
	"ftpgo/internal/session"
	"ftpgo/internal/store"
	"ftpgo/internal/transfer"

	"github.com/egoist/mygo"
)

type logBatcher struct {
	mu      sync.Mutex
	buf     []model.LogEntry
	stopCh  chan struct{}
	wg      sync.WaitGroup
	stopped bool
	emit    func(model.LogEntryBatch)
}

func newLogBatcher(emit func(model.LogEntryBatch)) *logBatcher {
	lb := &logBatcher{
		buf:    make([]model.LogEntry, 0, 64),
		stopCh: make(chan struct{}),
		emit:   emit,
	}
	lb.wg.Add(1)
	go lb.loop()
	return lb
}

func (lb *logBatcher) push(entry model.LogEntry) {
	var flush []model.LogEntry
	lb.mu.Lock()
	if lb.stopped {
		lb.mu.Unlock()
		return
	}
	lb.buf = append(lb.buf, entry)
	if len(lb.buf) >= 64 {
		flush = lb.buf
		lb.buf = make([]model.LogEntry, 0, 64)
	}
	lb.mu.Unlock()

	if len(flush) > 0 && lb.emit != nil {
		lb.emit(model.LogEntryBatch{Entries: flush})
	}
}

func (lb *logBatcher) flush() {
	lb.mu.Lock()
	if len(lb.buf) == 0 {
		lb.mu.Unlock()
		return
	}
	batch := lb.buf
	lb.buf = make([]model.LogEntry, 0, 64)
	lb.mu.Unlock()

	if lb.emit != nil {
		lb.emit(model.LogEntryBatch{Entries: batch})
	}
}

func (lb *logBatcher) loop() {
	defer lb.wg.Done()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-lb.stopCh:
			lb.flush()
			return
		case <-ticker.C:
			lb.flush()
		}
	}
}

func (lb *logBatcher) stop() {
	lb.mu.Lock()
	if lb.stopped {
		lb.mu.Unlock()
		return
	}
	lb.stopped = true
	close(lb.stopCh)
	lb.mu.Unlock()
	lb.wg.Wait()
}

// AppContainer wires all domain managers and MyGo window references together.
type AppContainer struct {
	DataDir     string
	Sites       *store.SiteStore
	Settings    *store.SettingsStore
	KnownHosts  *store.KnownHostsStore
	Sessions    *session.Manager
	Transfer    *transfer.Engine
	OnRebuildUI func(lang string)

	logBatcher *logBatcher
	winMu      sync.RWMutex
	win        *mygo.Window
}

func NewAppContainer(dataDir string) (*AppContainer, error) {
	if dataDir == "" {
		var err error
		dataDir, err = store.DefaultDataDir()
		if err != nil {
			return nil, err
		}
	}

	siteStore := store.NewSiteStore(dataDir)
	settingsStore := store.NewSettingsStore(dataDir)
	knownHosts := store.NewKnownHostsStore(dataDir)

	cfg, err := settingsStore.Load()
	if err != nil {
		cfg = store.DefaultSettings()
	}

	c := &AppContainer{
		DataDir:    dataDir,
		Sites:      siteStore,
		Settings:   settingsStore,
		KnownHosts: knownHosts,
	}

	c.logBatcher = newLogBatcher(func(batch model.LogEntryBatch) {
		emitToWindow(c.Window(), EventLogBatch, batch)
	})

	var sessMgr *session.Manager
	keepAlive := time.Duration(cfg.KeepAliveSeconds) * time.Second
	sessMgr = session.NewManager(session.Options{
		Factory:           protocol.DefaultFactory{},
		KnownHosts:        knownHosts,
		KeepAliveInterval: keepAlive,
		OnState: func(ev model.SessionStateEvent) {
			emitToWindow(c.Window(), EventSessionState, ev)
		},
		OnLog: func(entry model.LogEntry) {
			c.logBatcher.push(entry)
		},
		OnDirProgress: func(ev model.DirLoadProgressEvent) {
			emitToWindow(c.Window(), EventDirLoadProgress, ev)
		},
		OnHostKey: func(ctx context.Context, prompt model.HostKeyPrompt) (bool, error) {
			return sessMgr.PromptHostKeyViaChannel(ctx, func(p model.HostKeyPrompt) {
				emitToWindow(c.Window(), EventSessionHostKey, p)
			}, prompt)
		},
	})
	c.Sessions = sessMgr

	c.Transfer = transfer.NewEngine(transfer.Options{
		Factory:        protocol.DefaultFactory{},
		DefaultMaxConc: cfg.MaxConcurrency,
		OnProgress: func(batch model.TransferProgressBatch) {
			emitToWindow(c.Window(), EventTransferProgress, batch)
		},
		OnConflict: func(prompt model.ConflictPrompt) {
			emitToWindow(c.Window(), EventTransferConflict, prompt)
		},
	})

	return c, nil
}

func (c *AppContainer) SetWindow(w *mygo.Window) {
	c.winMu.Lock()
	c.win = w
	c.winMu.Unlock()
}

func (c *AppContainer) Window() *mygo.Window {
	c.winMu.RLock()
	defer c.winMu.RUnlock()
	return c.win
}

func emitToWindow[T any](w *mygo.Window, ev *mygo.Event[T], payload T) {
	if w != nil {
		_ = ev.Emit(w, payload)
		return
	}
	ev.Broadcast(payload)
}

func (c *AppContainer) Shutdown() {
	if c.Transfer != nil {
		c.Transfer.Stop()
	}
	if c.Sessions != nil {
		c.Sessions.CloseAll()
	}
	if c.logBatcher != nil {
		c.logBatcher.stop()
	}
}
