package studio

import (
	"cmp"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/safari3308/audiobook/internal/book"
	studiocfg "github.com/safari3308/audiobook/internal/config/studio"
	"github.com/safari3308/audiobook/internal/narrate"
	"github.com/safari3308/audiobook/internal/tts"
)

func tinyWAV(d time.Duration) []byte {
	const rate = 8000
	data := make([]byte, int(d.Seconds()*rate)*2)
	h := make([]byte, 44)
	copy(h, "RIFF")
	binary.LittleEndian.PutUint32(h[4:], uint32(36+len(data)))
	copy(h[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(h[16:], 16)
	binary.LittleEndian.PutUint16(h[20:], 1)
	binary.LittleEndian.PutUint16(h[22:], 1)
	binary.LittleEndian.PutUint32(h[24:], rate)
	binary.LittleEndian.PutUint32(h[28:], rate*2)
	binary.LittleEndian.PutUint16(h[32:], 2)
	binary.LittleEndian.PutUint16(h[34:], 16)
	copy(h[36:], "data")
	binary.LittleEndian.PutUint32(h[40:], uint32(len(data)))
	return append(h, data...)
}

type fakeTTS struct {
	pingErr  error
	voices   []tts.Voice
	voiceErr error
	synthErr error
	// gate, when set, holds every Synthesize call until it is closed.
	gate chan struct{}
	// length is how long the audio of every call is; a second when unset.
	length time.Duration
}

func (f *fakeTTS) Ping(context.Context) error { return f.pingErr }
func (f *fakeTTS) Voices(context.Context, string) ([]tts.Voice, error) {
	return f.voices, f.voiceErr
}
func (f *fakeTTS) Synthesize(ctx context.Context, _, _, _ string, _ float64) (tts.Audio, error) {
	if f.gate != nil {
		select {
		case <-f.gate:
		case <-ctx.Done():
			return tts.Audio{}, ctx.Err()
		}
	}
	if f.synthErr != nil {
		return tts.Audio{}, f.synthErr
	}
	return tts.Audio{WAV: tinyWAV(cmp.Or(f.length, time.Second))}, nil
}

type copyEncoder struct{}

func (copyEncoder) Encode(_ context.Context, _ narrate.PCM, dst string) error {
	_ = os.MkdirAll(filepath.Dir(dst), 0o700)
	return os.WriteFile(dst, []byte("m4a-bytes"), 0o600)
}

func narrationHandler(t *testing.T, ft *fakeTTS, ffmpeg bool) (http.Handler, *book.Store, *narrate.Manager) {
	t.Helper()
	store, err := book.NewStore(filepath.Join(t.TempDir(), "books"))
	if err != nil {
		t.Fatal(err)
	}
	mgr := narrate.NewManager(store, ft, copyEncoder{})
	deps := Deps{Books: store, Narration: &Narration{TTS: ft, Manager: mgr, FFmpegAvailable: func() bool { return ffmpeg }}}
	return New(studiocfg.Config{}, nil, "x", deps), store, mgr
}

func newNarrationBook(t *testing.T, store *book.Store) book.Manifest {
	t.Helper()
	m, err := store.Create(book.NewBook{Title: "T", Language: "vi", Chapters: []book.NewChapter{
		{Title: "Một", Paragraphs: []book.RawParagraph{{Kind: book.KindText, Text: "Tôi đi học. Trời mưa."}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestTTSStatus(t *testing.T) {
	ft := &fakeTTS{voices: []tts.Voice{{ID: "a", Languages: []string{"vi"}}, {ID: "b", Languages: []string{"en"}}}}
	h, _, _ := narrationHandler(t, ft, true)
	rec := call(t, h, http.MethodGet, "/api/studio/tts?lang=vi", "")
	var st ttsStatus
	_ = json.Unmarshal(rec.Body.Bytes(), &st)
	if rec.Code != 200 || !st.Reachable || !st.FFmpeg || len(st.Voices) != 1 || st.Voices[0].ID != "a" {
		t.Fatalf("%d %+v", rec.Code, st)
	}
	if rec = call(t, h, http.MethodGet, "/api/studio/tts?lang=xx", ""); rec.Code != 400 {
		t.Fatalf("bad lang = %d", rec.Code)
	}

	ft.pingErr = errors.New("down")
	rec = call(t, h, http.MethodGet, "/api/studio/tts", "")
	st = ttsStatus{}
	_ = json.Unmarshal(rec.Body.Bytes(), &st)
	if st.Reachable || st.Error == "" || st.Voices == nil || strings.Contains(rec.Body.String(), "down") {
		t.Fatalf("unreachable = %+v %s", st, rec.Body)
	}
	ft.pingErr, ft.voiceErr = nil, errors.New("boom")
	rec = call(t, h, http.MethodGet, "/api/studio/tts", "")
	if !strings.Contains(rec.Body.String(), "did not return its voices") {
		t.Fatalf("voice error = %s", rec.Body)
	}
}

func TestPreview(t *testing.T) {
	ft := &fakeTTS{}
	h, _, _ := narrationHandler(t, ft, true)
	rec := call(t, h, http.MethodPost, "/api/studio/tts/preview", `{"voice":"Hải Đăng","language":"vi","speed":1}`)
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "audio/wav" || !strings.HasPrefix(rec.Body.String(), "RIFF") {
		t.Fatalf("%d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	for _, body := range []string{
		`{"voice":"","language":"vi","speed":1}`, `{"voice":"a","language":"fr","speed":1}`,
		`{"voice":"a","language":"vi","speed":3}`, `{"voice":"a","language":"vi","speed":0}`,
		`{"voice":"` + strings.Repeat("x", 101) + `","language":"vi","speed":1}`, `bad`,
	} {
		if rec := call(t, h, http.MethodPost, "/api/studio/tts/preview", body); rec.Code != 400 {
			t.Errorf("%s = %d", body, rec.Code)
		}
	}
	ft.synthErr = &tts.StatusError{Code: 400, Body: "no such voice"}
	if rec := call(t, h, http.MethodPost, "/api/studio/tts/preview", `{"voice":"a","language":"vi","speed":1}`); rec.Code != 400 {
		t.Fatalf("service 400 = %d", rec.Code)
	}
	ft.synthErr = errors.New("secret internal detail")
	rec = call(t, h, http.MethodPost, "/api/studio/tts/preview", `{"voice":"a","language":"en","speed":1}`)
	if rec.Code != 502 || strings.Contains(rec.Body.String(), "secret") {
		t.Fatalf("service failure = %d %s", rec.Code, rec.Body)
	}
}

func TestVoiceAndNarrationFlow(t *testing.T) {
	h, store, mgr := narrationHandler(t, &fakeTTS{}, true)
	bk := newNarrationBook(t, store)
	base := "/api/studio/books/" + bk.ID

	if rec := call(t, h, http.MethodPost, base+"/narration", ""); rec.Code != 400 || !strings.Contains(rec.Body.String(), "voice") {
		t.Fatalf("no voice = %d %s", rec.Code, rec.Body)
	}
	if rec := call(t, h, http.MethodPut, base+"/voice", `{"voice":"Hải Đăng","speed":9}`); rec.Code != 400 {
		t.Fatalf("bad speed = %d", rec.Code)
	}
	if rec := call(t, h, http.MethodPut, base+"/voice", `{"voice":"`+strings.Repeat("x", 101)+`","speed":1}`); rec.Code != 400 {
		t.Fatalf("long voice = %d", rec.Code)
	}
	if rec := call(t, h, http.MethodPut, base+"/voice", `{`); rec.Code != 400 {
		t.Fatalf("bad json = %d", rec.Code)
	}
	if rec := call(t, h, http.MethodPut, "/api/studio/books/aaaaaaaaaaaa/voice", `{"voice":"a","speed":1}`); rec.Code != 404 {
		t.Fatalf("unknown book = %d", rec.Code)
	}
	rec := call(t, h, http.MethodPut, base+"/voice", `{"voice":"Hải Đăng","speed":1.2}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"voice":"Hải Đăng"`) || !strings.Contains(rec.Body.String(), `"speed":1.2`) {
		t.Fatalf("voice = %d %s", rec.Code, rec.Body)
	}

	if rec = call(t, h, http.MethodPost, base+"/narration", `{"chapters":["aaaaaaaaaaaa"]}`); rec.Code != 400 {
		t.Fatalf("unknown chapter = %d", rec.Code)
	}
	if rec = call(t, h, http.MethodPost, base+"/narration", `{"replace":true}`); rec.Code != 400 {
		t.Fatalf("replace without chapters = %d", rec.Code)
	}
	if rec = call(t, h, http.MethodPost, base+"/narration", `{"chapters":["aaaaaaaaaaaa"],"replace":true}`); rec.Code != 400 {
		t.Fatalf("replace unknown chapter = %d", rec.Code)
	}
	if rec = call(t, h, http.MethodPost, base+"/narration", `{`); rec.Code != 400 {
		t.Fatalf("bad body = %d", rec.Code)
	}
	if rec = call(t, h, http.MethodPost, base+"/narration", ""); rec.Code != 202 {
		t.Fatalf("start = %d %s", rec.Code, rec.Body)
	}
	mgr.Wait()

	rec = call(t, h, http.MethodGet, base+"/narration", "")
	var out struct {
		Job      *narrate.Job            `json:"job"`
		Chapters []narrate.ChapterStatus `json:"chapters"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if rec.Code != 200 || out.Job == nil || out.Job.State != narrate.JobDone || len(out.Chapters) != 1 || out.Chapters[0].State != "ready" {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}

	cid := bk.Chapters[0].ID
	rec = call(t, h, http.MethodGet, base+"/chapters/"+cid+"/audio/1", "")
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "audio/mp4" || rec.Body.String() != "m4a-bytes" {
		t.Fatalf("audio = %d %q %q", rec.Code, rec.Header().Get("Content-Type"), rec.Body)
	}
	for _, target := range []string{
		base + "/chapters/" + cid + "/audio/2", base + "/chapters/" + cid + "/audio/x",
		base + "/chapters/..%2f..%2fbook/audio/1", "/api/studio/books/aaaaaaaaaaaa/chapters/" + cid + "/audio/1",
	} {
		if rec := call(t, h, http.MethodGet, target, ""); rec.Code != 404 {
			t.Errorf("GET %s = %d", target, rec.Code)
		}
	}
	if rec := call(t, h, http.MethodGet, "/api/studio/books/aaaaaaaaaaaa/narration", ""); rec.Code != 404 {
		t.Fatalf("narration of unknown book = %d", rec.Code)
	}
}

// Narrating a Chapter again must reach the browser: its audio is revalidated, and the version the player puts
// in the URL changes in both the narration status and the Preview.
func TestNarratedAudioIsNeverStale(t *testing.T) {
	h, store, mgr := narrationHandler(t, &fakeTTS{}, true)
	bk := newNarrationBook(t, store)
	if _, err := store.SetVoice(bk.ID, "v", 1); err != nil {
		t.Fatal(err)
	}
	base := "/api/studio/books/" + bk.ID
	chapter := base + "/chapters/" + bk.Chapters[0].ID
	versions := func() (string, string) {
		var n struct {
			Chapters []struct{ AudioVersion string }
		}
		_ = json.Unmarshal(call(t, h, http.MethodGet, base+"/narration", "").Body.Bytes(), &n)
		var p struct{ AudioVersion string }
		_ = json.Unmarshal(call(t, h, http.MethodGet, chapter+"/preview", "").Body.Bytes(), &p)
		return n.Chapters[0].AudioVersion, p.AudioVersion
	}
	narrate := func() string {
		if rec := call(t, h, http.MethodPost, base+"/narration", ""); rec.Code != 202 {
			t.Fatalf("start = %d %s", rec.Code, rec.Body)
		}
		mgr.Wait()
		v, p := versions()
		if v == "" || v != p {
			t.Fatalf("versions = %q and %q", v, p)
		}
		return v
	}

	first := narrate()
	audio := func(header, value string) *httptest.ResponseRecorder {
		req := localRequest(http.MethodGet, chapter+"/audio/1?v="+first, nil)
		if header != "" {
			req.Header.Set(header, value)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	full := audio("", "")
	if full.Code != 200 || full.Header().Get("Cache-Control") != "private, no-cache" {
		t.Fatalf("audio = %d %q", full.Code, full.Header().Get("Cache-Control"))
	}
	if rec := audio("Range", "bytes=0-2"); rec.Code != 206 || rec.Body.String() != "m4a" || rec.Header().Get("Cache-Control") != "private, no-cache" {
		t.Fatalf("range = %d %q", rec.Code, rec.Body)
	}
	if rec := audio("If-Modified-Since", full.Header().Get("Last-Modified")); rec.Code != 304 {
		t.Fatalf("conditional = %d", rec.Code)
	}

	if rec := call(t, h, http.MethodDelete, chapter+"/narration/audio", ""); rec.Code != 200 {
		t.Fatalf("clear = %d", rec.Code)
	}
	if v, p := versions(); v != "" || p != "" {
		t.Fatalf("versions without audio = %q and %q", v, p)
	}
	if second := narrate(); second == first {
		t.Fatalf("version did not change: %q", second)
	}
}

func TestStartPreconditionsAndCancel(t *testing.T) {
	ft := &fakeTTS{}
	h, store, _ := narrationHandler(t, ft, false)
	bk := newNarrationBook(t, store)
	base := "/api/studio/books/" + bk.ID
	_, _ = store.SetVoice(bk.ID, "v", 1)
	if rec := call(t, h, http.MethodPost, base+"/narration", ""); rec.Code != 400 || !strings.Contains(rec.Body.String(), "ffmpeg") {
		t.Fatalf("no ffmpeg = %d %s", rec.Code, rec.Body)
	}

	h2, store2, _ := narrationHandler(t, &fakeTTS{pingErr: errors.New("down")}, true)
	bk2 := newNarrationBook(t, store2)
	_, _ = store2.SetVoice(bk2.ID, "v", 1)
	if rec := call(t, h2, http.MethodPost, "/api/studio/books/"+bk2.ID+"/narration", ""); rec.Code != 400 || !strings.Contains(rec.Body.String(), "not reachable") {
		t.Fatalf("tts down = %d %s", rec.Code, rec.Body)
	}

	if rec := call(t, h, http.MethodDelete, base+"/narration", ""); rec.Code != 204 {
		t.Fatalf("cancel with no job = %d", rec.Code)
	}
	if rec := call(t, h, http.MethodDelete, "/api/studio/books/aaaaaaaaaaaa/narration", ""); rec.Code != 404 {
		t.Fatalf("cancel unknown = %d", rec.Code)
	}
}

func TestBusyReturns409(t *testing.T) {
	gate := make(chan struct{})
	ft := &gatedTTS{gate: gate}
	store, _ := book.NewStore(filepath.Join(t.TempDir(), "books"))
	mgr := narrate.NewManager(store, ft, copyEncoder{})
	h := New(studiocfg.Config{}, nil, "x", Deps{Books: store,
		Narration: &Narration{TTS: ft, Manager: mgr, FFmpegAvailable: func() bool { return true }}})
	bk := newNarrationBook(t, store)
	_, _ = store.SetVoice(bk.ID, "v", 1)
	base := "/api/studio/books/" + bk.ID + "/narration"
	if rec := call(t, h, http.MethodPost, base, ""); rec.Code != 202 {
		t.Fatalf("start = %d", rec.Code)
	}
	if rec := call(t, h, http.MethodPost, base, ""); rec.Code != 409 {
		t.Fatalf("second start = %d", rec.Code)
	}
	if rec := call(t, h, http.MethodDelete, base, ""); rec.Code != 204 {
		t.Fatalf("cancel = %d", rec.Code)
	}
	mgr.Wait()
	if j := mgr.Job(bk.ID); j.State != narrate.JobCancelled {
		t.Fatalf("job = %+v", j)
	}
}

type gatedTTS struct{ gate chan struct{} }

func (g *gatedTTS) Ping(context.Context) error                          { return nil }
func (g *gatedTTS) Voices(context.Context, string) ([]tts.Voice, error) { return nil, nil }
func (g *gatedTTS) Synthesize(ctx context.Context, _, _, _ string, _ float64) (tts.Audio, error) {
	select {
	case <-g.gate:
		return tts.Audio{WAV: tinyWAV(time.Second)}, nil
	case <-ctx.Done():
		return tts.Audio{}, ctx.Err()
	}
}

func TestNarrationRoutesAbsentWithoutDeps(t *testing.T) {
	h, _ := studioHandler(t)
	if rec := call(t, h, http.MethodGet, "/api/studio/tts", ""); rec.Code != 404 {
		t.Fatalf("tts status without deps = %d", rec.Code)
	}
	_ = httptest.NewRecorder
}

func TestChapterPreview(t *testing.T) {
	h, store, mgr := narrationHandler(t, &fakeTTS{}, true)
	bk := newNarrationBook(t, store)
	base := "/api/studio/books/" + bk.ID
	cid := bk.Chapters[0].ID
	type preview struct {
		State           string  `json:"state"`
		DurationSeconds float64 `json:"durationSeconds"`
		Parts           []struct {
			Index int `json:"index"`
		} `json:"parts"`
		Sentences []struct {
			ID    string  `json:"id"`
			Start float64 `json:"start"`
			End   float64 `json:"end"`
		} `json:"sentences"`
	}
	get := func(target string) (int, preview) {
		rec := call(t, h, http.MethodGet, target, "")
		var p preview
		_ = json.Unmarshal(rec.Body.Bytes(), &p)
		return rec.Code, p
	}

	if code, p := get(base + "/chapters/" + cid + "/preview"); code != 200 || p.State != "none" || len(p.Parts) != 0 || p.Sentences == nil {
		t.Fatalf("before narration = %d %+v", code, p)
	}
	_ = call(t, h, http.MethodPut, base+"/voice", `{"voice":"Hải Đăng","speed":1}`)
	_ = call(t, h, http.MethodPost, base+"/narration", "")
	mgr.Wait()
	code, p := get(base + "/chapters/" + cid + "/preview")
	if code != 200 || p.State != "ready" || len(p.Parts) != 1 || p.Parts[0].Index != 1 || len(p.Sentences) != 2 || p.DurationSeconds <= 0 {
		t.Fatalf("after narration = %d %+v", code, p)
	}
	if p.Sentences[1].Start < p.Sentences[0].End-1e-9 {
		t.Fatalf("sentences overlap: %+v", p.Sentences)
	}

	// Editing the text makes the audio stale but still previewable.
	if err := editParagraph(store, bk.ID, cid, 0, "Trời nắng."); err != nil {
		t.Fatalf("edit = %v", err)
	}
	if _, p = get(base + "/chapters/" + cid + "/preview"); p.State != "stale" || len(p.Parts) != 1 {
		t.Fatalf("after edit = %+v", p)
	}

	// A damaged timing entry hides the audio instead of failing the request.
	if _, err := store.DB().Exec(`UPDATE narration_parts SET timing_json = '{' WHERE book_id = ? AND chapter_id = ? AND part_index = 1`, bk.ID, cid); err != nil {
		t.Fatal(err)
	}
	if code, p = get(base + "/chapters/" + cid + "/preview"); code != 200 || p.State != "none" || len(p.Parts) != 0 {
		t.Fatalf("damaged timing = %d %+v", code, p)
	}
	if _, err := store.DB().Exec(`UPDATE narration_parts SET file = '../bad' WHERE book_id = ? AND chapter_id = ? AND part_index = 1`, bk.ID, cid); err != nil {
		t.Fatal(err)
	}
	if code, p = get(base + "/chapters/" + cid + "/preview"); code != 200 || p.State != "none" {
		t.Fatalf("damaged record = %d %+v", code, p)
	}
	if _, err := store.DB().Exec(`UPDATE narration_parts SET file = ?, timing_json = '' WHERE book_id = ? AND chapter_id = ? AND part_index = 1`, cid+"-01.m4a", bk.ID, cid); err != nil {
		t.Fatal(err)
	}
	if code, p = get(base + "/chapters/" + cid + "/preview"); code != 200 || p.State != "none" {
		t.Fatalf("missing timing = %d %+v", code, p)
	}

	for _, target := range []string{base + "/chapters/aaaaaaaaaaaa/preview", "/api/studio/books/aaaaaaaaaaaa/chapters/" + cid + "/preview"} {
		if rec := call(t, h, http.MethodGet, target, ""); rec.Code != 404 {
			t.Fatalf("%s = %d", target, rec.Code)
		}
	}
}

func TestClearEndpointsAndVoiceGuard(t *testing.T) {
	ft := &fakeTTS{}
	h, store, mgr := narrationHandler(t, ft, true)
	bk := newNarrationBook(t, store)
	_, _ = store.SetVoice(bk.ID, "a", 1)
	cid := bk.Chapters[0].ID
	base := "/api/studio/books/" + bk.ID
	if rec := call(t, h, http.MethodPost, base+"/narration", `{}`); rec.Code != 202 {
		t.Fatalf("start = %d %s", rec.Code, rec.Body)
	}
	mgr.Wait()

	rec := call(t, h, http.MethodGet, base+"/narration/storage", "")
	var st narrate.Storage
	_ = json.Unmarshal(rec.Body.Bytes(), &st)
	if rec.Code != 200 || st.AudioChapters != 1 || st.CacheBytes <= 0 || !st.Chapters[cid].HasAudio {
		t.Fatalf("storage = %d %s", rec.Code, rec.Body)
	}
	var c narrate.Cleared
	rec = call(t, h, http.MethodDelete, base+"/narration/cache", "")
	_ = json.Unmarshal(rec.Body.Bytes(), &c)
	if rec.Code != 200 || c.Bytes != st.CacheBytes {
		t.Fatalf("clear cache = %d %s", rec.Code, rec.Body)
	}
	rec = call(t, h, http.MethodDelete, base+"/chapters/"+cid+"/narration/audio", "")
	_ = json.Unmarshal(rec.Body.Bytes(), &c)
	if rec.Code != 200 || c.Chapters != 1 {
		t.Fatalf("clear chapter = %d %s", rec.Code, rec.Body)
	}
	if rec = call(t, h, http.MethodDelete, base+"/chapters/..%2F..%2Fetc/narration/audio", ""); rec.Code != 404 {
		t.Fatalf("bad chapter id = %d", rec.Code)
	}
	if rec = call(t, h, http.MethodDelete, "/api/studio/books/nope/narration/audio", ""); rec.Code != 404 {
		t.Fatalf("unknown book = %d", rec.Code)
	}
	if rec = call(t, h, http.MethodDelete, base+"/narration/audio", ""); rec.Code != 200 {
		t.Fatalf("clear audio = %d %s", rec.Code, rec.Body)
	}

	// While a job runs, every clear and a voice change answer 409.
	ft.gate = make(chan struct{})
	if rec := call(t, h, http.MethodPost, base+"/narration", `{}`); rec.Code != 202 {
		t.Fatalf("start = %d", rec.Code)
	}
	for _, r := range [][2]string{
		{http.MethodDelete, base + "/narration/audio"}, {http.MethodDelete, base + "/narration/cache"},
		{http.MethodDelete, base + "/chapters/" + cid + "/narration/audio"},
	} {
		if rec := call(t, h, r[0], r[1], ""); rec.Code != 409 {
			t.Errorf("%s %s = %d", r[0], r[1], rec.Code)
		}
	}
	if rec := call(t, h, http.MethodPut, base+"/voice", `{"voice":"b","speed":1}`); rec.Code != 409 {
		t.Fatalf("voice during a job = %d", rec.Code)
	}
	close(ft.gate)
	mgr.Wait()
	if rec := call(t, h, http.MethodPut, base+"/voice", `{"voice":"b","speed":1}`); rec.Code != 200 {
		t.Fatalf("voice after the job = %d", rec.Code)
	}
}

func TestClearAudioIsRefusedWhileAPublishRuns(t *testing.T) {
	ft := &fakeTTS{}
	store, err := book.NewStore(filepath.Join(t.TempDir(), "books"))
	if err != nil {
		t.Fatal(err)
	}
	mgr := narrate.NewManager(store, ft, copyEncoder{})
	publishing := true
	n := &Narration{TTS: ft, Manager: mgr, FFmpegAvailable: func() bool { return true }, PublishRunning: func(string) bool { return publishing }}
	h := New(studiocfg.Config{}, nil, "x", Deps{Books: store, Narration: n})
	bk := newNarrationBook(t, store)
	base := "/api/studio/books/" + bk.ID
	for _, p := range []string{base + "/narration/audio", base + "/chapters/" + bk.Chapters[0].ID + "/narration/audio"} {
		if rec := call(t, h, http.MethodDelete, p, ""); rec.Code != 409 {
			t.Errorf("%s during publish = %d", p, rec.Code)
		}
	}
	if rec := call(t, h, http.MethodDelete, base+"/narration/cache", ""); rec.Code != 200 {
		t.Fatalf("the cache is not published, clearing it must work: %d", rec.Code)
	}
	publishing = false
	if rec := call(t, h, http.MethodDelete, base+"/narration/audio", ""); rec.Code != 200 {
		t.Fatalf("after the publish = %d", rec.Code)
	}
	rec := call(t, h, http.MethodGet, base+"/chapters/"+bk.Chapters[0].ID+"/narration/storage", "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"hasAudio":false`) {
		t.Fatalf("chapter storage = %d %s", rec.Code, rec.Body)
	}
	if rec := call(t, h, http.MethodGet, base+"/chapters/nope/narration/storage", ""); rec.Code != 404 {
		t.Fatalf("bad id = %d", rec.Code)
	}
}

func (f *fakeTTS) CacheScope() string { return "" }

func (g *gatedTTS) CacheScope() string { return "" }
