package backup

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"hash/crc32"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/studiodb"
)

const bid = "0123456789ab"

type entry struct {
	name, content string
	header        func(*zip.FileHeader) // for raw entries that lie
}

func sum(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

// craft builds a Backup v1 by hand: a good one with one Book, then changed by change.
func craft(t *testing.T, change func(m *manifest, entries *[]entry)) string {
	t.Helper()
	bookData := `{"id":"` + bid + `","title":"Crafted"}`
	files := []file{{Path: "book.json", Size: int64(len(bookData)), SHA256: sum(bookData)}}
	m := manifest{Format: formatName, Version: 1, BookFormat: 1, CreatedAt: time.Now().UTC(),
		Books: []bookList{{ID: bid, Title: "Crafted", Files: files, Digest: digest(files)}}}
	entries := []entry{{name: "books/" + bid + "/book.json", content: bookData}}
	if change != nil {
		change(&m, &entries)
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	data, err := json.Marshal(m)
	must(t, err)
	entries = append(entries, entry{name: manifestName, content: string(data)})
	for _, e := range entries {
		if e.name == "" {
			continue
		}
		h := &zip.FileHeader{Name: e.name, Method: zip.Store}
		var w io.Writer
		if e.header != nil {
			h.CRC32 = crc32.ChecksumIEEE([]byte(e.content))
			h.CompressedSize64, h.UncompressedSize64 = uint64(len(e.content)), uint64(len(e.content))
			e.header(h)
			w, err = zw.CreateRaw(h)
		} else {
			w, err = zw.CreateHeader(h)
		}
		must(t, err)
		_, err = io.WriteString(w, e.content)
		must(t, err)
	}
	must(t, zw.Close())
	name := filepath.Join(t.TempDir(), "crafted.zip")
	must(t, os.WriteFile(name, buf.Bytes(), 0o600))
	return name
}

// with adds a file to the Book, both as an entry and in the list.
func with(path, content string) func(*manifest, *[]entry) {
	return func(m *manifest, entries *[]entry) {
		b := &m.Books[0]
		b.Files = append(b.Files, file{Path: path, Size: int64(len(content)), SHA256: sum(content)})
		b.Digest = digest(b.Files)
		*entries = append(*entries, entry{name: "books/" + bid + "/" + path, content: content})
	}
}

func extra(name, content string, header func(*zip.FileHeader)) func(*manifest, *[]entry) {
	return func(_ *manifest, entries *[]entry) {
		*entries = append(*entries, entry{name: name, content: content, header: header})
	}
}

func all(changes ...func(*manifest, *[]entry)) func(*manifest, *[]entry) {
	return func(m *manifest, e *[]entry) {
		for _, c := range changes {
			c(m, e)
		}
	}
}

func TestAGoodCraftedFileOpens(t *testing.T) {
	a, err := Open(ctx, craft(t, with("audio/a.m4a", "x")))
	must(t, err)
	if a.Version() != 1 {
		t.Fatalf("version = %d, want 1", a.Version())
	}
	must(t, a.Close())
}

func TestHostileFiles(t *testing.T) {
	bad := func(name string) func(*manifest, *[]entry) { return with(name, "{}") }
	cases := map[string]func(*manifest, *[]entry){
		"parent folder":       bad("../../evil.json"),
		"parent inside":       bad("audio/../../evil.json"),
		"absolute":            extra("/etc/evil.json", "{}", nil),
		"drive letter":        bad("C:/evil.json"),
		"backslash":           bad(`audio\..\..\evil.json`),
		"outside the Books":   extra("evil.json", "{}", nil),
		"not a Book id":       extra("books/../x.json", "{}", nil),
		"empty segment":       bad("audio//a.json"),
		"trailing dot":        bad("audio./a.json"),
		"trailing space":      bad("audio /a.json"),
		"device name":         bad("audio/CON.json"),
		"device folder":       bad("nul/a.json"),
		"stream":              bad("a.json:evil.json"),
		"program":             bad("run.exe"),
		"no kind":             bad("audio/readme"),
		"too deep":            bad("a/b/c/d/e/f/g.json"),
		"two of one name":     all(bad("audio/a.json"), extra("books/"+bid+"/audio/a.json", "{}", nil)),
		"names equal by case": all(bad("audio/a.json"), bad("Audio/A.json")),
		"file and folder":     all(bad("a.json"), bad("a.json/b.json")),
		"symbolic link": all(bad("audio/a.json"), func(_ *manifest, e *[]entry) {
			(*e)[1].header = func(h *zip.FileHeader) { h.SetMode(fs.ModeSymlink | 0o777) }
		}),
		"folder entry": extra("books/"+bid+"/audio/", "", nil),
		"encrypted": func(_ *manifest, e *[]entry) {
			(*e)[0].header = func(h *zip.FileHeader) { h.Flags |= 1 }
		},
		"unknown packing": func(_ *manifest, e *[]entry) {
			(*e)[0].header = func(h *zip.FileHeader) { h.Method = 99 }
		},
		"declared smaller than it is": func(_ *manifest, e *[]entry) {
			(*e)[0].header = func(h *zip.FileHeader) { h.UncompressedSize64 -= 3 }
		},
		"declared larger than it is": func(m *manifest, e *[]entry) {
			m.Books[0].Files[0].Size += 5
			m.Books[0].Digest = digest(m.Books[0].Files)
			(*e)[0].header = func(h *zip.FileHeader) { h.UncompressedSize64 += 5 }
		},
		"a very large unpacked size": func(m *manifest, e *[]entry) {
			with("audio/a.m4a", "x")(m, e)
			m.Books[0].Files[1].Size = 1 << 50
			m.Books[0].Digest = digest(m.Books[0].Files)
			(*e)[1].header = func(h *zip.FileHeader) { h.UncompressedSize64 = 1 << 50 }
		},
		"negative size": func(m *manifest, _ *[]entry) { m.Books[0].Files[0].Size = -1 },
		"wrong checksum": func(m *manifest, _ *[]entry) {
			m.Books[0].Files[0].SHA256 = sum("other")
			m.Books[0].Digest = digest(m.Books[0].Files)
		},
		"no checksum":       func(m *manifest, _ *[]entry) { m.Books[0].Files[0].SHA256 = "" },
		"wrong digest":      func(m *manifest, _ *[]entry) { m.Books[0].Digest = sum("other") },
		"entry not listed":  extra("books/"+bid+"/more.json", "{}", nil),
		"listed, not there": func(_ *manifest, e *[]entry) { (*e)[0].name = "" },
		"listed twice": func(m *manifest, _ *[]entry) {
			b := &m.Books[0]
			b.Files = append(b.Files, b.Files[0])
			b.Digest = digest(b.Files)
		},
		"book listed twice": func(m *manifest, _ *[]entry) { m.Books = append(m.Books, m.Books[0]) },
		"bad book id":       func(m *manifest, _ *[]entry) { m.Books[0].ID = "../x" },
		"no book.json":      func(m *manifest, e *[]entry) { m.Books[0].Files, *e = nil, nil },
		"no Books":          func(m *manifest, e *[]entry) { m.Books, *e = nil, nil },
		"another title":     func(m *manifest, _ *[]entry) { m.Books[0].Title = "Other" },
		"another format":    func(m *manifest, _ *[]entry) { m.Format = "zip" },
		"newer file":        func(m *manifest, _ *[]entry) { m.Version = formatVersion + 1 },
		"newer Books":       func(m *manifest, _ *[]entry) { m.BookFormat = book.FormatVersion + 1 },
		"version zero":      func(m *manifest, _ *[]entry) { m.Version = 0 },
		"long history":      func(m *manifest, _ *[]entry) { m.Books[0].History = make([]string, maxHistory+1) },
		"db in v1 archive":  extra(dbName, "sqlite", nil),
		"book.json of another": func(m *manifest, e *[]entry) {
			data := `{"id":"ffffffffffff","title":"Crafted"}`
			m.Books[0].Files[0] = file{Path: "book.json", Size: int64(len(data)), SHA256: sum(data)}
			m.Books[0].Digest = digest(m.Books[0].Files)
			(*e)[0].content = data
		},
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			a, err := Open(ctx, craft(t, change))
			if err == nil {
				_ = a.Close()
				t.Fatal("accepted")
			}
			if strings.HasPrefix(name, "newer") && !strings.Contains(err.Error(), "newer") {
				t.Error(err)
			}
		})
	}
}

