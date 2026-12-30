package setup

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"strings"

	"github.com/safari3308/audiobook/internal/config"
	studiocfg "github.com/safari3308/audiobook/internal/config/studio"
)

// The questions about opening Studio from other computers (spec 029). Sign-in is either saved whole or not at
// all: its settings come to the file together and leave it together.

const (
	sessionKeyBytes = 48
	minSessionKey   = 32
	// clearValue is typed to remove a saved organization id.
	clearValue = clearToken
)

// signInEnvironment are the sign-in variables whose values may be saved.
func signInEnvironment() []config.SignInSetting {
	var out []config.SignInSetting
	for _, s := range config.SignInSettings {
		if s.Setting != "" {
			out = append(out, s)
		}
	}
	return out
}

// signInSetting is the setting saved for a variable of the sign-in, or "".
func signInSetting(env string) string {
	for _, s := range signInEnvironment() {
		if s.Env == env {
			return s.Setting
		}
	}
	return ""
}

// takeSignIn takes the value of a sign-in variable into the answers. The error names the variable only.
func (s *session) takeSignIn(env, value string) error {
	setting := signInSetting(env)
	if env != config.EnvOIDCClientSecret && env != config.EnvSessionKey {
		value = strings.TrimSpace(value)
	}
	if env == config.EnvPublicURL || env == config.EnvOIDCIssuer {
		value = strings.TrimRight(value, "/")
	}
	if err := studiocfg.CheckSetting(setting, value); err != nil {
		return fmt.Errorf("%s %w", env, err)
	}
	if env == config.EnvSessionKey && len(value) < minSessionKey {
		return fmt.Errorf("%s must be at least %d characters", env, minSessionKey)
	}
	s.values.signIn[setting] = value
	return nil
}

func (s *session) signInSaved() bool {
	for _, e := range signInEnvironment() {
		if e.Alone && s.saved.Values[e.Setting] != "" {
			return true
		}
	}
	return false
}

// askSignIn asks whether Studio is opened from other computers, and for what that needs. fromEnv are the
// variables whose values the author chose to save.
func (s *session) askSignIn(ctx context.Context, fromEnv map[string]bool) error {
	def := s.signInSaved()
	for env := range fromEnv {
		def = def || (signInSetting(env) != "" && env != config.EnvAdminEmails)
	}
	fmt.Fprintln(s.out)
	open, err := s.confirm(ctx, "Open Studio from other computers? (needs a public https address and an identity provider)", def)
	if err != nil {
		return err
	}
	if !open {
		s.values.signIn = map[string]string{} // every saved one is removed
		if def {
			fmt.Fprintln(s.out, "Sign-in is off: Studio opens only on this computer.")
		}
		return nil
	}
	for _, e := range signInEnvironment() {
		if !fromEnv[e.Env] {
			s.values.signIn[e.Setting] = s.saved.Values[e.Setting]
		}
	}
	v := s.values.signIn
	if !fromEnv[config.EnvPublicURL] {
		if err := s.askSetting(ctx, config.SettingPublicURL, "Public address of this Studio, such as https://bookstudio.example.com", true); err != nil {
			return err
		}
	}
	if !fromEnv[config.EnvOIDCIssuer] {
		if err := s.askSetting(ctx, config.SettingOIDCIssuer, "OIDC issuer, such as https://id.example.com", true); err != nil {
			return err
		}
	}
	if !fromEnv[config.EnvOIDCClientID] {
		if err := s.askSetting(ctx, config.SettingOIDCClientID, "Client id of the application for Studio", true); err != nil {
			return err
		}
	}
	if !fromEnv[config.EnvOIDCClientSecret] {
		if err := s.askClientSecret(ctx); err != nil {
			return err
		}
	}
	if !fromEnv[config.EnvOIDCOrgID] {
		if err := s.askSetting(ctx, config.SettingOIDCOrgID, "Organization id (optional, - removes it)", false); err != nil {
			return err
		}
	}
	fmt.Fprintf(s.out, "Register this redirect address at the identity provider: %s/auth/callback\n",
		strings.TrimRight(v[config.SettingPublicURL], "/"))
	if !config.IsLoopback(s.Addr) || strings.EqualFold(s.Getenv("AUDIOBOOK_ALLOW_INSECURE_LAN"), "true") {
		fmt.Fprintln(s.out, "Studio will not start like this: with sign-in it listens on a loopback address only, "+
			"without AUDIOBOOK_ALLOW_INSECURE_LAN.")
	}
	return s.sessionKey(ctx, fromEnv[config.EnvSessionKey])
}

