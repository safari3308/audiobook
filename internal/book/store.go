package book

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/safari3308/audiobook/internal/studiodb"
)

const (
	dirPerm  = 0o700
	filePerm = 0o600
	manifest = "book.json"
	chapters = "chapters"
)

var allowedCoverExt = map[string]bool{".jpg": true, ".png": true, ".gif": true, ".webp": true}

// Store keeps Book metadata, text, history, and undo snapshots in SQLite (studio.db) and binary media
// (covers, audio Parts, chunk cache) under one directory. It is safe for concurrent use.
type Store struct {
	dir    string
	db     *sql.DB
	ownsDB bool
	mu     sync.Mutex
	now    func() time.Time
	// manifestReads counts reads of book metadata; chapterContentReads counts reads of chapter_contents.
	// Tests use them to prove List, Stats, and narration status queries never load full chapter text.
	manifestReads       atomic.Int64
	chapterContentReads atomic.Int64
	// beforeWrite is set by tests to stop a Reflow or its undo at one of its writes.
	beforeWrite func(step string) error
	// introductionRewritten, when set, is told that an Introduction got new text.
	introductionRewritten func(bookID, chapterID, title string)
}

// ManifestReads reports how many times a manifest was read since the Store was created (diagnostics and tests).
func (s *Store) ManifestReads() int64 { return s.manifestReads.Load() }

// ChapterContentReads reports how many times chapter_contents was read since the Store was created.
func (s *Store) ChapterContentReads() int64 { return s.chapterContentReads.Load() }

// DB returns the underlying *sql.DB shared with narration and startup migration.
func (s *Store) DB() *sql.DB { return s.db }

// Close closes the database when this Store opened it (via NewStore). It is a no-op for NewStoreWithDB.
func (s *Store) Close() error {
	if s.ownsDB && s.db != nil {
		return s.db.Close()
	}
	return nil
}

// NewStore creates the media directory when missing and opens a studio.db database for it.
// When dir is named "books" (the standard <data-dir>/books layout), studio.db sits in its parent directory;
// otherwise (such as an isolated test temp dir) studio.db sits inside dir.
func NewStore(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, dirPerm); err != nil {
		return nil, fmt.Errorf("create books dir: %w", err)
	}
	dbPath := filepath.Join(dir, "studio.db")
	if filepath.Base(filepath.Clean(dir)) == BooksDir {
		dbPath = filepath.Join(filepath.Dir(filepath.Clean(dir)), "studio.db")
	}
	db, err := studiodb.Open(dbPath)
	if err != nil {
		return nil, err
	}
	return &Store{dir: dir, db: db, ownsDB: true, now: time.Now}, nil
}

