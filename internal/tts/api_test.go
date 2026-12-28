package tts

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/safari3308/audiobook/internal/activity"
)

const secretToken = "tok-5ecret-VALUE-0123456789"

// testWAV is a WAV of silence. format 1 is PCM and 3 float; placeholder writes the lengths a streaming server
// writes.
func testWAV(rate, channels, bits, format int, placeholder bool) []byte {
	return testWAVOf(100*time.Millisecond, rate, channels, bits, format, placeholder)
}

// speech is long enough for the sentences a check synthesizes.
func speech(rate int, placeholder bool) []byte {
	return testWAVOf(2*time.Second, rate, 1, 16, 1, placeholder)
}

func testWAVOf(d time.Duration, rate, channels, bits, format int, placeholder bool) []byte {
	data := make([]byte, int(int64(rate*channels*bits/8)*int64(d)/int64(time.Second)))
	var b bytes.Buffer
	le := binary.LittleEndian
	u32 := func(v uint32) { _ = binary.Write(&b, le, v) }
	u16 := func(v uint16) { _ = binary.Write(&b, le, v) }
	riff, size := uint32(36+len(data)), uint32(len(data))
	if placeholder {
		riff, size = 0xFFFFFFFF, 0xFFFFFFFF
	}
	b.WriteString("RIFF")
	u32(riff)
	b.WriteString("WAVEfmt ")
	u32(16)
	u16(uint16(format))
	u16(uint16(channels))
	u32(uint32(rate))
	u32(uint32(rate * channels * bits / 8))
	u16(uint16(channels * bits / 8))
	u16(uint16(bits))
	b.WriteString("data")
	u32(size)
	b.Write(data)
	return b.Bytes()
}

type seen struct {
	method, path, auth, body, contentType string
}

// recorded is a server that keeps every request and answers with h.
func recorded(t *testing.T, h http.HandlerFunc) (*httptest.Server, func() []seen) {
	t.Helper()
	var mu sync.Mutex
	var all []seen
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		all = append(all, seen{r.Method, r.URL.RequestURI(), r.Header.Get("Authorization"), string(body), r.Header.Get("Content-Type")})
		mu.Unlock()
		h(w, r)
	}))
	t.Cleanup(s.Close)
	return s, func() []seen { mu.Lock(); defer mu.Unlock(); return append([]seen(nil), all...) }
}

func noSleep(c *conn) { c.Sleep = func(context.Context, time.Duration) error { return nil } }

// The requests of the Audiobook TTS API are pinned byte for byte: a Studio with settings from before there
// were two APIs sends what it always sent.
func TestAudiobookRequestBytes(t *testing.T) {
	s, requests := recorded(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/voices" {
			_, _ = w.Write([]byte(`{"voices":[]}`))
			return
		}
		_, _ = w.Write([]byte("wav"))
	})
	c := New(s.URL, "t")
	ctx := context.Background()
	if _, err := c.Synthesize(ctx, `Xin "chào" <bạn> & tôi.`, "vi", "Hải Đăng", 1); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Synthesize(ctx, "Hi.", "en", "", 1.25); err != nil {
		t.Fatal(err)
	}
	_, _ = c.Voices(ctx, "vi")
	_ = c.Ping(ctx)
	want := []seen{
		{"POST", "/v1/audio/speech", "Bearer t", `{"lang":"vi","speed":1,"text":"Xin \"chào\" \u003cbạn\u003e \u0026 tôi.","voice":"Hải Đăng"}`, "application/json"},
		{"POST", "/v1/audio/speech", "Bearer t", `{"lang":"en","speed":1.25,"text":"Hi."}`, "application/json"},
		{"GET", "/v1/voices?lang=vi", "", "", ""},
		{"GET", "/health", "", "", ""},
	}
	got := requests()
	if len(got) != len(want) {
		t.Fatalf("requests = %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("request %d = %+v, want %+v", i, got[i], want[i])
		}
	}
	if c.CacheScope() != "" {
		t.Fatal("the cache key of this API must not change")
	}
}

