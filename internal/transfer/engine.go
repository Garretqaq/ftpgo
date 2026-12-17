package transfer

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"ftpgo/internal/model"
	"ftpgo/internal/protocol"

	"github.com/google/uuid"
)

type Options struct {
	Factory          protocol.Factory
	DefaultMaxConc   int
	ThrottleInterval time.Duration
	RetryBackoff     []time.Duration
	OnProgress       func(model.TransferProgressBatch)
	OnConflict       func(model.ConflictPrompt)
}

type taskEntry struct {
	task       model.TransferTask
	dial       protocol.DialOptions
	batchRule  model.ConflictAction
	cancelFunc context.CancelFunc
	runGen     uint64
	paused     bool
	canceled   bool
}

type sitePool struct {
	mu      sync.Mutex
	maxConc int
	sem     chan struct{}
	idle    []protocol.Client
	dial    protocol.DialOptions
	factory protocol.Factory
}

func newSitePool(factory protocol.Factory, dial protocol.DialOptions, maxConc int) *sitePool {
	if maxConc <= 0 {
		maxConc = 3
	}
	return &sitePool{
		maxConc: maxConc,
		sem:     make(chan struct{}, maxConc),
		dial:    dial,
		factory: factory,
	}
}

func (p *sitePool) acquire(ctx context.Context) (protocol.Client, error) {
	select {
	case p.sem <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}

	p.mu.Lock()
	var client protocol.Client
	if n := len(p.idle); n > 0 {
		client = p.idle[n-1]
		p.idle = p.idle[:n-1]
	}
	p.mu.Unlock()

	if client != nil {
		if err := client.Ping(ctx); err == nil {
			return client, nil
		}
		_ = client.Close()
	}

	nc, err := p.factory.NewClient(p.dial)
	if err != nil {
		<-p.sem
		return nil, err
	}
	if err := nc.Connect(ctx); err != nil {
		_ = nc.Close()
		<-p.sem
		return nil, err
	}
	return nc, nil
}

func (p *sitePool) release(client protocol.Client, healthy bool) {
	if client != nil {
		if healthy {
			p.mu.Lock()
			if len(p.idle) < p.maxConc {
				p.idle = append(p.idle, client)
				client = nil
			}
			p.mu.Unlock()
		}
		if client != nil {
			_ = client.Close()
		}
	}
	<-p.sem
}

func (p *sitePool) closeAll() {
	p.mu.Lock()
	idle := p.idle
	p.idle = nil
	p.mu.Unlock()
	for _, c := range idle {
		_ = c.Close()
	}
}

type pendingConflict struct {
	batchID string
	ch      chan conflictResolution
}

type Engine struct {
	opts Options

	mu         sync.Mutex
	tasks      map[string]*taskEntry
	order      []string
	pools      map[string]*sitePool
	batchRules map[string]model.ConflictAction
	conflicts  map[string]pendingConflict
	dirty      map[string]bool
	stopped    bool
	stopCh     chan struct{}
	wg         sync.WaitGroup
}

type conflictResolution struct {
	action   model.ConflictAction
	applyAll bool
}

func NewEngine(opts Options) *Engine {
	if opts.Factory == nil {
		opts.Factory = protocol.DefaultFactory{}
	}
	if opts.DefaultMaxConc <= 0 {
		opts.DefaultMaxConc = 3
	}
	if opts.ThrottleInterval <= 0 {
		opts.ThrottleInterval = 150 * time.Millisecond
	}
	if len(opts.RetryBackoff) == 0 {
		opts.RetryBackoff = []time.Duration{time.Second, 3 * time.Second, 8 * time.Second}
	}
	e := &Engine{
		opts:       opts,
		tasks:      make(map[string]*taskEntry),
		pools:      make(map[string]*sitePool),
		batchRules: make(map[string]model.ConflictAction),
		conflicts:  make(map[string]pendingConflict),
		dirty:      make(map[string]bool),
		stopCh:     make(chan struct{}),
	}
	e.wg.Add(1)
	go e.progressLoop()
	return e
}

