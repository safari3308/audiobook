// Package publish builds the published form of a Book and pushes it to Hosting.
package publish

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/sha256"
	"database/sql"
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

// ErrNotReady is returned when a Book cannot be published yet; the message says why.
var ErrNotReady = errors.New("book is not ready to publish")

// ErrChanged is returned when narration or an edit replaced files of the Book while it was being published.
// Nothing was committed, so publishing again is safe.
var ErrChanged = errors.New("the book changed while it was being published; publish again")

// NarrationStates says what a Narration Job is doing (narrate.Manager implements it).
type NarrationStates interface {
	// Narrating returns the Chapter whose audio is being made now, or "".
	Narrating(bookID string) string
	// SameVoice reports whether audio recorded with the voice recorded was made with the voice voice.
	SameVoice(recorded, voice string) bool
}

// Package is a Book ready to publish: the manifest, the files and where they are on disk.
type Package struct {
	Manifest library.Manifest
	Files    []library.File
	// Lose names the Chapters whose published audio this package would take away from Listeners.
	Lose LoseList
	// waiting lists the Chapters to narrate that go out as text for now.
	waiting []LostChapter
	// asked holds every Chapter of Lose.
	asked   map[string]bool
	books   *book.Store
	dir     string
	audio   []audioSource
	paths   map[string]string     // package path -> absolute path (disk files: audio, cover)
	virtual map[string]virtualRef // package path -> virtual source (chapter JSON, timing JSON)
	mtimes  map[string]int64      // package path -> mtime (disk files)
	stamps  map[string]string     // package path -> SHA-256 stamp (virtual files)
}

// virtualRef identifies a package file synthesized from book.Store or narrate rather than read directly from disk.
type virtualRef struct {
	chapterID string
	timing    bool
	partIndex int // used when timing is true
}

// audioSource is what the audio of one Chapter was chosen from. The files of a Chapter belong together: its
// record says which audio and timing files there are, and it was made from one text.
type audioSource struct {
	chapterID string
	// record is the canonical JSON of the narration record as read. A narration removes the record before it
	// touches a Part and writes a new one when it is done, so an unchanged record means unchanged audio and timing files.
	record []byte
	// text is the SHA-256 of the serialized Chapter JSON whose Sentences the record was checked against.
	text string
}

func (a audioSource) recordUnchanged(db *sql.DB, bookID string) bool {
	rec, err := narrate.LoadRecord(db, bookID, a.chapterID)
	if err != nil || rec == nil {
		return false
	}
	now, err := json.Marshal(rec)
	return err == nil && bytes.Equal(now, a.record)
}

// chapterAudio is the audio a Chapter to narrate has.
type chapterAudio struct {
	audioSource
	// rec is nil without a record that lists Parts.
	rec *narrate.Record
	// current says that the record was made from the text as it is.
	current bool
}

func readAudio(books *book.Store, bookID, chapterID string) (chapterAudio, error) {
	a := chapterAudio{audioSource: audioSource{chapterID: chapterID}}
	rec, err := narrate.LoadRecord(books.DB(), bookID, chapterID)
	if err != nil || rec == nil || len(rec.Parts) == 0 {
		return a, err
	}
	content, err := books.ChapterContent(bookID, chapterID)
	if err != nil {
		return a, err
	}
	text, err := book.MarshalChapter(content)
	if err != nil {
		return a, fmt.Errorf("marshal chapter: %w", err)
	}
	recKey, err := json.Marshal(rec)
	if err != nil {
		return a, fmt.Errorf("marshal narration record: %w", err)
	}
	sum := sha256.Sum256(text)
	a.record, a.text, a.rec = recKey, hex.EncodeToString(sum[:]), rec
	a.current = rec.TextHash == book.TextHash(content.Paragraphs)
	return a, nil
}

// outline is a Book as Publish would describe it, before any file is listed or hashed. Prepare and
// CheckReadiness both start from it, so they agree.
type outline struct {
	dir string
	// manifest is what Publish would send, without Part sizes: the Chapters that are not set to Leave out.
	manifest library.Manifest
	audio    []audioSource
	// waiting lists the Chapters to narrate that go out as text for now; lose those of them that had audio.
	waiting, lose []LostChapter
	// ready counts the Chapters to narrate that go out with audio, textReady those of the text rather than the
	// Introduction, and earlierVoice those whose audio was made with another voice or speed than the Book's.
	ready, textReady, earlierVoice int
	textOnly                       int
	// narratedText counts the Chapters of the text, not the Introduction, that are set to Narrate.
	narratedText int
}

