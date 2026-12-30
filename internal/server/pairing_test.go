package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/safari3308/audiobook/internal/activity"
	"github.com/safari3308/audiobook/internal/auth"
	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/config"
	"github.com/safari3308/audiobook/internal/library"
	"github.com/safari3308/audiobook/internal/narrate"
	"github.com/safari3308/audiobook/internal/pairing"
	"github.com/safari3308/audiobook/internal/progress"
	"github.com/safari3308/audiobook/internal/publish"
	"github.com/safari3308/audiobook/internal/server/hosting"
	"github.com/safari3308/audiobook/internal/server/studio"
	"github.com/safari3308/audiobook/internal/server/web"
)

const pairDay = 24 * time.Hour

type testClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *testClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *testClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

type pairingHosting struct {
	h     http.Handler
	clock *testClock
	lib   library.Storage
	pair  *hosting.HostingPairing
}

// newPairingHosting is a Hosting with a database and a set clock. kind is "fs" or "s3".
func newPairingHosting(t *testing.T, kind, shared string, cfg config.Config, svc *auth.Service) *pairingHosting {
	t.Helper()
	var lib library.Storage
	var err error
	if kind == "s3" {
		lib, err = library.NewS3Store(newMemBucket(t), 0)
	} else {
		lib, err = library.NewStore(filepath.Join(t.TempDir(), "library"))
	}
	if err != nil {
		t.Fatal(err)
	}
	prog, err := progress.Open(filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = prog.Close() })
	clk := &testClock{t: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	tokens, err := pairing.NewStore(prog.DB(), clk.now)
	if err != nil {
		t.Fatal(err)
	}
	ph := &pairingHosting{clock: clk, lib: lib, pair: &hosting.HostingPairing{Codes: pairing.NewCodes(clk.now), Tokens: tokens}}
	cfg.Mode = config.ModeHosting
	ph.h = hosting.New(cfg, nil, "x", hosting.Deps{Library: lib, PublishToken: shared, Pairing: ph.pair, Auth: svc})
	return ph
}

func (ph *pairingHosting) code(t *testing.T) string {
	t.Helper()
	code, _, err := ph.pair.Codes.Create("Ann")
	if err != nil {
		t.Fatal(err)
	}
	return code
}

func (ph *pairingHosting) studios(t *testing.T) []pairing.Studio {
	t.Helper()
	list, err := ph.pair.Tokens.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func exchangeCall(h http.Handler, body, contentType string) *httptest.ResponseRecorder {
	req := localRequest(http.MethodPost, publishBase+"/pair", strings.NewReader(body))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func tokenFor(t *testing.T, ph *pairingHosting) string {
	t.Helper()
	rec := exchangeCall(ph.h, `{"code":"`+ph.code(t)+`","name":"Mac"}`, "application/json")
	var out struct{ Token string }
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &out) != nil || out.Token == "" || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("exchange = %d %s", rec.Code, rec.Body)
	}
	return out.Token
}

func TestExchangeGivesOneAnswerForEveryFailure(t *testing.T) {
	ph := newPairingHosting(t, "fs", "", config.Config{}, nil)
	var answers []string
	fail := func(body, contentType string) {
		t.Helper()
		rec := exchangeCall(ph.h, body, contentType)
		if rec.Code != 400 || rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%.40s = %d %s", body, rec.Code, rec.Body)
		}
		answers = append(answers, rec.Body.String())
	}
	const json_ = "application/json"
	fail(`{"code":"AAAA-AAAA"}`, json_) // no code exists
	code := ph.code(t)
	fail(`{}`, json_)
	fail(`{"code":"WRNG-WRNG"}`, json_)
	fail(`not json`, json_)
	fail(`{"code":"`+code+`"}`, "text/plain") // a form of another site
	fail(`{"code":"`+code+`"}`, "")
	fail(`{"code":"`+code+`","name":"`+strings.Repeat("a", maxPairBody)+`"}`, json_)
	ph.clock.advance(pairing.CodeLifetime + time.Second)
	fail(`{"code":"`+code+`"}`, json_) // expired
	used := ph.code(t)
	if rec := exchangeCall(ph.h, `{"code":"`+used+`"}`, json_); rec.Code != 200 {
		t.Fatalf("good = %d %s", rec.Code, rec.Body)
	}
	fail(`{"code":"`+used+`"}`, json_)
	cancelled := ph.code(t)
	for range 5 {
		fail(`{"code":"WRNG-WRNG"}`, json_)
	}
	fail(`{"code":"`+cancelled+`"}`, json_)
	for _, a := range answers {
		if a != answers[0] || !strings.Contains(a, invalidCodeMessage) {
			t.Fatalf("answers differ: %q and %q", a, answers[0])
		}
	}
	if got := ph.studios(t); len(got) != 1 || got[0].Name != "Studio" || got[0].CreatedBy != "Ann" {
		t.Fatalf("studios = %+v", got)
	}
}