func (e *Engine) Stop() {
	e.mu.Lock()
	if e.stopped {
		e.mu.Unlock()
		return
	}
	e.stopped = true
	close(e.stopCh)
	for _, te := range e.tasks {
		if te.cancelFunc != nil {
			te.cancelFunc()
		}
	}
	pools := make([]*sitePool, 0, len(e.pools))
	for _, p := range e.pools {
		pools = append(pools, p)
	}
	e.mu.Unlock()

	e.wg.Wait()
	for _, p := range pools {
		p.closeAll()
	}
}

func (e *Engine) progressLoop() {
	defer e.wg.Done()
	ticker := time.NewTicker(e.opts.ThrottleInterval)
	defer ticker.Stop()

	for {
		select {
		case <-e.stopCh:
			e.flushDirty()
			return
		case <-ticker.C:
			e.flushDirty()
		}
	}
}

func (e *Engine) flushDirty() {
	if e.opts.OnProgress == nil {
		return
	}
	e.mu.Lock()
	if len(e.dirty) == 0 {
		e.mu.Unlock()
		return
	}
	batch := make([]model.TransferTask, 0, len(e.dirty))
	for id := range e.dirty {
		if te, ok := e.tasks[id]; ok {
			batch = append(batch, te.task)
		}
	}
	e.dirty = make(map[string]bool)
	e.mu.Unlock()

	if len(batch) > 0 {
		e.opts.OnProgress(model.TransferProgressBatch{Tasks: batch})
	}
}

func (e *Engine) emitImmediate(task model.TransferTask) {
	if e.opts.OnProgress == nil {
		return
	}
	e.opts.OnProgress(model.TransferProgressBatch{Tasks: []model.TransferTask{task}})
}

