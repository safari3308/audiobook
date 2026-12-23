package setup

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"time"

	"github.com/safari3308/audiobook/internal/tts"
)

const (
	studioTimeout = 3 * time.Second
	maxAnswer     = 1 << 20
)

// ErrTokenRefused says the TTS service answered, and not with this token.
var ErrTokenRefused = tts.ErrRefused

// errUnreachable says no answer came.
var errUnreachable = tts.ErrUnreachable

// CheckTTS asks whether the service is there and takes the token, without synthesizing.
func CheckTTS(ctx context.Context, e tts.Endpoint) error { return tts.Probe(ctx, e) }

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
		Code string `json:"code"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, maxAnswer)).Decode(&info) != nil {
		return false
	}
	// A Studio with sign-in tells nothing about itself without a session.
	return info.Mode == "studio" || resp.StatusCode == http.StatusUnauthorized && info.Code == "signin_required"
}
