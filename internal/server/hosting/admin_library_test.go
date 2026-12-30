package hosting

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/safari3308/audiobook/internal/config"
	"github.com/safari3308/audiobook/internal/library"
)

// The Admin routes of the Library need no pairing.
func TestAdminLibraryRoutesWithoutPairing(t *testing.T) {
	lib, err := library.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h := New(config.Config{Mode: config.ModeHosting, DevNoAuth: true}, nil, "test", Deps{Library: lib})
	if rec := adminCall(h, http.MethodGet, "/api/admin/books", nil, nil); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"books":[]`) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}

// countedBucket counts every request made to a Storage.
type countedBucket struct {
	n *atomic.Int32
}

func (c countedBucket) List(context.Context, string) ([]library.ObjectInfo, error) {
	c.n.Add(1)
	return nil, nil
}

func (c countedBucket) Get(context.Context, string) (io.ReadCloser, error) {
	c.n.Add(1)
	return nil, library.ErrObjectNotFound
}

func (c countedBucket) Put(context.Context, string, []byte) error {
	c.n.Add(1)
	return nil
}

func (c countedBucket) Remove(context.Context, string) error {
	c.n.Add(1)
	return nil
}

func (c countedBucket) PresignPut(context.Context, string, time.Duration, string, string) (string, map[string]string, error) {
	c.n.Add(1)
	return "", nil, nil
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
	h := New(config.Config{Mode: config.ModeHosting, DevNoAuth: true}, nil, "test", Deps{Library: lib})
	n.Store(0)
	rec := adminCall(h, http.MethodGet, "/api/admin/storages/freeing", nil, nil)
	if rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != `{"freeing":{}}` || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if n.Load() != 0 {
		t.Fatalf("%d storage requests", n.Load())
	}
}
