package transfer_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"ftpgo/internal/model"
	"ftpgo/internal/protocol"
	"ftpgo/internal/transfer"
)

type memRemoteFile struct {
	data    []byte
	modTime time.Time
}

type memRemoteFS struct {
	mu              sync.Mutex
	dirs            map[string]bool
	files           map[string]*memRemoteFile
	activeOpen      atomic.Int32
	maxObserved     atomic.Int32
	failWrites      atomic.Int32
	statCalls       atomic.Int32
	writeDelay      time.Duration
	failWriteOnce   atomic.Bool
	failWriteAlways atomic.Bool
	removals        []string
}

func newMemRemoteFS() *memRemoteFS {
	return &memRemoteFS{
		dirs:  map[string]bool{"/": true},
		files: make(map[string]*memRemoteFile),
	}
}

type memClient struct {
	fs *memRemoteFS
}

func (c *memClient) Connect(context.Context) error { return nil }
func (c *memClient) Close() error                  { return nil }
func (c *memClient) Ping(context.Context) error    { return nil }

func (c *memClient) Capabilities() model.Capabilities {
	return model.Capabilities{Chmod: true, DownloadResume: true, UploadResume: true, AtomicRename: true}
}
func (c *memClient) List(_ context.Context, remotePath string) ([]model.Entry, error) {
	c.fs.mu.Lock()
	defer c.fs.mu.Unlock()
	if !c.fs.dirs[remotePath] {
		return nil, os.ErrNotExist
	}
	var out []model.Entry
	prefix := remotePath
	if prefix != "/" {
		prefix += "/"
	}
	for d := range c.fs.dirs {
		if d == remotePath {
			continue
		}
		if filepath.ToSlash(filepath.Dir(d)) == remotePath {
			out = append(out, model.Entry{Name: filepath.Base(d), Path: d, IsDir: true})
		}
	}
	for p, f := range c.fs.files {
		if filepath.ToSlash(filepath.Dir(p)) == remotePath {
			out = append(out, model.Entry{Name: filepath.Base(p), Path: p, Size: int64(len(f.data)), ModTime: f.modTime})
		}
	}
	_ = prefix
	return out, nil
}
func (c *memClient) Stat(_ context.Context, remotePath string) (*model.Entry, error) {
	c.fs.statCalls.Add(1)
	c.fs.mu.Lock()
	defer c.fs.mu.Unlock()
	if c.fs.dirs[remotePath] {
		return &model.Entry{Name: filepath.Base(remotePath), Path: remotePath, IsDir: true}, nil
	}
	if f, ok := c.fs.files[remotePath]; ok {
		return &model.Entry{Name: filepath.Base(remotePath), Path: remotePath, Size: int64(len(f.data)), ModTime: f.modTime}, nil
	}
	return nil, os.ErrNotExist
}
func (c *memClient) Mkdir(_ context.Context, remotePath string) error {
	c.fs.mu.Lock()
	defer c.fs.mu.Unlock()
	c.fs.dirs[remotePath] = true
	return nil
}
func (c *memClient) Rename(_ context.Context, o, n string) error { return nil }
func (c *memClient) Remove(_ context.Context, p string, _ bool) error {
	c.fs.mu.Lock()
	defer c.fs.mu.Unlock()
	c.fs.removals = append(c.fs.removals, p)
	delete(c.fs.files, p)
	delete(c.fs.dirs, p)
	return nil
}
func (c *memClient) Chmod(_ context.Context, p string, m uint32) error { return nil }

type memReadCloser struct {
	*bytes.Reader
	onClose func()
}

func (r *memReadCloser) Close() error {
	if r.onClose != nil {
		r.onClose()
	}
	return nil
}

