package setup

import (
	"context"
	"strings"
	"testing"

	"github.com/safari3308/audiobook/internal/config"
	studiocfg "github.com/safari3308/audiobook/internal/config/studio"
)

const clientSecret = "cl1ent-s3cret-VALUE"

// remote runs setup with the question about other computers answered by the script, after the four Enter of the
// Books folder and the TTS service.
func (w *world) remote(t *testing.T, answers ...string) (*script, error) {
	t.Helper()
	s := &script{remote: true, answers: append([]string{"", "", "", ""}, answers...)}
	err := Run(context.Background(), w.options(s))
	shown := s.String()
	if err != nil {
		shown += err.Error()
	}
	key := ""
	if saved, readErr := studiocfg.ReadSettings(w.path()); readErr == nil {
		key = saved.Values[config.SettingSessionKey]
	}
	for _, secret := range []string{clientSecret, key, w.env[config.EnvSessionKey]} {
		if secret != "" && strings.Contains(shown, secret) {
			t.Fatalf("the output holds a secret:\n%s", shown)
		}
	}
	return s, err
}

// A later run: the saved answers are offered, so the same four Enter come first.
func turnOn(t *testing.T, w *world) map[string]string {
	t.Helper()
	if _, err := w.remote(t, "y", "https://bookstudio.example.com/", "https://id.example.com", "studio", clientSecret, ""); err != nil {
		t.Fatal(err)
	}
	return w.saved(t)
}

func TestSetupTurnsSignInOn(t *testing.T) {
	w := newWorld(t)
	s, err := w.remote(t, "y",
		"", "http://bookstudio.example.com", "https://bookstudio.example.com/", // needed, not https, good
		"https://id.example.com", "studio",
		"", "bad\x01secret", clientSecret,
		"bad org", "12345")
	if err != nil {
		t.Fatalf("%v\n%s", err, s.String())
	}
	got := w.saved(t)
	for name, want := range map[string]string{
		config.SettingPublicURL: "https://bookstudio.example.com", config.SettingOIDCIssuer: "https://id.example.com",
		config.SettingOIDCClientID: "studio", config.SettingOIDCClientSecret: clientSecret, config.SettingOIDCOrgID: "12345",
	} {
		if got[name] != want {
			t.Errorf("%s = %q, want %q", name, got[name], want)
		}
	}
	if len(got[config.SettingSessionKey]) < 48 {
		t.Error("no session key was made")
	}
	if !strings.Contains(s.String(), "https://bookstudio.example.com/auth/callback") || !strings.Contains(s.String(), "[y/N]") {
		t.Errorf("output:\n%s", s.String())
	}
	// The secret is asked without echo.
	hidden := 0
	for _, h := range s.hidden {
		if h {
			hidden++
		}
	}
	if hidden != 4 { // the TTS token and three tries for the secret
		t.Errorf("%d hidden prompts", hidden)
	}
}

func TestSetupKeepsSignInAndSignsEveryoneOut(t *testing.T) {
	w := newWorld(t)
	before := turnOn(t, w)
	if _, err := w.remote(t, "", "", "", "", "", "", ""); err != nil { // all kept, nobody signed out
		t.Fatal(err)
	}
	if after := w.saved(t); after[config.SettingSessionKey] != before[config.SettingSessionKey] ||
		after[config.SettingOIDCClientSecret] != clientSecret {
		t.Fatal("Enter did not keep what was saved")
	}
	s, err := w.remote(t, "", "", "", "", "", "", "y")
	if err != nil {
		t.Fatal(err)
	}
	after := w.saved(t)
	if after[config.SettingSessionKey] == before[config.SettingSessionKey] || !strings.Contains(s.String(), "Sign everyone out?") {
		t.Fatal("everyone is still signed in")
	}
	// The secret is kept only for the application it belongs to.
	s, err = w.remote(t, "", "", "https://other.example.com", "", "", "new-secret-VALUE", "", "")
	if err != nil || w.saved(t)[config.SettingOIDCClientSecret] != "new-secret-VALUE" {
		t.Fatalf("%v\n%s", err, s.String())
	}
}

