package book

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"unicode/utf8"
)

// Diff row kinds for MarkdownPreview.
const (
	DiffUnchanged = "unchanged"
	DiffModified  = "modified"
	DiffAdded     = "added"
	DiffRemoved   = "removed"
)

// MarkdownDiffRow describes one paragraph comparison entry in a Markdown round-trip preview.
type MarkdownDiffRow struct {
	Kind        string `json:"kind"`
	Before      string `json:"before,omitempty"`
	After       string `json:"after,omitempty"`
	BeforeIndex *int   `json:"beforeIndex,omitempty"`
	AfterIndex  *int   `json:"afterIndex,omitempty"`
	BeforeKind  string `json:"beforeKind,omitempty"`
	AfterKind   string `json:"afterKind,omitempty"`
}

// MarkdownSummary summarizes changes and character counts between the current Chapter and pasted Markdown.
type MarkdownSummary struct {
	Unchanged        int  `json:"unchanged"`
	Modified         int  `json:"modified"`
	Added            int  `json:"added"`
	Removed          int  `json:"removed"`
	BeforeParagraphs int  `json:"beforeParagraphs"`
	AfterParagraphs  int  `json:"afterParagraphs"`
	BeforeChars      int  `json:"beforeChars"`
	AfterChars       int  `json:"afterChars"`
	Changed          bool `json:"changed"`
}

// MarkdownWarnings flags risky changes before the author applies pasted Markdown.
type MarkdownWarnings struct {
	ParagraphCountChanged bool `json:"paragraphCountChanged"`
	LargeShrink           bool `json:"largeShrink"`
	AudioOutdated         bool `json:"audioOutdated"`
}

// MarkdownPreview is returned by Store.PreviewMarkdown.
type MarkdownPreview struct {
	Version  string            `json:"version"`
	Summary  MarkdownSummary   `json:"summary"`
	Warnings MarkdownWarnings  `json:"warnings"`
	Diff     []MarkdownDiffRow `json:"diff"`
}

// ExportMarkdown returns the serialized Markdown body of a Chapter and its current Version token.
func (s *Store) ExportMarkdown(id, cid string) (string, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, idx, err := s.locate(id, cid)
	if err != nil {
		return "", "", err
	}
	c, err := s.readChapter(id, cid)
	if err != nil {
		return "", "", err
	}
	return ExportMarkdown(c.Paragraphs), chapterVersion(m.Chapters[idx].Title, c.Paragraphs), nil
}

