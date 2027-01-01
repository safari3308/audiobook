package book

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"github.com/safari3308/audiobook/internal/text"
)

// MaxDictWordRunes bounds a single Book Dictionary or Studio Dictionary entry.
const MaxDictWordRunes = 100

// BookDictionary holds a Book's custom accepted words and its allowEnglish setting.
// It is kept in studio.db (and Backup/Restore v2), never in published Book packages.
type BookDictionary struct {
	AllowEnglish bool     `json:"allowEnglish"`
	Words        []string `json:"words"`
}

// SpellReplacement describes one accepted replacement inside a Chapter paragraph.
// Start and End are UTF-16 code unit offsets within the paragraph text.
type SpellReplacement struct {
	ParagraphIndex int    `json:"paragraphIndex"`
	Start          int    `json:"start"`
	End            int    `json:"end"`
	Original       string `json:"original"`
	Replacement    string `json:"replacement"`
}

func cleanDictWord(word string) (string, error) {
	w := strings.ToLower(norm.NFC.String(strings.Join(strings.Fields(word), " ")))
	if w == "" {
		return "", fmt.Errorf("%w: dictionary word is required", ErrInvalid)
	}
	if utf8.RuneCountInString(w) > MaxDictWordRunes {
		return "", fmt.Errorf("%w: dictionary word must be at most %d characters", ErrInvalid, MaxDictWordRunes)
	}
	return w, nil
}

func (s *Store) ensureBookExistsTx(q dbExec, id string) (bool, error) {
	if !ValidID(id) {
		return false, fmt.Errorf("%w: bad book id", ErrNotFound)
	}
	var allow int
	err := q.QueryRow(`SELECT allow_english FROM books WHERE id = ?`, id).Scan(&allow)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrNotFound
	}
	if err != nil {
		return false, err
	}
	return allow != 0, nil
}

