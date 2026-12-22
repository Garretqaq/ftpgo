package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"ftpgo/internal/version"
)

type spawnRecorder struct {
	ids []string
	err error
}

func newManagerFixture(t *testing.T, opts ...func(*ManagerOptions)) *ManagerFixture {
	t.Helper()
	payload := []byte("update-payload-bytes")
	sum := sha256.Sum256(payload)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
		_, _ = w.Write(payload)
	}))
	t.Cleanup(server.Close)

	ring, priv, keyID := testKeyPair(t)
	asset := testAsset()
	asset.DownloadURL = server.URL + "/" + asset.Name
	asset.Size = int64(len(payload))
	asset.SHA256 = hex.EncodeToString(sum[:])

	manifest := testManifest(keyID, "0.3.0")
	manifest.BaselineVersion = "0.2.0"
	manifest.Assets = []Asset{asset}
	rawManifest, rawSig := signedManifest(t, manifest, priv)

	release := Release{
		TagName:     "v0.3.0",
		PublishedAt: time.Date(2026, 2, 1, 12, 0, 0, 0, time.UTC),
		HTMLURL:     manifest.ReleaseURL,
		Assets: []ReleaseAsset{
			{ID: 1, Name: ManifestAssetName, Size: int64(len(rawManifest)), BrowserDownloadURL: asset.DownloadURL[:len(asset.DownloadURL)-len(asset.Name)] + ManifestAssetName},
			{ID: 2, Name: ManifestSigAssetName, Size: int64(len(rawSig)), BrowserDownloadURL: asset.DownloadURL[:len(asset.DownloadURL)-len(asset.Name)] + ManifestSigAssetName},
			{ID: asset.GitHubAssetID, Name: asset.Name, Size: asset.Size, BrowserDownloadURL: asset.DownloadURL},
		},
	}
	source := &fakeSource{releases: []Release{release}, blobs: map[int64][]byte{1: rawManifest, 2: rawSig}}

	dataDir := t.TempDir()
	root := filepath.Join(dataDir, "updates")
	ops := &fakeOps{root: root, answerHealth: true}
	recorder := &spawnRecorder{}

	managerOpts := ManagerOptions{
		DataDir:        dataDir,
		Mode:           version.ModeRelease,
		CurrentVersion: "0.2.0",
		GOOS:           "darwin",
		GOARCH:         "arm64",
		Keys:           ring,
		Source:         source,
		Ops:            ops,
		FreeSpace:      func(string) (int64, error) { return 1 << 40, nil },
		StartUpdater: func(ctx context.Context, txID string) error {
			recorder.ids = append(recorder.ids, txID)
			return recorder.err
		},
		Now: func() time.Time { return time.Date(2026, 2, 2, 0, 0, 0, 0, time.UTC) },
	}
	fixture := &ManagerFixture{recorder: recorder, asset: asset, manifest: manifest, payload: payload}
	managerOpts.OnStatus = func(st Status) { fixture.statuses = append(fixture.statuses, st) }
	for _, apply := range opts {
		apply(&managerOpts)
	}
	fixture.manager = NewManager(managerOpts)
	fixture.root = root
	fixture.ops = ops
	fixture.ring = ring
	fixture.priv = priv
	return fixture
}

// ManagerFixture wires everything a manager test needs.
type ManagerFixture struct {
	manager  *Manager
	root     string
	ops      *fakeOps
	ring     KeyRing
	priv     any
	asset    Asset
	manifest *Manifest
	payload  []byte
	recorder *spawnRecorder
	statuses []Status
}

func TestManagerCheckReportsAvailableUpdate(t *testing.T) {
	allowTestServer(t)
	fx := newManagerFixture(t)
	status, err := fx.manager.Check(context.Background())
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if status.Phase != PhaseUpdateAvailable {
		t.Fatalf("phase = %q, want update_available (%+v)", status.Phase, status)
	}
	if status.TargetVersion != "0.3.0" || !status.InstallSupported {
		t.Fatalf("unexpected status %+v", status)
	}
	if status.ReleaseNotesURL == "" || status.PublishedAt == "" {
		t.Fatalf("release metadata is missing: %+v", status)
	}
	if len(fx.statuses) == 0 {
		t.Fatal("status changes must be published")
	}
	// The status is persisted for the next app start.
	persisted, err := NewStatusStore(fx.root).Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if persisted.Phase != PhaseUpdateAvailable || persisted.TargetVersion != "0.3.0" {
		t.Fatalf("persisted status = %+v", persisted)
	}
}