func (c *memClient) OpenRead(_ context.Context, remotePath string, offset int64) (io.ReadCloser, error) {
	cur := c.fs.activeOpen.Add(1)
	for {
		prev := c.fs.maxObserved.Load()
		if cur <= prev || c.fs.maxObserved.CompareAndSwap(prev, cur) {
			break
		}
	}
	c.fs.mu.Lock()
	f, ok := c.fs.files[remotePath]
	if !ok {
		c.fs.mu.Unlock()
		c.fs.activeOpen.Add(-1)
		return nil, os.ErrNotExist
	}
	cp := make([]byte, len(f.data))
	copy(cp, f.data)
	c.fs.mu.Unlock()
	if offset > int64(len(cp)) {
		offset = int64(len(cp))
	}
	return &memReadCloser{
		Reader:  bytes.NewReader(cp[offset:]),
		onClose: func() { c.fs.activeOpen.Add(-1) },
	}, nil
}

type memWriteCloser struct {
	fs     *memRemoteFS
	path   string
	offset int64
	buf    bytes.Buffer
	closed bool
}

func (w *memWriteCloser) Write(p []byte) (int, error) {
	if w.fs.writeDelay > 0 {
		time.Sleep(w.fs.writeDelay)
	}
	if w.fs.failWriteAlways.Load() {
		return 0, errors.New("write failed mid-transfer")
	}
	if w.fs.failWriteOnce.CompareAndSwap(true, false) {
		return 0, errors.New("write failed mid-transfer")
	}
	return w.buf.Write(p)
}

func (w *memWriteCloser) Close() error {
	if w.closed {
		return nil
	}
	w.closed = true
	defer w.fs.activeOpen.Add(-1)

	w.fs.mu.Lock()
	defer w.fs.mu.Unlock()
	for d := filepath.ToSlash(filepath.Dir(w.path)); d != "." && d != "/"; d = filepath.ToSlash(filepath.Dir(d)) {
		w.fs.dirs[d] = true
	}
	var existing []byte
	if w.offset > 0 {
		if old, ok := w.fs.files[w.path]; ok {
			existing = make([]byte, w.offset)
			copy(existing, old.data)
		}
	}
	final := append(existing, w.buf.Bytes()...)
	w.fs.files[w.path] = &memRemoteFile{data: final, modTime: time.Now()}
	return nil
}

func (c *memClient) OpenWrite(_ context.Context, remotePath string, offset int64) (io.WriteCloser, error) {
	if rem := c.fs.failWrites.Load(); rem > 0 {
		c.fs.failWrites.Add(-1)
		return nil, errors.New("transient network timeout")
	}
	cur := c.fs.activeOpen.Add(1)
	for {
		prev := c.fs.maxObserved.Load()
		if cur <= prev || c.fs.maxObserved.CompareAndSwap(prev, cur) {
			break
		}
	}
	return &memWriteCloser{fs: c.fs, path: remotePath, offset: offset}, nil
}

type memFactory struct {
	fs *memRemoteFS
}

func (f memFactory) NewClient(protocol.DialOptions) (protocol.Client, error) {
	return &memClient{fs: f.fs}, nil
}

func waitUntil(t *testing.T, timeout time.Duration, cond func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timeout waiting for: %s", msg)
}