// askSetting asks for one value, with the present one as the default.
func (s *session) askSetting(ctx context.Context, setting, question string, required bool) error {
	current := s.values.signIn[setting]
	prompt := question + ": "
	if current != "" {
		prompt = fmt.Sprintf("%s [%s]: ", question, current)
	}
	for {
		typed, err := s.Terminal.Line(ctx, prompt)
		if err != nil {
			return err
		}
		typed = strings.TrimSpace(typed)
		if setting == config.SettingPublicURL || setting == config.SettingOIDCIssuer {
			typed = strings.TrimRight(typed, "/")
		}
		switch {
		case typed == "" && current == "" && required:
			fmt.Fprintln(s.out, "This is needed for sign-in.")
			continue
		case typed == "":
			typed = current
		case typed == clearValue && !required:
			typed = ""
		}
		if typed != "" {
			if err := studiocfg.CheckSetting(setting, typed); err != nil {
				fmt.Fprintf(s.out, "It %v.\n", err)
				continue
			}
		}
		s.values.signIn[setting] = typed
		return nil
	}
}

// askClientSecret asks without showing what is typed. A saved secret is kept only for the application it
// belongs to.
func (s *session) askClientSecret(ctx context.Context) error {
	saved := s.saved.Values[config.SettingOIDCClientSecret]
	if s.saved.Values[config.SettingOIDCIssuer] != s.values.signIn[config.SettingOIDCIssuer] ||
		s.saved.Values[config.SettingOIDCClientID] != s.values.signIn[config.SettingOIDCClientID] {
		saved = ""
	}
	prompt := "Client secret: "
	if saved != "" {
		prompt = "Client secret (saved, Enter keeps it): "
	}
	for {
		typed, err := s.Terminal.Secret(ctx, prompt)
		if err != nil {
			return err
		}
		if typed = strings.TrimSpace(typed); typed == "" {
			typed = saved
		}
		if typed == "" {
			fmt.Fprintln(s.out, "This is needed for sign-in.")
			continue
		}
		if err := config.ValidateToken(typed); err != nil {
			fmt.Fprintf(s.out, "The secret %v.\n", err)
			continue
		}
		s.values.signIn[config.SettingOIDCClientSecret] = typed
		return nil
	}
}

// sessionKey makes the key that signs the sessions, keeps the saved one, or replaces it to sign everyone out.
func (s *session) sessionKey(ctx context.Context, fromEnv bool) error {
	if fromEnv {
		fmt.Fprintf(s.out, "The session key is the one of %s; to sign everyone out, change it.\n", config.EnvSessionKey)
		return nil
	}
	if len(s.values.signIn[config.SettingSessionKey]) >= minSessionKey {
		again, err := s.confirm(ctx, "Sign everyone out? (every browser has to sign in again)", false)
		if err != nil || !again {
			return err
		}
		fmt.Fprintln(s.out, "Everyone is signed out once Studio is restarted.")
	}
	b := make([]byte, sessionKeyBytes)
	if _, err := rand.Read(b); err != nil {
		return fmt.Errorf("make the session key: %w", err)
	}
	s.values.signIn[config.SettingSessionKey] = base64.RawURLEncoding.EncodeToString(b)
	return nil
}
