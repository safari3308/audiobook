package dictionary

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const freeJSON = `[{"word":"run","phonetic":"/rʌn/","phonetics":[],"meanings":[
 {"partOfSpeech":"verb","definitions":[{"definition":"To move <b>fast</b> on foot.","example":"I run daily."},{"definition":"To operate."}]},
 {"partOfSpeech":"noun","definitions":[{"definition":"An act of running."}]}]}]`

const wiktJSON = `{"vi":[{"partOfSpeech":"Noun","language":"Vietnamese","definitions":[
 {"definition":"<a href=\"/wiki/cat\">cat</a> &amp; feline","examples":["<i>con mèo</i> đen"]}]}],
 "en":[{"partOfSpeech":"Noun","language":"English","definitions":[{"definition":"wrong language"}]}]}`

type fixture struct {
	svc   *Service
	calls atomic.Int32
	en    func(w http.ResponseWriter, r *http.Request)
	vi    func(w http.ResponseWriter, r *http.Request)
	now   time.Time
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{now: time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)}
	f.en = func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(freeJSON)) }
	f.vi = func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(wiktJSON)) }
	enSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.calls.Add(1)
		f.en(w, r)
	}))
	viSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.calls.Add(1)
		f.vi(w, r)
	}))
	t.Cleanup(enSrv.Close)
	t.Cleanup(viSrv.Close)
	s, err := Open(filepath.Join(t.TempDir(), "d.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	s.enBase, s.viBase = enSrv.URL+"/", viSrv.URL+"/"
	s.now = func() time.Time { return f.now }
	f.svc = s
	return f
}

func TestNormalize(t *testing.T) {
	ok := map[[2]string]string{
		{"en", "  Run, "}:       "run",
		{"en", "“Don’t”"}:       "don’t",
		{"en", "well-known"}:    "well-known",
		{"vi", "Con  mèo"}:      "", // two spaces: invalid
		{"vi", "Con mèo"}:       "con mèo",
		{"vi", "mèo."}:          "mèo",
		{"vi", "e\u0302\u0301"}: "ế", // decomposed input becomes NFC
	}
	for in, want := range ok {
		got, err := Normalize(in[0], in[1])
		if want == "" {
			if !errors.Is(err, ErrInvalid) {
				t.Errorf("%v: err = %v", in, err)
			}
			continue
		}
		if err != nil || got != want {
			t.Errorf("%v = %q, %v", in, got, err)
		}
	}
	for _, in := range [][2]string{{"fr", "a"}, {"en", ""}, {"en", "..."}, {"en", "12345"}, {"en", "\u0301"}, {"en", "a b"}, {"en", "a/b"}, {"en", "a/b/../x"}, {"vi", "a b c d"}, {"en", strings.Repeat("a", 49)}, {"en", "a\x00b"}} {
		if _, err := Normalize(in[0], in[1]); !errors.Is(err, ErrInvalid) {
			t.Errorf("%v accepted", in)
		}
	}
}

func TestEnglishLookupParsesAndCaches(t *testing.T) {
	f := newFixture(t)
	e, err := f.svc.Lookup(context.Background(), "en", "Run")
	if err != nil {
		t.Fatal(err)
	}
	if e.Word != "run" || e.Phonetic != "/rʌn/" || len(e.Meanings) != 2 || e.Meanings[0].Definitions[0] != "To move fast on foot." || e.Meanings[0].Example != "I run daily." {
		t.Fatalf("entry = %+v", e)
	}
	if _, err := f.svc.Lookup(context.Background(), "en", "run"); err != nil || f.calls.Load() != 1 {
		t.Fatalf("second lookup went upstream: calls=%d err=%v", f.calls.Load(), err)
	}
}

func TestVietnameseLookupKeepsOnlyVietnamese(t *testing.T) {
	f := newFixture(t)
	e, err := f.svc.Lookup(context.Background(), "vi", "con mèo")
	if err != nil {
		t.Fatal(err)
	}
	if e.Source != "en.wiktionary.org" || len(e.Meanings) != 1 || e.Meanings[0].Definitions[0] != "cat & feline" || e.Meanings[0].Example != "con mèo đen" {
		t.Fatalf("entry = %+v", e)
	}
}

func TestNotFoundIsCachedForADay(t *testing.T) {
	f := newFixture(t)
	f.en = func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) }
	for i := 0; i < 2; i++ {
		if _, err := f.svc.Lookup(context.Background(), "en", "zzzz"); !errors.Is(err, ErrNotFound) {
			t.Fatalf("err = %v", err)
		}
	}
	if f.calls.Load() != 1 {
		t.Fatalf("calls = %d", f.calls.Load())
	}
	f.now = f.now.Add(25 * time.Hour)
	_, _ = f.svc.Lookup(context.Background(), "en", "zzzz")
	if f.calls.Load() != 2 {
		t.Fatalf("expired not-found was not asked again: %d", f.calls.Load())
	}
}