func TestBaseURL(t *testing.T) {
	for in, want := range map[string]string{
		"http://h:1":          "http://h:1",
		"http://h:1/":         "http://h:1",
		"http://h:1/v1":       "http://h:1",
		" http://h:1/v1/ ":    "http://h:1",
		"https://h/tts/v1":    "https://h/tts",
		"http://v1":           "http://v1",
		"http://h/v10":        "http://h/v10",
		"http://bad host/v1/": "http://bad host/v1",
	} {
		if got := BaseURL(in); got != want {
			t.Errorf("BaseURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestIsLocalAddress(t *testing.T) {
	for _, a := range []string{"http://127.0.0.1:8000", "http://localhost", "http://[::1]:1", "http://192.168.1.5", "http://10.0.0.1",
		"http://nas", "http://nas.local:8000", "http://box.lan", "http://a.home.arpa", "http://x.internal."} {
		if !IsLocalAddress(a) {
			t.Errorf("%s is local", a)
		}
	}
	for _, a := range []string{"https://tts.example.com", "http://8.8.8.8", "http://[2001:4860:4860::8888]", "://"} {
		if IsLocalAddress(a) {
			t.Errorf("%s is not local", a)
		}
	}
}

func openAI(t *testing.T, h http.HandlerFunc) (*OpenAIClient, func() []seen) {
	t.Helper()
	s, requests := recorded(t, h)
	c := NewOpenAI(s.URL+"/v1", secretToken, "m1", nil)
	noSleep(&c.conn)
	return c, requests
}

func TestOpenAIRequest(t *testing.T) {
	c, requests := openAI(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(testWAV(24000, 1, 16, 1, true))
	})
	a, err := c.Synthesize(context.Background(), "Xin chào.", "vi", "Hải Đăng", 1)
	if err != nil || a.SampleRate != 24000 || a.Duration != 100*time.Millisecond {
		t.Fatalf("%+v %v", a.SampleRate, err)
	}
	if _, err := c.Synthesize(context.Background(), "Hi.", "en", "a voice", 0.75); err != nil {
		t.Fatal(err)
	}
	got := requests()
	want := []string{
		`{"input":"Xin chào.","model":"m1","response_format":"wav","voice":"Hải Đăng"}`,
		`{"input":"Hi.","model":"m1","response_format":"wav","speed":0.75,"voice":"a voice"}`,
	}
	for i := range want {
		if got[i].path != "/v1/audio/speech" || got[i].body != want[i] || got[i].auth != "Bearer "+secretToken {
			t.Errorf("request %d = %+v", i, got[i])
		}
	}
}

func TestOpenAIAnswersThatAreNotTheAudio(t *testing.T) {
	float := testWAV(24000, 1, 32, 3, false)
	for name, tc := range map[string]struct {
		body []byte
		kind string
		want string
	}{
		"stereo": {testWAV(24000, 2, 16, 1, false), "", "a WAV with 2 channels, 16 bits"},
		"8 bit":  {testWAV(24000, 1, 8, 1, false), "", "1 channels, 8 bits"},
		"float":  {float, "", "a WAV with float samples"},
		"a-law":  {testWAV(8000, 1, 8, 6, false), "", "not plain PCM"},
		"mp3":    {[]byte("ID3\x04rest"), "audio/mpeg", "MP3 audio"},
		"mpeg":   {[]byte{0xFF, 0xFB, 0x90}, "", "MP3 audio"},
		"ogg":    {[]byte("OggS..."), "", "Ogg audio"},
		"flac":   {[]byte("fLaC..."), "", "FLAC audio"},
		"empty":  {nil, "audio/wav", "the answer is empty"},
		"html":   {[]byte("<!doctype html><p>" + secretToken), "text/html", "the answer is HTML"},
		"json":   {[]byte(`{"ok":true}`), "application/json", "the answer is JSON"},
		"other":  {[]byte("hello"), "", "not a WAV file"},
		"header": {[]byte("RIFF\x00\x00\x00\x00WAVE"), "", "a damaged WAV"},
		"silent": {testWAV(24000, 1, 16, 1, false)[:44], "", "holds no audio"},
	} {
		c, requests := openAI(t, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", tc.kind)
			_, _ = w.Write(tc.body)
		})
		_, err := c.Synthesize(context.Background(), "A sentence.", "en", "v", 1)
		var fe *FormatError
		if !errors.As(err, &fe) || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "mono 16-bit PCM WAV is needed") {
			t.Errorf("%s: %v", name, err)
		}
		if err != nil && strings.Contains(err.Error(), secretToken) {
			t.Errorf("%s shows the token", name)
		}
		if len(requests()) != 1 {
			t.Errorf("%s was tried %d times", name, len(requests()))
		}
	}
}

