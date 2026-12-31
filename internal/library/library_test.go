package library

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	bookID = "aaaaaaaaaaaa"
	chap1  = "111111111111"
	chap2  = "222222222222"
)

func sum(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

type pkg struct {
	manifest Manifest
	files    []File
	content  map[string][]byte
}

func newPkg(title string, c1, c2 string) pkg {
	content := map[string][]byte{
		"chapters/" + chap1 + ".json":  []byte(`{"c":1}`),
		"audio/" + chap1 + "-01.m4a":   []byte(c1),
		"timing/" + chap1 + "-01.json": []byte(`{"t":1}`),
		"chapters/" + chap2 + ".json":  []byte(`{"c":2}`),
		"audio/" + chap2 + "-01.m4a":   []byte(c2),
		"timing/" + chap2 + "-01.json": []byte(`{"t":2}`),
		"cover.png":                    []byte("png"),
	}
	var files []File
	for p, b := range content {
		files = append(files, File{Path: p, Size: int64(len(b)), SHA256: sum(b)})
	}
	part := func(cid string) PartRef {
		return PartRef{Index: 1, Audio: "audio/" + cid + "-01.m4a", Timing: "timing/" + cid + "-01.json", DurationSeconds: 60}
	}
	return pkg{
		manifest: Manifest{ID: bookID, Title: title, Language: "vi", Cover: "cover.png", DurationSeconds: 120, Chapters: []ChapterRef{
			{ID: chap1, Title: "Một", DurationSeconds: 60, Parts: []PartRef{part(chap1)}},
			{ID: chap2, Title: "Hai", DurationSeconds: 60, Parts: []PartRef{part(chap2)}},
		}},
		files: files, content: content,
	}
}

func newStore(t *testing.T) *Store {
	t.Helper()
	s, err := NewStore(filepath.Join(t.TempDir(), "library"))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// publish runs plan, uploads what is needed and commits; it returns the paths that were uploaded.
func publish(t *testing.T, s *Store, p pkg, overwrite bool) []string {
	t.Helper()
	plan, err := s.Plan(bookID, p.files, overwrite, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range plan.Need {
		if err := s.Put(bookID, path, sum(p.content[path]), bytes.NewReader(p.content[path])); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Commit(bookID, p.manifest, p.files, overwrite, ""); err != nil {
		t.Fatal(err)
	}
	return plan.Need
}

func TestPublishGetListDelete(t *testing.T) {
	s := newStore(t)
	p := newPkg("Dế Mèn", "a1", "a2")
	if need := publish(t, s, p, false); len(need) != 7 {
		t.Fatalf("first publish needs all files, got %d", len(need))
	}
	info, err := s.Get(bookID)
	if err != nil || info.Title != "Dế Mèn" || len(info.Files) != 7 || info.PublishedAt.IsZero() {
		t.Fatalf("%+v %v", info, err)
	}
	b, err := os.ReadFile(filepath.Join(s.dir, bookID, "audio", chap2+"-01.m4a"))
	if err != nil || string(b) != "a2" {
		t.Fatalf("%q %v", b, err)
	}
	if _, err := os.Stat(s.stagingDir(bookID)); !os.IsNotExist(err) {
		t.Fatal("staging must be removed after commit")
	}
	list, _ := s.List()
	if len(list) != 1 || list[0].ID != bookID {
		t.Fatalf("%+v", list)
	}
	if err := s.Delete(bookID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(bookID); !errors.Is(err, ErrNotFound) {
		t.Fatal("still there")
	}
	if err := s.Delete(bookID); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestRepublishUploadsOnlyChangedFiles(t *testing.T) {
	s := newStore(t)
	publish(t, s, newPkg("T", "a1", "a2"), false)

	_, err := s.Plan(bookID, newPkg("T", "a1", "a2").files, false, "")
	var ex *ExistsError
	if !errors.As(err, &ex) || !errors.Is(err, ErrExists) || ex.Existing.Title != "T" {
		t.Fatalf("want ExistsError, got %v", err)
	}

	need := publish(t, s, newPkg("T2", "a1", "CHANGED"), true)
	if len(need) != 1 || need[0] != "audio/"+chap2+"-01.m4a" {
		t.Fatalf("need = %v", need)
	}
	b, _ := os.ReadFile(filepath.Join(s.dir, bookID, "audio", chap1+"-01.m4a"))
	c, _ := os.ReadFile(filepath.Join(s.dir, bookID, "audio", chap2+"-01.m4a"))
	if string(b) != "a1" || string(c) != "CHANGED" {
		t.Fatalf("%q %q", b, c)
	}
	if info, _ := s.Get(bookID); info.Title != "T2" {
		t.Fatalf("title = %q", info.Title)
	}
	if _, err := os.Stat(filepath.Join(s.dir, ".old-"+bookID)); !os.IsNotExist(err) {
		t.Fatal(".old must be gone")
	}
}

func TestInterruptedUploadResumes(t *testing.T) {
	s := newStore(t)
	p := newPkg("T", "a1", "a2")
	plan, _ := s.Plan(bookID, p.files, false, "")
	first := plan.Need[0]
	_ = s.Put(bookID, first, sum(p.content[first]), bytes.NewReader(p.content[first]))
	plan, _ = s.Plan(bookID, p.files, false, "")
	if len(plan.Need) != 6 {
		t.Fatalf("a staged file must not be needed again: %v", plan.Need)
	}
}

func TestPutRejectsBadInput(t *testing.T) {
	s := newStore(t)
	good := []byte("x")
	cases := map[string]struct {
		id, path, sha string
		body          []byte
	}{
		"bad id":           {"../x", "cover.png", sum(good), good},
		"bad path":         {bookID, "../../etc/passwd", sum(good), good},
		"extra file":       {bookID, "notes.txt", sum(good), good},
		"nested":           {bookID, "audio/x/" + chap1 + "-01.m4a", sum(good), good},
		"bad hash":         {bookID, "cover.png", "zz", good},
		"wrong hash":       {bookID, "cover.png", sum([]byte("y")), good},
		"book.json":        {bookID, "book.json", sum(good), good},
		"files.json":       {bookID, "files.json", sum(good), good},
		"upper chapter id": {bookID, "chapters/ABCDEFABCDEF.json", sum(good), good},
	}
	for name, c := range cases {
		if err := s.Put(c.id, c.path, c.sha, bytes.NewReader(c.body)); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	big := bytes.NewReader(make([]byte, MaxCoverBytes+1))
	if err := s.Put(bookID, "cover.png", sum(nil), big); !errors.Is(err, ErrInvalid) {
		t.Errorf("oversized cover: %v", err)
	}
	entries, _ := os.ReadDir(filepath.Join(s.stagingDir(bookID), ""))
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".upload-") {
			t.Fatal("temp files must be cleaned")
		}
	}
}

func TestCommitFailsWhenFilesMissingAndKeepsLiveBook(t *testing.T) {
	s := newStore(t)
	publish(t, s, newPkg("T", "a1", "a2"), false)
	changed := newPkg("T2", "a1", "CHANGED")
	if _, err := s.Commit(bookID, changed.manifest, changed.files, true, ""); !errors.Is(err, ErrConflict) {
		t.Fatalf("err = %v", err)
	}
	if info, err := s.Get(bookID); err != nil || info.Title != "T" {
		t.Fatalf("live book must stay: %+v %v", info, err)
	}
	if _, err := os.Stat(filepath.Join(s.dir, ".new-"+bookID)); !os.IsNotExist(err) {
		t.Fatal(".new must be removed")
	}
}

func TestCommitValidation(t *testing.T) {
	s := newStore(t)
	p := newPkg("T", "a1", "a2")
	other := p.manifest
	other.ID = "bbbbbbbbbbbb"
	if _, err := s.Commit(bookID, other, p.files, true, ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("id mismatch: %v", err)
	}
	if _, err := s.Commit("../x", p.manifest, p.files, true, ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bad id: %v", err)
	}
	if _, err := s.Commit(bookID, p.manifest, p.files[:2], true, ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("file list mismatch: %v", err)
	}
	if _, err := s.Commit(bookID, p.manifest, nil, true, ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("no files: %v", err)
	}
	if _, err := s.Plan("zz", p.files, false, ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("plan bad id: %v", err)
	}
	if _, err := s.Plan(bookID, []File{{Path: "x.txt"}}, false, ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("plan bad path: %v", err)
	}
}

func TestValidateManifestAndFiles(t *testing.T) {
	p := newPkg("T", "a", "b")
	mutate := func(f func(m *Manifest)) Manifest {
		m := p.manifest
		m.Chapters = append([]ChapterRef(nil), m.Chapters...)
		for i := range m.Chapters {
			m.Chapters[i].Parts = append([]PartRef(nil), m.Chapters[i].Parts...)
		}
		f(&m)
		return m
	}
	bad := map[string]Manifest{
		"no title":         mutate(func(m *Manifest) { m.Title = " " }),
		"bad language":     mutate(func(m *Manifest) { m.Language = "fr" }),
		"no chapters":      mutate(func(m *Manifest) { m.Chapters = nil }),
		"bad cover":        mutate(func(m *Manifest) { m.Cover = "../cover.png" }),
		"dup chapter":      mutate(func(m *Manifest) { m.Chapters[1].ID = chap1 }),
		"chapter no parts": mutate(func(m *Manifest) { m.Chapters[0].Parts = nil }),
		"audio of other chapter": mutate(func(m *Manifest) {
			m.Chapters[0].Parts[0].Audio = "audio/" + chap2 + "-01.m4a"
		}),
		"bad timing path": mutate(func(m *Manifest) { m.Chapters[0].Parts[0].Timing = "x.json" }),
		"part twice": mutate(func(m *Manifest) {
			m.Chapters[0].Parts = append(m.Chapters[0].Parts, m.Chapters[0].Parts[0])
		}),
		"cover unreferenced": mutate(func(m *Manifest) { m.Cover = "" }),
	}
	for name, m := range bad {
		if err := ValidateManifest(m, p.files); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := ValidateManifest(p.manifest, p.files); err != nil {
		t.Fatal(err)
	}
	extra := append(append([]File(nil), p.files...), File{Path: "cover.jpg", SHA256: sum(nil)})
	if err := ValidateManifest(p.manifest, extra); !errors.Is(err, ErrInvalid) {
		t.Errorf("extra file: %v", err)
	}
	swapped := append([]File(nil), p.files...)
	swapped[0] = File{Path: "cover.jpg", SHA256: sum(nil)}
	if err := ValidateManifest(p.manifest, swapped); !errors.Is(err, ErrInvalid) {
		t.Errorf("unreferenced file: %v", err)
	}

	for name, files := range map[string][]File{
		"dup":      {p.files[0], p.files[0]},
		"bad size": {{Path: "cover.png", Size: MaxCoverBytes + 1, SHA256: sum(nil)}},
		"neg size": {{Path: "cover.png", Size: -1, SHA256: sum(nil)}},
		"bad hash": {{Path: "cover.png", SHA256: "abc"}},
		"too many": make([]File, MaxFiles+1),
	} {
		if err := ValidateFiles(files); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if MaxBytes("audio/"+chap1+"-01.m4a") != MaxAudioBytes || MaxBytes("nope") != 0 {
		t.Fatal("MaxBytes")
	}

	validSeries := mutate(func(m *Manifest) { m.Series = "Saga"; m.SeriesIndex = 0.5 })
	if err := ValidateManifest(validSeries, p.files); err != nil {
		t.Fatalf("valid series rejected: %v", err)
	}
	for name, m := range map[string]Manifest{
		"series too long":       mutate(func(m *Manifest) { m.Series = strings.Repeat("a", MaxSeriesRunes+1) }),
		"series leading space":  mutate(func(m *Manifest) { m.Series = " Saga" }),
		"series trailing space": mutate(func(m *Manifest) { m.Series = "Saga " }),
		"series blank spaces":   mutate(func(m *Manifest) { m.Series = "   " }),
		"index without series":  mutate(func(m *Manifest) { m.Series = ""; m.SeriesIndex = 3 }),
		"negative index":        mutate(func(m *Manifest) { m.Series = "Saga"; m.SeriesIndex = -0.5 }),
		"infinite index":        mutate(func(m *Manifest) { m.Series = "Saga"; m.SeriesIndex = math.Inf(1) }),
		"nan index":             mutate(func(m *Manifest) { m.Series = "Saga"; m.SeriesIndex = math.NaN() }),
	} {
		if err := ValidateManifest(m, p.files); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: got %v, want ErrInvalid", name, err)
		}
	}
}

func TestRecoverRestoresInterruptedSwapAndCleansStaging(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "library")
	s, _ := NewStore(dir)
	// Crash after live -> .old but before .new -> live.
	_ = os.MkdirAll(filepath.Join(dir, ".old-"+bookID), 0o700)
	_ = os.WriteFile(filepath.Join(dir, ".old-"+bookID, "book.json"), []byte("{}"), 0o600)
	_ = os.MkdirAll(filepath.Join(dir, ".new-"+bookID), 0o700)
	// A leftover .old next to an existing live book is dropped.
	other := "bbbbbbbbbbbb"
	_ = os.MkdirAll(filepath.Join(dir, other), 0o700)
	_ = os.MkdirAll(filepath.Join(dir, ".old-"+other), 0o700)
	// Stale and fresh staging.
	stale := filepath.Join(dir, stagingName, "cccccccccccc")
	fresh := filepath.Join(dir, stagingName, "dddddddddddd")
	_ = os.MkdirAll(stale, 0o700)
	_ = os.MkdirAll(fresh, 0o700)
	old := time.Now().Add(-48 * time.Hour)
	_ = os.Chtimes(stale, old, old)

	s, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	_ = s
	if _, err := os.Stat(filepath.Join(dir, bookID, "book.json")); err != nil {
		t.Fatal("interrupted swap must be restored")
	}
	for _, gone := range []string{".new-" + bookID, ".old-" + other, filepath.Join(stagingName, "cccccccccccc")} {
		if _, err := os.Stat(filepath.Join(dir, gone)); !os.IsNotExist(err) {
			t.Errorf("%s must be removed", gone)
		}
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Fatal("fresh staging must stay")
	}
}

func TestStoreErrors(t *testing.T) {
	file := filepath.Join(t.TempDir(), "f")
	_ = os.WriteFile(file, nil, 0o600)
	if _, err := NewStore(filepath.Join(file, "x")); err == nil {
		t.Fatal("want error")
	}
	s := newStore(t)
	if _, err := s.Get("../x"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if _, err := s.Get(bookID); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if err := s.Delete("../x"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	_ = os.MkdirAll(filepath.Join(s.dir, bookID), 0o700)
	_ = os.WriteFile(filepath.Join(s.dir, bookID, "book.json"), []byte("{bad"), 0o600)
	if _, err := s.Get(bookID); err == nil || errors.Is(err, ErrNotFound) {
		t.Fatalf("corrupt book = %v", err)
	}
	if list, _ := s.List(); len(list) != 0 {
		t.Fatal("corrupt books are not listed")
	}
	if !ValidID(bookID) || ValidID("short") || !ValidHash(sum(nil)) || ValidHash("x") {
		t.Fatal("validators")
	}
	e := &ExistsError{}
	if e.Error() == "" {
		t.Fatal("error text")
	}
}

func TestLinkOrCopyFallsBackToCopy(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "a")
	_ = os.WriteFile(src, []byte("data"), 0o600)
	dst := filepath.Join(dir, "b")
	_ = os.WriteFile(dst, []byte("exists"), 0o600) // link fails (exists) and copy with O_EXCL fails too
	if err := linkOrCopy(src, dst); err == nil {
		t.Fatal("must not overwrite")
	}
	dst2 := filepath.Join(dir, "c")
	if err := linkOrCopy(src, dst2); err != nil {
		t.Fatal(err)
	}
	if err := linkOrCopy(filepath.Join(dir, "missing"), filepath.Join(dir, "d")); err == nil {
		t.Fatal("missing source must fail")
	}
}

func TestCommitRefusesSilentOverwrite(t *testing.T) {
	s := newStore(t)
	p := newPkg("T", "a1", "a2")
	publish(t, s, p, false)
	_, err := s.Commit(bookID, p.manifest, p.files, false, "")
	var ex *ExistsError
	if !errors.As(err, &ex) {
		t.Fatalf("err = %v", err)
	}
}

func TestDeleteIsNotUndoneByRecovery(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "library")
	_, _ = NewStore(dir)
	_ = os.MkdirAll(filepath.Join(dir, ".del-"+bookID), 0o700)
	if _, err := NewStore(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, bookID)); !os.IsNotExist(err) {
		t.Fatal("unpublished book must stay gone")
	}
	if _, err := os.Stat(filepath.Join(dir, ".del-"+bookID)); !os.IsNotExist(err) {
		t.Fatal(".del must be removed")
	}
}