// craftV2 builds a valid v2 archive from a real SQLite Book and lets change tamper with it.
func craftV2(t *testing.T, changeDB func(dbPath string), changeManifest func(m *manifest, raw map[string][]byte)) string {
	t.Helper()
	a := newComputer(t)
	id := a.add("Crafted")
	zipPath := a.backup()
	zr, err := zip.OpenReader(zipPath)
	must(t, err)
	defer func() { _ = zr.Close() }()

	raw := map[string][]byte{}
	var mf manifest
	for _, f := range zr.File {
		r, err := f.Open()
		must(t, err)
		b, err := io.ReadAll(r)
		_ = r.Close()
		must(t, err)
		if f.Name == manifestName {
			must(t, json.Unmarshal(b, &mf))
		} else {
			raw[f.Name] = b
		}
	}
	if changeDB != nil {
		dbFile := filepath.Join(t.TempDir(), dbName)
		must(t, os.WriteFile(dbFile, raw[dbName], 0o600))
		changeDB(dbFile)
		updated, err := os.ReadFile(dbFile)
		must(t, err)
		raw[dbName] = updated
		mf.DB.Size = int64(len(updated))
		mf.DB.SHA256 = sum(string(updated))
	}
	if changeManifest != nil {
		changeManifest(&mf, raw)
	}
	_ = id

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, b := range raw {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
		must(t, err)
		_, err = w.Write(b)
		must(t, err)
	}
	mfBytes, err := json.Marshal(mf)
	must(t, err)
	w, err := zw.CreateHeader(&zip.FileHeader{Name: manifestName, Method: zip.Deflate})
	must(t, err)
	_, err = w.Write(mfBytes)
	must(t, err)
	must(t, zw.Close())
	out := filepath.Join(t.TempDir(), "crafted-v2.zip")
	must(t, os.WriteFile(out, buf.Bytes(), 0o600))
	return out
}