func TestOpenAIErrors(t *testing.T) {
	long := "unknown voice. Voices: " + strings.Repeat("Freya, ", 200)
	for name, tc := range map[string]struct {
		status int
		body   string
		want   string
		tries  int
	}{
		"speed":        {400, `{"error":{"message":"only speed 1 is supported","type":"invalid_request_error","param":null,"code":null}}`, "only speed 1 is supported", 1},
		"code number":  {400, `{"error":{"message":"unknown voice 'Nobody'; see GET /v1/voices","type":"invalid_request_error","code":400}}`, "unknown voice 'Nobody'", 1},
		"long message": {400, `{"error":{"message":"` + long + `"}}`, "unknown voice. Voices: Freya", 1},
		"wrong key":    {401, `{"error":{"message":"bad key ` + secretToken + `","code":401}}`, "bad key", 1},
		"echoes text":  {400, `{"error":{"message":"cannot say: This is the text of the Book, word for word."}}`, "answered 400", 1},
		"queue full":   {429, `{"error":{"message":"queue full"}}`, "queue full", attempts},
		"loading":      {503, `{"message":"loading"}`, "loading", attempts},
		"header echo":  {500, "got Authorization: Bearer " + secretToken, "answered 500", attempts},
		"echo at cut":  {400, strings.Repeat("x", maxErrBody-8) + secretToken, "answered 400", 1},
	} {
		c, requests := openAI(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(tc.status)
			_, _ = w.Write([]byte(tc.body))
		})
		_, err := c.Synthesize(context.Background(), "This is the text of the Book, word for word.", "en", "v", 1.25)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v", name, err)
			continue
		}
		var se *StatusError
		if !errors.As(err, &se) || len(se.Body) > maxErrBody {
			t.Errorf("%s: %d bytes", name, len(se.Body))
		}
		if strings.Contains(err.Error(), secretToken[:8]) || strings.Contains(err.Error(), "text of the Book, word") {
			t.Errorf("%s shows too much: %v", name, err)
		}
		if len(requests()) != tc.tries {
			t.Errorf("%s was tried %d times", name, len(requests()))
		}
		if (tc.status == 401) != errors.Is(err, ErrRefused) {
			t.Errorf("%s: refused = %v", name, errors.Is(err, ErrRefused))
		}
	}
}

func TestOpenAIPingAndVoices(t *testing.T) {
	var status atomic.Int32
	c, requests := openAI(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(int(status.Load())) })
	log := activity.New(activity.Secrets{})
	c.Monitor = NewMonitor(log)
	ctx := context.Background()
	for _, ok := range []int32{200, 404, 500} { // no /v1/models is still a service that answers
		status.Store(ok)
		if err := c.Ping(ctx); err != nil {
			t.Fatalf("%d: %v", ok, err)
		}
	}
	if n := len(log.Entries()); n != 0 {
		t.Fatalf("%d entries for a service that answers", n)
	}
	status.Store(401)
	if err := c.Ping(ctx); !errors.Is(err, ErrRefused) {
		t.Fatal(err)
	}
	status.Store(200)
	_ = c.Ping(ctx) // a public list says nothing about the token
	entries := log.Entries()
	if len(entries) != 1 || entries[0].Kind != KindRefused {
		t.Fatalf("%+v", entries)
	}
	if got := requests()[0]; got.method != "GET" || got.path != "/v1/models" || got.auth != "Bearer "+secretToken {
		t.Fatalf("%+v", got)
	}
	if v, err := c.Voices(ctx, "vi"); v != nil || err != nil {
		t.Fatal(v, err)
	}
	gone := NewOpenAI("http://127.0.0.1:1", "", "m", nil)
	if err := gone.Ping(ctx); err == nil {
		t.Fatal("nothing there")
	}
}

func TestCacheScopeTellsServicesApart(t *testing.T) {
	scope := func(url, model string) string { return NewOpenAI(url, "", model, nil).CacheScope() }
	base := scope("http://h:1", "m")
	for _, same := range []string{"http://h:1/v1", "HTTP://H:1/"} {
		if scope(same, "m") != base {
			t.Errorf("%s is the same service", same)
		}
	}
	if base == "" || scope("http://h:2", "m") == base || scope("http://h:1", "n") == base {
		t.Fatal("another engine or address needs another scope")
	}
}

