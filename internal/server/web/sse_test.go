package web

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type nonFlushingWriter struct {
	header http.Header
	code   int
	body   strings.Builder
}

func (n *nonFlushingWriter) Header() http.Header {
	if n.header == nil {
		n.header = http.Header{}
	}
	return n.header
}

func (n *nonFlushingWriter) WriteHeader(code int) { n.code = code }

func (n *nonFlushingWriter) Write(p []byte) (int, error) { return n.body.Write(p) }

type failingFlushingWriter struct {
	header  http.Header
	code    int
	flushed int
	err     error
}

func (f *failingFlushingWriter) Header() http.Header {
	if f.header == nil {
		f.header = http.Header{}
	}
	return f.header
}

func (f *failingFlushingWriter) WriteHeader(code int) { f.code = code }

func (f *failingFlushingWriter) Write([]byte) (int, error) { return 0, f.err }

func (f *failingFlushingWriter) Flush() { f.flushed++ }

func TestStartSSEHeadersAndRetry(t *testing.T) {
	rec := httptest.NewRecorder()
	fl, ok := StartSSE(rec, time.Second)
	if !ok || fl == nil {
		t.Fatalf("expected ok flusher, got ok=%v fl=%v", ok, fl)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if got := rec.Header().Get("Content-Type"); got != "text/event-stream" {
		t.Fatalf("Content-Type = %q", got)
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q", got)
	}
	if got := rec.Header().Get("X-Accel-Buffering"); got != "no" {
		t.Fatalf("X-Accel-Buffering = %q", got)
	}
	if got := rec.Body.String(); got != "retry: 1000\n\n" {
		t.Fatalf("body = %q", got)
	}
	if !rec.Flushed {
		t.Fatal("expected response to be flushed")
	}
}

func TestStartSSEWithoutRetry(t *testing.T) {
	rec := httptest.NewRecorder()
	fl, ok := StartSSE(rec, 0)
	if !ok || fl == nil {
		t.Fatal("expected ok flusher")
	}
	if rec.Body.Len() != 0 {
		t.Fatalf("expected empty body without retry, got %q", rec.Body.String())
	}
}

func TestStartSSEUnsupportedWriter(t *testing.T) {
	w := &nonFlushingWriter{}
	fl, ok := StartSSE(w, time.Second)
	if ok || fl != nil {
		t.Fatalf("expected unsupported failure, got ok=%v fl=%v", ok, fl)
	}
	if w.code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", w.code)
	}
	if !strings.Contains(w.body.String(), "streaming is not supported") {
		t.Fatalf("body = %q", w.body.String())
	}
}

func TestStartSSEWriteRetryFailure(t *testing.T) {
	w := &failingFlushingWriter{err: errors.New("broken pipe")}
	fl, ok := StartSSE(w, time.Second)
	if ok || fl != nil {
		t.Fatalf("expected write failure, got ok=%v fl=%v", ok, fl)
	}
}

func TestWriteSSEFrames(t *testing.T) {
	rec := httptest.NewRecorder()
	if !WriteSSEEvent(rec, "moves", map[string]any{"moves": []int{1, 2}}) {
		t.Fatal("WriteSSEEvent failed")
	}
	if !WriteSSEData(rec, "books", []byte("{}")) {
		t.Fatal("WriteSSEData failed")
	}
	if !WriteSSEPing(rec) {
		t.Fatal("WriteSSEPing failed")
	}
	want := "event: moves\ndata: {\"moves\":[1,2]}\n\n" +
		"event: books\ndata: {}\n\n" +
		": ping\n\n"
	if got := rec.Body.String(); got != want {
		t.Fatalf("got:\n%q\nwant:\n%q", got, want)
	}

	// Unmarshalable payload is skipped and returns true.
	if !WriteSSEEvent(rec, "bad", make(chan int)) {
		t.Fatal("expected unmarshalable event to be skipped")
	}
	if got := rec.Body.String(); got != want {
		t.Fatalf("expected body unchanged after skipped event, got %q", got)
	}

	// Write errors return false.
	fail := &failingFlushingWriter{err: errors.New("closed")}
	if WriteSSEData(fail, "books", []byte("{}")) {
		t.Fatal("expected WriteSSEData failure")
	}
	if WriteSSEEvent(fail, "books", map[string]any{}) {
		t.Fatal("expected WriteSSEEvent failure")
	}
	if WriteSSEPing(fail) {
		t.Fatal("expected WriteSSEPing failure")
	}
}
