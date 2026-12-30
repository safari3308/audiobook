package setup

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	studiocfg "github.com/safari3308/audiobook/internal/config/studio"
	"github.com/safari3308/audiobook/internal/tts"
)

const secret = "tok-5ecret-VALUE"

// script is a Terminal that types the given answers and records everything shown.
type script struct {
	bytes.Buffer
	answers []string
	hidden  []bool // whether each prompt was for a secret
	onAsk   func(prompt string)
	// remote hands the question about other computers to the answers; else it gets its default, Enter.
	remote bool
}

func (s *script) next(prompt string, hidden bool) (string, error) {
	s.WriteString(prompt)
	if !s.remote && strings.HasPrefix(prompt, "Open Studio from other computers?") {
		s.WriteString("\n")
		return "", nil
	}
	s.hidden = append(s.hidden, hidden)
	if s.onAsk != nil {
		s.onAsk(prompt)
	}
	if len(s.answers) == 0 {
		return "", io.EOF
	}
	a := s.answers[0]
	s.answers = s.answers[1:]
	s.WriteString("\n")
	return a, nil
}

func (s *script) Line(_ context.Context, p string) (string, error)   { return s.next(p, false) }
func (s *script) Secret(_ context.Context, p string) (string, error) { return s.next(p, true) }

// world is a home folder and a working folder of their own.
type world struct {
	home, work string
	env        map[string]string
	checked    []string // "url token" of every check
	endpoints  []tts.Endpoint
	checkErr   []error
	running    bool
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{home: t.TempDir(), work: t.TempDir(), env: map[string]string{}}
	t.Chdir(w.work)
	return w
}

func (w *world) getenv(k string) string {
	if k == "HOME" || k == "USERPROFILE" {
		return w.home
	}
	return w.env[k]
}

func (w *world) options(term Terminal) Options {
	return Options{
		Terminal: term, Getenv: w.getenv, Addr: "127.0.0.1:0",
		CheckTTS: func(_ context.Context, e tts.Endpoint) error {
			w.checked = append(w.checked, e.URL+" "+e.Token)
			w.endpoints = append(w.endpoints, e)
			if len(w.checkErr) == 0 {
				return nil
			}
			err := w.checkErr[0]
			w.checkErr = w.checkErr[1:]
			return err
		},
		StudioRunning: func(context.Context, string) bool { return w.running },
	}
}

func (w *world) run(t *testing.T, answers ...string) (*script, error) {
	t.Helper()
	s := &script{answers: answers}
	err := Run(context.Background(), w.options(s))
	if err != nil && strings.Contains(err.Error(), secret) {
		t.Fatalf("the error holds the token: %v", err)
	}
	if strings.Contains(s.String(), secret) {
		t.Fatalf("the output holds the token:\n%s", s.String())
	}
	return s, err
}

func (w *world) path() string { return studiocfg.SettingsPath(w.home) }

func (w *world) saved(t *testing.T) map[string]string {
	t.Helper()
	s, err := studiocfg.ReadSettings(w.path())
	if err != nil {
		t.Fatal(err)
	}
	if !s.Exists {
		t.Fatal("nothing was saved")
	}
	return s.Values
}

func (w *world) nothingSaved(t *testing.T) {
	t.Helper()
	if _, err := os.Stat(w.path()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("something was saved: %v", err)
	}
}

func (w *world) save(t *testing.T, values map[string]string) {
	t.Helper()
	if err := studiocfg.UpdateSettings(w.path(), values); err != nil {
		t.Fatal(err)
	}
}

