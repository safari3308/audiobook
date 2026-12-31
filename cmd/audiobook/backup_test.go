package main

import (
	"archive/zip"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/config"
	studiocfg "github.com/safari3308/audiobook/internal/config/studio"
	"github.com/safari3308/audiobook/internal/disk"
)

// answers is a terminal that gives the answers in turn, then Enter.
type answers struct {
	io.Writer
	lines []string
	asked []string
}

func (a *answers) Line(_ context.Context, prompt string) (string, error) {
	a.asked = append(a.asked, prompt)
	if len(a.lines) == 0 {
		return "", nil
	}
	l := a.lines[0]
	a.lines = a.lines[1:]
	if l == "^D" {
		return "", io.EOF
	}
	return l, nil
}
func (a *answers) Secret(ctx context.Context, p string) (string, error) { return a.Line(ctx, p) }

type backupWorld struct {
	t     *testing.T
	home  string
	env   map[string]string
	out   *syncBuffer
	con   console
	asked []string // addresses asked for a running Studio
	runs  bool
}

func newBackupWorld(t *testing.T) *backupWorld {
	t.Helper()
	w := &backupWorld{t: t, home: t.TempDir(), env: map[string]string{}, out: &syncBuffer{}}
	t.Chdir(t.TempDir())
	w.con.studioRunning = func(_ context.Context, addr string) bool { w.asked = append(w.asked, addr); return w.runs }
	return w
}

func (w *backupWorld) getenv(k string) string {
	if k == "HOME" || k == "USERPROFILE" {
		return w.home
	}
	return w.env[k]
}

func (w *backupWorld) run(args ...string) error {
	w.out = &syncBuffer{}
	if a, ok := w.con.terminal.(*answers); ok {
		a.Writer = w.out
	}
	return runWith(context.Background(), args, w.getenv, w.con, w.out, nil)
}

func (w *backupWorld) data() string { return studiocfg.DefaultDataDir(w.home) }

func (w *backupWorld) writeLegacyBook(dataDir, title string) string {
	w.t.Helper()
	s, err := book.NewStore(filepath.Join(dataDir, "books"))
	if err != nil {
		w.t.Fatal(err)
	}
	m, err := s.Create(book.NewBook{Title: title, Language: "en",
		Chapters: []book.NewChapter{{Title: "One", Paragraphs: []book.RawParagraph{{Text: "Made up words."}}}}})
	if err != nil {
		w.t.Fatal(err)
	}
	cid := m.Chapters[0].ID
	content, err := s.ChapterContent(m.ID, cid)
	if err != nil {
		w.t.Fatal(err)
	}
	_ = s.Close()
	bookDir := filepath.Join(dataDir, "books", m.ID)
	if err := os.MkdirAll(filepath.Join(bookDir, "chapters"), 0o700); err != nil {
		w.t.Fatal(err)
	}
	mData, _ := json.MarshalIndent(m, "", "  ")
	cData, _ := book.MarshalChapter(content)
	if err := os.WriteFile(filepath.Join(bookDir, "book.json"), mData, 0o600); err != nil {
		w.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bookDir, "chapters", cid+".json"), cData, 0o600); err != nil {
		w.t.Fatal(err)
	}
	_ = os.RemoveAll(filepath.Join(dataDir, "studio.db"))
	_ = os.RemoveAll(filepath.Join(dataDir, "studio.db-wal"))
	_ = os.RemoveAll(filepath.Join(dataDir, "studio.db-shm"))
	return m.ID
}

func (w *backupWorld) add(title string) string {
	return w.writeLegacyBook(w.data(), title)
}

func (w *backupWorld) title(id, title string) {
	w.t.Helper()
	p := filepath.Join(w.data(), "books", id, "book.json")
	data, err := os.ReadFile(p)
	if err != nil {
		w.t.Fatal(err)
	}
	var m book.Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		w.t.Fatal(err)
	}
	m.Title = title
	out, _ := json.MarshalIndent(m, "", "  ")
	if err := os.WriteFile(p, out, 0o600); err != nil {
		w.t.Fatal(err)
	}
}

func (w *backupWorld) says(parts ...string) {
	w.t.Helper()
	for _, p := range parts {
		if !strings.Contains(w.out.String(), p) {
			w.t.Errorf("output lacks %q:\n%s", p, w.out.String())
		}
	}
}

