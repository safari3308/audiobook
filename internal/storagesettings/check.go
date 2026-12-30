package storagesettings

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/safari3308/audiobook/internal/library"
	"github.com/safari3308/audiobook/internal/storage"
)

// CheckStepOwnership names the check step verifying that a Storage does not belong to another Library
// or to another Storage name (spec 039, FR-5 and FR-7).
const CheckStepOwnership = "ownership"

const (
	libraryKey   = "library.json"
	bookPrefix   = "books/"
	blobPrefix   = "blobs/"
	manifestName = "book.json"
)

// ExistingLibrary describes a Library already present in the first Storage (FR-14).
type ExistingLibrary struct {
	ID        string `json:"id,omitempty"`
	BookCount int    `json:"bookCount"`
}

// TakeOverRequiredError is returned when adding the first Storage detects an existing Library
// and the caller has not confirmed takeover yet (FR-14).
type TakeOverRequiredError struct {
	Existing ExistingLibrary
}

func (e *TakeOverRequiredError) Error() string {
	return fmt.Sprintf("this storage already holds a library with %d book(s); confirm takeover to use it", e.Existing.BookCount)
}

// CheckOptions controls ownership checks performed by CheckDriver.
type CheckOptions struct {
	// ExpectedStorage is "main" for the Main Storage or the Storage name for a further Storage.
	ExpectedStorage string
	// LibraryID is the current Library id (empty when checking the first Storage).
	LibraryID string
	// IsFirst reports that no Storage has been saved yet.
	IsFirst bool
	// IsUpdate reports that an existing Storage is being updated (for example, unlocking or rotating credentials).
	IsUpdate bool
	// AddressChanged enforces FR-7: the target must already carry this Library's id and Storage name.
	AddressChanged bool
}

type libraryMarker struct {
	ID      string `json:"id"`
	Storage string `json:"storage"`
}

// CheckDriver verifies reachability, write/read/delete probe, and Library ownership rules.
// Errors never contain secrets or raw responses from another server.
func CheckDriver(ctx context.Context, drv storage.Driver, opts CheckOptions) (*ExistingLibrary, error) {
	if err := drv.Check(ctx); err != nil {
		return nil, sanitizeCheckErr(err)
	}
	return checkOwnership(ctx, drv, opts)
}

func sanitizeCheckErr(err error) error {
	var ce *storage.CheckError
	if errors.As(err, &ce) {
		return &storage.CheckError{Step: ce.Step, Err: safeStorageErr(ce.Err)}
	}
	return &storage.CheckError{Step: storage.CheckStepConnect, Err: safeStorageErr(err)}
}

func safeStorageErr(err error) error {
	switch {
	case errors.Is(err, storage.ErrAccessDenied):
		return storage.ErrAccessDenied
	case errors.Is(err, storage.ErrNotFound):
		return storage.ErrNotFound
	case errors.Is(err, storage.ErrRefusedContent):
		return storage.ErrRefusedContent
	case errors.Is(err, storage.ErrInvalidKey):
		return storage.ErrInvalidKey
	case errors.Is(err, storage.ErrInvalidRange):
		return storage.ErrInvalidRange
	default:
		return storage.ErrUnavailable
	}
}

