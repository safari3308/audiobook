package narrate

import (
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

// PartInfo describes one Part file of a chapter.
type PartInfo struct {
	Index           int     `json:"index"`
	File            string  `json:"file"`
	DurationSeconds float64 `json:"durationSeconds"`
	FirstSentence   string  `json:"firstSentence"`
	LastSentence    string  `json:"lastSentence"`
	Size            int64   `json:"size"`
}

// Record is the narration result of one chapter (`audio/<chapter-id>.json`).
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

// Timing is the content of a timing file.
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

// LoadRecord reads a chapter's narration record; a missing record is (nil, nil).
func LoadRecord(bookDir, chapterID string) (*Record, error) {
	data, err := os.ReadFile(filepath.Join(bookDir, "audio", chapterID+".json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return ParseRecord(chapterID, data)
}

// LoadTimingData reads the raw JSON bytes of a Part timing file; a missing file is (nil, nil).
func LoadTimingData(bookDir, chapterID string, index int) ([]byte, error) {
	data, err := os.ReadFile(filepath.Join(bookDir, "timing", timingFile(chapterID, index)))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return data, nil
}

// LoadTiming reads and parses a Part timing file; a missing file is (nil, nil).
func LoadTiming(bookDir, chapterID string, index int) (*Timing, error) {
	data, err := LoadTimingData(bookDir, chapterID, index)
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

func timingFile(chapterID string, index int) string {
	return fmt.Sprintf("%s-%02d.json", chapterID, index)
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

// removeOldParts deletes Part and timing files of a chapter that the new record no longer lists.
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
