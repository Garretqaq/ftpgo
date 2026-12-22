package updater

import (
	"errors"
	"fmt"
)

// Stable machine readable error codes shared by the Go backend, the UI, the
// updater process and the tests. The UI maps these codes to localized text, so
// they must never carry user facing wording and must stay stable across
// releases.
const (
	CodeDisabled                 = "UPDATE_DISABLED"
	CodeTrustRootMissing         = "UPDATE_TRUST_ROOT_MISSING"
	CodeNetworkUnavailable       = "UPDATE_NETWORK_UNAVAILABLE"
	CodeRateLimited              = "UPDATE_RATE_LIMITED"
	CodeManifestInvalid          = "UPDATE_MANIFEST_INVALID"
	CodeManifestSignatureInvalid = "UPDATE_MANIFEST_SIGNATURE_INVALID"
	CodeAssetNotFound            = "UPDATE_ASSET_NOT_FOUND"
	CodeAssetMismatch            = "UPDATE_ASSET_MISMATCH"
	CodeAssetHashMismatch        = "UPDATE_ASSET_HASH_MISMATCH"
	CodeResourceLimit            = "UPDATE_RESOURCE_LIMIT"
	CodeDiskSpaceInsufficient    = "UPDATE_DISK_SPACE_INSUFFICIENT"
	CodeInstallNotSupported      = "UPDATE_INSTALL_NOT_SUPPORTED"
	CodePermissionDenied         = "UPDATE_PERMISSION_DENIED"
	CodeTransactionLocked        = "UPDATE_TRANSACTION_LOCKED"
	CodeTransactionInvalid       = "UPDATE_TRANSACTION_INVALID"
	CodeHealthcheckTimeout       = "UPDATE_HEALTHCHECK_TIMEOUT"
	CodeRollbackFailed           = "UPDATE_ROLLBACK_FAILED"
	CodeManualIntervention       = "UPDATE_MANUAL_INTERVENTION"
	CodeVersionUnsupported       = "UPDATE_VERSION_UNSUPPORTED"
	CodeBusy                     = "UPDATE_BUSY"
	CodeCanceled                 = "UPDATE_CANCELED"
	CodeInternal                 = "UPDATE_INTERNAL"
)

// Error is the classified updater error. Its string form mirrors model.AppError
// ("[CODE] message") so the existing frontend i18n mapper can translate it
// without a second error format.
type Error struct {
	Code    string
	Message string
	cause   error
}

func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	if e.Message != "" {
		return fmt.Sprintf("[%s] %s", e.Code, e.Message)
	}
	return fmt.Sprintf("[%s]", e.Code)
}

func (e *Error) Unwrap() error { return e.cause }

// WithCause attaches an underlying error for errors.Is/errors.As inspection.
func (e *Error) WithCause(cause error) *Error {
	e.cause = cause
	return e
}

// NewError builds a classified updater error.
func NewError(code, message string) *Error {
	return &Error{Code: code, Message: message}
}

func newErrorf(code, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...)}
}

// CodeOf returns the stable code of an updater error, or CodeInternal for any
// other error value.
func CodeOf(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return CodeInternal
}

// IsCode reports whether err carries the given stable code.
func IsCode(err error, code string) bool { return CodeOf(err) == code }