func (e *Engine) getOrCreatePool(dial protocol.DialOptions) *sitePool {
	key := dial.Site.ID
	if key == "" {
		key = dial.SessionID
	}
	maxConc := dial.Site.MaxConcurrency
	if maxConc <= 0 {
		maxConc = e.opts.DefaultMaxConc
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	if p, ok := e.pools[key]; ok {
		if p.maxConc == maxConc &&
			p.dial.Site.Host == dial.Site.Host &&
			p.dial.Site.Port == dial.Site.Port &&
			p.dial.Site.Username == dial.Site.Username &&
			p.dial.Secrets.Password == dial.Secrets.Password &&
			p.dial.Secrets.Passphrase == dial.Secrets.Passphrase {
			return p
		}
		p.closeAll()
	}
	p := newSitePool(e.opts.Factory, dial, maxConc)
	e.pools[key] = p
	return p
}

func (e *Engine) SetDefaultMaxConcurrency(n int) {
	if n < 1 {
		n = 1
	} else if n > 8 {
		n = 8
	}
	e.mu.Lock()
	e.opts.DefaultMaxConc = n
	for key, p := range e.pools {
		if p.dial.Site.MaxConcurrency <= 0 && p.maxConc != n {
			p.closeAll()
			e.pools[key] = newSitePool(e.opts.Factory, p.dial, n)
		}
	}
	e.mu.Unlock()
}

func (e *Engine) EnqueueUpload(ctx context.Context, dial protocol.DialOptions, localPaths []string, remoteDir string, conflictRule model.ConflictAction) ([]model.TransferTask, error) {
	if conflictRule == "" {
		conflictRule = model.ConflictAsk
	}
	batchID := uuid.NewString()
	e.mu.Lock()
	e.batchRules[batchID] = conflictRule
	e.mu.Unlock()

	if remoteDir == "" {
		remoteDir = "/"
	}

	type item struct {
		localPath  string
		remotePath string
		size       int64
	}
	var items []item

	for _, lp := range localPaths {
		info, err := os.Stat(lp)
		if err != nil {
			return nil, err
		}
		base := filepath.Base(lp)
		if !info.IsDir() {
			items = append(items, item{
				localPath:  lp,
				remotePath: path.Join(remoteDir, base),
				size:       info.Size(),
			})
			continue
		}
		err = filepath.WalkDir(lp, func(curr string, d os.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() {
				return nil
			}
			rel, err := filepath.Rel(lp, curr)
			if err != nil {
				return err
			}
			fi, err := d.Info()
			if err != nil {
				return err
			}
			items = append(items, item{
				localPath:  curr,
				remotePath: path.Join(remoteDir, base, filepath.ToSlash(rel)),
				size:       fi.Size(),
			})
			return nil
		})
		if err != nil {
			return nil, err
		}
	}

	return e.submitItems(dial, batchID, model.TransferUpload, conflictRule, func() []queuedSpec {
		specs := make([]queuedSpec, len(items))
		for i, it := range items {
			specs[i] = queuedSpec{localPath: it.localPath, remotePath: it.remotePath, size: it.size}
		}
		return specs
	}())
}

type queuedSpec struct {
	localPath  string
	remotePath string
	size       int64
}

func (e *Engine) EnqueueDownload(ctx context.Context, dial protocol.DialOptions, remotePaths []string, localDir string, conflictRule model.ConflictAction) ([]model.TransferTask, error) {
	if conflictRule == "" {
		conflictRule = model.ConflictAsk
	}
	batchID := uuid.NewString()
	e.mu.Lock()
	e.batchRules[batchID] = conflictRule
	e.mu.Unlock()

	pool := e.getOrCreatePool(dial)
	client, err := pool.acquire(ctx)
	if err != nil {
		return nil, err
	}
	var specs []queuedSpec
	scanErr := func() error {
		defer pool.release(client, true)
		var walkRemote func(rPath, lPath string) error
		walkRemote = func(rPath, lPath string) error {
			st, err := client.Stat(ctx, rPath)
			if err != nil {
				return err
			}
			if !st.IsDir {
				specs = append(specs, queuedSpec{
					localPath:  lPath,
					remotePath: rPath,
					size:       st.Size,
				})
				return nil
			}
			entries, err := client.List(ctx, rPath)
			if err != nil {
				return err
			}
			for _, ent := range entries {
				if err := walkRemote(ent.Path, filepath.Join(lPath, ent.Name)); err != nil {
					return err
				}
			}
			return nil
		}
		for _, rp := range remotePaths {
			if err := walkRemote(rp, filepath.Join(localDir, path.Base(rp))); err != nil {
				return err
			}
		}
		return nil
	}()
	if scanErr != nil {
		return nil, scanErr
	}

	return e.submitItems(dial, batchID, model.TransferDownload, conflictRule, specs)
}

func (e *Engine) submitItems(dial protocol.DialOptions, batchID string, dir model.TransferDirection, rule model.ConflictAction, specs []queuedSpec) ([]model.TransferTask, error) {
	now := time.Now()
	created := make([]model.TransferTask, 0, len(specs))

	e.mu.Lock()
	if e.stopped {
		e.mu.Unlock()
		return nil, errors.New("transfer engine stopped")
	}
	entries := make([]*taskEntry, 0, len(specs))
	for _, sp := range specs {
		id := uuid.NewString()
		name := filepath.Base(sp.localPath)
		if dir == model.TransferDownload {
			name = path.Base(sp.remotePath)
		}
		tk := model.TransferTask{
			ID:         id,
			BatchID:    batchID,
			SessionID:  dial.SessionID,
			SiteID:     dial.Site.ID,
			Direction:  dir,
			FileName:   name,
			LocalPath:  sp.localPath,
			RemotePath: sp.remotePath,
			Status:     model.TransferQueued,
			TotalBytes: sp.size,
			CreatedAt:  now,
			UpdatedAt:  now,
		}
		te := &taskEntry{
			task:      tk,
			dial:      dial,
			batchRule: rule,
		}
		e.tasks[id] = te
		e.order = append(e.order, id)
		e.dirty[id] = true
		created = append(created, tk)
		entries = append(entries, te)
	}
	e.mu.Unlock()

	for _, te := range entries {
		e.startTaskWorker(te)
	}
	return created, nil
}

func (e *Engine) startTaskWorker(te *taskEntry) {
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		e.runTask(te)
	}()
}