func TestPublishRoutesTakeTheSharedOrAStudioToken(t *testing.T) {
	ph := newPairingHosting(t, "fs", testToken, config.Config{}, nil)
	token := tokenFor(t, ph)
	for name, tok := range map[string]string{"shared": testToken, "studio": token} {
		for _, target := range []string{"/books", "/token"} {
			if rec := hcall(ph.h, http.MethodGet, publishBase+target, tok, nil, nil); rec.Code/100 != 2 {
				t.Fatalf("%s %s = %d", name, target, rec.Code)
			}
		}
	}
	for _, tok := range []string{"", "nope", token + "x"} {
		if rec := hcall(ph.h, http.MethodGet, publishBase+"/books", tok, nil, nil); rec.Code != 401 {
			t.Fatalf("%q = %d", tok, rec.Code)
		}
	}
	if rec := hcall(ph.h, http.MethodDelete, publishBase+"/token", testToken, nil, nil); rec.Code != 400 {
		t.Fatalf("revoke shared = %d", rec.Code)
	}
	if rec := hcall(ph.h, http.MethodDelete, publishBase+"/token", token, nil, nil); rec.Code != 204 {
		t.Fatalf("revoke own = %d", rec.Code)
	}
	if rec := hcall(ph.h, http.MethodGet, publishBase+"/books", token, nil, nil); rec.Code != 401 {
		t.Fatalf("after revoke = %d", rec.Code)
	}

	// Without a shared token an empty one matches nothing.
	only := newPairingHosting(t, "fs", "", config.Config{}, nil)
	req := localRequest(http.MethodGet, publishBase+"/books", nil)
	req.Header.Set("Authorization", "Bearer ")
	rec := httptest.NewRecorder()
	only.h.ServeHTTP(rec, req)
	if rec.Code != 401 {
		t.Fatalf("empty bearer = %d", rec.Code)
	}
}