func TestTokenDoesNotFollowARedirect(t *testing.T) {
	other, elsewhere := recorded(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("wav")) })
	s, _ := recorded(t, func(w http.ResponseWriter, r *http.Request) {
		// The same server by another host name.
		http.Redirect(w, r, strings.Replace(other.URL, "127.0.0.1", "localhost", 1)+r.URL.Path, http.StatusTemporaryRedirect)
	})
	if _, err := New(s.URL, secretToken).Synthesize(context.Background(), "a", "en", "", 1); err != nil {
		t.Fatal(err)
	}
	if got := elsewhere(); len(got) != 1 || got[0].auth != "" {
		t.Fatalf("%+v", got)
	}
	loop, _ := recorded(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/"+secretToken, http.StatusTemporaryRedirect)
	})
	c := New(loop.URL, secretToken)
	noSleep(&c.conn)
	if err := c.Ping(context.Background()); err == nil || strings.Contains(err.Error(), secretToken) {
		t.Fatal(err)
	}
}

func TestVoiceFieldsNeverShowTheToken(t *testing.T) {
	s, _ := recorded(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(strings.ReplaceAll(
			`{"voices":[{"id":"T","name":"T","display_name":"T","gender":"T","description":"T","source":"T","languages":["T"],"region":{"T":"T"},"speaking_rate":{"T":1}}]}`,
			`"T"`, `"`+secretToken+`"`)))
	})
	v, err := New(s.URL, secretToken).Voices(context.Background(), "vi")
	if err != nil || len(v) != 1 {
		t.Fatal(v, err)
	}
	if out := strconv.Quote(v[0].ID + v[0].Name + v[0].DisplayName + v[0].Gender + v[0].Description + v[0].Source + strings.Join(v[0].Languages, "")); strings.Contains(out, secretToken) {
		t.Fatal(out)
	}
	for k, r := range v[0].Region {
		if strings.Contains(k+r, secretToken) {
			t.Fatal(v[0].Region)
		}
	}
	for k := range v[0].SpeakingRate {
		if strings.Contains(k, secretToken) {
			t.Fatal(v[0].SpeakingRate)
		}
	}
}

// runCheck gives the lines of a check, as the command prints them.
func runCheck(o CheckOptions) (bool, string) {
	var lines []string
	ok := Check(context.Background(), o, func(r Result, name, detail string) { lines = append(lines, r.String()+" "+name+": "+detail) })
	return ok, strings.Join(lines, "\n")
}

func TestCheckAudiobook(t *testing.T) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost:
			// The body was read by recorded; its length tells the empty request from a real one.
			if r.ContentLength == 2 {
				w.WriteHeader(http.StatusUnprocessableEntity)
				return
			}
			_, _ = w.Write(speech(24000, false))
		case r.URL.Path == "/health":
		case r.URL.Path == "/v1/voices" && r.URL.Query().Get("lang") == "vi":
			_, _ = w.Write([]byte(`{"voices":[{"id":"a"},{"id":"b"}],"default_voices":{"vi":"b"}}`))
		case r.URL.Path == "/v1/voices":
			_, _ = w.Write([]byte(`{"voices":[]}`))
		default:
			http.NotFound(w, r)
		}
	}
	s, _ := recorded(t, handler)
	ok, out := runCheck(CheckOptions{Endpoint: Endpoint{URL: s.URL, Token: secretToken}})
	for _, want := range []string{"passed GET /health", "passed empty request", "passed GET /v1/voices?lang=vi: 2 voice(s)",
		`passed speech in vi, voice "b": mono 16-bit PCM WAV, 24000 Hz, 2.0 s`, "missing GET /v1/voices?lang=en", "missing GET /v1/info (optional)"} {
		if !strings.Contains(out, want) {
			t.Errorf("lacks %q:\n%s", want, out)
		}
	}
	if !ok {
		t.Error("everything required passed")
	}
	if ok, out := runCheck(CheckOptions{Endpoint: Endpoint{URL: s.URL}, Language: "en"}); ok {
		t.Errorf("a language that was asked for has no voice:\n%s", out)
	}
	if ok, out := runCheck(CheckOptions{Endpoint: Endpoint{URL: s.URL}, Language: "en", Voice: "x"}); ok || !strings.Contains(out, `speech in en, voice "x"`) {
		t.Errorf("%v\n%s", ok, out)
	}

	bad, _ := recorded(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health":
		case "/v1/voices":
			if r.URL.Query().Get("lang") == "vi" {
				_, _ = w.Write([]byte(`{"voices":[{"name":"no id"}]}`))
				return
			}
			_, _ = w.Write([]byte("<html>"))
		case "/v1/info":
			_, _ = w.Write([]byte("text " + secretToken))
		default:
			w.WriteHeader(http.StatusOK) // synthesizes on an empty request
		}
	})
	ok, out = runCheck(CheckOptions{Endpoint: Endpoint{URL: bad.URL, Token: secretToken}})
	for _, want := range []string{"failed empty request", "a voice has no id", "failed GET /v1/voices?lang=en: no usable answer", "missing GET /v1/info (optional): the answer is not"} {
		if !strings.Contains(out, want) {
			t.Errorf("lacks %q:\n%s", want, out)
		}
	}
	if ok || strings.Contains(out, secretToken) {
		t.Errorf("%v\n%s", ok, out)
	}

	none, _ := recorded(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health":
		case "/v1/voices":
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(secretToken))
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
	})
	if ok, out := runCheck(CheckOptions{Endpoint: Endpoint{URL: none.URL, Token: secretToken}}); ok || strings.Contains(out, secretToken) {
		t.Errorf("%v\n%s", ok, out)
	}
	empty, _ := recorded(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/voices":
			_, _ = w.Write([]byte(`{"voices":[]}`))
		case "/v1/audio/speech":
			w.WriteHeader(http.StatusBadRequest)
		}
	})
	if ok, out := runCheck(CheckOptions{Endpoint: Endpoint{URL: empty.URL}}); ok || !strings.Contains(out, "lists no voice") {
		t.Errorf("%v\n%s", ok, out)
	}
	if ok, out := runCheck(CheckOptions{Endpoint: Endpoint{URL: "http://127.0.0.1:1"}}); ok || !strings.Contains(out, "unreachable") {
		t.Errorf("%v\n%s", ok, out)
	}
}