func TestHostileV2Files(t *testing.T) {
	cases := map[string]struct {
		db func(string)
		mf func(*manifest, map[string][]byte)
	}{
		"missing studio.db": {
			mf: func(_ *manifest, raw map[string][]byte) { delete(raw, dbName) },
		},
		"missing db manifest entry": {
			mf: func(m *manifest, _ map[string][]byte) { m.DB = nil },
		},
		"bad db checksum": {
			mf: func(m *manifest, _ map[string][]byte) { m.DB.SHA256 = sum("wrong") },
		},
		"corrupt sqlite bytes": {
			db: func(p string) { must(t, os.WriteFile(p, []byte("not sqlite"), 0o600)) },
		},
		"missing table in sqlite": {
			db: func(p string) {
				db, err := studiodb.Open(p)
				must(t, err)
				_, err = db.Exec(`DROP TABLE narration_parts`)
				must(t, err)
				_, _ = db.Exec(`PRAGMA journal_mode=DELETE`)
				must(t, db.Close())
				removeSQLiteSidecars(p)
			},
		},
		"book title mismatch": {
			mf: func(m *manifest, _ map[string][]byte) { m.Books[0].Title = "Tampered" },
		},
		"wrong db digest": {
			mf: func(m *manifest, _ map[string][]byte) {
				m.Books[0].DBDigest = sum("tampered")
				m.Books[0].Digest = digestV2(m.Books[0].DBDigest, m.Books[0].Files)
			},
		},
		"missing db digest": {
			mf: func(m *manifest, _ map[string][]byte) { m.Books[0].DBDigest = "" },
		},
		"extra book in studio.db": {
			db: func(p string) {
				db, err := studiodb.Open(p)
				must(t, err)
				_, err = db.Exec(`INSERT INTO books (id, title, author, language, source_format, source_file_name, cover, contributors_json, credits, voice, speed, voice_name, created_at, updated_at)
					VALUES ('ffffffffffff','Extra','','en','txt','','','[]','','',1,'','2030-01-01T00:00:00Z','2030-01-01T00:00:00Z')`)
				must(t, err)
				_, _ = db.Exec(`PRAGMA journal_mode=DELETE`)
				must(t, db.Close())
				removeSQLiteSidecars(p)
			},
		},
		"book missing from studio.db": {
			db: func(p string) {
				db, err := studiodb.Open(p)
				must(t, err)
				_, err = db.Exec(`DELETE FROM books`)
				must(t, err)
				_, _ = db.Exec(`PRAGMA journal_mode=DELETE`)
				must(t, db.Close())
				removeSQLiteSidecars(p)
			},
		},
		"bad cover in studio.db": {
			db: func(p string) {
				db, err := studiodb.Open(p)
				must(t, err)
				_, err = db.Exec(`UPDATE books SET cover = '../../secret'`)
				must(t, err)
				_, _ = db.Exec(`PRAGMA journal_mode=DELETE`)
				must(t, db.Close())
				removeSQLiteSidecars(p)
			},
		},
		"bad part filename in studio.db": {
			db: func(p string) {
				db, err := studiodb.Open(p)
				must(t, err)
				_, err = db.Exec(`UPDATE narration_parts SET file = '../../evil.m4a'`)
				must(t, err)
				_, _ = db.Exec(`PRAGMA journal_mode=DELETE`)
				must(t, db.Close())
				removeSQLiteSidecars(p)
			},
		},
		"book.json inside v2 archive": {
			mf: func(m *manifest, raw map[string][]byte) {
				data := []byte(`{"id":"` + m.Books[0].ID + `"}`)
				raw[bookPrefix+m.Books[0].ID+"/book.json"] = data
				m.Books[0].Files = append(m.Books[0].Files, file{Path: "book.json", Size: int64(len(data)), SHA256: sum(string(data))})
				m.Books[0].Digest = digestV2(m.Books[0].DBDigest, m.Books[0].Files)
			},
		},
		"legacy chapter json inside v2 archive": {
			mf: func(m *manifest, raw map[string][]byte) {
				rel := "chapters/aaaaaaaaaaaa.json"
				data := []byte(`{"id":"../../evil"}`)
				raw[bookPrefix+m.Books[0].ID+"/"+rel] = data
				m.Books[0].Files = append(m.Books[0].Files, file{Path: rel, Size: int64(len(data)), SHA256: sum(string(data))})
				m.Books[0].Digest = digestV2(m.Books[0].DBDigest, m.Books[0].Files)
			},
		},
		"legacy audio json inside v2 archive": {
			mf: func(m *manifest, raw map[string][]byte) {
				rel := "audio/aaaaaaaaaaaa.json"
				data := []byte(`{"parts":[{"file":"../../evil.m4a"}]}`)
				raw[bookPrefix+m.Books[0].ID+"/"+rel] = data
				m.Books[0].Files = append(m.Books[0].Files, file{Path: rel, Size: int64(len(data)), SHA256: sum(string(data))})
				m.Books[0].Digest = digestV2(m.Books[0].DBDigest, m.Books[0].Files)
			},
		},
		"foreign key violation in studio.db": {
			db: func(p string) {
				db, err := studiodb.Open(p)
				must(t, err)
				_, err = db.Exec(`PRAGMA foreign_keys=OFF`)
				must(t, err)
				_, err = db.Exec(`INSERT INTO chapters (book_id,id,ord,title,excluded,text_only,opening_pages,kind,edited,paragraph_count,character_count,long_paragraph_count,text_hash) VALUES ('ffffffffffff','aaaaaaaaaaaa',0,'Orphan',0,0,0,'text',0,0,0,0,'h')`)
				must(t, err)
				_, _ = db.Exec(`PRAGMA journal_mode=DELETE`)
				must(t, db.Close())
				removeSQLiteSidecars(p)
			},
		},
		"unlisted extra entry in v2": {
			mf: func(m *manifest, raw map[string][]byte) {
				raw[bookPrefix+m.Books[0].ID+"/extra.json"] = []byte("{}")
			},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			a, err := Open(ctx, craftV2(t, tc.db, tc.mf))
			if err == nil {
				_ = a.Close()
				t.Fatal("accepted")
			}
		})
	}
}

