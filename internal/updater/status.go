package updater

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Phase is the persisted lifecycle phase of the updater. It is the single source
// of truth for the UI: events only notify, they never own state (design Q98).
type Phase string

const (
	PhaseIdle            Phase = "idle"
	PhaseChecking        Phase = "checking"
	PhaseUpdateAvailable Phase = "update_available"
	PhaseUpToDate        Phase = "up_to_date"
	PhaseDownloading     Phase = "downloading"
	PhaseReadyToInstall  Phase = "ready_to_install"
	PhaseInstalling      Phase = "installing"
	PhaseInstalled       Phase = "installed"
	PhaseFailed          Phase = "failed"
	PhaseManualOnly      Phase = "manual_only"
	PhaseDisabled        Phase = "disabled"
	PhaseManualAttention Phase = "manual_intervention"
)

// DownloadState describes the progress of the update asset download.
type DownloadState string

const (
	DownloadIdle     DownloadState = "idle"
	DownloadRunning  DownloadState = "downloading"
	DownloadPaused   DownloadState = "paused"
	DownloadVerified DownloadState = "verified"
)

// DownloadProgress is the safe, UI-facing download progress.
type DownloadProgress struct {
	State           DownloadState `json:"state"`
	DownloadedBytes int64         `json:"downloadedBytes"`
	TotalBytes      int64         `json:"totalBytes"`
	Resumable       bool          `json:"resumable"`
}

// Status is what the UI receives and what survives restarts. It contains no
// tokens, private paths or credentials (design Q119).
type Status struct {
	Phase                Phase            `json:"phase"`
	Mode                 string           `json:"mode"`
	CurrentVersion       string           `json:"currentVersion"`
	TargetVersion        string           `json:"targetVersion,omitempty"`
	ReleaseNotesURL      string           `json:"releaseNotesUrl,omitempty"`
	ReleaseURL           string           `json:"releaseUrl,omitempty"`
	PublishedAt          string           `json:"publishedAt,omitempty"`
	InstallSupported     bool             `json:"installSupported"`
	InstallBlockedReason string           `json:"installBlockedReason,omitempty"`
	Ignored              bool             `json:"ignored"`
	Download             DownloadProgress `json:"download"`
	ErrorCode            string           `json:"errorCode,omitempty"`
	ErrorMessage         string           `json:"errorMessage,omitempty"`
	CheckedAt            string           `json:"checkedAt,omitempty"`
}

// StatusStore persists Status atomically under the update root.
type StatusStore struct {
	mu   sync.Mutex
	dir  string
	path string
}

// NewStatusStore creates the store rooted at <dataDir>/updates.
func NewStatusStore(root string) *StatusStore {
	return &StatusStore{dir: root, path: filepath.Join(root, "status.json")}
}

// Load returns the persisted status, or an empty status when none exists.
func (s *StatusStore) Load() (Status, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return Status{}, nil
	}
	if err != nil {
		return Status{}, err
	}
	var st Status
	if err := json.Unmarshal(data, &st); err != nil {
		// A corrupt status file must never block the app or wipe other settings.
		return Status{}, nil
	}
	return st, nil
}

// Save writes the status with owner-only permissions.
func (s *StatusStore) Save(st Status) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ensurePrivateDir(s.dir); err != nil {
		return err
	}
	return writeJSONAtomicPrivate(s.path, st)
}

// writeJSONAtomicPrivate writes v as JSON to path through a sibling temp file,
// with 0600 permissions and an atomic rename.
func writeJSONAtomicPrivate(path string, v any) error {
	dir := filepath.Dir(path)
	if err := ensurePrivateDir(dir); err != nil {
		return err
	}
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-status-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

// nowRFC3339 formats the current time for a Status field.
func nowRFC3339(now time.Time) string { return now.UTC().Format(time.RFC3339) }
