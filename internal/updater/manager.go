package updater

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"ftpgo/internal/version"
)

// ManagerOptions configures the app-side update domain.
type ManagerOptions struct {
	DataDir        string
	Mode           string
	CurrentVersion string
	GOOS           string
	GOARCH         string
	Keys           KeyRing
	Source         ReleaseSource
	Client         *http.Client
	Ops            PlatformOps
	// StartUpdater spawns the detached updater process for a transaction.
	StartUpdater func(ctx context.Context, txID string) error
	// OnStatus is called after every persisted status change.
	OnStatus func(Status)
	Now      func() time.Time
	// DevManifestPath is the local signed manifest a dev build may use.
	DevManifestPath string
	FreeSpace       func(dir string) (int64, error)
	// DownloadRoot overrides the download staging directory (tests).
	DownloadRoot string
}

// InstallPlan tells the UI whether the ready update can be installed in place.
type InstallPlan struct {
	Supported     bool   `json:"supported"`
	Mode          string `json:"mode"`
	ReasonCode    string `json:"reasonCode,omitempty"`
	Reason        string `json:"reason,omitempty"`
	TargetVersion string `json:"targetVersion"`
	targetPath    string
}

// Manager owns update state: checks, downloads, install hand-off and the
// persisted status the UI reads back after a restart.
type Manager struct {
	opts        ManagerOptions
	root        string
	downloadDir string

	statusStore *StatusStore
	txStore     *TransactionStore

	mu             sync.Mutex
	status         Status
	last           *CheckResult
	ignoredVersion string
	checkRunning   bool
	downloadCancel context.CancelFunc
	installRunning bool
	wg             sync.WaitGroup
}

// NewManager builds the update domain for a data directory.
func NewManager(opts ManagerOptions) *Manager {
	if opts.GOOS == "" {
		opts.GOOS = runtime.GOOS
	}
	if opts.GOARCH == "" {
		opts.GOARCH = runtime.GOARCH
	}
	if opts.Mode == "" {
		opts.Mode = version.Mode()
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Client == nil {
		opts.Client = NewGitHubHTTPClient()
	}
	if opts.Source == nil && opts.Mode != version.ModeDev {
		opts.Source = NewGitHubClient()
	}
	if opts.Ops == nil {
		opts.Ops = NewPlatformOps(opts.GOOS, OpsOptions{})
	}
	if opts.Keys == nil && opts.Mode != version.ModeDev {
		// Release and validation builds trust the compiled-in key set; only a dev
		// build may take a test key from the environment.
		if ring, err := ProductionKeyRing(); err == nil {
			opts.Keys = ring
		}
	}
	root := filepath.Join(opts.DataDir, "updates")
	downloadDir := opts.DownloadRoot
	if downloadDir == "" {
		downloadDir = filepath.Join(root, "download")
	}
	m := &Manager{
		opts:        opts,
		root:        root,
		downloadDir: downloadDir,
		statusStore: NewStatusStore(root),
		txStore:     NewTransactionStore(root),
	}
	if st, err := m.statusStore.Load(); err == nil {
		m.status = st
	}
	m.status.CurrentVersion = opts.CurrentVersion
	m.status.Mode = opts.Mode
	return m
}

// Root is the private update directory.
func (m *Manager) Root() string { return m.root }

// Snapshot returns the last persisted status.
func (m *Manager) Snapshot() Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.status
}

// SetIgnoredVersion records the version the user does not want to be notified
// about. It still updates Status.Ignored so the UI can explain the situation.
func (m *Manager) SetIgnoredVersion(v string) Status {
	m.mu.Lock()
	m.ignoredVersion = v
	if m.status.TargetVersion != "" {
		m.status.Ignored = v != "" && v == m.status.TargetVersion
	}
	status := m.status
	onStatus := m.opts.OnStatus
	m.mu.Unlock()
	if onStatus != nil {
		onStatus(status)
	}
	return status
}

