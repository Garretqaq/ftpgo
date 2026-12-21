package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"

	"ftpgo/internal/model"

	"github.com/google/uuid"
)

const sitesFileVersion = 1

type sitesDocument struct {
	Version int                `json:"version"`
	Groups  []model.SiteGroup  `json:"groups"`
	Sites   []model.SiteConfig `json:"sites"`
}

// SiteStore manages site groups, non-sensitive site configs, and local credentials storage.
type SiteStore struct {
	mu  sync.RWMutex
	dir string
}

func NewSiteStore(dir string) *SiteStore {
	return &SiteStore{dir: dir}
}

func DefaultDataDir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "FtpGo"), nil
}

func (s *SiteStore) filePath() string {
	return filepath.Join(s.dir, "sites.json")
}

func (s *SiteStore) credentialsPath() string {
	return filepath.Join(s.dir, "credentials.json")
}

func (s *SiteStore) readCredentialsLocked() (map[string]model.SiteSecrets, error) {
	data, err := os.ReadFile(s.credentialsPath())
	if errors.Is(err, os.ErrNotExist) {
		return map[string]model.SiteSecrets{}, nil
	}
	if err != nil {
		return nil, err
	}
	var creds map[string]model.SiteSecrets
	if err := json.Unmarshal(data, &creds); err != nil {
		return nil, err
	}
	if creds == nil {
		creds = map[string]model.SiteSecrets{}
	}
	return creds, nil
}

func (s *SiteStore) readDocLocked() (*sitesDocument, error) {
	data, err := os.ReadFile(s.filePath())
	if errors.Is(err, os.ErrNotExist) {
		return &sitesDocument{Version: sitesFileVersion, Groups: []model.SiteGroup{}, Sites: []model.SiteConfig{}}, nil
	}
	if err != nil {
		return nil, err
	}
	var doc sitesDocument
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	if doc.Groups == nil {
		doc.Groups = []model.SiteGroup{}
	}
	if doc.Sites == nil {
		doc.Sites = []model.SiteConfig{}
	}
	return &doc, nil
}

func (s *SiteStore) ListAll() ([]model.SiteGroup, []model.SiteConfig, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	doc, err := s.readDocLocked()
	if err != nil {
		return nil, nil, err
	}
	groups := make([]model.SiteGroup, len(doc.Groups))
	copy(groups, doc.Groups)
	sites := make([]model.SiteConfig, len(doc.Sites))
	copy(sites, doc.Sites)
	return groups, sites, nil
}

func (s *SiteStore) GetSite(id string) (model.SiteConfig, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	doc, err := s.readDocLocked()
	if err != nil {
		return model.SiteConfig{}, false, err
	}
	for _, site := range doc.Sites {
		if site.ID == id {
			return site, true, nil
		}
	}
	return model.SiteConfig{}, false, nil
}

func (s *SiteStore) SaveGroup(g model.SiteGroup) (model.SiteGroup, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, err := s.readDocLocked()
	if err != nil {
		return model.SiteGroup{}, err
	}
	if g.ID == "" {
		g.ID = uuid.NewString()
	}
	updated := false
	for i := range doc.Groups {
		if doc.Groups[i].ID == g.ID {
			doc.Groups[i] = g
			updated = true
			break
		}
	}
	if !updated {
		doc.Groups = append(doc.Groups, g)
	}
	doc.Version = sitesFileVersion
	if err := writeJSONAtomic(s.filePath(), doc); err != nil {
		return model.SiteGroup{}, err
	}
	return g, nil
}

func (s *SiteStore) DeleteGroup(groupID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, err := s.readDocLocked()
	if err != nil {
		return err
	}
	filtered := make([]model.SiteGroup, 0, len(doc.Groups))
	for _, g := range doc.Groups {
		if g.ID != groupID {
			filtered = append(filtered, g)
		}
	}
	for i := range doc.Sites {
		if doc.Sites[i].GroupID == groupID {
			doc.Sites[i].GroupID = ""
		}
	}
	doc.Groups = filtered
	return writeJSONAtomic(s.filePath(), doc)
}

