package main

import (
	"context"
	"encoding/binary"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	studiocfg "github.com/safari3308/audiobook/internal/config/studio"
	"github.com/safari3308/audiobook/internal/tts"
)

const ttsSecret = "cmd-s3cret-token-value"

func silence() []byte {
	b := make([]byte, 44+96000)
	le := binary.LittleEndian
	copy(b, "RIFF")
	copy(b[8:], "WAVEfmt ")
	le.PutUint32(b[16:], 16)
	le.PutUint16(b[20:], 1)
	le.PutUint16(b[22:], 1)
	le.PutUint32(b[24:], 24000)
	le.PutUint16(b[34:], 16)
	copy(b[36:], "data")
	le.PutUint32(b[40:], 96000)
	return b
}

func TestTTSCheckCommand(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+ttsSecret && r.URL.Path != "/health" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte("you sent " + r.Header.Get("Authorization")))
			return
		}
		if r.URL.Path == "/v1/audio/speech" {
			_, _ = w.Write(silence())
		}
	}))
	defer srv.Close()
	home := t.TempDir()
	if err := studiocfg.UpdateSettings(studiocfg.SettingsPath(home), map[string]string{
		studiocfg.SettingTTSURL: srv.URL, studiocfg.SettingTTSToken: ttsSecret,
		studiocfg.SettingTTSAPI: tts.APIOpenAI, studiocfg.SettingTTSModel: "m",
	}); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"HOME": home, "USERPROFILE": home}
	check := func(args ...string) (string, error) {
		out := &syncBuffer{}
		err := run(context.Background(), append([]string{"tts"}, args...), func(k string) string { return env[k] }, out, nil)
		if strings.Contains(out.String(), ttsSecret) || err != nil && strings.Contains(err.Error(), ttsSecret) {
			t.Fatalf("%q shows the token:\n%s %v", args, out, err)
		}
		return out.String(), err
	}
	before := files(t, home)
	out, err := check("check", "--voice", "Freya", "--lang", "en")
	if err != nil || !strings.Contains(out, "Checking the openai TTS API") || !strings.Contains(out, `passed  speech in en, voice "Freya": mono 16-bit PCM WAV, 24000 Hz`) {
		t.Fatalf("%v\n%s", err, out)
	}
	if out, err = check("check"); err == nil || !strings.Contains(out, "failed  voice") {
		t.Fatalf("%v\n%s", err, out)
	}
	if err := studiocfg.NewVoiceStore(studiocfg.SettingsPath(home)).Add(studiocfg.AddedVoice{Code: "A", Languages: []string{"vi"}}); err != nil {
		t.Fatal(err)
	}
	if out, err = check("check"); err != nil || !strings.Contains(out, `speech in vi, voice "A"`) {
		t.Fatalf("%v\n%s", err, out)
	}
	// The saved token goes only to the saved address.
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("the saved token went to another address")
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer other.Close()
	if out, err = check("check", "--url", other.URL, "--api", "audiobook"); err == nil || !strings.Contains(out, "saved TTS token is not used") {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, args := range [][]string{nil, {"other"}, {"check", "--token", ttsSecret}, {"check", ttsSecret}, {"check", "--lang", "fr"}, {"check", "--url", "ftp://x"}} {
		if _, err := check(args...); err == nil {
			t.Errorf("%q was taken", args)
		}
	}
	if after := files(t, home); after != before {
		t.Fatalf("files: %s", after)
	}
}

// files lists what is under dir.
func files(t *testing.T, dir string) string {
	t.Helper()
	var out []string
	err := filepath.Walk(dir, func(path string, _ os.FileInfo, err error) error {
		rel, _ := filepath.Rel(dir, path)
		out = append(out, rel)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(out[1:], " ")
}

// A Studio with the OpenAI-compatible API needs a model. The settings file that a first added voice creates
// does not stand in for the first-run questions, and ./data stays in use.
func TestStudioWithOpenAI(t *testing.T) {
	home := t.TempDir()
	t.Chdir(t.TempDir())
	env := map[string]string{"HOME": home, "USERPROFILE": home, "AUDIOBOOK_TTS_API": "openai"}
	getenv := func(k string) string { return env[k] }
	err := run(context.Background(), []string{"--addr", "127.0.0.1:0"}, getenv, io.Discard, fstest.MapFS{})
	if err == nil || !strings.Contains(err.Error(), "needs a model") {
		t.Fatal(err)
	}

	book := filepath.Join("data", "books", "0123456789ab")
	const cid = "aaaaaaaaaaaa"
	if err := os.MkdirAll(filepath.Join(book, "chapters"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(book, "book.json"), []byte(`{"id":"0123456789ab","title":"Old","language":"en","chapters":[{"id":"`+cid+`","title":"One"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(book, "chapters", cid+".json"), []byte(`{"id":"`+cid+`","paragraphs":[{"kind":"text","sentences":[{"id":"s-0","text":"Hi."}]}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	env["AUDIOBOOK_TTS_MODEL"] = "m"
	cfg, err := studiocfg.Load(nil, getenv)
	if err != nil || !cfg.LegacyData {
		t.Fatalf("%+v %v", cfg, err)
	}
	service, voices := ttsService(cfg, nil)
	if err := voices.Add(studiocfg.AddedVoice{Code: "v", Languages: []string{"vi"}, Name: "N"}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	list, err := service.Voices(ctx, "vi")
	if err != nil || len(list) != 1 || list[0].DisplayName != "N" || list[0].Source != tts.SourceAdded {
		t.Fatalf("%+v %v", list, err)
	}
	next, err := studiocfg.Load(nil, getenv)
	if err != nil || next.HasSettings || !next.LegacyData {
		t.Fatalf("%+v %v", next, err)
	}
	out := &syncBuffer{}
	stopped, stop := context.WithCancel(context.Background())
	stop()
	if err := run(stopped, []string{"--addr", "127.0.0.1:0"}, getenv, out, fstest.MapFS{}); err != nil {
		t.Fatal(err, out)
	}
}