// Check performs one update check and persists the outcome.
func (m *Manager) Check(ctx context.Context) (Status, error) {
	m.mu.Lock()
	if m.checkRunning {
		m.mu.Unlock()
		return m.Snapshot(), newErrorf(CodeBusy, "an update check is already running")
	}
	if m.downloadCancel != nil {
		// A running download owns the checked result; a concurrent check would
		// invalidate it half way through.
		m.mu.Unlock()
		return m.Snapshot(), newErrorf(CodeBusy, "an update download is in progress")
	}
	if m.installRunning {
		m.mu.Unlock()
		return m.Snapshot(), newErrorf(CodeBusy, "an update is already being installed")
	}
	m.checkRunning = true
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		m.checkRunning = false
		m.mu.Unlock()
	}()

	m.setStatus(func(st *Status) {
		st.Phase = PhaseChecking
		st.ErrorCode = ""
		st.ErrorMessage = ""
	})
	// A failed check must never leave a previous result installable.
	m.mu.Lock()
	m.last = nil
	m.mu.Unlock()

	keys, err := m.checkerKeys()
	if err != nil {
		return m.storeError(err)
	}
	checker := NewChecker(CheckerOptions{
		Source:          m.opts.Source,
		Keys:            keys,
		CurrentVersion:  m.opts.CurrentVersion,
		Mode:            m.opts.Mode,
		GOOS:            m.opts.GOOS,
		GOARCH:          m.opts.GOARCH,
		DevManifestPath: m.opts.DevManifestPath,
		Now:             m.opts.Now,
	})
	res, err := checker.Check(ctx)
	if err != nil {
		if IsCode(err, CodeCanceled) {
			return m.Snapshot(), err
		}
		return m.storeError(err)
	}
	m.mu.Lock()
	m.last = &res
	checkedAt := nowRFC3339(res.CheckedAt)
	m.mu.Unlock()

	if res.UpToDate {
		// A leftover download from an older check must not stay installable.
		_ = ClearDownload(m.downloadDir)
		status := m.setStatus(func(st *Status) {
			st.Phase = PhaseUpToDate
			st.TargetVersion = ""
			st.ReleaseNotesURL = ""
			st.ReleaseURL = ""
			st.PublishedAt = ""
			st.InstallSupported = false
			st.InstallBlockedReason = ""
			st.Ignored = false
			st.CheckedAt = checkedAt
			st.Download = DownloadProgress{State: DownloadIdle}
		})
		return status, nil
	}

	autoInstall := SupportsAutoInstall(res.Asset.InstallMode) && m.opts.Mode != version.ModeDev
	phase := PhaseUpdateAvailable
	blocked := ""
	if !autoInstall {
		phase = PhaseManualOnly
		if m.opts.Mode == version.ModeDev {
			blocked = CodeDisabled
		} else {
			blocked = CodeInstallNotSupported
		}
	}
	final := m.setStatus(func(st *Status) {
		st.Phase = phase
		st.TargetVersion = res.Manifest.Version
		st.ReleaseNotesURL = res.Manifest.ReleaseNotesURL
		st.ReleaseURL = res.Manifest.ReleaseURL
		st.PublishedAt = res.Manifest.PublishedAt
		st.InstallSupported = autoInstall
		st.InstallBlockedReason = blocked
		st.CheckedAt = checkedAt
		st.Download = DownloadProgress{State: DownloadIdle, TotalBytes: res.Asset.Size}
		st.Ignored = m.isIgnoredLocked(res.Manifest.Version)
	})
	return final, nil
}

