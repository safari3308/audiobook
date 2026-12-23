package tts

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/safari3308/audiobook/internal/wav"
)

const modelsPath = "/v1/models"

// SourceAdded marks a voice the author added in Studio.
const SourceAdded = "added"

// FormatError says a successful answer was not the audio that was asked for.
type FormatError struct{ Reason string }

func (e *FormatError) Error() string { return "tts service: " + e.Reason }

// OpenAIClient speaks the OpenAI-compatible speech API. Such a service lists no voices, so they are given by
// the caller. The zero value is not usable; use NewOpenAI.
type OpenAIClient struct {
	conn
	model  string
	voices func() ([]Voice, error)
}

// NewOpenAI returns a client. voices lists the added voices; it may be nil.
func NewOpenAI(baseURL, token, model string, voices func() ([]Voice, error)) *OpenAIClient {
	return &OpenAIClient{conn: newConn(baseURL, token), model: model, voices: voices}
}

// CacheScope holds the API, the model and the address: another engine never reuses the audio of a voice with
// the same code.
func (c *OpenAIClient) CacheScope() string {
	address := c.base
	if u, err := url.Parse(address); err == nil {
		u.Scheme, u.Host = strings.ToLower(u.Scheme), strings.ToLower(u.Host)
		address = u.String()
	}
	return "api:" + APIOpenAI + "\x00" + c.model + "\x00" + address
}

// Voices returns every added voice.
func (c *OpenAIClient) Voices(context.Context, string) ([]Voice, error) {
	if c.voices == nil {
		return nil, nil
	}
	return c.voices()
}

// Ping asks for the models. There is no liveness route to rely on, so any answer means the service is there;
// only 401 and 403 are a problem.
func (c *OpenAIClient) Ping(ctx context.Context) error {
	resp, err := c.do(ctx, http.MethodGet, modelsPath, nil, true)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return c.statusError(resp, "")
	}
	return nil
}

// Synthesize turns text into a WAV. The language is not sent: the voice or the model decides it.
func (c *OpenAIClient) Synthesize(ctx context.Context, text, _ /* lang */, voice string, speed float64) (Audio, error) {
	return c.retry(ctx, func() (Audio, error) { return c.synthesizeOnce(ctx, text, voice, speed) })
}

func (c *OpenAIClient) synthesizeOnce(ctx context.Context, text, voice string, speed float64) (Audio, error) {
	body := map[string]any{"model": c.model, "input": text, "voice": voice, "response_format": "wav"}
	// Some servers refuse the field, so it is sent only when it says something.
	if speed != 0 && strconv.FormatFloat(speed, 'f', 3, 64) != "1.000" {
		body["speed"] = speed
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
	pcm, err := wav.Explain(data, resp.Header.Get("Content-Type"))
	if err != nil {
		return Audio{}, &FormatError{Reason: err.Error()}
	}
	return Audio{WAV: data, SampleRate: pcm.SampleRate, Duration: pcm.Duration().Round(time.Millisecond)}, nil
}
