package store_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ftpgo/internal/model"
	"ftpgo/internal/store"
)

func TestSiteStore_SaveListDelete_LocalCredentialsFile(t *testing.T) {
	dir := t.TempDir()
	s := store.NewSiteStore(dir)

	grp, err := s.SaveGroup(model.SiteGroup{Name: "生产环境", SortOrder: 1})
	if err != nil {
		t.Fatalf("SaveGroup failed: %v", err)
	}
	if grp.ID == "" {
		t.Fatalf("expected non-empty group ID")
	}

	site, err := s.SaveSite(model.SiteConfig{
		GroupID:  grp.ID,
		Name:     "Prod Web",
		Color:    "#DC2626",
		EnvTag:   "prod",
		Protocol: model.ProtocolSFTP,
		Host:     "10.0.0.12",
		Port:     22,
		Username: "deploy",
		AuthType: model.AuthPassword,
	}, model.SiteSecrets{
		Password:   "super-secret-pass-987",
		Passphrase: "key-phrase-xyz",
	})
	if err != nil {
		t.Fatalf("SaveSite failed: %v", err)
	}
	if !site.HasPassword || !site.HasPassphrase {
		t.Fatalf("expected HasPassword and HasPassphrase true, got %+v", site)
	}

	// Verify raw JSON on disk never contains plaintext password or passphrase
	raw, err := os.ReadFile(filepath.Join(dir, "sites.json"))
	if err != nil {
		t.Fatalf("read sites.json failed: %v", err)
	}
	text := string(raw)
	if strings.Contains(text, "super-secret-pass-987") || strings.Contains(text, "key-phrase-xyz") {
		t.Fatalf("sites.json leaked plaintext secrets:\n%s", text)
	}

	// Verify secrets are retrievable across reloads from credentials.json
	sReloaded := store.NewSiteStore(dir)
	sec, err := sReloaded.LoadSecrets(site.ID)
	if err != nil {
		t.Fatalf("LoadSecrets failed: %v", err)
	}
	if sec.Password != "super-secret-pass-987" || sec.Passphrase != "key-phrase-xyz" {
		t.Fatalf("unexpected secrets from local credentials: %+v", sec)
	}

	// Clearing password when HasPassword=false removes stored password
	clearedSite := site
	clearedSite.HasPassword = false
	updatedSite, err := s.SaveSite(clearedSite, model.SiteSecrets{Password: ""})
	if err != nil {
		t.Fatalf("SaveSite clear password failed: %v", err)
	}
	if updatedSite.HasPassword || !updatedSite.HasPassphrase {
		t.Fatalf("expected HasPassword=false and HasPassphrase=true, got %+v", updatedSite)
	}
	secCleared, err := s.LoadSecrets(site.ID)
	if err != nil || secCleared.Password != "" || secCleared.Passphrase != "key-phrase-xyz" {
		t.Fatalf("unexpected secrets after clearing password: %+v err=%v", secCleared, err)
	}

	// List must return persisted group and site
	groups, sites, err := s.ListAll()
	if err != nil {
		t.Fatalf("ListAll failed: %v", err)
	}
	if len(groups) != 1 || len(sites) != 1 || sites[0].Name != "Prod Web" {
		t.Fatalf("unexpected list result: groups=%d sites=%+v", len(groups), sites)
	}

	// Delete site clears config and secrets
	if err := s.DeleteSite(site.ID); err != nil {
		t.Fatalf("DeleteSite failed: %v", err)
	}
	_, sitesAfter, err := s.ListAll()
	if err != nil {
		t.Fatalf("ListAll after delete failed: %v", err)
	}
	if len(sitesAfter) != 0 {
		t.Fatalf("expected 0 sites after delete, got %d", len(sitesAfter))
	}
	secAfter, err := s.LoadSecrets(site.ID)
	if err != nil {
		t.Fatalf("LoadSecrets after delete error: %v", err)
	}
	if secAfter.Password != "" || secAfter.Passphrase != "" {
		t.Fatalf("expected empty secrets after delete, got %+v", secAfter)
	}
}

func TestSiteStore_ExportRedacted_And_ImportNoOverwrite(t *testing.T) {
	dir1 := t.TempDir()
	s1 := store.NewSiteStore(dir1)

	grp, _ := s1.SaveGroup(model.SiteGroup{Name: "工作"})
	site, _ := s1.SaveSite(model.SiteConfig{
		GroupID:  grp.ID,
		Name:     "Staging FTP",
		Protocol: model.ProtocolFTP,
		Host:     "ftp.example.com",
		Port:     21,
		Username: "tester",
	}, model.SiteSecrets{Password: "never-export-me"})

	exportPath := filepath.Join(t.TempDir(), "backup.ftpgo.json")
	if err := s1.ExportSites([]string{site.ID}, exportPath); err != nil {
		t.Fatalf("ExportSites failed: %v", err)
	}
	raw, err := os.ReadFile(exportPath)
	if err != nil {
		t.Fatalf("read export file failed: %v", err)
	}
	if strings.Contains(string(raw), "never-export-me") {
		t.Fatalf("exported file leaked secret!")
	}

	// Import into s1 itself: must create a non-clobbering copy instead of overwriting existing site ID
	imported, err := s1.ImportSites(exportPath)
	if err != nil {
		t.Fatalf("ImportSites failed: %v", err)
	}
	if len(imported) != 1 || imported[0].ID == site.ID {
		t.Fatalf("expected newly assigned site ID on import conflict, got %+v (orig=%s)", imported, site.ID)
	}
	if imported[0].HasPassword || imported[0].HasPassphrase {
		t.Fatalf("imported site must clear HasPassword/HasPassphrase flags")
	}
	_, allSites, _ := s1.ListAll()
	if len(allSites) != 2 {
		t.Fatalf("expected 2 sites after import, got %d", len(allSites))
	}
}

