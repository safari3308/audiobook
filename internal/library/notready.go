package library

import (
	"errors"
	"fmt"
)

// Library lifecycle states reported by Hosting (spec 039, FR-12 and FR-13).
const (
	StateStarting    = "starting"
	StateNone        = "none"
	StateLocked      = "locked"
	StateUnreachable = "unreachable"
	StateReady       = "ready"
)

// ErrNotReady reports that Hosting cannot serve the Library right now.
var ErrNotReady = errors.New("library is not ready")

// NotReadyError describes a non-ready Library state with a stable API code.
type NotReadyError struct {
	State  string
	Reason string
}

func (e *NotReadyError) Error() string {
	if e.Reason != "" {
		return e.Reason
	}
	switch e.State {
	case StateStarting:
		return "the library is starting"
	case StateNone:
		return "no storage is configured yet"
	case StateLocked:
		return "the main storage is locked"
	case StateUnreachable:
		return "the main storage cannot be reached"
	default:
		return fmt.Sprintf("the library is not ready (%s)", e.State)
	}
}

// Code returns the machine-readable error code for HTTP 503 responses.
func (e *NotReadyError) Code() string {
	if e.State == "" {
		return "library_not_ready"
	}
	return "library_" + e.State
}

func (e *NotReadyError) Unwrap() error { return ErrNotReady }
