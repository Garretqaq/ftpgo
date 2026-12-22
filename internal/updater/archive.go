package updater

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// Archive handling treats every update package as untrusted input: absolute
// paths, parent traversal, links, devices and decompression bombs are rejected
// before anything is written outside the staging directory (design Q72, Q80).

type extractLimits struct {
	maxBytes     int64
	maxEntries   int
	maxPathDepth int
}

func defaultExtractLimits() extractLimits {
	return extractLimits{maxBytes: MaxExtractedBytes, maxEntries: MaxExtractedEntries, maxPathDepth: MaxExtractedPathDepth}
}

type extractor struct {
	dest    string
	limits  extractLimits
	entries int
	written int64
}

func newExtractor(dest string) (*extractor, error) {
	if err := ensurePrivateDir(dest); err != nil {
		return nil, newErrorf(CodePermissionDenied, "cannot prepare the staging directory").WithCause(err)
	}
	return &extractor{dest: dest, limits: defaultExtractLimits()}, nil
}

// target resolves one archive entry name to a path inside dest.
func (e *extractor) target(name string) (string, error) {
	clean := strings.ReplaceAll(name, "\\", "/")
	if clean == "" || strings.HasPrefix(clean, "/") {
		return "", newErrorf(CodeAssetMismatch, "archive contains an absolute path")
	}
	if strings.Contains(clean, "\x00") {
		return "", newErrorf(CodeAssetMismatch, "archive contains a NUL byte")
	}
	for _, part := range strings.Split(clean, "/") {
		if part == ".." {
			return "", newErrorf(CodeAssetMismatch, "archive entry escapes the staging directory")
		}
	}
	clean = path.Clean(clean)
	if clean == "." || strings.HasPrefix(clean, "../") {
		return "", newErrorf(CodeAssetMismatch, "archive entry has an invalid path")
	}
	if depth := len(strings.Split(clean, "/")); depth > e.limits.maxPathDepth {
		return "", newErrorf(CodeResourceLimit, "archive entry is nested too deeply")
	}
	resolved := filepath.Join(e.dest, filepath.FromSlash(clean))
	if !IsWithin(e.dest, resolved) {
		return "", newErrorf(CodeAssetMismatch, "archive entry escapes the staging directory")
	}
	return resolved, nil
}

func (e *extractor) countEntry() error {
	e.entries++
	if e.entries > e.limits.maxEntries {
		return newErrorf(CodeResourceLimit, "archive contains too many entries")
	}
	return nil
}

func (e *extractor) writeFile(dest string, mode os.FileMode, r io.Reader) error {
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return newErrorf(CodePermissionDenied, "cannot create an archive directory").WithCause(err)
	}
	perm := os.FileMode(0o644)
	if mode&0o111 != 0 {
		perm = 0o755
	}
	f, err := os.OpenFile(dest, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, perm)
	if err != nil {
		return newErrorf(CodePermissionDenied, "cannot write an archive file").WithCause(err)
	}
	defer func() { _ = f.Close() }()
	remaining := e.limits.maxBytes - e.written
	if remaining <= 0 {
		return newErrorf(CodeResourceLimit, "archive expands beyond the size limit")
	}
	n, err := io.Copy(f, io.LimitReader(r, remaining+1))
	e.written += n
	if e.written > e.limits.maxBytes {
		return newErrorf(CodeResourceLimit, "archive expands beyond the size limit")
	}
	if err != nil {
		return newErrorf(CodeAssetMismatch, "archive entry is truncated").WithCause(err)
	}
	return nil
}

// ExtractZip extracts src into dest with all safety checks.
func ExtractZip(src, dest string) error {
	reader, err := zip.OpenReader(src)
	if err != nil {
		return newErrorf(CodeAssetMismatch, "update package is not a valid zip archive").WithCause(err)
	}
	defer func() { _ = reader.Close() }()
	ex, err := newExtractor(dest)
	if err != nil {
		return err
	}
	for _, file := range reader.File {
		if err := ex.countEntry(); err != nil {
			return err
		}
		if file.FileInfo().Mode()&os.ModeSymlink != 0 {
			return newErrorf(CodeAssetMismatch, "archive contains a symbolic link")
		}
		target, err := ex.target(file.Name)
		if err != nil {
			return err
		}
		if file.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return newErrorf(CodePermissionDenied, "cannot create an archive directory").WithCause(err)
			}
			continue
		}
		if !file.Mode().IsRegular() {
			return newErrorf(CodeAssetMismatch, "archive contains a non-regular file")
		}
		rc, err := file.Open()
		if err != nil {
			return newErrorf(CodeAssetMismatch, "archive entry cannot be read").WithCause(err)
		}
		writeErr := ex.writeFile(target, file.Mode(), rc)
		_ = rc.Close()
		if writeErr != nil {
			return writeErr
		}
	}
	return nil
}

// ExtractTarGz extracts src into dest with all safety checks.
func ExtractTarGz(src, dest string) error {
	f, err := os.Open(src)
	if err != nil {
		return newErrorf(CodeAssetMismatch, "update package cannot be opened").WithCause(err)
	}
	defer func() { _ = f.Close() }()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return newErrorf(CodeAssetMismatch, "update package is not a valid gzip stream").WithCause(err)
	}
	defer func() { _ = gz.Close() }()
	ex, err := newExtractor(dest)
	if err != nil {
		return err
	}
	tr := tar.NewReader(gz)
	for {
		header, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return newErrorf(CodeAssetMismatch, "update package is not a valid tar archive").WithCause(err)
		}
		if err := ex.countEntry(); err != nil {
			return err
		}
		switch header.Typeflag {
		case tar.TypeDir, tar.TypeReg:
		case tar.TypeXGlobalHeader, tar.TypeXHeader:
			continue
		default:
			return newErrorf(CodeAssetMismatch, "archive contains an unsupported entry type")
		}
		target, err := ex.target(header.Name)
		if err != nil {
			return err
		}
		if header.Typeflag == tar.TypeDir {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return newErrorf(CodePermissionDenied, "cannot create an archive directory").WithCause(err)
			}
			continue
		}
		if err := ex.writeFile(target, os.FileMode(header.Mode), tr); err != nil {
			return err
		}
	}
}

// findSingleRoot returns the only meaningful entry inside dir. Update packages
// must contain exactly one top-level item (an .app bundle or a portable folder).
func findSingleRoot(dir string) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", newErrorf(CodeAssetMismatch, "staging directory cannot be read").WithCause(err)
	}
	var names []string
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "__MACOSX") || entry.Name() == ".DS_Store" {
			continue
		}
		names = append(names, entry.Name())
	}
	if len(names) != 1 {
		return "", newErrorf(CodeAssetMismatch, "update package must contain exactly one top-level item, found %d", len(names))
	}
	return filepath.Join(dir, names[0]), nil
}

// verifyStagedBundle performs the platform-independent structural check.
func verifyStagedBundle(root string, requireDir bool) error {
	info, err := os.Stat(root)
	if err != nil {
		return newErrorf(CodeAssetMismatch, "staged update is missing").WithCause(err)
	}
	if requireDir && !info.IsDir() {
		return newErrorf(CodeAssetMismatch, "staged update is not a directory")
	}
	return nil
}
