package server_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	studiocfg "github.com/safari3308/audiobook/internal/config/studio"
	"github.com/safari3308/audiobook/internal/library"
	"github.com/safari3308/audiobook/internal/publish"
	"github.com/safari3308/audiobook/internal/server/studio"
	"github.com/safari3308/audiobook/internal/server/web"
	"github.com/safari3308/audiobook/internal/storage"
)

// A published Book, the Studio that published it, and a way to answer for its Hosting.
type removedSetup struct {
	id     string
	dir    string
	bucket *memBucket
	lib    *library.S3Store
	mgr    *publish.Manager
	studio http.Handler
	// front answers a request in Hosting's place when it returns true.
	front atomic.Pointer[func(http.ResponseWriter, *http.Request) bool]
	asked atomic.Int32
	// records counts the requests that answer with a whole record.
	records atomic.Int32
}

func newRemovedSetup(t *testing.T) *removedSetup {
	t.Helper()
	store, narration, id := newLargeStudio(t, largeBook{chapters: 2, narrated: 2, parts: onePart})
	bucket := newMemBucket(t)
	lib, err := library.NewS3Store(bucket, 0)
	if err != nil {
		t.Fatal(err)
	}
	dir, err := store.Dir(id)
	if err != nil {
		t.Fatal(err)
	}
	s := &removedSetup{id: id, dir: dir, bucket: bucket, lib: lib}
	hh := hostingFor(lib)
	hosting := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/publish/v1/books/"+id {
			switch r.Method {
			case http.MethodHead:
				s.asked.Add(1)
			case http.MethodGet:
				s.asked.Add(1)
				s.records.Add(1)
			}
		}
		if f := s.front.Load(); f != nil && (*f)(w, r) {
			return
		}
		hh.ServeHTTP(w, r)
	}))
	t.Cleanup(hosting.Close)
	s.mgr = publish.NewManager(store, narration, publish.NewClient(hosting.URL, testToken))
	s.studio = studio.New(studiocfg.Config{}, nil, "x", studio.Deps{Books: store, Publish: s.mgr})
	if err := s.mgr.Start(id, publish.Options{}); err != nil {
		t.Fatal(err)
	}
	s.mgr.Wait()
	s.asked.Store(0)
	s.records.Store(0)
	return s
}

func (s *removedSetup) state(t *testing.T) string {
	t.Helper()
	st, err := s.mgr.Status(s.id)
	if err != nil {
		t.Fatal(err)
	}
	return st.State
}

func (s *removedSetup) answer(f func(http.ResponseWriter, *http.Request) bool) { s.front.Store(&f) }

func TestStudioNoticesABookDeletedOnHosting(t *testing.T) {
	s := newRemovedSetup(t)
	if got := s.state(t); got != "published" {
		t.Fatalf("state = %s", got)
	}
	if err := s.lib.Delete(s.id); err != nil {
		t.Fatal(err)
	}
	if got := s.state(t); got != "none" {
		t.Fatalf("state = %s", got)
	}
	st, err := s.mgr.Status(s.id)
	if err != nil || st.PublishedAt != "" || st.Job != nil {
		t.Fatalf("%+v %v", st, err)
	}
	// Nothing is remembered, so Hosting is not asked again.
	asked := s.asked.Load()
	s.state(t)
	if s.asked.Load() != asked {
		t.Fatal("asked about a Book that is not published")
	}
}

func TestReadinessForgetsABookDeletedOnHosting(t *testing.T) {
	s := newRemovedSetup(t)
	if err := s.lib.Delete(s.id); err != nil {
		t.Fatal(err)
	}
	if _, err := s.mgr.Readiness(s.id); err != nil {
		t.Fatal(err)
	}
	asked := s.asked.Load()
	if got := s.state(t); got != "none" || s.asked.Load() != asked {
		t.Fatalf("state = %s", got)
	}
}

func TestStudioKeepsWhatItKnowsWithoutAClearAnswer(t *testing.T) {
	for name, front := range map[string]func(http.ResponseWriter, *http.Request) bool{
		"no answer": func(http.ResponseWriter, *http.Request) bool { panic(http.ErrAbortHandler) },
		"a 404 of something in front of Hosting": func(w http.ResponseWriter, _ *http.Request) bool {
			http.Error(w, "no such page", http.StatusNotFound)
			return true
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := newRemovedSetup(t)
			if err := s.lib.Delete(s.id); err != nil {
				t.Fatal(err)
			}
			s.answer(front)
			if got := s.state(t); got != "published" {
				t.Fatalf("state = %s", got)
			}
			// Studio goes by what it remembers for a while instead of making every status wait.
			asked := s.asked.Load()
			s.front.Store(nil)
			if got := s.state(t); got != "published" || s.asked.Load() != asked {
				t.Fatalf("state = %s, asked %d times more", got, s.asked.Load()-asked)
			}
		})
	}
}

