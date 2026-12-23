package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/safari3308/audiobook/internal/activity"
	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/config"
	"github.com/safari3308/audiobook/internal/narrate"
	"github.com/safari3308/audiobook/internal/tts"
)

func noSleep(context.Context, time.Duration) error { return nil }

const voiceToken = "voice-s3cret-token-0123456789"

type openaiStudio struct {
	h        http.Handler
	store    *book.Store
	mgr      *narrate.Manager
	log      *activity.Log
	settings string
	// models and speech are the statuses the fake service answers with; body is its answer to a failed speech.
	models, speech atomic.Int32
	body           atomic.Value
	sent           atomic.Int32
}

func newOpenAIStudio(t *testing.T) *openaiStudio {
	t.Helper()
	o := &openaiStudio{settings: filepath.Join(t.TempDir(), "config.json")}
	o.models.Store(200)
	o.speech.Store(200)
	o.body.Store("")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		if r.URL.Path == "/v1/models" {
			w.WriteHeader(int(o.models.Load()))
			return
		}
		o.sent.Add(1)
		if code := int(o.speech.Load()); code != 200 {
			w.WriteHeader(code)
			_, _ = w.Write([]byte(o.body.Load().(string)))
			return
		}
		_, _ = w.Write(tinyWAV(2 * time.Second))
	}))
	t.Cleanup(srv.Close)
	store, err := book.NewStore(filepath.Join(t.TempDir(), "books"))
	if err != nil {
		t.Fatal(err)
	}
	voices := config.NewVoiceStore(o.settings)
	client := tts.NewOpenAI(srv.URL, voiceToken, "m", func() ([]tts.Voice, error) {
		list, err := voices.List()
		var out []tts.Voice
		for _, v := range list {
			out = append(out, tts.Voice{ID: v.Code, Languages: v.Languages, DisplayName: v.Name, Source: tts.SourceAdded})
		}
		return out, err
	})
	client.Sleep = noSleep
	cfg := config.Config{Mode: config.ModeStudio, TTSURL: srv.URL, TTSToken: voiceToken}
	o.store, o.mgr, o.log = store, narrate.NewManager(store, client, copyEncoder{}), NewActivity(cfg)
	o.h = New(cfg, nil, "x", Deps{Books: store, Activity: o.log, Narration: &Narration{
		TTS: client, Manager: o.mgr, Voices: voices, FFmpegAvailable: func() bool { return true },
	}})
	return o
}

func (o *openaiStudio) status(t *testing.T) ttsStatus {
	t.Helper()
	rec := call(t, o.h, http.MethodGet, "/api/studio/tts?lang=vi", "")
	var st ttsStatus
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil || rec.Code != 200 {
		t.Fatal(rec.Code, err)
	}
	return st
}