func TestSetupTurnsSignInOff(t *testing.T) {
	w := newWorld(t)
	turnOn(t, w)
	w.save(t, map[string]string{config.SettingOIDCOrgID: "12345", config.SettingOIDCAdminEmails: "boss@example.com"})
	s, err := w.remote(t, "n")
	if err != nil {
		t.Fatal(err)
	}
	for name := range w.saved(t) {
		for _, e := range config.SignInSettings {
			if name == e.Setting {
				t.Errorf("%s is still saved", name)
			}
		}
	}
	if !strings.Contains(s.String(), "Sign-in is off") {
		t.Error("not said")
	}
}

func TestSetupInterruptedAtSignInSavesNothing(t *testing.T) {
	w := newWorld(t)
	if _, err := w.remote(t, "y", "https://bookstudio.example.com"); err != ErrInterrupted {
		t.Fatal(err)
	}
	w.nothingSaved(t)
}

func TestSetupSavesTheSignInOfTheEnvironment(t *testing.T) {
	w := newWorld(t)
	key := strings.Repeat("e", 40)
	w.env = map[string]string{
		config.EnvPublicURL: "https://bookstudio.example.com/", config.EnvOIDCIssuer: "https://id.example.com",
		config.EnvOIDCClientID: "studio", config.EnvOIDCClientSecret: clientSecret, config.EnvSessionKey: key,
		config.EnvAdminEmails: "boss@example.com", "AUDIOBOOK_OIDC_ADMIN_ROLE": "boss",
	}
	// Save them, then the folder and TTS questions, "open" and the organization id.
	s := &script{remote: true, answers: []string{"y", "", "", "", "", "", ""}}
	if err := Run(context.Background(), w.options(s)); err != nil {
		t.Fatalf("%v\n%s", err, s.String())
	}
	got := w.saved(t)
	if got[config.SettingSessionKey] != key || got[config.SettingOIDCClientSecret] != clientSecret ||
		got[config.SettingPublicURL] != "https://bookstudio.example.com" || got[config.SettingOIDCAdminEmails] != "boss@example.com" {
		t.Fatalf("saved %v", got)
	}
	out := s.String()
	// A trailing slash is all that differs from what was saved: nothing to warn about.
	if strings.Contains(out, config.EnvPublicURL+" is set") {
		t.Errorf("output:\n%s", out)
	}
	if strings.Contains(out, clientSecret) || strings.Contains(out, key) || !strings.Contains(out, "[Y/n]") ||
		!strings.Contains(out, "AUDIOBOOK_OIDC_ADMIN_ROLE is set") {
		t.Errorf("output:\n%s", out)
	}

	for name, bad := range map[string]string{config.EnvSessionKey: "short", config.EnvPublicURL: "http://x.example.com"} {
		w := newWorld(t)
		w.env = map[string]string{name: bad}
		s := &script{answers: []string{"y"}}
		if err := Run(context.Background(), w.options(s)); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: %v", name, err)
		}
		w.nothingSaved(t)
	}
}

func TestSetupWithASessionKeyInTheEnvironment(t *testing.T) {
	w := newWorld(t)
	w.env = map[string]string{config.EnvSessionKey: strings.Repeat("e", 40)}
	// Not saved: setup makes a key of its own for the day the variable is gone, and says who wins.
	s := &script{remote: true, answers: []string{"n", "", "", "", "", "y", "https://bookstudio.example.com", "https://id.example.com", "studio", clientSecret, ""}}
	if err := Run(context.Background(), w.options(s)); err != nil {
		t.Fatalf("%v\n%s", err, s.String())
	}
	if got := w.saved(t)[config.SettingSessionKey]; got == w.env[config.EnvSessionKey] || len(got) < 48 {
		t.Error("the key of the environment was saved, or none was made")
	}
	if !strings.Contains(s.String(), config.EnvSessionKey+" is set: it applies") {
		t.Errorf("output:\n%s", s.String())
	}
}

func TestSetupSaysWhenTheAddressWillNotDo(t *testing.T) {
	w := newWorld(t)
	w.env = map[string]string{"AUDIOBOOK_ALLOW_INSECURE_LAN": "true"}
	s, err := w.remote(t, "y", "https://bookstudio.example.com", "https://id.example.com", "studio", clientSecret, "")
	if err != nil || !strings.Contains(s.String(), "will not start") {
		t.Fatalf("%v\n%s", err, s.String())
	}
}
