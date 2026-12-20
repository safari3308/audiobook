package server

import (
	"context"
	"fmt"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/safari3308/audiobook/internal/config"
	"github.com/safari3308/audiobook/internal/dictionary"
	"github.com/safari3308/audiobook/internal/library"
)

type fakeDict struct {
	err   error
	lang  string
	word  string
	calls int
}

func (f *fakeDict) Lookup(_ context.Context, lang, word string) (dictionary.Entry, error) {
	f.calls++
	f.lang, f.word = lang, word
	if f.err != nil {
		return dictionary.Entry{}, f.err
	}
	return dictionary.Entry{Word: word, Lang: lang, Source: "test", Meanings: []dictionary.Meaning{{PartOfSpeech: "noun", Definitions: []string{"a thing"}}}}, nil
}

func dictHandler(t *testing.T, mode config.Mode, open bool, d Dictionary) http.Handler {
	t.Helper()
	lib, err := library.NewStore(filepath.Join(t.TempDir(), "library"))
	if err != nil {
		t.Fatal(err)
	}
	return New(config.Config{Mode: mode, DevNoAuth: open, DataDir: t.TempDir()}, nil, "x", Deps{Library: lib, Dictionary: d})
}

func TestDictionaryRoute(t *testing.T) {
	f := &fakeDict{}
	h := dictHandler(t, config.ModeHosting, true, f)
	rec := lcall(h, "/api/dictionary?lang=vi&word=m%C3%A8o", nil)
	if rec.Code != 200 || f.lang != "vi" || f.word != "mèo" || rec.Header().Get("Cache-Control") != "private, max-age=86400" {
		t.Fatalf("%d %s lang=%q word=%q", rec.Code, rec.Body, f.lang, f.word)
	}
	for err, want := range map[error]int{
		dictionary.ErrInvalid:     400,
		dictionary.ErrNotFound:    404,
		dictionary.ErrBusy:        429,
		dictionary.ErrUnavailable: 502,
		context.DeadlineExceeded:  502,
	} {
		f.err = err
		if rec := lcall(h, "/api/dictionary?lang=en&word=x", nil); rec.Code != want {
			t.Errorf("%v = %d", err, rec.Code)
		}
	}
}

func TestDictionaryNeedsSignInAndHosting(t *testing.T) {
	f := &fakeDict{}
	if rec := lcall(dictHandler(t, config.ModeHosting, false, f), "/api/dictionary?lang=en&word=x", nil); rec.Code != 401 || f.calls != 0 {
		t.Fatalf("signed out = %d, calls=%d", rec.Code, f.calls)
	}
	if rec := lcall(dictHandler(t, config.ModeStudio, false, f), "/api/dictionary?lang=en&word=x", nil); rec.Code != 404 || f.calls != 0 {
		t.Fatalf("studio = %d", rec.Code)
	}
}

func TestDictionaryLimitsEachListener(t *testing.T) {
	l := newLookupLimiter()
	now := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	l.now = func() time.Time { return now }
	for i := 0; i < 20; i++ {
		if !l.allow("a") {
			t.Fatalf("lookup %d refused inside the burst", i)
		}
	}
	if l.allow("a") {
		t.Fatal("burst exceeded")
	}
	if !l.allow("b") {
		t.Fatal("another Listener was affected")
	}
	now = now.Add(4 * time.Second) // 2 tokens
	if !l.allow("a") || !l.allow("a") || l.allow("a") {
		t.Fatal("refill")
	}
	for i := 0; i < 1100; i++ {
		l.allow(fmt.Sprintf("u%d", i))
	}
	now = now.Add(time.Hour)
	l.allow("new")
	if len(l.buckets) > 5 {
		t.Fatalf("quiet Listeners were kept: %d", len(l.buckets))
	}
}

func TestStaleAnswerIsNotCachedByTheBrowser(t *testing.T) {
	h := dictHandler(t, config.ModeHosting, true, staleDict{})
	if rec := lcall(h, "/api/dictionary?lang=en&word=x", nil); rec.Code != 200 || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("%d %q", rec.Code, rec.Header().Get("Cache-Control"))
	}
}

type staleDict struct{}

func (staleDict) Lookup(context.Context, string, string) (dictionary.Entry, error) {
	return dictionary.Entry{Word: "x", Stale: true}, nil
}