// StartDownload begins a background download of the checked update. Repeating the
// call while a download runs is refused; the previous partial file is resumed.
func (m *Manager) StartDownload(ctx context.Context) error {
	m.mu.Lock()
	if m.downloadCancel != nil {
		m.mu.Unlock()
		return newErrorf(CodeBusy, "an update download is already running")
	}
	if m.checkRunning {
		m.mu.Unlock()
		return newErrorf(CodeBusy, "an update check is already running")
	}
	if m.installRunning {
		m.mu.Unlock()
		return newErrorf(CodeBusy, "an update is already being installed")
	}
	last := m.last
	ignored := m.ignoredVersion
	if last == nil || last.UpToDate {
		m.mu.Unlock()
		return newErrorf(CodeAssetNotFound, "there is no checked update to download")
	}
	if ignored != "" && ignored == last.Manifest.Version {
		m.mu.Unlock()
		return newErrorf(CodeDisabled, "this version is ignored")
	}
	if m.opts.Mode == version.ModeDev {
		m.mu.Unlock()
		return newErrorf(CodeDisabled, "development builds do not download official updates")
	}

	dlCtx, cancel := context.WithCancel(context.Background())
	m.downloadCancel = cancel
	m.status.Download = DownloadProgress{State: DownloadRunning, TotalBytes: last.Asset.Size, Resumable: true}
	m.status.Phase = PhaseDownloading
	status := m.status
	m.mu.Unlock()
	m.persistAndEmit(status)

	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		defer func() {
			m.mu.Lock()
			m.downloadCancel = nil
			m.mu.Unlock()
			cancel()
		}()
		m.download(dlCtx, last)
	}()
	return nil
}

func (m *Manager) download(ctx context.Context, res *CheckResult) {
	var lastEmit time.Time
	result, err := Download(ctx, DownloadRequest{
		Client:    m.opts.Client,
		Dir:       m.downloadDir,
		Asset:     res.Asset,
		FreeSpace: m.opts.FreeSpace,
		Progress: func(downloaded, total int64) {
			if time.Since(lastEmit) < 500*time.Millisecond && downloaded != total {
				return
			}
			lastEmit = time.Now()
			m.setStatus(func(st *Status) {
				st.Phase = PhaseDownloading
				st.Download = DownloadProgress{State: DownloadRunning, DownloadedBytes: downloaded, TotalBytes: total, Resumable: true}
			})
		},
	})
	if err != nil {
		if IsCode(err, CodeCanceled) {
			m.setStatus(func(st *Status) {
				st.Phase = PhaseUpdateAvailable
				st.Download.State = DownloadPaused
				st.Download.Resumable = true
			})
			return
		}
		m.storeError(err)
		return
	}
	plan, probeErr := m.ProbeInstall(ctx)
	if probeErr != nil {
		plan = InstallPlan{Supported: false, ReasonCode: CodeOf(probeErr), Reason: messageOf(probeErr), TargetVersion: res.Manifest.Version}
	}
	m.setStatus(func(st *Status) {
		st.Download = DownloadProgress{State: DownloadVerified, DownloadedBytes: result.Bytes, TotalBytes: res.Asset.Size, Resumable: true}
		st.InstallSupported = plan.Supported
		st.InstallBlockedReason = plan.ReasonCode
		if plan.Supported {
			st.Phase = PhaseReadyToInstall
		} else {
			st.Phase = PhaseManualOnly
		}
	})
}

// CancelDownload stops the running download but keeps the partial file.
func (m *Manager) CancelDownload() Status {
	m.mu.Lock()
	cancel := m.downloadCancel
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	return m.Snapshot()
}

// ClearDownload removes every downloaded byte for the current update.
func (m *Manager) ClearDownload() error {
	m.CancelDownload()
	m.wg.Wait()
	if err := ClearDownload(m.downloadDir); err != nil {
		return newErrorf(CodePermissionDenied, "cannot remove the downloaded update").WithCause(err)
	}
	m.setStatus(func(st *Status) {
		var totalBytes int64
		installSupported := false
		if m.last != nil && !m.last.UpToDate {
			totalBytes = m.last.Asset.Size
			installSupported = SupportsAutoInstall(m.last.Asset.InstallMode) && m.opts.Mode != version.ModeDev
		}
		st.Download = DownloadProgress{State: DownloadIdle, TotalBytes: totalBytes}
		if st.Phase == PhaseReadyToInstall || st.Phase == PhaseDownloading {
			st.Phase = PhaseUpdateAvailable
		}
		st.InstallSupported = installSupported
	})
	return nil
}

