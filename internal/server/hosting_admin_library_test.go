package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/safari3308/audiobook/internal/config"
	"github.com/safari3308/audiobook/internal/library"
	"github.com/safari3308/audiobook/internal/publish"
)

func TestAdminUnpublishes(t *testing.T) {
	for _, kind := range []string{"fs", "s3"} {
		t.Run(kind, func(t *testing.T) {
			p := newPairedStudio(t, kind, testToken)
			p.mustConnect(t)
			if j := p.publish(t, false); j.State != publish.JobDone {
				t.Fatalf("job = %+v", j)
			}
			var list struct{ Books []library.AdminBook }
			rec := adminCall(p.h, http.MethodGet, "/api/admin/books", nil, nil)
			if rec.Code != 200 || rec.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(rec.Body.Bytes(), &list) != nil ||
				len(list.Books) != 1 || list.Books[0].AudioBytes == 0 || len(list.Books[0].Frees) == 0 {
				t.Fatalf("books = %d %s", rec.Code, rec.Body)
			}
			id := list.Books[0].ID
			rec = adminCall(p.h, http.MethodGet, "/api/admin/storages", nil, nil)
			if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"name":"main"`) || strings.Contains(rec.Body.String(), "http") {
				t.Fatalf("storages = %d %s", rec.Code, rec.Body)
			}
			if rec := adminCall(p.h, http.MethodDelete, "/api/admin/books/"+id, nil, nil); rec.Code != 204 {
				t.Fatalf("unpublish = %d %s", rec.Code, rec.Body)
			}
			if rec := adminCall(p.h, http.MethodDelete, "/api/admin/books/"+id, nil, nil); rec.Code != 404 {
				t.Fatalf("again = %d %s", rec.Code, rec.Body)
			}
			if books, err := p.lib.List(); err != nil || len(books) != 0 {
				t.Fatalf("%v, %v", books, err)
			}
		})
	}
}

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
	*memBucket
	n *atomic.Int32
}

func (c countedBucket) List(ctx context.Context, prefix string) ([]library.ObjectInfo, error) {
	c.n.Add(1)
	return c.memBucket.List(ctx, prefix)
}

func (c countedBucket) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	c.n.Add(1)
	return c.memBucket.Get(ctx, key)
}

// An open Admin page asks what is left to be freed again and again, which must cost no storage request.
func TestAdminAsksWhatIsBeingFreedWithoutStorageRequests(t *testing.T) {
	var n atomic.Int32
	lib, err := library.NewS3Store(countedBucket{newMemBucket(t), &n}, 0, library.WithAudioStorage("nas", countedBucket{newMemBucket(t), &n}, 0))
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
