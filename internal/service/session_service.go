package service

import (
	"context"
	"strconv"
	"time"

	"ftpgo/internal/model"
	"ftpgo/internal/session"
)

type SessionService struct {
	app *AppContainer
}

func NewSessionService(app *AppContainer) *SessionService {
	return &SessionService{app: app}
}

func (s *SessionService) Connect(siteID string, overrideSecrets model.SiteSecrets) (*session.SessionInfo, error) {
	site, ok, err := s.app.Sites.GetSite(siteID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, model.NewAppError("SITE_NOT_FOUND", siteID)
	}
	secrets := overrideSecrets
	if secrets.Password == "" && secrets.Passphrase == "" {
		loaded, err := s.app.Sites.LoadSecrets(siteID)
		if err != nil {
			return nil, err
		}
		secrets = loaded
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	info, err := s.app.Sessions.Connect(ctx, site, secrets)
	if err != nil {
		return nil, err
	}
	_ = s.app.Sites.MarkConnected(siteID, time.Now())
	return info, nil
}

func (s *SessionService) QuickConnect(site model.SiteConfig, secrets model.SiteSecrets) (*session.SessionInfo, error) {
	site = model.ApplyWebDAVURL(site)
	if site.Name == "" {
		site.Name = site.Host
	}
	if site.Port <= 0 {
		site.Port = model.DefaultPort(site.Protocol, site.FTPSMode)
	}
	if site.Charset == "" {
		site.Charset = model.CharsetUTF8
	}
	if site.AuthType == "" {
		site.AuthType = model.AuthPassword
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return s.app.Sessions.Connect(ctx, site, secrets)
}

func (s *SessionService) Disconnect(sessionID string) error {
	return s.app.Sessions.Disconnect(sessionID)
}

func (s *SessionService) Reconnect(sessionID string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return s.app.Sessions.Reconnect(ctx, sessionID)
}

func (s *SessionService) ListRemoteDir(sessionID, remotePath string) ([]model.Entry, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	return s.app.Sessions.List(ctx, sessionID, remotePath)
}

func (s *SessionService) QueryRemoteDir(query model.RemoteDirQuery) (model.RemoteDirPage, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	return s.app.Sessions.QueryDir(ctx, query)
}

func (s *SessionService) CancelRemoteList(sessionID string) error {
	return s.app.Sessions.CancelList(sessionID)
}

func (s *SessionService) InvalidateRemoteDir(sessionID, remotePath string) error {
	return s.app.Sessions.InvalidateDir(sessionID, remotePath)
}

func (s *SessionService) ResolveRemoteSelection(sessionID, remotePath, filter string, showHidden bool, excludePaths []string) ([]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	return s.app.Sessions.ResolveSelection(ctx, sessionID, remotePath, filter, showHidden, excludePaths)
}

func (s *SessionService) Mkdir(sessionID, remotePath string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return s.app.Sessions.Mkdir(ctx, sessionID, remotePath)
}

func (s *SessionService) CreateFile(sessionID, remotePath string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return s.app.Sessions.CreateEmptyFile(ctx, sessionID, remotePath)
}

func (s *SessionService) Rename(sessionID, oldPath, newPath string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return s.app.Sessions.Rename(ctx, sessionID, oldPath, newPath)
}

func (s *SessionService) Delete(sessionID string, paths []string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	for _, p := range paths {
		if err := s.app.Sessions.Remove(ctx, sessionID, p, true); err != nil {
			return err
		}
	}
	return nil
}

func (s *SessionService) Chmod(sessionID string, paths []string, octalMode string) error {
	parsed, err := strconv.ParseUint(octalMode, 8, 32)
	if err != nil {
		return model.NewAppError("INVALID_MODE", octalMode)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	for _, p := range paths {
		if err := s.app.Sessions.Chmod(ctx, sessionID, p, uint32(parsed)); err != nil {
			return err
		}
	}
	return nil
}

func (s *SessionService) RespondHostKey(promptID string, trust bool) error {
	return s.app.Sessions.RespondHostKey(promptID, trust)
}

// Capabilities reports the protocol-level capability declaration of a session so
// the UI can enable or hide features without branching on protocol names.
func (s *SessionService) Capabilities(sessionID string) (model.Capabilities, error) {
	return s.app.Sessions.Capabilities(sessionID)
}