func TestCheckOpenAI(t *testing.T) {
	s, requests := recorded(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/audio/speech" {
			_, _ = w.Write(speech(48000, true))
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+secretToken {
			w.WriteHeader(http.StatusUnauthorized)
		}
	})
	e := Endpoint{API: APIOpenAI, URL: s.URL, Token: secretToken, Model: "m"}
	added := []CheckVoice{{ID: "first", Languages: []string{"vi"}}, {ID: "second", Languages: []string{"en"}}}
	ok, out := runCheck(CheckOptions{Endpoint: e, Added: added})
	if !ok || !strings.Contains(out, `speech in vi, voice "first": mono 16-bit PCM WAV, 48000 Hz`) || strings.Contains(out, "speech in en") {
		t.Fatalf("%v\n%s", ok, out)
	}
	if ok, out = runCheck(CheckOptions{Endpoint: e, Added: added, Voice: "second"}); !ok || !strings.Contains(out, `speech in en, voice "second"`) {
		t.Fatalf("%v\n%s", ok, out)
	}
	if ok, out = runCheck(CheckOptions{Endpoint: e, Voice: "new"}); !ok || !strings.Contains(out, "speech in vi") || !strings.Contains(out, "speech in en") {
		t.Fatalf("%v\n%s", ok, out)
	}
	if ok, out = runCheck(CheckOptions{Endpoint: e, Voice: "new", Language: "en"}); !ok || strings.Contains(out, "speech in vi") {
		t.Fatalf("%v\n%s", ok, out)
	}
	if ok, out = runCheck(CheckOptions{Endpoint: e}); ok || !strings.Contains(out, "failed voice") {
		t.Fatalf("%v\n%s", ok, out)
	}
	noModel := e
	noModel.Model = ""
	if ok, out = runCheck(CheckOptions{Endpoint: noModel, Voice: "v"}); ok || !strings.Contains(out, "failed model") {
		t.Fatalf("%v\n%s", ok, out)
	}
	wrong := e
	wrong.Token = "another-token"
	if ok, out = runCheck(CheckOptions{Endpoint: wrong, Voice: "v"}); ok || !strings.Contains(out, "refused the token") {
		t.Fatalf("%v\n%s", ok, out)
	}
	before := len(requests())
	wrong.URL = "http://127.0.0.1:1"
	if ok, out = runCheck(CheckOptions{Endpoint: wrong, Voice: "v"}); ok || strings.Contains(out, "speech") || len(requests()) != before {
		t.Fatalf("%v\n%s", ok, out)
	}
}