func TestExpiredNotFoundIsNotServedWhenSourceFails(t *testing.T) {
	f := newFixture(t)
	f.en = func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) }
	_, _ = f.svc.Lookup(context.Background(), "en", "zzzz")
	f.now = f.now.Add(25 * time.Hour)
	f.en = func(w http.ResponseWriter, r *http.Request) { http.Error(w, "down", 500) }
	if _, err := f.svc.Lookup(context.Background(), "en", "zzzz"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("err = %v", err)
	}
}

func TestPanicInAParserReleasesWaiters(t *testing.T) {
	f := newFixture(t)
	f.svc.client = &http.Client{Transport: panicTransport{}}
	if _, err := f.svc.Lookup(context.Background(), "en", "run"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("err = %v", err)
	}
	f.svc.client = &http.Client{}
	if _, err := f.svc.Lookup(context.Background(), "en", "run"); err != nil {
		t.Fatalf("a later lookup of the same word hung or failed: %v", err)
	}
}

type panicTransport struct{}

func (panicTransport) RoundTrip(*http.Request) (*http.Response, error) { panic("boom") }

func TestPruneRemovesExpiredAndCapsRows(t *testing.T) {
	f := newFixture(t)
	for _, w := range []string{"aa", "bb"} {
		_, _ = f.svc.Lookup(context.Background(), "en", w)
	}
	f.en = func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) }
	_, _ = f.svc.Lookup(context.Background(), "en", "missing")
	count := func() (n int) {
		_ = f.svc.db.QueryRow(`SELECT count(*) FROM dictionary`).Scan(&n)
		return
	}
	if count() != 3 {
		t.Fatalf("rows = %d", count())
	}
	f.now = f.now.Add(2 * time.Hour)
	f.svc.prune(context.Background()) // too soon after the first? lastPrune is zero, so it runs
	if count() != 3 {
		t.Fatalf("fresh rows were removed: %d", count())
	}
	f.now = f.now.Add(26 * time.Hour)
	f.svc.prune(context.Background())
	if n := count(); n != 2 {
		t.Fatalf("expired not-found row kept: %d", n)
	}
	f.now = f.now.Add(40 * 24 * time.Hour)
	f.svc.prune(context.Background())
	if count() != 0 {
		t.Fatalf("expired rows kept: %d", count())
	}
}

func TestEmptyDefinitionsAreNotFound(t *testing.T) {
	f := newFixture(t)
	f.en = func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`[{"word":"x","meanings":[]}]`)) }
	if _, err := f.svc.Lookup(context.Background(), "en", "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
}