func TestBackupAndRestoreCommands(t *testing.T) {
	a, b := newBackupWorld(t), newBackupWorld(t)
	id := a.add("A Story")
	file := filepath.Join(t.TempDir(), "s.zip")
	if err := a.run("backup", file, "--book", id); err != nil {
		t.Fatal(err)
	}
	a.says("Backed up 1 Book(s)", "A Story", "Settings and tokens are not in the file", "full text and audio")
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	// Windows has no such bits: a file there always reads as open to all.
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		t.Error(info.Mode())
	}

	if err := b.run("restore", "--dry-run", file); err != nil {
		t.Fatal(err)
	}
	b.says("add", "Dry run: nothing was changed")
	if _, err := os.Stat(b.data()); !os.IsNotExist(err) {
		t.Error("a dry run made the data folder")
	}
	// Without a terminal an added Book needs no answer.
	if err := b.run("restore", file); err != nil {
		t.Fatal(err)
	}
	b.says(`Added "A Story"`)

	// Both sides change: without a terminal the Book is kept and the command fails.
	b.title(id, "On B")
	a.title(id, "On A")
	second := filepath.Join(t.TempDir(), "t.zip")
	if err := b.run("backup", second); err != nil {
		t.Fatal(err)
	}
	if err := a.run("restore", second); err == nil || !strings.Contains(err.Error(), "kept") {
		t.Fatal(err)
	}
	a.says("ask: ", "changed since")

	// In a terminal Enter keeps.
	term := &answers{}
	a.con.terminal = term
	if err := a.run("restore", second); err != nil {
		t.Fatal(err)
	}
	a.says("No Book was changed")
	// "replace" and then no at the last question changes nothing.
	term.lines = []string{"what", "r", ""}
	if err := a.run("restore", second); err != nil {
		t.Fatal(err)
	}
	a.says("Nothing was changed", "Type r or k")
	for _, lines := range [][]string{{"^D"}, {"r", "^D"}} {
		term.lines = lines
		if err := a.run("restore", second); err == nil || !strings.Contains(err.Error(), "nothing was changed") {
			t.Fatal(err)
		}
	}
	term.lines = []string{"r", "y"}
	if err := a.run("restore", second); err != nil {
		t.Fatal(err)
	}
	a.says(`Replaced "On B"`, "in no Backup", filepath.Join(a.data(), "replaced", id+"-"))
	if err := a.run("restore", "--dry-run", second); err != nil {
		t.Fatal(err)
	}
	a.says("it is the same")
}

func TestTheDefaultFileName(t *testing.T) {
	w := newBackupWorld(t)
	w.add("A Story")
	if err := w.run("backup"); err != nil {
		t.Fatal(err)
	}
	found, err := filepath.Glob("audiobook-backup-????????-??????.zip")
	if err != nil || len(found) != 1 {
		t.Fatal(found, err)
	}
}

func TestCommandsStopWhileStudioRuns(t *testing.T) {
	w := newBackupWorld(t)
	w.add("A Story")
	file := filepath.Join(t.TempDir(), "s.zip")
	if err := w.run("backup", file); err != nil {
		t.Fatal(err)
	}

	release, err := disk.Lock(w.data())
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"backup"}, {"restore", file}, {"restore", "--dry-run", file}} {
		if err := w.run(args...); err == nil || !strings.Contains(err.Error(), "Studio is running") {
			t.Errorf("%v: %v", args, err)
		}
	}
	// And a second Studio does not start on the folder.
	if err := w.run("--addr", "127.0.0.1:0"); err == nil || !strings.Contains(err.Error(), "only one") {
		t.Error(err)
	}
	release()

	// A Studio without the lock answers on its address.
	w.runs, w.env["AUDIOBOOK_ADDR"] = true, "127.0.0.1:19871"
	for _, args := range [][]string{{"backup"}, {"restore", file}} {
		if err := w.run(args...); err == nil || !strings.Contains(err.Error(), "127.0.0.1:19871") {
			t.Errorf("%v: %v", args, err)
		}
	}
}

