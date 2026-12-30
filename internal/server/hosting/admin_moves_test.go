package hosting

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/safari3308/audiobook/internal/audiomove"
	"github.com/safari3308/audiobook/internal/auth"
	"github.com/safari3308/audiobook/internal/config"
	"github.com/safari3308/audiobook/internal/library"
)

type fakeMoves struct {
	calls []string
	list  []audiomove.Move
	errs  map[string]error
}

func (f *fakeMoves) err(call string) error {
	f.calls = append(f.calls, call)
	return f.errs[call]
}

func (f *fakeMoves) List(context.Context) ([]audiomove.Move, error) { return f.list, f.err("list") }
func (f *fakeMoves) AddAll(ctx context.Context, books []string, to, by string) []error {
	errs := make([]error, len(books))
	for i, book := range books {
		errs[i] = cmp.Or(ctx.Err(), f.err("add "+book+" "+to+" "+by))
	}
	return errs
}
func (f *fakeMoves) Continue(_ context.Context, id int64) error {
	return f.err(fmt.Sprint("continue ", id))
}
func (f *fakeMoves) Cancel(_ context.Context, id int64) error {
	return f.err(fmt.Sprint("cancel ", id))
}

func movesHosting(t *testing.T, moves *fakeMoves, cfg config.Config, svc *auth.Service) http.Handler {
	t.Helper()
	lib, err := library.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg.Mode = config.ModeHosting
	return New(cfg, nil, "test", Deps{Library: lib, Moves: moves, Auth: svc})
}

func moveCall(h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, localRequest(method, path, strings.NewReader(body)))
	return rec
}

// A Basic Listener, somebody signed out and another site reach none of the routes.
func TestAdminMovesAreForAnAdminOnThisSite(t *testing.T) {
	f := &fakeMoves{}
	admin := movesHosting(t, f, config.Config{}, signInService("boss@example.com"))
	basic := movesHosting(t, f, config.Config{}, signInService("fan@example.com"))
	closed := movesHosting(t, f, config.Config{}, nil)
	adminCookie, basicCookie := signIn(t, admin), signIn(t, basic)
	for _, r := range []struct{ method, path string }{
		{http.MethodGet, "/api/admin/audio-moves"},
		{http.MethodPost, "/api/admin/audio-moves"},
		{http.MethodPost, "/api/admin/audio-moves/1/continue"},
		{http.MethodDelete, "/api/admin/audio-moves/1"},
	} {
		for name, c := range map[string]struct {
			h       http.Handler
			cookie  *http.Cookie
			headers map[string]string
			want    int
		}{
			"signed out":     {h: admin, want: 401},
			"basic":          {h: basic, cookie: basicCookie, want: 403},
			"cross-site":     {h: admin, cookie: adminCookie, headers: map[string]string{"Sec-Fetch-Site": "cross-site"}, want: 403},
			"foreign origin": {h: admin, cookie: adminCookie, headers: map[string]string{"Origin": "https://evil.example"}, want: 403},
			"no sign-in":     {h: closed, want: 401},
		} {
			if rec := adminCall(c.h, r.method, r.path, c.cookie, c.headers); rec.Code != c.want {
				t.Errorf("%s %s, %s = %d %s", r.method, r.path, name, rec.Code, rec.Body)
			}
		}
	}
	if len(f.calls) != 0 {
		t.Fatal(f.calls)
	}
	if rec := adminCall(admin, http.MethodGet, "/api/admin/audio-moves", adminCookie, nil); rec.Code != 200 {
		t.Fatal(rec.Code)
	}
}

// With one Storage there is no queue and no route.
func TestNoMoveRoutesWithoutAQueue(t *testing.T) {
	lib, err := library.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h := New(config.Config{Mode: config.ModeHosting, DevNoAuth: true}, nil, "test", Deps{Library: lib})
	if rec := adminCall(h, http.MethodGet, "/api/admin/audio-moves", nil, nil); rec.Code != 404 {
		t.Fatal(rec.Code)
	}
}