func (e *Engine) runTask(te *taskEntry) {
	e.mu.Lock()
	if te.paused || te.canceled || e.stopped {
		e.mu.Unlock()
		return
	}
	if te.cancelFunc != nil {
		te.cancelFunc()
	}
	te.runGen++
	myGen := te.runGen
	ctx, cancel := context.WithCancel(context.Background())
	te.cancelFunc = cancel
	te.task.Status = model.TransferRunning
	te.task.Error = ""
	te.task.UpdatedAt = time.Now()
	snap := te.task
	e.mu.Unlock()

	e.emitImmediate(snap)

	pool := e.getOrCreatePool(te.dial)
	maxAttempts := len(e.opts.RetryBackoff) + 1
	var lastErr error

	for attempt := 0; attempt < maxAttempts; attempt++ {
		if ctx.Err() != nil {
			lastErr = ctx.Err()
			break
		}
		lastErr = e.executeOnce(ctx, pool, te)
		if lastErr == nil {
			e.mu.Lock()
			if te.runGen == myGen && !te.canceled && !te.paused {
				te.task.Status = model.TransferCompleted
				te.task.TransferredBytes = te.task.TotalBytes
				te.task.SpeedBps = 0
				te.task.EtaSeconds = 0
				te.task.UpdatedAt = time.Now()
				snap := te.task
				e.mu.Unlock()
				e.emitImmediate(snap)
			} else {
				e.mu.Unlock()
			}
			cancel()
			return
		}
		if ctx.Err() != nil || isNonRetryable(lastErr) {
			break
		}
		if attempt < len(e.opts.RetryBackoff) {
			e.mu.Lock()
			if te.runGen == myGen {
				te.task.Retries = attempt + 1
				te.task.UpdatedAt = time.Now()
			}
			e.mu.Unlock()
			select {
			case <-time.After(e.opts.RetryBackoff[attempt]):
			case <-ctx.Done():
				lastErr = ctx.Err()
			}
		}
	}

	cancel()
	e.mu.Lock()
	defer e.mu.Unlock()
	// If another ResumeTask superseded this run, do not overwrite its state
	if te.runGen != myGen {
		return
	}
	if te.canceled {
		te.task.Status = model.TransferCanceled
	} else if te.paused {
		te.task.Status = model.TransferPaused
		te.task.SpeedBps = 0
	} else if errors.Is(lastErr, errSkipped) {
		te.task.Status = model.TransferCompleted
		te.task.SpeedBps = 0
	} else {
		te.task.Status = model.TransferFailed
		if lastErr != nil {
			te.task.Error = lastErr.Error()
		}
	}
	te.task.UpdatedAt = time.Now()
	e.emitImmediate(te.task)
}

var errSkipped = errors.New("skipped by conflict resolution")

func isNonRetryable(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, errSkipped) {
		return true
	}
	var appErr *model.AppError
	if errors.As(err, &appErr) {
		switch appErr.Code {
		case "AUTH_FAILED", "HOST_KEY_MISMATCH", "HOST_KEY_REJECTED", "PERMISSION_DENIED":
			return true
		}
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "permission denied") || strings.Contains(msg, "unable to authenticate")
}

func (e *Engine) executeOnce(ctx context.Context, pool *sitePool, te *taskEntry) error {
	client, err := pool.acquire(ctx)
	if err != nil {
		return err
	}
	healthy := true
	defer func() {
		pool.release(client, healthy)
	}()

	e.mu.Lock()
	task := te.task
	e.mu.Unlock()

	if task.Direction == model.TransferUpload {
		err = e.doUpload(ctx, client, te)
	} else {
		err = e.doDownload(ctx, client, te)
	}
	if err != nil && !errors.Is(err, errSkipped) {
		healthy = false
	}
	return err
}

