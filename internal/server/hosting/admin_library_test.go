package hosting

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	hostingcfg "github.com/safari3308/audiobook/internal/config/hosting"
	"github.com/safari3308/audiobook/internal/library"
	"github.com/safari3308/audiobook/internal/storage"
)

// The Admin routes of the Library need no pairing.
func TestAdminLibraryRoutesWithoutPairing(t *testing.T) {
	lib, err := library.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h := New(hostingcfg.Config{DevNoAuth: true}, nil, "test", Deps{Library: lib})
	if rec := adminCall(h, http.MethodGet, "/api/admin/books", nil, nil); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"books":[]`) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}

// countedBucket counts every request made to a Storage.
type countedBucket struct {
	n *atomic.Int32
}

func (c countedBucket) Kind() string { return "s3" }

func (c countedBucket) List(context.Context, string, func([]storage.Object) error) error {
	c.n.Add(1)
	return nil
}

func (c countedBucket) Open(context.Context, string, *storage.Range) (io.ReadCloser, storage.Object, error) {
	c.n.Add(1)
	return nil, storage.Object{}, storage.ErrNotFound
}

func (c countedBucket) Put(context.Context, string, []byte, string) error {
	c.n.Add(1)
	return nil
}

func (c countedBucket) PutStream(context.Context, string, io.Reader, int64, string, string) (storage.Object, error) {
	c.n.Add(1)
	return storage.Object{}, nil
}

func (c countedBucket) Delete(context.Context, string) error {
	c.n.Add(1)
	return nil
}

func (c countedBucket) Check(context.Context) error {
	c.n.Add(1)
	return nil
}

func (c countedBucket) PresignPut(context.Context, string, time.Duration, string, string) (storage.DirectUpload, error) {
	c.n.Add(1)
	return storage.DirectUpload{}, nil
}

func (c countedBucket) PresignGet(context.Context, string, time.Duration, string) (string, error) {
	c.n.Add(1)
	return "", nil
}

// An open Admin page asks what is left to be freed again and again, which must cost no storage request.
func TestAdminAsksWhatIsBeingFreedWithoutStorageRequests(t *testing.T) {
	var n atomic.Int32
	lib, err := library.NewS3Store(countedBucket{&n}, 0, library.WithAudioStorage("nas", countedBucket{&n}, 0))
	if err != nil {
		t.Fatal(err)
	}
	h := New(hostingcfg.Config{DevNoAuth: true}, nil, "test", Deps{Library: lib})
	n.Store(0)
	rec := adminCall(h, http.MethodGet, "/api/admin/storages/freeing", nil, nil)
	if rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != `{"freeing":{}}` || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if n.Load() != 0 {
		t.Fatalf("%d storage requests", n.Load())
	}
}
