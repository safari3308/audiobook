package studio

import (
	"encoding/json"
	"fmt"
	"github.com/safari3308/audiobook/internal/config"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

const secret = "tok-5ecret-VALUE"

// homeWith returns a new home folder with a settings file that holds content, unless content is "".
func homeWith(t *testing.T, content string) string {
	t.Helper()
	home := t.TempDir()
	if content == "" {
		return home
	}
	if err := os.MkdirAll(filepath.Join(home, ".audiobook"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(SettingsPath(home), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return home
}

func addBook(t *testing.T, dataDir string) {
	t.Helper()
	dir := filepath.Join(dataDir, "books", "0123456789ab")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "book.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// Flag, then environment, then the file, then the default, for every setting on its own.
func TestOrderOfSettings(t *testing.T) {
	home := homeWith(t, `{"dataDir":"/saved/books","ttsUrl":"http://saved:8000","ttsToken":"saved-token"}`)
	bare := homeWith(t, "")
	cases := []struct {
		name, home string
		args       []string
		env        map[string]string
		data, url  string
		token      string
		addr       string
	}{
		{name: "defaults", home: bare, data: DefaultDataDir(bare), url: DefaultTTSURL, addr: "127.0.0.1:9393"},
		{name: "file", home: home, data: "/saved/books", url: "http://saved:8000", token: "saved-token", addr: "127.0.0.1:9393"},
		{name: "data dir from env", home: home, env: map[string]string{"AUDIOBOOK_DATA_DIR": "/env"},
			data: "/env", url: "http://saved:8000", token: "saved-token", addr: "127.0.0.1:9393"},
		{name: "data dir from flag", home: home, args: []string{"--data-dir", "/flag"}, env: map[string]string{"AUDIOBOOK_DATA_DIR": "/env"},
			data: "/flag", url: "http://saved:8000", token: "saved-token", addr: "127.0.0.1:9393"},
		{name: "url from env drops the saved token", home: home, env: map[string]string{"AUDIOBOOK_TTS_URL": "http://env:8000"},
			data: "/saved/books", url: "http://env:8000", addr: "127.0.0.1:9393"},
		{name: "same url written otherwise", home: home, env: map[string]string{"AUDIOBOOK_TTS_URL": "HTTP://Saved:8000/"},
			data: "/saved/books", url: "HTTP://Saved:8000", token: "saved-token", addr: "127.0.0.1:9393"},
		{name: "token from env", home: home, env: map[string]string{"AUDIOBOOK_TTS_TOKEN": "env-token"},
			data: "/saved/books", url: "http://saved:8000", token: "env-token", addr: "127.0.0.1:9393"},
		{name: "token and url from env", home: home,
			env:  map[string]string{"AUDIOBOOK_TTS_TOKEN": "env-token", "AUDIOBOOK_TTS_URL": "http://env:8000"},
			data: "/saved/books", url: "http://env:8000", token: "env-token", addr: "127.0.0.1:9393"},
		{name: "addr from env then flag", home: bare, env: map[string]string{"AUDIOBOOK_ADDR": "127.0.0.1:1"},
			data: DefaultDataDir(bare), url: DefaultTTSURL, addr: "127.0.0.1:1"},
		{name: "addr flag", home: bare, args: []string{"--addr", "127.0.0.1:2"}, env: map[string]string{"AUDIOBOOK_ADDR": "127.0.0.1:1"},
			data: DefaultDataDir(bare), url: DefaultTTSURL, addr: "127.0.0.1:2"},
		{name: "mode flag beats env", home: bare, args: []string{"--mode", "studio"}, env: map[string]string{"AUDIOBOOK_MODE": "hosting"},
			data: DefaultDataDir(bare), url: DefaultTTSURL, addr: "127.0.0.1:9393"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := map[string]string{"HOME": tc.home, "USERPROFILE": tc.home}
			for k, v := range tc.env {
				m[k] = v
			}
			c, err := Load(tc.args, env(m))
			if err != nil {
				t.Fatal(err)
			}
			if c.Addr != tc.addr || c.DataDir != tc.data || c.TTSURL != tc.url || c.TTSToken != tc.token {
				t.Fatalf("got addr=%s data=%s url=%s token=%q", c.Addr, c.DataDir, c.TTSURL, c.TTSToken)
			}
			dropped := strings.Contains(strings.Join(c.Notices, "\n"), "saved TTS token is not used")
			if wantDropped := tc.name == "url from env drops the saved token"; dropped != wantDropped {
				t.Fatalf("notices = %v", c.Notices)
			}
		})
	}
}

func TestSavedTokenWithoutSavedAddress(t *testing.T) {
	home := homeWith(t, `{"ttsToken":"abc"}`)
	c, err := Load(nil, env(map[string]string{"HOME": home}))
	if err != nil || c.TTSToken != "abc" {
		t.Fatalf("%+v %v", c, err)
	}
	c, err = Load(nil, env(map[string]string{"HOME": home, "AUDIOBOOK_TTS_URL": "http://other:1"}))
	if err != nil || c.TTSToken != "" {
		t.Fatalf("%+v %v", c, err)
	}
}

func TestTildeInTheFile(t *testing.T) {
	home := homeWith(t, `{"dataDir":"~/Books"}`)
	c, err := Load(nil, env(map[string]string{"HOME": home}))
	if err != nil || c.DataDir != filepath.Join(home, "Books") {
		t.Fatalf("%+v %v", c, err)
	}
	if ExpandHome("~", "/h") != "/h" || ExpandHome("~/a", "") != "~/a" || ExpandHome("~x", "/h") != "~x" {
		t.Fatal("ExpandHome")
	}
}

func TestOldDataFolder(t *testing.T) {
	work := t.TempDir()
	t.Chdir(work)
	home := homeWith(t, "")
	load := func(args ...string) Config {
		t.Helper()
		c, err := Load(args, env(map[string]string{"HOME": home}))
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	if c := load(); c.LegacyData {
		t.Fatal("there are no Books yet")
	}
	addBook(t, "data")
	if c := load(); !c.LegacyData || c.DataDir != "./data" {
		t.Fatalf("%+v", c)
	}
	if c := load("--data-dir", "/x"); c.LegacyData {
		t.Fatal("a chosen folder wins")
	}
	addBook(t, DefaultDataDir(home))
	if c := load(); c.LegacyData {
		t.Fatal("the new folder has Books")
	}
	// With a saved setting the old folder is not used.
	other := homeWith(t, `{"ttsUrl":"http://127.0.0.1:8000"}`)
	c, err := Load(nil, env(map[string]string{"HOME": other}))
	if err != nil || c.LegacyData || c.DataDir != DefaultDataDir(other) {
		t.Fatalf("%+v %v", c, err)
	}
}

func TestNoHomeFolder(t *testing.T) {
	for _, home := range []string{"", "relative/home"} {
		get := env(map[string]string{"HOME": home, "USERPROFILE": home})
		if _, err := Load(nil, get); err == nil || !strings.Contains(err.Error(), "--data-dir") {
			t.Fatalf("home %q: %v", home, err)
		}
		c, err := Load([]string{"--data-dir", "/x"}, get)
		if err != nil || c.SettingsFile != "" || c.DataDir != "/x" {
			t.Fatalf("%+v %v", c, err)
		}
	}
}

// Every broken file stops Studio, names the file, line and setting, keeps the file and never quotes it.
func TestBrokenFile(t *testing.T) {
	cases := []struct {
		name, content, line, setting string
	}{
		{"syntax", "{\n  \"ttsToken\": \"" + secret + "\",\n  \"ttsUrl\": oops\n}", "line 3", "ttsUrl"},
		{"token not quoted", "{\n  \"ttsToken\": " + secret + "\n}", "line 2", "ttsToken"},
		{"cut off", "{\n  \"ttsToken\": \"" + secret, "line 2", "ttsToken"},
		{"empty", "", "line 1", ""},
		{"not an object", `["` + secret + `"]`, "line 1", ""},
		{"a number", "{\n\"ttsToken\": 5}", "line 2", "ttsToken"},
		{"null", `{"dataDir": null}`, "line 1", "dataDir"},
		{"twice", `{"ttsToken":"a",` + "\n" + `"ttsToken":"` + secret + `"}`, "line 2", "ttsToken"},
		{"unknown twice", `{"` + secret + `":1,"` + secret + `":2}`, "line 1", ""},
		{"address with password", "{\n\n\"ttsUrl\": \"http://u:" + secret + "@host\"}", "line 3", "ttsUrl"},
		{"address with query", `{"ttsUrl": "http://host?t=` + secret + `"}`, "line 1", "ttsUrl"},
		{"address unparsable", `{"ttsUrl": "http://host:` + secret + `"}`, "line 1", "ttsUrl"},
		{"relative folder", `{"dataDir": "./data"}`, "line 1", "dataDir"},
		{"token with a newline", `{"ttsToken": "` + secret + `\n"}`, "line 1", "ttsToken"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			home := homeWith(t, "x")
			path := SettingsPath(home)
			if err := os.WriteFile(path, []byte(tc.content), 0o600); err != nil {
				t.Fatal(err)
			}
			_, loadErr := Load(nil, env(map[string]string{"HOME": home}))
			updateErr := UpdateSettings(path, map[string]string{SettingTTSToken: "new"})
			for _, err := range []error{loadErr, updateErr} {
				if err == nil {
					t.Fatal("no error")
				}
				msg := err.Error()
				for _, want := range []string{path, tc.line, "nothing was changed"} {
					if !strings.Contains(msg, want) {
						t.Errorf("%q lacks %q", msg, want)
					}
				}
				if tc.setting != "" && !strings.Contains(msg, `"`+tc.setting+`"`) {
					t.Errorf("%q lacks the setting %q", msg, tc.setting)
				}
				if strings.Contains(msg, secret) || strings.Contains(msg, "oops") {
					t.Errorf("the message quotes the file: %q", msg)
				}
			}
			after, _ := os.ReadFile(path)
			if string(after) != tc.content {
				t.Fatalf("the file changed: %q", after)
			}
		})
	}
}

func TestSettingsThatCannotBeRead(t *testing.T) {
	home := homeWith(t, "")
	if err := os.MkdirAll(SettingsPath(home), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(nil, env(map[string]string{"HOME": home})); err == nil {
		t.Fatal("a folder is not a settings file")
	}
	if _, err := SecureSettings(filepath.Join(home, "none")); err == nil {
		t.Fatal("missing file")
	}
}

func TestByteOrderMark(t *testing.T) {
	home := homeWith(t, "\ufeff{\"ttsUrl\":\"http://a:1\"}")
	c, err := Load(nil, env(map[string]string{"HOME": home}))
	if err != nil || c.TTSURL != "http://a:1" {
		t.Fatalf("%+v %v", c, err)
	}
}

func TestOthersCanReadTheFile(t *testing.T) {
	home := homeWith(t, `{"ttsToken":"`+secret+`"}`)
	if err := os.Chmod(SettingsPath(home), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := Load(nil, env(map[string]string{"HOME": home}))
	if err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(SettingsPath(home))
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %o", info.Mode().Perm())
	}
	if len(c.Notices) != 1 || !strings.Contains(c.Notices[0], "0600") || strings.Contains(c.Notices[0], secret) {
		t.Fatalf("notices = %v", c.Notices)
	}
}

func TestUpdateKeepsWhatItDoesNotName(t *testing.T) {
	home := homeWith(t, `{"publishToken":"later","nested":{"a":[1,true]},"ttsToken":"old","ttsUrl":"http://a:1"}`)
	path := SettingsPath(home)
	c, err := Load(nil, env(map[string]string{"HOME": home}))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Notices) != 2 || strings.Contains(strings.Join(c.Notices, ""), "publishToken") {
		t.Fatalf("notices = %v", c.Notices)
	}
	if err := UpdateSettings(path, map[string]string{SettingTTSToken: "", SettingDataDir: "/d"}); err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	data, _ := os.ReadFile(path)
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if _, there := got["ttsToken"]; there || got["publishToken"] != "later" || got["nested"] == nil ||
		got["dataDir"] != "/d" || got["ttsUrl"] != "http://a:1" {
		t.Fatalf("got %s", data)
	}
	info, _ := os.Stat(path)
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %o", info.Mode().Perm())
	}
}

func TestUpdateMakesAPrivateFolder(t *testing.T) {
	home := t.TempDir()
	if err := UpdateSettings(SettingsPath(home), map[string]string{SettingDataDir: "/d"}); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(filepath.Dir(SettingsPath(home)))
	if info.Mode().Perm() != 0o700 {
		t.Fatalf("folder mode = %o", info.Mode().Perm())
	}
}

func TestUpdateRefuses(t *testing.T) {
	home := t.TempDir()
	path := SettingsPath(home)
	for name, changes := range map[string]map[string]string{
		"unknown":  {"nope": "x"},
		"bad url":  {SettingTTSURL: "http://u:" + secret + "@h"},
		"bad path": {SettingDataDir: "rel"},
	} {
		err := UpdateSettings(path, changes)
		if err == nil || strings.Contains(err.Error(), secret) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := os.Stat(path); err == nil {
		t.Fatal("a refused change wrote the file")
	}
	file := filepath.Join(home, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := UpdateSettings(filepath.Join(file, "x", "config.json"), map[string]string{SettingDataDir: "/d"}); err == nil {
		t.Fatal("folder under a file")
	}
}

// Two writers of different settings, at the same time, lose nothing.
func TestConcurrentWriters(t *testing.T) {
	path := SettingsPath(t.TempDir())
	var wg sync.WaitGroup
	for i := range 40 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			change := map[string]string{SettingTTSURL: fmt.Sprintf("http://h:%d", i+1)}
			switch i % 3 {
			case 0:
				change = map[string]string{SettingDataDir: "/d"}
			case 1:
				change = map[string]string{SettingTTSToken: "t"}
			}
			if err := UpdateSettings(path, change); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	s, err := ReadSettings(path)
	if err != nil || len(s.Values) != 3 {
		t.Fatalf("%v %v", s.Values, err)
	}
}

func TestFlagDataDir(t *testing.T) {
	if config.FlagDataDir([]string{"--data-dir", "/a"}) != "/a" || config.FlagDataDir([]string{"--nope"}) != "" || config.FlagDataDir(nil) != "" {
		t.Fatal("config.FlagDataDir")
	}
}

func TestTildeInTheEnvironment(t *testing.T) {
	work := t.TempDir()
	t.Chdir(work)
	home := homeWith(t, "")
	get := env(map[string]string{"HOME": home, "AUDIOBOOK_DATA_DIR": "~/books"})
	c, err := Load(nil, get)
	if err != nil || c.DataDir != filepath.Join(home, "books") {
		t.Fatalf("%+v %v", c, err)
	}
	// Books under the name as it is written, made by an older version, are not lost from sight.
	addBook(t, "~/books")
	if c, err = Load(nil, get); err != nil || c.DataDir != "~/books" {
		t.Fatalf("%+v %v", c, err)
	}
}

// With settings, an empty folder next to Books in ./data is said, with the way out; nothing moves.
func TestBooksInTheOldFolderAreNamed(t *testing.T) {
	t.Chdir(t.TempDir())
	home := homeWith(t, `{"ttsUrl":"http://127.0.0.1:8000"}`)
	get := env(map[string]string{"HOME": home})
	said := func() bool {
		t.Helper()
		c, err := Load(nil, get)
		if err != nil || c.DataDir != DefaultDataDir(home) {
			t.Fatalf("%+v %v", c, err)
		}
		old, _ := filepath.Abs("data")
		notices := strings.Join(c.Notices, "\n")
		return strings.Contains(notices, old) && strings.Contains(notices, "audiobook setup")
	}
	if said() {
		t.Fatal("there are no Books")
	}
	addBook(t, "data")
	if !said() {
		t.Fatal("not said")
	}
	addBook(t, DefaultDataDir(home))
	if said() {
		t.Fatal("the folder has Books")
	}
}

func TestLLMSettingsOrderAndValidation(t *testing.T) {
	home := homeWith(t, `{"llmUrl":"http://127.0.0.1:11434/v1","llmToken":"llm-saved-secret","llmModel":"qwen2.5:7b"}`)
	c, err := Load(nil, env(map[string]string{"HOME": home}))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if c.LLMURL != "http://127.0.0.1:11434/v1" || c.LLMToken != "llm-saved-secret" || c.LLMModel != "qwen2.5:7b" {
		t.Fatalf("got url=%q token=%q model=%q", c.LLMURL, c.LLMToken, c.LLMModel)
	}

	// Same address with different case/trailing slash keeps saved token.
	c, err = Load(nil, env(map[string]string{"HOME": home, "AUDIOBOOK_LLM_URL": "HTTP://127.0.0.1:11434/"}))
	if err != nil {
		t.Fatalf("Load same url: %v", err)
	}
	if c.LLMToken != "llm-saved-secret" {
		t.Fatalf("expected saved token kept, got %q", c.LLMToken)
	}

	// Different URL drops saved token and emits notice without leaking secret.
	c, err = Load(nil, env(map[string]string{"HOME": home, "AUDIOBOOK_LLM_URL": "https://api.example.com/v1"}))
	if err != nil {
		t.Fatalf("Load other url: %v", err)
	}
	if c.LLMToken != "" {
		t.Fatalf("expected saved token dropped, got %q", c.LLMToken)
	}
	joined := strings.Join(c.Notices, "\n")
	if !strings.Contains(joined, "saved LLM token is not used") || strings.Contains(joined, "llm-saved-secret") {
		t.Fatalf("unexpected notices: %v", c.Notices)
	}

	// Env overrides token and model.
	c, err = Load(nil, env(map[string]string{
		"HOME":                home,
		"AUDIOBOOK_LLM_URL":   "https://api.example.com/v1/",
		"AUDIOBOOK_LLM_TOKEN": "env-llm-tok",
		"AUDIOBOOK_LLM_MODEL": "gpt-4o-mini",
	}))
	if err != nil {
		t.Fatalf("Load env override: %v", err)
	}
	if c.LLMURL != "https://api.example.com/v1" || c.LLMToken != "env-llm-tok" || c.LLMModel != "gpt-4o-mini" || !c.LLMTokenFromEnv {
		t.Fatalf("got url=%q token=%q model=%q fromEnv=%v", c.LLMURL, c.LLMToken, c.LLMModel, c.LLMTokenFromEnv)
	}

	// Invalid URL and model from env fail without quoting the value.
	if _, err := Load(nil, env(map[string]string{"HOME": home, "AUDIOBOOK_LLM_URL": "http://u:" + secret + "@host"})); err == nil || strings.Contains(err.Error(), secret) {
		t.Fatalf("expected safe error for bad AUDIOBOOK_LLM_URL, got %v", err)
	}
	if _, err := Load(nil, env(map[string]string{"HOME": home, "AUDIOBOOK_LLM_MODEL": "bad\n" + secret})); err == nil || strings.Contains(err.Error(), secret) {
		t.Fatalf("expected safe error for bad AUDIOBOOK_LLM_MODEL, got %v", err)
	}

	// ValidateLLMURL and ValidateLLMModel directly.
	for _, bad := range []string{"ftp://host", "http://host?k=" + secret, "http://host#frag", "not-a-url"} {
		if err := ValidateLLMURL(bad); err == nil || strings.Contains(err.Error(), secret) {
			t.Errorf("ValidateLLMURL(%q) = %v", bad, err)
		}
	}
	if err := ValidateLLMURL("https://api.example.com/v1"); err != nil {
		t.Errorf("valid URL rejected: %v", err)
	}
	if err := ValidateLLMModel(strings.Repeat("a", maxModel+1)); err == nil {
		t.Error("overlong model should fail")
	}
	if err := CheckSetting(SettingLLMURL, "http://127.0.0.1:11434"); err != nil {
		t.Errorf("CheckSetting llmUrl: %v", err)
	}
	if err := CheckSetting(SettingLLMToken, "tok"); err != nil {
		t.Errorf("CheckSetting llmToken: %v", err)
	}
	if err := CheckSetting(SettingLLMModel, "llama3"); err != nil {
		t.Errorf("CheckSetting llmModel: %v", err)
	}
}