func TestStaleEntryServedWhenSourceFails(t *testing.T) {
	f := newFixture(t)
	if _, err := f.svc.Lookup(context.Background(), "en", "run"); err != nil {
		t.Fatal(err)
	}
	f.now = f.now.Add(31 * 24 * time.Hour)
	f.en = func(w http.ResponseWriter, r *http.Request) { http.Error(w, "down", 500) }
	e, err := f.svc.Lookup(context.Background(), "en", "run")
	if err != nil || e.Word != "run" || !e.Stale {
		t.Fatalf("stale = %+v, %v", e, err)
	}
	if _, err := f.svc.Lookup(context.Background(), "en", "other"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("uncached = %v", err)
	}
}

func TestBadUpstreamAnswers(t *testing.T) {
	f := newFixture(t)
	for name, h := range map[string]func(http.ResponseWriter, *http.Request){
		"garbage":  func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("<html>")) },
		"redirect": func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "http://evil.example/", 302) },
		"huge":     func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(strings.Repeat("a", maxBody+10))) },
	} {
		f.en = h
		if _, err := f.svc.Lookup(context.Background(), "en", "w"+name); !errors.Is(err, ErrUnavailable) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	// Nothing was cached from the failures.
	f.en = func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(freeJSON)) }
	if _, err := f.svc.Lookup(context.Background(), "en", "wgarbage"); err != nil {
		t.Fatal(err)
	}
}

func TestConcurrentLookupsShareOneCall(t *testing.T) {
	f := newFixture(t)
	release := make(chan struct{})
	f.en = func(w http.ResponseWriter, r *http.Request) {
		<-release
		_, _ = w.Write([]byte(freeJSON))
	}
	var wg sync.WaitGroup
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := f.svc.Lookup(context.Background(), "en", "run"); err != nil {
				t.Error(err)
			}
		}()
	}
	time.Sleep(100 * time.Millisecond)
	close(release)
	wg.Wait()
	if f.calls.Load() != 1 {
		t.Fatalf("upstream calls = %d", f.calls.Load())
	}
}

func TestUpstreamBudget(t *testing.T) {
	f := newFixture(t)
	f.svc.tokens, f.svc.burst, f.svc.rate = 2, 2, 1
	for i, w := range []string{"aa", "bb", "cc"} {
		_, err := f.svc.Lookup(context.Background(), "en", w)
		if (i < 2) != (err == nil) {
			t.Fatalf("%s: err = %v", w, err)
		}
		if i == 2 && !errors.Is(err, ErrBusy) {
			t.Fatalf("err = %v", err)
		}
	}
	f.now = f.now.Add(3 * time.Second)
	if _, err := f.svc.Lookup(context.Background(), "en", "cc"); err != nil {
		t.Fatalf("budget did not refill: %v", err)
	}
}

func TestWaiterCanGiveUp(t *testing.T) {
	f := newFixture(t)
	release := make(chan struct{})
	f.en = func(w http.ResponseWriter, r *http.Request) { <-release; _, _ = w.Write([]byte(freeJSON)) }
	go f.svc.Lookup(context.Background(), "en", "run") //nolint:errcheck
	time.Sleep(50 * time.Millisecond)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := f.svc.Lookup(ctx, "en", "run"); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	close(release)
}

func TestOpenErrorsAndPlainTruncates(t *testing.T) {
	if _, err := Open(filepath.Join(t.TempDir(), "no", "such", "d.db")); err == nil {
		t.Fatal("bad path accepted")
	}
	if got := plain(strings.Repeat("é", 500)); len([]rune(got)) != maxDefRunes+1 || !strings.HasSuffix(got, "…") {
		t.Fatalf("len = %d", len([]rune(got)))
	}
	if got := plain("&lt;script&gt;x&lt;/script&gt; a < b <b>bold</b> &amp; more"); got != "x a < b bold & more" {
		t.Fatalf("plain = %q", got)
	}
	// A "?" in the directory name must not be read as a connection option.
	odd, err := Open(filepath.Join(t.TempDir(), "a?b#c", "d.db"))
	if err == nil {
		odd.Close()
	}
	if _, err := parseFreeDictionary("x", []byte("{")); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	if _, err := parseWiktionary("x", "vi", []byte("[")); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
}
