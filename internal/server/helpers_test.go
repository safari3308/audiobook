package server_test

import (
	"bytes"
	"cmp"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/safari3308/audiobook/internal/auth"
	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/config"
	"github.com/safari3308/audiobook/internal/narrate"
	"github.com/safari3308/audiobook/internal/server/studio"
	"github.com/safari3308/audiobook/internal/tts"
)

const (
	publishBase        = "/api/publish/v1"
	maxPairBody        = 4 << 10
	invalidCodeMessage = "This code is not valid. Create a new one on Hosting."
)

var testWeb = fstest.MapFS{
	"index.html":    {Data: []byte("<html>app</html>")},
	"assets/app.js": {Data: []byte("console.log(1)")},
}

// localRequest is a request as the author's browser or curl sends it to Studio. httptest names example.com,
// which Studio refuses (spec 028).
func localRequest(method, target string, body io.Reader) *http.Request {
	r := httptest.NewRequest(method, target, body)
	r.Host = "127.0.0.1:9393"
	return r
}

func do(t *testing.T, h http.Handler, method, target string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, localRequest(method, target, nil))
	return rec
}

func call(t *testing.T, h http.Handler, method, target, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := localRequest(method, target, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func ask(h http.Handler, method, target, host string, hdr map[string]string) (int, string) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	req := localRequest(method, target, nil).WithContext(ctx)
	req.Host = host
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

func getChapter(t *testing.T, h http.Handler, url string) book.OpenChapter {
	t.Helper()
	rec := call(t, h, http.MethodGet, url, "")
	var c book.OpenChapter
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &c) != nil {
		t.Fatalf("get chapter = %d %s", rec.Code, rec.Body)
	}
	return c
}

func textBody(t *testing.T, save book.TextSave) string {
	t.Helper()
	b, err := json.Marshal(save)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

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
	gate     chan struct{}
	length   time.Duration
}

func (f *fakeTTS) Ping(context.Context) error { return f.pingErr }
func (f *fakeTTS) Voices(context.Context, string) ([]tts.Voice, error) {
	return f.voices, f.voiceErr
}
func (f *fakeTTS) CacheScope() string { return "" }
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

type stubIdP struct{ claims auth.Claims }

func (s stubIdP) AuthURL(_ context.Context, state, _, _ string) (string, error) {
	return "https://id.example/authorize?state=" + state, nil
}

func (s stubIdP) Exchange(context.Context, string, string, string) (auth.Claims, error) {
	return s.claims, nil
}

func studioHandler(t *testing.T) (http.Handler, *book.Store) {
	t.Helper()
	store, err := book.NewStore(filepath.Join(t.TempDir(), "books"))
	if err != nil {
		t.Fatal(err)
	}
	return studio.New(config.Config{Mode: config.ModeStudio}, nil, "x", studio.Deps{Books: store}), store
}

func quietLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(prev) })
	return &buf
}

func put(h http.Handler, bookID, body, contentType string) *httptest.ResponseRecorder {
	req := localRequest(http.MethodPut, "/api/progress/"+bookID, strings.NewReader(body))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}
