package editor

import (
	"context"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"ftpgo/internal/model"

	"github.com/fsnotify/fsnotify"
	"github.com/google/uuid"
)

type RemoteBackend interface {
	ReadBytes(ctx context.Context, sessionID, remotePath string, maxBytes int64) ([]byte, error)
	WriteBytes(ctx context.Context, sessionID, remotePath string, content []byte) error
}

type OpenerFunc func(localPath, appPath string) error

type Options struct {
	BaseTempDir string
	Debounce    time.Duration
	AutoUpload  func() bool
	Remote      RemoteBackend
	Opener      OpenerFunc
	OnEvent     func(model.EditorSyncEvent)
}

type watchedEdit struct {
	id         string
	sessionID  string
	remotePath string
	fileName   string
	localPath  string
	dirPath    string
	timer      *time.Timer
}

type Manager struct {
	opts    Options
	rootDir string
	watcher *fsnotify.Watcher

	mu      sync.Mutex
	byID    map[string]*watchedEdit
	byLocal map[string]*watchedEdit
	closed  bool
	stopCh  chan struct{}
	wg      sync.WaitGroup
}

func defaultOpener(localPath, appPath string) error {
	switch runtime.GOOS {
	case "darwin":
		if appPath != "" {
			return exec.Command("open", "-a", appPath, localPath).Start()
		}
		return exec.Command("open", localPath).Start()
	case "windows":
		if appPath != "" {
			return exec.Command(appPath, localPath).Start()
		}
		return exec.Command("cmd", "/c", "start", "", localPath).Start()
	default:
		if appPath != "" {
			return exec.Command(appPath, localPath).Start()
		}
		return exec.Command("xdg-open", localPath).Start()
	}
}

func NewManager(opts Options) (*Manager, error) {
	if opts.Debounce <= 0 {
		opts.Debounce = 500 * time.Millisecond
	}
	if opts.Opener == nil {
		opts.Opener = defaultOpener
	}
	base := opts.BaseTempDir
	if base == "" {
		base = filepath.Join(os.TempDir(), "ftpgo-edit")
	}
	if err := os.MkdirAll(base, 0o755); err != nil {
		return nil, err
	}
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}
	m := &Manager{
		opts:    opts,
		rootDir: base,
		watcher: w,
		byID:    make(map[string]*watchedEdit),
		byLocal: make(map[string]*watchedEdit),
		stopCh:  make(chan struct{}),
	}
	m.wg.Add(1)
	go m.watchLoop()
	return m, nil
}

func (m *Manager) watchLoop() {
	defer m.wg.Done()
	for {
		select {
		case <-m.stopCh:
			return
		case ev, ok := <-m.watcher.Events:
			if !ok {
				return
			}
			if ev.Op&(fsnotify.Write|fsnotify.Create|fsnotify.Rename) == 0 {
				continue
			}
			cleaned := filepath.Clean(ev.Name)
			m.mu.Lock()
			we, exists := m.byLocal[cleaned]
			if !exists {
				m.mu.Unlock()
				continue
			}
			if we.timer != nil {
				we.timer.Stop()
			}
			editID := we.id
			we.timer = time.AfterFunc(m.opts.Debounce, func() {
				m.handleLocalModified(editID)
			})
			m.mu.Unlock()
		case _, ok := <-m.watcher.Errors:
			if !ok {
				return
			}
		}
	}
}

func (m *Manager) emit(ev model.EditorSyncEvent) {
	if m.opts.OnEvent != nil {
		m.opts.OnEvent(ev)
	}
}

func (m *Manager) handleLocalModified(editID string) {
	m.mu.Lock()
	we, ok := m.byID[editID]
	if !ok || m.closed {
		m.mu.Unlock()
		return
	}
	snapshot := *we
	m.mu.Unlock()

	auto := true
	if m.opts.AutoUpload != nil {
		auto = m.opts.AutoUpload()
	}
	if !auto {
		m.emit(model.EditorSyncEvent{
			EditID:     snapshot.id,
			SessionID:  snapshot.sessionID,
			RemotePath: snapshot.remotePath,
			FileName:   snapshot.fileName,
			SyncStatus: "pending",
		})
		return
	}
	_ = m.UploadEdit(context.Background(), snapshot.id)
}

