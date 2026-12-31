package book

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

type legacyPartInfo struct {
	Index           int     `json:"index"`
	File            string  `json:"file"`
	DurationSeconds float64 `json:"durationSeconds"`
	FirstSentence   string  `json:"firstSentence"`
	LastSentence    string  `json:"lastSentence"`
	Size            int64   `json:"size"`
}

type legacyRecord struct {
	Voice     string           `json:"voice"`
	Language  string           `json:"language"`
	Speed     float64          `json:"speed"`
	TextHash  string           `json:"textHash"`
	CreatedAt time.Time        `json:"createdAt"`
	Parts     []legacyPartInfo `json:"parts"`
}

func (r legacyRecord) validFiles(chapterID string) bool {
	for _, p := range r.Parts {
		n, ok := strings.CutPrefix(p.File, chapterID+"-")
		number, isAudio := strings.CutSuffix(n, ".m4a")
		if !ok || !isAudio || number == "" || strings.Trim(number, "0123456789") != "" {
			return false
		}
	}
	return true
}

type legacyCounts struct {
	chapters       int
	contents       int
	history        int
	editSessions   int
	undoSnapshots  int
	narrationRecs  int
	narrationParts int
}

// MigrateLegacy imports legacy filesystem Book packages (<dir>/<id>/book.json) into studio.db inside one
// transaction per Book, verifies post-commit row counts, and only then deletes legacy JSON files/folders.
// Binary media (cover.*, audio/*.m4a, cache/tts/) and publish.json are always preserved.
// Safe to re-run after a crash at any point.
func (s *Store) MigrateLegacy(ctx context.Context) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	entries, err := os.ReadDir(s.dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return 0, nil
		}
		return 0, err
	}

	migrated := 0
	for _, e := range entries {
		if err := ctx.Err(); err != nil {
			return migrated, err
		}
		id := e.Name()
		if !e.IsDir() || !ValidID(id) {
			continue
		}
		bookDir := filepath.Join(s.dir, id)
		info, err := os.Lstat(filepath.Join(bookDir, manifest))
		if errors.Is(err, os.ErrNotExist) || err != nil || !info.Mode().IsRegular() {
			continue
		}
		didMigrate, err := s.migrateLegacyBook(id, bookDir)
		if err != nil {
			return migrated, fmt.Errorf("migrate legacy book %s: %w", id, err)
		}
		if didMigrate {
			migrated++
		}
	}
	return migrated, nil
}

