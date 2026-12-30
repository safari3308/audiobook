package storage

import (
	"errors"
	"fmt"
)

// Errors returned by every storage Driver. Callers inspect them with errors.Is.
var (
	// ErrNotFound reports that the requested object does not exist.
	ErrNotFound = errors.New("object not found")
	// ErrRefusedContent reports that uploaded content did not match the expected size or hash,
	// or that a Driver rejected malformed content parameters.
	ErrRefusedContent = errors.New("content refused")
	// ErrUnavailable reports that the storage could not be reached or failed transiently.
	ErrUnavailable = errors.New("storage unavailable")
	// ErrAccessDenied reports that the storage refused credentials or permissions.
	ErrAccessDenied = errors.New("access denied")
	// ErrInvalidRange reports that a requested byte range is malformed or outside the object.
	ErrInvalidRange = errors.New("invalid range")
	// ErrInvalidKey reports that an object key or listing prefix is not safe or well-formed.
	ErrInvalidKey = errors.New("invalid key")
)

// Standard steps reported by CheckError.
const (
	CheckStepConnect = "connect"
	CheckStepWrite   = "write"
	CheckStepRead    = "read"
	CheckStepDelete  = "delete"
)

// CheckError names the step of Driver.Check that failed.
// Its message never contains secrets or raw responses from another server.
type CheckError struct {
	Step string
	Err  error
}

func (e *CheckError) Error() string {
	return fmt.Sprintf("check failed at %s: %v", e.Step, e.Err)
}

func (e *CheckError) Unwrap() error { return e.Err }
