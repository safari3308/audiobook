package main

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	studiocfg "github.com/safari3308/audiobook/internal/config/studio"
	"github.com/safari3308/audiobook/internal/tts"
)

// enter is a terminal on which Enter is pressed at every question.
type enter struct {
	out   io.Writer
	asked int
}

func (e *enter) Write(p []byte) (int, error) { return e.out.Write(p) }
func (e *enter) Line(_ context.Context, p string) (string, error) {
	e.asked++
	_, _ = io.WriteString(e.out, p+"\n")
	return "", nil
}
func (e *enter) Secret(ctx context.Context, p string) (string, error) { return e.Line(ctx, p) }

// studioWorld gives a temporary home and working folder, and a console that never leaves the test.
func studioWorld(t *testing.T) (home string, getenv func(string) string, out *syncBuffer, term *enter, con console) {
	t.Helper()
	home = t.TempDir()
	t.Chdir(t.TempDir())
	getenv = func(k string) string {
		if k == "HOME" || k == "USERPROFILE" {
			return home
		}
		return ""
	}
	out = &syncBuffer{}
	term = &enter{out: out}
	con = console{
		terminal:      term,
		checkTTS:      func(context.Context, tts.Endpoint) error { return nil },
		studioRunning: func(context.Context, string) bool { return false },
	}
	return
}

// start runs Studio until it listens, then stops it.
func start(t *testing.T, args []string, getenv func(string) string, con console, out *syncBuffer) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	stop := &stopOnListen{syncBuffer: out, stop: cancel}
	go func() { done <- runWith(ctx, args, getenv, con, stop, nil) }()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	cancel()
}

type stopOnListen struct {
	*syncBuffer
	stop func()
}

func (s *stopOnListen) Write(p []byte) (int, error) {
	n, err := s.syncBuffer.Write(p)
	if strings.Contains(string(p), "listening on") {
		s.stop()
	}
	return n, err
}

func TestFirstStartAsksAndSecondDoesNot(t *testing.T) {
	home, getenv, out, term, con := studioWorld(t)
	args := []string{"--addr", "127.0.0.1:0"}
	start(t, args, getenv, con, out)
	if term.asked != 5 {
		t.Fatalf("asked %d times", term.asked)
	}
	info, err := os.Stat(studiocfg.SettingsPath(home))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatal(info, err)
	}
	if _, err := os.Stat(filepath.Join(studiocfg.DefaultDataDir(home), "books")); err != nil {
		t.Fatal(err)
	}
	start(t, args, getenv, con, out)
	if term.asked != 5 {
		t.Fatal("the second start asked again")
	}
}

func TestWithoutTerminalNothingIsAsked(t *testing.T) {
	const book = "data/books/0123456789ab/book.json"
	home, getenv, out, _, _ := studioWorld(t)
	args := []string{"--addr", "127.0.0.1:0"}

	// No file.
	start(t, args, getenv, console{}, out)
	if _, err := os.Stat(studiocfg.SettingsPath(home)); err == nil {
		t.Fatal("a file was written without anyone to ask")
	}
	if strings.Contains(out.String(), "audiobook setup") {
		t.Fatal(out.String())
	}

	// Books only in ./data (valid minimal legacy package so auto-migration completes cleanly).
	const cid = "aaaaaaaaaaaa"
	if err := os.MkdirAll(filepath.Join(filepath.Dir(book), "chapters"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(book, []byte(`{"id":"0123456789ab","title":"Old","language":"en","chapters":[{"id":"`+cid+`","title":"One"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(book), "chapters", cid+".json"), []byte(`{"id":"`+cid+`","paragraphs":[{"kind":"text","sentences":[{"id":"s-0","text":"Hi."}]}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	start(t, args, getenv, console{}, out)
	if !strings.Contains(out.String(), "using ./data") || !strings.Contains(out.String(), "audiobook setup") {
		t.Fatal(out.String())
	}

	// A broken file stops at once.
	if err := os.WriteFile(studiocfg.SettingsPath(home), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := run(context.Background(), args, getenv, io.Discard, nil)
	if err == nil || !strings.Contains(err.Error(), "line 1") {
		t.Fatal(err)
	}
}

func TestSetupCommand(t *testing.T) {
	home, getenv, out, term, con := studioWorld(t)
	ctx := context.Background()
	if err := runWith(ctx, []string{"setup", "--addr", "127.0.0.1:0"}, getenv, con, out, nil); err != nil {
		t.Fatal(err)
	}
	if term.asked != 5 || !strings.Contains(out.String(), "after a restart") || strings.Contains(out.String(), "listening") {
		t.Fatalf("asked %d, output %s", term.asked, out.String())
	}
	if _, err := os.Stat(studiocfg.SettingsPath(home)); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		args []string
		con  console
		want string
	}{
		"no terminal": {[]string{"setup"}, console{}, "needs a terminal"},
		"hosting":     {[]string{"setup", "--mode", "hosting"}, con, "audiobook-hosting"},
		"bad flag":    {[]string{"setup", "--nope"}, con, "parse flags"},
		"stray":       {[]string{"setup", "now"}, con, "unexpected argument"},
	} {
		err := runWith(ctx, tc.args, getenv, tc.con, io.Discard, nil)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestFailedQuestionsDoNotStartStudio(t *testing.T) {
	_, getenv, out, _, con := studioWorld(t)
	ctx, cancel := context.WithCancel(context.Background())
	con.checkTTS = func(context.Context, tts.Endpoint) error { cancel(); return nil }
	err := runWith(ctx, []string{"--addr", "127.0.0.1:0"}, getenv, con, out, nil)
	if err == nil || !strings.Contains(err.Error(), "nothing was saved") || strings.Contains(out.String(), "listening") {
		t.Fatal(err, out.String())
	}
}

func TestSetupWithoutHomeSaysWhy(t *testing.T) {
	_, _, _, _, con := studioWorld(t)
	for _, args := range [][]string{{"setup"}, {"setup", "--data-dir", "x"}} {
		err := runWith(context.Background(), args, noEnv, con, io.Discard, nil)
		if err == nil || !strings.Contains(err.Error(), "needs a home folder") || strings.Contains(err.Error(), "--data-dir") {
			t.Fatal(err)
		}
	}
}