func (s *Store) migrateLegacyBook(id, bookDir string) (bool, error) {
	var exists int
	err := s.db.QueryRow(`SELECT 1 FROM books WHERE id = ?`, id).Scan(&exists)
	if err == nil {
		// Crash recovery: book already committed to studio.db before legacy JSON cleanup finished.
		// Verify existing DB rows are consistent before removing leftover legacy JSON files.
		if err := verifyExistingBook(s.db, id); err != nil {
			return false, err
		}
		return false, removeLegacyJSON(bookDir)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}

	rawManifest, err := os.ReadFile(filepath.Join(bookDir, manifest))
	if err != nil {
		return false, fmt.Errorf("read book.json: %w", err)
	}
	var m Manifest
	if err := json.Unmarshal(rawManifest, &m); err != nil {
		return false, fmt.Errorf("parse book.json: %w", err)
	}
	m.ID = id
	if m.CreatedAt.IsZero() {
		m.CreatedAt = s.now().UTC()
	}
	if m.UpdatedAt.IsZero() {
		m.UpdatedAt = m.CreatedAt
	}
	if len(m.Chapters) == 0 {
		return false, fmt.Errorf("book.json has no chapters")
	}

	chapterSet := make(map[string]bool, len(m.Chapters))
	contents := make([]ChapterContent, len(m.Chapters))
	for i, cm := range m.Chapters {
		if !ValidID(cm.ID) || chapterSet[cm.ID] {
			return false, fmt.Errorf("invalid or duplicate chapter id %q", cm.ID)
		}
		chapterSet[cm.ID] = true
		raw, err := os.ReadFile(filepath.Join(bookDir, chapters, cm.ID+".json"))
		if err != nil {
			return false, fmt.Errorf("read chapter %s: %w", cm.ID, err)
		}
		var c ChapterContent
		if err := json.Unmarshal(raw, &c); err != nil {
			return false, fmt.Errorf("parse chapter %s: %w", cm.ID, err)
		}
		c.ID = cm.ID
		readMarks(c.Paragraphs)
		contents[i] = c
	}

	var want legacyCounts
	want.chapters = len(m.Chapters)
	want.contents = len(m.Chapters)

	histories := map[string]historyBackup{}
	for _, cm := range m.Chapters {
		hb := loadLegacyHistory(filepath.Join(bookDir, historyDir, cm.ID))
		if len(hb.Versions) > 0 || hb.LastChanged != "" {
			histories[cm.ID] = hb
			want.history += len(hb.Versions)
			if hb.LastChanged != "" {
				want.editSessions++
			}
		}
	}

	bulkSnap := loadLegacyBulkUndo(bookDir)
	reflowSnap := loadLegacyReflowUndo(bookDir)
	cursorSnap := loadLegacyCursorUndo(bookDir)

	type recEntry struct {
		cid     string
		rec     legacyRecord
		timings map[int]string
		rawHash string
		dbHash  string
	}
	var recs []recEntry
	recByChapter := map[string]recEntry{}
	audioEntries, _ := os.ReadDir(filepath.Join(bookDir, "audio"))
	for _, ae := range audioEntries {
		name := ae.Name()
		cid, ok := strings.CutSuffix(name, ".json")
		if !ok || !ValidID(cid) || !chapterSet[cid] {
			continue
		}
		rawRec, err := os.ReadFile(filepath.Join(bookDir, "audio", name))
		if err != nil {
			continue
		}
		var r legacyRecord
		if json.Unmarshal(rawRec, &r) != nil || !r.validFiles(cid) {
			continue
		}
		timings := make(map[int]string, len(r.Parts))
		for _, p := range r.Parts {
			tf := fmt.Sprintf("%s-%02d.json", cid, p.Index)
			if tdata, err := os.ReadFile(filepath.Join(bookDir, "timing", tf)); err == nil {
				timings[p.Index] = string(tdata)
			}
		}
		rawSum := sha256.Sum256(rawRec)
		entry := recEntry{
			cid:     cid,
			rec:     r,
			timings: timings,
			rawHash: hex.EncodeToString(rawSum[:]),
			dbHash:  formatRecordHash(r.Voice, r.Language, r.Speed, r.TextHash, formatDBTime(r.CreatedAt)),
		}
		recs = append(recs, entry)
		recByChapter[cid] = entry
		want.narrationRecs++
		want.narrationParts += len(r.Parts)
	}
	// Translate legacy raw-file SHA-256 hashes in reflow undo snapshots to recordHashDB digests.
	if reflowSnap != nil {
		for i := range reflowSnap.Entries {
			e := &reflowSnap.Entries[i]
			if e.Audio == "" {
				continue
			}
			if rec, ok := recByChapter[e.Chapter]; ok && rec.rawHash == e.Audio {
				e.Audio = rec.dbHash
			}
		}
	}

	tx, err := s.db.Begin()
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()

	if err := upsertBookTx(tx, &m); err != nil {
		return false, err
	}
	for i, cm := range m.Chapters {
		if err := upsertChapterTx(tx, id, i, cm, contents[i]); err != nil {
			return false, err
		}
	}
	for cid, hb := range histories {
		if err := restoreHistoryTx(tx, id, cid, hb); err != nil {
			return false, err
		}
	}
	if bulkSnap != nil {
		if err := saveUndoSnapshotTx(tx, id, undoKindBulkSplit, bulkSnap); err != nil {
			return false, err
		}
		want.undoSnapshots++
	}
	if reflowSnap != nil {
		if err := saveUndoSnapshotTx(tx, id, undoKindReflow, reflowSnap); err != nil {
			return false, err
		}
		want.undoSnapshots++
	}
	if cursorSnap != nil {
		if err := saveUndoSnapshotTx(tx, id, undoKindCursorSplit, cursorSnap); err != nil {
			return false, err
		}
		want.undoSnapshots++
	}
	for _, entry := range recs {
		if _, err := tx.Exec(`INSERT INTO narration_records (book_id, chapter_id, voice, language, speed, text_hash, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)`,
			id, entry.cid, entry.rec.Voice, entry.rec.Language, entry.rec.Speed, entry.rec.TextHash, formatDBTime(entry.rec.CreatedAt),
		); err != nil {
			return false, err
		}
		for _, p := range entry.rec.Parts {
			if _, err := tx.Exec(`INSERT INTO narration_parts (
				book_id, chapter_id, part_index, file, duration_seconds, first_sentence, last_sentence, size, timing_json
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				id, entry.cid, p.Index, p.File, p.DurationSeconds, p.FirstSentence, p.LastSentence, p.Size, entry.timings[p.Index],
			); err != nil {
				return false, err
			}
		}
	}

	if err := tx.Commit(); err != nil {
		return false, err
	}

	// Post-commit verification: confirm row counts before deleting any legacy file.
	if err := verifyMigratedCounts(s.db, id, want); err != nil {
		return false, err
	}
	if err := removeLegacyJSON(bookDir); err != nil {
		return true, fmt.Errorf("cleanup legacy files: %w", err)
	}
	return true, nil
}

func verifyExistingBook(db *sql.DB, id string) error {
	var chCount, contentCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM chapters WHERE book_id = ?`, id).Scan(&chCount); err != nil {
		return err
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM chapter_contents WHERE book_id = ?`, id).Scan(&contentCount); err != nil {
		return err
	}
	if chCount == 0 || chCount != contentCount {
		return fmt.Errorf("existing db book %s is inconsistent (chapters=%d, contents=%d)", id, chCount, contentCount)
	}
	return nil
}

func verifyMigratedCounts(db *sql.DB, id string, want legacyCounts) error {
	checks := []struct {
		table string
		want  int
	}{
		{"chapters", want.chapters},
		{"chapter_contents", want.contents},
		{"chapter_history", want.history},
		{"chapter_edit_sessions", want.editSessions},
		{"undo_snapshots", want.undoSnapshots},
		{"narration_records", want.narrationRecs},
		{"narration_parts", want.narrationParts},
	}
	for _, c := range checks {
		var got int
		if err := db.QueryRow(`SELECT COUNT(*) FROM `+c.table+` WHERE book_id = ?`, id).Scan(&got); err != nil {
			return fmt.Errorf("verify %s: %w", c.table, err)
		}
		if got != c.want {
			return fmt.Errorf("verify %s: got %d rows, want %d", c.table, got, c.want)
		}
	}
	return nil
}

func loadLegacyHistory(dir string) historyBackup {
	var hb historyBackup
	entries, err := os.ReadDir(dir)
	if err != nil {
		return hb
	}
	var nums []int
	for _, e := range entries {
		if e.Name() == changedFile {
			if raw, err := os.ReadFile(filepath.Join(dir, changedFile)); err == nil {
				var t time.Time
				if json.Unmarshal(raw, &t) == nil && !t.IsZero() {
					hb.LastChanged = formatDBTime(t)
				}
			}
			continue
		}
		name, ok := strings.CutSuffix(e.Name(), ".json")
		if n, err := strconv.Atoi(name); ok && err == nil && n > 0 {
			nums = append(nums, n)
		}
	}
	slices.Sort(nums)
	for _, n := range nums {
		raw, err := os.ReadFile(filepath.Join(dir, fmt.Sprintf("%06d.json", n)))
		if err != nil {
			continue
		}
		var v Version
		if json.Unmarshal(raw, &v) != nil {
			continue
		}
		v.N = n
		readMarks(v.Paragraphs)
		hb.Versions = append(hb.Versions, v)
	}
	return hb
}

func loadLegacyBulkUndo(bookDir string) *bulkUndoSnapshot {
	raw, err := os.ReadFile(filepath.Join(bookDir, undoDir, undoPlan))
	if err != nil {
		return nil
	}
	var entries []undoEntry
	if json.Unmarshal(raw, &entries) != nil || len(entries) == 0 {
		return nil
	}
	snap := &bulkUndoSnapshot{
		Entries:  entries,
		Chapters: make(map[string]ChapterContent, len(entries)),
		History:  map[string]historyBackup{},
	}
	for _, e := range entries {
		if !ValidID(e.Chapter) {
			return nil
		}
		cdata, err := os.ReadFile(filepath.Join(bookDir, undoDir, chapters, e.Chapter+".json"))
		if err != nil {
			return nil
		}
		var c ChapterContent
		if json.Unmarshal(cdata, &c) != nil {
			return nil
		}
		c.ID = e.Chapter
		readMarks(c.Paragraphs)
		snap.Chapters[e.Chapter] = c
		hb := loadLegacyHistory(filepath.Join(bookDir, undoDir, historyDir, e.Chapter))
		if len(hb.Versions) > 0 || hb.LastChanged != "" {
			snap.History[e.Chapter] = hb
		}
	}
	return snap
}

func loadLegacyReflowUndo(bookDir string) *reflowUndoSnapshot {
	raw, err := os.ReadFile(filepath.Join(bookDir, reflowDir, reflowPlan))
	if err != nil {
		return nil
	}
	var entries []reflowEntry
	if json.Unmarshal(raw, &entries) != nil || len(entries) == 0 {
		return nil
	}
	snap := &reflowUndoSnapshot{
		Entries:  entries,
		Chapters: make(map[string]ChapterContent, len(entries)),
	}
	for _, e := range entries {
		if !ValidID(e.Chapter) {
			return nil
		}
		cdata, err := os.ReadFile(filepath.Join(bookDir, reflowDir, chapters, e.Chapter+".json"))
		if err != nil {
			return nil
		}
		var c ChapterContent
		if json.Unmarshal(cdata, &c) != nil {
			return nil
		}
		c.ID = e.Chapter
		readMarks(c.Paragraphs)
		snap.Chapters[e.Chapter] = c
	}
	return snap
}

func loadLegacyCursorUndo(bookDir string) *cursorUndoSnapshot {
	raw, err := os.ReadFile(filepath.Join(bookDir, cursorUndoDir, cursorUndoFile))
	if err != nil {
		return nil
	}
	var u cursorUndo
	if json.Unmarshal(raw, &u) != nil || !ValidID(u.Chapter) || !ValidID(u.Created) {
		return nil
	}
	cdata, err := os.ReadFile(filepath.Join(bookDir, cursorUndoDir, cursorUndoFirst))
	if err != nil {
		return nil
	}
	var c ChapterContent
	if json.Unmarshal(cdata, &c) != nil {
		return nil
	}
	c.ID = u.Chapter
	readMarks(c.Paragraphs)
	hb := loadLegacyHistory(filepath.Join(bookDir, cursorUndoDir, historyDir))
	return &cursorUndoSnapshot{Undo: u, Chapter: c, History: hb}
}

// removeLegacyJSON deletes legacy JSON metadata/text/history/undo/timing files while preserving
// cover.*, audio/*.m4a, cache/tts/, and publish.json.
func removeLegacyJSON(bookDir string) error {
	for _, sub := range []string{
		chapters,
		historyDir,
		undoDir,
		undoDir + ".tmp",
		cursorUndoDir,
		cursorUndoDir + ".tmp",
		reflowDir,
		reflowPrevious,
		reflowDir + ".tmp",
		"timing",
	} {
		if err := os.RemoveAll(filepath.Join(bookDir, sub)); err != nil {
			return err
		}
	}
	// Remove audio/*.json while keeping all audio/*.m4a files.
	audioDir := filepath.Join(bookDir, "audio")
	entries, err := os.ReadDir(audioDir)
	if err == nil {
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") {
				if err := os.Remove(filepath.Join(audioDir, e.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
					return err
				}
			}
		}
	}
	if err := os.Remove(filepath.Join(bookDir, manifest)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