func (m *Manager) OpenExternal(ctx context.Context, sessionID, remotePath, appPath string) (string, error) {
	if m.opts.Remote == nil {
		return "", model.NewAppError("REMOTE_BACKEND_MISSING", "remote backend is nil")
	}
	data, err := m.opts.Remote.ReadBytes(ctx, sessionID, remotePath, 0)
	if err != nil {
		return "", err
	}

	editID := uuid.NewString()
	fileName := path.Base(remotePath)
	dirPath := filepath.Join(m.rootDir, sessionID, editID)
	if err := os.MkdirAll(dirPath, 0o755); err != nil {
		return "", err
	}
	localPath := filepath.Clean(filepath.Join(dirPath, fileName))
	if err := os.WriteFile(localPath, data, 0o600); err != nil {
		return "", err
	}

	// Watch the parent directory so atomic save (temp write + rename) is caught reliably
	if err := m.watcher.Add(dirPath); err != nil {
		return "", err
	}

	we := &watchedEdit{
		id:         editID,
		sessionID:  sessionID,
		remotePath: remotePath,
		fileName:   fileName,
		localPath:  localPath,
		dirPath:    dirPath,
	}

	m.mu.Lock()
	m.byID[editID] = we
	m.byLocal[localPath] = we
	m.mu.Unlock()

	if err := m.opts.Opener(localPath, appPath); err != nil {
		m.DiscardEdit(editID)
		return "", err
	}

	m.emit(model.EditorSyncEvent{
		EditID:     editID,
		SessionID:  sessionID,
		RemotePath: remotePath,
		FileName:   fileName,
		SyncStatus: "opened",
	})
	return editID, nil
}

func (m *Manager) UploadEdit(ctx context.Context, editID string) error {
	m.mu.Lock()
	we, ok := m.byID[editID]
	if !ok {
		m.mu.Unlock()
		return model.NewAppError("EDIT_NOT_FOUND", editID)
	}
	snap := *we
	m.mu.Unlock()

	data, err := os.ReadFile(snap.localPath)
	if err != nil {
		m.emit(model.EditorSyncEvent{
			EditID:     snap.id,
			SessionID:  snap.sessionID,
			RemotePath: snap.remotePath,
			FileName:   snap.fileName,
			SyncStatus: "error",
			Message:    err.Error(),
		})
		return err
	}

	if err := m.opts.Remote.WriteBytes(ctx, snap.sessionID, snap.remotePath, data); err != nil {
		m.emit(model.EditorSyncEvent{
			EditID:     snap.id,
			SessionID:  snap.sessionID,
			RemotePath: snap.remotePath,
			FileName:   snap.fileName,
			SyncStatus: "error",
			Message:    err.Error(),
		})
		return err
	}

	m.emit(model.EditorSyncEvent{
		EditID:     snap.id,
		SessionID:  snap.sessionID,
		RemotePath: snap.remotePath,
		FileName:   snap.fileName,
		SyncStatus: "synced",
	})
	return nil
}

func (m *Manager) DiscardEdit(editID string) {
	m.mu.Lock()
	we, ok := m.byID[editID]
	if ok {
		if we.timer != nil {
			we.timer.Stop()
		}
		delete(m.byID, editID)
		delete(m.byLocal, we.localPath)
	}
	m.mu.Unlock()

	if ok {
		_ = m.watcher.Remove(we.dirPath)
		_ = os.RemoveAll(we.dirPath)
	}
}

func (m *Manager) CloseSession(sessionID string) {
	m.mu.Lock()
	var toRemove []*watchedEdit
	for _, we := range m.byID {
		if we.sessionID == sessionID {
			toRemove = append(toRemove, we)
		}
	}
	for _, we := range toRemove {
		if we.timer != nil {
			we.timer.Stop()
		}
		delete(m.byID, we.id)
		delete(m.byLocal, we.localPath)
	}
	m.mu.Unlock()

	for _, we := range toRemove {
		_ = m.watcher.Remove(we.dirPath)
	}
	_ = os.RemoveAll(filepath.Join(m.rootDir, sessionID))
}

func (m *Manager) CleanupAll() {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	m.closed = true
	for _, we := range m.byID {
		if we.timer != nil {
			we.timer.Stop()
		}
	}
	m.byID = make(map[string]*watchedEdit)
	m.byLocal = make(map[string]*watchedEdit)
	close(m.stopCh)
	m.mu.Unlock()

	_ = m.watcher.Close()
	m.wg.Wait()
	_ = os.RemoveAll(m.rootDir)
}