func TestTransferEngine_ConcurrencyLimit_And_RecursiveUploadDownload(t *testing.T) {
	fs := newMemRemoteFS()
	fs.writeDelay = 20 * time.Millisecond

	var progressBatches atomic.Int32
	eng := transfer.NewEngine(transfer.Options{
		Factory:          memFactory{fs: fs},
		ThrottleInterval: 50 * time.Millisecond,
		RetryBackoff:     []time.Duration{5 * time.Millisecond, 10 * time.Millisecond},
		OnProgress: func(b model.TransferProgressBatch) {
			progressBatches.Add(1)
		},
	})
	defer eng.Stop()

	localRoot := t.TempDir()
	subDir := filepath.Join(localRoot, "bundle", "nested")
	_ = os.MkdirAll(subDir, 0o755)
	_ = os.WriteFile(filepath.Join(localRoot, "bundle", "a.txt"), bytes.Repeat([]byte("A"), 4096), 0o644)
	_ = os.WriteFile(filepath.Join(subDir, "b.txt"), bytes.Repeat([]byte("B"), 4096), 0o644)
	_ = os.WriteFile(filepath.Join(subDir, "c.txt"), bytes.Repeat([]byte("C"), 4096), 0o644)
	_ = os.WriteFile(filepath.Join(subDir, "d.txt"), bytes.Repeat([]byte("D"), 4096), 0o644)

	dial := protocol.DialOptions{
		SessionID: "tab-1",
		Site:      model.SiteConfig{ID: "site-1", Protocol: model.ProtocolSFTP, MaxConcurrency: 2},
	}
	tasks, err := eng.EnqueueUpload(context.Background(), dial, []string{filepath.Join(localRoot, "bundle")}, "/remote", model.ConflictOverwrite)
	if err != nil {
		t.Fatalf("EnqueueUpload failed: %v", err)
	}
	if len(tasks) != 4 {
		t.Fatalf("expected 4 expanded file tasks, got %d", len(tasks))
	}

	waitUntil(t, 5*time.Second, func() bool {
		all := eng.ListTasks()
		for _, tk := range all {
			if tk.Status != model.TransferCompleted {
				return false
			}
		}
		return len(all) == 4
	}, "all 4 upload tasks completed")

	if obs := fs.maxObserved.Load(); obs > 2 {
		t.Fatalf("concurrency exceeded max=2: observed=%d", obs)
	}
	if len(fs.files["/remote/bundle/nested/b.txt"].data) != 4096 {
		t.Fatalf("uploaded nested file size mismatch")
	}

	// Recursive download back into a fresh local folder
	dlTarget := t.TempDir()
	dlTasks, err := eng.EnqueueDownload(context.Background(), dial, []string{"/remote/bundle"}, dlTarget, model.ConflictOverwrite)
	if err != nil {
		t.Fatalf("EnqueueDownload failed: %v", err)
	}
	if len(dlTasks) != 4 {
		t.Fatalf("expected 4 download tasks, got %d", len(dlTasks))
	}
	waitUntil(t, 5*time.Second, func() bool {
		for _, tk := range eng.ListTasks() {
			if tk.Direction == model.TransferDownload && tk.Status != model.TransferCompleted {
				return false
			}
		}
		return true
	}, "all 4 download tasks completed")

	got, err := os.ReadFile(filepath.Join(dlTarget, "bundle", "nested", "d.txt"))
	if err != nil || len(got) != 4096 {
		t.Fatalf("downloaded nested file mismatch: err=%v len=%d", err, len(got))
	}
}

func TestTransferEngine_NoRedundantStat_And_EnqueueDownloadAsync(t *testing.T) {
	fs := newMemRemoteFS()
	fs.mu.Lock()
	fs.dirs["/batch"] = true
	fs.dirs["/batch/sub"] = true
	for i := 0; i < 30; i++ {
		p := fmt.Sprintf("/batch/sub/f_%02d.txt", i)
		fs.files[p] = &memRemoteFile{data: []byte("payload"), modTime: time.Now()}
	}
	fs.mu.Unlock()

	var removedIDs []string
	var remMu sync.Mutex
	eng := transfer.NewEngine(transfer.Options{
		Factory:          memFactory{fs: fs},
		ThrottleInterval: 20 * time.Millisecond,
		OnProgress: func(b model.TransferProgressBatch) {
			if len(b.RemovedIDs) > 0 {
				remMu.Lock()
				removedIDs = append(removedIDs, b.RemovedIDs...)
				remMu.Unlock()
			}
		},
	})
	defer eng.Stop()

	dial := protocol.DialOptions{
		SessionID: "tab-async",
		Site:      model.SiteConfig{ID: "site-async", Protocol: model.ProtocolSFTP, MaxConcurrency: 3},
	}

	dlTarget := t.TempDir()
	scanTask, err := eng.EnqueueDownloadAsync(dial, []string{"/batch"}, dlTarget, model.ConflictOverwrite)
	if err != nil {
		t.Fatalf("EnqueueDownloadAsync failed: %v", err)
	}

	waitUntil(t, 5*time.Second, func() bool {
		tasks := eng.ListTasks()
		if len(tasks) != 30 {
			return false
		}
		for _, tk := range tasks {
			if tk.Status != model.TransferCompleted {
				return false
			}
		}
		return true
	}, "all 30 async downloaded tasks completed and scan placeholder removed")

	// Only 1 top-level Stat on "/batch" should occur; child files reuse List metadata
	if sc := fs.statCalls.Load(); sc != 1 {
		t.Fatalf("expected exactly 1 Stat call for 30-file directory download, got %d", sc)
	}

	remMu.Lock()
	foundRemoved := len(removedIDs) == 1 && removedIDs[0] == scanTask.ID
	remMu.Unlock()
	if !foundRemoved {
		t.Fatalf("expected scanTask %s to be emitted in RemovedIDs, got %v", scanTask.ID, removedIDs)
	}
}

