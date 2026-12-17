package service

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"ftpgo/internal/model"
)

type TransferService struct {
	app *AppContainer
}

func NewTransferService(app *AppContainer) *TransferService {
	return &TransferService{app: app}
}

func (t *TransferService) defaultConflict() model.ConflictAction {
	cfg, err := t.app.Settings.Load()
	if err != nil || cfg.DefaultConflictAction == "" {
		return model.ConflictAsk
	}
	return cfg.DefaultConflictAction
}

func (t *TransferService) EnqueueUpload(sessionID string, localPaths []string, remoteDir string) ([]model.TransferTask, error) {
	dial, err := t.app.Sessions.GetDialOptions(sessionID)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return t.app.Transfer.EnqueueUpload(ctx, dial, localPaths, remoteDir, t.defaultConflict())
}

func (t *TransferService) defaultDownloadDir() (string, error) {
	if cfg, err := t.app.Settings.Load(); err == nil {
		if custom := strings.TrimSpace(cfg.DefaultDownloadDir); custom != "" {
			dir := filepath.Clean(custom)
			if mkErr := os.MkdirAll(dir, 0o755); mkErr != nil {
				return "", mkErr
			}
			return dir, nil
		}
	}
	return DefaultDownloadsDir()
}

func (t *TransferService) EnqueueDownload(sessionID string, remotePaths []string, localDir string) ([]model.TransferTask, error) {
	if strings.TrimSpace(localDir) == "" {
		dir, err := t.defaultDownloadDir()
		if err != nil {
			return nil, err
		}
		localDir = dir
	}
	dial, err := t.app.Sessions.GetDialOptions(sessionID)
	if err != nil {
		return nil, err
	}
	task, err := t.app.Transfer.EnqueueDownloadAsync(dial, remotePaths, localDir, t.defaultConflict())
	if err != nil {
		return nil, err
	}
	return []model.TransferTask{*task}, nil
}

func (t *TransferService) PauseTask(taskID string) error  { return t.app.Transfer.PauseTask(taskID) }
func (t *TransferService) ResumeTask(taskID string) error { return t.app.Transfer.ResumeTask(taskID) }
func (t *TransferService) RetryTask(taskID string) error  { return t.app.Transfer.RetryTask(taskID) }
func (t *TransferService) CancelTask(taskID string) error { return t.app.Transfer.CancelTask(taskID) }
func (t *TransferService) PauseAll()                      { t.app.Transfer.PauseAll() }
func (t *TransferService) ResumeAll()                     { t.app.Transfer.ResumeAll() }
func (t *TransferService) ClearFinished()                 { t.app.Transfer.ClearFinished() }
func (t *TransferService) ListTasks() []model.TransferTask {
	return t.app.Transfer.ListTasks()
}

func (t *TransferService) ResolveConflict(conflictID string, action model.ConflictAction, applyAll bool) error {
	return t.app.Transfer.ResolveConflict(conflictID, action, applyAll)
}
