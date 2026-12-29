package library

import (
	"context"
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
	// Plan says which files must be uploaded; backends with direct upload also return presigned PUTs. storage
	// is the Audio Storage the publisher wishes for, or empty; a published Book keeps the one it has.
	Plan(id string, files []File, overwrite bool, storage string) (PlanResult, error)
	// Put stages one file through Hosting (fs only).
	Put(id, path, sha string, body io.Reader) error
	Commit(id string, m Manifest, files []File, overwrite bool, storage string) (Summary, error)
	Delete(id string) error
	// Open reads one file of a published Book.
	Open(id, path string) (io.ReadCloser, error)
	// Locate says where a Listener fetches one file.
	Locate(id, path string) (Location, error)
	// GC removes files no Book references any more, until ctx ends. It can take minutes.
	GC(ctx context.Context) error
	// GCRequested receives when there is something for GC to do before its daily run. Hosting listens and runs
	// GC; a storage never runs it by itself, so commands such as storage migrate leave nothing in the background.
	GCRequested() <-chan struct{}
	Stats() Stats
	// Storages lists where audio can go, for a publisher to choose from.
	Storages(ctx context.Context) []StorageState
	// Freeing is the part of AdminStorages that costs no storage request.
	Freeing() map[string]int64
	// Unread says that the Book's record could not be read at startup, so it is not known whether it is published.
	Unread(id string) bool
	// AdminStorages and AdminBooks are what the Admin page shows.
	AdminStorages(ctx context.Context) []AdminStorage
	AdminBooks() ([]AdminBook, error)
}

var _ Storage = (*Store)(nil)
