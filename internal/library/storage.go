package library

import (
	"errors"
	"io"
)

// ErrUnsupported is returned by a backend for an operation it does not offer (for example Put on
// object storage, where uploads go straight to the bucket).
var ErrUnsupported = errors.New("not supported by this storage")

// Upload tells Studio where to PUT one file directly (object storage). Headers must be sent as given.
type Upload struct {
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers,omitempty"`
}

// Location is where a Listener's player fetches one file: a local path (the server streams it) or a
// short-lived presigned URL.
type Location struct {
	Path string
	URL  string
}

// Stats describes a backend for the status endpoint.
type Stats struct {
	Kind          string `json:"kind"`
	RequestsToday int    `json:"requestsToday"`
	RequestWarn   int    `json:"requestWarn"`
	Warning       bool   `json:"warning"`
}

// Storage is Hosting's Library backend. Backends differ in how they commit, so the interface works on
// whole Books, not single files.
type Storage interface {
	List() ([]Summary, error)
	Get(id string) (Info, error)
	// Plan says which files must be uploaded; backends with direct upload also return presigned PUTs.
	Plan(id string, files []File, overwrite bool) (PlanResult, error)
	// Put stages one file through Hosting (fs only).
	Put(id, path, sha string, body io.Reader) error
	Commit(id string, m Manifest, files []File, overwrite bool) (Summary, error)
	Delete(id string) error
	// Open reads one file of a published Book.
	Open(id, path string) (io.ReadCloser, error)
	// Locate says where a Listener fetches one file.
	Locate(id, path string) (Location, error)
	// GC removes files no Book references any more.
	GC() error
	Stats() Stats
}

var _ Storage = (*Store)(nil)