func TestAdminMoves(t *testing.T) {
	f := &fakeMoves{
		list: []audiomove.Move{{ID: 3, Book: "aaaaaaaaaaaa", State: audiomove.Stopped, ErrorCode: "storage_full"}},
		errs: map[string]error{
			"add b nas Developer": library.ErrBeingPublished,
			"add c nas Developer": errors.New("open /srv/secret: denied"),
			"add d nas Developer": library.ErrAudioMoving,
			"add e nas Developer": library.ErrUnread,
			"add f nas Developer": library.ErrNotFound,
			"continue 4":          audiomove.ErrState,
			"cancel 5":            audiomove.ErrNotFound,
		},
	}
	h := movesHosting(t, f, config.Config{DevNoAuth: true}, nil)
	rec := adminCall(h, http.MethodGet, "/api/admin/audio-moves", nil, nil)
	if rec.Code != 200 || rec.Header().Get("Cache-Control") != "no-store" || !strings.Contains(rec.Body.String(), `"errorCode":"storage_full"`) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	rec = moveCall(h, http.MethodPost, "/api/admin/audio-moves", `{"books":["a","b","c","d","e","f"],"to":"nas"}`)
	var got struct{ Refused []moveRefusal }
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &got) != nil || strings.Contains(rec.Body.String(), "secret") {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	want := []moveRefusal{
		{Book: "b", Code: "being_published", Error: "this book is being published"},
		{Book: "c", Error: "internal error"},
		{Book: "d", Code: "audio_moving", Error: "the audio of this book is being moved"},
		{Book: "e", Error: library.ErrUnread.Error()},
		{Book: "f", Code: "not_published", Error: "not found"},
	}
	if !slices.Equal(got.Refused, want) {
		t.Fatalf("%+v", got.Refused)
	}
	for _, c := range []struct {
		method, path, body string
		status             int
	}{
		{http.MethodPost, "/api/admin/audio-moves", `{"books":[],"to":"nas"}`, 400},
		{http.MethodPost, "/api/admin/audio-moves", `{"books":["a"]}`, 400},
		{http.MethodPost, "/api/admin/audio-moves", `nonsense`, 400},
		{http.MethodPost, "/api/admin/audio-moves/1/continue", ``, 204},
		{http.MethodPost, "/api/admin/audio-moves/4/continue", ``, 409},
		{http.MethodPost, "/api/admin/audio-moves/x/continue", ``, 404},
		{http.MethodDelete, "/api/admin/audio-moves/2", ``, 204},
		{http.MethodDelete, "/api/admin/audio-moves/5", ``, 404},
	} {
		if rec := moveCall(h, c.method, c.path, c.body); rec.Code != c.status {
			t.Fatalf("%s %s: %d %s", c.method, c.path, rec.Code, rec.Body)
		}
	}
	f.errs["list"] = errors.New("database is broken")
	if rec := adminCall(h, http.MethodGet, "/api/admin/audio-moves", nil, nil); rec.Code != 500 || strings.Contains(rec.Body.String(), "database") {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	// Another site may not even read.
	if rec := adminCall(h, http.MethodGet, "/api/admin/audio-moves", nil, map[string]string{"Sec-Fetch-Site": "cross-site"}); rec.Code != 403 {
		t.Fatalf("%d", rec.Code)
	}
}

func TestRefusalStatuses(t *testing.T) {
	lib, err := library.NewS3Store(countedBucket{&atomic.Int32{}}, 0, library.WithAudioStorage("nas", countedBucket{&atomic.Int32{}}, 0))
	if err != nil {
		t.Fatal(err)
	}
	_, unconfigured := lib.Plan("aaaaaaaaaaaa", []library.File{{Path: "cover.png", Size: 1, SHA256: strings.Repeat("a", 64), MD5: strings.Repeat("a", 32)}}, false, "gone")
	status, body := refusalOf(unconfigured)
	if status != 503 || body.Code != "storage_unconfigured" || body.Storage != "gone" {
		t.Fatalf("%d %+v", status, body)
	}
	if status, body := refusalOf(&library.StorageError{Storage: "nas"}); status != 503 || body.Storage != "nas" {
		t.Fatalf("%d %+v", status, body)
	}
}

// A request that was received is carried out in full, though whoever sent it has gone.
func TestAdminMovesOutliveTheirRequest(t *testing.T) {
	f := &fakeMoves{}
	h := movesHosting(t, f, config.Config{DevNoAuth: true}, nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, localRequest(http.MethodPost, "/api/admin/audio-moves", strings.NewReader(`{"books":["a","b"],"to":"nas"}`)).WithContext(ctx))
	if rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != `{"refused":[]}` {
		t.Fatal(rec.Code, rec.Body)
	}
}
