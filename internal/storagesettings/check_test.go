package storagesettings

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"

	"github.com/safari3308/audiobook/internal/storage"
)

type memDriver struct {
	mu       sync.Mutex
	objs     map[string][]byte
	checkErr error
}

func newMemDriver() *memDriver { return &memDriver{objs: map[string][]byte{}} }

func (d *memDriver) Kind() string { return "mem" }

func (d *memDriver) List(_ context.Context, prefix string, fn func([]storage.Object) error) error {
	d.mu.Lock()
	var page []storage.Object
	for k, v := range d.objs {
		if strings.HasPrefix(k, prefix) {
			page = append(page, storage.Object{Key: k, Size: int64(len(v))})
		}
	}
	d.mu.Unlock()
	if len(page) == 0 {
		return nil
	}
	return fn(page)
}

func (d *memDriver) Open(_ context.Context, key string, _ *storage.Range) (io.ReadCloser, storage.Object, error) {
	d.mu.Lock()
	data, ok := d.objs[key]
	d.mu.Unlock()
	if !ok {
		return nil, storage.Object{}, storage.ErrNotFound
	}
	cp := append([]byte(nil), data...)
	return io.NopCloser(bytes.NewReader(cp)), storage.Object{Key: key, Size: int64(len(cp))}, nil
}

func (d *memDriver) Put(_ context.Context, key string, data []byte, _ string) error {
	d.mu.Lock()
	d.objs[key] = append([]byte(nil), data...)
	d.mu.Unlock()
	return nil
}

func (d *memDriver) PutStream(_ context.Context, key string, r io.Reader, _ int64, _, _ string) (storage.Object, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return storage.Object{}, err
	}
	_ = d.Put(context.Background(), key, data, "")
	return storage.Object{Key: key, Size: int64(len(data))}, nil
}

func (d *memDriver) Delete(_ context.Context, key string) error {
	d.mu.Lock()
	delete(d.objs, key)
	d.mu.Unlock()
	return nil
}

func (d *memDriver) Check(context.Context) error { return d.checkErr }

func TestCheckDriverSanitizesErrorsAndSteps(t *testing.T) {
	d := newMemDriver()
	d.checkErr = &storage.CheckError{
		Step: storage.CheckStepWrite,
		Err:  errors.New("remote said SECRET_KEY_LEAKED <xml>body</xml>"),
	}
	_, err := CheckDriver(context.Background(), d, CheckOptions{ExpectedStorage: "main", IsFirst: true})
	var ce *storage.CheckError
	if !errors.As(err, &ce) || ce.Step != storage.CheckStepWrite {
		t.Fatalf("got %v, want CheckError at write", err)
	}
	if strings.Contains(err.Error(), "SECRET_KEY_LEAKED") || strings.Contains(err.Error(), "<xml>") {
		t.Fatalf("raw error leaked: %v", err)
	}

	d.checkErr = errors.New("raw connect error secret123")
	_, err = CheckDriver(context.Background(), d, CheckOptions{ExpectedStorage: "main", IsFirst: true})
	if !errors.As(err, &ce) || ce.Step != storage.CheckStepConnect || strings.Contains(err.Error(), "secret123") {
		t.Fatalf("connect error: %v", err)
	}
}