func checkOwnership(ctx context.Context, drv storage.Driver, opts CheckOptions) (*ExistingLibrary, error) {
	marker, found, err := readMarker(ctx, drv)
	if err != nil {
		return nil, &storage.CheckError{Step: CheckStepOwnership, Err: err}
	}

	if opts.AddressChanged {
		if opts.LibraryID == "" {
			return nil, &storage.CheckError{Step: CheckStepOwnership, Err: errors.New("this library has no library id to verify the new location")}
		}
		if !found {
			return nil, &storage.CheckError{Step: CheckStepOwnership, Err: errors.New("the new location does not carry this library's id and storage name")}
		}
		if marker.ID != opts.LibraryID {
			return nil, &storage.CheckError{Step: CheckStepOwnership, Err: errors.New("the new location belongs to another library")}
		}
		if marker.Storage != opts.ExpectedStorage {
			return nil, &storage.CheckError{Step: CheckStepOwnership, Err: fmt.Errorf("the new location is marked as storage %q, not %q", marker.Storage, opts.ExpectedStorage)}
		}
		return nil, nil
	}

	if opts.IsFirst {
		if found {
			if marker.Storage != library.MainStorageName() {
				return nil, &storage.CheckError{Step: CheckStepOwnership, Err: fmt.Errorf("this place belongs to storage %q, not the Main Storage", marker.Storage)}
			}
			count, err := countBooks(ctx, drv)
			if err != nil {
				return nil, &storage.CheckError{Step: CheckStepOwnership, Err: safeStorageErr(err)}
			}
			return &ExistingLibrary{ID: marker.ID, BookCount: count}, nil
		}
		count, err := countBooks(ctx, drv)
		if err != nil {
			return nil, &storage.CheckError{Step: CheckStepOwnership, Err: safeStorageErr(err)}
		}
		if count > 0 {
			return &ExistingLibrary{BookCount: count}, nil
		}
		hasBlobs, err := hasAnyObject(ctx, drv, blobPrefix)
		if err != nil {
			return nil, &storage.CheckError{Step: CheckStepOwnership, Err: safeStorageErr(err)}
		}
		if hasBlobs {
			return nil, &storage.CheckError{Step: CheckStepOwnership, Err: errors.New("this place holds files without a library id")}
		}
		return nil, nil
	}

	if found {
		if opts.LibraryID == "" && !opts.AddressChanged && (opts.ExpectedStorage == library.MainStorageName() || opts.IsUpdate) {
			if marker.Storage != opts.ExpectedStorage {
				return nil, &storage.CheckError{Step: CheckStepOwnership, Err: fmt.Errorf("this place is marked as storage %q, not %q", marker.Storage, opts.ExpectedStorage)}
			}
			return nil, nil
		}
		if opts.LibraryID == "" || marker.ID != opts.LibraryID {
			return nil, &storage.CheckError{Step: CheckStepOwnership, Err: errors.New("this place belongs to another library")}
		}
		if marker.Storage != opts.ExpectedStorage {
			return nil, &storage.CheckError{Step: CheckStepOwnership, Err: fmt.Errorf("this place is marked as storage %q, not %q", marker.Storage, opts.ExpectedStorage)}
		}
		return nil, nil
	}

	if opts.ExpectedStorage != library.MainStorageName() {
		hasBlobs, err := hasAnyObject(ctx, drv, blobPrefix)
		if err != nil {
			return nil, &storage.CheckError{Step: CheckStepOwnership, Err: safeStorageErr(err)}
		}
		if hasBlobs {
			return nil, &storage.CheckError{Step: CheckStepOwnership, Err: errors.New("this place holds files without a library id")}
		}
	}
	return nil, nil
}

func readMarker(ctx context.Context, drv storage.Driver) (marker libraryMarker, found bool, err error) {
	rc, _, err := drv.Open(ctx, libraryKey, nil)
	if errors.Is(err, storage.ErrNotFound) {
		return libraryMarker{}, false, nil
	}
	if err != nil {
		return libraryMarker{}, false, safeStorageErr(err)
	}
	defer rc.Close()
	data, err := io.ReadAll(io.LimitReader(rc, 1<<10))
	if err != nil {
		return libraryMarker{}, false, safeStorageErr(err)
	}
	if json.Unmarshal(data, &marker) != nil || marker.ID == "" || !storageNameRe.MatchString(marker.Storage) {
		return libraryMarker{}, false, errors.New("library.json does not hold a valid library id and storage name")
	}
	return marker, true, nil
}

func countBooks(ctx context.Context, drv storage.Driver) (int, error) {
	count := 0
	err := drv.List(ctx, bookPrefix, func(page []storage.Object) error {
		for _, o := range page {
			id, ok := strings.CutSuffix(strings.TrimPrefix(o.Key, bookPrefix), "/"+manifestName)
			if ok && library.ValidID(id) {
				count++
			}
		}
		return nil
	})
	return count, err
}

var errStopList = errors.New("stop")

func hasAnyObject(ctx context.Context, drv storage.Driver, prefix string) (bool, error) {
	found := false
	err := drv.List(ctx, prefix, func(page []storage.Object) error {
		if len(page) > 0 {
			found = true
			return errStopList
		}
		return nil
	})
	if errors.Is(err, errStopList) {
		return true, nil
	}
	return found, err
}