func TestTransferEngine_Retry_PauseResume_And_Conflicts(t *testing.T) {
	fs := newMemRemoteFS()
	fs.failWrites.Store(2) // fail twice, succeed on 3rd try

	var conflictCh = make(chan model.ConflictPrompt, 4)
	eng := transfer.NewEngine(transfer.Options{
		Factory:          memFactory{fs: fs},
		ThrottleInterval: 20 * time.Millisecond,
		RetryBackoff:     []time.Duration{5 * time.Millisecond, 5 * time.Millisecond, 5 * time.Millisecond},
		OnConflict: func(p model.ConflictPrompt) {
			conflictCh <- p
		},
	})
	defer eng.Stop()

	dir := t.TempDir()
	f1 := filepath.Join(dir, "retry.txt")
	_ = os.WriteFile(f1, []byte("retry-payload"), 0o644)

	dial := protocol.DialOptions{
		SessionID: "tab-2",
		Site:      model.SiteConfig{ID: "site-2", Protocol: model.ProtocolSFTP, MaxConcurrency: 2},
	}

	// 1) Transient error auto-retry
	tasks, err := eng.EnqueueUpload(context.Background(), dial, []string{f1}, "/r", model.ConflictOverwrite)
	if err != nil {
		t.Fatalf("EnqueueUpload retry test failed: %v", err)
	}
	waitUntil(t, 3*time.Second, func() bool {
		for _, tk := range eng.ListTasks() {
			if tk.ID == tasks[0].ID {
				return tk.Status == model.TransferCompleted
			}
		}
		return false
	}, "retry task completed")

	// 2) Conflict prompt: rename + applyAll
	fs.mu.Lock()
	fs.files["/r/dup.txt"] = &memRemoteFile{data: []byte("old"), modTime: time.Now().Add(-time.Hour)}
	fs.files["/r/dup2.txt"] = &memRemoteFile{data: []byte("old2"), modTime: time.Now().Add(-time.Hour)}
	fs.mu.Unlock()

	d1 := filepath.Join(dir, "dup.txt")
	d2 := filepath.Join(dir, "dup2.txt")
	_ = os.WriteFile(d1, []byte("new-1"), 0o644)
	_ = os.WriteFile(d2, []byte("new-2"), 0o644)

	_, err = eng.EnqueueUpload(context.Background(), dial, []string{d1, d2}, "/r", model.ConflictAsk)
	if err != nil {
		t.Fatalf("EnqueueUpload conflict test failed: %v", err)
	}

	select {
	case prompt := <-conflictCh:
		if err := eng.ResolveConflict(prompt.ConflictID, model.ConflictRename, true); err != nil {
			t.Fatalf("ResolveConflict failed: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("expected conflict prompt")
	}

	waitUntil(t, 3*time.Second, func() bool {
		for _, tk := range eng.ListTasks() {
			if tk.Status != model.TransferCompleted {
				return false
			}
		}
		return true
	}, "conflict batch completed with rename + applyAll")

	fs.mu.Lock()
	_, origExists := fs.files["/r/dup.txt"]
	renamed1, ok1 := fs.files["/r/dup (1).txt"]
	renamed2, ok2 := fs.files["/r/dup2 (1).txt"]
	fs.mu.Unlock()
	if !origExists || !ok1 || !ok2 || string(renamed1.data) != "new-1" || string(renamed2.data) != "new-2" {
		t.Fatalf("rename conflict resolution failed: orig=%v ok1=%v ok2=%v", origExists, ok1, ok2)
	}

	// 3) Pause & Resume download from offset
	fs.mu.Lock()
	fs.files["/r/big.bin"] = &memRemoteFile{data: bytes.Repeat([]byte("Z"), 64*1024), modTime: time.Now()}
	fs.mu.Unlock()
	dlBigDir := t.TempDir()
	// Pre-seed partial local file (16KB) and pause then resume
	partialPath := filepath.Join(dlBigDir, "big.bin")
	_ = os.WriteFile(partialPath, bytes.Repeat([]byte("Z"), 16*1024), 0o644)

	bigTasks, err := eng.EnqueueDownload(context.Background(), dial, []string{"/r/big.bin"}, dlBigDir, model.ConflictOverwrite)
	if err != nil {
		t.Fatalf("EnqueueDownload big.bin failed: %v", err)
	}
	_ = eng.PauseTask(bigTasks[0].ID)
	_ = eng.ResumeTask(bigTasks[0].ID)

	waitUntil(t, 3*time.Second, func() bool {
		for _, tk := range eng.ListTasks() {
			if tk.ID == bigTasks[0].ID {
				return tk.Status == model.TransferCompleted
			}
		}
		return false
	}, "resumed big.bin completed")

	finalBytes, _ := os.ReadFile(partialPath)
	if len(finalBytes) != 64*1024 {
		t.Fatalf("expected 64KB after resume, got %d", len(finalBytes))
	}
}

// TestTransferEngine_FailedUploadCleansUpPartialRemoteFile covers the spec rule
// "clean up the partial upload when possible, but keep the original error".
func TestTransferEngine_FailedUploadCleansUpPartialRemoteFile(t *testing.T) {
	fs := newMemRemoteFS()
	fs.failWriteAlways.Store(true)

	eng := transfer.NewEngine(transfer.Options{
		Factory:        memFactory{fs: fs},
		DefaultMaxConc: 1,
		// Tiny backoff: the failure is permanent, so this only keeps the test fast.
		RetryBackoff: []time.Duration{time.Millisecond},
	})
	defer eng.Stop()

	src := filepath.Join(t.TempDir(), "partial.bin")
	if err := os.WriteFile(src, bytes.Repeat([]byte("x"), 4096), 0o644); err != nil {
		t.Fatalf("seed source: %v", err)
	}

	dial := protocol.DialOptions{
		SessionID: "tab-cleanup",
		Site:      model.SiteConfig{ID: "site-cleanup", Protocol: model.ProtocolSFTP, MaxConcurrency: 1},
	}
	if _, err := eng.EnqueueUpload(context.Background(), dial, []string{src}, "/", model.ConflictOverwrite); err != nil {
		t.Fatalf("EnqueueUpload failed: %v", err)
	}

	waitUntil(t, 5*time.Second, func() bool {
		for _, tk := range eng.ListTasks() {
			if tk.Status == model.TransferFailed || tk.Status == model.TransferCompleted {
				return true
			}
		}
		return false
	}, "upload task reached a terminal state")

	tasks := eng.ListTasks()
	if len(tasks) != 1 || tasks[0].Status != model.TransferFailed {
		t.Fatalf("expected one failed task, got %+v", tasks)
	}
	if tasks[0].Error == "" {
		t.Fatalf("expected the original upload error to be preserved")
	}

	fs.mu.Lock()
	removals := append([]string(nil), fs.removals...)
	_, stillThere := fs.files["/partial.bin"]
	fs.mu.Unlock()

	if len(removals) == 0 || removals[0] != "/partial.bin" {
		t.Fatalf("expected cleanup of /partial.bin, got %v", removals)
	}
	if stillThere {
		t.Fatalf("partial remote file was not cleaned up")
	}
}