// ProbeInstall re-checks that this installation can be replaced in place. It is
// called right before the install button is enabled and again right before the
// updater starts (design Q102).
func (m *Manager) ProbeInstall(ctx context.Context) (InstallPlan, error) {
	m.mu.Lock()
	last := m.last
	m.mu.Unlock()
	if last == nil {
		return InstallPlan{}, newErrorf(CodeAssetNotFound, "no update has been checked yet")
	}
	plan := InstallPlan{TargetVersion: last.Manifest.Version, Mode: last.Asset.InstallMode}
	if m.opts.Mode == version.ModeDev {
		plan.Supported = false
		plan.ReasonCode = CodeDisabled
		plan.Reason = "development builds do not install updates"
		return plan, nil
	}
	if !SupportsAutoInstall(last.Asset.InstallMode) {
		plan.Supported = false
		plan.ReasonCode = CodeInstallNotSupported
		plan.Reason = "this package must be installed manually"
		return plan, nil
	}
	artifact := ""
	if candidate := filepath.Join(m.downloadDir, assetFinalName); fileExists(candidate) {
		artifact = candidate
	}
	cap, err := m.opts.Ops.Probe(ctx, last.Asset, artifact)
	if err != nil {
		return plan, err
	}
	plan.Supported = cap.Supported
	plan.Mode = cap.Mode
	plan.ReasonCode = cap.ReasonCode
	plan.Reason = cap.Reason
	plan.targetPath = cap.TargetPath
	return plan, nil
}

// StartInstall creates a protected transaction and hands it to the updater
// process. The app is expected to quit right after this returns successfully.
func (m *Manager) StartInstall(ctx context.Context) (string, error) {
	m.mu.Lock()
	if m.checkRunning {
		m.mu.Unlock()
		return "", newErrorf(CodeBusy, "an update check is already running")
	}
	if m.downloadCancel != nil {
		m.mu.Unlock()
		return "", newErrorf(CodeBusy, "an update download is in progress")
	}
	last := m.last
	if m.installRunning {
		m.mu.Unlock()
		return "", newErrorf(CodeBusy, "an update is already being installed")
	}
	m.installRunning = true
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		m.installRunning = false
		m.mu.Unlock()
	}()

	if last == nil || last.Manifest == nil {
		return "", newErrorf(CodeAssetNotFound, "no update has been checked yet")
	}
	plan, err := m.ProbeInstall(ctx)
	if err != nil {
		return "", err
	}
	if !plan.Supported {
		return "", newErrorf(CodeInstallNotSupported, "%s", plan.Reason)
	}
	if len(last.ManifestRaw) == 0 || len(last.ManifestSig) == 0 {
		return "", newErrorf(CodeManifestInvalid, "the verified manifest is no longer available; check again")
	}
	artifact := filepath.Join(m.downloadDir, assetFinalName)
	if err := m.verifyDownloadedArtifact(artifact, last.Asset); err != nil {
		return "", err
	}

	id, err := NewTransactionID()
	if err != nil {
		return "", err
	}
	token, err := NewToken()
	if err != nil {
		return "", err
	}
	dir, err := m.txStore.Dir(id)
	if err != nil {
		return "", err
	}
	tx := &Transaction{
		Schema:         TransactionSchema,
		ID:             id,
		Token:          token,
		State:          TxPrepared,
		CurrentVersion: m.opts.CurrentVersion,
		TargetVersion:  last.Manifest.Version,
		Asset:          last.Asset,
		TargetPath:     plan.targetPath,
		CallerPID:      os.Getpid(),
	}
	if err := StoreManifestArtifacts(dir, last.ManifestRaw, last.ManifestSig); err != nil {
		return "", err
	}
	if err := movePath(artifact, filepath.Join(dir, assetFinalName)); err != nil {
		return "", newErrorf(CodeInternal, "cannot stage the downloaded update").WithCause(err)
	}
	_ = ClearDownload(m.downloadDir)
	if err := m.txStore.Create(tx); err != nil {
		return "", err
	}
	m.setStatus(func(st *Status) {
		st.Phase = PhaseInstalling
	})
	if m.opts.StartUpdater == nil {
		err := newErrorf(CodeInternal, "no updater process is available in this build")
		_, _ = m.txStore.Update(id, func(t *Transaction) error {
			t.State = TxFailed
			t.ErrorCode = CodeOf(err)
			t.ErrorMessage = messageOf(err)
			return nil
		})
		_, _ = m.storeError(err)
		return id, err
	}
	if err := m.opts.StartUpdater(ctx, id); err != nil {
		_, _ = m.txStore.Update(id, func(t *Transaction) error {
			t.State = TxFailed
			t.ErrorCode = CodeOf(err)
			t.ErrorMessage = messageOf(err)
			return nil
		})
		_, _ = m.storeError(err)
		return id, err
	}
	return id, nil
}

