// Package storage defines the internal driver API shared by all Hosting Storage kinds (ADR-0015).
package storage

import (
	"context"
	"io"
	"strings"
	"time"
)

// CheckPrefix is the reserved prefix under which Driver.Check writes and deletes probe objects.
const CheckPrefix = "_check/"

// Object describes one object stored by a Driver.
type Object struct {
	Key  string
	Size int64
	// MD5 is the lowercase hex MD5 checksum without quotes. It may be empty if unknown.
	MD5          string
	LastModified time.Time
}

// Range selects an inclusive byte range [Start, End] for Driver.Open.
// A nil *Range opens the full object. End < 0 reads to the end of the object.
type Range struct {
	Start int64
	End   int64
}

// Resolve converts r into a starting offset and byte length for an object of the given total size.
// An End past size-1 is clamped to size-1.
func (r *Range) Resolve(size int64) (start, length int64, err error) {
	if r == nil {
		if size < 0 {
			return 0, 0, ErrInvalidRange
		}
		return 0, size, nil
	}
	if size < 0 || r.Start < 0 || r.Start >= size || (r.End >= 0 && r.End < r.Start) {
		return 0, 0, ErrInvalidRange
	}
	end := r.End
	if end < 0 || end >= size {
		end = size - 1
	}
	return r.Start, end - r.Start + 1, nil
}

// Driver is the uniform interface implemented by every Storage kind.
// Retry, slow-delete, and doubtful-delete policies stay in internal/library, not in drivers.
type Driver interface {
	// Kind returns the registered kind ID (for example, "s3" or "folder").
	Kind() string

	// List lists objects whose key starts with prefix, calling fn once per non-empty page.
	// If no object matches, fn is not called and List returns nil.
	// If fn returns an error, List stops and returns that error.
	// Returned keys are unique and start with prefix; callers must not assume a fixed page size.
	List(ctx context.Context, prefix string, fn func(page []Object) error) error

	// Open opens key for reading. When r is non-nil, only the requested byte range is read.
	// The returned Object describes the full object (Size is the total object size).
	// Missing keys return ErrNotFound; invalid or out-of-bounds ranges return ErrInvalidRange.
	Open(ctx context.Context, key string, r *Range) (io.ReadCloser, Object, error)

	// Put stores a small object atomically under key with contentType.
	// An empty contentType defaults to "application/octet-stream".
	Put(ctx context.Context, key string, data []byte, contentType string) error

	// PutStream reads exactly size bytes from r, checks that their SHA-256 matches sha256Hex
	// (64 lowercase hex characters), and stores the object atomically under key.
	// On mismatch or invalid size/hash, PutStream leaves any existing object at key untouched
	// and returns an error wrapping ErrRefusedContent.
	PutStream(ctx context.Context, key string, r io.Reader, size int64, sha256Hex, contentType string) (Object, error)

	// Delete removes key. Deleting a missing key returns nil.
	Delete(ctx context.Context, key string) error

	// Check verifies that the storage responds and that a small probe object can be written,
	// read back unchanged, and deleted. On failure it returns a *CheckError naming the step
	// without secrets or raw responses from another server.
	Check(ctx context.Context) error
}

// DirectUpload describes a direct upload URL returned by SignedURLs.PresignPut.
// Headers must be sent unchanged by the uploader.
type DirectUpload struct {
	URL     string
	Headers map[string]string
}

// SignedURLs is an optional interface implemented by drivers that support direct client uploads
// and downloads through short-lived presigned URLs (for example, S3-compatible storage).
type SignedURLs interface {
	// PresignPut returns a short-lived upload URL enforcing sha256Hex (64 lowercase hex characters)
	// and contentType.
	PresignPut(ctx context.Context, key string, ttl time.Duration, sha256Hex, contentType string) (DirectUpload, error)
	// PresignGet returns a short-lived download URL asking the storage to answer with contentType.
	PresignGet(ctx context.Context, key string, ttl time.Duration, contentType string) (string, error)
}

// FreeSpace is an optional interface implemented by drivers that know how many bytes remain
// available on the underlying storage (for example, local disk space for a folder Storage).
type FreeSpace interface {
	FreeBytes(ctx context.Context) (int64, error)
}

// ValidKey reports whether key is a safe, relative object key.
// Empty keys, leading/trailing slashes, backslashes, null bytes, empty segments,
// and "." / ".." segments are rejected.
func ValidKey(key string) bool {
	if key == "" || strings.HasPrefix(key, "/") || strings.HasSuffix(key, "/") {
		return false
	}
	if strings.ContainsAny(key, "\\\x00") {
		return false
	}
	for seg := range strings.SplitSeq(key, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return false
		}
	}
	return true
}

// ValidPrefix reports whether prefix is a safe, relative listing prefix.
// The empty prefix and a single trailing slash (such as "blobs/") are allowed.
func ValidPrefix(prefix string) bool {
	if prefix == "" {
		return true
	}
	return ValidKey(strings.TrimSuffix(prefix, "/"))
}

// ValidSHA256 reports whether s is a 64-character lowercase hexadecimal SHA-256 digest.
func ValidSHA256(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := range len(s) {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

// ListAll collects every object matching prefix using d.List.
func ListAll(ctx context.Context, d Driver, prefix string) ([]Object, error) {
	var out []Object
	err := d.List(ctx, prefix, func(page []Object) error {
		out = append(out, page...)
		return nil
	})
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		return nil, err
	}
	return out, nil
}
