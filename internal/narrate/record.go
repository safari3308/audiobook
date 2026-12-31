package narrate

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/safari3308/audiobook/internal/book"
)

const recordTimeLayout = time.RFC3339Nano

// PartInfo describes one Part file of a chapter.
type PartInfo struct {
	Index           int     `json:"index"`
	File            string  `json:"file"`
	DurationSeconds float64 `json:"durationSeconds"`
	FirstSentence   string  `json:"firstSentence"`
	LastSentence    string  `json:"lastSentence"`
	Size            int64   `json:"size"`
}

// Record is the narration result of one chapter stored in narration_records / narration_parts.
type Record struct {
	Voice     string     `json:"voice"`
	Language  string     `json:"language"`
	Speed     float64    `json:"speed"`
	TextHash  string     `json:"textHash"`
	CreatedAt time.Time  `json:"createdAt"`
	Parts     []PartInfo `json:"parts"`
}

// TotalSeconds sums the Part durations.
func (r Record) TotalSeconds() float64 {
	var t float64
	for _, p := range r.Parts {
		t += p.DurationSeconds
	}
	return t
}

// Version changes every time the chapter is narrated. Players put it in the audio URL so they never reuse
// the audio of an earlier narration.
func (r Record) Version() string {
	return strconv.FormatInt(r.CreatedAt.UnixMicro(), 36)
}

// Timing is the content of a Part timing JSON document.
type Timing struct {
	Part            int            `json:"part"`
	DurationSeconds float64        `json:"durationSeconds"`
	Sentences       []SentenceTime `json:"sentences"`
}

// TextHash identifies the narrated text of a chapter by its sentence ids (which hash the text).
func TextHash(paragraphs []book.Paragraph) string {
	return book.TextHash(paragraphs)
}

// Chapter states reported to the UI.
const (
	StateNone  = "none"
	StateReady = "ready"
	StateStale = "stale"
)

func parseRecordTime(raw string) time.Time {
	t, err := time.Parse(recordTimeLayout, raw)
	if err != nil {
		t, _ = time.Parse(time.RFC3339, raw)
	}
	return t
}

