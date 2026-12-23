package setup

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/safari3308/audiobook/internal/tts"
)

// fakeTTS behaves like a service of the Audiobook TTS API: liveness is public and speech needs the token.
func fakeTTS(t *testing.T, token string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health":
			_, _ = w.Write([]byte(`{"status":"ok"}`))
		case "/v1/audio/speech":
			if r.Header.Get("Authorization") != "Bearer "+token {
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte("you sent " + r.Header.Get("Authorization")))
				return
			}
			w.WriteHeader(http.StatusUnprocessableEntity)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// speech is a service that gives its information and answers speech with status.
func speech(status int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			return
		}
		if status == http.StatusFound {
			w.Header().Set("Location", "/elsewhere")
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(secret))
	}
}

func at(url, token string) tts.Endpoint { return tts.Endpoint{URL: url, Token: token} }

func TestCheckTTS(t *testing.T) {
	ctx := context.Background()
	srv := fakeTTS(t, secret)
	if err := CheckTTS(ctx, at(srv.URL, secret)); err != nil {
		t.Fatal(err)
	}
	if err := CheckTTS(ctx, at(srv.URL, "wrong")); !errors.Is(err, ErrTokenRefused) {
		t.Fatal(err)
	}
	bad := httptest.NewServer(speech(http.StatusBadRequest))
	defer bad.Close()
	if err := CheckTTS(ctx, at(bad.URL, secret)); err != nil {
		t.Fatal(err)
	}
	for name, h := range map[string]http.HandlerFunc{
		"refused at health": func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusUnauthorized) },
		"status":            func(w http.ResponseWriter, _ *http.Request) { http.Error(w, secret, 500) },
		"not a service":     func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("<html>" + secret)) },
		"redirect": func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "http://127.0.0.1:1/"+secret, http.StatusFound)
		},
		"redirect at speech": speech(http.StatusFound),
		"no speech route":    speech(http.StatusNotFound),
		"wrong method":       speech(http.StatusMethodNotAllowed),
		"broken":             speech(http.StatusInternalServerError),
		"not ready":          speech(http.StatusServiceUnavailable),
		"synthesized":        speech(http.StatusOK),
		"cut off at speech": func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/v1/info" {
				_, _ = w.Write([]byte(`{}`))
				return
			}
			panic(http.ErrAbortHandler)
		},
	} {
		s := httptest.NewServer(h)
		err := CheckTTS(ctx, at(s.URL, secret))
		s.Close()
		if err == nil || strings.Contains(err.Error(), secret) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, base := range []string{"http://127.0.0.1:1", "http://bad host", "http://h:" + secret} {
		if err := CheckTTS(ctx, at(base, secret)); !errors.Is(err, errUnreachable) {
			t.Errorf("%s: %v", base, err)
		}
	}
}

func TestCheckOpenAI(t *testing.T) {
	ctx := context.Background()
	for status, want := range map[int]error{200: nil, 404: nil, 500: nil, 302: nil, 401: ErrTokenRefused, 403: ErrTokenRefused} {
		var asked []string
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			asked = append(asked, r.Method+" "+r.URL.Path+" "+r.Header.Get("Authorization"))
			w.Header().Set("Location", "http://127.0.0.1:1/elsewhere")
			w.WriteHeader(status)
		}))
		err := CheckTTS(ctx, tts.Endpoint{API: tts.APIOpenAI, URL: s.URL + "/v1/", Token: secret})
		s.Close()
		if !errors.Is(err, want) || (want == nil && err != nil) {
			t.Errorf("%d: %v", status, err)
		}
		if len(asked) != 1 || asked[0] != "GET /v1/models Bearer "+secret {
			t.Errorf("%d: asked %q", status, asked)
		}
	}
	if err := CheckTTS(ctx, tts.Endpoint{API: tts.APIOpenAI, URL: "http://127.0.0.1:1"}); !errors.Is(err, errUnreachable) {
		t.Error(err)
	}
}

func TestStudioAnswers(t *testing.T) {
	ctx := context.Background()
	answer := func(body string) string {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(body)) }))
		t.Cleanup(s.Close)
		return strings.TrimPrefix(s.URL, "http://")
	}
	studio := answer(`{"mode":"studio"}`)
	if !StudioAnswers(ctx, studio) {
		t.Fatal("a Studio was not seen")
	}
	_, port, _ := net.SplitHostPort(studio)
	if !StudioAnswers(ctx, "0.0.0.0:"+port) || !StudioAnswers(ctx, ":"+port) {
		t.Fatal("a Studio on every interface was not seen")
	}
	for _, addr := range []string{answer(`{"mode":"hosting"}`), answer("hello"), "127.0.0.1:1", "127.0.0.1:0", "bad"} {
		if StudioAnswers(ctx, addr) {
			t.Errorf("%s counted as a Studio", addr)
		}
	}
	// Something that takes the connection and stays silent counts.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	short, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
	defer cancel()
	if !StudioAnswers(short, ln.Addr().String()) {
		t.Fatal("a silent listener must count")
	}
}

func TestTTYOnPipes(t *testing.T) {
	inR, inW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	outR, outW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = inR.Close(); _ = outR.Close(); _ = outW.Close() }()
	tty := TTY{In: inR, Out: outW}
	if tty.IsTerminal() {
		t.Fatal("a pipe is no terminal")
	}
	if _, err := tty.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
	if _, err := tty.Secret(context.Background(), "p"); err == nil {
		t.Fatal("a secret cannot be hidden on a pipe")
	}
	if _, err := inW.WriteString("one\r\ntwo\nrest"); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"one", "two"} {
		got, err := tty.Line(context.Background(), "q: ")
		if err != nil || got != want {
			t.Fatal(got, err)
		}
	}
	_ = inW.Close()
	if _, err := tty.Line(context.Background(), "q: "); err == nil {
		t.Fatal("an unfinished line at the end is not an answer")
	}

	blocked, hold, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = hold.Close(); _ = blocked.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	waiting := TTY{In: blocked, Out: outW}
	if _, err := waiting.Line(ctx, "q: "); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	if _, err := waiting.Line(ctx, "q: "); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}

func TestAStudioWithSignInAnswers(t *testing.T) {
	for code, want := range map[string]bool{"signin_required": true, "other": false} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"code":"` + code + `"}`))
		}))
		if got := StudioAnswers(context.Background(), srv.Listener.Addr().String()); got != want {
			t.Errorf("%s: %v", code, got)
		}
		srv.Close()
	}
}