func TestThreeTimesEnter(t *testing.T) {
	w := newWorld(t)
	s, err := w.run(t, "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"dataDir": studiocfg.DefaultDataDir(w.home), "ttsUrl": "http://127.0.0.1:8000"}
	if got := w.saved(t); len(got) != 2 || got["dataDir"] != want["dataDir"] || got["ttsUrl"] != want["ttsUrl"] {
		t.Fatalf("saved %v", got)
	}
	if len(s.hidden) != 4 || s.hidden[0] || s.hidden[1] || s.hidden[2] || !s.hidden[3] {
		t.Fatalf("hidden = %v", s.hidden)
	}
	for _, want := range []string{"Folder for the Books [", "TTS service address [http://127.0.0.1:8000]", "audiobook or openai [audiobook]", "TTS token [empty]", "Saved the settings to " + w.path()} {
		if !strings.Contains(s.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, s.String())
		}
	}
	for path, mode := range map[string]os.FileMode{w.path(): 0o600, filepath.Dir(w.path()): 0o700} {
		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm() != mode {
			t.Fatalf("%s: %v %v", path, info, err)
		}
	}
}

func TestTypedAnswers(t *testing.T) {
	w := newWorld(t)
	file := filepath.Join(w.work, "afile")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := w.run(t, file, "~/Books", "ftp://x", "http://u:"+secret+"@h", "http://tts:1/", "", "bad\x01token", " "+secret+" ")
	if err != nil {
		t.Fatal(err)
	}
	got := w.saved(t)
	if got["dataDir"] != filepath.Join(w.home, "Books") || got["ttsUrl"] != "http://tts:1" || got["ttsToken"] != secret {
		t.Fatalf("saved %v", got)
	}
	for _, want := range []string{"this is a file", "must be an http", "user name or password", "control characters"} {
		if !strings.Contains(s.String(), want) {
			t.Errorf("output lacks %q", want)
		}
	}
}

func TestSecondRunKeepsChangesAndRemoves(t *testing.T) {
	w := newWorld(t)
	w.save(t, map[string]string{"dataDir": "/books", "ttsUrl": "http://a:1", "ttsToken": secret})

	s, err := w.run(t, "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(s.String(), "saved, Enter keeps it") || w.saved(t)["ttsToken"] != secret {
		t.Fatalf("token not kept:\n%s", s)
	}
	if w.checked[0] != "http://a:1 "+secret {
		t.Fatalf("checked %v", w.checked)
	}

	if _, err := w.run(t, "", "", "", "-"); err != nil {
		t.Fatal(err)
	}
	if _, there := w.saved(t)["ttsToken"]; there {
		t.Fatal("token not removed")
	}
}

func TestSavedTokenStaysWithItsAddress(t *testing.T) {
	w := newWorld(t)
	w.save(t, map[string]string{"ttsUrl": "http://a:1", "ttsToken": secret})
	w.checkErr = []error{errUnreachable}
	s, err := w.run(t, "", "http://b:1", "", "", "n")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(s.String(), "belongs to another address") {
		t.Fatalf("output:\n%s", s)
	}
	if got := w.saved(t); got["ttsUrl"] != "http://b:1" || got["ttsToken"] != "" || w.checked[0] != "http://b:1 " {
		t.Fatalf("saved %v, checked %v", got, w.checked)
	}

	// Going back to the address of the token, in the same run, offers it again.
	w = newWorld(t)
	w.save(t, map[string]string{"ttsUrl": "http://a:1", "ttsToken": secret})
	w.checkErr = []error{errUnreachable}
	if _, err := w.run(t, "", "http://b:1", "", "", "y", "http://a:1", "", ""); err != nil {
		t.Fatal(err)
	}
	if got := w.saved(t); got["ttsToken"] != secret {
		t.Fatalf("saved %v", got)
	}
}

func TestFailedCheck(t *testing.T) {
	w := newWorld(t)
	w.checkErr = []error{errUnreachable, ErrTokenRefused}
	s, err := w.run(t, "", "", "", "", "maybe", "y", "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"unreachable", "refused the token (no token was given)", "Type y or n."} {
		if !strings.Contains(s.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, s)
		}
	}
	// "y" asked again, Enter at the second question saved them as they are.
	if len(w.checked) != 2 {
		t.Fatalf("checked %v", w.checked)
	}
	w.saved(t)
}

