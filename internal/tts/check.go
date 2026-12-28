package tts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/safari3308/audiobook/internal/wav"
)

const (
	probeTimeout = 10 * time.Second
	maxAnswer    = 4 << 20
)

// ErrUnreachable says no answer came.
var ErrUnreachable = errors.New("the TTS service is unreachable")

// ask sends one request without retries and without following redirects. The token is sent only with auth.
func (c *conn) ask(ctx context.Context, method, path, body string, auth bool) (int, []byte, error) {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, strings.NewReader(body))
	if err != nil {
		return 0, nil, ErrUnreachable
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if auth && c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, ErrUnreachable
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer))
	if err != nil {
		return 0, nil, ErrUnreachable
	}
	return resp.StatusCode, data, nil
}

func refused(status int) bool {
	return status == http.StatusUnauthorized || status == http.StatusForbidden
}

// emptyRequest shows whether the token is taken: a service that takes it refuses an empty request as
// incomplete and synthesizes nothing.
func (c *conn) emptyRequest(ctx context.Context) error {
	status, _, err := c.ask(ctx, http.MethodPost, "/v1/audio/speech", "{}", true)
	switch {
	case err != nil:
		return err
	case refused(status):
		return ErrRefused
	case status != http.StatusBadRequest && status != http.StatusUnprocessableEntity:
		return fmt.Errorf("the service at this address answered the check of the token with status %d", status)
	}
	return nil
}

func (c *conn) health(ctx context.Context) error {
	status, _, err := c.ask(ctx, http.MethodGet, "/health", "", false)
	switch {
	case err != nil:
		return err
	case status != http.StatusOK:
		return fmt.Errorf("the service at this address answered with status %d", status)
	}
	return nil
}

func (c *conn) models(ctx context.Context) error {
	status, _, err := c.ask(ctx, http.MethodGet, modelsPath, "", true)
	switch {
	case err != nil:
		return err
	case refused(status):
		return ErrRefused
	}
	return nil
}

// Probe asks whether the service at the endpoint is there and takes the token, without synthesizing. No
// error repeats the answer of the service or the token.
//
// An OpenAI-compatible service has no route to rely on: any answer counts, unless it refuses the token.
func Probe(ctx context.Context, e Endpoint) error {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	c := newConn(e.URL, e.Token)
	if e.API == APIOpenAI {
		return c.models(ctx)
	}
	if err := c.health(ctx); err != nil {
		return err
	}
	return c.emptyRequest(ctx)
}

// Result is the outcome of one check.
type Result int

// The outcomes. Missing is for what is optional.
const (
	Passed Result = iota
	Failed
	Missing
)

func (r Result) String() string { return [...]string{"passed", "failed", "missing"}[r] }

// CheckVoice is a voice to check an OpenAI-compatible service with, and the languages it speaks.
type CheckVoice struct {
	ID        string
	Languages []string
}

// CheckOptions says what to check. Voice and Language may be empty.
type CheckOptions struct {
	Endpoint Endpoint
	Voice    string
	Language string
	// Added are the added voices, for the OpenAI-compatible API: the first is used when Voice is empty, and
	// gives the languages of Voice when it is one of them.
	Added []CheckVoice
}

// sample is the sentence synthesized for each language.
var sample = map[string]string{
	"vi": "Xin chào, đây là một câu ngắn để kiểm tra.",
	"en": "Hello, this is a short sentence for a test.",
}

var languages = []string{"vi", "en"}

type checker struct {
	conn
	report func(Result, string, string)
	failed bool
}

// line reports one check. Nothing is printed that holds the token.
func (c *checker) line(r Result, name, detail string) {
	c.failed = c.failed || r == Failed
	c.report(r, c.redact(name), c.redact(detail))
}

func (c *checker) verdict(name string, err error, detail string) bool {
	if err != nil {
		c.line(Failed, name, err.Error())
		return false
	}
	c.line(Passed, name, detail)
	return true
}

// Check runs the checks of the endpoint's API, reporting each, and returns whether everything required passed.
// It writes no file.
func Check(ctx context.Context, o CheckOptions, report func(r Result, name, detail string)) bool {
	c := &checker{conn: newConn(o.Endpoint.URL, o.Endpoint.Token), report: report}
	if o.Endpoint.API == APIOpenAI {
		c.openAI(ctx, o)
	} else {
		c.audiobook(ctx, o)
	}
	return !c.failed && ctx.Err() == nil
}