// A proxy that sends http to https, or to another port, on the same host keeps the token; another host name and
// the way back to http do not.
func TestRedirectKeepsTheTokenOnTheSameHost(t *testing.T) {
	request := func(raw string) *http.Request {
		r := httptest.NewRequest(http.MethodPost, raw, nil)
		r.Header.Set("Authorization", "Bearer t")
		return r
	}
	for _, tc := range []struct {
		to   string
		via  []string
		kept bool
	}{
		{"https://tts.example.com/x", []string{"http://tts.example.com/x"}, true},
		{"https://TTS.example.com:8443/x", []string{"http://tts.example.com/x"}, true},
		{"http://tts.example.com:81/x", []string{"http://tts.example.com/x"}, true},
		{"https://other.example.com/x", []string{"http://tts.example.com/x"}, false},
		{"https://a.tts.example.com/x", []string{"https://tts.example.com/x"}, false},
		{"http://tts.example.com/x", []string{"https://tts.example.com/x"}, false},
		{"http://tts.example.com/y", []string{"http://tts.example.com/x", "https://tts.example.com/x"}, false},
	} {
		var via []*http.Request
		for _, v := range tc.via {
			via = append(via, request(v))
		}
		r := request(tc.to)
		if err := keepTokenHome(r, via); err != nil || (r.Header.Get("Authorization") != "") != tc.kept {
			t.Errorf("%v to %s: %q %v", tc.via, tc.to, r.Header.Get("Authorization"), err)
		}
	}
}

// A token that is written another way in a URL or a voice field is not shown either.
func TestEscapedTokenStaysSecret(t *testing.T) {
	const token = "se cret+to/ken=Ă%9"
	loop, _ := recorded(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", (&url.URL{Path: "/" + token}).EscapedPath())
		w.WriteHeader(http.StatusTemporaryRedirect)
	})
	c := New(loop.URL, token)
	noSleep(&c.conn)
	for _, err := range []error{c.Ping(context.Background()), func() error {
		_, err := c.Synthesize(context.Background(), "a", "en", "", 1)
		return err
	}()} {
		if err == nil || strings.Contains(err.Error(), "cret") {
			t.Errorf("%v", err)
		}
	}
	for _, written := range []string{url.QueryEscape(token), url.PathEscape(token)} {
		s, _ := recorded(t, func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"voices":[{"id":"a","name":"` + written + `"}]}`))
		})
		v, err := New(s.URL, token).Voices(context.Background(), "vi")
		if err != nil || strings.Contains(v[0].Name, "cret") {
			t.Errorf("%+v %v", v, err)
		}
	}
}

// Audio that narration would refuse does not pass the check.
func TestCheckRefusesAudioThatIsTooShort(t *testing.T) {
	s, _ := recorded(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(testWAV(24000, 1, 16, 1, false)) })
	ok, out := runCheck(CheckOptions{Endpoint: Endpoint{API: APIOpenAI, URL: s.URL, Model: "m"}, Voice: "v", Language: "en"})
	if ok || !strings.Contains(out, "too short") {
		t.Fatalf("%v\n%s", ok, out)
	}
}

// Vocadock lists its engines; other services name one engine and model.
func TestCheckInfoNamesTheEngines(t *testing.T) {
	for info, want := range map[string]string{
		`{"engine":"tone-service","model":"sine"}`: "passed GET /v1/info (optional): tone-service sine\n",
		`{"sample_rate":48000,"engines":[{"id":"vieneu","model":"v3turbo","state":"loaded"},{"id":"phonon","model":"phonon","state":"idle"}]}`: "passed GET /v1/info (optional): vieneu v3turbo (loaded), phonon phonon (idle)\n",
		`{"engines":[{"id":"vieneu"}]}`: "passed GET /v1/info (optional): vieneu\n",
	} {
		s, _ := recorded(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/v1/info" {
				_, _ = w.Write([]byte(info))
				return
			}
			http.NotFound(w, r)
		})
		c := &checker{conn: newConn(s.URL, secretToken)}
		var out strings.Builder
		c.report = func(r Result, name, detail string) { fmt.Fprintf(&out, "%s %s: %s\n", r, name, detail) }
		c.info(context.Background())
		if out.String() != want {
			t.Errorf("%s: %q, want %q", info, out.String(), want)
		}
	}
}
