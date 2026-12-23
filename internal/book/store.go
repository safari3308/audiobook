package book

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"unicode/utf8"
)

const (
	dirPerm  = 0o700
	filePerm = 0o600
	manifest = "book.json"
	chapters = "chapters"
)

var allowedCoverExt = map[string]bool{".jpg": true, ".png": true, ".gif": true, ".webp": true}

// Store keeps Book packages under one directory. It is safe for concurrent use.
type Store struct {
	dir string
	mu  sync.Mutex
	now func() time.Time
	// manifestReads counts parses of book.json, so tests can prove a loop does not re-read it per Chapter.
	manifestReads atomic.Int64
	// beforeWrite is set by tests to stop a Reflow or its undo at one of its writes.
	beforeWrite func(step string) error
	// introductionRewritten, when set, is told that an Introduction got new text.
	introductionRewritten func(bookID, chapterID, title string)
}

// ManifestReads reports how many times a manifest was parsed since the Store was created (diagnostics and tests).
func (s *Store) ManifestReads() int64 { return s.manifestReads.Load() }

// NewStore creates the directory when missing.
func NewStore(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, dirPerm); err != nil {
		return nil, fmt.Errorf("create books dir: %w", err)
	}
	return &Store{dir: dir, now: time.Now}, nil
}

func (s *Store) bookDir(id string) (string, error) {
	if !ValidID(id) {
		return "", fmt.Errorf("%w: bad book id", ErrNotFound)
	}
	return filepath.Join(s.dir, id), nil
}

func newID() (string, error) {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// Create writes a new Book package atomically and returns its manifest.
func (s *Store) Create(nb NewBook) (Manifest, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if strings.TrimSpace(nb.Title) == "" {
		return Manifest{}, fmt.Errorf("%w: title is required", ErrInvalid)
	}
	if len(nb.Chapters) == 0 {
		return Manifest{}, fmt.Errorf("%w: the book has no readable chapters", ErrInvalid)
	}
	bookID, err := newID()
	if err != nil {
		return Manifest{}, err
	}
	tmp, err := os.MkdirTemp(s.dir, ".tmp-")
	if err != nil {
		return Manifest{}, err
	}
	committed := false
	defer func() {
		if !committed {
			_ = os.RemoveAll(tmp)
		}
	}()
	if err := os.MkdirAll(filepath.Join(tmp, chapters), dirPerm); err != nil {
		return Manifest{}, err
	}

	now := s.now().UTC()
	m := Manifest{
		ID: bookID, Title: strings.TrimSpace(nb.Title), Author: strings.TrimSpace(nb.Author),
		Language: nb.Language, SourceFormat: nb.SourceFormat, SourceFileName: nb.SourceFileName,
		CreatedAt: now, UpdatedAt: now,
	}
	m.Contributors, _ = CleanContributors(nb.Contributors, true)
	m.Credits, _ = CleanCredits(nb.Credits, true)
	if nb.Cover != nil && allowedCoverExt[nb.Cover.Ext] && len(nb.Cover.Data) > 0 {
		m.Cover = "cover" + nb.Cover.Ext
		if err := os.WriteFile(filepath.Join(tmp, m.Cover), nb.Cover.Data, filePerm); err != nil {
			return Manifest{}, err
		}
	}
	for _, nc := range nb.Chapters {
		var paras []Paragraph
		for _, rp := range nc.Paragraphs {
			if p, ok := buildParagraph(rp.Kind, rp.Text, nb.Language, rp.Marks...); ok {
				paras = append(paras, p)
			}
		}
		if !hasText(paras) {
			continue
		}
		// A scene break separates two scenes: before the first words of a chapter there is only one.
		for paras[0].Kind == KindBreak {
			paras = paras[1:]
		}
		reindex(paras)
		cid, err := newID()
		if err != nil {
			return Manifest{}, err
		}
		title := strings.TrimSpace(nc.Title)
		if title == "" {
			title = fmt.Sprintf("Chapter %d", len(m.Chapters)+1)
		}
		if err := writeJSON(filepath.Join(tmp, chapters, cid+".json"), ChapterContent{ID: cid, Paragraphs: paras}); err != nil {
			return Manifest{}, err
		}
		m.Chapters = append(m.Chapters, ChapterMeta{ID: cid, Title: title})
	}
	if len(m.Chapters) == 0 {
		return Manifest{}, fmt.Errorf("%w: the book has no readable text", ErrInvalid)
	}
	if nb.Introduction {
		cid, err := newID()
		if err != nil {
			return Manifest{}, err
		}
		title, content := introduction(m, cid)
		if err := writeJSON(filepath.Join(tmp, chapters, cid+".json"), content); err != nil {
			return Manifest{}, err
		}
		m.Chapters = append([]ChapterMeta{{ID: cid, Title: title, Kind: KindIntroduction}}, m.Chapters...)
	}
	if err := writeJSON(filepath.Join(tmp, manifest), m); err != nil {
		return Manifest{}, err
	}
	if err := os.Rename(tmp, filepath.Join(s.dir, bookID)); err != nil {
		return Manifest{}, err
	}
	committed = true
	return m, nil
}

// List returns all books, newest first. Folders that are not well-formed books are skipped.
func (s *Store) List() ([]Manifest, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, err
	}
	var out []Manifest
	for _, e := range entries {
		if !e.IsDir() || !ValidID(e.Name()) {
			continue
		}
		m, err := s.readManifest(e.Name())
		if err != nil {
			continue
		}
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

// Get returns a book manifest.
func (s *Store) Get(id string) (Manifest, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.readManifest(id)
}

func (s *Store) readManifest(id string) (Manifest, error) {
	s.manifestReads.Add(1)
	dir, err := s.bookDir(id)
	if err != nil {
		return Manifest{}, err
	}
	var m Manifest
	if err := readJSON(filepath.Join(dir, manifest), &m); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Manifest{}, ErrNotFound
		}
		return Manifest{}, err
	}
	m.ID = id // the folder names the Book: every later write goes to it
	return m, nil
}