func TestAddedVoiceRoutes(t *testing.T) {
	o := newOpenAIStudio(t)
	const path = "/api/studio/tts/voices"
	if st := o.status(t); st.API != "openai" || !st.Reachable || st.Voices == nil || len(st.Voices) != 0 {
		t.Fatalf("%+v", st)
	}
	expect := func(method, target, body string, code int, want string) {
		t.Helper()
		rec := call(t, o.h, method, target, body)
		if rec.Code != code || !strings.Contains(rec.Body.String(), want) {
			t.Errorf("%s %s %s: %d %s", method, target, body, rec.Code, rec.Body)
		}
	}
	expect("POST", path, `{"code":" Hải Đăng ","languages":["vi"],"name":"Sea"}`, 201, "saved")
	expect("POST", path, `{"code":"en/one","languages":["en"]}`, 201, "saved")
	expect("POST", path, `{"code":"Hải Đăng","languages":["vi"]}`, 409, "already")
	expect("POST", path, `{"code":"x","languages":[]}`, 400, "language")
	expect("POST", path, `{`, 400, "")
	expect("PUT", path, `{`, 400, "")
	expect("PUT", path, `{"code":"none","languages":["vi"]}`, 404, "no added voice")
	expect("PUT", path, `{"code":"Hải Đăng","languages":["vi","en"],"gender":"male"}`, 200, "saved")
	// Every added voice is listed, whatever the language asked for.
	if st := o.status(t); len(st.Voices) != 2 || st.Voices[0].ID != "Hải Đăng" || st.Voices[1].ID != "en/one" {
		t.Fatalf("%+v", st)
	}
	m := newNarrationBook(t, o.store)
	expect("PUT", "/api/studio/books/"+m.ID+"/voice", `{"voice":"Hải Đăng","speed":1}`, 200, "")
	expect("GET", path+"/usage?code=H%E1%BA%A3i%20%C4%90%C4%83ng", "", 200, `"books":1`)
	expect("GET", path+"/usage?code=", "", 200, `"books":0`)
	expect("DELETE", path+"?code=none", "", 404, "")
	expect("DELETE", path+"?code=en%2Fone", "", 200, "saved")

	if err := os.WriteFile(o.settings, []byte(`{"addedVoices":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	expect("POST", path, `{"code":"y","languages":["vi"]}`, 422, "addedVoices")
	if st := o.status(t); !strings.Contains(st.VoicesError, `setting "addedVoices"`) || st.Error != "" || !st.Reachable {
		t.Fatalf("%+v", st)
	}
	expect("POST", "/api/studio/books/"+m.ID+"/narration", "", 400, "addedVoices")
	// The broken file is said whatever the service says.
	o.models.Store(401)
	if st := o.status(t); st.VoicesError == "" || !st.Refused || st.Error == "" {
		t.Fatalf("%+v", st)
	}
}

func TestNoVoiceRoutesForTheAudiobookAPI(t *testing.T) {
	h, _, _ := narrationHandler(t, &fakeTTS{}, true)
	if rec := call(t, h, http.MethodPost, "/api/studio/tts/voices", `{"code":"a","languages":["vi"]}`); rec.Code != 404 {
		t.Fatal(rec.Code, rec.Body)
	}
}

// A removed voice stops the next narration and changes nothing that was narrated.
func TestRemovedVoiceKeepsAudio(t *testing.T) {
	o := newOpenAIStudio(t)
	m := newNarrationBook(t, o.store)
	start := "/api/studio/books/" + m.ID + "/narration"
	if rec := call(t, o.h, http.MethodPost, start, ""); rec.Code != 400 || !strings.Contains(rec.Body.String(), "narrator voice") {
		t.Fatal(rec.Code, rec.Body)
	}
	call(t, o.h, http.MethodPost, "/api/studio/tts/voices", `{"code":"v","languages":["vi"]}`)
	call(t, o.h, http.MethodPut, "/api/studio/books/"+m.ID+"/voice", `{"voice":"v","speed":1}`)
	if rec := call(t, o.h, http.MethodPost, start, ""); rec.Code != 202 {
		t.Fatal(rec.Code, rec.Body)
	}
	o.mgr.Wait()
	before, _ := o.mgr.Chapters(m.ID)
	call(t, o.h, http.MethodDelete, "/api/studio/tts/voices?code=v", "")
	if rec := call(t, o.h, http.MethodPost, start, `{"chapters":["`+m.Chapters[0].ID+`"]}`); rec.Code != 400 || !strings.Contains(rec.Body.String(), "choose a voice") {
		t.Fatal(rec.Code, rec.Body)
	}
	after, _ := o.mgr.Chapters(m.ID)
	man, _ := o.store.Get(m.ID)
	if after[0].State != "ready" || after[0].AudioVersion != before[0].AudioVersion || man.Voice != "v" {
		t.Fatalf("%+v %+v %q", before, after, man.Voice)
	}
}

// The token shows up nowhere, also when the service repeats it.
func TestTokenStaysSecret(t *testing.T) {
	o := newOpenAIStudio(t)
	call(t, o.h, http.MethodPost, "/api/studio/tts/voices", `{"code":"v","languages":["vi"]}`)
	m := newNarrationBook(t, o.store)
	call(t, o.h, http.MethodPut, "/api/studio/books/"+m.ID+"/voice", `{"voice":"v","speed":1}`)
	o.speech.Store(400)
	o.body.Store(`{"error":{"message":"refused Bearer ` + voiceToken + ` / ` + voiceToken + `"}}`)

	var seen strings.Builder
	preview := call(t, o.h, http.MethodPost, "/api/studio/tts/preview", `{"voice":"v","language":"vi","speed":1}`)
	if preview.Code != 400 || !strings.Contains(preview.Body.String(), "refused Bearer") {
		t.Fatal(preview.Code, preview.Body)
	}
	seen.Write(preview.Body.Bytes())
	call(t, o.h, http.MethodPost, "/api/studio/books/"+m.ID+"/narration", "")
	o.mgr.Wait()
	seen.Write(call(t, o.h, http.MethodGet, "/api/studio/books/"+m.ID+"/narration", "").Body.Bytes())
	entries, _ := json.Marshal(o.log.Entries())
	seen.Write(entries)

	o.speech.Store(401)
	o.models.Store(401)
	st := o.status(t)
	if !st.Refused || !st.Reachable || len(st.Voices) != 1 {
		t.Fatalf("%+v", st)
	}
	for _, rec := range []*httptest.ResponseRecorder{
		call(t, o.h, http.MethodPost, "/api/studio/tts/preview", `{"voice":"v","language":"vi","speed":1}`),
		call(t, o.h, http.MethodPost, "/api/studio/books/"+m.ID+"/narration", ""),
	} {
		if !strings.Contains(rec.Body.String(), "refused the token") {
			t.Fatal(rec.Code, rec.Body)
		}
		seen.Write(rec.Body.Bytes())
	}
	if strings.Contains(seen.String(), voiceToken[:10]) {
		t.Fatalf("the token is shown:\n%s", seen.String())
	}
}

func TestOpenAIPreviewErrors(t *testing.T) {
	o := newOpenAIStudio(t)
	preview := func(want int, part string) {
		t.Helper()
		rec := call(t, o.h, http.MethodPost, "/api/studio/tts/preview", `{"voice":"`+strings.Repeat("ă", 100)+`","language":"vi","speed":1}`)
		if rec.Code != want || !strings.Contains(rec.Body.String(), part) {
			t.Errorf("%d %s", rec.Code, rec.Body)
		}
	}
	preview(200, "RIFF")
	o.speech.Store(500)
	o.body.Store(`{"detail":"engine broke"}`)
	preview(502, "engine broke")
	o.speech.Store(400)
	preview(400, "rejected")
}

// A failure to save is in the Console with its cause.
func TestVoiceSaveFailureIsNoted(t *testing.T) {
	o := newOpenAIStudio(t)
	// A folder where the file belongs cannot be read or replaced.
	if err := os.Mkdir(o.settings, 0o700); err != nil {
		t.Fatal(err)
	}
	if rec := call(t, o.h, http.MethodPost, "/api/studio/tts/voices", `{"code":"v","languages":["vi"]}`); rec.Code != 500 {
		t.Fatal(rec.Code, rec.Body)
	}
	for _, e := range o.log.Entries() {
		if e.Error != "" {
			return
		}
	}
	t.Fatalf("no cause in %+v", o.log.Entries())
}

func TestPreviewRejectionWithoutAMessage(t *testing.T) {
	rec := httptest.NewRecorder()
	writePreviewError(rec, &tts.StatusError{Code: 400})
	if strings.Contains(rec.Body.String(), ": \"") || !strings.Contains(rec.Body.String(), `text"`) {
		t.Fatal(rec.Body)
	}
}