func TestManagerCheckUpToDate(t *testing.T) {
	allowTestServer(t)
	fx := newManagerFixture(t, func(o *ManagerOptions) { o.CurrentVersion = "0.3.0" })
	status, err := fx.manager.Check(context.Background())
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if status.Phase != PhaseUpToDate {
		t.Fatalf("phase = %q", status.Phase)
	}
}

func TestManagerDevBuildRefusesChecks(t *testing.T) {
	fx := newManagerFixture(t, func(o *ManagerOptions) {
		o.Mode = version.ModeDev
		o.Source = nil
	})
	status, err := fx.manager.Check(context.Background())
	if err == nil || !IsCode(err, CodeDisabled) {
		t.Fatalf("expected a disabled error, got %v", err)
	}
	if status.Phase != PhaseDisabled || status.ErrorCode != CodeDisabled {
		t.Fatalf("unexpected status %+v", status)
	}
}

func TestManagerDownloadThenInstall(t *testing.T) {
	allowTestServer(t)
	fx := newManagerFixture(t)
	if _, err := fx.manager.Check(context.Background()); err != nil {
		t.Fatalf("check: %v", err)
	}
	if err := fx.manager.StartDownload(context.Background()); err != nil {
		t.Fatalf("download: %v", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		status := fx.manager.Snapshot()
		if status.Phase == PhaseReadyToInstall {
			break
		}
		if status.Phase == PhaseFailed {
			t.Fatalf("download failed: %+v", status)
		}
		if time.Now().After(deadline) {
			t.Fatalf("download did not finish, status %+v", status)
		}
		time.Sleep(10 * time.Millisecond)
	}

	plan, err := fx.manager.ProbeInstall(context.Background())
	if err != nil || !plan.Supported {
		t.Fatalf("probe: %+v %v", plan, err)
	}

	txID, err := fx.manager.StartInstall(context.Background())
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	if len(fx.recorder.ids) != 1 || fx.recorder.ids[0] != txID {
		t.Fatalf("updater was not spawned: %+v", fx.recorder.ids)
	}
	txStore := NewTransactionStore(fx.root)
	tx, err := txStore.Load(txID)
	if err != nil {
		t.Fatalf("load transaction: %v", err)
	}
	if tx.TargetVersion != "0.3.0" || tx.CurrentVersion != "0.2.0" {
		t.Fatalf("unexpected transaction %+v", tx)
	}
	if tx.Token == "" {
		t.Fatal("the transaction must carry a one-time token")
	}
	dir, _ := txStore.Dir(txID)
	for _, name := range []string{assetFinalName, manifestCopyName, manifestSigName, txFileName} {
		if !fileExists(filepath.Join(dir, name)) {
			t.Fatalf("%s is missing from the transaction", name)
		}
	}
	if fx.manager.Snapshot().Phase != PhaseInstalling {
		t.Fatalf("phase = %q", fx.manager.Snapshot().Phase)
	}
	// A second install of the same update is refused while one is in flight.
	if _, err := fx.manager.StartInstall(context.Background()); err == nil {
		t.Fatal("an install in progress must not start another updater")
	}
}

func TestManagerInstallRequiresVerifiedDownload(t *testing.T) {
	allowTestServer(t)
	fx := newManagerFixture(t)
	if _, err := fx.manager.Check(context.Background()); err != nil {
		t.Fatalf("check: %v", err)
	}
	if _, err := fx.manager.StartInstall(context.Background()); err == nil {
		t.Fatal("installing without a downloaded artifact must fail")
	}
}

func TestManagerIgnoreVersion(t *testing.T) {
	allowTestServer(t)
	fx := newManagerFixture(t)
	if _, err := fx.manager.Check(context.Background()); err != nil {
		t.Fatalf("check: %v", err)
	}
	status := fx.manager.SetIgnoredVersion("0.3.0")
	if !status.Ignored {
		t.Fatal("the version should be ignored")
	}
	status = fx.manager.SetIgnoredVersion("")
	if status.Ignored {
		t.Fatal("clearing the ignored version failed")
	}
}

func TestManagerReconcilesAfterRestart(t *testing.T) {
	allowTestServer(t)
	fx := newManagerFixture(t)
	txStore := NewTransactionStore(fx.root)
	id, _ := NewTransactionID()
	dir, _ := txStore.Dir(id)
	if err := WriteHandshakeRequest(dir, HandshakeRequest{TransactionID: id, TargetVersion: "0.3.0", Challenge: "chal"}); err != nil {
		t.Fatalf("write request: %v", err)
	}
	tx := &Transaction{
		ID:             id,
		Token:          "token",
		State:          TxPendingHealth,
		CurrentVersion: "0.2.0",
		TargetVersion:  "0.3.0",
		Asset:          fx.asset,
	}
	if err := txStore.Create(tx); err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := fx.manager.MarkReady("0.3.0"); err != nil {
		t.Fatalf("mark ready: %v", err)
	}
	status := fx.manager.Snapshot()
	if status.Phase != PhaseInstalled {
		t.Fatalf("phase = %q, want installed", status.Phase)
	}
	resp, err := ReadHandshakeResponse(dir)
	if err != nil || resp == nil {
		t.Fatalf("handshake was not answered: %v %v", resp, err)
	}
}

func TestManagerReconcileReportsRollback(t *testing.T) {
	allowTestServer(t)
	fx := newManagerFixture(t)
	txStore := NewTransactionStore(fx.root)
	id, _ := NewTransactionID()
	tx := &Transaction{
		ID:             id,
		Token:          "token",
		State:          TxRolledBack,
		CurrentVersion: "0.2.0",
		TargetVersion:  "0.3.0",
		ErrorCode:      CodeHealthcheckTimeout,
		Asset:          fx.asset,
	}
	if err := txStore.Create(tx); err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := fx.manager.Reconcile("0.2.0"); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	status := fx.manager.Snapshot()
	if status.Phase != PhaseFailed || status.ErrorCode != CodeHealthcheckTimeout {
		t.Fatalf("unexpected status %+v", status)
	}
}

func TestManagerClearDownload(t *testing.T) {
	allowTestServer(t)
	fx := newManagerFixture(t)
	if _, err := fx.manager.Check(context.Background()); err != nil {
		t.Fatalf("check: %v", err)
	}
	downloadDir := filepath.Join(fx.root, "download")
	if err := os.MkdirAll(downloadDir, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	writeFile(t, filepath.Join(downloadDir, assetPartName), []byte("partial"))
	if err := fx.manager.ClearDownload(); err != nil {
		t.Fatalf("clear: %v", err)
	}
	if fileExists(filepath.Join(downloadDir, assetPartName)) {
		t.Fatal("partial download was not removed")
	}
	st := fx.manager.Snapshot()
	if !st.InstallSupported {
		t.Fatalf("expected InstallSupported to stay true after clearing download, got %+v", st)
	}
	if st.Download.TotalBytes != fx.asset.Size {
		t.Fatalf("expected TotalBytes %d after clearing download, got %d", fx.asset.Size, st.Download.TotalBytes)
	}
}

func TestManagerProbeInstallReflectsPlatformSupport(t *testing.T) {
	allowTestServer(t)
	fx := newManagerFixture(t)
	fx.ops.capability = Capability{Supported: false, ReasonCode: CodeInstallNotSupported, Reason: "manual only"}
	if _, err := fx.manager.Check(context.Background()); err != nil {
		t.Fatalf("check: %v", err)
	}
	plan, err := fx.manager.ProbeInstall(context.Background())
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if plan.Supported || plan.ReasonCode != CodeInstallNotSupported {
		t.Fatalf("unexpected plan %+v", plan)
	}
}

func TestManagerSpawnFailureMarksTransactionFailed(t *testing.T) {
	allowTestServer(t)
	fx := newManagerFixture(t)
	fx.recorder.err = newErrorf(CodeInstallNotSupported, "no updater binary")
	if _, err := fx.manager.Check(context.Background()); err != nil {
		t.Fatalf("check: %v", err)
	}
	if err := fx.manager.StartDownload(context.Background()); err != nil {
		t.Fatalf("download: %v", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for fx.manager.Snapshot().Phase != PhaseReadyToInstall {
		if time.Now().After(deadline) {
			t.Fatalf("download did not finish: %+v", fx.manager.Snapshot())
		}
		time.Sleep(10 * time.Millisecond)
	}
	id, err := fx.manager.StartInstall(context.Background())
	if err == nil {
		t.Fatal("expected the spawn to fail")
	}
	tx, loadErr := NewTransactionStore(fx.root).Load(id)
	if loadErr != nil {
		t.Fatalf("load: %v", loadErr)
	}
	if tx.State != TxFailed || tx.ErrorCode != CodeInstallNotSupported {
		t.Fatalf("unexpected transaction %+v", tx)
	}
	if st := fx.manager.Snapshot(); st.Phase != PhaseFailed || st.ErrorCode != CodeInstallNotSupported {
		t.Fatalf("expected manager status to transition to failed, got %+v", st)
	}
}

func TestManagerAdoptsRunningVersionAfterInterruptedInstall(t *testing.T) {
	allowTestServer(t)
	fx := newManagerFixture(t)
	txStore := NewTransactionStore(fx.root)
	id, _ := NewTransactionID()
	dir, _ := txStore.Dir(id)
	backup := filepath.Join(dir, "backup")
	if err := os.MkdirAll(backup, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	tx := &Transaction{
		ID:             id,
		Token:          "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		State:          TxInstalling,
		CurrentVersion: "0.2.0",
		TargetVersion:  "0.3.0",
		BackupPath:     backup,
		Asset:          fx.asset,
	}
	if err := txStore.Create(tx); err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := fx.manager.Reconcile("0.3.0"); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if phase := fx.manager.Snapshot().Phase; phase != PhaseInstalled {
		t.Fatalf("phase = %q, want installed", phase)
	}
	reloaded, err := txStore.Load(id)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if reloaded.State != TxHealthy {
		t.Fatalf("state = %q, want healthy", reloaded.State)
	}
	if fileExists(backup) {
		t.Fatal("the backup should be removed once the new version runs")
	}
}

func TestManagerRefusesCheckWhileDownloading(t *testing.T) {
	allowTestServer(t)
	fx := newManagerFixture(t)
	if _, err := fx.manager.Check(context.Background()); err != nil {
		t.Fatalf("check: %v", err)
	}
	// Simulate an in-flight download without starting one.
	fx.manager.mu.Lock()
	fx.manager.downloadCancel = func() {}
	fx.manager.mu.Unlock()
	defer func() {
		fx.manager.mu.Lock()
		fx.manager.downloadCancel = nil
		fx.manager.mu.Unlock()
	}()
	if _, err := fx.manager.Check(context.Background()); err == nil || !IsCode(err, CodeBusy) {
		t.Fatalf("expected a busy error, got %v", err)
	}
}

func TestManagerReconcileIgnoresStaleFailureForOlderOrMatchingTarget(t *testing.T) {
	allowTestServer(t)
	fx := newManagerFixture(t)
	txStore := NewTransactionStore(fx.root)
	id, _ := NewTransactionID()
	tx := &Transaction{
		ID:             id,
		Token:          "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		State:          TxFailed,
		CurrentVersion: "0.2.0",
		TargetVersion:  "0.3.0",
		ErrorCode:      CodeInternal,
		ErrorMessage:   "boom",
		Asset:          fx.asset,
	}
	if err := txStore.Create(tx); err != nil {
		t.Fatalf("create: %v", err)
	}
	fx.manager.setStatus(func(st *Status) {
		st.Phase = PhaseFailed
		st.TargetVersion = "0.3.0"
		st.ErrorCode = CodeInternal
		st.ErrorMessage = "boom"
	})
	if err := fx.manager.Reconcile("0.3.0"); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	st := fx.manager.Snapshot()
	if st.Phase == PhaseFailed || st.ErrorCode != "" {
		t.Fatalf("stale failure should be cleared when running target version, got %+v", st)
	}
}