// signIn returns the session cookie of a Listener with this email.
func signIn(t *testing.T, h http.Handler) *http.Cookie {
	t.Helper()
	login := hcall(h, http.MethodGet, "/auth/login", "", nil, nil)
	state := strings.TrimPrefix(login.Header().Get("Location"), "https://id.example/authorize?state=")
	req := localRequest(http.MethodGet, "/auth/callback?code=c&state="+state, nil)
	for _, c := range login.Result().Cookies() {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	for _, c := range rec.Result().Cookies() {
		if c.Name == "ab_session" {
			return c
		}
	}
	t.Fatalf("no session: %d %s", rec.Code, rec.Body)
	return nil
}

func signInService(email string) *auth.Service {
	return auth.NewWithProvider(auth.Config{Issuer: "https://id.example", PublicURL: "https://books.example", RoleClaim: auth.DefaultRoleClaim,
		AdminRole: "admin", BasicRole: "listener", AdminEmails: []string{"boss@example.com"}, AllowedEmails: []string{"fan@example.com"},
		SessionKey: []byte("0123456789abcdef0123456789abcdef")},
		stubIdP{auth.Claims{Subject: email, Email: email, Name: "Ann", EmailVerified: true}}, time.Now)
}

var adminRoutes = []struct{ method, path string }{
	{http.MethodGet, "/api/admin/studios"},
	{http.MethodPost, "/api/admin/pairing-code"},
	{http.MethodDelete, "/api/admin/studios/abc"},
	{http.MethodGet, "/api/admin/storages"},
	{http.MethodGet, "/api/admin/storages/freeing"},
	{http.MethodGet, "/api/admin/books"},
	{http.MethodDelete, "/api/admin/books/aaaaaaaaaaaa"},
}

func adminCall(h http.Handler, method, path string, cookie *http.Cookie, headers map[string]string) *httptest.ResponseRecorder {
	req := localRequest(method, path, nil)
	if cookie != nil {
		req.AddCookie(cookie)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestAdminRoutesAreForAnAdminOnThisSite(t *testing.T) {
	admin := newPairingHosting(t, "fs", testToken, config.Config{}, signInService("boss@example.com"))
	basic := newPairingHosting(t, "fs", testToken, config.Config{}, signInService("fan@example.com"))
	adminCookie, basicCookie := signIn(t, admin.h), signIn(t, basic.h)
	studio := tokenFor(t, admin)
	for _, r := range adminRoutes {
		for name, c := range map[string]struct {
			h       http.Handler
			cookie  *http.Cookie
			headers map[string]string
			want    int
		}{
			"signed out":     {h: admin.h, want: 401},
			"basic":          {h: basic.h, cookie: basicCookie, want: 403},
			"cross-site":     {h: admin.h, cookie: adminCookie, headers: map[string]string{"Sec-Fetch-Site": "cross-site"}, want: 403},
			"same-site":      {h: admin.h, cookie: adminCookie, headers: map[string]string{"Sec-Fetch-Site": "same-site"}, want: 403},
			"foreign origin": {h: admin.h, cookie: adminCookie, headers: map[string]string{"Origin": "https://evil.example"}, want: 403},
			"studio token":   {h: admin.h, headers: map[string]string{"Authorization": "Bearer " + studio}, want: 401},
			"the shared one": {h: admin.h, headers: map[string]string{"Authorization": "Bearer " + testToken}, want: 401},
		} {
			if rec := adminCall(c.h, r.method, r.path, c.cookie, c.headers); rec.Code != c.want {
				t.Errorf("%s %s, %s = %d %s", r.method, r.path, name, rec.Code, rec.Body)
			}
		}
	}

	own := map[string]string{"Sec-Fetch-Site": "same-origin", "Origin": "https://books.example"}
	rec := adminCall(admin.h, http.MethodPost, "/api/admin/pairing-code", adminCookie, own)
	var made struct {
		Code        string
		ID          string
		SecondsLeft int
	}
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &made) != nil || made.Code == "" || made.SecondsLeft != 300 {
		t.Fatalf("code = %d %s", rec.Code, rec.Body)
	}
	rec = adminCall(admin.h, http.MethodGet, "/api/admin/studios", adminCookie, nil)
	if rec.Code != 200 || strings.Contains(rec.Body.String(), made.Code) || strings.Contains(rec.Body.String(), studio) ||
		strings.Contains(rec.Body.String(), testToken) || !strings.Contains(rec.Body.String(), `"sharedToken":true`) ||
		!strings.Contains(rec.Body.String(), `"state":"active"`) || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("list = %d %s", rec.Code, rec.Body)
	}
	id := admin.studios(t)[0].ID
	if rec := adminCall(admin.h, http.MethodDelete, "/api/admin/studios/"+id, adminCookie, own); rec.Code != 204 {
		t.Fatalf("revoke = %d", rec.Code)
	}
	if rec := adminCall(admin.h, http.MethodDelete, "/api/admin/studios/"+id, adminCookie, own); rec.Code != 404 {
		t.Fatalf("revoke again = %d", rec.Code)
	}
}

func TestAdminRoutesWithoutSignIn(t *testing.T) {
	closed := newPairingHosting(t, "fs", "", config.Config{}, nil)
	dev := newPairingHosting(t, "fs", "", config.Config{DevNoAuth: true}, nil)
	for _, r := range adminRoutes {
		if rec := adminCall(closed.h, r.method, r.path, nil, nil); rec.Code != 401 || !strings.Contains(rec.Body.String(), "signin_unavailable") {
			t.Errorf("closed %s = %d", r.path, rec.Code)
		}
		for name, headers := range map[string]map[string]string{
			"cross-site": {"Sec-Fetch-Site": "cross-site"},
			"token":      {"Authorization": "Bearer x"},
		} {
			if rec := adminCall(dev.h, r.method, r.path, nil, headers); rec.Code != 403 {
				t.Errorf("dev %s, %s = %d", r.path, name, rec.Code)
			}
		}
		rec := httptest.NewRecorder()
		dev.h.ServeHTTP(rec, httptest.NewRequest(r.method, r.path, nil)) // Host example.com
		if rec.Code != 403 {
			t.Errorf("dev %s, public host = %d", r.path, rec.Code)
		}
	}
	if rec := adminCall(dev.h, http.MethodPost, "/api/admin/pairing-code", nil, nil); rec.Code != 200 {
		t.Fatalf("dev admin = %d %s", rec.Code, rec.Body)
	}
}

// pairedStudio is a Studio with one narrated-ready Book and no Hosting yet, and a Hosting served over HTTP.
type pairedStudio struct {
	*pairingHosting
	server   *httptest.Server
	studio   http.Handler
	mgr      *publish.Manager
	narr     *narrate.Manager
	store    *book.Store
	console  *activity.Log
	settings string
	bookID   string

	mu     sync.Mutex
	before func(r *http.Request) // runs before Hosting answers
}

func newPairedStudio(t *testing.T, kind, shared string) *pairedStudio {
	t.Helper()
	p := &pairedStudio{pairingHosting: newPairingHosting(t, kind, shared, config.Config{DevNoAuth: true}, nil)}
	p.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		before := p.before
		p.mu.Unlock()
		if before != nil {
			before(r)
		}
		p.h.ServeHTTP(w, r)
	}))
	t.Cleanup(p.server.Close)

	store, err := book.NewStore(filepath.Join(t.TempDir(), "books"))
	if err != nil {
		t.Fatal(err)
	}
	p.store = store
	ft := &fakeTTS{}
	p.narr = narrate.NewManager(store, ft, copyEncoder{})
	p.settings = filepath.Join(t.TempDir(), "home", "config.json")
	p.studio = p.open(t, publish.ConnectionOptions{}, config.Config{Mode: config.ModeStudio}, ft)

	bk, err := store.Create(book.NewBook{Title: "A book", Author: "Someone", Language: "vi",
		Chapters: []book.NewChapter{{Title: "Một", Paragraphs: []book.RawParagraph{{Kind: book.KindText, Text: "Tôi đi học. Trời mưa."}}}}})
	if err != nil {
		t.Fatal(err)
	}
	p.bookID = bk.ID
	_, _ = store.SetVoice(bk.ID, "Hải Đăng", 1)
	if err := p.narr.Start(bk.ID, nil); err != nil {
		t.Fatal(err)
	}
	p.narr.Wait()
	return p
}

