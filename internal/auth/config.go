// Package auth signs Listeners in through OpenID Connect and keeps their session in a signed cookie.
package auth

import (
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/safari3308/audiobook/internal/config"
)

// Default names for Zitadel, which lists roles in this claim as {"role": {"orgId": "domain"}}.
const (
	DefaultRoleClaim = "urn:zitadel:iam:org:project:roles"
	DefaultAdminRole = "admin"
	DefaultBasicRole = "listener"
	minKeyLength     = 32
)

// Config is the sign-in configuration. ClientSecret and SessionKey are secrets and are never logged.
type Config struct {
	Issuer       string
	ClientID     string
	ClientSecret string
	// PublicURL is the address Listeners use, for example https://books.example.com (no path).
	PublicURL string
	// RoleClaim names the ID token claim holding roles; AdminRole and BasicRole are the role names.
	RoleClaim string
	AdminRole string
	BasicRole string
	// AdminEmails and AllowedEmails apply only when the token carries no role claim at all.
	AdminEmails   []string
	AllowedEmails []string
	SessionKey    []byte
	// OrgID, when set, restricts sign-in to Zitadel users who belong to that organization: the login is
	// asked to stay inside it, and a token whose resource owner is another organization is refused.
	OrgID string
	// App tells whose sign-in this is: empty for Hosting, AppStudio for Studio. The two never accept each
	// other's cookies.
	App string
}

// sessionOrg is the organization to store in a session: the user's own when the restriction is on.
func (c Config) sessionOrg(owner string) string {
	if c.OrgID == "" {
		return ""
	}
	return owner
}

// CallbackURL is where the identity provider sends the Listener back.
func (c Config) CallbackURL() string { return c.PublicURL + "/auth/callback" }

// SecureCookies is true unless the app is served from a plain-http loopback address.
func (c Config) SecureCookies() bool {
	u, err := url.Parse(c.PublicURL)
	return err != nil || u.Scheme != "http"
}

// LoadConfig reads the sign-in settings. It returns (nil, nil) when no issuer is set, which means
// sign-in is not configured. Errors never contain secrets.
func LoadConfig(getenv func(string) string) (*Config, error) {
	issuer := strings.TrimRight(strings.TrimSpace(getenv("AUDIOBOOK_OIDC_ISSUER")), "/")
	if issuer == "" {
		return nil, nil
	}
	c := &Config{
		Issuer:        issuer,
		ClientID:      strings.TrimSpace(getenv("AUDIOBOOK_OIDC_CLIENT_ID")),
		ClientSecret:  getenv("AUDIOBOOK_OIDC_CLIENT_SECRET"),
		PublicURL:     strings.TrimRight(strings.TrimSpace(getenv("AUDIOBOOK_PUBLIC_URL")), "/"),
		RoleClaim:     firstNonEmpty(strings.TrimSpace(getenv("AUDIOBOOK_OIDC_ROLE_CLAIM")), DefaultRoleClaim),
		AdminRole:     firstNonEmpty(strings.TrimSpace(getenv("AUDIOBOOK_OIDC_ADMIN_ROLE")), DefaultAdminRole),
		BasicRole:     firstNonEmpty(strings.TrimSpace(getenv("AUDIOBOOK_OIDC_BASIC_ROLE")), DefaultBasicRole),
		AdminEmails:   splitList(getenv("AUDIOBOOK_ADMIN_EMAILS")),
		AllowedEmails: splitList(getenv("AUDIOBOOK_ALLOWED_EMAILS")),
		SessionKey:    []byte(getenv("AUDIOBOOK_SESSION_KEY")),
		OrgID:         strings.TrimSpace(getenv("AUDIOBOOK_OIDC_ORG_ID")),
	}
	if c.OrgID != "" && !config.ValidOrgID(c.OrgID) {
		return nil, errors.New("AUDIOBOOK_OIDC_ORG_ID must be an organization id (letters, digits, - and _)")
	}
	if err := validateHTTPS("AUDIOBOOK_OIDC_ISSUER", c.Issuer, false); err != nil {
		return nil, err
	}
	for _, need := range []struct{ name, value string }{
		{"AUDIOBOOK_OIDC_CLIENT_ID", c.ClientID},
		{"AUDIOBOOK_OIDC_CLIENT_SECRET", c.ClientSecret},
		{"AUDIOBOOK_PUBLIC_URL", c.PublicURL},
	} {
		if need.value == "" {
			return nil, fmt.Errorf("%s is required when AUDIOBOOK_OIDC_ISSUER is set", need.name)
		}
	}
	if err := validateHTTPS("AUDIOBOOK_PUBLIC_URL", c.PublicURL, true); err != nil {
		return nil, err
	}
	if len(c.SessionKey) < minKeyLength {
		return nil, fmt.Errorf("AUDIOBOOK_SESSION_KEY must be at least %d characters (for example from `openssl rand -base64 48`)", minKeyLength)
	}
	return c, nil
}

// validateHTTPS requires https, except plain http on loopback when allowLoopback is set. No credentials,
// query or fragment; a public URL has no path either.
func validateHTTPS(name, raw string, public bool) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("%s must be an https URL without credentials, query or fragment", name)
	}
	if public && u.Path != "" && u.Path != "/" {
		return fmt.Errorf("%s must not have a path", name)
	}
	switch {
	case u.Scheme == "https":
		return nil
	case u.Scheme == "http" && public && config.IsLoopback(u.Host):
		return nil
	case u.Scheme == "http" && !public && config.IsLoopback(u.Host):
		return nil
	}
	return errors.New(name + " must use https (plain http only for localhost)")
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == ';' }) {
		if p = strings.ToLower(strings.TrimSpace(p)); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
