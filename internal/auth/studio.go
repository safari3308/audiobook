package auth

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/safari3308/audiobook/internal/config"
)

// AppStudio marks the sign-in of Studio (spec 029): only an Admin gets in, the cookies and what is signed into
// them are its own, and signing out ends the session in this process too.
const AppStudio = "studio"

// studioRequired are the settings without which Studio's sign-in does not work.
var studioRequired = []string{
	config.EnvPublicURL, config.EnvOIDCIssuer, config.EnvOIDCClientID, config.EnvOIDCClientSecret, config.EnvSessionKey,
}

// LoadStudioConfig reads the sign-in settings of Studio. It never answers "not configured": the caller asks
// only when one of the settings is there, and then all that are needed must be. Errors never contain a value.
func LoadStudioConfig(get func(string) string) (*Config, error) {
	var missing []string
	for _, name := range studioRequired {
		if strings.TrimSpace(get(name)) == "" {
			missing = append(missing, name+" (setting "+settingName(name)+")")
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("sign-in is not complete, %s missing: run `audiobook setup` to complete it or turn it off",
			strings.Join(missing, ", "))
	}
	c, err := LoadConfig(get)
	if err != nil {
		return nil, err
	}
	public := strings.TrimSpace(get(config.EnvPublicURL))
	if err := config.ValidatePublicURL(public); err != nil {
		return nil, fmt.Errorf("%s %w", config.EnvPublicURL, err)
	}
	// As a browser writes it in Origin and Host: lower case and without the port of https.
	u, err := url.Parse(public)
	if err != nil {
		return nil, fmt.Errorf("%s is not an address", config.EnvPublicURL)
	}
	host := strings.ToLower(u.Host)
	host = strings.TrimSuffix(strings.TrimSuffix(host, ":443"), ".")
	c.PublicURL, c.App = "https://"+host, AppStudio
	return c, nil
}

func settingName(env string) string {
	for _, s := range config.SignInSettings {
		if s.Env == env {
			return s.Setting
		}
	}
	return ""
}

// cookies are the names of the session and the login cookie, the path of the login cookie, and what their
// signatures are for. Studio's "__Host-" names cannot be set by another host of the same domain.
func (c Config) cookies() (session, login, loginPath string) {
	switch {
	case c.App != AppStudio:
		return sessionCookie, loginCookie, "/auth"
	case c.SecureCookies():
		return "__Host-ab_studio", "__Host-ab_studio_login", "/"
	}
	return "ab_studio", "ab_studio_login", "/"
}

func (c Config) purposes() (session, login string) {
	if c.App == AppStudio {
		return "studio-session", "studio-login"
	}
	return "session", "login"
}