// open starts a Studio as cmd does, from the saved pairing.
func (p *pairedStudio) open(t *testing.T, opts publish.ConnectionOptions, cfg config.Config, ft *fakeTTS) http.Handler {
	t.Helper()
	var client *publish.Client
	saved, err := config.ReadSettings(p.settings)
	if err != nil {
		t.Fatal(err)
	}
	opts.SavedURL, opts.SavedToken = saved.Values[config.SettingPublishURL], saved.Values[config.SettingPublishToken]
	if opts.SavedToken != "" {
		client = publish.NewPairedClient(opts.SavedURL, opts.SavedToken)
		client.Sleep = func(context.Context, time.Duration) error { return nil }
	}
	p.mgr = publish.NewManager(p.store, p.narr, client)
	p.console = activity.New(activity.Secrets{})
	opts.Secret, opts.Name = p.console.AddSecret, "my-computer"
	if opts.Save == nil {
		opts.Save = func(url, token string) error {
			return config.UpdateSettings(p.settings, map[string]string{config.SettingPublishURL: url, config.SettingPublishToken: token})
		}
	}
	return studio.New(cfg, nil, "x", studio.Deps{Books: p.store, Publish: p.mgr, Connection: publish.NewConnection(p.mgr, opts), Activity: p.console,
		Narration: &studio.Narration{TTS: ft, Manager: p.narr, FFmpegAvailable: func() bool { return true }}})
}

func (p *pairedStudio) connect(t *testing.T, address, code string) *httptest.ResponseRecorder {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"address": address, "code": code, "name": "Mac mini"})
	return call(t, p.studio, http.MethodPost, "/api/studio/pairing", string(body))
}

func (p *pairedStudio) mustConnect(t *testing.T) string {
	t.Helper()
	if rec := p.connect(t, p.server.URL, p.code(t)); rec.Code != 204 {
		t.Fatalf("connect = %d %s", rec.Code, rec.Body)
	}
	return p.token(t)
}

func (p *pairedStudio) token(t *testing.T) string {
	t.Helper()
	saved, err := config.ReadSettings(p.settings)
	if err != nil {
		t.Fatal(err)
	}
	return saved.Values[config.SettingPublishToken]
}

func (p *pairedStudio) state(t *testing.T) publish.ConnectionState {
	t.Helper()
	rec := call(t, p.studio, http.MethodGet, "/api/studio/pairing", "")
	var st publish.ConnectionState
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &st) != nil {
		t.Fatalf("state = %d %s", rec.Code, rec.Body)
	}
	return st
}

func (p *pairedStudio) publish(t *testing.T, overwrite bool) *publish.Job {
	t.Helper()
	rec := call(t, p.studio, http.MethodPost, "/api/studio/books/"+p.bookID+"/publish", fmt.Sprintf(`{"overwrite":%v}`, overwrite))
	if rec.Code != 202 {
		t.Fatalf("publish = %d %s", rec.Code, rec.Body)
	}
	p.mgr.Wait()
	return p.mgr.Job(p.bookID)
}

func (p *pairedStudio) hook(f func(r *http.Request)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.before = f
}

func (p *pairedStudio) kinds() []string {
	var out []string
	for _, e := range p.console.Entries() {
		out = append(out, e.Kind)
	}
	return out
}