// publishable refuses a Book without audio for a Chapter of the text: the Introduction alone is not enough.
func (o *outline) publishable() error {
	if o.narratedText == 0 {
		return fmt.Errorf("%w: set at least one chapter of the text to Narrate and narrate it", ErrNotReady)
	}
	if o.textReady == 0 {
		return fmt.Errorf("%w: narrate at least one chapter of the text first", ErrNotReady)
	}
	return nil
}

// hadAudio says whether a Chapter that goes out without audio had audio that Listeners may have. publish.json
// lists what was published with audio. One from before that list leaves only the record to go by. Without
// publish.json, or with one of another Hosting, this Studio published nothing there; what Hosting has from elsewhere is looked at by the job.
func hadAudio(last *State, listed map[string]bool, chapterID string, record *narrate.Record) bool {
	switch {
	case last == nil:
		return false
	case last.Audio == nil:
		return record != nil
	default:
		return listed[chapterID]
	}
}

// newOutline describes the Book for the Hosting named target.
func newOutline(books *book.Store, narration NarrationStates, target, bookID string) (*outline, error) {
	man, err := books.Get(bookID)
	if err != nil {
		return nil, err
	}
	dir, err := books.Dir(bookID)
	if err != nil {
		return nil, err
	}
	last, err := LoadState(dir)
	if err != nil {
		return nil, err
	}
	// What another Hosting got says nothing about what Listeners of this one have; the job looks at what it holds.
	if last != nil && last.Target != target {
		last = nil
	}
	listed := map[string]bool{}
	if last != nil {
		for _, id := range last.Audio {
			listed[id] = true
		}
	}
	speed := man.Speed
	if speed == 0 {
		speed = book.DefaultSpeed
	}

	o := &outline{dir: dir, manifest: library.Manifest{
		ID: man.ID, Title: man.Title, Author: man.Author, Language: man.Language, Voice: man.Voice,
	}}
	// Cleaned leniently so that a manifest edited by hand cannot make Hosting refuse the Book.
	if series, idx, err := book.CleanSeries(man.Series, man.SeriesIndex); err == nil {
		o.manifest.Series, o.manifest.SeriesIndex = series, idx
	}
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
		intro := cm.Kind == book.KindIntroduction
		if choice == book.LeaveOut || intro && !hasText {
			continue
		}
		ref := library.ChapterRef{ID: cm.ID, Title: cm.Title}
		if choice == book.TextOnly {
			// Without its audio, also when some is still on disk.
			o.textOnly++
			ref.NoAudio = library.AudioNever
			o.manifest.Chapters = append(o.manifest.Chapters, ref)
			continue
		}
		if !intro {
			o.narratedText++
		}
		// Asked before the files are read: a narration that starts later removes the record first.
		busy := narration.Narrating(bookID) == cm.ID
		a, err := readAudio(books, bookID, cm.ID)
		if err != nil {
			return nil, err
		}
		if !busy && a.current {
			o.ready++
			if !intro {
				o.textReady++
			}
			if !narration.SameVoice(a.rec.Voice, man.Voice) || a.rec.Speed != speed {
				o.earlierVoice++
			}
			ref.DurationSeconds = a.rec.TotalSeconds()
			for _, p := range a.rec.Parts {
				ref.Parts = append(ref.Parts, partRef(p))
			}
			o.audio = append(o.audio, a.audioSource)
		} else {
			ref.NoAudio = library.AudioLater
			waiting := LostChapter{ID: cm.ID, Title: cm.Title, Reason: ReasonNoAudio}
			switch {
			case busy:
				waiting.Reason = ReasonNarrating
			case a.rec != nil:
				waiting.Reason = ReasonTextChanged
			}
			o.waiting = append(o.waiting, waiting)
			if hadAudio(last, listed, cm.ID, a.rec) {
				o.lose = append(o.lose, waiting)
			}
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

// withAllAudio is the manifest once every waiting Chapter has audio, each with one Part, the least it can have.
func (o *outline) withAllAudio() library.Manifest {
	m := o.manifest
	m.Chapters = slices.Clone(m.Chapters)
	for i, c := range m.Chapters {
		if c.NoAudio == library.AudioLater {
			c.NoAudio, c.Parts = "", []library.PartRef{partRef(narrate.PartInfo{Index: 1, File: c.ID + "-01.m4a"})}
			m.Chapters[i] = c
		}
	}
	return m
}

func partRef(p narrate.PartInfo) library.PartRef {
	return library.PartRef{
		Index: p.Index, Audio: "audio/" + p.File, Timing: "timing/" + strings.TrimSuffix(p.File, ".m4a") + ".json",
		DurationSeconds: p.DurationSeconds, FirstSentence: p.FirstSentence, LastSentence: p.LastSentence,
	}
}

// Prepare decides what Publish sends, checks Hosting's limits and lists the files. It does not hash.
func Prepare(books *book.Store, narration NarrationStates, target, bookID string) (*Package, error) {
	o, err := newOutline(books, narration, target, bookID)
	if err != nil {
		return nil, err
	}
	if err := o.publishable(); err != nil {
		return nil, err
	}
	switch files, over := checkLimits(o.manifest); over {
	case OverFiles:
		return nil, fmt.Errorf("%w: this book needs %d files and Hosting accepts at most %d; set chapters to Text only or Leave out, or split it into two books", ErrNotReady, files, library.MaxFiles)
	case OverSize:
		return nil, fmt.Errorf("%w: the chapter titles and file list of this book are over Hosting's limit of %d MB; shorten long titles, set chapters to Leave out or split it into two books", ErrNotReady, library.MaxPackageBytes>>20)
	}

	pkg := &Package{
		Manifest: o.manifest, Lose: loseList(o.lose), waiting: o.waiting, books: books, dir: o.dir, audio: o.audio,
		asked: map[string]bool{}, paths: map[string]string{}, virtual: map[string]virtualRef{},
		mtimes: map[string]int64{}, stamps: map[string]string{},
	}
	for _, c := range o.lose {
		pkg.asked[c.ID] = true
	}
	sources := make(map[string]audioSource, len(o.audio))
	for _, a := range o.audio {
		sources[a.chapterID] = a
	}
	for i := range pkg.Manifest.Chapters {
		c := &pkg.Manifest.Chapters[i]
		if err := pkg.addChapter(c); err != nil {
			// A narration that replaces the audio also takes files away for a moment.
			if a, ok := sources[c.ID]; ok && !a.recordUnchanged(books.DB(), bookID) {
				return nil, ErrChanged
			}
			return nil, err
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

// addChapter lists the files of one Chapter and fills in the sizes of its audio.
func (p *Package) addChapter(c *library.ChapterRef) error {
	if _, err := p.addVirtual("chapters/"+c.ID+".json", virtualRef{chapterID: c.ID}); err != nil {
		return err
	}
	for j := range c.Parts {
		part := &c.Parts[j]
		size, err := p.add(p.dir, part.Audio)
		if err != nil {
			return err
		}
		part.Size = size
		if part.Index < 1 {
			return fmt.Errorf("%w: invalid part index for %s", ErrNotReady, part.Timing)
		}
		if _, err := p.addVirtual(part.Timing, virtualRef{chapterID: c.ID, timing: true, partIndex: part.Index}); err != nil {
			return err
		}
	}
	return nil
}

func (p *Package) readVirtual(ref virtualRef) ([]byte, error) {
	if !ref.timing {
		c, err := p.books.ChapterContent(p.Manifest.ID, ref.chapterID)
		if err != nil {
			return nil, err
		}
		return book.MarshalChapter(c)
	}
	if ref.partIndex < 1 {
		return nil, os.ErrNotExist
	}
	data, err := narrate.LoadTimingData(p.books.DB(), p.Manifest.ID, ref.chapterID, ref.partIndex)
	if err != nil {
		return nil, err
	}
	if data == nil {
		return nil, os.ErrNotExist
	}
	return data, nil
}

// ReadVirtual returns the serialized bytes of a package entry read via book.Store or narrate.
// ok is false for disk-backed entries (audio and cover).
func (p *Package) ReadVirtual(rel string) (data []byte, ok bool, err error) {
	ref, ok := p.virtual[rel]
	if !ok {
		return nil, false, nil
	}
	data, err = p.readVirtual(ref)
	return data, true, err
}

func (p *Package) addVirtual(rel string, ref virtualRef) (int64, error) {
	data, err := p.readVirtual(ref)
	if err != nil {
		if errors.Is(err, book.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
			return 0, fmt.Errorf("%w: file %s is missing", ErrNotReady, rel)
		}
		return 0, err
	}
	size := int64(len(data))
	if limit := library.MaxBytes(rel); limit == 0 || size > limit {
		return 0, fmt.Errorf("%w: file %s is not allowed or too large", ErrNotReady, rel)
	}
	sum := sha256.Sum256(data)
	p.virtual[rel] = ref
	p.stamps[rel] = hex.EncodeToString(sum[:])
	p.Files = append(p.Files, library.File{Path: rel, Size: size})
	return size, nil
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

// HashFiles fills in the SHA-256 of every file. It returns ErrChanged when a file is gone or has another size
// than it had when it was listed.
func (p *Package) HashFiles(ctx context.Context) error {
	for i := range p.Files {
		if err := ctx.Err(); err != nil {
			return err
		}
		var (
			sha, md string
			size    int64
			err     error
		)
		if ref, ok := p.virtual[p.Files[i].Path]; ok {
			var data []byte
			data, err = p.readVirtual(ref)
			if errors.Is(err, book.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
				return ErrChanged
			}
			if err != nil {
				return err
			}
			sha, md, size = hashBytes(data)
			if size != p.Files[i].Size {
				return ErrChanged
			}
			if p.stamps != nil {
				p.stamps[p.Files[i].Path] = sha
			}
		} else {
			sha, md, size, err = hashFile(p.paths[p.Files[i].Path])
			if errors.Is(err, os.ErrNotExist) {
				return ErrChanged
			}
			if err == nil && size != p.Files[i].Size {
				return ErrChanged
			}
		}
		if err != nil {
			return err
		}
		p.Files[i].SHA256, p.Files[i].MD5 = sha, md
	}
	return nil
}

// Verify checks, after HashFiles, that the hashes describe the Chapters as they were chosen: no narration has
// touched the audio of one of them and none of their texts was saved. A Chapter without audio is one file, so
// it cannot be mixed and may change.
func (p *Package) Verify() error {
	sums := make(map[string]string, len(p.Files))
	for _, f := range p.Files {
		sums[f.Path] = f.SHA256
	}
	for _, a := range p.audio {
		if sums["chapters/"+a.chapterID+".json"] != a.text || !a.recordUnchanged(p.books.DB(), p.Manifest.ID) {
			return ErrChanged
		}
	}
	return nil
}

// unchanged says whether a file still has the content that was hashed.
func (p *Package) unchanged(f library.File) bool {
	if ref, ok := p.virtual[f.Path]; ok {
		data, err := p.readVirtual(ref)
		if err != nil {
			return false
		}
		sha, _, _ := hashBytes(data)
		return sha == f.SHA256
	}
	sha, _, _, err := hashFile(p.paths[f.Path])
	return err == nil && sha == f.SHA256
}

// audioChapters returns the ids of the Chapters published with audio, never nil.
func (p *Package) audioChapters() []string {
	ids := []string{}
	for _, c := range p.Manifest.Chapters {
		if len(c.Parts) > 0 {
			ids = append(ids, c.ID)
		}
	}
	return ids
}

// Digest identifies the package content cheaply (no hashing of audio): the manifest plus each file's
// path, size and modification time (or SHA-256 stamp for virtual entries). Studio stores it at publish time
// to tell whether the Book changed.
func (p *Package) Digest() string {
	h := sha256.New()
	m, _ := json.Marshal(p.Manifest)
	h.Write(m)
	for _, f := range p.Files {
		if stamp, ok := p.stamps[f.Path]; ok {
			fmt.Fprintf(h, "\n%s|%d|%s", f.Path, f.Size, stamp)
		} else {
			fmt.Fprintf(h, "\n%s|%d|%d", f.Path, f.Size, p.mtimes[f.Path])
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

func hashBytes(data []byte) (string, string, int64) {
	s := sha256.Sum256(data)
	m := md5.Sum(data)
	return hex.EncodeToString(s[:]), hex.EncodeToString(m[:]), int64(len(data))
}

// hashFile returns the SHA-256, the MD5 and the size of a file in one pass.
func hashFile(path string) (string, string, int64, error) {
	fh, err := os.Open(path)
	if err != nil {
		return "", "", 0, err
	}
	defer fh.Close()
	s, m := sha256.New(), md5.New()
	n, err := io.Copy(io.MultiWriter(s, m), fh)
	if err != nil {
		return "", "", 0, err
	}
	return hex.EncodeToString(s.Sum(nil)), hex.EncodeToString(m.Sum(nil)), n, nil
}

// State is what Studio remembers about the last publish of a Book (`publish.json`).
type State struct {
	Target      string    `json:"target"`
	PublishedAt time.Time `json:"publishedAt"`
	Digest      string    `json:"digest"`
	// Audio lists the Chapters published with audio. It is null in a publish.json from before spec 033.
	Audio []string `json:"audio"`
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
