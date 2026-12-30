package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/safari3308/audiobook/internal/config"
	"github.com/safari3308/audiobook/internal/publish"
	"github.com/safari3308/audiobook/internal/server/studio"
	"github.com/safari3308/audiobook/internal/server/web"
)

// storagesProxy stands before a Hosting with one Storage and speaks for one with more or fewer: what its
// storages route answers, and what a refusal of a plan says.
type storagesProxy struct {
	mu sync.Mutex
	// list is the answer of the storages route; empty is an older Hosting, which has no such route and refuses
	// the field audioStorage.
	list string
	// refuse, when set, is the answer to a plan.
	refuseStatus int
	refuse       string
	// held is the audioStorage of the published Book.
	held string
	// wished records audioStorage of every plan and commit, "-" when the body has none.
	wished []string
	asked  int
}

func (p *storagesProxy) set(f func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	f()
}

func (p *storagesProxy) seen() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	w := p.wished
	p.wished = nil
	return w
}

func (p *storagesProxy) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		list, status, refuse, held := p.list, p.refuseStatus, p.refuse, p.held
		p.mu.Unlock()
		path := r.URL.Path
		switch {
		case path == publishBase+"/storages":
			p.set(func() { p.asked++ })
			if list == "" {
				http.NotFound(w, r)
				return
			}
			_, _ = io.WriteString(w, list)
			return
		case strings.HasSuffix(path, "/plan") || strings.HasSuffix(path, "/commit"):
			var body map[string]any
			data, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(data, &body)
			wished, ok := body["audioStorage"].(string)
			if !ok {
				wished = "-"
			}
			p.set(func() { p.wished = append(p.wished, wished) })
			if ok && list == "" {
				web.WriteError(w, http.StatusBadRequest, "invalid JSON body")
				return
			}
			if refuse != "" && strings.HasSuffix(path, "/plan") {
				w.WriteHeader(status)
				_, _ = io.WriteString(w, refuse)
				return
			}
			delete(body, "audioStorage")
			data, _ = json.Marshal(body)
			r.Body, r.ContentLength = io.NopCloser(bytes.NewReader(data)), int64(len(data))
		case r.Method == http.MethodGet && strings.HasPrefix(path, publishBase+"/books/") && held != "":
			rec := httptest.NewRecorder()
			next.ServeHTTP(rec, r)
			var info map[string]any
			if rec.Code == http.StatusOK && json.Unmarshal(rec.Body.Bytes(), &info) == nil {
				info["audioStorage"] = held
				web.WriteJSON(w, http.StatusOK, info)
				return
			}
			w.WriteHeader(rec.Code)
			_, _ = w.Write(rec.Body.Bytes())
			return
		}
		next.ServeHTTP(w, r)
	})
}

const twoStorages = `[{"name":"main","label":"Cloud","main":true,"usedBytes":5,"limitBytes":100,"reachable":true},` +
	`{"name":"nas","label":"NAS","main":false,"usedBytes":null,"limitBytes":0,"reachable":true}]`

func newStoragesE2E(t *testing.T) (*e2e, *storagesProxy) {
	t.Helper()
	e := newE2E(t, testToken)
	hh, _ := hostingHandler(t, testToken)
	p := &storagesProxy{list: twoStorages}
	srv := httptest.NewServer(p.wrap(hh))
	t.Cleanup(srv.Close)
	client := publish.NewClient(srv.URL, testToken)
	client.Sleep = func(context.Context, time.Duration) error { return nil }
	e.mgr = publish.NewManager(e.store, e.narr, client)
	e.studio = studio.New(config.Config{Mode: config.ModeStudio}, nil, "x", studio.Deps{Books: e.store, Publish: e.mgr,
		Narration: &studio.Narration{TTS: e.tts, Manager: e.narr, FFmpegAvailable: func() bool { return true }}})
	return e, p
}

func (e *e2e) places(t *testing.T) publish.Places {
	t.Helper()
	rec := call(t, e.studio, http.MethodGet, "/api/studio/books/"+e.bookID+"/publish/storages", "")
	var p publish.Places
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &p) != nil {
		t.Fatalf("storages = %d %s", rec.Code, rec.Body)
	}
	return p
}

func (e *e2e) publishTo(t *testing.T, storage string) *publish.Job {
	t.Helper()
	rec := call(t, e.studio, http.MethodPost, "/api/studio/books/"+e.bookID+"/publish", `{"audioStorage":"`+storage+`"}`)
	if rec.Code != 202 {
		t.Fatalf("publish = %d %s", rec.Code, rec.Body)
	}
	e.mgr.Wait()
	return e.mgr.Job(e.bookID)
}

