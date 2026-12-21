package protocol

import (
	"context"
	"errors"
	"io/fs"
	"net"

	"ftpgo/internal/model"
)

// classifyError maps common transport/filesystem failures onto the unified error
// sentinels so callers can use errors.Is instead of matching strings or protocol
// names. Already classified errors pass through unchanged.
func classifyError(err error) error {
	if err == nil {
		return nil
	}
	var appErr *model.AppError
	if errors.As(err, &appErr) {
		return err
	}
	switch {
	case errors.Is(err, context.Canceled):
		return err
	case errors.Is(err, context.DeadlineExceeded):
		return model.NewClassifiedError("REMOTE_TIMEOUT", "remote operation timed out", model.ErrTimeout)
	case errors.Is(err, fs.ErrNotExist):
		return model.NewClassifiedError("REMOTE_NOT_FOUND", "remote path does not exist", model.ErrNotFound)
	case errors.Is(err, fs.ErrPermission):
		return model.NewClassifiedError("REMOTE_PERMISSION_DENIED", "remote permission denied", model.ErrPermissionDenied)
	case errors.Is(err, fs.ErrExist):
		return model.NewClassifiedError("REMOTE_CONFLICT", "remote resource already exists", model.ErrConflict)
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return model.NewClassifiedError("REMOTE_TIMEOUT", "remote operation timed out", model.ErrTimeout)
	}
	return err
}
