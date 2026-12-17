package service_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ftpgo/internal/service"
)

func TestEditorService_ReadLocalPreview(t *testing.T) {
	dir := t.TempDir()
	svc := service.NewEditorService(&service.AppContainer{})

	// 1. UTF-8 text
	txtPath := filepath.Join(dir, "config.json")
	if err := os.WriteFile(txtPath, []byte(`{"port": 8080}`), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := svc.ReadLocalPreview(txtPath)
	if err != nil {
		t.Fatalf("ReadLocalPreview text failed: %v", err)
	}
	if res.Kind != "text" || res.FileName != "config.json" || res.Content != `{"port": 8080}` {
		t.Fatalf("unexpected text preview: %+v", res)
	}

	// 2. Empty file
	emptyPath := filepath.Join(dir, "empty.txt")
	if err := os.WriteFile(emptyPath, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	res, err = svc.ReadLocalPreview(emptyPath)
	if err != nil {
		t.Fatalf("ReadLocalPreview empty failed: %v", err)
	}
	if res.Kind != "text" || res.Content != "" {
		t.Fatalf("unexpected empty preview: %+v", res)
	}

	// 3. Image file
	imgPath := filepath.Join(dir, "icon.png")
	if err := os.WriteFile(imgPath, []byte{0x89, 0x50, 0x4e, 0x47}, 0o644); err != nil {
		t.Fatal(err)
	}
	res, err = svc.ReadLocalPreview(imgPath)
	if err != nil {
		t.Fatalf("ReadLocalPreview image failed: %v", err)
	}
	if res.Kind != "image" || !strings.HasPrefix(res.Content, "data:image/png;base64,") {
		t.Fatalf("unexpected image preview: %+v", res)
	}

	// 4. Binary file
	binPath := filepath.Join(dir, "data.bin")
	if err := os.WriteFile(binPath, []byte{0x00, 0x01, 0x02, 0xff}, 0o644); err != nil {
		t.Fatal(err)
	}
	res, err = svc.ReadLocalPreview(binPath)
	if err != nil {
		t.Fatalf("ReadLocalPreview binary failed: %v", err)
	}
	if res.Kind != "binary" {
		t.Fatalf("expected binary kind, got %+v", res)
	}

	// 5. Too large (> 2MB)
	bigPath := filepath.Join(dir, "big.log")
	if err := os.WriteFile(bigPath, bytes.Repeat([]byte("a"), 2*1024*1024+16), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err = svc.ReadLocalPreview(bigPath)
	if err != nil {
		t.Fatalf("ReadLocalPreview too_large failed: %v", err)
	}
	if res.Kind != "too_large" {
		t.Fatalf("expected too_large kind, got %+v", res)
	}
}

func TestEditorService_SaveLocalText_ConsecutiveSavesAndConflict(t *testing.T) {
	dir := t.TempDir()
	svc := service.NewEditorService(&service.AppContainer{})

	target := filepath.Join(dir, "script.sh")
	if err := os.WriteFile(target, []byte("echo v1\n"), 0o750); err != nil {
		t.Fatal(err)
	}

	prev, err := svc.ReadLocalPreview(target)
	if err != nil {
		t.Fatal(err)
	}

	// First save succeeds and returns updated modTime
	save1, err := svc.SaveLocalText(target, "echo v2\n", prev.ModTime, false)
	if err != nil {
		t.Fatalf("first SaveLocalText failed: %v", err)
	}
	if save1.Size != int64(len("echo v2\n")) || save1.ModTime.IsZero() {
		t.Fatalf("unexpected save1 result: %+v", save1)
	}

	// Preserve permissions
	st, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o750 {
		t.Fatalf("expected perm 0750 preserved, got %04o", st.Mode().Perm())
	}

	// Second consecutive save using returned modTime must not false-conflict
	save2, err := svc.SaveLocalText(target, "echo v3\n", save1.ModTime, false)
	if err != nil {
		t.Fatalf("second SaveLocalText failed: %v", err)
	}

	// Simulate external modification after save2
	future := save2.ModTime.Add(3 * time.Second)
	if err := os.WriteFile(target, []byte("external\n"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(target, future, future); err != nil {
		t.Fatal(err)
	}

	_, err = svc.SaveLocalText(target, "echo v4\n", save2.ModTime, false)
	if err == nil || !strings.Contains(err.Error(), "LOCAL_FILE_CHANGED") {
		t.Fatalf("expected LOCAL_FILE_CHANGED error, got %v", err)
	}

	// Force save overwrites external change
	if _, err := svc.SaveLocalText(target, "echo v4\n", save2.ModTime, true); err != nil {
		t.Fatalf("force SaveLocalText failed: %v", err)
	}
	got, err := os.ReadFile(target)
	if err != nil || string(got) != "echo v4\n" {
		t.Fatalf("unexpected file content after force save: %q err=%v", string(got), err)
	}
}
