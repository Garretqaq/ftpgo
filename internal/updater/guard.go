package updater

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// Path safety helpers. Everything the updater touches is derived from a
// validated base directory plus a validated relative name; no code path accepts
// an absolute path from a caller, a manifest or a transaction file.

// TxIDPattern describes the only transaction IDs the updater accepts.
const txIDAlphabet = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_"

// ValidateTxID rejects anything that is not a plain identifier, so a command
// line argument can never become a path.
func ValidateTxID(id string) error {
	if len(id) == 0 || len(id) > 64 {
		return newErrorf(CodeTransactionInvalid, "transaction id has an invalid length")
	}
	for _, r := range id {
		if !strings.ContainsRune(txIDAlphabet, r) {
			return newErrorf(CodeTransactionInvalid, "transaction id contains an invalid character")
		}
	}
	if strings.Contains(id, "..") || strings.HasPrefix(id, "-") {
		return newErrorf(CodeTransactionInvalid, "transaction id is not a plain identifier")
	}
	return nil
}

func isSafeFileName(name string) bool {
	if name == "" || name == "." || name == ".." {
		return false
	}
	if len(name) > 255 {
		return false
	}
	if strings.ContainsAny(name, `/\`+"\x00") {
		return false
	}
	if filepath.IsAbs(name) {
		return false
	}
	return true
}

// IsWithin reports whether target is base itself or lives inside it, after
// resolving symlinks where the paths exist.
func IsWithin(base, target string) bool {
	b, err := filepath.Abs(base)
	if err != nil {
		return false
	}
	t, err := filepath.Abs(target)
	if err != nil {
		return false
	}
	return IsWithinResolved(canonicalizePath(b), canonicalizePath(t))
}

// IsWithinResolved compares two already canonicalised absolute paths.
func IsWithinResolved(b, t string) bool {
	rel, err := filepath.Rel(b, t)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// canonicalizePath resolves symlinks for the deepest existing ancestor of p and
// re-appends the part that does not exist yet. Without this, a path that is still
// to be created would be compared against a resolved base (for example /var vs
// /private/var on macOS) and look like an escape.
func canonicalizePath(p string) string {
	remainder := ""
	current := p
	for {
		if resolved, err := filepath.EvalSymlinks(current); err == nil {
			if remainder == "" {
				return resolved
			}
			return filepath.Join(resolved, remainder)
		}
		parent := filepath.Dir(current)
		if parent == current {
			if remainder == "" {
				return p
			}
			return filepath.Join(current, remainder)
		}
		remainder = filepath.Join(filepath.Base(current), remainder)
		current = parent
	}
}

// SafeJoin joins base with a validated relative name and refuses escapes.
func SafeJoin(base, name string) (string, error) {
	if !isSafeFileName(name) {
		return "", newErrorf(CodeTransactionInvalid, "unsafe file name %q", name)
	}
	joined := filepath.Join(base, name)
	if !IsWithin(base, joined) {
		return "", newErrorf(CodeTransactionInvalid, "path escapes its base directory")
	}
	return joined, nil
}

// DirWritable reports whether the current user may create entries in dir.
func DirWritable(dir string) bool {
	probe, err := os.CreateTemp(dir, ".ftpgo-write-probe-*")
	if err != nil {
		return false
	}
	name := probe.Name()
	_ = probe.Close()
	_ = os.Remove(name)
	return true
}

// ensurePrivateDir creates dir with owner-only permissions.
func ensurePrivateDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return os.Chmod(dir, 0o700)
}

// messageOf extracts the human readable part of an updater error.
func messageOf(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Message
	}
	return err.Error()
}

// asUpdaterError unwraps an updater error from err.
func asUpdaterError(err error) (*Error, bool) {
	var e *Error
	if errors.As(err, &e) {
		return e, true
	}
	return nil, false
}

// isContextError reports whether err came from a canceled or expired context.
func isContextError(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

// fileExists reports whether path exists and is a regular file.
func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}
