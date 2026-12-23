package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/safari3308/audiobook/internal/book"
)

func TestPairingSettingsAndTheirPrecedence(t *testing.T) {
	const paired, envURL = "https://books.example.com", "https://other.example.com"
	for name, c := range map[string]struct {
		env               map[string]string
		url, token        string
		usesSaved, notice bool
	}{
		"saved only":             {url: paired, token: "saved", usesSaved: true},
		"env gives both":         {env: map[string]string{"AUDIOBOOK_PUBLISH_URL": envURL, "AUDIOBOOK_PUBLISH_TOKEN": "env"}, url: envURL, token: "env"},
		"env token only":         {env: map[string]string{"AUDIOBOOK_PUBLISH_TOKEN": "env"}, url: paired, token: "env"},
		"env url, same Hosting":  {env: map[string]string{"AUDIOBOOK_PUBLISH_URL": "https://BOOKS.example.com/"}, url: "https://BOOKS.example.com", token: "saved", usesSaved: true},
		"env url, other Hosting": {env: map[string]string{"AUDIOBOOK_PUBLISH_URL": envURL}, url: envURL, notice: true},
	} {
		home := t.TempDir()
		if err := UpdateSettings(SettingsPath(home), map[string]string{SettingPublishURL: paired, SettingPublishToken: "saved"}); err != nil {
			t.Fatal(err)
		}
		env := map[string]string{"HOME": home}
		for k, v := range c.env {
			env[k] = v
		}
		cfg, err := Load(nil, func(k string) string { return env[k] })
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if cfg.PublishURL != c.url || cfg.PublishToken != c.token || cfg.PublishPaired != c.usesSaved ||
			cfg.SavedPublishToken != "saved" || cfg.SavedPublishURL != paired {
			t.Errorf("%s: url %q token %q paired %v", name, cfg.PublishURL, cfg.PublishToken, cfg.PublishPaired)
		}
		notices := strings.Join(cfg.Notices, " ")
		if strings.Contains(notices, "Studio Token") != c.notice || strings.Contains(notices, "saved\"") {
			t.Errorf("%s: notices %q", name, notices)
		}
		if cfg.HasSettings {
			t.Errorf("%s: a pairing stands in for the first-run questions", name)
		}
	}
}

func TestHostingDoesNotReadThePairing(t *testing.T) {
	home := t.TempDir()
	if err := UpdateSettings(SettingsPath(home), map[string]string{SettingPublishURL: "https://books.example.com", SettingPublishToken: "saved"}); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"HOME": home}
	cfg, err := Load([]string{"--mode", "hosting"}, func(k string) string { return env[k] })
	if err != nil || cfg.PublishToken != "" || cfg.SavedPublishToken != "" {
		t.Fatalf("%v %q", err, cfg.PublishToken)
	}
}

// Pairing writes the first config.json: a Studio that uses ./data must go on using it and still ask.
func TestPairingKeepsTheOldBooksInUse(t *testing.T) {
	work, home := t.TempDir(), t.TempDir()
	t.Chdir(work)
	store, err := book.NewStore(filepath.Join(work, "data", book.BooksDir))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Create(book.NewBook{Title: "A book", Language: "en", Chapters: []book.NewChapter{{Title: "One", Paragraphs: []book.RawParagraph{{Kind: book.KindText, Text: "A line."}}}}}); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"HOME": home}
	getenv := func(k string) string { return env[k] }
	for _, step := range []string{"before", "after"} {
		cfg, err := Load(nil, getenv)
		if err != nil || cfg.DataDir != LegacyDataDir || !cfg.LegacyData || cfg.HasSettings {
			t.Fatalf("%s pairing: %v %+v", step, err, cfg)
		}
		if err := UpdateSettings(cfg.SettingsFile, map[string]string{SettingPublishURL: "https://books.example.com", SettingPublishToken: "t"}); err != nil {
			t.Fatal(err)
		}
	}
	data, _ := os.ReadFile(SettingsPath(home))
	if strings.Contains(string(data), SettingDataDir) {
		t.Fatalf("saved: %s", data)
	}
}

func TestValidatePublishURL(t *testing.T) {
	for _, ok := range []string{"https://books.example.com", "http://localhost:8080", "http://127.0.0.1:1"} {
		if err := ValidatePublishURL(ok); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "http://books.example.com", "https://u:hunter2@books.example.com", "https://books.example.com?key=hunter2", "ftp://x"} {
		err := ValidatePublishURL(bad)
		if err == nil || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("%q: %v", bad, err)
		}
	}
}
