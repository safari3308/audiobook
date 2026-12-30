package setup

import (
	"strings"
	"testing"

	studiocfg "github.com/safari3308/audiobook/internal/config/studio"
	"github.com/safari3308/audiobook/internal/tts"
)

func TestOpenAIQuestions(t *testing.T) {
	w := newWorld(t)
	// folder, address, API (wrong, then openai), model (empty, bad, good), token
	s, err := w.run(t, "", "https://tts.example.com/v1", "other", "openai", "", "a\x01", "kokoro", secret)
	if err != nil {
		t.Fatal(err)
	}
	got := w.saved(t)
	if got["ttsApi"] != "openai" || got["ttsModel"] != "kokoro" || got["ttsUrl"] != "https://tts.example.com/v1" {
		t.Fatalf("saved %v", got)
	}
	if e := w.endpoints[0]; e != (tts.Endpoint{API: "openai", URL: "https://tts.example.com/v1", Token: secret, Model: "kokoro"}) {
		t.Fatalf("checked %+v", e)
	}
	for _, want := range []string{"Type audiobook", "needs the name of a model", "control characters", "add them in Studio",
		"the text of your Books is sent there"} {
		if !strings.Contains(s.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, s)
		}
	}

	// Enter keeps the API and the model; a /v1 more or less is the same address for the token.
	s, err = w.run(t, "", "https://tts.example.com", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if got := w.saved(t); got["ttsApi"] != "openai" || got["ttsModel"] != "kokoro" || got["ttsToken"] != secret {
		t.Fatalf("saved %v\n%s", got, s)
	}

	// Back to the Audiobook TTS API: the settings name none again, and the model is kept for later.
	s, err = w.run(t, "", "http://127.0.0.1:8000", "audiobook", "")
	if err != nil {
		t.Fatal(err)
	}
	got = w.saved(t)
	if _, there := got["ttsApi"]; there || got["ttsModel"] != "kokoro" || strings.Contains(s.String(), "sent there") {
		t.Fatalf("saved %v\n%s", got, s)
	}
}

func TestAPINamedInTheFileStays(t *testing.T) {
	w := newWorld(t)
	w.save(t, map[string]string{"ttsApi": "audiobook"})
	if _, err := w.run(t, "", "", "audiobook", ""); err != nil {
		t.Fatal(err)
	}
	if w.saved(t)["ttsApi"] != "audiobook" {
		t.Fatal("removed")
	}
}

func TestAPIFromTheEnvironment(t *testing.T) {
	w := newWorld(t)
	w.env["AUDIOBOOK_TTS_API"], w.env["AUDIOBOOK_TTS_MODEL"] = "openai", "m"
	// save them; folder, address, token
	s, err := w.run(t, "y", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if got := w.saved(t); got["ttsApi"] != "openai" || got["ttsModel"] != "m" || strings.Contains(s.String(), "wins over") {
		t.Fatalf("saved %v\n%s", got, s)
	}
	// left out: folder, address, API, token; the environment wins over what is saved
	w = newWorld(t)
	w.env["AUDIOBOOK_TTS_API"], w.env["AUDIOBOOK_TTS_MODEL"] = "openai", "m"
	s, err = w.run(t, "n", "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(s.String(), "wins over") != 2 {
		t.Fatalf("%s", s)
	}
	for name, value := range map[string]string{"AUDIOBOOK_TTS_API": "x", "AUDIOBOOK_TTS_MODEL": "a\x01"} {
		w = newWorld(t)
		w.env[name] = value
		if _, err := w.run(t, "y"); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: %v", name, err)
		}
		w.nothingSaved(t)
	}
}

// Adding a voice creates the settings file; the first run is still the first run.
func TestFileWithOnlyVoicesIsAFirstRun(t *testing.T) {
	w := newWorld(t)
	if err := studiocfg.NewVoiceStore(studiocfg.SettingsPath(w.home)).Add(studiocfg.AddedVoice{Code: "v", Languages: []string{"vi"}}); err != nil {
		t.Fatal(err)
	}
	addBook(t, "data", "0123456789ab")
	s, err := w.run(t, "", "", "", "")
	if err != nil || !strings.Contains(s.String(), "Copied 1 Book(s)") {
		t.Fatalf("%v\n%s", err, s)
	}
	saved, err := studiocfg.ReadSettings(studiocfg.SettingsPath(w.home))
	if err != nil || len(saved.Voices) != 1 {
		t.Fatalf("%+v %v", saved, err)
	}
}