// NewStoreWithDB creates the media directory when missing and uses the caller-owned SQLite database.
func NewStoreWithDB(dir string, db *sql.DB) (*Store, error) {
	if db == nil {
		return nil, fmt.Errorf("%w: studio db is required", ErrInvalid)
	}
	if err := os.MkdirAll(dir, dirPerm); err != nil {
		return nil, fmt.Errorf("create books dir: %w", err)
	}
	return &Store{dir: dir, db: db, ownsDB: false, now: time.Now}, nil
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

// Create writes a new Book into studio.db (and its cover, if any, to disk) atomically and returns its manifest.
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

	now := s.now().UTC()
	m := Manifest{
		ID: bookID, Title: strings.TrimSpace(nb.Title), Author: strings.TrimSpace(nb.Author),
		Language: nb.Language, SourceFormat: nb.SourceFormat, SourceFileName: nb.SourceFileName,
		CreatedAt: now, UpdatedAt: now,
	}
	m.Contributors, _ = CleanContributors(nb.Contributors, true)
	m.Credits, _ = CleanCredits(nb.Credits, true)

	var contents []ChapterContent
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
		m.Chapters = append(m.Chapters, ChapterMeta{ID: cid, Title: title})
		contents = append(contents, ChapterContent{ID: cid, Paragraphs: paras})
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
		m.Chapters = append([]ChapterMeta{{ID: cid, Title: title, Kind: KindIntroduction}}, m.Chapters...)
		contents = append([]ChapterContent{content}, contents...)
	}

	dir := filepath.Join(s.dir, bookID)
	wroteCover := false
	if nb.Cover != nil && allowedCoverExt[nb.Cover.Ext] && len(nb.Cover.Data) > 0 {
		m.Cover = "cover" + nb.Cover.Ext
		if err := os.MkdirAll(dir, dirPerm); err != nil {
			return Manifest{}, err
		}
		if err := os.WriteFile(filepath.Join(dir, m.Cover), nb.Cover.Data, filePerm); err != nil {
			_ = os.RemoveAll(dir)
			return Manifest{}, err
		}
		wroteCover = true
	}

	tx, err := s.db.Begin()
	if err != nil {
		if wroteCover {
			_ = os.RemoveAll(dir)
		}
		return Manifest{}, err
	}
	defer func() { _ = tx.Rollback() }()

	if err := upsertBookTx(tx, &m); err != nil {
		if wroteCover {
			_ = os.RemoveAll(dir)
		}
		return Manifest{}, err
	}
	for i, cm := range m.Chapters {
		if err := upsertChapterTx(tx, bookID, i, cm, contents[i]); err != nil {
			if wroteCover {
				_ = os.RemoveAll(dir)
			}
			return Manifest{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		if wroteCover {
			_ = os.RemoveAll(dir)
		}
		return Manifest{}, err
	}
	return m, nil
}

// List returns all books, newest first. It never reads chapter_contents.
func (s *Store) List() ([]Manifest, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.db.Query(`SELECT id, title, author, language, source_format, source_file_name,
		cover, contributors_json, credits, voice, speed, voice_name, series, series_index, created_at, updated_at
		FROM books ORDER BY created_at DESC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Manifest
	indexByID := map[string]int{}
	for rows.Next() {
		var (
			m                         Manifest
			contributors, created, up string
		)
		if err := rows.Scan(
			&m.ID, &m.Title, &m.Author, &m.Language, &m.SourceFormat, &m.SourceFileName,
			&m.Cover, &contributors, &m.Credits, &m.Voice, &m.Speed, &m.VoiceName, &m.Series, &m.SeriesIndex, &created, &up,
		); err != nil {
			return nil, err
		}
		m.Contributors = unmarshalContributors(contributors)
		m.CreatedAt = parseDBTime(created)
		m.UpdatedAt = parseDBTime(up)
		indexByID[m.ID] = len(out)
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, err
	}
	_ = rows.Close()
	if len(out) == 0 {
		return out, nil
	}

	crows, err := s.db.Query(`SELECT book_id, id, title, excluded, text_only, opening_pages, kind, edited
		FROM chapters ORDER BY book_id, ord`)
	if err != nil {
		return nil, err
	}
	defer crows.Close()
	for crows.Next() {
		var (
			bookID                   string
			cm                       ChapterMeta
			excluded, textOnly, open int
			edited                   int
		)
		if err := crows.Scan(&bookID, &cm.ID, &cm.Title, &excluded, &textOnly, &open, &cm.Kind, &edited); err != nil {
			return nil, err
		}
		if idx, ok := indexByID[bookID]; ok {
			cm.Excluded = excluded != 0
			cm.TextOnly = textOnly != 0
			cm.OpeningPages = open != 0
			cm.Edited = edited != 0
			out[idx].Chapters = append(out[idx].Chapters, cm)
		}
	}
	if err := crows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// Get returns a book manifest without reading chapter_contents.
func (s *Store) Get(id string) (Manifest, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.readManifest(id)
}

func (s *Store) readManifest(id string) (Manifest, error) {
	s.manifestReads.Add(1)
	return readManifestTx(s.db, id)
}

// ChapterStat is a manifest chapter with size information.
type ChapterStat struct {
	ChapterMeta
	Paragraphs int `json:"paragraphCount"`
	Characters int `json:"characterCount"`
	// Long is the number of paragraphs a Reflow would break up; 0 for the Introduction.
	Long int `json:"longParagraphCount"`
}

// Stats returns each chapter with its precomputed paragraph, character, and long-paragraph counts.
// It never reads chapter_contents.
func (s *Store) Stats(id string) ([]ChapterStat, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !ValidID(id) {
		return nil, fmt.Errorf("%w: bad book id", ErrNotFound)
	}
	s.manifestReads.Add(1)
	var exists int
	if err := s.db.QueryRow(`SELECT 1 FROM books WHERE id = ?`, id).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	rows, err := s.db.Query(`SELECT id, title, excluded, text_only, opening_pages, kind, edited,
		paragraph_count, character_count, long_paragraph_count
		FROM chapters WHERE book_id = ? ORDER BY ord`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ChapterStat{}
	for rows.Next() {
		var (
			st                       ChapterStat
			excluded, textOnly, open int
			edited                   int
		)
		if err := rows.Scan(
			&st.ID, &st.Title, &excluded, &textOnly, &open, &st.Kind, &edited,
			&st.Paragraphs, &st.Characters, &st.Long,
		); err != nil {
			return nil, err
		}
		st.Excluded = excluded != 0
		st.TextOnly = textOnly != 0
		st.OpeningPages = open != 0
		st.Edited = edited != 0
		out = append(out, st)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// Chapter returns the metadata and content of one chapter.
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

// ChapterContent reads one Chapter's text without reading the manifest, for callers that already hold it.
func (s *Store) ChapterContent(id, cid string) (ChapterContent, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.readChapter(id, cid)
}

func (s *Store) readChapter(id, cid string) (ChapterContent, error) {
	s.chapterContentReads.Add(1)
	return readChapterContentTx(s.db, id, cid)
}

// readMarks leaves out marks that do not fit their text or have an unknown type, and gives a scene break its
// empty list of Sentences, which readers expect.
func readMarks(paragraphs []Paragraph) {
	for i := range paragraphs {
		p := &paragraphs[i]
		if p.Sentences == nil {
			p.Sentences = []Sentence{}
		}
		settleMarks(p.Sentences)
	}
}

// MetadataUpdate is a change to the Book's descriptive fields. A nil pointer field keeps the current value;
// an empty string or slice clears it.
type MetadataUpdate struct {
	Title        string
	Author       string
	Language     string
	Contributors *[]Contributor
	Credits      *string
	Series       *string
	SeriesIndex  *float64
}

// UpdateMetadata changes title, author and language.
func (s *Store) UpdateMetadata(id, title, author, language string) (Manifest, error) {
	return s.Update(id, MetadataUpdate{Title: title, Author: author, Language: language})
}

// Update changes the descriptive fields in one transaction, so a bad value changes nothing.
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
	if u.Series != nil {
		if _, _, err := CleanSeries(*u.Series, 0); err != nil {
			return Manifest{}, err
		}
	}
	if u.SeriesIndex != nil {
		if _, _, err := CleanSeries("x", *u.SeriesIndex); err != nil {
			return Manifest{}, err
		}
	}
	tx, err := s.db.Begin()
	if err != nil {
		return Manifest{}, err
	}
	defer func() { _ = tx.Rollback() }()

	s.manifestReads.Add(1)
	m, err := readManifestTx(tx, id)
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
	if u.Series != nil {
		m.Series = strings.TrimSpace(*u.Series)
	}
	if u.SeriesIndex != nil {
		m.SeriesIndex = *u.SeriesIndex
	}
	if m.Series == "" {
		m.SeriesIndex = 0
	}
	rewritten, err := s.followDetailsTx(tx, &m)
	if err != nil {
		return Manifest{}, err
	}
	m.UpdatedAt = s.now().UTC()
	if err := saveManifestTx(tx, &m); err != nil {
		return Manifest{}, err
	}
	if err := tx.Commit(); err != nil {
		return Manifest{}, err
	}
	if rewritten != nil && s.introductionRewritten != nil {
		s.introductionRewritten(m.ID, rewritten.ID, rewritten.Title)
	}
	return m, nil
}

// Delete removes the Book from studio.db (cascading chapters, history, undo snapshots, and narration records),
// deletes its media folder, and runs incremental vacuum. Hosting is never touched.
func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	dir, err := s.bookDir(id)
	if err != nil {
		return err
	}
	res, err := s.db.Exec(`DELETE FROM books WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	_ = os.RemoveAll(dir)
	_ = studiodb.IncrementalVacuum(context.Background(), s.db)
	return nil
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
	m.UpdatedAt = s.now().UTC()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := saveManifestTx(tx, m); err != nil {
		return err
	}
	return tx.Commit()
}

// saveManifestTx updates the book row, removes chapters dropped from m.Chapters, and updates metadata/ord
// for chapters that remain. Existing chapter_contents, history, and narration rows are preserved.
func saveManifestTx(q dbExec, m *Manifest) error {
	if err := upsertBookTx(q, m); err != nil {
		return err
	}
	keep := make(map[string]bool, len(m.Chapters))
	for _, cm := range m.Chapters {
		keep[cm.ID] = true
	}
	rows, err := q.Query(`SELECT id FROM chapters WHERE book_id = ?`, m.ID)
	if err != nil {
		return err
	}
	var existing []string
	for rows.Next() {
		var cid string
		if err := rows.Scan(&cid); err != nil {
			_ = rows.Close()
			return err
		}
		existing = append(existing, cid)
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, cid := range existing {
		if !keep[cid] {
			if _, err := q.Exec(`DELETE FROM chapters WHERE book_id = ? AND id = ?`, m.ID, cid); err != nil {
				return err
			}
		}
	}
	for ord, cm := range m.Chapters {
		if err := updateChapterMetaTx(q, m.ID, ord, cm); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) saveChapter(id string, c ChapterContent) error {
	return saveChapterContentTx(s.db, id, c)
}