func (m *Manager) verifyDownloadedArtifact(path string, asset Asset) error {
	info, err := os.Stat(path)
	if err != nil {
		return newErrorf(CodeAssetNotFound, "the downloaded update is missing").WithCause(err)
	}
	if info.Size() != asset.Size {
		return newErrorf(CodeAssetMismatch, "the downloaded update has the wrong size")
	}
	sum, err := fileSHA256(path)
	if err != nil {
		return newErrorf(CodeInternal, "the downloaded update cannot be verified").WithCause(err)
	}
	if sum != asset.SHA256 {
		return newErrorf(CodeAssetHashMismatch, "the downloaded update failed its SHA-256 check")
	}
	return nil
}

// MarkReady answers a pending update handshake and reconciles the persisted status
// with the running version. It must be called once the app's services and IPC are
// ready.
func (m *Manager) MarkReady(runningVersion string) error {
	answered, err := RespondToPendingHandshake(m.root, runningVersion)
	if err != nil {
		return err
	}
	m.mu.Lock()
	m.status.CurrentVersion = runningVersion
	m.mu.Unlock()
	if answered != "" {
		m.setStatus(func(st *Status) {
			st.Download = DownloadProgress{State: DownloadIdle}
			st.InstallSupported = false
			st.InstallBlockedReason = ""
			st.ErrorCode = ""
			st.ErrorMessage = ""
		})
	}
	return m.Reconcile(runningVersion)
}

// Reconcile aligns the persisted status with the current transaction and version.
func (m *Manager) Reconcile(runningVersion string) error {
	tx, err := m.txStore.Latest()
	if err != nil || tx == nil {
		return err
	}
	sameTarget := sameVersion(tx.TargetVersion, runningVersion)
	switch tx.State {
	case TxPendingHealth:
		if sameTarget {
			m.setStatus(func(st *Status) {
				st.Phase = PhaseInstalled
				st.TargetVersion = tx.TargetVersion
				st.Download = DownloadProgress{State: DownloadIdle}
			})
		}
	case TxInstalling, TxRollingBack:
		// The target version is demonstrably running, so a crash between the swap
		// and the health handshake is not a failure. Record it as healthy instead
		// of leaving the UI stuck on "installing" forever.
		if sameTarget {
			m.adoptRunningVersion(tx)
		}
	case TxHealthy:
		if sameTarget {
			m.setStatus(func(st *Status) {
				st.Phase = PhaseInstalled
				st.TargetVersion = tx.TargetVersion
			})
		}
	case TxRolledBack, TxFailed, TxManual:
		if versionAtLeast(runningVersion, tx.TargetVersion) {
			// A newer or matching version is already running (for example after a
			// manual upgrade), so stale failure state must not resurface.
			m.setStatus(func(st *Status) {
				if st.Phase == PhaseInstalling || st.Phase == PhaseFailed || st.Phase == PhaseManualAttention {
					if st.TargetVersion == "" || sameVersion(st.TargetVersion, tx.TargetVersion) {
						st.Phase = PhaseIdle
						st.TargetVersion = ""
						st.ErrorCode = ""
						st.ErrorMessage = ""
						st.Download = DownloadProgress{State: DownloadIdle}
					}
				}
			})
			return nil
		}
		m.setStatus(func(st *Status) {
			st.Phase = PhaseFailed
			st.ErrorCode = tx.ErrorCode
			st.ErrorMessage = tx.ErrorMessage
			if tx.State == TxManual {
				st.Phase = PhaseManualAttention
			}
		})
	}
	return nil
}