func (e *Engine) resolveConflictForTask(ctx context.Context, te *taskEntry, srcStat, dstStat model.FileStatInfo) (model.ConflictAction, error) {
	e.mu.Lock()
	rule := e.batchRules[te.task.BatchID]
	if rule == "" {
		rule = te.batchRule
	}
	e.mu.Unlock()

	if rule != "" && rule != model.ConflictAsk {
		return rule, nil
	}

	conflictID := uuid.NewString()
	ch := make(chan conflictResolution, 1)
	e.mu.Lock()
	// Re-check batch rule under lock in case another concurrent task in this batch just applied-all
	if r := e.batchRules[te.task.BatchID]; r != "" && r != model.ConflictAsk {
		e.mu.Unlock()
		return r, nil
	}
	e.conflicts[conflictID] = pendingConflict{batchID: te.task.BatchID, ch: ch}
	te.task.Status = model.TransferConflict
	te.task.UpdatedAt = time.Now()
	snap := te.task
	e.mu.Unlock()
	e.emitImmediate(snap)

	defer func() {
		e.mu.Lock()
		delete(e.conflicts, conflictID)
		e.mu.Unlock()
	}()

	if e.opts.OnConflict == nil {
		return model.ConflictOverwrite, nil
	}

	e.opts.OnConflict(model.ConflictPrompt{
		ConflictID: conflictID,
		TaskID:     te.task.ID,
		BatchID:    te.task.BatchID,
		FileName:   te.task.FileName,
		Direction:  te.task.Direction,
		SourceStat: srcStat,
		TargetStat: dstStat,
	})

	select {
	case res := <-ch:
		e.mu.Lock()
		if res.applyAll {
			e.batchRules[te.task.BatchID] = res.action
		}
		te.task.Status = model.TransferRunning
		te.task.UpdatedAt = time.Now()
		e.mu.Unlock()
		return res.action, nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

func (e *Engine) ResolveConflict(conflictID string, action model.ConflictAction, applyAll bool) error {
	e.mu.Lock()
	pc, ok := e.conflicts[conflictID]
	if !ok {
		e.mu.Unlock()
		return model.NewAppError("CONFLICT_NOT_FOUND", conflictID)
	}
	if applyAll {
		e.batchRules[pc.batchID] = action
	}
	targets := []chan conflictResolution{pc.ch}
	if applyAll {
		for id, other := range e.conflicts {
			if id != conflictID && other.batchID == pc.batchID {
				targets = append(targets, other.ch)
			}
		}
	}
	e.mu.Unlock()

	res := conflictResolution{action: action, applyAll: applyAll}
	for _, ch := range targets {
		select {
		case ch <- res:
		default:
		}
	}
	return nil
}

func nextRenamedRemotePath(ctx context.Context, client protocol.Client, remotePath string) string {
	dir := path.Dir(remotePath)
	base := path.Base(remotePath)
	ext := path.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	for i := 1; i <= 999; i++ {
		candidate := path.Join(dir, fmt.Sprintf("%s (%d)%s", stem, i, ext))
		if _, err := client.Stat(ctx, candidate); err != nil {
			return candidate
		}
	}
	return path.Join(dir, fmt.Sprintf("%s (%d)%s", stem, time.Now().Unix(), ext))
}

func nextRenamedLocalPath(localPath string) string {
	dir := filepath.Dir(localPath)
	base := filepath.Base(localPath)
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	for i := 1; i <= 999; i++ {
		candidate := filepath.Join(dir, fmt.Sprintf("%s (%d)%s", stem, i, ext))
		if _, err := os.Stat(candidate); errors.Is(err, os.ErrNotExist) {
			return candidate
		}
	}
	return filepath.Join(dir, fmt.Sprintf("%s (%d)%s", stem, time.Now().Unix(), ext))
}

func (e *Engine) doUpload(ctx context.Context, client protocol.Client, te *taskEntry) error {
	e.mu.Lock()
	localPath := te.task.LocalPath
	remotePath := te.task.RemotePath
	alreadyDone := te.task.TransferredBytes
	resuming := te.task.Retries > 0 || alreadyDone > 0
	e.mu.Unlock()

	srcInfo, err := os.Stat(localPath)
	if err != nil {
		return err
	}
	srcSize := srcInfo.Size()

	var offset int64
	if !resuming {
		if dstStat, statErr := client.Stat(ctx, remotePath); statErr == nil && !dstStat.IsDir {
			action, err := e.resolveConflictForTask(ctx, te,
				model.FileStatInfo{Name: srcInfo.Name(), Size: srcSize, ModTime: srcInfo.ModTime()},
				model.FileStatInfo{Name: dstStat.Name, Size: dstStat.Size, ModTime: dstStat.ModTime},
			)
			if err != nil {
				return err
			}
			switch action {
			case model.ConflictSkip:
				return errSkipped
			case model.ConflictOverwriteNewer:
				if !srcInfo.ModTime().After(dstStat.ModTime) {
					return errSkipped
				}
			case model.ConflictRename:
				remotePath = nextRenamedRemotePath(ctx, client, remotePath)
				e.mu.Lock()
				te.task.RemotePath = remotePath
				te.task.FileName = path.Base(remotePath)
				e.mu.Unlock()
			}
		}
	} else {
		if dstStat, statErr := client.Stat(ctx, remotePath); statErr == nil && dstStat.Size > 0 && dstStat.Size < srcSize {
			offset = dstStat.Size
		}
	}

	f, err := os.Open(localPath)
	if err != nil {
		return err
	}
	defer f.Close()
	if offset > 0 {
		if _, err := f.Seek(offset, io.SeekStart); err != nil {
			offset = 0
			_, _ = f.Seek(0, io.SeekStart)
		}
	}

	w, err := client.OpenWrite(ctx, remotePath, offset)
	if err != nil && offset > 0 {
		// Server may not support REST offset resume; fall back cleanly to writing from byte 0
		offset = 0
		_, _ = f.Seek(0, io.SeekStart)
		w, err = client.OpenWrite(ctx, remotePath, 0)
	}
	if err != nil {
		return err
	}

	err = e.copyWithProgress(ctx, te, w, f, offset, srcSize)
	closeErr := w.Close()
	if err != nil {
		return err
	}
	return closeErr
}

func (e *Engine) doDownload(ctx context.Context, client protocol.Client, te *taskEntry) error {
	e.mu.Lock()
	localPath := te.task.LocalPath
	remotePath := te.task.RemotePath
	alreadyDone := te.task.TransferredBytes
	resuming := te.task.Retries > 0 || alreadyDone > 0
	e.mu.Unlock()

	srcStat, err := client.Stat(ctx, remotePath)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(localPath), 0o755); err != nil {
		return err
	}

	var offset int64
	if dstInfo, statErr := os.Stat(localPath); statErr == nil && !dstInfo.IsDir() {
		if resuming && dstInfo.Size() > 0 && dstInfo.Size() < srcStat.Size {
			offset = dstInfo.Size()
		} else if !resuming {
			action, err := e.resolveConflictForTask(ctx, te,
				model.FileStatInfo{Name: srcStat.Name, Size: srcStat.Size, ModTime: srcStat.ModTime},
				model.FileStatInfo{Name: dstInfo.Name(), Size: dstInfo.Size(), ModTime: dstInfo.ModTime()},
			)
			if err != nil {
				return err
			}
			switch action {
			case model.ConflictSkip:
				return errSkipped
			case model.ConflictOverwriteNewer:
				if !srcStat.ModTime.After(dstInfo.ModTime()) {
					return errSkipped
				}
			case model.ConflictRename:
				localPath = nextRenamedLocalPath(localPath)
				e.mu.Lock()
				te.task.LocalPath = localPath
				te.task.FileName = filepath.Base(localPath)
				e.mu.Unlock()
			}
		}
	}

	r, err := client.OpenRead(ctx, remotePath, offset)
	if err != nil && offset > 0 {
		// Server may not support REST offset resume; fall back cleanly to reading from byte 0
		offset = 0
		r, err = client.OpenRead(ctx, remotePath, 0)
	}
	if err != nil {
		return err
	}
	defer r.Close()

	flags := os.O_CREATE | os.O_WRONLY
	if offset == 0 {
		flags |= os.O_TRUNC
	}
	f, err := os.OpenFile(localPath, flags, 0o644)
	if err != nil {
		return err
	}
	if offset > 0 {
		if _, err := f.Seek(offset, io.SeekStart); err != nil {
			_ = f.Close()
			return err
		}
	}

	err = e.copyWithProgress(ctx, te, f, r, offset, srcStat.Size)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	return closeErr
}

func (e *Engine) copyWithProgress(ctx context.Context, te *taskEntry, dst io.Writer, src io.Reader, offset, total int64) error {
	buf := make([]byte, 32*1024)
	transferred := offset
	lastSampleTime := time.Now()
	var bytesSinceSample int64

	e.mu.Lock()
	te.task.TotalBytes = total
	te.task.TransferredBytes = transferred
	e.dirty[te.task.ID] = true
	e.mu.Unlock()

	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, readErr := src.Read(buf)
		if n > 0 {
			written := 0
			for written < n {
				w, writeErr := dst.Write(buf[written:n])
				written += w
				if writeErr != nil {
					return writeErr
				}
			}
			transferred += int64(n)
			bytesSinceSample += int64(n)

			now := time.Now()
			elapsed := now.Sub(lastSampleTime).Seconds()
			var speed int64
			var eta int64
			if elapsed >= 0.2 {
				speed = int64(float64(bytesSinceSample) / elapsed)
				if speed > 0 && total > transferred {
					eta = (total - transferred) / speed
				}
				lastSampleTime = now
				bytesSinceSample = 0
			}

			e.mu.Lock()
			te.task.TransferredBytes = transferred
			if speed > 0 {
				te.task.SpeedBps = speed
				te.task.EtaSeconds = eta
			}
			te.task.UpdatedAt = now
			e.dirty[te.task.ID] = true
			e.mu.Unlock()
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				return nil
			}
			return readErr
		}
	}
}

