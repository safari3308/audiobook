package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/narrate"
	"github.com/safari3308/audiobook/internal/tts"
)

const token = "example-token-value"

type copyEncoder struct{}

func (copyEncoder) Encode(_ context.Context, _ narrate.PCM, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	return os.WriteFile(dst, []byte("audio"), 0o600)
}

// The example must keep passing `audiobook tts check`, which runs tts.Check.
func TestPassesTheCheck(t *testing.T) {
	srv := httptest.NewServer(handler(token))
	defer srv.Close()
	var lines []string
	ok := tts.Check(context.Background(), tts.CheckOptions{Endpoint: tts.Endpoint{URL: srv.URL, Token: token}},
		func(r tts.Result, name, detail string) { lines = append(lines, r.String()+" "+name+": "+detail) })
	all := strings.Join(lines, "\n")
	if !ok || strings.Contains(all, "failed") || strings.Contains(all, "missing") {
		t.Fatalf("check:\n%s", all)
	}
	if err := tts.Probe(context.Background(), tts.Endpoint{URL: srv.URL + "/v1", Token: "wrong"}); err == nil {
		t.Fatal("a wrong token was taken")
	}
}

func TestNarratesABook(t *testing.T) {
	srv := httptest.NewServer(handler(token))
	defer srv.Close()
	store, err := book.NewStore(filepath.Join(t.TempDir(), "books"))
	if err != nil {
		t.Fatal(err)
	}
	m, err := store.Create(book.NewBook{Title: "T", Language: "en", Chapters: []book.NewChapter{
		{Title: "One", Paragraphs: []book.RawParagraph{{Kind: book.KindText, Text: "A first sentence. A second one."}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	mgr := narrate.NewManager(store, tts.New(srv.URL, token), copyEncoder{})
	if _, err := mgr.SetVoice(m.ID, "high", 1.25); err != nil {
		t.Fatal(err)
	}
	if err := mgr.Start(m.ID, nil); err != nil {
		t.Fatal(err)
	}
	mgr.Wait()
	chapters, err := mgr.Chapters(m.ID)
	if err != nil || len(chapters) != 1 || chapters[0].State != "ready" || chapters[0].DurationSeconds <= 0 {
		t.Fatalf("%v %+v job %+v", err, chapters, mgr.Job(m.ID))
	}
}

func TestRefusals(t *testing.T) {
	h := handler("")
	for body, want := range map[string]int{
		"{}": 400, "no json": 400, `{"text":"a","voice":"nobody"}`: 400, `{"text":"a","speed":9}`: 400,
		`{"text":"a","later":true}`: 200,
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/audio/speech", strings.NewReader(body)))
		if rec.Code != want {
			t.Errorf("%s: %d", body, rec.Code)
		}
	}
}