func TestPairPublishAndDisconnect(t *testing.T) {
	for _, kind := range []string{"fs", "s3"} {
		t.Run(kind, func(t *testing.T) {
			p := newPairedStudio(t, kind, "")
			if st := p.state(t); st.State != publish.StateNotConnected || st.Name != "my-computer" || st.Host != "" {
				t.Fatalf("before = %+v", st)
			}
			if rec := call(t, p.studio, http.MethodPost, "/api/studio/books/"+p.bookID+"/publish", ""); rec.Code != 409 {
				t.Fatalf("publish without a Hosting = %d %s", rec.Code, rec.Body)
			}
			// A pasted Admin page address works.
			if rec := p.connect(t, p.server.URL+"/admin", p.code(t)); rec.Code != 204 {
				t.Fatalf("connect = %d %s", rec.Code, rec.Body)
			}
			token := p.token(t)
			saved, _ := config.ReadSettings(p.settings)
			info, _ := os.Stat(p.settings)
			if token == "" || saved.Values[config.SettingPublishURL] != p.server.URL || saved.Answered() || info.Mode().Perm() != 0o600 {
				t.Fatalf("saved = %v answered %v mode %v", saved.Values[config.SettingPublishURL], saved.Answered(), info.Mode())
			}
			st := p.state(t)
			if st.State != publish.StateConnected || st.Host == "" || st.Address != p.server.URL {
				t.Fatalf("after = %+v", st)
			}
			// Publish works at once.
			if j := p.publish(t, false); j.State != publish.JobDone {
				t.Fatalf("job = %+v", j)
			}
			if _, err := p.lib.Get(p.bookID); err != nil {
				t.Fatal(err)
			}
			if list := p.studios(t); len(list) != 1 || list[0].Name != "Mac mini" {
				t.Fatalf("studios = %+v", list)
			}
			// It survives a restart of Studio.
			p.studio = p.open(t, publish.ConnectionOptions{}, config.Config{Mode: config.ModeStudio}, &fakeTTS{})
			if st := p.state(t); st.State != publish.StateConnected {
				t.Fatalf("after restart = %+v", st)
			}

			// Connecting again revokes the old token.
			second := p.mustConnect(t)
			if second == token || len(p.studios(t)) != 1 {
				t.Fatalf("studios after connecting again = %+v", p.studios(t))
			}

			rec := call(t, p.studio, http.MethodDelete, "/api/studio/pairing", "")
			if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"revoked":true`) {
				t.Fatalf("disconnect = %d %s", rec.Code, rec.Body)
			}
			if p.token(t) != "" || len(p.studios(t)) != 0 || p.state(t).State != publish.StateNotConnected {
				t.Fatal("still connected")
			}
			if _, err := p.lib.Get(p.bookID); err != nil {
				t.Fatal("the Book left Hosting")
			}
			got := strings.Join(p.kinds(), " ")
			if !strings.Contains(got, publish.KindConnected) || !strings.Contains(got, publish.KindDisconnected) {
				t.Fatalf("console = %s", got)
			}
			// Disconnecting when not connected is fine.
			if rec := call(t, p.studio, http.MethodDelete, "/api/studio/pairing", ""); rec.Code != 200 {
				t.Fatalf("again = %d", rec.Code)
			}
		})
	}
}

func TestRevokedDuringAPublish(t *testing.T) {
	for _, kind := range []string{"fs", "s3"} {
		t.Run(kind, func(t *testing.T) {
			p := newPairedStudio(t, kind, "")
			p.mustConnect(t)
			if j := p.publish(t, false); j.State != publish.JobDone {
				t.Fatalf("first = %+v", j)
			}
			before, _ := p.lib.Get(p.bookID)
			if _, err := p.store.UpdateMetadata(p.bookID, "Changed", "Someone", "vi"); err != nil {
				t.Fatal(err)
			}
			id := p.studios(t)[0].ID
			// Revoked after the publish has started: at the first file, or with presigned uploads at the commit.
			p.hook(func(r *http.Request) {
				if r.Method == http.MethodPut || strings.HasSuffix(r.URL.Path, "/commit") {
					_, _ = p.pair.Tokens.Revoke(context.Background(), id)
				}
			})
			j := p.publish(t, true)
			if j.State != publish.JobFailed || j.Code != publish.CodeConnectionRefused || !strings.Contains(j.Error, "connect again") {
				t.Fatalf("job = %+v", j)
			}
			if after, _ := p.lib.Get(p.bookID); after.Title != before.Title || !after.PublishedAt.Equal(before.PublishedAt) {
				t.Fatalf("the Book on Hosting changed: %+v", after.Summary)
			}
			p.hook(nil)
			if st := p.state(t); st.State != publish.StateRefused || st.Address != p.server.URL {
				t.Fatalf("state = %+v", st)
			}
			if n := strings.Count(strings.Join(p.kinds(), " "), publish.KindRefused); n != 1 {
				t.Fatalf("connection refused reported %d times", n)
			}
			rec := call(t, p.studio, http.MethodDelete, "/api/studio/books/"+p.bookID+"/publish", "")
			if rec.Code != 409 || !strings.Contains(rec.Body.String(), "connect again") {
				t.Fatalf("unpublish = %d %s", rec.Code, rec.Body)
			}
			// Disconnecting with a revoked token is done here.
			rec = call(t, p.studio, http.MethodDelete, "/api/studio/pairing", "")
			if !strings.Contains(rec.Body.String(), `"revoked":true`) || p.token(t) != "" {
				t.Fatalf("disconnect = %s", rec.Body)
			}
		})
	}
}

func TestAPublishThatCrossesNinetyDaysFinishes(t *testing.T) {
	for _, kind := range []string{"fs", "s3"} {
		t.Run(kind, func(t *testing.T) {
			p := newPairedStudio(t, kind, "")
			p.mustConnect(t)
			p.clock.advance(90*pairDay - time.Hour)
			// The first request extends the token; then two days pass before the rest arrive.
			var requests atomic.Int32
			p.hook(func(*http.Request) {
				if requests.Add(1) == 2 {
					p.clock.advance(2 * pairDay)
				}
			})
			if j := p.publish(t, false); j.State != publish.JobDone {
				t.Fatalf("job = %+v", j)
			}
			p.hook(nil)
			p.clock.advance(91 * pairDay)
			if st := p.state(t); st.State != publish.StateRefused {
				t.Fatalf("state = %+v", st)
			}
			_, _ = p.store.UpdateMetadata(p.bookID, "Changed", "Someone", "vi")
			if j := p.publish(t, true); j.Code != publish.CodeConnectionRefused {
				t.Fatalf("expired: %+v", j)
			}
		})
	}
}

func TestConnectingIsRefusedWhileAPublishRuns(t *testing.T) {
	p := newPairedStudio(t, "fs", "")
	p.mustConnect(t)
	release, started := make(chan struct{}), make(chan struct{})
	var once sync.Once
	p.hook(func(r *http.Request) {
		if r.Method == http.MethodPut {
			once.Do(func() { close(started) })
			<-release
		}
	})
	rec := call(t, p.studio, http.MethodPost, "/api/studio/books/"+p.bookID+"/publish", "")
	if rec.Code != 202 {
		t.Fatalf("publish = %d", rec.Code)
	}
	<-started
	if rec := p.connect(t, p.server.URL, p.code(t)); rec.Code != 409 || !strings.Contains(rec.Body.String(), "publishing") {
		t.Fatalf("connect = %d %s", rec.Code, rec.Body)
	}
	if rec := call(t, p.studio, http.MethodDelete, "/api/studio/pairing", ""); rec.Code != 409 {
		t.Fatalf("disconnect = %d %s", rec.Code, rec.Body)
	}
	close(release)
	p.mgr.Wait()
	if j := p.mgr.Job(p.bookID); j.State != publish.JobDone {
		t.Fatalf("job = %+v", j)
	}
}

func TestConnectFailures(t *testing.T) {
	p := newPairedStudio(t, "fs", "")
	var redirected bool
	elsewhere := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { redirected = true }))
	defer elsewhere.Close()
	stub := func(info string, fn http.HandlerFunc) string {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/api/info" {
				_, _ = io.WriteString(w, info)
				return
			}
			fn(w, r)
		}))
		t.Cleanup(srv.Close)
		return srv.URL
	}
	status := func(code int, body string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(code)
			_, _ = io.WriteString(w, body)
		}
	}
	const hosting = `{"name":"audiobook","mode":"hosting"}`
	// An older Hosting, as it is built: the route is not there.
	old, _ := hostingHandler(t, testToken)
	oldServer := httptest.NewServer(old)
	defer oldServer.Close()
	closed := httptest.NewServer(http.NotFoundHandler())
	closed.Close()

	for name, c := range map[string]struct {
		address, code string
		status        int
		want          string
	}{
		"wrong code":   {p.server.URL, "AAAA-AAAA", 400, "invalid-code"},
		"http public":  {"http://books.example.com", "x", 400, "bad-address"},
		"no address":   {"  ", "x", 400, "bad-address"},
		"credentials":  {"https://u:p@books.example.com", "x", 400, "bad-address"},
		"too old":      {oldServer.URL, "AAAA-AAAA", 502, "too-old"},
		"not hosting":  {stub(`{}`, status(404, "")), "x", 502, "not-hosting"},
		"studio":       {stub(`{"name":"audiobook","mode":"studio"}`, status(404, "")), "x", 502, "not-hosting"},
		"other answer": {stub(hosting, status(403, "")), "x", 502, "not-hosting"},
		"unreachable":  {closed.URL, "x", 502, "unreachable"},
		"bad gateway":  {stub(hosting, status(502, "")), "x", 502, "unreachable"},
		"redirect":     {stub(hosting, http.RedirectHandler(elsewhere.URL, 307).ServeHTTP), "x", 502, "redirected"},
		"no token":     {stub(hosting, status(200, `{}`)), "x", 502, "bad-answer"},
		"bad token":    {stub(hosting, status(200, `{"token":"a b c d e f g h i"}`)), "x", 502, "bad-answer"},
		"not json":     {stub(hosting, status(200, `<html>`)), "x", 502, "bad-answer"},
	} {
		rec := p.connect(t, c.address, c.code)
		if rec.Code != c.status || !strings.Contains(rec.Body.String(), `"code":"`+c.want+`"`) {
			t.Errorf("%s = %d %s", name, rec.Code, rec.Body)
		}
	}
	if redirected {
		t.Error("the redirect was followed")
	}
	if p.token(t) != "" {
		t.Error("something was saved")
	}
}

func TestSettingsThatCannotBeSavedRevokeTheToken(t *testing.T) {
	p := newPairedStudio(t, "fs", "")
	p.studio = p.open(t, publish.ConnectionOptions{Save: func(string, string) error { return os.ErrPermission }}, config.Config{Mode: config.ModeStudio}, &fakeTTS{})
	rec := p.connect(t, p.server.URL, p.code(t))
	if rec.Code != 409 || !strings.Contains(rec.Body.String(), "not-saved") || len(p.studios(t)) != 0 {
		t.Fatalf("connect = %d %s, studios %v", rec.Code, rec.Body, p.studios(t))
	}
}

func TestDisconnectWhenHostingDoesNotAnswer(t *testing.T) {
	p := newPairedStudio(t, "fs", "")
	p.mustConnect(t)
	p.server.Close()
	if st := p.state(t); st.State != publish.StateUnreachable || st.Host == "" {
		t.Fatalf("state = %+v", st)
	}
	rec := call(t, p.studio, http.MethodDelete, "/api/studio/pairing", "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"revoked":false`) || p.token(t) != "" {
		t.Fatalf("disconnect = %d %s", rec.Code, rec.Body)
	}
}

func TestStateWithAnOlderHosting(t *testing.T) {
	p := newPairedStudio(t, "fs", "")
	p.mustConnect(t)
	// A Hosting of before pairing without a shared token has no publish routes at all.
	p.h = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/info" {
			web.WriteJSON(w, http.StatusOK, map[string]string{"name": "audiobook", "mode": "hosting"})
			return
		}
		http.NotFound(w, r)
	})
	if st := p.state(t); st.State != publish.StateTooOld {
		t.Fatalf("state = %+v", st)
	}
	// A proxy whose Hosting is down answers 404 to everything.
	p.h = http.NotFoundHandler()
	if st := p.state(t); st.State != publish.StateUnreachable {
		t.Fatalf("behind a proxy: state = %+v", st)
	}
}

