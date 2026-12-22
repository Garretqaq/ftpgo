package service

import (
	"context"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"ftpgo/internal/model"
	"ftpgo/internal/store"
	"ftpgo/internal/updater"

	"github.com/egoist/mygo"
)

// UpdateNotifyPayload tells the UI that a specific version is worth surfacing
// once per app run (design Q120).
type UpdateNotifyPayload struct {
	Version         string `json:"version"`
	ReleaseNotesURL string `json:"releaseNotesUrl"`
	ReleaseURL      string `json:"releaseUrl"`
}

const (
	initialCheckDelay    = 5 * time.Second
	disabledPollInterval = time.Minute
)

// UpdateService is the thin IPC facade over the updater domain. It exposes only
// stable, path-free data to the frontend (design Q94, Q119).
type UpdateService struct {
	app *AppContainer

	mu          sync.Mutex
	notified    map[string]bool
	checking    bool
	stopCh      chan struct{}
	schedCancel context.CancelFunc
	stopOnce    sync.Once
	schedWG     sync.WaitGroup
	schedStart  bool
}

// NewUpdateService builds the facade for the MyGo binding layer.
func NewUpdateService(app *AppContainer) *UpdateService {
	return &UpdateService{app: app, notified: map[string]bool{}}
}

// GetUpdateStatus returns the persisted update status.
func (s *UpdateService) GetUpdateStatus() updater.Status {
	if s.app.Updates == nil {
		return updater.Status{Phase: updater.PhaseDisabled, ErrorCode: updater.CodeDisabled}
	}
	return s.app.Updates.Snapshot()
}

// CheckForUpdate starts an asynchronous check; the result arrives through the
// status event and GetUpdateStatus.
func (s *UpdateService) CheckForUpdate() updater.Status {
	if s.app.Updates == nil {
		return s.GetUpdateStatus()
	}
	s.mu.Lock()
	if s.checking {
		s.mu.Unlock()
		return s.app.Updates.Snapshot()
	}
	s.checking = true
	s.mu.Unlock()

	go func() {
		defer func() {
			s.mu.Lock()
			s.checking = false
			s.mu.Unlock()
		}()
		status, err := s.app.Updates.Check(context.Background())
		if err != nil {
			return
		}
		s.afterCheck(status)
	}()
	return s.app.Updates.Snapshot()
}

// afterCheck notifies the UI once per version and honours automatic download.
func (s *UpdateService) afterCheck(status updater.Status) {
	if status.Phase != updater.PhaseUpdateAvailable || status.Ignored {
		return
	}
	s.mu.Lock()
	already := s.notified[status.TargetVersion]
	if !already {
		s.notified[status.TargetVersion] = true
	}
	s.mu.Unlock()
	if !already {
		emitToWindow(s.app.Window(), EventUpdateNotify, UpdateNotifyPayload{
			Version:         status.TargetVersion,
			ReleaseNotesURL: status.ReleaseNotesURL,
			ReleaseURL:      status.ReleaseURL,
		})
	}
	cfg, err := s.app.Settings.Load()
	if err == nil && cfg.UpdateAutoDownload && status.InstallSupported {
		_ = s.app.Updates.StartDownload(context.Background())
	}
}

// StartUpdateDownload starts (or resumes) the update download.
func (s *UpdateService) StartUpdateDownload() (updater.Status, error) {
	if s.app.Updates == nil {
		return s.GetUpdateStatus(), updater.NewError(updater.CodeDisabled, "updates are disabled in this build")
	}
	if err := s.app.Updates.StartDownload(context.Background()); err != nil {
		return s.app.Updates.Snapshot(), err
	}
	return s.app.Updates.Snapshot(), nil
}

// CancelUpdateDownload stops the download but keeps the resumable partial file.
func (s *UpdateService) CancelUpdateDownload() updater.Status {
	if s.app.Updates == nil {
		return s.GetUpdateStatus()
	}
	return s.app.Updates.CancelDownload()
}

// ClearUpdateDownload removes downloaded bytes on explicit user request.
func (s *UpdateService) ClearUpdateDownload() (updater.Status, error) {
	if s.app.Updates == nil {
		return s.GetUpdateStatus(), updater.NewError(updater.CodeDisabled, "updates are disabled in this build")
	}
	if err := s.app.Updates.ClearDownload(); err != nil {
		return s.app.Updates.Snapshot(), err
	}
	return s.app.Updates.Snapshot(), nil
}

