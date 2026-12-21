package service

import (
	"context"
	"errors"
	"time"

	"ftpgo/internal/model"
	"ftpgo/internal/protocol"
)

type SiteBundle struct {
	Groups []model.SiteGroup  `json:"groups"`
	Sites  []model.SiteConfig `json:"sites"`
}

type SiteService struct {
	app *AppContainer
}

func NewSiteService(app *AppContainer) *SiteService {
	return &SiteService{app: app}
}

func (s *SiteService) ListSites() (SiteBundle, error) {
	groups, sites, err := s.app.Sites.ListAll()
	if err != nil {
		return SiteBundle{}, err
	}
	return SiteBundle{Groups: groups, Sites: sites}, nil
}

func (s *SiteService) SaveSite(site model.SiteConfig, secrets model.SiteSecrets) (model.SiteConfig, error) {
	if site.Protocol == model.ProtocolWebDAV {
		// Reject malformed WebDAV URLs at save time instead of on first connect.
		if _, err := model.NormalizeWebDAVURL(site.WebDAVURL); err != nil {
			code := "WEBDAV_URL_INVALID"
			if errors.Is(err, model.WebDAVURLRequiredError()) {
				code = "WEBDAV_URL_REQUIRED"
			}
			return model.SiteConfig{}, model.NewClassifiedError(code, err.Error(), model.ErrProtocol)
		}
		site = model.ApplyWebDAVURL(site)
	}
	return s.app.Sites.SaveSite(site, secrets)
}

func (s *SiteService) GetSiteSecrets(siteID string) (model.SiteSecrets, error) {
	return s.app.Sites.LoadSecrets(siteID)
}

func (s *SiteService) DeleteSite(id string) error {
	return s.app.Sites.DeleteSite(id)
}

func (s *SiteService) SaveGroup(group model.SiteGroup) (model.SiteGroup, error) {
	return s.app.Sites.SaveGroup(group)
}

func (s *SiteService) DeleteGroup(id string) error {
	return s.app.Sites.DeleteGroup(id)
}

func (s *SiteService) TestConnection(site model.SiteConfig, secrets model.SiteSecrets) error {
	site = model.ApplyWebDAVURL(site)
	// Load stored secrets if user didn't re-type them during edit test
	if site.ID != "" && secrets.Password == "" && secrets.Passphrase == "" {
		if stored, err := s.app.Sites.LoadSecrets(site.ID); err == nil {
			secrets = stored
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	client, err := protocol.DefaultFactory{}.NewClient(protocol.DialOptions{
		SessionID:   "test-" + site.ID,
		Site:        site,
		Secrets:     secrets,
		KnownHosts:  s.app.KnownHosts,
		HostKeyHook: s.app.Sessions,
	})
	if err != nil {
		return err
	}
	defer client.Close()

	if err := client.Connect(ctx); err != nil {
		return err
	}
	return client.Ping(ctx)
}

func (s *SiteService) ImportSites(filePath string) ([]model.SiteConfig, error) {
	return s.app.Sites.ImportSites(filePath)
}

func (s *SiteService) ExportSites(siteIDs []string, filePath string) error {
	return s.app.Sites.ExportSites(siteIDs, filePath)
}