func TestDisconnectThatCannotBeSavedStaysConnected(t *testing.T) {
	p := newPairedStudio(t, "fs", "")
	p.mustConnect(t)
	p.studio = p.open(t, publish.ConnectionOptions{Save: func(string, string) error { return os.ErrPermission }}, config.Config{Mode: config.ModeStudio}, &fakeTTS{})
	rec := call(t, p.studio, http.MethodDelete, "/api/studio/pairing", "")
	if rec.Code != 409 || !strings.Contains(rec.Body.String(), "not-saved") {
		t.Fatalf("disconnect = %d %s", rec.Code, rec.Body)
	}
	if st := p.state(t); st.State != publish.StateConnected || len(p.studios(t)) != 1 {
		t.Fatalf("state = %+v, studios %v", st, p.studios(t))
	}
}

func TestTheEnvironmentWinsOverPairing(t *testing.T) {
	p := newPairedStudio(t, "fs", testToken)
	p.studio = p.open(t, publish.ConnectionOptions{EnvToken: true}, config.Config{Mode: config.ModeStudio}, &fakeTTS{})
	if st := p.state(t); st.State != publish.StateEnvironment {
		t.Fatalf("state = %+v", st)
	}
	for _, rec := range []*httptest.ResponseRecorder{
		p.connect(t, p.server.URL, p.code(t)), call(t, p.studio, http.MethodDelete, "/api/studio/pairing", ""),
	} {
		if rec.Code != 409 || !strings.Contains(rec.Body.String(), "environment") {
			t.Fatalf("= %d %s", rec.Code, rec.Body)
		}
	}
	// With only the address from the environment the form is there and the address is fixed.
	p.studio = p.open(t, publish.ConnectionOptions{EnvURL: p.server.URL}, config.Config{Mode: config.ModeStudio}, &fakeTTS{})
	if st := p.state(t); st.State != publish.StateNotConnected || !st.FixedAddress || st.Address != p.server.URL {
		t.Fatalf("state = %+v", st)
	}
	if rec := p.connect(t, "https://other.example.com", p.code(t)); rec.Code != 204 {
		t.Fatalf("connect = %d %s", rec.Code, rec.Body)
	}
	if saved, _ := config.ReadSettings(p.settings); saved.Values[config.SettingPublishURL] != p.server.URL {
		t.Fatalf("saved address = %v", saved.Values[config.SettingPublishURL])
	}
}