func (c *checker) audiobook(ctx context.Context, o CheckOptions) {
	if !c.verdict("GET /health", c.health(ctx), "the service answers") {
		return
	}
	c.verdict("empty request", c.emptyRequest(ctx), "refused without synthesizing, and the token is taken")

	wanted := languages
	if o.Language != "" {
		wanted = []string{o.Language}
	}
	client := &Client{c.conn}
	total := 0
	for _, lang := range wanted {
		name := "GET /v1/voices?lang=" + lang
		voices, err := c.voiceList(ctx, client, lang)
		if err != nil {
			c.line(Failed, name, err.Error())
			continue
		}
		voice := o.Voice
		for _, v := range voices {
			if voice == "" && v.Default {
				voice = v.ID
			}
		}
		if voice == "" && len(voices) > 0 {
			voice = voices[0].ID
		}
		if len(voices) == 0 {
			result := Missing
			if o.Language != "" {
				result = Failed
			}
			c.line(result, name, "no voice for this language")
			if voice == "" {
				continue
			}
		} else {
			c.line(Passed, name, fmt.Sprintf("%d voice(s)", len(voices)))
		}
		total++
		c.speak(ctx, lang, voice, func() (Audio, error) {
			return client.synthesizeOnce(ctx, sample[lang], lang, voice, 1)
		})
	}
	if total == 0 && !c.failed {
		c.line(Failed, "speech", "the service lists no voice to synthesize with")
	}
	c.info(ctx)
}

// voiceList is the voices for lang, each of which must have an id.
func (c *checker) voiceList(ctx context.Context, client *Client, lang string) ([]Voice, error) {
	voices, err := client.Voices(ctx, lang)
	if err != nil {
		var se *StatusError
		if !errors.As(err, &se) {
			return nil, errors.New("no usable answer: it must be a JSON object with a list of voices")
		}
		return nil, err
	}
	var out []Voice
	for _, v := range voices {
		if v.ID == "" {
			return nil, errors.New("a voice has no id")
		}
		if v.Supports(lang) {
			out = append(out, v)
		}
	}
	return out, nil
}

func (c *checker) info(ctx context.Context) {
	const name = "GET /v1/info (optional)"
	status, data, err := c.ask(ctx, http.MethodGet, "/v1/info", "", true)
	var info serviceInfo
	switch {
	case err != nil || status != http.StatusOK:
		c.line(Missing, name, "not offered")
	case json.Unmarshal(data, &info) != nil:
		c.line(Missing, name, "the answer is not a JSON object")
	default:
		c.line(Passed, name, info.String())
	}
}

// serviceInfo is the answer of GET /v1/info: a service names one engine and model, or lists its engines.
type serviceInfo struct {
	Engine  string `json:"engine"`
	Model   string `json:"model"`
	Engines []struct {
		ID    string `json:"id"`
		Model string `json:"model"`
		State string `json:"state"`
	} `json:"engines"`
}

func (i serviceInfo) String() string {
	join := func(words ...string) string { return strings.Join(strings.Fields(strings.Join(words, " ")), " ") }
	if len(i.Engines) == 0 {
		return join(i.Engine, i.Model)
	}
	engines := make([]string, len(i.Engines))
	for n, e := range i.Engines {
		state := ""
		if e.State != "" {
			state = "(" + e.State + ")"
		}
		engines[n] = join(e.ID, e.Model, state)
	}
	return strings.Join(engines, ", ")
}

// speak synthesizes once and reports the audio and how long it took.
func (c *checker) speak(ctx context.Context, lang, voice string, synthesize func() (Audio, error)) {
	name := fmt.Sprintf("speech in %s, voice %q", lang, voice)
	start := time.Now()
	a, err := synthesize()
	took := time.Since(start)
	if err != nil {
		c.line(Failed, name, err.Error())
		return
	}
	pcm, err := wav.Explain(a.WAV, "")
	if err == nil {
		err = wav.CheckSpeech(pcm, sample[lang]) // narration refuses the same
	}
	if err != nil {
		c.line(Failed, name, err.Error())
		return
	}
	c.line(Passed, name, fmt.Sprintf("mono 16-bit PCM WAV, %d Hz, %.1f s of audio, took %.1f s",
		pcm.SampleRate, pcm.Duration().Seconds(), took.Seconds()))
}

func (c *checker) openAI(ctx context.Context, o CheckOptions) {
	err := c.models(ctx)
	if !c.verdict("GET /v1/models", err, "the service answers") && !errors.Is(err, ErrRefused) {
		return
	}
	if o.Endpoint.Model == "" {
		c.line(Failed, "model", "none given: use --model or `audiobook setup`")
		return
	}
	voice := CheckVoice{ID: o.Voice}
	for _, v := range o.Added {
		if voice.ID == "" || v.ID == voice.ID {
			voice = v
			break
		}
	}
	if voice.ID == "" {
		c.line(Failed, "voice", "none to check with: use --voice or add a voice in Studio")
		return
	}
	wanted := voice.Languages
	if o.Language != "" {
		wanted = []string{o.Language}
	}
	if len(wanted) == 0 {
		wanted = languages
	}
	client := &OpenAIClient{conn: c.conn, model: o.Endpoint.Model}
	for _, lang := range wanted {
		c.speak(ctx, lang, voice.ID, func() (Audio, error) {
			return client.synthesizeOnce(ctx, sample[lang], voice.ID, 1)
		})
	}
}
