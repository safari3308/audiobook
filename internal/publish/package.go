// Package publish builds the published form of a Book and pushes it to Hosting.
package publish

import (
	"context"
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/library"
	"github.com/safari3308/audiobook/internal/narrate"
)

// ErrNotReady is returned when a Book cannot be published yet; the message names the chapters.
var ErrNotReady = errors.New("book is not ready to publish")

// NarrationStates reports each chapter's narration state (narrate.Manager implements it).
type NarrationStates interface {
	Chapters(bookID string) ([]narrate.ChapterStatus, error)
}

// Package is a Book ready to publish: the manifest, the files and where they are on disk.
type Package struct {
	Manifest library.Manifest
	Files    []library.File
	paths    map[string]string // package path -> absolute path
	mtimes   map[string]int64
}

// readyRecord returns the narration record of a Chapter that can be published, or nil when its audio is
// missing, out of date or unreadable. Prepare and CheckReadiness both use it, so they agree.
func readyRecord(dir, chapterID, state string) *narrate.Record {
	if state != narrate.StateReady {
		return nil
	}
	rec, err := narrate.LoadRecord(dir, chapterID)
	if err != nil || rec == nil || len(rec.Parts) == 0 {
		return nil
	}
	return rec
}

// Prepare checks that every included chapter is narrated and lists the files. It does not hash.
func Prepare(books *book.Store, narration NarrationStates, bookID string) (*Package, error) {
	man, err := books.Get(bookID)
	if err != nil {
		return nil, err
	}
	dir, err := books.Dir(bookID)
	if err != nil {
		return nil, err
	}
	states, err := narration.Chapters(bookID)
	if err != nil {
		return nil, err
	}
	state := map[string]string{}
	for _, s := range states {
		state[s.ID] = s.State
	}

	pkg := &Package{paths: map[string]string{}, mtimes: map[string]int64{}}
	pm := library.Manifest{
		ID: man.ID, Title: man.Title, Author: man.Author, Language: man.Language, Voice: man.Voice,
	}
	var notReady []string
	for _, cm := range man.Chapters {
		if cm.Excluded {
			continue
		}
		rec := readyRecord(dir, cm.ID, state[cm.ID])
		if rec == nil {
			notReady = append(notReady, fmt.Sprintf("%q", cm.Title))
			continue
		}
		ref := library.ChapterRef{ID: cm.ID, Title: cm.Title, DurationSeconds: rec.TotalSeconds()}
		if err := pkg.add(dir, "chapters/"+cm.ID+".json"); err != nil {
			return nil, err
		}
		for _, p := range rec.Parts {
			audio := "audio/" + p.File
			timing := "timing/" + strings.TrimSuffix(p.File, ".m4a") + ".json"
			if err := pkg.add(dir, audio); err != nil {
				return nil, err
			}
			if err := pkg.add(dir, timing); err != nil {
				return nil, err
			}
			ref.Parts = append(ref.Parts, library.PartRef{
				Index: p.Index, Audio: audio, Timing: timing, DurationSeconds: p.DurationSeconds,
				Size: pkg.sizeOf(audio), FirstSentence: p.FirstSentence, LastSentence: p.LastSentence,
			})
		}
		pm.Chapters = append(pm.Chapters, ref)
		pm.DurationSeconds += ref.DurationSeconds
	}
	if len(notReady) > 0 {
		return nil, fmt.Errorf("%w: narrate these chapters first: %s", ErrNotReady, strings.Join(notReady, ", "))
	}
	if len(pm.Chapters) == 0 {
		return nil, fmt.Errorf("%w: include at least one chapter", ErrNotReady)
	}
	if man.Cover != "" {
		if err := pkg.add(dir, man.Cover); err == nil {
			pm.Cover = man.Cover
		}
	}
	pkg.Manifest = pm
	sort.Slice(pkg.Files, func(i, j int) bool { return pkg.Files[i].Path < pkg.Files[j].Path })
	return pkg, nil
}

func (p *Package) add(dir, rel string) error {
	abs := filepath.Join(dir, filepath.FromSlash(rel))
	st, err := os.Stat(abs)
	if err != nil {
		return fmt.Errorf("%w: file %s is missing", ErrNotReady, rel)
	}
	if limit := library.MaxBytes(rel); limit == 0 || st.Size() > limit {
		return fmt.Errorf("%w: file %s is not allowed or too large", ErrNotReady, rel)
	}
	p.paths[rel] = abs
	p.mtimes[rel] = st.ModTime().UnixNano()
	p.Files = append(p.Files, library.File{Path: rel, Size: st.Size()})
	return nil
}

func (p *Package) sizeOf(rel string) int64 {
	for _, f := range p.Files {
		if f.Path == rel {
			return f.Size
		}
	}
	return 0
}

// AbsPath returns where a package path lives on disk.
func (p *Package) AbsPath(rel string) string { return p.paths[rel] }

// HashFiles fills in the SHA-256 of every file.
func (p *Package) HashFiles(ctx context.Context) error {
	for i := range p.Files {
		if err := ctx.Err(); err != nil {
			return err
		}
		sha, md, err := hashFile(p.paths[p.Files[i].Path])
		if err != nil {
			return err
		}
		p.Files[i].SHA256, p.Files[i].MD5 = sha, md
	}
	return nil
}

// Digest identifies the package content cheaply (no hashing): the manifest plus each file's
// path, size and modification time. Studio stores it at publish time to tell whether the Book changed.
func (p *Package) Digest() string {
	h := sha256.New()
	m, _ := json.Marshal(p.Manifest)
	h.Write(m)
	for _, f := range p.Files {
		fmt.Fprintf(h, "\n%s|%d|%d", f.Path, f.Size, p.mtimes[f.Path])
	}
	return hex.EncodeToString(h.Sum(nil))
}

// hashFile returns the SHA-256 and MD5 of a file in one pass.
func hashFile(path string) (string, string, error) {
	fh, err := os.Open(path)
	if err != nil {
		return "", "", err
	}
	defer fh.Close()
	s, m := sha256.New(), md5.New()
	if _, err := io.Copy(io.MultiWriter(s, m), fh); err != nil {
		return "", "", err
	}
	return hex.EncodeToString(s.Sum(nil)), hex.EncodeToString(m.Sum(nil)), nil
}

// State is what Studio remembers about the last publish of a Book (`publish.json`).
type State struct {
	Target      string    `json:"target"`
	PublishedAt time.Time `json:"publishedAt"`
	Digest      string    `json:"digest"`
}

func statePath(bookDir string) string { return filepath.Join(bookDir, "publish.json") }

// LoadState reads publish.json; a missing file is (nil, nil).
func LoadState(bookDir string) (*State, error) {
	data, err := os.ReadFile(statePath(bookDir))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var s State
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// SaveState writes publish.json.
func SaveState(bookDir string, s State) error {
	data, _ := json.MarshalIndent(s, "", "  ")
	tmp := statePath(bookDir) + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, statePath(bookDir))
}

// ClearState removes publish.json.
func ClearState(bookDir string) error {
	err := os.Remove(statePath(bookDir))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
