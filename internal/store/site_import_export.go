package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"ftpgo/internal/model"

	"github.com/google/uuid"
)

type exportDocument struct {
	Format   string             `json:"format"`
	Version  int                `json:"version"`
	Exported time.Time          `json:"exportedAt"`
	Groups   []model.SiteGroup  `json:"groups"`
	Sites    []model.SiteConfig `json:"sites"`
}

func (s *SiteStore) ExportSites(siteIDs []string, outPath string) error {
	s.mu.RLock()
	doc, err := s.readDocLocked()
	s.mu.RUnlock()
	if err != nil {
		return err
	}

	selectedSet := make(map[string]bool)
	for _, id := range siteIDs {
		selectedSet[id] = true
	}

	exportSites := make([]model.SiteConfig, 0, len(doc.Sites))
	neededGroups := make(map[string]bool)
	for _, site := range doc.Sites {
		if len(siteIDs) > 0 && !selectedSet[site.ID] {
			continue
		}
		redacted := site
		redacted.CredentialRef = ""
		redacted.HasPassword = false
		redacted.HasPassphrase = false
		redacted.LastConnectedAt = nil
		exportSites = append(exportSites, redacted)
		if redacted.GroupID != "" {
			neededGroups[redacted.GroupID] = true
		}
	}

	exportGroups := make([]model.SiteGroup, 0, len(doc.Groups))
	for _, g := range doc.Groups {
		if len(siteIDs) == 0 || neededGroups[g.ID] {
			exportGroups = append(exportGroups, g)
		}
	}

	payload := exportDocument{
		Format:   "ftpgo-sites",
		Version:  sitesFileVersion,
		Exported: time.Now().UTC(),
		Groups:   exportGroups,
		Sites:    exportSites,
	}
	return writeJSONAtomic(outPath, payload)
}

func (s *SiteStore) ImportSites(inPath string) ([]model.SiteConfig, error) {
	raw, err := os.ReadFile(inPath)
	if err != nil {
		return nil, err
	}
	var payload exportDocument
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, err
	}
	if payload.Format != "" && payload.Format != "ftpgo-sites" {
		return nil, errors.New("unsupported import file format")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	doc, err := s.readDocLocked()
	if err != nil {
		return nil, err
	}

	existingGroupsByID := make(map[string]model.SiteGroup)
	existingGroupsByName := make(map[string]string)
	for _, g := range doc.Groups {
		existingGroupsByID[g.ID] = g
		existingGroupsByName[g.Name] = g.ID
	}

	groupIDMap := make(map[string]string)
	for _, g := range payload.Groups {
		if id, ok := existingGroupsByName[g.Name]; ok {
			groupIDMap[g.ID] = id
			continue
		}
		newID := g.ID
		if newID == "" {
			newID = uuid.NewString()
		} else if _, exists := existingGroupsByID[newID]; exists {
			newID = uuid.NewString()
		}
		ng := model.SiteGroup{ID: newID, Name: g.Name, SortOrder: g.SortOrder}
		doc.Groups = append(doc.Groups, ng)
		existingGroupsByID[ng.ID] = ng
		existingGroupsByName[ng.Name] = ng.ID
		groupIDMap[g.ID] = ng.ID
	}

	existingSiteIDs := make(map[string]bool)
	existingSiteNames := make(map[string]bool)
	for _, st := range doc.Sites {
		existingSiteIDs[st.ID] = true
		existingSiteNames[st.Name] = true
	}

	imported := make([]model.SiteConfig, 0, len(payload.Sites))
	for _, st := range payload.Sites {
		if st.ID == "" || existingSiteIDs[st.ID] {
			st.ID = uuid.NewString()
		}
		if existingSiteNames[st.Name] {
			st.Name = st.Name + " (imported)"
		}
		if st.GroupID != "" {
			if mapped, ok := groupIDMap[st.GroupID]; ok {
				st.GroupID = mapped
			} else {
				st.GroupID = ""
			}
		}
		st.HasPassword = false
		st.HasPassphrase = false
		st.LastConnectedAt = nil
		st = normalizeSiteDefaults(st)
		doc.Sites = append(doc.Sites, st)
		existingSiteIDs[st.ID] = true
		existingSiteNames[st.Name] = true
		imported = append(imported, st)
	}

	doc.Version = sitesFileVersion
	if err := writeJSONAtomic(filepath.Join(s.dir, "sites.json"), doc); err != nil {
		return nil, err
	}
	return imported, nil
}