// ChapterStat is a manifest chapter with size information.
type ChapterStat struct {
	ChapterMeta
	Paragraphs int `json:"paragraphCount"`
	Characters int `json:"characterCount"`
	// Long is the number of paragraphs a Reflow would break up; 0 for the Introduction.
	Long int `json:"longParagraphCount"`
}

// Stats returns each chapter with its paragraph and character counts.
func (s *Store) Stats(id string) ([]ChapterStat, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.readManifest(id)
	if err != nil {
		return nil, err
	}
	out := make([]ChapterStat, 0, len(m.Chapters))
	for _, cm := range m.Chapters {
		c, err := s.readChapter(id, cm.ID)
		if err != nil {
			return nil, err
		}
		chars := 0
		for _, p := range c.Paragraphs {
			for _, sent := range p.Sentences {
				chars += utf8.RuneCountInString(sent.Text)
			}
		}
		long := 0
		if cm.Kind != KindIntroduction {
			long = longParagraphs(c.Paragraphs)
		}
		out = append(out, ChapterStat{ChapterMeta: cm, Paragraphs: len(c.Paragraphs), Characters: chars, Long: long})
	}
	return out, nil
}

// Chapter returns the content of one chapter.
func (s *Store) Chapter(id, cid string) (ChapterMeta, ChapterContent, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.readManifest(id)
	if err != nil {
		return ChapterMeta{}, ChapterContent{}, err
	}
	for _, cm := range m.Chapters {
		if cm.ID == cid {
			c, err := s.readChapter(id, cid)
			return cm, c, err
		}
	}
	return ChapterMeta{}, ChapterContent{}, ErrNotFound
}

// ChapterContent reads one Chapter's text without parsing the manifest, for callers that already hold
// it (an Export reads thousands of Chapters from one manifest snapshot).
func (s *Store) ChapterContent(id, cid string) (ChapterContent, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.readChapter(id, cid)
}

func (s *Store) readChapter(id, cid string) (ChapterContent, error) {
	if !ValidID(cid) {
		return ChapterContent{}, ErrNotFound
	}
	dir, err := s.bookDir(id)
	if err != nil {
		return ChapterContent{}, err
	}
	var c ChapterContent
	if err := readJSON(filepath.Join(dir, chapters, cid+".json"), &c); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ChapterContent{}, ErrNotFound
		}
		return ChapterContent{}, err
	}
	c.ID = cid // the file name is what names the Chapter: a save writes to it
	readMarks(c.Paragraphs)
	return c, nil
}

