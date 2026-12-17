package service_test

import (
	"os"
	"path/filepath"
	"testing"

	"ftpgo/internal/service"
)

func TestLocalFSService_GetDownloadsDir(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)

	svc := service.NewLocalFSService()
	got, err := svc.GetDownloadsDir()
	if err != nil {
		t.Fatalf("GetDownloadsDir failed: %v", err)
	}

	want := filepath.Join(tmp, "Downloads")
	if got != want {
		t.Fatalf("expected %q, got %q", want, got)
	}

	info, err := os.Stat(got)
	if err != nil || !info.IsDir() {
		t.Fatalf("expected created directory %q, stat err=%v", got, err)
	}

	// Calling again when Downloads already exists returns the same path
	got2, err := svc.GetDownloadsDir()
	if err != nil || got2 != want {
		t.Fatalf("expected %q on second call, got %q err=%v", want, got2, err)
	}
}