func TestPairingRoutesAreOnlyForThisMachinesOwnPage(t *testing.T) {
	p := newPairedStudio(t, "fs", "")
	lan := p.open(t, publish.ConnectionOptions{}, config.Config{Mode: config.ModeStudio, AllowInsecureLAN: true}, &fakeTTS{})
	// The refusal by address has a code, so that the drawer can say where connecting works.
	byAddress := localRequest(http.MethodGet, "/api/studio/pairing", nil)
	byAddress.Host = "192.168.1.10:9393"
	refused := httptest.NewRecorder()
	lan.ServeHTTP(refused, byAddress)
	if refused.Code != 403 || !strings.Contains(refused.Body.String(), `"code":"loopback-only"`) {
		t.Fatalf("by address = %d %s", refused.Code, refused.Body)
	}
	ask := func(h http.Handler, method, host string, headers map[string]string) int {
		req := localRequest(method, "/api/studio/pairing", strings.NewReader(`{}`))
		req.Host = host
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodDelete} {
		for name, c := range map[string]struct {
			h       http.Handler
			host    string
			headers map[string]string
		}{
			"public name": {p.studio, "studio.example.com", nil},
			"cross-site":  {p.studio, "127.0.0.1:9393", map[string]string{"Sec-Fetch-Site": "cross-site"}},
			"other port":  {p.studio, "127.0.0.1:9393", map[string]string{"Sec-Fetch-Site": "same-site"}},
			"lan name":    {lan, "192.168.1.10:9393", nil},
		} {
			if code := ask(c.h, method, c.host, c.headers); code != 403 {
				t.Errorf("%s %s = %d", method, name, code)
			}
		}
	}
	if code := ask(p.studio, http.MethodPost, "127.0.0.1:9393", map[string]string{"Content-Type": "text/plain"}); code != 415 {
		t.Errorf("form post = %d", code)
	}
}

