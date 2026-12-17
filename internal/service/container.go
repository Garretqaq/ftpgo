package service

import (
	"context"
	"sync"

	"time"

	"ftpgo/internal/editor"
	"ftpgo/internal/model"
	"ftpgo/internal/protocol"
	"ftpgo/internal/session"
	"ftpgo/internal/store"
	"ftpgo/internal/transfer"

	"github.com/egoist/mygo"
)

// AppContainer wires all domain managers and MyGo window references together.
type AppContainer struct {
	DataDir     string
	Sites       *store.SiteStore
	Settings    *store.SettingsStore
	KnownHosts  *store.KnownHostsStore
	Sessions    *session.Manager
	Transfer    *transfer.Engine
	Editor      *editor.Manager
	OnRebuildUI func(lang string)

	winMu sync.RWMutex
	win   *mygo.Window
}

func NewAppContainer(dataDir string) (*AppContainer, error) {
	if dataDir == "" {
		var err error
		dataDir, err = store.DefaultDataDir()
		if err != nil {
			return nil, err
		}
	}

	kr := store.NewOSKeyring()
	siteStore := store.NewSiteStore(dataDir, kr)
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
			emitToWindow(c.Window(), EventLogEntry, entry)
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

	edMgr, err := editor.NewManager(editor.Options{
		AutoUpload: func() bool {
			s, err := c.Settings.Load()
			if err != nil {
				return true
			}
			return s.AutoUploadOnSave
		},
		Remote: sessMgr,
		OnEvent: func(ev model.EditorSyncEvent) {
			emitToWindow(c.Window(), EventEditorChanged, ev)
		},
	})
	if err != nil {
		return nil, err
	}
	c.Editor = edMgr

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
	if c.Editor != nil {
		c.Editor.CleanupAll()
	}
}