func listBookDictWordsTx(q dbExec, bookID string) ([]string, error) {
	rows, err := q.Query(`SELECT word FROM book_dictionary WHERE book_id = ? ORDER BY word ASC`, bookID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var w string
		if err := rows.Scan(&w); err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

// BookDictionary returns a Book's allowEnglish setting and custom accepted words.
func (s *Store) BookDictionary(bookID string) (BookDictionary, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	allow, err := s.ensureBookExistsTx(s.db, bookID)
	if err != nil {
		return BookDictionary{}, err
	}
	words, err := listBookDictWordsTx(s.db, bookID)
	if err != nil {
		return BookDictionary{}, err
	}
	return BookDictionary{AllowEnglish: allow, Words: words}, nil
}

// SetAllowEnglish toggles whether Spell Check accepts English words in a Vietnamese Book.
func (s *Store) SetAllowEnglish(bookID string, allow bool) (BookDictionary, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.ensureBookExistsTx(s.db, bookID); err != nil {
		return BookDictionary{}, err
	}
	if _, err := s.db.Exec(`UPDATE books SET allow_english = ?, updated_at = ? WHERE id = ?`,
		boolToInt(allow), formatDBTime(s.now().UTC()), bookID); err != nil {
		return BookDictionary{}, err
	}
	words, err := listBookDictWordsTx(s.db, bookID)
	if err != nil {
		return BookDictionary{}, err
	}
	return BookDictionary{AllowEnglish: allow, Words: words}, nil
}

// AddBookDictionaryWord adds a word to a Book's custom dictionary (idempotent).
func (s *Store) AddBookDictionaryWord(bookID, word string) (BookDictionary, error) {
	cleaned, err := cleanDictWord(word)
	if err != nil {
		return BookDictionary{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	allow, err := s.ensureBookExistsTx(s.db, bookID)
	if err != nil {
		return BookDictionary{}, err
	}
	now := formatDBTime(s.now().UTC())
	if _, err := s.db.Exec(`INSERT INTO book_dictionary (book_id, word, created_at) VALUES (?, ?, ?)
		ON CONFLICT(book_id, word) DO NOTHING`, bookID, cleaned, now); err != nil {
		return BookDictionary{}, err
	}
	if err := touchBookTx(s.db, bookID, s.now().UTC()); err != nil {
		return BookDictionary{}, err
	}
	words, err := listBookDictWordsTx(s.db, bookID)
	if err != nil {
		return BookDictionary{}, err
	}
	return BookDictionary{AllowEnglish: allow, Words: words}, nil
}

// RemoveBookDictionaryWord removes a word from a Book's custom dictionary.
func (s *Store) RemoveBookDictionaryWord(bookID, word string) (BookDictionary, error) {
	cleaned, err := cleanDictWord(word)
	if err != nil {
		return BookDictionary{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	allow, err := s.ensureBookExistsTx(s.db, bookID)
	if err != nil {
		return BookDictionary{}, err
	}
	if _, err := s.db.Exec(`DELETE FROM book_dictionary WHERE book_id = ? AND word = ?`, bookID, cleaned); err != nil {
		return BookDictionary{}, err
	}
	if err := touchBookTx(s.db, bookID, s.now().UTC()); err != nil {
		return BookDictionary{}, err
	}
	words, err := listBookDictWordsTx(s.db, bookID)
	if err != nil {
		return BookDictionary{}, err
	}
	return BookDictionary{AllowEnglish: allow, Words: words}, nil
}

func listStudioDictWordsTx(q dbExec) ([]string, error) {
	rows, err := q.Query(`SELECT word FROM studio_dictionary ORDER BY word ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var w string
		if err := rows.Scan(&w); err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

// StudioDictionary returns all words accepted across every Book in this Studio.
func (s *Store) StudioDictionary() ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return listStudioDictWordsTx(s.db)
}

// AddStudioDictionaryWord adds a word to the Studio Dictionary (idempotent).
func (s *Store) AddStudioDictionaryWord(word string) ([]string, error) {
	cleaned, err := cleanDictWord(word)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.db.Exec(`INSERT INTO studio_dictionary (word, created_at) VALUES (?, ?)
		ON CONFLICT(word) DO NOTHING`, cleaned, formatDBTime(s.now().UTC())); err != nil {
		return nil, err
	}
	return listStudioDictWordsTx(s.db)
}

// RemoveStudioDictionaryWord removes a word from the Studio Dictionary.
func (s *Store) RemoveStudioDictionaryWord(word string) ([]string, error) {
	cleaned, err := cleanDictWord(word)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.db.Exec(`DELETE FROM studio_dictionary WHERE word = ?`, cleaned); err != nil {
		return nil, err
	}
	return listStudioDictWordsTx(s.db)
}

// ApplySpellReplacements applies accepted spell-check replacements to one Chapter in a single save,
// enforcing base version conflict checks, creating a Keep: true Version snapshot, and preserving
// Formatting Marks across edited spans.
func (s *Store) ApplySpellReplacements(id, cid, base string, replacements []SpellReplacement) (OpenChapter, int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	m, idx, err := s.locate(id, cid)
	if err != nil {
		return OpenChapter{}, 0, err
	}
	old, err := s.readChapter(id, cid)
	if err != nil {
		return OpenChapter{}, 0, err
	}
	cm := m.Chapters[idx]
	current := chapterVersion(cm.Title, old.Paragraphs)
	if current != base {
		return opened(cm, old.Paragraphs), 0, fmt.Errorf("%w: the chapter was changed elsewhere", ErrConflict)
	}
	if len(replacements) == 0 {
		return opened(cm, old.Paragraphs), 0, nil
	}

	byPara := make(map[int][]SpellReplacement)
	for _, rep := range replacements {
		if rep.ParagraphIndex < 0 || rep.ParagraphIndex >= len(old.Paragraphs) {
			return OpenChapter{}, 0, fmt.Errorf("%w: paragraph index %d out of range", ErrInvalid, rep.ParagraphIndex)
		}
		if rep.Start < 0 || rep.End <= rep.Start {
			return OpenChapter{}, 0, fmt.Errorf("%w: invalid replacement span [%d:%d]", ErrInvalid, rep.Start, rep.End)
		}
		byPara[rep.ParagraphIndex] = append(byPara[rep.ParagraphIndex], rep)
	}

	raw := make([]RawParagraph, len(old.Paragraphs))
	applied := 0
	for i, p := range old.Paragraphs {
		body, marks := p.Marked()
		reps, ok := byPara[i]
		if !ok {
			raw[i] = RawParagraph{Kind: p.Kind, Text: body, Marks: marks}
			continue
		}
		// Sort descending by start offset so earlier offsets stay valid; verify non-overlap.
		sort.Slice(reps, func(a, b int) bool {
			if reps[a].Start != reps[b].Start {
				return reps[a].Start > reps[b].Start
			}
			return reps[a].End > reps[b].End
		})
		for j := 0; j < len(reps)-1; j++ {
			if reps[j+1].End > reps[j].Start {
				return OpenChapter{}, 0, fmt.Errorf("%w: overlapping replacements in paragraph %d", ErrInvalid, i)
			}
		}
		newBody, newMarks, count, err := applyParagraphReplacements(body, marks, reps)
		if err != nil {
			return OpenChapter{}, 0, err
		}
		applied += count
		if p.Kind == KindHeading {
			newMarks = nil
		}
		raw[i] = RawParagraph{Kind: p.Kind, Text: newBody, Marks: newMarks}
	}

	if applied == 0 {
		return opened(cm, old.Paragraphs), 0, nil
	}

	updated, err := s.saveTextLocked(id, cid, TextSave{
		Base:       base,
		Title:      cm.Title,
		ReadAloud:  false,
		Paragraphs: raw,
		Keep:       true,
		Formatted:  true,
	})
	if err != nil {
		return updated, 0, err
	}
	return updated, applied, nil
}

const (
	spellFlagBold uint8 = 1 << iota
	spellFlagItalic
	spellFlagBreak
)

// applyParagraphReplacements applies descending non-overlapping UTF-16 span replacements
// while preserving bold, italic, and line-break Marks.
func applyParagraphReplacements(body string, marks []Mark, repsDesc []SpellReplacement) (string, []Mark, int, error) {
	runes := []rune(body)
	flags := make([]uint8, len(runes)+1)
	for _, m := range marks {
		switch m.T {
		case text.MarkBreak:
			if m.S >= 0 && m.S <= len(runes) && m.E == 0 {
				flags[m.S] |= spellFlagBreak
			}
		case text.MarkBold:
			for k := max(0, m.S); k < min(len(runes), m.E); k++ {
				flags[k] |= spellFlagBold
			}
		case text.MarkItalic:
			for k := max(0, m.S); k < min(len(runes), m.E); k++ {
				flags[k] |= spellFlagItalic
			}
		}
	}

	// Build UTF-16 unit offset -> rune index lookup.
	u16ToRune := make(map[int]int, len(runes)+1)
	u16Pos := 0
	for ri, r := range runes {
		u16ToRune[u16Pos] = ri
		u16Pos += utf16.RuneLen(r)
	}
	u16ToRune[u16Pos] = len(runes)

	applied := 0
	for _, rep := range repsDesc {
		rStart, okS := u16ToRune[rep.Start]
		rEnd, okE := u16ToRune[rep.End]
		if !okS || !okE || rStart >= rEnd || rEnd > len(runes) {
			return "", nil, 0, fmt.Errorf("%w: replacement span [%d:%d] out of range", ErrInvalid, rep.Start, rep.End)
		}
		got := string(runes[rStart:rEnd])
		if rep.Original != "" && got != rep.Original {
			return "", nil, 0, fmt.Errorf("%w: expected %q at [%d:%d], found %q", ErrConflict, rep.Original, rep.Start, rep.End, got)
		}
		if got == rep.Replacement {
			continue
		}
		// Inherit inline formatting (bold/italic) common across the replaced span's first rune.
		inherit := flags[rStart] & (spellFlagBold | spellFlagItalic)
		repRunes := []rune(rep.Replacement)
		repFlags := make([]uint8, len(repRunes))
		for k := range repFlags {
			repFlags[k] = inherit
		}
		// Preserve any line break flag anchored on spaces strictly unchanged; drop break flags only on removed runes.
		runes = slices.Concat(runes[:rStart], repRunes, runes[rEnd:])
		flags = slices.Concat(flags[:rStart], repFlags, flags[rEnd:])
		applied++
	}

	var rebuilt []Mark
	for _, kind := range []struct {
		t    string
		flag uint8
	}{{text.MarkBold, spellFlagBold}, {text.MarkItalic, spellFlagItalic}} {
		start := -1
		for i := range runes {
			if flags[i]&kind.flag != 0 {
				if start < 0 {
					start = i
				}
			} else if start >= 0 {
				rebuilt = append(rebuilt, Mark{T: kind.t, S: start, E: i})
				start = -1
			}
		}
		if start >= 0 {
			rebuilt = append(rebuilt, Mark{T: kind.t, S: start, E: len(runes)})
		}
	}
	for i := range flags {
		if flags[i]&spellFlagBreak != 0 && i < len(runes) && runes[i] == ' ' {
			rebuilt = append(rebuilt, Mark{T: text.MarkBreak, S: i})
		}
	}
	outText := string(runes)
	return outText, text.Normalize(outText, rebuilt), applied, nil
}