// LoadRecord reads a chapter's narration record from studio.db; a missing record is (nil, nil).
func LoadRecord(db *sql.DB, bookID, chapterID string) (*Record, error) {
	if db == nil || !book.ValidID(bookID) || !book.ValidID(chapterID) {
		return nil, nil
	}
	var (
		r       Record
		created string
	)
	err := db.QueryRow(`SELECT voice, language, speed, text_hash, created_at
		FROM narration_records WHERE book_id = ? AND chapter_id = ?`, bookID, chapterID).
		Scan(&r.Voice, &r.Language, &r.Speed, &r.TextHash, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	r.CreatedAt = parseRecordTime(created)

	rows, err := db.Query(`SELECT part_index, file, duration_seconds, first_sentence, last_sentence, size
		FROM narration_parts WHERE book_id = ? AND chapter_id = ? ORDER BY part_index`, bookID, chapterID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var p PartInfo
		if err := rows.Scan(&p.Index, &p.File, &p.DurationSeconds, &p.FirstSentence, &p.LastSentence, &p.Size); err != nil {
			return nil, err
		}
		r.Parts = append(r.Parts, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := r.checkFiles(chapterID); err != nil {
		return nil, fmt.Errorf("read narration record: %w", err)
	}
	return &r, nil
}

// SaveRecord replaces a chapter's narration record and all Part timings in studio.db inside one transaction.
func SaveRecord(db *sql.DB, bookID, chapterID string, rec Record, timings map[int][]byte) error {
	if err := rec.checkFiles(chapterID); err != nil {
		return fmt.Errorf("save narration record: %w", err)
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.Exec(`DELETE FROM narration_records WHERE book_id = ? AND chapter_id = ?`, bookID, chapterID); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO narration_records (book_id, chapter_id, voice, language, speed, text_hash, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		bookID, chapterID, rec.Voice, rec.Language, rec.Speed, rec.TextHash, rec.CreatedAt.UTC().Format(recordTimeLayout),
	); err != nil {
		return err
	}
	for _, p := range rec.Parts {
		if _, err := tx.Exec(`INSERT INTO narration_parts (
			book_id, chapter_id, part_index, file, duration_seconds, first_sentence, last_sentence, size, timing_json
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			bookID, chapterID, p.Index, p.File, p.DurationSeconds, p.FirstSentence, p.LastSentence, p.Size, string(timings[p.Index]),
		); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// DeleteRecord removes one chapter's narration record (cascading to narration_parts).
func DeleteRecord(db *sql.DB, bookID, chapterID string) error {
	_, err := db.Exec(`DELETE FROM narration_records WHERE book_id = ? AND chapter_id = ?`, bookID, chapterID)
	return err
}

// DeleteBookRecords removes all narration records for a book (cascading to narration_parts).
func DeleteBookRecords(db *sql.DB, bookID string) error {
	_, err := db.Exec(`DELETE FROM narration_records WHERE book_id = ?`, bookID)
	return err
}

// LoadTimingData reads the raw JSON bytes of a Part timing entry from studio.db; a missing entry is (nil, nil).
func LoadTimingData(db *sql.DB, bookID, chapterID string, index int) ([]byte, error) {
	if db == nil || !book.ValidID(bookID) || !book.ValidID(chapterID) || index < 1 {
		return nil, nil
	}
	var raw string
	err := db.QueryRow(`SELECT timing_json FROM narration_parts
		WHERE book_id = ? AND chapter_id = ? AND part_index = ?`, bookID, chapterID, index).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) || raw == "" {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return []byte(raw), nil
}

// LoadTiming reads and parses a Part timing entry from studio.db; a missing entry is (nil, nil).
func LoadTiming(db *sql.DB, bookID, chapterID string, index int) (*Timing, error) {
	data, err := LoadTimingData(db, bookID, chapterID, index)
	if err != nil || data == nil {
		return nil, err
	}
	var t Timing
	if err := json.Unmarshal(data, &t); err != nil {
		return nil, fmt.Errorf("read timing: %w", err)
	}
	return &t, nil
}

// ParseRecord reads the content of a chapter's narration record.
func ParseRecord(chapterID string, data []byte) (*Record, error) {
	var r Record
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, fmt.Errorf("read narration record: %w", err)
	}
	if err := r.checkFiles(chapterID); err != nil {
		return nil, fmt.Errorf("read narration record: %w", err)
	}
	return &r, nil
}

// checkFiles refuses Parts whose file is not named as a Part of the chapter: the name is joined to a path.
func (r Record) checkFiles(chapterID string) error {
	for _, p := range r.Parts {
		n, ok := strings.CutPrefix(p.File, chapterID+"-")
		if number, isAudio := strings.CutSuffix(n, ".m4a"); !ok || !isAudio || number == "" || strings.Trim(number, "0123456789") != "" {
			return errors.New("a Part has a file name that is not one of this chapter")
		}
	}
	return nil
}

// CheckRecord checks the narration record of a chapter in a Book that comes from outside, as from a Backup.
// One that cannot be parsed passes: Studio cannot take a name from it either.
func CheckRecord(chapterID string, data []byte) error {
	var r Record
	if json.Unmarshal(data, &r) != nil {
		return nil
	}
	return r.checkFiles(chapterID)
}

// StateOf compares a record with the current voice, speed and chapter text.
func StateOf(r *Record, voice string, speed float64, paragraphs []book.Paragraph) string {
	switch {
	case r == nil || len(r.Parts) == 0:
		return StateNone
	case r.Voice != voice || r.Speed != speed || r.TextHash != TextHash(paragraphs):
		return StateStale
	default:
		return StateReady
	}
}

func partFile(chapterID string, index int) string {
	return fmt.Sprintf("%s-%02d.m4a", chapterID, index)
}

// PartPath returns the path of a Part file after checking the chapter id and index.
func PartPath(bookDir, chapterID string, index int) (string, error) {
	if !book.ValidID(chapterID) || index < 1 || index > 999 {
		return "", book.ErrNotFound
	}
	p := filepath.Join(bookDir, "audio", partFile(chapterID, index))
	if _, err := os.Stat(p); err != nil {
		return "", book.ErrNotFound
	}
	return p, nil
}

func writeFileAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".write-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	fail := func(err error) error {
		_ = tmp.Close()
		_ = os.Remove(name)
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		return fail(err)
	}
	if err := tmp.Chmod(0o600); err != nil {
		return fail(err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(name)
		return err
	}
	if err := os.Rename(name, path); err != nil {
		_ = os.Remove(name)
		return err
	}
	return nil
}

// removeOldParts deletes Part audio files (and any leftover legacy timing files) of a chapter
// that the new record no longer lists.
func removeOldParts(bookDir, chapterID string, keep map[string]bool) {
	for _, dir := range []string{"audio", "timing"} {
		entries, _ := os.ReadDir(filepath.Join(bookDir, dir))
		for _, e := range entries {
			n := e.Name()
			if strings.HasPrefix(n, chapterID+"-") && !keep[n] {
				_ = os.Remove(filepath.Join(bookDir, dir, n))
			}
		}
	}
}