// A publish that ends while Hosting is asked must not be forgotten with the older one.
func TestStudioKeepsAStateWrittenWhileHostingWasAsked(t *testing.T) {
	s := newRemovedSetup(t)
	last, err := publish.LoadState(s.dir)
	if err != nil {
		t.Fatal(err)
	}
	s.answer(func(w http.ResponseWriter, _ *http.Request) bool {
		newer := *last
		newer.PublishedAt = newer.PublishedAt.Add(time.Minute)
		if err := publish.SaveState(s.dir, newer); err != nil {
			t.Error(err)
		}
		web.WriteError(w, http.StatusNotFound, "not found")
		return true
	})
	s.state(t)
	if now, err := publish.LoadState(s.dir); err != nil || now == nil {
		t.Fatalf("%+v %v", now, err)
	}
}

// The record of a long Book is megabytes, so a status does not download it.
func TestStatusDoesNotDownloadTheRecord(t *testing.T) {
	s := newRemovedSetup(t)
	if _, err := s.mgr.Readiness(s.id); err != nil {
		t.Fatal(err)
	}
	if got := s.state(t); got != "published" || s.asked.Load() == 0 || s.records.Load() != 0 {
		t.Fatalf("state = %s, asked %d times, %d for the record", got, s.asked.Load(), s.records.Load())
	}
}

// failingReads answers no record, as a Storage that fails while Hosting starts; broken answers one that is not JSON.
type failingReads struct {
	*memBucket
	broken bool
}

func (f failingReads) Open(ctx context.Context, key string, r *storage.Range) (io.ReadCloser, storage.Object, error) {
	if !strings.HasPrefix(key, "books/") {
		return f.memBucket.Open(ctx, key, r)
	}
	if f.broken {
		return io.NopCloser(strings.NewReader("{")), storage.Object{Key: key, Size: 1}, nil
	}
	return nil, storage.Object{}, errors.New("timeout")
}

func (s *removedSetup) restartHosting(t *testing.T, broken bool) {
	t.Helper()
	lib, err := library.NewS3Store(failingReads{s.bucket, broken}, 0)
	if err != nil {
		t.Fatal(err)
	}
	h := hostingFor(lib)
	s.answer(func(w http.ResponseWriter, r *http.Request) bool {
		h.ServeHTTP(w, r)
		return true
	})
}

func TestABookWhoseRecordCouldNotBeReadIsNotGone(t *testing.T) {
	s := newRemovedSetup(t)
	s.restartHosting(t, false)
	if got := s.state(t); got != "published" {
		t.Fatalf("state = %s", got)
	}
	url := "/api/studio/books/" + s.id + "/publish"
	if rec := call(t, s.studio, http.MethodDelete, url, ""); rec.Code != http.StatusBadGateway {
		t.Fatalf("unpublish = %d %s", rec.Code, rec.Body)
	}
	if st, err := publish.LoadState(s.dir); err != nil || st == nil {
		t.Fatalf("%+v %v", st, err)
	}
}

// A record that is damaged for good does not come back, and publishing again repairs it.
func TestABookWithADamagedRecordIsNotHeld(t *testing.T) {
	s := newRemovedSetup(t)
	s.restartHosting(t, true)
	if got := s.state(t); got != "none" {
		t.Fatalf("state = %s", got)
	}
}

func TestFreesOfAPublishedBook(t *testing.T) {
	s := newRemovedSetup(t)
	url := "/api/studio/books/" + s.id + "/publish/frees"
	rec := call(t, s.studio, http.MethodGet, url, "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"bytes":`) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	empty := func(name string) {
		t.Helper()
		rec := call(t, s.studio, http.MethodGet, url, "")
		if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"frees":[]}` {
			t.Fatalf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	s.answer(func(w http.ResponseWriter, _ *http.Request) bool {
		http.Error(w, "404 page not found", http.StatusNotFound)
		return true
	})
	empty("a Hosting that cannot say")
	s.answer(func(w http.ResponseWriter, _ *http.Request) bool {
		w.WriteHeader(http.StatusBadRequest)
		return true
	})
	if rec := call(t, s.studio, http.MethodGet, url, ""); rec.Code != http.StatusBadGateway {
		t.Fatalf("a failure = %d %s", rec.Code, rec.Body)
	}
	s.front.Store(nil)
	if err := s.lib.Delete(s.id); err != nil {
		t.Fatal(err)
	}
	empty("a Book that Hosting does not hold")
	if rec := call(t, s.studio, http.MethodGet, "/api/studio/books/nope/publish/frees", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown Book = %d", rec.Code)
	}
}