func TestStudioSendsTheChosenAudioStorage(t *testing.T) {
	e, hosting := newStoragesE2E(t)

	// Not ready: the Storages are listed all the same, and nothing is taken.
	if p := e.places(t); len(p.Storages) != 2 || p.Published || p.AudioBytes != 0 {
		t.Fatalf("%+v", p)
	}
	e.narrate(t)
	p := e.places(t)
	if p.AudioBytes == 0 || p.OtherBytes == 0 || p.Storages[1].UsedBytes != nil || *p.Storages[0].UsedBytes != 5 {
		t.Fatalf("%+v", p)
	}

	if j := e.publishTo(t, "nas"); j.State != publish.JobDone {
		t.Fatalf("job = %+v", j)
	}
	if got := hosting.seen(); strings.Join(got, ",") != "nas,nas" {
		t.Fatalf("plan and commit wished %v", got)
	}

	// A published Book keeps its Audio Storage: it is shown, and no wish is sent.
	if p := e.places(t); !p.Published || p.AudioStorage != "main" {
		t.Fatalf("%+v", p)
	}
	hosting.set(func() { hosting.held = "nas" })
	if p := e.places(t); !p.Published || p.AudioStorage != "nas" || p.AudioBytes != 0 {
		t.Fatalf("%+v", p)
	}
	if j := e.publishTo(t, "main"); j.State != publish.JobDone {
		t.Fatalf("job = %+v", j)
	}
	if got := hosting.seen(); strings.Join(got, ",") != "-,-" {
		t.Fatalf("a published Book wished %v", got)
	}
}

func TestStudioWithAnOlderHostingOrOneStorage(t *testing.T) {
	for name, list := range map[string]string{"older": "", "one storage": `[{"name":"main","label":"main","main":true,"usedBytes":0,"limitBytes":0,"reachable":true}]`} {
		t.Run(name, func(t *testing.T) {
			e, hosting := newStoragesE2E(t)
			hosting.list = list
			e.narrate(t)
			if p := e.places(t); len(p.Storages) != 0 || p.Published {
				t.Fatalf("%+v", p)
			}
			if j := e.publish(t, false); j.State != publish.JobDone {
				t.Fatalf("job = %+v", j)
			}
			if got := hosting.seen(); strings.Join(got, ",") != "-,-" {
				t.Fatalf("wished %v", got)
			}
		})
	}
}

// A choice that Hosting no longer offers stops the publish rather than putting the audio elsewhere.
func TestStudioRefusesAChoiceHostingNoLongerOffers(t *testing.T) {
	e, hosting := newStoragesE2E(t)
	hosting.list = ""
	e.narrate(t)
	j := e.publishTo(t, "nas")
	if j.State != publish.JobFailed || j.Code != publish.CodeStorageGone || !strings.Contains(j.Error, "no longer offers") || len(hosting.seen()) != 0 {
		t.Fatalf("job = %+v", j)
	}
}

func TestStudioSaysWhyAStorageRefused(t *testing.T) {
	for code, c := range map[string]struct {
		status int
		body   string
		want   string
	}{
		publish.CodeStorageFull:        {507, `{"code":"storage_full","error":"storage \"NAS\" is full: this publish needs 2.0 GB and 1.0 GB is free"}`, `storage "NAS" is full: this publish needs 2.0 GB and 1.0 GB is free`},
		publish.CodeStorageUnavailable: {503, `{"code":"storage_unavailable","error":"storage \"NAS\" is still deleting files; try again in about 10 minutes"}`, `storage "NAS" is still deleting files; try again in about 10 minutes`},
	} {
		t.Run(code, func(t *testing.T) {
			e, hosting := newStoragesE2E(t)
			hosting.refuseStatus, hosting.refuse = c.status, c.body
			e.narrate(t)
			j := e.publishTo(t, "nas")
			if j.State != publish.JobFailed || j.Code != code || j.Error != c.want {
				t.Fatalf("job = %+v", j)
			}
			if got := hosting.seen(); len(got) != 1 {
				t.Fatalf("asked %d times", len(got))
			}
		})
	}
}

func TestStudioStoragesFailures(t *testing.T) {
	e, hosting := newStoragesE2E(t)
	hosting.list = "not json"
	path := "/api/studio/books/" + e.bookID + "/publish/storages"
	if rec := call(t, e.studio, http.MethodGet, path, ""); rec.Code != http.StatusBadGateway {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if rec := call(t, e.studio, http.MethodGet, "/api/studio/books/000000000000/publish/storages", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	// A Studio Token that Hosting no longer accepts is said as such.
	refusing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		web.WriteError(w, http.StatusUnauthorized, "invalid or missing publish token")
	}))
	t.Cleanup(refusing.Close)
	mgr := publish.NewManager(e.store, e.narr, publish.NewPairedClient(refusing.URL, testToken))
	if _, err := mgr.Places(context.Background(), e.bookID); err != publish.ErrRefused {
		t.Fatalf("%v", err)
	}
	studio := studio.New(config.Config{Mode: config.ModeStudio}, nil, "x", studio.Deps{Books: e.store, Publish: mgr})
	if rec := call(t, studio, http.MethodGet, path, ""); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), publish.CodeConnectionRefused) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if p, err := publish.NewManager(e.store, e.narr, nil).Places(context.Background(), e.bookID); err != nil || len(p.Storages) != 0 {
		t.Fatalf("%+v %v", p, err)
	}
}
