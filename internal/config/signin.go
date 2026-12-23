package config

import (
	"errors"
	"net"
	"net/url"
	"regexp"
	"strings"
	"unicode"
)

// The settings of Studio's sign-in (spec 029). The environment variables are the ones Hosting uses.
const (
	SettingPublicURL        = "publicUrl"
	SettingOIDCIssuer       = "oidcIssuer"
	SettingOIDCClientID     = "oidcClientId"
	SettingOIDCClientSecret = "oidcClientSecret"
	SettingOIDCOrgID        = "oidcOrgId"
	SettingSessionKey       = "sessionKey"
	// SettingOIDCAdminEmails is for an identity provider that sends no roles. Setup saves it only from the
	// environment.
	SettingOIDCAdminEmails = "oidcAdminEmails"

	EnvPublicURL        = "AUDIOBOOK_PUBLIC_URL"
	EnvOIDCIssuer       = "AUDIOBOOK_OIDC_ISSUER"
	EnvOIDCClientID     = "AUDIOBOOK_OIDC_CLIENT_ID"
	EnvOIDCClientSecret = "AUDIOBOOK_OIDC_CLIENT_SECRET"
	EnvOIDCOrgID        = "AUDIOBOOK_OIDC_ORG_ID"
	EnvSessionKey       = "AUDIOBOOK_SESSION_KEY"
	EnvAdminEmails      = "AUDIOBOOK_ADMIN_EMAILS"
)

// SignInSetting is one setting of the sign-in: its environment variable and, when it can be saved, its name in
// the settings file.
type SignInSetting struct {
	Env, Setting string
	// Alone tells that the setting turns sign-in on by itself, so that a half setup is noticed. Email lists
	// do not: they only say who gets in.
	Alone bool
}

// SignInSettings lists everything the sign-in of Studio reads.
var SignInSettings = []SignInSetting{
	{EnvPublicURL, SettingPublicURL, true},
	{EnvOIDCIssuer, SettingOIDCIssuer, true},
	{EnvOIDCClientID, SettingOIDCClientID, true},
	{EnvOIDCClientSecret, SettingOIDCClientSecret, true},
	{EnvOIDCOrgID, SettingOIDCOrgID, true},
	{EnvSessionKey, SettingSessionKey, true},
	{"AUDIOBOOK_OIDC_ROLE_CLAIM", "", true},
	{"AUDIOBOOK_OIDC_ADMIN_ROLE", "", true},
	{"AUDIOBOOK_OIDC_BASIC_ROLE", "", true},
	{EnvAdminEmails, SettingOIDCAdminEmails, false},
	{"AUDIOBOOK_ALLOWED_EMAILS", "", false},
}

// loadSignIn takes each sign-in setting from the environment and else from the settings file.
func loadSignIn(saved Settings, getenv func(string) string) map[string]string {
	var values map[string]string
	for _, s := range SignInSettings {
		value := getenv(s.Env)
		if strings.TrimSpace(value) == "" && s.Setting != "" {
			value = saved.Values[s.Setting]
		}
		if strings.TrimSpace(value) != "" {
			if values == nil {
				values = map[string]string{}
			}
			values[s.Env] = value
		}
	}
	return values
}

// SignInOn reports that Studio is to ask for sign-in: one of its settings is there. Whether they are complete
// is checked when Studio starts, so that setup can still run and mend them.
func (c Config) SignInOn() bool {
	for _, s := range SignInSettings {
		if s.Alone && c.SignIn[s.Env] != "" {
			return true
		}
	}
	return false
}

// SignInValue is the value of a sign-in setting, by the name of its environment variable.
func (c Config) SignInValue(env string) string { return c.SignIn[env] }

var orgIDPattern = regexp.MustCompile(`^[0-9A-Za-z_-]{1,64}$`)

// ValidOrgID reports whether id can be an organization id.
func ValidOrgID(id string) bool { return orgIDPattern.MatchString(id) }

// ValidateOrgID is ValidOrgID as a check of a setting.
func ValidateOrgID(id string) error {
	if !ValidOrgID(id) {
		return errors.New("must be an organization id (letters, digits, - and _)")
	}
	return nil
}

// ValidatePublicURL accepts the public address of Studio: https, a host name and perhaps a port. The message
// never quotes the address.
func ValidatePublicURL(raw string) error {
	bad := errors.New("must be an https address without a path, for example https://bookstudio.example.com")
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || (u.Path != "" && u.Path != "/") ||
		u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(raw, "#") ||
		// "host:" and "host." would not match the name a browser sends.
		strings.HasSuffix(u.Host, ":") || strings.HasSuffix(u.Hostname(), ".") {
		return bad
	}
	if strings.IndexFunc(u.Host, func(r rune) bool { return r > unicode.MaxASCII || r == '%' }) >= 0 {
		return errors.New("must be written in ASCII; give an international name in its xn-- form")
	}
	return nil
}

// ValidateIssuer accepts the address of an identity provider: https, or plain http for this machine.
func ValidateIssuer(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" ||
		(u.Scheme != "https" && u.Scheme != "http") {
		return errors.New("must be an https address, for example https://id.example.com")
	}
	if u.Scheme == "http" && !IsLoopback(net.JoinHostPort(u.Hostname(), "0")) {
		return errors.New("must use https; plain http is allowed only for localhost")
	}
	return nil
}
