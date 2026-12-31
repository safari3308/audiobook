package book

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"
)

// Versions of a Chapter are its title and text as they were before an editing session.
// They live in chapter_history / chapter_edit_sessions in studio.db.
const (
	historyDir  = "history"
	changedFile = "changed.json" // legacy file name kept for migration and backup format checks
	maxVersions = 10
	// sessionGap without a change ends an editing session.
	sessionGap = 10 * time.Minute
)

// Version is the title and text a Chapter had.
type Version struct {
	N          int         `json:"n"`
	Time       time.Time   `json:"time"`
	Title      string      `json:"title"`
	Paragraphs []Paragraph `json:"paragraphs"`
}

// VersionInfo names a Version in a list.
type VersionInfo struct {
	N     int       `json:"n"`
	Time  time.Time `json:"time"`
	Title string    `json:"title"`
}

func versionNumbersTx(q dbExec, bookID, cid string) ([]int, error) {
	rows, err := q.Query(`SELECT version_num FROM chapter_history WHERE book_id = ? AND chapter_id = ? ORDER BY version_num ASC`, bookID, cid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int
	for rows.Next() {
		var n int
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func readVersionTx(q dbExec, bookID, cid string, n int) (Version, error) {
	if !ValidID(bookID) || !ValidID(cid) || n < 1 {
		return Version{}, ErrNotFound
	}
	var (
		created, title, raw string
	)
	err := q.QueryRow(`SELECT created_at, title, content_json
		FROM chapter_history WHERE book_id = ? AND chapter_id = ? AND version_num = ?`,
		bookID, cid, n,
	).Scan(&created, &title, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return Version{}, ErrNotFound
	}
	if err != nil {
		return Version{}, err
	}
	var paras []Paragraph
	if err := json.Unmarshal([]byte(raw), &paras); err != nil {
		return Version{}, err
	}
	readMarks(paras)
	return Version{N: n, Time: parseDBTime(created), Title: title, Paragraphs: paras}, nil
}

func latestVersionTx(q dbExec, bookID, cid string) *Version {
	var n int
	err := q.QueryRow(`SELECT version_num FROM chapter_history
		WHERE book_id = ? AND chapter_id = ? ORDER BY version_num DESC LIMIT 1`, bookID, cid).Scan(&n)
	if err != nil {
		return nil
	}
	v, err := readVersionTx(q, bookID, cid, n)
	if err != nil {
		return nil
	}
	return &v
}

func addVersionTx(q dbExec, bookID, cid, title string, paras []Paragraph, now time.Time, spare ...int) error {
	if v := latestVersionTx(q, bookID, cid); v != nil && v.Title == title && slices.EqualFunc(v.Paragraphs, paras, sameParagraph) {
		return nil
	}
	numbers, err := versionNumbersTx(q, bookID, cid)
	if err != nil {
		return err
	}
	n := 1
	if len(numbers) > 0 {
		n = numbers[len(numbers)-1] + 1
	}
	raw, err := json.Marshal(paras)
	if err != nil {
		return err
	}
	if _, err := q.Exec(`INSERT INTO chapter_history (book_id, chapter_id, version_num, created_at, title, content_json)
		VALUES (?, ?, ?, ?, ?, ?)`,
		bookID, cid, n, formatDBTime(now), title, string(raw),
	); err != nil {
		return err
	}
	excess := len(numbers) + 1 - maxVersions
	for i := 0; excess > 0 && i < len(numbers); i++ {
		if slices.Contains(spare, numbers[i]) {
			continue
		}
		if _, err := q.Exec(`DELETE FROM chapter_history WHERE book_id = ? AND chapter_id = ? AND version_num = ?`,
			bookID, cid, numbers[i]); err != nil {
			return err
		}
		excess--
	}
	return nil
}

func keepBeforeChangeTx(q dbExec, bookID, cid, title string, paras []Paragraph, now time.Time, force bool) error {
	var lastRaw string
	err := q.QueryRow(`SELECT last_changed_at FROM chapter_edit_sessions WHERE book_id = ? AND chapter_id = ?`, bookID, cid).Scan(&lastRaw)
	var last time.Time
	if err == nil {
		last = parseDBTime(lastRaw)
	}
	if !force && !last.IsZero() && now.Sub(last) < sessionGap {
		return nil
	}
	return addVersionTx(q, bookID, cid, title, paras, now)
}

func markChangedTx(q dbExec, bookID, cid string, now time.Time) error {
	_, err := q.Exec(`INSERT INTO chapter_edit_sessions (book_id, chapter_id, last_changed_at)
		VALUES (?, ?, ?)
		ON CONFLICT(book_id, chapter_id) DO UPDATE SET last_changed_at = excluded.last_changed_at`,
		bookID, cid, formatDBTime(now),
	)
	return err
}

func dropHistoryTx(q dbExec, bookID, cid string) error {
	if _, err := q.Exec(`DELETE FROM chapter_history WHERE book_id = ? AND chapter_id = ?`, bookID, cid); err != nil {
		return err
	}
	_, err := q.Exec(`DELETE FROM chapter_edit_sessions WHERE book_id = ? AND chapter_id = ?`, bookID, cid)
	return err
}

func backupHistoryTx(q dbExec, bookID, cid string) (historyBackup, error) {
	var hb historyBackup
	rows, err := q.Query(`SELECT version_num, created_at, title, content_json
		FROM chapter_history WHERE book_id = ? AND chapter_id = ? ORDER BY version_num ASC`, bookID, cid)
	if err != nil {
		return hb, err
	}
	defer rows.Close()
	for rows.Next() {
		var (
			n                   int
			created, title, raw string
		)
		if err := rows.Scan(&n, &created, &title, &raw); err != nil {
			return hb, err
		}
		var paras []Paragraph
		if json.Unmarshal([]byte(raw), &paras) != nil {
			continue
		}
		hb.Versions = append(hb.Versions, Version{N: n, Time: parseDBTime(created), Title: title, Paragraphs: paras})
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return hb, err
	}
	_ = rows.Close()
	var last string
	if err := q.QueryRow(`SELECT last_changed_at FROM chapter_edit_sessions WHERE book_id = ? AND chapter_id = ?`, bookID, cid).Scan(&last); err == nil {
		hb.LastChanged = last
	}
	return hb, nil
}

func restoreHistoryTx(q dbExec, bookID, cid string, hb historyBackup) error {
	if err := dropHistoryTx(q, bookID, cid); err != nil {
		return err
	}
	for _, v := range hb.Versions {
		raw, err := json.Marshal(v.Paragraphs)
		if err != nil {
			return err
		}
		if _, err := q.Exec(`INSERT INTO chapter_history (book_id, chapter_id, version_num, created_at, title, content_json)
			VALUES (?, ?, ?, ?, ?, ?)`,
			bookID, cid, v.N, formatDBTime(v.Time), v.Title, string(raw),
		); err != nil {
			return err
		}
	}
	if hb.LastChanged != "" {
		if _, err := q.Exec(`INSERT INTO chapter_edit_sessions (book_id, chapter_id, last_changed_at)
			VALUES (?, ?, ?)`, bookID, cid, hb.LastChanged); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) addVersion(id, cid, title string, paras []Paragraph, spare ...int) error {
	return addVersionTx(s.db, id, cid, title, paras, s.now().UTC(), spare...)
}

func (s *Store) dropHistory(id, cid string) {
	_ = dropHistoryTx(s.db, id, cid)
}

// Versions lists the kept Versions of a Chapter, newest first.
func (s *Store) Versions(id, cid string) ([]VersionInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, _, err := s.locate(id, cid); err != nil {
		return nil, err
	}
	rows, err := s.db.Query(`SELECT version_num, created_at, title
		FROM chapter_history WHERE book_id = ? AND chapter_id = ? ORDER BY version_num DESC`, id, cid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []VersionInfo{}
	for rows.Next() {
		var (
			vi      VersionInfo
			created string
		)
		if err := rows.Scan(&vi.N, &created, &vi.Title); err != nil {
			return nil, err
		}
		vi.Time = parseDBTime(created)
		out = append(out, vi)
	}
	return out, rows.Err()
}

// Version returns one kept Version.
func (s *Store) Version(id, cid string, n int) (Version, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, _, err := s.locate(id, cid); err != nil {
		return Version{}, err
	}
	return readVersionTx(s.db, id, cid, n)
}

// KeepVersion keeps a text the author typed and then gave up for another one, so it is not lost.
func (s *Store) KeepVersion(id, cid string, save TextSave) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, idx, err := s.locate(id, cid)
	if err != nil {
		return err
	}
	old, err := s.readChapter(id, cid)
	if err != nil {
		return err
	}
	title, typed, err := titleAndText(m.Chapters[idx].Title, old.Paragraphs, save)
	if err != nil {
		return err
	}
	paras := matchParagraphs(old.Paragraphs, typed, m.Language, nil)
	if !hasText(paras) {
		return fmt.Errorf("%w: there is no text to keep", ErrInvalid)
	}
	reindex(paras)
	return addVersionTx(s.db, id, cid, title, paras, s.now().UTC())
}

// Restore puts a Version back, after keeping the present title and text as a Version, so that it can be taken
// back. base is the version of the text the author saw; when it changed meanwhile it answers ErrConflict.
func (s *Store) Restore(id, cid string, n int, base string) (OpenChapter, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return OpenChapter{}, err
	}
	defer func() { _ = tx.Rollback() }()

	s.manifestReads.Add(1)
	m, err := readManifestTx(tx, id)
	if err != nil {
		return OpenChapter{}, err
	}
	idx := slices.IndexFunc(m.Chapters, func(cm ChapterMeta) bool { return cm.ID == cid })
	if idx < 0 {
		return OpenChapter{}, ErrNotFound
	}
	s.chapterContentReads.Add(1)
	old, err := readChapterContentTx(tx, id, cid)
	if err != nil {
		return OpenChapter{}, err
	}
	cm := m.Chapters[idx]
	v, err := readVersionTx(tx, id, cid, n)
	if err != nil {
		return OpenChapter{}, err
	}
	current := chapterVersion(cm.Title, old.Paragraphs)
	if overwrites(current, base, chapterVersion(v.Title, v.Paragraphs)) {
		return opened(cm, old.Paragraphs), fmt.Errorf("%w: the chapter was changed elsewhere", ErrConflict)
	}
	if v.Title == cm.Title && slices.EqualFunc(v.Paragraphs, old.Paragraphs, sameParagraph) {
		return opened(cm, old.Paragraphs), nil
	}
	now := s.now().UTC()
	// The Version being put back stays in the list, also when it is the oldest one.
	if err := addVersionTx(tx, id, cid, cm.Title, old.Paragraphs, now, n); err != nil {
		return OpenChapter{}, err
	}
	edited := cm.Kind == KindIntroduction && differsFromDetails(m, cid, chapterVersion(v.Title, v.Paragraphs))
	if err := saveChapterContentTx(tx, id, ChapterContent{ID: cid, Paragraphs: v.Paragraphs}); err != nil {
		return OpenChapter{}, err
	}
	if unmark := cm.Kind == KindIntroduction && !edited && m.Chapters[idx].Edited; unmark || m.Chapters[idx].Title != v.Title || (edited && !cm.Edited) {
		m.Chapters[idx].Title = v.Title
		m.Chapters[idx].Edited = edited
		m.UpdatedAt = now
		if err := saveManifestTx(tx, &m); err != nil {
			return OpenChapter{}, err
		}
	}
	if err := markChangedTx(tx, id, cid, now); err != nil {
		return OpenChapter{}, err
	}
	if err := tx.Commit(); err != nil {
		return OpenChapter{}, err
	}
	return opened(m.Chapters[idx], v.Paragraphs), nil
}