func TestValidateDBBookRejectsBadNarrationPartChapterID(t *testing.T) {
	p := filepath.Join(t.TempDir(), dbName)
	db, err := studiodb.Open(p)
	must(t, err)
	defer func() { _ = db.Close() }()
	_, err = db.Exec(`PRAGMA foreign_keys=OFF`)
	must(t, err)
	_, err = db.Exec(`INSERT INTO books (id, title, author, language, source_format, source_file_name, cover, contributors_json, credits, voice, speed, voice_name, created_at, updated_at)
		VALUES ('0123456789ab','Test','','en','txt','','','[]','','',1,'','2030-01-01T00:00:00Z','2030-01-01T00:00:00Z')`)
	must(t, err)
	_, err = db.Exec(`INSERT INTO narration_parts VALUES ('0123456789ab','../../evil',1,'../../evil-01.m4a',1.0,'s1','s1',10,'{}')`)
	must(t, err)
	if err := validateDBBook(ctx, db, dbBookRow{id: "0123456789ab", title: "Test"}); err == nil {
		t.Fatal("validateDBBook accepted bad chapter_id in narration_parts")
	}
}

func TestDamagedAndCutOffFiles(t *testing.T) {
	a := newComputer(t)
	a.add("One")
	good, err := os.ReadFile(a.backup())
	must(t, err)
	open := func(data []byte) error {
		name := filepath.Join(t.TempDir(), "x.zip")
		must(t, os.WriteFile(name, data, 0o600))
		ar, err := Open(ctx, name)
		if err == nil {
			_ = ar.Close()
		}
		return err
	}
	for _, n := range []int{0, 10, len(good) / 2, len(good) - 1} {
		if open(good[:n]) == nil {
			t.Errorf("cut off after %d bytes: accepted", n)
		}
	}
	// A changed byte inside any file of a Book is seen.
	i := bytes.Index(good, []byte("audio of One"))
	if i < 0 {
		t.Fatal("audio is not stored as it is")
	}
	broken := bytes.Clone(good)
	broken[i] = 'A'
	if err := open(broken); !errors.Is(err, errDamagedFile) {
		t.Error(err)
	}
	for _, name := range []string{filepath.Join(t.TempDir(), "none.zip"), t.TempDir()} {
		if _, err := Open(ctx, name); err == nil {
			t.Error("opened", name)
		}
	}
	stopped, stop := context.WithCancel(ctx)
	stop()
	if _, err := Open(stopped, a.backup()); !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
}
