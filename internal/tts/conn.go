package tts

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/safari3308/audiobook/internal/activity"
)

// maxErrRead is how much of an answer that failed is read. It is more than is shown (maxErrBody), so that the
// message of a long JSON error is still found.
const maxErrRead = 32 << 10

// conn is what both clients share: the address, the token, the retries and what is kept out of errors.
type conn struct {
	base  string
	token string
	http  *http.Client
	// Monitor, when set, is told how every request went.
	Monitor *Monitor
	// Sleep is replaced in tests so backoff does not slow them down.
	Sleep func(context.Context, time.Duration) error
}

func newConn(baseURL, token string) conn {
	return conn{
		base: BaseURL(baseURL), token: token,
		http:  &http.Client{Timeout: RequestTimeout, CheckRedirect: keepTokenHome},
		Sleep: sleepCtx,
	}
}

// keepTokenHome follows redirects, and leaves the token out of a request that goes to another host name or
// from https back to http. A proxy that sends http to https on the same host keeps it.
func keepTokenHome(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("stopped after 10 redirects")
	}
	secure := slices.ContainsFunc(via, func(r *http.Request) bool { return r.URL.Scheme == "https" })
	if !strings.EqualFold(req.URL.Hostname(), via[0].URL.Hostname()) || secure && req.URL.Scheme != "https" {
		req.Header.Del("Authorization")
	}
	return nil
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func (c *conn) do(ctx context.Context, method, path string, body any, auth bool) (*http.Response, error) {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, rd)
	if err != nil {
		return nil, c.redactError(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if auth && c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	kind := probeListing
	switch {
	case path == modelsPath:
		kind = probeModels
	case auth:
		kind = probeAuthed
	case path == "/health":
		kind = probeHealth
	}
	t := c.Monitor.begin(kind)
	resp, err := c.http.Do(req)
	c.Monitor.end(ctx, t, resp, err)
	if err != nil {
		return nil, c.redactError(err)
	}
	return resp, nil
}

// retry calls once until it succeeds, fails for good or has been tried attempts times.
func (c *conn) retry(ctx context.Context, once func() (Audio, error)) (Audio, error) {
	var last error
	for i := 0; i < attempts; i++ {
		if i > 0 {
			retried(ctx, i+1, last)
			if err := c.Sleep(ctx, time.Duration(1<<(2*(i-1)))*time.Second); err != nil {
				return Audio{}, err
			}
		}
		a, err := once()
		if err == nil {
			return a, nil
		}
		last = err
		if ctx.Err() != nil {
			return Audio{}, ctx.Err()
		}
		var se *StatusError
		if errors.As(err, &se) && !se.Retryable() {
			return Audio{}, err
		}
		var fe *FormatError
		if errors.As(err, &fe) {
			return Audio{}, err
		}
	}
	return Audio{}, last
}

func readAudio(resp *http.Response) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxWAVBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxWAVBytes {
		return nil, errors.New("tts service returned an oversized audio file")
	}
	return data, nil
}

// statusError is the failed answer as it may be shown: without the sent text and without the token.
func (c *conn) statusError(resp *http.Response, sent string) *StatusError {
	b, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrRead))
	// The token goes first: shortening could cut it in two, and half a token is not recognised.
	body := c.redact(safeBody(string(b), sent))
	if len(body) > maxErrBody {
		cut := maxErrBody
		for cut > 0 && !utf8.RuneStart(body[cut]) {
			cut--
		}
		body = body[:cut]
	}
	return &StatusError{Code: resp.StatusCode, Body: strings.TrimSpace(body)}
}

// redact removes the token, however it is written, from a text that came from outside.
func (c *conn) redact(s string) string {
	if c.token == "" || s == "" {
		return s
	}
	return activity.Hide(c.token, s)
}

// redactError keeps an error as it is unless it repeats the token, however it is written.
func (c *conn) redactError(err error) error {
	msg := err.Error()
	if clean := c.redact(msg); clean != msg {
		return errors.New(clean)
	}
	return err
}

// hide removes the token from what the service says about a voice.
func (c *conn) hide(v Voice) Voice {
	clean := c.redact
	v.ID, v.Name, v.Gender, v.Description = clean(v.ID), clean(v.Name), clean(v.Gender), clean(v.Description)
	v.DisplayName, v.Source = clean(v.DisplayName), clean(v.Source)
	for i, l := range v.Languages {
		v.Languages[i] = clean(l)
	}
	region := map[string]string{}
	for k, r := range v.Region {
		region[clean(k)] = clean(r)
	}
	if v.Region != nil {
		v.Region = region
	}
	for k, r := range v.SpeakingRate {
		if ck := clean(k); ck != k {
			delete(v.SpeakingRate, k)
			v.SpeakingRate[ck] = r
		}
	}
	return v
}