func normalizeSiteDefaults(site model.SiteConfig) model.SiteConfig {
	if site.ID == "" {
		site.ID = uuid.NewString()
	}
	if site.Charset == "" {
		site.Charset = model.CharsetUTF8
	}
	if site.AuthType == "" {
		site.AuthType = model.AuthPassword
	}
	if site.Protocol == model.ProtocolFTPS && site.FTPSMode == "" {
		site.FTPSMode = model.FTPSModeExplicit
	}
	if site.Protocol == model.ProtocolFTP {
		site.FTPSMode = model.FTPSModeNone
	}
	if site.Protocol == model.ProtocolWebDAV {
		site = model.ApplyWebDAVURL(site)
	}
	if site.Port <= 0 {
		site.Port = model.DefaultPort(site.Protocol, site.FTPSMode)
	}
	if site.MaxConcurrency <= 0 {
		site.MaxConcurrency = 3
	}
	site.CredentialRef = "ftpgo:site:" + site.ID
	return site
}

func (s *SiteStore) SaveSite(site model.SiteConfig, secrets model.SiteSecrets) (model.SiteConfig, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, err := s.readDocLocked()
	if err != nil {
		return model.SiteConfig{}, err
	}
	site = normalizeSiteDefaults(site)

	creds, err := s.readCredentialsLocked()
	if err != nil {
		return model.SiteConfig{}, err
	}
	cur := creds[site.ID]
	if secrets.Password != "" {
		cur.Password = secrets.Password
		site.HasPassword = true
	} else if !site.HasPassword {
		cur.Password = ""
	}
	if secrets.Passphrase != "" {
		cur.Passphrase = secrets.Passphrase
		site.HasPassphrase = true
	} else if !site.HasPassphrase {
		cur.Passphrase = ""
	}
	if cur.Password == "" && cur.Passphrase == "" {
		delete(creds, site.ID)
	} else {
		creds[site.ID] = cur
	}
	if err := writeJSONAtomic(s.credentialsPath(), creds); err != nil {
		return model.SiteConfig{}, err
	}

	updated := false
	for i := range doc.Sites {
		if doc.Sites[i].ID == site.ID {
			if site.LastConnectedAt == nil {
				site.LastConnectedAt = doc.Sites[i].LastConnectedAt
			}
			doc.Sites[i] = site
			updated = true
			break
		}
	}
	if !updated {
		doc.Sites = append(doc.Sites, site)
	}
	doc.Version = sitesFileVersion
	if err := writeJSONAtomic(s.filePath(), doc); err != nil {
		return model.SiteConfig{}, err
	}
	return site, nil
}

func (s *SiteStore) MarkConnected(siteID string, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, err := s.readDocLocked()
	if err != nil {
		return err
	}
	for i := range doc.Sites {
		if doc.Sites[i].ID == siteID {
			t := at
			doc.Sites[i].LastConnectedAt = &t
			return writeJSONAtomic(s.filePath(), doc)
		}
	}
	return nil
}

func (s *SiteStore) DeleteSite(siteID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, err := s.readDocLocked()
	if err != nil {
		return err
	}
	filtered := make([]model.SiteConfig, 0, len(doc.Sites))
	for _, site := range doc.Sites {
		if site.ID != siteID {
			filtered = append(filtered, site)
		}
	}
	doc.Sites = filtered
	if creds, err := s.readCredentialsLocked(); err == nil {
		if _, ok := creds[siteID]; ok {
			delete(creds, siteID)
			if err := writeJSONAtomic(s.credentialsPath(), creds); err != nil {
				return err
			}
		}
	}
	return writeJSONAtomic(s.filePath(), doc)
}

func (s *SiteStore) LoadSecrets(siteID string) (model.SiteSecrets, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	creds, err := s.readCredentialsLocked()
	if err != nil {
		return model.SiteSecrets{}, err
	}
	return creds[siteID], nil
}
