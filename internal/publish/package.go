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
	"slices"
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
// missing, out of date or unreadable.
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

// maxTitlesInError caps the Chapters named in an error: thousands of titles would bury the message.
const maxTitlesInError = 10

// outline is a Book as Publish would describe it, before any file is checked or hashed. Prepare and
// CheckReadiness both start from it, so they agree.
type outline struct {
	dir string
	// manifest lists the Chapters that are not set to Leave out, without Part sizes. A Chapter to narrate that is
	// not ready has one Part, the least it can end up with, so measuring the manifest gives a lower bound while a
	// Book is being narrated.
	manifest library.Manifest
	// ready and notReady count the Chapters to narrate; textOnly counts those published without audio.
	ready    int
	notReady []NotReadyChapter
	textOnly int
	// narratedText counts the Chapters of the text, not the Introduction, that are set to Narrate.
	narratedText int
}

// publishable refuses a Book without a Chapter of the text to narrate: the Introduction alone is not one.
func (o *outline) publishable() error {
	if o.narratedText == 0 {
		return fmt.Errorf("%w: set at least one chapter of the text to Narrate and narrate it", ErrNotReady)
	}
	return nil
}

func newOutline(books *book.Store, narration NarrationStates, bookID string) (*outline, error) {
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

	o := &outline{dir: dir, manifest: library.Manifest{
		ID: man.ID, Title: man.Title, Author: man.Author, Language: man.Language, Voice: man.Voice,
	}}
	// Cleaned leniently so that a manifest edited by hand cannot make Hosting refuse the Book.
	if c, err := book.CleanContributors(man.Contributors, true); err == nil && len(c) > 0 {
		o.manifest.Contributors = c
	}
	o.manifest.Credits, _ = book.CleanCredits(man.Credits, true)
	// The Introduction alone is not a Book: it goes only with a Chapter of the text.
	hasText := slices.ContainsFunc(man.Chapters, func(c book.ChapterMeta) bool {
		return c.Choice() != book.LeaveOut && c.Kind != book.KindIntroduction
	})
	for _, cm := range man.Chapters {
		choice := cm.Choice()
		if choice == book.LeaveOut || cm.Kind == book.KindIntroduction && !hasText {
			continue
		}
		if choice == book.Narrate && cm.Kind != book.KindIntroduction {
			o.narratedText++
		}
		ref := library.ChapterRef{ID: cm.ID, Title: cm.Title}
		if choice == book.TextOnly {
			// Without its audio, also when some is still on disk.
			o.textOnly++
			ref.NoAudio = library.AudioNever
		} else if rec := readyRecord(dir, cm.ID, state[cm.ID]); rec != nil {
			o.ready++
			ref.DurationSeconds = rec.TotalSeconds()
			for _, p := range rec.Parts {
				ref.Parts = append(ref.Parts, partRef(p))
			}
		} else {
			st := state[cm.ID]
			if st == "" {
				st = narrate.StateNone
			}
			o.notReady = append(o.notReady, NotReadyChapter{ID: cm.ID, Title: cm.Title, State: st})
			ref.Parts = []library.PartRef{partRef(narrate.PartInfo{Index: 1, File: cm.ID + "-01.m4a"})}
		}
		o.manifest.Chapters = append(o.manifest.Chapters, ref)
		o.manifest.DurationSeconds += ref.DurationSeconds
	}
	if book.ValidCoverName(man.Cover) {
		if _, err := statFile(dir, man.Cover); err == nil {
			o.manifest.Cover = man.Cover
		}
	}
	return o, nil
}

func partRef(p narrate.PartInfo) library.PartRef {
	return library.PartRef{
		Index: p.Index, Audio: "audio/" + p.File, Timing: "timing/" + strings.TrimSuffix(p.File, ".m4a") + ".json",
		DurationSeconds: p.DurationSeconds, FirstSentence: p.FirstSentence, LastSentence: p.LastSentence,
	}
}

// Prepare checks that every Chapter to narrate is narrated and that Hosting's limits allow the Book, and lists
// the files. It does not hash.
func Prepare(books *book.Store, narration NarrationStates, bookID string) (*Package, error) {
	o, err := newOutline(books, narration, bookID)
	if err != nil {
		return nil, err
	}
	if err := o.publishable(); err != nil {
		return nil, err
	}
	switch files, over := checkLimits(o.manifest); over {
	case OverFiles:
		return nil, fmt.Errorf("%w: this book needs at least %d files and Hosting accepts at most %d; set chapters to Text only or Leave out, or split it into two books", ErrNotReady, files, library.MaxFiles)
	case OverSize:
		return nil, fmt.Errorf("%w: the chapter titles and file list of this book are over Hosting's limit of %d MB; shorten long titles, set chapters to Leave out or split it into two books", ErrNotReady, library.MaxPackageBytes>>20)
	}
	if n := len(o.notReady); n > 0 {
		var titles []string
		for _, c := range o.notReady[:min(n, maxTitlesInError)] {
			titles = append(titles, fmt.Sprintf("%q", c.Title))
		}
		list := strings.Join(titles, ", ")
		if n > maxTitlesInError {
			list += fmt.Sprintf(" and %d more", n-maxTitlesInError)
		}
		return nil, fmt.Errorf("%w: narrate these chapters first: %s", ErrNotReady, list)
	}

	pkg := &Package{Manifest: o.manifest, paths: map[string]string{}, mtimes: map[string]int64{}}
	for i := range pkg.Manifest.Chapters {
		c := &pkg.Manifest.Chapters[i]
		if _, err := pkg.add(o.dir, "chapters/"+c.ID+".json"); err != nil {
			return nil, err
		}
		for j := range c.Parts {
			p := &c.Parts[j]
			if p.Size, err = pkg.add(o.dir, p.Audio); err != nil {
				return nil, err
			}
			if _, err := pkg.add(o.dir, p.Timing); err != nil {
				return nil, err
			}
		}
	}
	if pkg.Manifest.Cover != "" {
		if _, err := pkg.add(o.dir, pkg.Manifest.Cover); err != nil {
			return nil, err
		}
	}
	sort.Slice(pkg.Files, func(i, j int) bool { return pkg.Files[i].Path < pkg.Files[j].Path })
	return pkg, nil
}

// statFile checks that a package file exists and is within its size limit.
func statFile(dir, rel string) (os.FileInfo, error) {
	st, err := os.Stat(filepath.Join(dir, filepath.FromSlash(rel)))
	if err != nil {
		return nil, fmt.Errorf("%w: file %s is missing", ErrNotReady, rel)
	}
	if limit := library.MaxBytes(rel); limit == 0 || st.Size() > limit {
		return nil, fmt.Errorf("%w: file %s is not allowed or too large", ErrNotReady, rel)
	}
	return st, nil
}

// add lists a file and returns its size.
func (p *Package) add(dir, rel string) (int64, error) {
	st, err := statFile(dir, rel)
	if err != nil {
		return 0, err
	}
	p.paths[rel] = filepath.Join(dir, filepath.FromSlash(rel))
	p.mtimes[rel] = st.ModTime().UnixNano()
	p.Files = append(p.Files, library.File{Path: rel, Size: st.Size()})
	return st.Size(), nil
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
