package book

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

const dbTimeLayout = time.RFC3339Nano

// dbExec is satisfied by both *sql.DB and *sql.Tx.
type dbExec interface {
	Exec(query string, args ...any) (sql.Result, error)
	Query(query string, args ...any) (*sql.Rows, error)
	QueryRow(query string, args ...any) *sql.Row
}

// Undo snapshot kinds stored in undo_snapshots.kind.
const (
	undoKindBulkSplit   = "bulk_split"
	undoKindReflow      = "reflow"
	undoKindCursorSplit = "cursor_split"
)

type historyBackup struct {
	Versions    []Version `json:"versions,omitempty"`
	LastChanged string    `json:"lastChanged,omitempty"`
}

type bulkUndoSnapshot struct {
	Entries  []undoEntry               `json:"entries"`
	Chapters map[string]ChapterContent `json:"chapters"`
	History  map[string]historyBackup  `json:"history,omitempty"`
}

type reflowUndoSnapshot struct {
	Entries  []reflowEntry             `json:"entries"`
	Chapters map[string]ChapterContent `json:"chapters"`
}

type cursorUndoSnapshot struct {
	Undo    cursorUndo     `json:"undo"`
	Chapter ChapterContent `json:"chapter"`
	History historyBackup  `json:"history,omitempty"`
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func formatDBTime(t time.Time) string {
	return t.UTC().Format(dbTimeLayout)
}

func parseDBTime(raw string) time.Time {
	t, err := time.Parse(dbTimeLayout, raw)
	if err != nil {
		t, _ = time.Parse(time.RFC3339, raw)
	}
	return t
}

func marshalContributors(cs []Contributor) string {
	if len(cs) == 0 {
		return "[]"
	}
	b, _ := json.Marshal(cs)
	return string(b)
}

func unmarshalContributors(raw string) []Contributor {
	if raw == "" || raw == "[]" || raw == "null" {
		return nil
	}
	var cs []Contributor
	if json.Unmarshal([]byte(raw), &cs) != nil || len(cs) == 0 {
		return nil
	}
	return cs
}

func readManifestTx(q dbExec, id string) (Manifest, error) {
	if !ValidID(id) {
		return Manifest{}, fmt.Errorf("%w: bad book id", ErrNotFound)
	}
	var (
		m                         Manifest
		contributors, created, up string
	)
	err := q.QueryRow(`SELECT id, title, author, language, source_format, source_file_name,
		cover, contributors_json, credits, voice, speed, voice_name, series, series_index, created_at, updated_at
		FROM books WHERE id = ?`, id).Scan(
		&m.ID, &m.Title, &m.Author, &m.Language, &m.SourceFormat, &m.SourceFileName,
		&m.Cover, &contributors, &m.Credits, &m.Voice, &m.Speed, &m.VoiceName, &m.Series, &m.SeriesIndex, &created, &up,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Manifest{}, ErrNotFound
	}
	if err != nil {
		return Manifest{}, err
	}
	m.Contributors = unmarshalContributors(contributors)
	m.CreatedAt = parseDBTime(created)
	m.UpdatedAt = parseDBTime(up)

	rows, err := q.Query(`SELECT id, title, excluded, text_only, opening_pages, kind, edited
		FROM chapters WHERE book_id = ? ORDER BY ord`, id)
	if err != nil {
		return Manifest{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var (
			cm                       ChapterMeta
			excluded, textOnly, open int
			edited                   int
		)
		if err := rows.Scan(&cm.ID, &cm.Title, &excluded, &textOnly, &open, &cm.Kind, &edited); err != nil {
			return Manifest{}, err
		}
		cm.Excluded = excluded != 0
		cm.TextOnly = textOnly != 0
		cm.OpeningPages = open != 0
		cm.Edited = edited != 0
		m.Chapters = append(m.Chapters, cm)
	}
	if err := rows.Err(); err != nil {
		return Manifest{}, err
	}
	return m, nil
}

func upsertBookTx(q dbExec, m *Manifest) error {
	_, err := q.Exec(`INSERT INTO books (
		id, title, author, language, source_format, source_file_name,
		cover, contributors_json, credits, voice, speed, voice_name, series, series_index, created_at, updated_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT(id) DO UPDATE SET
		title = excluded.title,
		author = excluded.author,
		language = excluded.language,
		source_format = excluded.source_format,
		source_file_name = excluded.source_file_name,
		cover = excluded.cover,
		contributors_json = excluded.contributors_json,
		credits = excluded.credits,
		voice = excluded.voice,
		speed = excluded.speed,
		voice_name = excluded.voice_name,
		series = excluded.series,
		series_index = excluded.series_index,
		updated_at = excluded.updated_at`,
		m.ID, m.Title, m.Author, m.Language, m.SourceFormat, m.SourceFileName,
		m.Cover, marshalContributors(m.Contributors), m.Credits, m.Voice, m.Speed, m.VoiceName,
		m.Series, m.SeriesIndex,
		formatDBTime(m.CreatedAt), formatDBTime(m.UpdatedAt),
	)
	return err
}

func touchBookTx(q dbExec, id string, now time.Time) error {
	_, err := q.Exec(`UPDATE books SET updated_at = ? WHERE id = ?`, formatDBTime(now), id)
	return err
}

func upsertChapterTx(q dbExec, bookID string, ord int, cm ChapterMeta, c ChapterContent) error {
	reindex(c.Paragraphs)
	c.ID = cm.ID
	st := computeChapterStats(cm.Kind, c.Paragraphs)
	data, err := json.Marshal(c)
	if err != nil {
		return err
	}
	if _, err := q.Exec(`INSERT INTO chapters (
		book_id, id, ord, title, excluded, text_only, opening_pages, kind, edited,
		paragraph_count, character_count, long_paragraph_count, text_hash
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT(book_id, id) DO UPDATE SET
		ord = excluded.ord,
		title = excluded.title,
		excluded = excluded.excluded,
		text_only = excluded.text_only,
		opening_pages = excluded.opening_pages,
		kind = excluded.kind,
		edited = excluded.edited,
		paragraph_count = excluded.paragraph_count,
		character_count = excluded.character_count,
		long_paragraph_count = excluded.long_paragraph_count,
		text_hash = excluded.text_hash`,
		bookID, cm.ID, ord, cm.Title, boolToInt(cm.Excluded), boolToInt(cm.TextOnly), boolToInt(cm.OpeningPages),
		cm.Kind, boolToInt(cm.Edited), st.paragraphs, st.characters, st.long, st.textHash,
	); err != nil {
		return err
	}
	_, err = q.Exec(`INSERT INTO chapter_contents (book_id, chapter_id, content_json)
		VALUES (?, ?, ?)
		ON CONFLICT(book_id, chapter_id) DO UPDATE SET content_json = excluded.content_json`,
		bookID, cm.ID, string(data),
	)
	return err
}

func updateChapterMetaTx(q dbExec, bookID string, ord int, cm ChapterMeta) error {
	_, err := q.Exec(`UPDATE chapters SET
		ord = ?, title = ?, excluded = ?, text_only = ?, opening_pages = ?, kind = ?, edited = ?,
		long_paragraph_count = CASE WHEN ? = ? THEN 0 ELSE long_paragraph_count END
		WHERE book_id = ? AND id = ?`,
		ord, cm.Title, boolToInt(cm.Excluded), boolToInt(cm.TextOnly), boolToInt(cm.OpeningPages),
		cm.Kind, boolToInt(cm.Edited), cm.Kind, KindIntroduction, bookID, cm.ID,
	)
	return err
}

func readChapterContentTx(q dbExec, bookID, cid string) (ChapterContent, error) {
	if !ValidID(bookID) || !ValidID(cid) {
		return ChapterContent{}, ErrNotFound
	}
	var raw string
	err := q.QueryRow(`SELECT content_json FROM chapter_contents WHERE book_id = ? AND chapter_id = ?`, bookID, cid).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return ChapterContent{}, ErrNotFound
	}
	if err != nil {
		return ChapterContent{}, err
	}
	var c ChapterContent
	if err := json.Unmarshal([]byte(raw), &c); err != nil {
		return ChapterContent{}, err
	}
	c.ID = cid
	readMarks(c.Paragraphs)
	return c, nil
}

func saveChapterContentTx(q dbExec, bookID string, c ChapterContent) error {
	var kind string
	err := q.QueryRow(`SELECT kind FROM chapters WHERE book_id = ? AND id = ?`, bookID, c.ID).Scan(&kind)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	reindex(c.Paragraphs)
	st := computeChapterStats(kind, c.Paragraphs)
	data, err := json.Marshal(c)
	if err != nil {
		return err
	}
	if _, err := q.Exec(`UPDATE chapters SET
		paragraph_count = ?, character_count = ?, long_paragraph_count = ?, text_hash = ?
		WHERE book_id = ? AND id = ?`,
		st.paragraphs, st.characters, st.long, st.textHash, bookID, c.ID,
	); err != nil {
		return err
	}
	_, err = q.Exec(`INSERT INTO chapter_contents (book_id, chapter_id, content_json)
		VALUES (?, ?, ?)
		ON CONFLICT(book_id, chapter_id) DO UPDATE SET content_json = excluded.content_json`,
		bookID, c.ID, string(data),
	)
	return err
}

func saveUndoSnapshotTx(q dbExec, bookID, kind string, payload any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = q.Exec(`INSERT INTO undo_snapshots (book_id, kind, payload_json)
		VALUES (?, ?, ?)
		ON CONFLICT(book_id, kind) DO UPDATE SET payload_json = excluded.payload_json`,
		bookID, kind, string(data),
	)
	return err
}

func loadUndoSnapshotTx(q dbExec, bookID, kind string, out any) error {
	var raw string
	err := q.QueryRow(`SELECT payload_json FROM undo_snapshots WHERE book_id = ? AND kind = ?`, bookID, kind).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	return json.Unmarshal([]byte(raw), out)
}

func hasUndoSnapshot(db *sql.DB, bookID, kind string) bool {
	if !ValidID(bookID) {
		return false
	}
	var one int
	return db.QueryRow(`SELECT 1 FROM undo_snapshots WHERE book_id = ? AND kind = ?`, bookID, kind).Scan(&one) == nil
}

func deleteUndoSnapshotTx(q dbExec, bookID, kind string) error {
	_, err := q.Exec(`DELETE FROM undo_snapshots WHERE book_id = ? AND kind = ?`, bookID, kind)
	return err
}

func formatRecordHash(voice, lang string, speed float64, textHash, created string) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%s\x00%.6f\x00%s\x00%s", voice, lang, speed, textHash, created)))
	return hex.EncodeToString(sum[:])
}

func recordHashDB(q dbExec, bookID, cid string) (string, error) {
	var (
		voice, lang, textHash, created string
		speed                          float64
	)
	err := q.QueryRow(`SELECT voice, language, speed, text_hash, created_at
		FROM narration_records WHERE book_id = ? AND chapter_id = ?`, bookID, cid).
		Scan(&voice, &lang, &speed, &textHash, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return formatRecordHash(voice, lang, speed, textHash, created), nil
}
