// Package tts is a small client for vieneu-tts-service (HTTP).
package tts

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	// RequestTimeout is the watchdog for one synthesis request.
	RequestTimeout = 180 * time.Second
	maxWAVBytes    = 64 << 20
	maxErrBody     = 512
	attempts       = 3
)

// Voice is one Narrator Voice offered by the service, as Studio's API passes it on. Everything after
// Languages is optional: older services do not send it.
type Voice struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Gender      string   `json:"gender"`
	Description string   `json:"description"`
	Languages   []string `json:"languages"`
	// DisplayName is the name to show; ID stays what is saved and sent for synthesis.
	DisplayName string `json:"displayName,omitempty"`
	// Region is the accent per language, e.g. "vi": "south".
	Region map[string]string `json:"region,omitempty"`
	// SpeakingRate is per language: syllables per second for vi, words per second for en.
	SpeakingRate map[string]float64 `json:"speakingRate,omitempty"`
	// Source tells the author's own voices ("service", "bundle") from the built-in ones.
	Source string `json:"source,omitempty"`
	// Default marks the service's default voice for the language that was asked for.
	Default bool `json:"default,omitempty"`
}

// wireVoice is a voice as the service sends it.
type wireVoice struct {
	ID           string             `json:"id"`
	Name         string             `json:"name"`
	Gender       string             `json:"gender"`
	Description  string             `json:"description"`
	Languages    []string           `json:"languages"`
	DisplayName  string             `json:"display_name"`
	Region       map[string]string  `json:"region"`
	SpeakingRate map[string]float64 `json:"speaking_rate"`
	Source       string             `json:"source"`
}

func (w wireVoice) voice(defaultID string) Voice {
	return Voice{
		ID: w.ID, Name: w.Name, Gender: w.Gender, Description: w.Description, Languages: w.Languages,
		DisplayName: w.DisplayName, Region: w.Region, SpeakingRate: w.SpeakingRate, Source: w.Source,
		Default: defaultID != "" && w.ID == defaultID,
	}
}

// Supports reports whether the voice can speak lang ("vi" or "en"). A voice without a language list
// is assumed to support every language.
func (v Voice) Supports(lang string) bool {
	if len(v.Languages) == 0 {
		return true
	}
	for _, l := range v.Languages {
		if l == lang {
			return true
		}
	}
	return false
}

// Audio is one synthesized chunk.
type Audio struct {
	WAV        []byte
	SampleRate int
	Duration   time.Duration
}

// StatusError is a non-200 answer from the service.
type StatusError struct {
	Code int
	Body string
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("tts service answered %d: %s", e.Code, e.Body)
}

// Retryable reports whether trying again can help: the engine is loading or failed internally.
func (e *StatusError) Retryable() bool { return e.Code == 503 || e.Code >= 500 }

// Client talks to vieneu-tts-service. The zero value is not usable; use New.
type Client struct {
	base  string
	token string
	http  *http.Client
	// Monitor, when set, is told how every request went.
	Monitor *Monitor
	// Sleep is replaced in tests so backoff does not slow them down.
	Sleep func(context.Context, time.Duration) error
}

// New returns a client. token may be empty when the service has no auth.
func New(baseURL, token string) *Client {
	return &Client{
		base: strings.TrimRight(baseURL, "/"), token: token,
		http:  &http.Client{Timeout: RequestTimeout},
		Sleep: sleepCtx,
	}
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

func (c *Client) do(ctx context.Context, method, path string, body any, auth bool) (*http.Response, error) {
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
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if auth && c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	kind := probeListing
	switch {
	case auth:
		kind = probeAuthed
	case path == "/health":
		kind = probeHealth
	}
	t := c.Monitor.begin(kind)
	resp, err := c.http.Do(req)
	c.Monitor.end(ctx, t, resp, err)
	return resp, err
}

// Voices lists voices that can speak lang. The listing is public in the service.
func (c *Client) Voices(ctx context.Context, lang string) ([]Voice, error) {
	resp, err := c.do(ctx, http.MethodGet, "/v1/voices?lang="+lang, nil, false)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, statusError(resp)
	}
	var out struct {
		Voices   []wireVoice       `json:"voices"`
		Defaults map[string]string `json:"default_voices"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&out); err != nil {
		return nil, fmt.Errorf("decode voices: %w", err)
	}
	voices := make([]Voice, len(out.Voices))
	for i, v := range out.Voices {
		voices[i] = v.voice(out.Defaults[lang])
	}
	return voices, nil
}

// Ping checks that the service answers its liveness endpoint.
func (c *Client) Ping(ctx context.Context) error {
	resp, err := c.do(ctx, http.MethodGet, "/health", nil, false)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return statusError(resp)
	}
	return nil
}

// Synthesize turns text into a WAV, retrying transient failures with backoff (1 s, 4 s).
func (c *Client) Synthesize(ctx context.Context, text, lang, voice string, speed float64) (Audio, error) {
	var last error
	for i := 0; i < attempts; i++ {
		if i > 0 {
			retried(ctx, i+1, last)
			if err := c.Sleep(ctx, time.Duration(1<<(2*(i-1)))*time.Second); err != nil {
				return Audio{}, err
			}
		}
		a, err := c.synthesizeOnce(ctx, text, lang, voice, speed)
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
	}
	return Audio{}, last
}

func (c *Client) synthesizeOnce(ctx context.Context, text, lang, voice string, speed float64) (Audio, error) {
	body := map[string]any{"text": text, "lang": lang, "speed": speed}
	if voice != "" {
		body["voice"] = voice
	}
	resp, err := c.do(ctx, http.MethodPost, "/v1/audio/speech", body, true)
	if err != nil {
		return Audio{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		se := statusError(resp).(*StatusError)
		se.Body = safeBody(se.Body, text)
		return Audio{}, se
	}
	wav, err := io.ReadAll(io.LimitReader(resp.Body, maxWAVBytes+1))
	if err != nil {
		return Audio{}, err
	}
	if len(wav) > maxWAVBytes {
		return Audio{}, errors.New("tts service returned an oversized audio file")
	}
	a := Audio{WAV: wav, SampleRate: 48000}
	if v, err := strconv.Atoi(resp.Header.Get("X-Audio-Sample-Rate")); err == nil && v > 0 {
		a.SampleRate = v
	}
	if v, err := strconv.ParseFloat(resp.Header.Get("X-Audio-Duration-Seconds"), 64); err == nil && v > 0 {
		a.Duration = time.Duration(v * float64(time.Second))
	}
	return a, nil
}

func statusError(resp *http.Response) error {
	b, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrBody))
	return &StatusError{Code: resp.StatusCode, Body: strings.TrimSpace(string(b))}
}
