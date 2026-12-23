package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/safari3308/audiobook/internal/tts"
)

func codes(t *testing.T, s *VoiceStore) []string {
	t.Helper()
	list, err := s.List()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, v := range list {
		out = append(out, v.Code)
	}
	return out
}

func TestVoiceStore(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".audiobook", "config.json")
	s := NewVoiceStore(path)
	if got := codes(t, s); len(got) != 0 {
		t.Fatal(got)
	}
	for _, code := range []string{"Hải Đăng", "a/b?c=d", strings.Repeat("ă", 100)} {
		if err := s.Add(AddedVoice{Code: code, Languages: []string{"vi"}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Add(AddedVoice{Code: "Hải Đăng", Languages: []string{"en"}}); !errors.Is(err, ErrVoiceExists) {
		t.Fatal(err)
	}
	if err := s.Update(AddedVoice{Code: "a/b?c=d", Languages: []string{"vi", "en"}, Name: "Slash", Gender: "female"}); err != nil {
		t.Fatal(err)
	}
	for _, err := range []error{s.Update(AddedVoice{Code: "none", Languages: []string{"vi"}}), s.Remove("none")} {
		if !errors.Is(err, ErrVoiceUnknown) {
			t.Fatal(err)
		}
	}
	if err := s.Remove("Hải Đăng"); err != nil {
		t.Fatal(err)
	}
	if got := codes(t, s); !slices.Equal(got, []string{"a/b?c=d", strings.Repeat("ă", 100)}) {
		t.Fatal(got)
	}
	// The first write created the file. It answers none of the questions Studio asks.
	saved, err := ReadSettings(path)
	if err != nil || !saved.Exists || saved.Answered() || saved.Voices[0].Name != "Slash" || saved.Voices[0].Gender != "female" {
		t.Fatalf("%+v %v", saved, err)
	}
	info, _ := os.Stat(path)
	if info.Mode().Perm() != 0o600 {
		t.Fatal(info.Mode())
	}

	for _, bad := range []AddedVoice{
		{Code: " ", Languages: []string{"vi"}},
		{Code: strings.Repeat("a", 101), Languages: []string{"vi"}},
		{Code: "a\nb", Languages: []string{"vi"}},
		{Code: "a"},
		{Code: "a", Languages: []string{"fr"}},
		{Code: "a", Languages: []string{"vi", "vi"}},
		{Code: "a", Languages: []string{"vi"}, Gender: "other"},
		{Code: "a", Languages: []string{"vi"}, Name: strings.Repeat("n", 101)},
	} {
		if err := s.Add(bad); !errors.Is(err, ErrVoiceInvalid) {
			t.Errorf("%+v: %v", bad, err)
		}
	}
}

func TestVoicesKeepWhatTheyDoNotKnow(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	data := `{"later":{"a":1},"ttsUrl":"http://h:1","addedVoices":[{"code":"a","languages":["vi"],"tone":"warm","name":"A"}]}`
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	s := NewVoiceStore(path)
	if err := s.Update(AddedVoice{Code: "a", Languages: []string{"en"}}); err != nil {
		t.Fatal(err)
	}
	if err := UpdateSettings(path, map[string]string{SettingTTSModel: "m"}); err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	out, _ := os.ReadFile(path)
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	voice := got["addedVoices"].([]any)[0].(map[string]any)
	if got["later"] == nil || voice["tone"] != "warm" || voice["name"] != nil || got["dataDir"] != nil || got["ttsModel"] != "m" {
		t.Fatalf("%s", out)
	}
}

// Voices and another setting written at the same time are both kept.
func TestConcurrentWritersKeepEachOther(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	s := NewVoiceStore(path)
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			if err := s.Add(AddedVoice{Code: string(rune('a' + i)), Languages: []string{"vi"}}); err != nil {
				t.Error(err)
			}
		})
		wg.Go(func() {
			if err := UpdateSettings(path, map[string]string{SettingTTSURL: "http://h:1"}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	saved, err := ReadSettings(path)
	if err != nil || len(saved.Voices) != 20 || saved.Values[SettingTTSURL] != "http://h:1" {
		t.Fatalf("%d %v %v", len(saved.Voices), saved.Values, err)
	}
}

func TestVoicesEditedByHandAreChecked(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	for data, want := range map[string]string{
		`{"addedVoices":"secretish"}`:            "must be a list",
		`{"addedVoices":null}`:                   "must be a list",
		`{"addedVoices":[{"code":"secretish"}]}`: "voice 1: a language is required",
		`{"addedVoices":[{"code":"s","languages":["vi"]},{"code":"s","languages":["en"]}]}`: "voice 2: the code is there twice",
		`{"addedVoices":[],"addedVoices":[]}`:                                               "there twice",
		"{\n\"addedVoices\": [,]}":                                                          "the JSON is not valid",
		`{"ttsApi":"other"}`:                                                                "must be audiobook or openai",
		`{"ttsModel":"a\u0001"}`:                                                            "control characters",
		`{"ttsModel":"` + strings.Repeat("m", 201) + `"}`:                                   "too long",
	} {
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := ReadSettings(path)
		var file *FileError
		if !errors.As(err, &file) || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "secretish") {
			t.Errorf("%s: %v", data, err)
		}
		if err := NewVoiceStore(path).Add(AddedVoice{Code: "b", Languages: []string{"vi"}}); err == nil {
			t.Errorf("%s: a broken file was written", data)
		}
	}
}

func TestNoSettingsFile(t *testing.T) {
	s := NewVoiceStore("")
	if list, err := s.List(); list != nil || err != nil {
		t.Fatal(list, err)
	}
	if err := s.Add(AddedVoice{Code: "a", Languages: []string{"vi"}}); err == nil {
		t.Fatal("saved without a file")
	}
}

func TestTTSAPISettings(t *testing.T) {
	home := t.TempDir()
	vars := map[string]string{"HOME": home, "USERPROFILE": home}
	get := func(k string) string { return vars[k] }
	load := func() Config {
		t.Helper()
		c, err := Load(nil, get)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	if c := load(); c.TTSAPI != "audiobook" || c.CheckTTSSettings() != nil {
		t.Fatalf("%+v", c)
	}
	path := SettingsPath(home)
	if err := UpdateSettings(path, map[string]string{SettingTTSAPI: "openai", SettingTTSURL: "http://h:1", SettingTTSToken: "saved-token"}); err != nil {
		t.Fatal(err)
	}
	if c := load(); c.TTSAPI != "openai" || c.CheckTTSSettings() == nil {
		t.Fatalf("%+v", c)
	}
	// A trailing /v1 is the same address, for the saved token too.
	vars["AUDIOBOOK_TTS_URL"], vars["AUDIOBOOK_TTS_MODEL"] = "http://h:1/v1", "from-env"
	if c := load(); c.TTSModel != "from-env" || c.TTSToken != "saved-token" || c.CheckTTSSettings() != nil {
		t.Fatalf("%+v", c)
	}
	vars["AUDIOBOOK_TTS_API"] = "audiobook"
	if c := load(); c.TTSAPI != "audiobook" {
		t.Fatalf("%+v", c)
	}
	for name, value := range map[string]string{"AUDIOBOOK_TTS_API": "x", "AUDIOBOOK_TTS_MODEL": "a\x01"} {
		old := vars[name]
		vars[name] = value
		if _, err := Load(nil, get); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: %v", name, err)
		}
		vars[name] = old
	}

	delete(vars, "AUDIOBOOK_TTS_URL")
	delete(vars, "AUDIOBOOK_TTS_API")
	delete(vars, "AUDIOBOOK_TTS_MODEL")
	if err := NewVoiceStore(path).Add(AddedVoice{Code: "v", Languages: []string{"vi"}}); err != nil {
		t.Fatal(err)
	}
	e, voices, notices, err := LoadTTS(get, tts.Endpoint{Model: "m"})
	if err != nil || e != (tts.Endpoint{API: "openai", URL: "http://h:1", Token: "saved-token", Model: "m"}) || len(voices) != 1 || len(notices) != 0 {
		t.Fatalf("%+v %v %v %v", e, voices, notices, err)
	}
	// The saved token goes only to the saved address.
	e, _, notices, err = LoadTTS(get, tts.Endpoint{URL: "http://other:1", API: "audiobook"})
	if err != nil || e.Token != "" || e.API != "audiobook" || len(notices) != 1 || !strings.Contains(notices[0], "--url") {
		t.Fatalf("%+v %v %v", e, notices, err)
	}
	vars["AUDIOBOOK_TTS_TOKEN"] = "env-token"
	if e, _, _, _ = LoadTTS(get, tts.Endpoint{URL: "http://other:1", Token: "never-from-given"}); e.Token != "env-token" {
		t.Fatalf("%+v", e)
	}
	if _, _, _, err := LoadTTS(get, tts.Endpoint{URL: "http://u:pw@h"}); err == nil || strings.Contains(err.Error(), "pw") || !strings.Contains(err.Error(), "--url") {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := LoadTTS(get, tts.Endpoint{}); err == nil {
		t.Fatal("a broken file was used")
	}
}

func TestOptionsAreNamedInErrors(t *testing.T) {
	home := t.TempDir()
	get := env(map[string]string{"HOME": home, "USERPROFILE": home})
	for want, given := range map[string]tts.Endpoint{"--api": {API: "x"}, "--model": {Model: "a\x01"}} {
		if _, _, _, err := LoadTTS(get, given); err == nil || !strings.Contains(err.Error(), "invalid "+want+":") {
			t.Errorf("%s: %v", want, err)
		}
	}
}
