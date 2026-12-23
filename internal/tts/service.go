package tts

import (
	"context"
	"errors"
	"net"
	"net/url"
	"strings"
)

// The APIs a TTS Service can speak, as the setting ttsApi names them.
const (
	APIAudiobook = "audiobook"
	APIOpenAI    = "openai"
)

// ErrRefused says the TTS service answered, and not with this token.
var ErrRefused = errors.New("the TTS service refused the token")

// Service is the TTS Service as Studio uses it, whichever API it speaks.
type Service interface {
	// Ping fails when the service cannot be reached.
	Ping(ctx context.Context) error
	// Voices lists the voices the service offers. They may include ones that cannot speak lang.
	Voices(ctx context.Context, lang string) ([]Voice, error)
	Synthesize(ctx context.Context, text, lang, voice string, speed float64) (Audio, error)
	// CacheScope tells apart the cached passages of services that may share voice codes. It is empty for the
	// Audiobook TTS API, whose key never changed.
	CacheScope() string
}

// Endpoint is where the TTS Service is and how to talk to it. Token is a secret.
type Endpoint struct {
	API, URL, Token, Model string
}

// BaseURL is the address without a trailing slash and without a trailing /v1, which OpenAI clients are
// usually configured with.
func BaseURL(raw string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	u, err := url.Parse(trimmed)
	if err != nil || !strings.HasSuffix(u.Path, "/v1") {
		return trimmed
	}
	return strings.TrimRight(strings.TrimSuffix(trimmed, "/v1"), "/")
}

// IsLocalAddress reports whether the address is this computer or one of the local network, judged by the
// name alone: nothing is looked up.
func IsLocalAddress(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified()
	}
	if !strings.Contains(host, ".") {
		return host != "" && !strings.Contains(host, ":")
	}
	for _, suffix := range []string{".local", ".localhost", ".lan", ".home.arpa", ".internal"} {
		if strings.HasSuffix(host, suffix) {
			return true
		}
	}
	return false
}