func (e *Engine) PauseTask(taskID string) error {
	e.mu.Lock()
	te, ok := e.tasks[taskID]
	if !ok {
		e.mu.Unlock()
		return model.NewAppError("TASK_NOT_FOUND", taskID)
	}
	if te.task.Status == model.TransferCompleted || te.task.Status == model.TransferCanceled {
		e.mu.Unlock()
		return nil
	}
	te.paused = true
	te.task.Status = model.TransferPaused
	te.task.SpeedBps = 0
	te.task.UpdatedAt = time.Now()
	cancel := te.cancelFunc
	snap := te.task
	e.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	e.emitImmediate(snap)
	return nil
}

func (e *Engine) ResumeTask(taskID string) error {
	e.mu.Lock()
	te, ok := e.tasks[taskID]
	if !ok {
		e.mu.Unlock()
		return model.NewAppError("TASK_NOT_FOUND", taskID)
	}
	if te.task.Status != model.TransferPaused && te.task.Status != model.TransferFailed {
		e.mu.Unlock()
		return nil
	}
	te.paused = false
	te.canceled = false
	te.task.Status = model.TransferQueued
	te.task.Retries = 0
	te.task.Error = ""
	te.task.UpdatedAt = time.Now()
	e.dirty[taskID] = true
	e.mu.Unlock()

	e.startTaskWorker(te)
	return nil
}