func TestEnvironmentValues(t *testing.T) {
	set := func(w *world) {
		w.env = map[string]string{
			"AUDIOBOOK_DATA_DIR": "envbooks", "AUDIOBOOK_TTS_URL": "http://env:1/", "AUDIOBOOK_TTS_TOKEN": secret,
		}
	}
	t.Run("saved on yes", func(t *testing.T) {
		w := newWorld(t)
		set(w)
		s, err := w.run(t, "", "")
		if err != nil {
			t.Fatal(err)
		}
		got := w.saved(t)
		dir, _ := filepath.Abs("envbooks")
		if got["dataDir"] != dir || got["ttsUrl"] != "http://env:1" || got["ttsToken"] != secret {
			t.Fatalf("saved %v", got)
		}
		if !strings.Contains(s.String(), "AUDIOBOOK_DATA_DIR, AUDIOBOOK_TTS_URL, AUDIOBOOK_TTS_TOKEN") {
			t.Fatalf("output:\n%s", s)
		}
		if strings.Contains(s.String(), "wins over") {
			t.Fatalf("the saved values are the same:\n%s", s)
		}
	})
	t.Run("left out on no", func(t *testing.T) {
		w := newWorld(t)
		set(w)
		s, err := w.run(t, "n", "", "", "", "")
		if err != nil {
			t.Fatal(err)
		}
		got := w.saved(t)
		if got["ttsUrl"] != "http://127.0.0.1:8000" || got["ttsToken"] != "" {
			t.Fatalf("saved %v", got)
		}
		if strings.Count(s.String(), "wins over") != 3 {
			t.Fatalf("output:\n%s", s)
		}
	})
	t.Run("only a token", func(t *testing.T) {
		w := newWorld(t)
		w.env = map[string]string{"AUDIOBOOK_TTS_TOKEN": secret}
		if _, err := w.run(t, "y", "", "http://typed:1", ""); err != nil {
			t.Fatal(err)
		}
		if got := w.saved(t); got["ttsUrl"] != "http://typed:1" || got["ttsToken"] != secret {
			t.Fatalf("saved %v", got)
		}
	})
	t.Run("a bad address is not echoed", func(t *testing.T) {
		w := newWorld(t)
		w.env = map[string]string{"AUDIOBOOK_TTS_URL": "http://u:" + secret + "@h"}
		if _, err := w.run(t, "y"); err == nil {
			t.Fatal("accepted")
		}
		w.nothingSaved(t)
	})
	t.Run("a bad token is not echoed", func(t *testing.T) {
		w := newWorld(t)
		w.env = map[string]string{"AUDIOBOOK_TTS_TOKEN": secret + "\n"}
		if _, err := w.run(t, "y"); err == nil {
			t.Fatal("accepted")
		}
		w.nothingSaved(t)
	})
	t.Run("a file as folder", func(t *testing.T) {
		w := newWorld(t)
		if err := os.WriteFile("f", nil, 0o600); err != nil {
			t.Fatal(err)
		}
		w.env = map[string]string{"AUDIOBOOK_DATA_DIR": "f"}
		if _, err := w.run(t, "y"); err == nil {
			t.Fatal("accepted")
		}
		w.nothingSaved(t)
	})
}

func TestInterruptedSavesNothing(t *testing.T) {
	for n := range 4 {
		w := newWorld(t)
		addBook(t, "data", "0123456789ab")
		if _, err := w.run(t, make([]string, n)...); !errors.Is(err, ErrInterrupted) {
			t.Fatalf("after %d answers: %v", n, err)
		}
		w.nothingSaved(t)
		if _, err := os.Stat(filepath.Join(w.home, ".audiobook")); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("the folder was made")
		}
	}
	// Ctrl-C while the service is being asked.
	w := newWorld(t)
	ctx, cancel := context.WithCancel(context.Background())
	o := w.options(&script{answers: []string{"", "", "", ""}})
	o.CheckTTS = func(context.Context, tts.Endpoint) error { cancel(); return errUnreachable }
	if err := Run(ctx, o); !errors.Is(err, ErrInterrupted) {
		t.Fatal(err)
	}
	w.nothingSaved(t)
}

