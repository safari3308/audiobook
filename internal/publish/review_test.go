package publish

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/safari3308/audiobook/internal/library"
)

func TestHostingIsAskedAboutTheTokenOnlyAfterABrokenConnection(t *testing.T) {
	var asked atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked.Add(1)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	c := NewPairedClient(srv.URL, "a-token-of-this-studio")
	broken := &url.Error{Op: "Put", URL: srv.URL, Err: io.ErrUnexpectedEOF}

	for name, err := range map[string]error{"a local file": errors.New("open audio: permission denied"), "an answer": &statusError{code: 500}} {
		if refusedBy(context.Background(), c, err) || asked.Load() != 0 {
			t.Fatalf("%s: Hosting was asked %d times", name, asked.Load())
		}
	}
	over, cancel := context.WithCancel(context.Background())
	cancel()
	if refusedBy(over, c, broken) || asked.Load() != 0 {
		t.Fatalf("after the job ended Hosting was asked %d times", asked.Load())
	}
	if !refusedBy(context.Background(), c, broken) || asked.Load() != 1 {
		t.Fatalf("a broken connection: asked %d times", asked.Load())
	}
}

func TestTheTokenIsCutFromTheBookThatIsAlreadyThere(t *testing.T) {
	const token = "a-token-of-this-studio"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"existing":{"id":"` + token + `","title":"` + token + `"}}`))
	}))
	defer srv.Close()
	err := NewPairedClient(srv.URL, token).jsonCall(context.Background(), http.MethodPost, "/books", library.Summary{}, nil)
	var ex *ExistsError
	if !errors.As(err, &ex) || strings.Contains(ex.Existing.ID+ex.Existing.Title, token) {
		t.Fatalf("err = %v, existing = %+v", err, ex)
	}
}