// adoptRunningVersion converts an interrupted install whose target version is
// already running into a healthy transaction.
func (m *Manager) adoptRunningVersion(tx *Transaction) {
	if m.txStore.Locked(tx.ID) {
		// The updater still owns the transaction; it will settle it itself.
		return
	}
	updated, err := m.txStore.Update(tx.ID, func(t *Transaction) error {
		t.State = TxHealthy
		t.ErrorCode = ""
		t.ErrorMessage = ""
		return nil
	})
	if err == nil && updated.BackupPath != "" {
		_ = removePath(updated.BackupPath)
	}
	m.setStatus(func(st *Status) {
		st.Phase = PhaseInstalled
		st.TargetVersion = tx.TargetVersion
		st.Download = DownloadProgress{State: DownloadIdle}
		st.ErrorCode = ""
		st.ErrorMessage = ""
	})
}

// Cleanup removes transaction directories that are no longer needed.
func (m *Manager) Cleanup() { _ = m.txStore.Cleanup(m.opts.Now()) }

// Close cancels background work; it does not touch files.
func (m *Manager) Close() {
	m.CancelDownload()
	m.wg.Wait()
}

// checkerKeys resolves the trust root a check may use. Release builds use the
// compiled-in keys only; development builds use the locally configured test key.
func (m *Manager) checkerKeys() (KeyRing, error) {
	if m.opts.Mode != version.ModeDev {
		if len(m.opts.Keys) == 0 {
			return nil, newErrorf(CodeTrustRootMissing, "this build has no update signing key and cannot verify updates")
		}
		return m.opts.Keys, nil
	}
	if strings.TrimSpace(m.opts.DevManifestPath) == "" {
		return nil, newErrorf(CodeDisabled, "development builds do not check the official update source")
	}
	ring, err := devKeyRing()
	if err != nil {
		return nil, err
	}
	if len(ring) == 0 {
		return nil, newErrorf(CodeTrustRootMissing, "set FTPGO_UPDATE_DEV_PUBKEY to verify a local test manifest")
	}
	return ring, nil
}

// setStatus mutates and persists the status, then notifies listeners.
func (m *Manager) setStatus(mutate func(*Status)) Status {
	m.mu.Lock()
	mutate(&m.status)
	status := m.status
	onStatus := m.opts.OnStatus
	m.mu.Unlock()
	m.persistAndEmitWith(status, onStatus)
	return status
}

func (m *Manager) persistAndEmit(status Status) {
	m.mu.Lock()
	onStatus := m.opts.OnStatus
	m.mu.Unlock()
	m.persistAndEmitWith(status, onStatus)
}

func (m *Manager) persistAndEmitWith(status Status, onStatus func(Status)) {
	_ = m.statusStore.Save(status)
	if onStatus != nil {
		onStatus(status)
	}
}

// storeError records a failed check or download and returns it.
func (m *Manager) storeError(err error) (Status, error) {
	if IsCode(err, CodeDisabled) || IsCode(err, CodeTrustRootMissing) {
		status := m.setStatus(func(st *Status) {
			st.Phase = PhaseDisabled
			st.ErrorCode = CodeOf(err)
			st.ErrorMessage = messageOf(err)
		})
		return status, err
	}
	status := m.setStatus(func(st *Status) {
		st.Phase = PhaseFailed
		st.ErrorCode = CodeOf(err)
		st.ErrorMessage = messageOf(err)
	})
	return status, err
}

func (m *Manager) isIgnoredLocked(v string) bool {
	return m.ignoredVersion != "" && m.ignoredVersion == v
}

// sameVersion compares two version strings, falling back to raw equality.
func sameVersion(a, b string) bool {
	if a == b {
		return true
	}
	av, aErr := ParseSemVer(a)
	bv, bErr := ParseSemVer(b)
	if aErr != nil || bErr != nil {
		return false
	}
	return av.Compare(bv) == 0
}

func versionAtLeast(running, target string) bool {
	if running == "" || target == "" {
		return false
	}
	rv, rErr := ParseSemVer(running)
	tv, tErr := ParseSemVer(target)
	if rErr != nil || tErr != nil {
		return running == target
	}
	return rv.Compare(tv) >= 0
}