// PreviewMarkdown parses markdown and diffs it against the current Chapter without mutating state.
func (s *Store) PreviewMarkdown(id, cid, markdown string) (MarkdownPreview, error) {
	parsed, err := ParseMarkdown(markdown)
	if err != nil {
		return MarkdownPreview{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	m, idx, err := s.locate(id, cid)
	if err != nil {
		return MarkdownPreview{}, err
	}
	old, err := s.readChapter(id, cid)
	if err != nil {
		return MarkdownPreview{}, err
	}
	cm := m.Chapters[idx]
	newParas := matchParagraphs(old.Paragraphs, parsed, m.Language, func() []Paragraph {
		if v := latestVersionTx(s.db, id, cid); v != nil {
			return v.Paragraphs
		}
		return nil
	})
	if !hasText(newParas) {
		return MarkdownPreview{}, fmt.Errorf("%w: a chapter needs some text; delete it or set it to Leave out instead", ErrInvalid)
	}
	reindex(newParas)

	var recHash string
	hasAudio := false
	qerr := s.db.QueryRow(`SELECT text_hash FROM narration_records WHERE book_id = ? AND chapter_id = ?`, id, cid).Scan(&recHash)
	switch {
	case qerr == nil:
		hasAudio = true
	case !errors.Is(qerr, sql.ErrNoRows):
		return MarkdownPreview{}, qerr
	}

	diff, counts := diffParagraphs(old.Paragraphs, newParas)
	beforeChars := paragraphChars(old.Paragraphs)
	afterChars := paragraphChars(newParas)
	changed := counts.modified > 0 || counts.added > 0 || counts.removed > 0 ||
		!slices.EqualFunc(old.Paragraphs, newParas, sameParagraph)

	summary := MarkdownSummary{
		Unchanged:        counts.unchanged,
		Modified:         counts.modified,
		Added:            counts.added,
		Removed:          counts.removed,
		BeforeParagraphs: len(old.Paragraphs),
		AfterParagraphs:  len(newParas),
		BeforeChars:      beforeChars,
		AfterChars:       afterChars,
		Changed:          changed,
	}
	warnings := MarkdownWarnings{
		ParagraphCountChanged: len(old.Paragraphs) != len(newParas),
		LargeShrink:           beforeChars > 0 && afterChars*100 < beforeChars*85,
		AudioOutdated:         hasAudio && TextHash(newParas) != recHash && TextHash(newParas) != TextHash(old.Paragraphs),
	}
	return MarkdownPreview{
		Version:  chapterVersion(cm.Title, old.Paragraphs),
		Summary:  summary,
		Warnings: warnings,
		Diff:     diff,
	}, nil
}

// ApplyMarkdown replaces a Chapter's body paragraphs from Markdown using SaveText semantics with
// Keep: true (always saving a Version snapshot before overwriting) and Formatted: true.
// Chapter.Title is preserved, and Introduction Chapters follow manual-editing rules (Edited: true
// when the text differs from the Book details).
func (s *Store) ApplyMarkdown(id, cid, base, markdown string) (OpenChapter, error) {
	parsed, err := ParseMarkdown(markdown)
	if err != nil {
		return OpenChapter{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	m, idx, err := s.locate(id, cid)
	if err != nil {
		return OpenChapter{}, err
	}
	return s.saveTextLocked(id, cid, TextSave{
		Base:       base,
		Title:      m.Chapters[idx].Title,
		ReadAloud:  false,
		Paragraphs: parsed,
		Keep:       true,
		Formatted:  true,
	})
}

func paragraphChars(paras []Paragraph) int {
	total := 0
	for _, p := range paras {
		for _, sent := range p.Sentences {
			total += utf8.RuneCountInString(sent.Text)
		}
	}
	return total
}

type diffCounts struct {
	unchanged, modified, added, removed int
}

func intPtr(v int) *int { return &v }

const maxLCSCells = 4_000_000

func diffParagraphs(before, after []Paragraph) ([]MarkdownDiffRow, diffCounts) {
	bMD := make([]string, len(before))
	for i, p := range before {
		bMD[i] = exportParagraph(p)
	}
	aMD := make([]string, len(after))
	for i, p := range after {
		aMD[i] = exportParagraph(p)
	}

	head := 0
	for head < len(before) && head < len(after) && bMD[head] == aMD[head] && sameParagraph(before[head], after[head]) {
		head++
	}
	bEnd, aEnd := len(before), len(after)
	for bEnd > head && aEnd > head && bMD[bEnd-1] == aMD[aEnd-1] && sameParagraph(before[bEnd-1], after[aEnd-1]) {
		bEnd--
		aEnd--
	}

	var rows []MarkdownDiffRow
	var counts diffCounts
	appendUnchanged := func(bi, ai int) {
		rows = append(rows, MarkdownDiffRow{
			Kind:        DiffUnchanged,
			Before:      bMD[bi],
			After:       aMD[ai],
			BeforeIndex: intPtr(bi),
			AfterIndex:  intPtr(ai),
			BeforeKind:  before[bi].Kind,
			AfterKind:   after[ai].Kind,
		})
		counts.unchanged++
	}
	appendPaired := func(bStart, bStop, aStart, aStop int) {
		paired := min(bStop-bStart, aStop-aStart)
		for k := range paired {
			bi, ai := bStart+k, aStart+k
			rows = append(rows, MarkdownDiffRow{
				Kind:        DiffModified,
				Before:      bMD[bi],
				After:       aMD[ai],
				BeforeIndex: intPtr(bi),
				AfterIndex:  intPtr(ai),
				BeforeKind:  before[bi].Kind,
				AfterKind:   after[ai].Kind,
			})
			counts.modified++
		}
		for bi := bStart + paired; bi < bStop; bi++ {
			rows = append(rows, MarkdownDiffRow{
				Kind:        DiffRemoved,
				Before:      bMD[bi],
				BeforeIndex: intPtr(bi),
				BeforeKind:  before[bi].Kind,
			})
			counts.removed++
		}
		for ai := aStart + paired; ai < aStop; ai++ {
			rows = append(rows, MarkdownDiffRow{
				Kind:       DiffAdded,
				After:      aMD[ai],
				AfterIndex: intPtr(ai),
				AfterKind:  after[ai].Kind,
			})
			counts.added++
		}
	}

	for i := range head {
		appendUnchanged(i, i)
	}

	bMid, aMid := bEnd-head, aEnd-head
	if bMid > 0 || aMid > 0 {
		anchors := matchAnchors(before[head:bEnd], after[head:aEnd], bMD[head:bEnd], aMD[head:aEnd])
		bCur, aCur := head, head
		for _, anc := range anchors {
			ab, aa := head+anc[0], head+anc[1]
			appendPaired(bCur, ab, aCur, aa)
			appendUnchanged(ab, aa)
			bCur, aCur = ab+1, aa+1
		}
		appendPaired(bCur, bEnd, aCur, aEnd)
	}

	for k := range len(before) - bEnd {
		appendUnchanged(bEnd+k, aEnd+k)
	}
	if rows == nil {
		rows = []MarkdownDiffRow{}
	}
	return rows, counts
}

// matchAnchors returns ordered pairs of equal paragraph indices inside the changed middle slice.
// It uses exact LCS DP for typical chapters and falls back to greedy hash matching when n*m is very large.
func matchAnchors(before, after []Paragraph, bMD, aMD []string) [][2]int {
	n, m := len(before), len(after)
	if n == 0 || m == 0 {
		return nil
	}
	if n*m > maxLCSCells {
		return greedyAnchors(before, after, bMD, aMD)
	}
	dp := make([]int, (n+1)*(m+1))
	stride := m + 1
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if bMD[i] == aMD[j] && sameParagraph(before[i], after[j]) {
				dp[i*stride+j] = dp[(i+1)*stride+(j+1)] + 1
			} else {
				dp[i*stride+j] = max(dp[(i+1)*stride+j], dp[i*stride+(j+1)])
			}
		}
	}
	var out [][2]int
	i, j := 0, 0
	for i < n && j < m {
		if bMD[i] == aMD[j] && sameParagraph(before[i], after[j]) {
			out = append(out, [2]int{i, j})
			i++
			j++
		} else if dp[(i+1)*stride+j] >= dp[i*stride+(j+1)] {
			i++
		} else {
			j++
		}
	}
	return out
}

func greedyAnchors(before, after []Paragraph, bMD, aMD []string) [][2]int {
	pos := make(map[string][]int, len(after))
	for j, s := range aMD {
		pos[s] = append(pos[s], j)
	}
	var out [][2]int
	nextJ := 0
	for i, s := range bMD {
		list := pos[s]
		for len(list) > 0 && list[0] < nextJ {
			list = list[1:]
		}
		if len(list) > 0 && sameParagraph(before[i], after[list[0]]) {
			j := list[0]
			out = append(out, [2]int{i, j})
			pos[s] = list[1:]
			nextJ = j + 1
		} else {
			pos[s] = list
		}
	}
	return out
}
