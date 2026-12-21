package model

import "errors"

// Unified protocol error sentinels. Callers must classify failures with errors.Is
// instead of comparing error strings or checking protocol names.
var (
	// ErrUnsupportedOperation reports that the current protocol adapter cannot
	// perform the requested operation at all.
	ErrUnsupportedOperation = errors.New("operation is not supported")
	// ErrAuthentication reports rejected credentials or a failed auth challenge.
	ErrAuthentication = errors.New("authentication failed")
	// ErrPermissionDenied reports that the remote server refused access.
	ErrPermissionDenied = errors.New("permission denied")
	// ErrNotFound reports a missing remote resource.
	ErrNotFound = errors.New("resource not found")
	// ErrConflict reports a name/resource conflict, including refused overwrites.
	ErrConflict = errors.New("resource conflict")
	// ErrLocked reports a remotely locked resource.
	ErrLocked = errors.New("resource locked")
	// ErrTimeout reports that the remote operation exceeded its deadline.
	ErrTimeout = errors.New("operation timed out")
	// ErrProtocol reports a malformed or unexpected protocol response.
	ErrProtocol = errors.New("protocol error")
)