func TestStudioFinishesAnInterruptedRestore(t *testing.T) {
	w := newBackupWorld(t)
	id := w.add("A Story")
	books := filepath.Join(w.data(), "books")
	if err := os.Rename(filepath.Join(books, id), filepath.Join(books, book.OutgoingPrefix+id)); err != nil {
		t.Fatal(err)
	}
	start(t, []string{"--addr", "127.0.0.1:0"}, w.getenv, w.con, w.out)
	w.says("it is back as it was", "migrated 1 Book(s) to studio.db")
	// Legacy book.json was recovered by backup.Recover and then auto-migrated into studio.db.
	s, err := book.NewStore(filepath.Join(w.data(), "books"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	if m, err := s.Get(id); err != nil || m.Title != "A Story" {
		t.Fatalf("migrated book = (%+v, %v)", m, err)
	}
}

func TestHoldingAFolderThatCannotBeLocked(t *testing.T) {
	out := &syncBuffer{}
	release, err := holdDataDir(filepath.Join(t.TempDir(), "none"), out)
	if err != nil || !strings.Contains(out.String(), "warning") {
		t.Fatal(err, out.String())
	}
	release()
}

func TestBackupNeverHoldsSettings(t *testing.T) {
	w := newBackupWorld(t)
	secrets := map[string]string{
		studiocfg.SettingTTSToken: "tts-token-known-value", studiocfg.SettingPublishToken: "studio-token-known-value",
		config.SettingOIDCClientSecret: "client-secret-known-value", config.SettingSessionKey: "session-key-known-value-0123456789abcdef",
		studiocfg.SettingPublishURL: "https://hosting.example",
	}
	if err := studiocfg.UpdateSettings(studiocfg.SettingsPath(w.home), secrets); err != nil {
		t.Fatal(err)
	}
	w.env["AUDIOBOOK_PUBLISH_TOKEN"] = "publish-env-known-value"
	// Even with the data folder around the settings.
	for _, dir := range []string{w.data(), filepath.Join(w.home, ".audiobook")} {
		w.env["AUDIOBOOK_DATA_DIR"] = dir
		w.writeLegacyBook(dir, "A Story")
		file := filepath.Join(t.TempDir(), "s.zip")
		if err := w.run("backup", "--with-cache", file); err != nil {
			t.Fatal(err)
		}
		zr, err := zip.OpenReader(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range zr.File {
			r, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			data, err := io.ReadAll(r)
			if err != nil {
				t.Fatal(err)
			}
			_ = r.Close()
			for name, secret := range secrets {
				if name != studiocfg.SettingPublishURL && (strings.Contains(string(data), secret) || strings.Contains(f.Name, "config.json")) {
					t.Errorf("%s holds %s", f.Name, name)
				}
			}
			if strings.Contains(string(data), "publish-env-known-value") {
				t.Errorf("%s holds the publish token", f.Name)
			}
		}
		_ = zr.Close()
	}
}

func TestCommandMistakes(t *testing.T) {
	w := newBackupWorld(t)
	for _, args := range [][]string{
		{"backup", "a.zip", "b.zip"}, {"backup", "--nope"}, {"restore"}, {"restore", "a.zip", "b.zip"},
		{"restore", "--with-cache", "a.zip"}, {"restore", "none.zip"}, {"backup"}, {"backup", "--addr", "bad"},
	} {
		if err := w.run(args...); err == nil {
			t.Errorf("%v was accepted", args)
		}
	}
	w.env["AUDIOBOOK_MODE"] = "hosting"
	if err := w.run("backup"); err == nil || !strings.Contains(err.Error(), "audiobook-hosting") {
		t.Error(err)
	}
}

func TestHelp(t *testing.T) {
	w := newBackupWorld(t)
	for _, c := range []struct {
		args []string
		want []string
	}{
		{[]string{"--help"}, []string{"audiobook backup", "audiobook restore", "audiobook setup", "--data-dir"}},
		{[]string{"-h"}, []string{"Commands:"}},
		{[]string{"--mode", "studio", "--help"}, []string{"Commands:"}},
		{[]string{"backup", "--help"}, []string{"usage: audiobook backup", "--with-cache"}},
		{[]string{"restore", "-h"}, []string{"usage: audiobook restore", "--dry-run"}},
		{[]string{"restore", "books.zip", "--help"}, []string{"usage: audiobook restore"}},
		{[]string{"setup", "--help"}, []string{"usage: audiobook setup"}},
	} {
		if err := w.run(c.args...); err != nil {
			t.Errorf("%v: %v", c.args, err)
		}
		w.says(c.want...)
	}
	if entries, err := os.ReadDir(w.home); err != nil || len(entries) != 0 {
		t.Error("help wrote something", entries, err)
	}
}

func TestADryRunMakesNoLockFile(t *testing.T) {
	a, b := newBackupWorld(t), newBackupWorld(t)
	a.add("A Story")
	b.add("Another")
	file := filepath.Join(t.TempDir(), "s.zip")
	if err := a.run("backup", file); err != nil {
		t.Fatal(err)
	}
	if err := b.run("restore", "--dry-run", file); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(b.data(), disk.LockName)); !os.IsNotExist(err) {
		t.Error("a lock file was made", err)
	}
}

func TestStudioDoesNotStartWithABookMissing(t *testing.T) {
	w := newBackupWorld(t)
	id := w.add("A Story")
	books := filepath.Join(w.data(), "books")
	if err := os.Rename(filepath.Join(books, id), filepath.Join(books, book.OutgoingPrefix+id)); err != nil {
		t.Fatal(err)
	}
	// A folder in place of the lock file cannot be locked.
	if err := os.Mkdir(filepath.Join(w.data(), disk.LockName), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := w.run("--addr", "127.0.0.1:0"); err == nil || !strings.Contains(err.Error(), "did not finish") {
		t.Fatal(err)
	}
}
