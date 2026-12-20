package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// Session is the signed-in Listener, carried in a cookie that only the server can create.
type Session struct {
	Subject string    `json:"sub"`
	Email   string    `json:"email,omitempty"`
	Name    string    `json:"name,omitempty"`
	Role    Role      `json:"role"`
	Expires time.Time `json:"exp"`
}

// SessionLifetime is how long a session lasts; it is renewed while the Listener keeps using the app.
const SessionLifetime = 30 * 24 * time.Hour

var errBadToken = errors.New("invalid token")

// seal signs v and returns "payload.mac", both URL-safe base64. purpose keeps tokens of one kind
// from being accepted as another.
func seal(key []byte, purpose string, v any) (string, error) {
	body, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	payload := base64.RawURLEncoding.EncodeToString(body)
	return payload + "." + mac(key, purpose, payload), nil
}

// open verifies the signature in constant time and decodes into v.
func open(key []byte, purpose, token string, v any) error {
	payload, sig, ok := strings.Cut(token, ".")
	if !ok || !hmac.Equal([]byte(sig), []byte(mac(key, purpose, payload))) {
		return errBadToken
	}
	body, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		return errBadToken
	}
	return json.Unmarshal(body, v)
}

func mac(key []byte, purpose, payload string) string {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(purpose))
	h.Write([]byte{0})
	h.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(h.Sum(nil))
}
