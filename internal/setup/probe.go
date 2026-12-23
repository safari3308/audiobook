package setup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

const (
	ttsTimeout    = 10 * time.Second
	studioTimeout = 3 * time.Second
	maxAnswer     = 1 << 20
)

// ErrTokenRefused says the TTS service answered, and not with this token.
var ErrTokenRefused = errors.New("the TTS service refused the token")

// errUnreachable says no answer came.
var errUnreachable = errors.New("the TTS service is unreachable")

// CheckTTS asks the service at base for its information and whether it takes the token. No message repeats
// the answer of the service or the token.
//
// The information route is public, so the token is shown to the synthesis route with an empty request: a
// service that takes the token refuses the request as incomplete and synthesizes nothing.
func CheckTTS(ctx context.Context, base, token string) error {
	ctx, cancel := context.WithTimeout(ctx, ttsTimeout)
	defer cancel()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	ask := func(method, path, body string) (int, []byte, error) {
		req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(base, "/")+path, strings.NewReader(body))
		if err != nil {
			return 0, nil, errUnreachable
		}
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := client.Do(req)
		if err != nil {
			return 0, nil, errUnreachable
		}
		defer resp.Body.Close()
		data, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer))
		if err != nil {
			return 0, nil, errUnreachable
		}
		return resp.StatusCode, data, nil
	}
	refused := func(status int) bool { return status == http.StatusUnauthorized || status == http.StatusForbidden }

	status, data, err := ask(http.MethodGet, "/v1/info", "")
	if err != nil {
		return err
	}
	var info map[string]any
	switch {
	case refused(status):
		return ErrTokenRefused
	case status != http.StatusOK:
		return fmt.Errorf("the service at this address answered with status %d", status)
	case json.Unmarshal(data, &info) != nil:
		return errors.New("the service at this address did not answer like a TTS service")
	}
	status, _, err = ask(http.MethodPost, "/v1/audio/speech", "{}")
	if err != nil {
		return err
	}
	switch {
	case refused(status):
		return ErrTokenRefused
	case status != http.StatusBadRequest && status != http.StatusUnprocessableEntity:
		// Only a complaint about the empty request shows that the token got it that far.
		return fmt.Errorf("the service at this address answered the check of the token with status %d", status)
	}
	return nil
}

// StudioAnswers reports whether a Studio runs on the listen address addr. An address that takes the
// connection and then says nothing counts, because copying under a running Studio is the thing to avoid.
func StudioAnswers(ctx context.Context, addr string) bool {
	host, port, err := net.SplitHostPort(addr)
	if err != nil || port == "0" {
		return false
	}
	if ip := net.ParseIP(host); host == "" || (ip != nil && ip.IsUnspecified()) {
		host = "127.0.0.1"
	}
	target := net.JoinHostPort(host, port)

	ctx, cancel := context.WithTimeout(ctx, studioTimeout)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", target)
	if err != nil {
		return false
	}
	_ = conn.Close()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+target+"/api/info", nil)
	if err != nil {
		return false
	}
	resp, err := (&http.Client{Transport: &http.Transport{DisableKeepAlives: true}}).Do(req)
	if err != nil {
		return errors.Is(err, context.DeadlineExceeded)
	}
	defer resp.Body.Close()
	var info struct {
		Mode string `json:"mode"`
	}
	return json.NewDecoder(io.LimitReader(resp.Body, maxAnswer)).Decode(&info) == nil && info.Mode == "studio"
}