func TestCheckDriverOwnershipRules(t *testing.T) {
	ctx := context.Background()

	// Empty first Storage succeeds with nil ExistingLibrary.
	empty := newMemDriver()
	if ex, err := CheckDriver(ctx, empty, CheckOptions{ExpectedStorage: "main", IsFirst: true}); err != nil || ex != nil {
		t.Fatalf("empty first: ex=%+v err=%v", ex, err)
	}

	// First Storage with valid main library.json and 2 Books reports ExistingLibrary.
	existing := newMemDriver()
	existing.objs["library.json"] = []byte(`{"id":"lib1","storage":"main"}`)
	existing.objs["books/111111111111/book.json"] = []byte(`{}`)
	existing.objs["books/222222222222/book.json"] = []byte(`{}`)
	existing.objs["books/not-a-book/book.json"] = []byte(`{}`)
	ex, err := CheckDriver(ctx, existing, CheckOptions{ExpectedStorage: "main", IsFirst: true})
	if err != nil || ex == nil || ex.ID != "lib1" || ex.BookCount != 2 {
		t.Fatalf("existing first: ex=%+v err=%v", ex, err)
	}

	// First Storage holding a non-main marker is refused.
	notMain := newMemDriver()
	notMain.objs["library.json"] = []byte(`{"id":"lib1","storage":"nas"}`)
	if _, err := CheckDriver(ctx, notMain, CheckOptions{ExpectedStorage: "main", IsFirst: true}); err == nil || !strings.Contains(err.Error(), CheckStepOwnership) {
		t.Fatalf("non-main first: %v", err)
	}

	// First Storage without library.json but with blobs is refused.
	orphans := newMemDriver()
	orphans.objs["blobs/abc"] = []byte("x")
	if _, err := CheckDriver(ctx, orphans, CheckOptions{ExpectedStorage: "main", IsFirst: true}); err == nil || !strings.Contains(err.Error(), "without a library id") {
		t.Fatalf("blobs without id: %v", err)
	}

	// First Storage without library.json but with books/ reports ExistingLibrary.
	noMarker := newMemDriver()
	noMarker.objs["books/111111111111/book.json"] = []byte(`{}`)
	if ex, err := CheckDriver(ctx, noMarker, CheckOptions{ExpectedStorage: "main", IsFirst: true}); err != nil || ex == nil || ex.BookCount != 1 {
		t.Fatalf("books without marker: ex=%+v err=%v", ex, err)
	}

	// Further Storage belonging to another Library or wrong name refused.
	otherLib := newMemDriver()
	otherLib.objs["library.json"] = []byte(`{"id":"other","storage":"nas"}`)
	if _, err := CheckDriver(ctx, otherLib, CheckOptions{ExpectedStorage: "nas", LibraryID: "lib1"}); err == nil || !strings.Contains(err.Error(), "another library") {
		t.Fatalf("other lib: %v", err)
	}
	wrongName := newMemDriver()
	wrongName.objs["library.json"] = []byte(`{"id":"lib1","storage":"archive"}`)
	if _, err := CheckDriver(ctx, wrongName, CheckOptions{ExpectedStorage: "nas", LibraryID: "lib1"}); err == nil || !strings.Contains(err.Error(), "archive") {
		t.Fatalf("wrong name: %v", err)
	}
	noIDBlobs := newMemDriver()
	noIDBlobs.objs["blobs/abc"] = []byte("x")
	if _, err := CheckDriver(ctx, noIDBlobs, CheckOptions{ExpectedStorage: "nas", LibraryID: "lib1"}); err == nil || !strings.Contains(err.Error(), "without a library id") {
		t.Fatalf("further blobs no id: %v", err)
	}

	// Empty LibraryID must reject foreign markers on further Storages,
	// while allowing unlock/credential rotation on Main without changing address (B1).
	if _, err := CheckDriver(ctx, otherLib, CheckOptions{ExpectedStorage: "nas", LibraryID: ""}); err == nil || !strings.Contains(err.Error(), "another library") {
		t.Fatalf("empty LibraryID further foreign: %v", err)
	}
	mainExisting := newMemDriver()
	mainExisting.objs["library.json"] = []byte(`{"id":"lib1","storage":"main"}`)
	if _, err := CheckDriver(ctx, mainExisting, CheckOptions{ExpectedStorage: "main", LibraryID: ""}); err != nil {
		t.Fatalf("empty LibraryID main same address: %v", err)
	}
	if _, err := CheckDriver(ctx, wrongName, CheckOptions{ExpectedStorage: "main", LibraryID: ""}); err == nil || !strings.Contains(err.Error(), `is marked as storage "archive", not "main"`) {
		t.Fatalf("empty LibraryID main wrong marker: %v", err)
	}
	// IsUpdate on a further Storage with empty LibraryID allows unlocking/rotating credentials when marker matches.
	nasMatch := newMemDriver()
	nasMatch.objs["library.json"] = []byte(`{"id":"lib1","storage":"nas"}`)
	if _, err := CheckDriver(ctx, nasMatch, CheckOptions{ExpectedStorage: "nas", LibraryID: "", IsUpdate: true}); err != nil {
		t.Fatalf("empty LibraryID further IsUpdate match: %v", err)
	}
	if _, err := CheckDriver(ctx, wrongName, CheckOptions{ExpectedStorage: "nas", LibraryID: "", IsUpdate: true}); err == nil || !strings.Contains(err.Error(), `is marked as storage "archive", not "nas"`) {
		t.Fatalf("empty LibraryID further IsUpdate mismatch: %v", err)
	}
	// AddressChanged still rejects empty LibraryID even when IsUpdate is true.
	if _, err := CheckDriver(ctx, nasMatch, CheckOptions{ExpectedStorage: "nas", LibraryID: "", IsUpdate: true, AddressChanged: true}); err == nil || !strings.Contains(err.Error(), "no library id") {
		t.Fatalf("empty LibraryID AddressChanged IsUpdate: %v", err)
	}

	// Invalid remote library.json storage field must not be echoed (m8).
	evil := newMemDriver()
	evil.objs["library.json"] = []byte(`{"id":"lib1","storage":"<script>LEAKED</script>"}`)
	if _, err := CheckDriver(ctx, evil, CheckOptions{ExpectedStorage: "nas", LibraryID: "lib1"}); err == nil || strings.Contains(err.Error(), "LEAKED") || !strings.Contains(err.Error(), CheckStepOwnership) {
		t.Fatalf("evil marker leaked or passed: %v", err)
	}

	// AddressChanged (FR-7): requires matching library.json.
	if _, err := CheckDriver(ctx, empty, CheckOptions{ExpectedStorage: "nas", LibraryID: "lib1", AddressChanged: true}); err == nil || !strings.Contains(err.Error(), "does not carry") {
		t.Fatalf("address changed empty: %v", err)
	}
	if _, err := CheckDriver(ctx, otherLib, CheckOptions{ExpectedStorage: "nas", LibraryID: "lib1", AddressChanged: true}); err == nil || !strings.Contains(err.Error(), "another library") {
		t.Fatalf("address changed other lib: %v", err)
	}
	if _, err := CheckDriver(ctx, wrongName, CheckOptions{ExpectedStorage: "nas", LibraryID: "lib1", AddressChanged: true}); err == nil || !strings.Contains(err.Error(), "archive") {
		t.Fatalf("address changed wrong name: %v", err)
	}
	match := newMemDriver()
	match.objs["library.json"] = []byte(`{"id":"lib1","storage":"nas"}`)
	if _, err := CheckDriver(ctx, match, CheckOptions{ExpectedStorage: "nas", LibraryID: "", AddressChanged: true}); err == nil || !strings.Contains(err.Error(), "no library id") {
		t.Fatalf("empty LibraryID address changed: %v", err)
	}
	if _, err := CheckDriver(ctx, match, CheckOptions{ExpectedStorage: "nas", LibraryID: "lib1", AddressChanged: true}); err != nil {
		t.Fatalf("address changed match: %v", err)
	}
}