// PrepareUpdateInstall re-probes whether the ready update can be installed.
func (s *UpdateService) PrepareUpdateInstall() (updater.InstallPlan, error) {
	if s.app.Updates == nil {
		return updater.InstallPlan{Supported: false, ReasonCode: updater.CodeDisabled}, nil
	}
	return s.app.Updates.ProbeInstall(context.Background())
}

// InstallUpdate starts the updater process and then quits the app. The updater
// relaunches the new version, which finishes the health handshake on startup.
func (s *UpdateService) InstallUpdate() (string, error) {
	if s.app.Updates == nil {
		return "", updater.NewError(updater.CodeDisabled, "updates are disabled in this build")
	}
	id, err := s.app.Updates.StartInstall(context.Background())
	if err != nil {
		return id, err
	}
	s.app.markUpdating()
	go func() {
		// Give the IPC response time to reach the UI before quitting.
		time.Sleep(400 * time.Millisecond)
		mygo.App.Quit()
	}()
	return id, nil
}

// IgnoreUpdate stops proactive notifications for one version.
func (s *UpdateService) IgnoreUpdate(version string) (model.AppSettings, error) {
	cfg, err := s.app.Settings.Load()
	if err != nil {
		return model.AppSettings{}, err
	}
	cfg.UpdateIgnoredVersion = strings.TrimSpace(version)
	if err := s.app.Settings.Save(cfg); err != nil {
		return model.AppSettings{}, err
	}
	if s.app.Updates != nil {
		s.app.Updates.SetIgnoredVersion(cfg.UpdateIgnoredVersion)
	}
	return s.app.Settings.Load()
}

// ClearIgnoredUpdate re-enables notifications for all versions.
func (s *UpdateService) ClearIgnoredUpdate() (model.AppSettings, error) {
	return s.IgnoreUpdate("")
}

// OpenReleasePage opens the official release page in the system browser.
func (s *UpdateService) OpenReleasePage() error {
	target := "https://github.com/" + updater.RepositorySlug + "/releases/latest"
	st := s.GetUpdateStatus()
	if st.ReleaseURL != "" {
		target = st.ReleaseURL
	}
	if err := updater.ValidateReleasePageURL(target); err != nil {
		return updater.NewError(updater.CodeManifestInvalid, "release URL is not a trusted GitHub page").WithCause(err)
	}
	return openExternalURL(target)
}

// StartBackgroundChecks starts the app-level check scheduler. It is started once
// by the application lifecycle, never by a UI component (design Q95).
func (s *UpdateService) StartBackgroundChecks() {
	s.mu.Lock()
	if s.schedStart {
		s.mu.Unlock()
		return
	}
	s.schedStart = true
	s.stopCh = make(chan struct{})
	schedCtx, cancel := context.WithCancel(context.Background())
	s.schedCancel = cancel
	stop := s.stopCh
	s.mu.Unlock()

	s.schedWG.Add(1)
	go func() {
		defer s.schedWG.Done()
		delay := initialCheckDelay
		for {
			select {
			case <-stop:
				return
			case <-time.After(delay):
			}
			if s.app.Updates == nil {
				delay = disabledPollInterval
				continue
			}
			cfg, err := s.app.Settings.Load()
			if err != nil {
				delay = disabledPollInterval
				continue
			}
			if !cfg.UpdateCheckEnabled {
				delay = disabledPollInterval
				continue
			}
			status, err := s.app.Updates.Check(schedCtx)
			if err == nil {
				s.afterCheck(status)
			}
			delay = store.UpdateCheckIntervalDuration(cfg.UpdateCheckInterval)
		}
	}()
}

// StopBackgroundChecks stops the scheduler and cancels any running download.
func (s *UpdateService) StopBackgroundChecks() {
	s.mu.Lock()
	stop := s.stopCh
	cancel := s.schedCancel
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if stop != nil {
		s.stopOnce.Do(func() { close(stop) })
	}
	if s.app.Updates != nil {
		s.app.Updates.CancelDownload()
	}
	s.schedWG.Wait()
}

// openExternalURL opens a validated https URL with the platform handler.
func openExternalURL(target string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", target)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", target)
	default:
		cmd = exec.Command("xdg-open", target)
	}
	if err := cmd.Start(); err != nil {
		return updater.NewError(updater.CodeInternal, fmt.Sprintf("cannot open %s", target)).WithCause(err)
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
