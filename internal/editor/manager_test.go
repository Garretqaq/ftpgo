package editor_test

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"ftpgo/internal/editor"
	"ftpgo/internal/model"
)

type memRemoteEditorBackend struct {
	mu    sync.Mutex
	files map[string][]byte
}

func (b *memRemoteEditorBackend) ReadBytes(_ context.Context, _ string, remotePath string, _ int64) ([]byte, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	cp := make([]byte, len(b.files[remotePath]))
	copy(cp, b.files[remotePath])
	return cp, nil
}

func (b *memRemoteEditorBackend) WriteBytes(_ context.Context, _ string, remotePath string, content []byte) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	cp := make([]byte, len(content))
	copy(cp, content)
	b.files[remotePath] = cp
	return nil
}

func TestEditorManager_WatchExternalChanges_And_Cleanup(t *testing.T) {
	backend := &memRemoteEditorBackend{
		files: map[string][]byte{
			"/etc/nginx.conf": []byte("server { listen 80; }"),
		},
	}

	var mu sync.Mutex
	var openedLocal string
	var events []model.EditorSyncEvent
	autoUpload := true

	mgr, err := editor.NewManager(editor.Options{
		BaseTempDir: t.TempDir(),
		Debounce:    40 * time.Millisecond,
		AutoUpload:  func() bool { return autoUpload },
		Remote:      backend,
		Opener: func(localPath, appPath string) error {
			mu.Lock()
			openedLocal = localPath
			mu.Unlock()
			return nil
		},
		OnEvent: func(ev model.EditorSyncEvent) {
			mu.Lock()
			events = append(events, ev)
			mu.Unlock()
		},
	})
	if err != nil {
		t.Fatalf("NewManager failed: %v", err)
	}
	defer mgr.CleanupAll()

	editID, err := mgr.OpenExternal(context.Background(), "sess-1", "/etc/nginx.conf", "")
	if err != nil {
		t.Fatalf("OpenExternal failed: %v", err)
	}
	if editID == "" {
		t.Fatalf("expected non-empty editID")
	}

	mu.Lock()
	localPath := openedLocal
	mu.Unlock()
	if localPath == "" {
		t.Fatalf("expected opener to receive local path")
	}
	if got, err := os.ReadFile(localPath); err != nil || string(got) != "server { listen 80; }" {
		t.Fatalf("unexpected temp file content: %q err=%v", string(got), err)
	}

	// Simulate atomic save (write tmp + rename over target, like VS Code/vim)
	tmpFile := localPath + ".tmp"
	if err := os.WriteFile(tmpFile, []byte("server { listen 443 ssl; }"), 0o644); err != nil {
		t.Fatalf("write tmp failed: %v", err)
	}
	if err := os.Rename(tmpFile, localPath); err != nil {
		t.Fatalf("atomic rename failed: %v", err)
	}

	deadline := time.Now().Add(2 * time.Second)
	synced := false
	for time.Now().Before(deadline) {
		backend.mu.Lock()
		cur := string(backend.files["/etc/nginx.conf"])
		backend.mu.Unlock()
		if cur == "server { listen 443 ssl; }" {
			synced = true
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !synced {
		t.Fatalf("expected remote file to be auto-uploaded after local edit")
	}

	// Verify CloseSession cleans up temp directory
	sessionDir := filepath.Dir(filepath.Dir(localPath))
	mgr.CloseSession("sess-1")
	if _, err := os.Stat(sessionDir); !os.IsNotExist(err) {
		t.Fatalf("expected session temp dir %s to be removed", sessionDir)
	}
}