func TestNoHomeOrBrokenFile(t *testing.T) {
	err := Run(context.Background(), Options{Terminal: &script{}, Getenv: func(string) string { return "" }})
	if err == nil || !strings.Contains(err.Error(), "home folder") {
		t.Fatal(err)
	}
	w := newWorld(t)
	if err := os.MkdirAll(filepath.Dir(w.path()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(w.path(), []byte(`{"ttsToken": `+secret), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := w.run(t, "", "", "")
	var broken *studiocfg.FileError
	if !errors.As(err, &broken) || s.Len() != 0 {
		t.Fatalf("%v, output %q", err, s.String())
	}
}

// A change made by another writer while the questions are open survives.
func TestOtherWritersSettingsSurvive(t *testing.T) {
	w := newWorld(t)
	w.save(t, map[string]string{"ttsUrl": "http://a:1"})
	s := &script{answers: []string{"", "http://b:1", "", ""}}
	s.onAsk = func(prompt string) {
		if strings.HasPrefix(prompt, "TTS token") {
			data := []byte(`{"ttsUrl":"http://a:1","publishUrl":"https://h"}`)
			if err := os.WriteFile(w.path(), data, 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := Run(context.Background(), w.options(s)); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(w.path())
	if !strings.Contains(string(data), "publishUrl") || !strings.Contains(string(data), "http://b:1") {
		t.Fatalf("%s", data)
	}
}

func TestAnotherFolderLaterCopiesNothing(t *testing.T) {
	w := newWorld(t)
	old := filepath.Join(w.work, "old")
	addBook(t, old, "0123456789ab")
	w.save(t, map[string]string{"dataDir": old})
	next := filepath.Join(w.work, "next")
	s, err := w.run(t, next, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(s.String(), "The Books stay in "+old) {
		t.Fatalf("output:\n%s", s)
	}
	if _, err := os.Stat(next); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("something was copied")
	}
}

func TestFlagDataDirIsSaid(t *testing.T) {
	w := newWorld(t)
	s := &script{answers: []string{"", "", "", ""}}
	o := w.options(s)
	o.FlagDataDir = "/flag"
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(s.String(), "--data-dir was given") {
		t.Fatal(s.String())
	}
}

// A folder that cannot be saved is refused at the question, not after the copy.
func TestControlCharactersInTheFolder(t *testing.T) {
	w := newWorld(t)
	s, err := w.run(t, "/tmp/a\x1b[A", "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(s.String(), "control characters") || w.saved(t)["dataDir"] != studiocfg.DefaultDataDir(w.home) {
		t.Fatal(s.String())
	}

	w = newWorld(t)
	w.env["AUDIOBOOK_DATA_DIR"] = "/tmp/a\tb"
	checked := false
	o := w.options(&script{answers: []string{"y"}})
	o.CheckTTS = func(context.Context, tts.Endpoint) error { checked = true; return nil }
	if err := Run(context.Background(), o); err == nil || checked {
		t.Fatal(err, checked)
	}
	w.nothingSaved(t)
}

func TestTildeFromTheEnvironment(t *testing.T) {
	w := newWorld(t)
	w.env["AUDIOBOOK_DATA_DIR"] = " ~/envbooks "
	s, err := w.run(t, "y", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if w.saved(t)["dataDir"] != filepath.Join(w.home, "envbooks") || strings.Contains(s.String(), "wins over") {
		t.Fatal(w.saved(t), s.String())
	}
}