// A Hosting, or something in front of it, may repeat the code and the token in what it answers. Neither may
// reach the Console, the log or an answer of Studio.
func TestTheTokenAndTheCodeAreShownNowhere(t *testing.T) {
	out := quietLog(t)
	p := newPairedStudio(t, "fs", "")
	var answers strings.Builder
	note := func(rec *httptest.ResponseRecorder) { answers.WriteString(rec.Body.String() + "\n") }

	code := p.code(t)
	echo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.WriteHeader(http.StatusBadRequest)
		_, _ = fmt.Fprintf(w, `{"error":%q,"code":"x"}`, "you sent "+string(body))
	}))
	defer echo.Close()
	note(p.connect(t, echo.URL, code))
	if rec := p.connect(t, p.server.URL, code); rec.Code != 204 {
		t.Fatalf("connect = %d %s", rec.Code, rec.Body)
	}
	token := p.token(t)

	// Hosting repeats the token in every error.
	p.h = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bare := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		status := http.StatusBadRequest
		if strings.HasSuffix(r.URL.Path, "/token") {
			status = http.StatusServiceUnavailable
		}
		web.WriteError(w, status, "bad request with "+bare+" and "+r.Header.Get("Authorization"))
	})
	j := p.publish(t, false)
	if j.State != publish.JobFailed || j.Error == "" {
		t.Fatalf("job = %+v", j)
	}
	answers.WriteString(j.Error + "\n")
	for _, c := range []struct{ method, target string }{
		{http.MethodGet, "/api/studio/pairing"},
		{http.MethodGet, "/api/studio/publish"},
		{http.MethodGet, "/api/studio/books/" + p.bookID + "/publish"},
		{http.MethodDelete, "/api/studio/books/" + p.bookID + "/publish"},
		{http.MethodDelete, "/api/studio/pairing"},
	} {
		note(call(t, p.studio, c.method, c.target, ""))
	}
	// Whatever is reported afterwards is cleaned too.
	p.console.Report(activity.Entry{Kind: "x", Error: "token " + token + " seen", Name: token})
	console, _ := json.Marshal(p.console.Entries())
	for where, text := range map[string]string{"console": string(console), "answers": answers.String(), "log": out.String()} {
		for _, secret := range []string{token, code, strings.ReplaceAll(code, "-", "")} {
			if strings.Contains(text, secret) {
				t.Errorf("%s holds a secret: %s", where, text)
			}
		}
	}
}
