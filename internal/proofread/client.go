package proofread

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	// DefaultTimeout is the per-request timeout for LLM calls.
	DefaultTimeout = 60 * time.Second
	// maxResponseBytes caps LLM responses to guard memory.
	maxResponseBytes = 4 << 20
)

var (
	// ErrNotConfigured is returned when llmUrl or llmModel is missing.
	ErrNotConfigured = errors.New("LLM is not configured")
	// ErrRefused is returned when the LLM endpoint returns HTTP 401 or 403.
	ErrRefused = errors.New("the LLM service refused the token")
	// ErrBadResponse is returned when the LLM endpoint returns invalid JSON or unexpected output.
	ErrBadResponse = errors.New("the LLM service returned an invalid response")
)

// Config configures an OpenAI-compatible Chat Completions client.
type Config struct {
	URL        string
	Token      string
	Model      string
	Timeout    time.Duration
	HTTPClient *http.Client
}

// Client speaks the OpenAI-compatible POST /v1/chat/completions endpoint.
// Token is never included in errors or logs.
type Client struct {
	endpoint string
	token    string
	model    string
	http     *http.Client
}

// ChatCompletionsURL normalizes a configured base URL into its chat completions endpoint.
// Bare origins (no path or "/") append /v1/chat/completions; non-root paths such as /v1 or
// /v1beta/openai append /chat/completions; full /chat/completions URLs are kept as-is.
func ChatCompletionsURL(base string) string {
	u := strings.TrimRight(strings.TrimSpace(base), "/")
	if strings.HasSuffix(u, "/chat/completions") {
		return u
	}
	if parsed, err := url.Parse(u); err == nil {
		if parsed.Path == "" || parsed.Path == "/" {
			return u + "/v1/chat/completions"
		}
		return u + "/chat/completions"
	}
	if strings.HasSuffix(u, "/v1") {
		return u + "/chat/completions"
	}
	return u + "/v1/chat/completions"
}

// NewClient constructs a Client. Both URL and Model must be non-empty.
func NewClient(cfg Config) (*Client, error) {
	if strings.TrimSpace(cfg.URL) == "" || strings.TrimSpace(cfg.Model) == "" {
		return nil, ErrNotConfigured
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	hc := cfg.HTTPClient
	if hc == nil {
		hc = &http.Client{Timeout: timeout}
	}
	return &Client{
		endpoint: ChatCompletionsURL(cfg.URL),
		token:    cfg.Token,
		model:    strings.TrimSpace(cfg.Model),
		http:     hc,
	}, nil
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatRequest struct {
	Model          string          `json:"model"`
	Messages       []chatMessage   `json:"messages"`
	Temperature    float64         `json:"temperature"`
	MaxTokens      int             `json:"max_tokens,omitempty"`
	ResponseFormat *chatRespFormat `json:"response_format,omitempty"`
}

type chatRespFormat struct {
	Type string `json:"type"`
}

type chatResponse struct {
	Choices []struct {
		Message chatMessage `json:"message"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

// Check verifies endpoint connectivity, authentication, and model availability.
func (c *Client) Check(ctx context.Context) error {
	req := chatRequest{
		Model:       c.model,
		Messages:    []chatMessage{{Role: "user", Content: "Reply with OK."}},
		Temperature: 0,
		MaxTokens:   5,
	}
	_, err := c.doChat(ctx, req)
	return err
}

// ProofreadBatch sends one paragraph batch to the LLM and returns defensively parsed raw suggestions.
func (c *Client) ProofreadBatch(ctx context.Context, language string, batch Batch) ([]RawIssue, error) {
	if len(batch.Paragraphs) == 0 {
		return nil, nil
	}
	req := chatRequest{
		Model: c.model,
		Messages: []chatMessage{
			{Role: "system", Content: SystemPrompt(language)},
			{Role: "user", Content: UserPrompt(batch)},
		},
		Temperature:    0,
		ResponseFormat: &chatRespFormat{Type: "json_object"},
	}
	content, err := c.doChat(ctx, req)
	if err != nil {
		// Some older local models reject response_format with HTTP 400; retry once without it.
		var se *statusError
		if errors.As(err, &se) && se.code == http.StatusBadRequest {
			req.ResponseFormat = nil
			content, err = c.doChat(ctx, req)
		}
		if err != nil {
			return nil, err
		}
	}
	return parseRawIssues(content)
}

type statusError struct {
	code int
	msg  string
}

func (e *statusError) Error() string {
	if e.msg != "" {
		return fmt.Sprintf("LLM service returned HTTP %d: %s", e.code, e.msg)
	}
	return fmt.Sprintf("LLM service returned HTTP %d", e.code)
}

func (c *Client) doChat(ctx context.Context, payload chatRequest) (string, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("encode LLM request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return "", errors.New("could not create LLM request")
	}
	req.Header.Set("Content-Type", "application/json")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", errors.New("could not reach the LLM service")
	}
	defer resp.Body.Close()

	rawBody, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return "", fmt.Errorf("%w: could not read body", ErrBadResponse)
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return "", ErrRefused
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", &statusError{code: resp.StatusCode, msg: c.safeErrorMessage(rawBody)}
	}
	var parsed chatResponse
	if err := json.Unmarshal(rawBody, &parsed); err != nil {
		return "", fmt.Errorf("%w: %v", ErrBadResponse, err)
	}
	if len(parsed.Choices) == 0 {
		return "", fmt.Errorf("%w: missing choices", ErrBadResponse)
	}
	return parsed.Choices[0].Message.Content, nil
}

func (c *Client) safeErrorMessage(body []byte) string {
	var parsed chatResponse
	if err := json.Unmarshal(body, &parsed); err != nil || parsed.Error == nil {
		return ""
	}
	msg := strings.TrimSpace(parsed.Error.Message)
	if c.token != "" {
		msg = strings.ReplaceAll(msg, c.token, "[redacted]")
	}
	if r := []rune(msg); len(r) > 200 {
		msg = string(r[:200])
	}
	return msg
}

func parseRawIssues(content string) ([]RawIssue, error) {
	cleaned := stripCodeFence(strings.TrimSpace(content))
	if cleaned == "" {
		return nil, fmt.Errorf("%w: empty content", ErrBadResponse)
	}
	var wrapped struct {
		Issues []RawIssue `json:"issues"`
	}
	if strings.HasPrefix(cleaned, "{") {
		if err := json.Unmarshal([]byte(cleaned), &wrapped); err != nil {
			return nil, fmt.Errorf("%w: invalid issues object", ErrBadResponse)
		}
		if wrapped.Issues == nil {
			return []RawIssue{}, nil
		}
		return wrapped.Issues, nil
	}
	if strings.HasPrefix(cleaned, "[") {
		var list []RawIssue
		if err := json.Unmarshal([]byte(cleaned), &list); err != nil {
			return nil, fmt.Errorf("%w: invalid issues array", ErrBadResponse)
		}
		return list, nil
	}
	return nil, fmt.Errorf("%w: expected JSON object or array", ErrBadResponse)
}

func stripCodeFence(s string) string {
	if !strings.HasPrefix(s, "```") {
		return s
	}
	nl := strings.IndexByte(s, '\n')
	if nl < 0 {
		return s
	}
	inner := s[nl+1:]
	if end := strings.LastIndex(inner, "```"); end >= 0 {
		inner = inner[:end]
	}
	return strings.TrimSpace(inner)
}
