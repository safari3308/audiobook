// Package tts is the client of the TTS Service: of the Audiobook TTS API (docs/tts-api.md) and of the
// OpenAI-compatible one.
package tts

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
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

// Is makes a refused token recognisable: errors.Is(err, ErrRefused).
func (e *StatusError) Is(target error) bool {
	return target == ErrRefused && (e.Code == http.StatusUnauthorized || e.Code == http.StatusForbidden)
}

// Retryable reports whether trying again can help: the service is busy, loading or failed internally.
func (e *StatusError) Retryable() bool { return e.Code == http.StatusTooManyRequests || e.Code >= 500 }

// Client speaks the Audiobook TTS API. The zero value is not usable; use New.
type Client struct{ conn }

// New returns a client. token may be empty when the service has no auth.
func New(baseURL, token string) *Client { return &Client{newConn(baseURL, token)} }

// CacheScope is empty: cached passages of this API keep the key they always had.
func (c *Client) CacheScope() string { return "" }

// Voices lists voices that can speak lang. The listing is public in the service.
func (c *Client) Voices(ctx context.Context, lang string) ([]Voice, error) {
	resp, err := c.do(ctx, http.MethodGet, "/v1/voices?lang="+lang, nil, false)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, c.statusError(resp, "")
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
		voices[i] = c.hide(v.voice(out.Defaults[lang]))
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
		return c.statusError(resp, "")
	}
	return nil
}

// Synthesize turns text into a WAV, retrying transient failures with backoff (1 s, 4 s).
func (c *Client) Synthesize(ctx context.Context, text, lang, voice string, speed float64) (Audio, error) {
	return c.retry(ctx, func() (Audio, error) { return c.synthesizeOnce(ctx, text, lang, voice, speed) })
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
		return Audio{}, c.statusError(resp, text)
	}
	data, err := readAudio(resp)
	if err != nil {
		return Audio{}, c.redactError(err)
	}
	a := Audio{WAV: data, SampleRate: 48000}
	if v, err := strconv.Atoi(resp.Header.Get("X-Audio-Sample-Rate")); err == nil && v > 0 {
		a.SampleRate = v
	}
	if v, err := strconv.ParseFloat(resp.Header.Get("X-Audio-Duration-Seconds"), 64); err == nil && v > 0 {
		a.Duration = time.Duration(v * float64(time.Second))
	}
	return a, nil
}
