package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/safari3308/audiobook/internal/config"
	studiocfg "github.com/safari3308/audiobook/internal/config/studio"
)

const (
	testSecret = "cl1ent-s3cret-VALUE"
	testKey    = "k3y-0123456789abcdef0123456789abcdef"
)

var signInFile = map[string]string{
	config.SettingPublicURL: "https://bookstudio.example.com", config.SettingOIDCIssuer: "https://id.example.com",
	config.SettingOIDCClientID: "studio", config.SettingOIDCClientSecret: testSecret, config.SettingSessionKey: testKey,
}

var signInEnv = map[string]string{
	config.EnvPublicURL: "https://bookstudio.example.com", config.EnvOIDCIssuer: "https://id.example.com",
	config.EnvOIDCClientID: "studio", config.EnvOIDCClientSecret: testSecret, config.EnvSessionKey: testKey,
}

// startStudio runs Studio in a home of its own until it listens or gives up, and answers what it printed.
func startStudio(t *testing.T, saved, env map[string]string, args ...string) (string, error) {
	t.Helper()
	home := t.TempDir()
	t.Chdir(t.TempDir())
	if saved != nil {
		data, _ := json.Marshal(saved)
		if err := os.MkdirAll(filepath.Join(home, ".audiobook"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(studiocfg.SettingsPath(home), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	getenv := func(k string) string {
		if k == "HOME" || k == "USERPROFILE" {
			return home
		}
		return env[k]
	}
	out := &syncBuffer{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- run(ctx, append([]string{"--addr", "127.0.0.1:0"}, args...), getenv, out, nil)
	}()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case err := <-done:
			return out.String(), err
		default:
		}
		if strings.Contains(out.String(), "listening on") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	err := <-done
	return out.String(), err
}

func without(values map[string]string, key string) map[string]string {
	out := map[string]string{}
	for k, v := range values {
		if k != key {
			out[k] = v
		}
	}
	return out
}

func checkRefused(t *testing.T, what, out string, err error, want string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(out, "listening") {
		t.Errorf("%s: err %v, output %q", what, err, out)
		return
	}
	for _, secret := range []string{testSecret, testKey} {
		if strings.Contains(err.Error()+out, secret) {
			t.Errorf("%s: a secret is shown", what)
		}
	}
}

func TestEachMissingSignInSettingStopsTheStart(t *testing.T) {
	for _, s := range config.SignInSettings {
		if _, needed := signInEnv[s.Env]; !needed {
			continue
		}
		out, err := startStudio(t, without(signInFile, s.Setting), nil)
		checkRefused(t, "file without "+s.Setting, out, err, s.Env)
		out, err = startStudio(t, nil, without(signInEnv, s.Env))
		checkRefused(t, "environment without "+s.Env, out, err, s.Env)
		// Alone, too.
		out, err = startStudio(t, nil, map[string]string{s.Env: signInEnv[s.Env]})
		checkRefused(t, "only "+s.Env, out, err, "missing")
	}
	out, err := startStudio(t, map[string]string{config.SettingOIDCOrgID: "123"}, nil)
	checkRefused(t, "only the organization", out, err, config.EnvOIDCIssuer)
}

func TestSignInNeedsALoopbackAddress(t *testing.T) {
	env := map[string]string{"AUDIOBOOK_ALLOW_INSECURE_LAN": "true"}
	out, err := startStudio(t, signInFile, env)
	checkRefused(t, "LAN allowed", out, err, "loopback")
	out, err = startStudio(t, signInFile, env, "--addr", "0.0.0.0:0")
	checkRefused(t, "every address", out, err, "loopback")
	out, err = startStudio(t, signInFile, nil, "--addr", "0.0.0.0:0")
	checkRefused(t, "every address without the override", out, err, "loopback")
}

func TestStartsWithACompleteSignIn(t *testing.T) {
	for name, tc := range map[string][2]map[string]string{"file": {signInFile, nil}, "environment": {nil, signInEnv}} {
		out, err := startStudio(t, tc[0], tc[1])
		if err != nil || !strings.Contains(out, "sign-in is on: open Studio at https://bookstudio.example.com") {
			t.Errorf("%s: %v %q", name, err, out)
		}
		if strings.Contains(out, testSecret) || strings.Contains(out, testKey) {
			t.Errorf("%s: a secret is printed", name)
		}
	}
}

// An installation from before this spec starts as it did.
func TestSettingsWithoutSignInStartAsBefore(t *testing.T) {
	out, err := startStudio(t, map[string]string{"ttsUrl": "http://127.0.0.1:8000"}, nil)
	if err != nil || !strings.Contains(out, "listening on") || strings.Contains(out, "sign-in") {
		t.Errorf("%v %q", err, out)
	}
}