// readMarks leaves out marks that do not fit their text or have an unknown type, and gives a scene break its
// empty list of Sentences, which readers of the file expect.
func readMarks(paragraphs []Paragraph) {
	for i := range paragraphs {
		p := &paragraphs[i]
		if p.Sentences == nil {
			p.Sentences = []Sentence{}
		}
		settleMarks(p.Sentences)
	}
}

// MetadataUpdate is a change to the Book's descriptive fields. A nil Contributors or Credits keeps the
// current value; an empty one clears it.
type MetadataUpdate struct {
	Title        string
	Author       string
	Language     string
	Contributors *[]Contributor
	Credits      *string
}

// UpdateMetadata changes title, author and language.
func (s *Store) UpdateMetadata(id, title, author, language string) (Manifest, error) {
	return s.Update(id, MetadataUpdate{Title: title, Author: author, Language: language})
}

// Update changes the descriptive fields in one write, so a bad value changes nothing.
func (s *Store) Update(id string, u MetadataUpdate) (Manifest, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if strings.TrimSpace(u.Title) == "" {
		return Manifest{}, fmt.Errorf("%w: title is required", ErrInvalid)
	}
	if u.Language != "vi" && u.Language != "en" {
		return Manifest{}, fmt.Errorf("%w: language must be vi or en", ErrInvalid)
	}
	var contributors []Contributor
	if u.Contributors != nil {
		var err error
		if contributors, err = CleanContributors(*u.Contributors, false); err != nil {
			return Manifest{}, err
		}
	}
	var credits string
	if u.Credits != nil {
		var err error
		if credits, err = CleanCredits(*u.Credits, false); err != nil {
			return Manifest{}, err
		}
	}
	m, err := s.readManifest(id)
	if err != nil {
		return Manifest{}, err
	}
	m.Title, m.Author, m.Language = strings.TrimSpace(u.Title), strings.TrimSpace(u.Author), u.Language
	if u.Contributors != nil {
		m.Contributors = contributors
	}
	if u.Credits != nil {
		m.Credits = credits
	}
	if err := s.followDetails(&m); err != nil {
		return Manifest{}, err
	}
	return m, s.saveManifest(&m)
}

// Delete removes the Book folder. Hosting is never touched.
func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	dir, err := s.bookDir(id)
	if err != nil {
		return err
	}
	if _, err := os.Stat(dir); err != nil {
		return ErrNotFound
	}
	return os.RemoveAll(dir)
}

// CoverPath returns the cover file path, or ErrNotFound when the book has none.
func (s *Store) CoverPath(id string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.readManifest(id)
	if err != nil {
		return "", err
	}
	if !ValidCoverName(m.Cover) {
		return "", ErrNotFound
	}
	dir, _ := s.bookDir(id)
	return filepath.Join(dir, m.Cover), nil
}

func (s *Store) saveManifest(m *Manifest) error {
	dir, err := s.bookDir(m.ID)
	if err != nil {
		return err
	}
	m.UpdatedAt = s.now().UTC()
	return writeJSON(filepath.Join(dir, manifest), m)
}

func (s *Store) saveChapter(id string, c ChapterContent) error {
	dir, err := s.bookDir(id)
	if err != nil {
		return err
	}
	reindex(c.Paragraphs)
	return writeJSON(filepath.Join(dir, chapters, c.ID+".json"), c)
}

// writeJSON writes v to path through a temporary file and a rename, so a crash never leaves a
// half-written file behind.
func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return writeFile(path, data)
}

// writeFile replaces a file as a whole: a failure or a crash leaves the old content, never a part of the new.
func writeFile(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".write-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(name)
		return err
	}
	if err := os.Chmod(name, filePerm); err != nil {
		_ = os.Remove(name)
		return err
	}
	if err := os.Rename(name, path); err != nil {
		_ = os.Remove(name)
		return err
	}
	return nil
}

func readJSON(path string, v any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, v)
}
