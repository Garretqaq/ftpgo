package updater

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeZip(t *testing.T, path string, entries map[string]string, symlinks map[string]string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("create zip: %v", err)
	}
	defer func() { _ = f.Close() }()
	zw := zip.NewWriter(f)
	for name, content := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("zip entry %s: %v", name, err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatalf("zip write %s: %v", name, err)
		}
	}
	for name, target := range symlinks {
		header := &zip.FileHeader{Name: name}
		header.SetMode(os.ModeSymlink | 0o777)
		w, err := zw.CreateHeader(header)
		if err != nil {
			t.Fatalf("zip symlink %s: %v", name, err)
		}
		if _, err := w.Write([]byte(target)); err != nil {
			t.Fatalf("zip symlink write %s: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}
}

func writeTarGz(t *testing.T, path string, entries map[string]string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("create tar: %v", err)
	}
	defer func() { _ = f.Close() }()
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	for name, content := range entries {
		header := &tar.Header{Name: name, Mode: 0o755, Size: int64(len(content)), Typeflag: tar.TypeReg}
		if strings.HasSuffix(name, "/") {
			header.Typeflag = tar.TypeDir
			header.Size = 0
		}
		if err := tw.WriteHeader(header); err != nil {
			t.Fatalf("tar header %s: %v", name, err)
		}
		if header.Typeflag == tar.TypeReg {
			if _, err := tw.Write([]byte(content)); err != nil {
				t.Fatalf("tar write %s: %v", name, err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("close tar: %v", err)
	}
	if err := gz.Close(); err != nil {
		t.Fatalf("close gzip: %v", err)
	}
}

func TestExtractZip(t *testing.T) {
	dir := t.TempDir()
	archive := filepath.Join(dir, "update.zip")
	writeZip(t, archive, map[string]string{
		"FtpGo.app/Contents/MacOS/ftpgo": "#!/bin/sh\n",
		"FtpGo.app/Contents/Info.plist":  "<plist/>",
	}, nil)
	dest := filepath.Join(dir, "out")
	if err := ExtractZip(archive, dest); err != nil {
		t.Fatalf("extract: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest, "FtpGo.app", "Contents", "Info.plist")); err != nil {
		t.Fatalf("expected the plist to be extracted: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest, "__MACOSX")); err == nil {
		t.Fatal("unexpected __MACOSX entry")
	}
}

func TestExtractZipRejectsTraversalAndLinks(t *testing.T) {
	cases := []struct {
		name     string
		entries  map[string]string
		symlinks map[string]string
	}{
		{"parent", map[string]string{"../escaped.txt": "x"}, nil},
		{"absolute", map[string]string{"/tmp/escaped.txt": "x"}, nil},
		{"symlink", map[string]string{"ok.txt": "x"}, map[string]string{"link": "/etc/passwd"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			archive := filepath.Join(dir, "update.zip")
			writeZip(t, archive, tc.entries, tc.symlinks)
			err := ExtractZip(archive, filepath.Join(dir, "out"))
			if err == nil || !IsCode(err, CodeAssetMismatch) {
				t.Fatalf("expected an unsafe archive error, got %v", err)
			}
			if _, statErr := os.Stat(filepath.Join(dir, "escaped.txt")); statErr == nil {
				t.Fatal("extraction escaped the staging directory")
			}
		})
	}
}

func TestExtractTarGz(t *testing.T) {
	dir := t.TempDir()
	archive := filepath.Join(dir, "update.tar.gz")
	writeTarGz(t, archive, map[string]string{
		"ftpgo/":          "",
		"ftpgo/ftpgo":     "#!/bin/sh\n",
		"ftpgo/resources": "data",
	})
	dest := filepath.Join(dir, "out")
	if err := ExtractTarGz(archive, dest); err != nil {
		t.Fatalf("extract: %v", err)
	}
	root, err := findSingleRoot(dest)
	if err != nil {
		t.Fatalf("root: %v", err)
	}
	if filepath.Base(root) != "ftpgo" {
		t.Fatalf("unexpected root %q", root)
	}
}

func TestExtractTarGzRejectsTraversal(t *testing.T) {
	dir := t.TempDir()
	archive := filepath.Join(dir, "update.tar.gz")
	writeTarGz(t, archive, map[string]string{"../escape.txt": "x"})
	if err := ExtractTarGz(archive, filepath.Join(dir, "out")); err == nil {
		t.Fatal("expected the traversal to be rejected")
	}
	if _, err := os.Stat(filepath.Join(dir, "escape.txt")); err == nil {
		t.Fatal("extraction escaped the staging directory")
	}
}

func TestExtractorLimits(t *testing.T) {
	dir := t.TempDir()
	ex := &extractor{dest: dir, limits: extractLimits{maxBytes: 8, maxEntries: 2, maxPathDepth: 2}}

	if _, err := ex.target("a/b/c/d"); err == nil || !IsCode(err, CodeResourceLimit) {
		t.Fatalf("expected a depth limit error, got %v", err)
	}
	if err := ex.writeFile(filepath.Join(dir, "a.txt"), 0o644, strings.NewReader("123456789")); err == nil || !IsCode(err, CodeResourceLimit) {
		t.Fatalf("expected a size limit error, got %v", err)
	}

	ex2 := &extractor{dest: dir, limits: defaultExtractLimits()}
	for i := 0; i < 2; i++ {
		if err := ex2.countEntry(); err != nil {
			t.Fatalf("entry %d: %v", i, err)
		}
	}
	ex2.limits.maxEntries = 2
	if err := ex2.countEntry(); err == nil || !IsCode(err, CodeResourceLimit) {
		t.Fatalf("expected an entry limit error, got %v", err)
	}
}

func TestFindSingleRoot(t *testing.T) {
	dir := t.TempDir()
	if _, err := findSingleRoot(dir); err == nil {
		t.Fatal("an empty directory has no single root")
	}
	if err := os.MkdirAll(filepath.Join(dir, "A.app"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	writeFile(t, filepath.Join(dir, ".DS_Store"), []byte("x"))
	root, err := findSingleRoot(dir)
	if err != nil {
		t.Fatalf("root: %v", err)
	}
	if filepath.Base(root) != "A.app" {
		t.Fatalf("unexpected root %q", root)
	}
	if err := os.MkdirAll(filepath.Join(dir, "extra"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if _, err := findSingleRoot(dir); err == nil {
		t.Fatal("two top-level entries must be rejected")
	}
}