func TestKnownHostsStore_TOFU(t *testing.T) {
	dir := t.TempDir()
	kh := store.NewKnownHostsStore(dir)

	status, err := kh.Check("10.0.0.5", 22, "ssh-ed25519", "SHA256:abc123")
	if err != nil {
		t.Fatalf("Check unknown failed: %v", err)
	}
	if status != model.HostKeyUnknown {
		t.Fatalf("expected HostKeyUnknown, got %s", status)
	}

	if err := kh.Trust("10.0.0.5", 22, "ssh-ed25519", "SHA256:abc123"); err != nil {
		t.Fatalf("Trust failed: %v", err)
	}

	status, err = kh.Check("10.0.0.5", 22, "ssh-ed25519", "SHA256:abc123")
	if err != nil || status != model.HostKeyMatch {
		t.Fatalf("expected HostKeyMatch, got %s err=%v", status, err)
	}

	status, err = kh.Check("10.0.0.5", 22, "ssh-ed25519", "SHA256:EVILKEY")
	if err != nil || status != model.HostKeyMismatch {
		t.Fatalf("expected HostKeyMismatch, got %s err=%v", status, err)
	}
}

func TestSettingsStore_DefaultsAndPersistence(t *testing.T) {
	dir := t.TempDir()
	ss := store.NewSettingsStore(dir)

	def, err := ss.Load()
	if err != nil {
		t.Fatalf("Load defaults failed: %v", err)
	}
	if def.Theme != "system" || def.Language != "zh-CN" || def.MaxConcurrency != 3 || def.KeepAliveSeconds != 30 || def.DefaultDownloadDir != "" {
		t.Fatalf("unexpected defaults: %+v", def)
	}

	def.Theme = "dark"
	def.Language = "en-US"
	def.MaxConcurrency = 5
	def.DefaultDownloadDir = "  /tmp/my-downloads  "
	def.WindowBounds = model.WindowBounds{Width: 1400, Height: 900, Saved: true}
	if err := ss.Save(def); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	reloaded, err := ss.Load()
	if err != nil {
		t.Fatalf("Reload failed: %v", err)
	}
	if reloaded.Theme != "dark" || reloaded.Language != "en-US" || reloaded.MaxConcurrency != 5 || reloaded.DefaultDownloadDir != "/tmp/my-downloads" || reloaded.WindowBounds.Width != 1400 {
		t.Fatalf("unexpected reloaded settings: %+v", reloaded)
	}
}

func TestSiteStore_WebDAVURLNormalization(t *testing.T) {
	dir := t.TempDir()
	s := store.NewSiteStore(dir)

	saved, err := s.SaveSite(model.SiteConfig{
		Name:      "Cloud DAV",
		Protocol:  model.ProtocolWebDAV,
		WebDAVURL: "  HTTPS://cloud.example.com/remote.php/dav/files/alice  ",
		Username:  "alice",
	}, model.SiteSecrets{Password: "dav-secret"})
	if err != nil {
		t.Fatalf("SaveSite failed: %v", err)
	}
	if saved.WebDAVURL != "https://cloud.example.com/remote.php/dav/files/alice/" {
		t.Fatalf("unexpected canonical URL: %q", saved.WebDAVURL)
	}
	if saved.Host != "cloud.example.com" || saved.Port != 443 {
		t.Fatalf("expected host/port derived from URL, got %s:%d", saved.Host, saved.Port)
	}
	if saved.FTPSMode != model.FTPSModeNone {
		t.Fatalf("expected FTPS mode cleared for WebDAV, got %q", saved.FTPSMode)
	}

	raw, err := os.ReadFile(filepath.Join(dir, "sites.json"))
	if err != nil {
		t.Fatalf("read sites.json: %v", err)
	}
	if strings.Contains(string(raw), "dav-secret") {
		t.Fatalf("sites.json must not contain the WebDAV password")
	}

	_, sites, err := s.ListAll()
	if err != nil || len(sites) != 1 {
		t.Fatalf("ListAll mismatch: %v %d", err, len(sites))
	}
	if sites[0].WebDAVURL == "" {
		t.Fatalf("expected WebDAVURL to round-trip through sites.json")
	}
}