func (e *Engine) RetryTask(taskID string) error {
	return e.ResumeTask(taskID)
}

func (e *Engine) CancelTask(taskID string) error {
	e.mu.Lock()
	te, ok := e.tasks[taskID]
	if !ok {
		e.mu.Unlock()
		return model.NewAppError("TASK_NOT_FOUND", taskID)
	}
	te.canceled = true
	te.paused = false
	te.task.Status = model.TransferCanceled
	te.task.SpeedBps = 0
	te.task.UpdatedAt = time.Now()
	cancel := te.cancelFunc
	snap := te.task
	e.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	e.emitImmediate(snap)
	return nil
}

func (e *Engine) PauseAll() {
	for _, tk := range e.ListTasks() {
		if tk.Status == model.TransferRunning || tk.Status == model.TransferQueued {
			_ = e.PauseTask(tk.ID)
		}
	}
}

func (e *Engine) ResumeAll() {
	for _, tk := range e.ListTasks() {
		if tk.Status == model.TransferPaused {
			_ = e.ResumeTask(tk.ID)
		}
	}
}

func (e *Engine) ClearFinished() {
	e.mu.Lock()
	newOrder := make([]string, 0, len(e.order))
	for _, id := range e.order {
		te, ok := e.tasks[id]
		if !ok {
			continue
		}
		if te.task.Status == model.TransferCompleted || te.task.Status == model.TransferCanceled {
			delete(e.tasks, id)
			delete(e.dirty, id)
			continue
		}
		newOrder = append(newOrder, id)
	}
	e.order = newOrder
	e.mu.Unlock()
}

func (e *Engine) ListTasks() []model.TransferTask {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]model.TransferTask, 0, len(e.order))
	for _, id := range e.order {
		if te, ok := e.tasks[id]; ok {
			out = append(out, te.task)
		}
	}
	return out
}

func (e *Engine) ActiveCount() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	n := 0
	for _, te := range e.tasks {
		switch te.task.Status {
		case model.TransferRunning, model.TransferQueued, model.TransferScanning, model.TransferConflict:
			n++
		}
	}
	return n
}
