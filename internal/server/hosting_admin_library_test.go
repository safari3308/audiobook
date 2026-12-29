package server

import (
	"encoding/json"
	"net/http"
	"strings"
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
