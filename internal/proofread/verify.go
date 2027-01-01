package proofread

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/safari3308/audiobook/internal/spellcheck"
)

const (
	maxOriginalRunes = 120
	maxSuggestions   = 5
)

// RawIssue is an unverified suggestion decoded from the LLM JSON response.
type RawIssue struct {
	ParagraphIndex int      `json:"paragraphIndex"`
	Original       string   `json:"original"`
	Suggestions    []string `json:"suggestions"`
	Suggestion     string   `json:"suggestion,omitempty"`
	Reason         string   `json:"reason,omitempty"`
	Kind           string   `json:"kind,omitempty"`
}

// CachedIssue wraps spellcheck.SpellIssue with a dismissed flag stored in studio.db.
type CachedIssue struct {
	spellcheck.SpellIssue
	Dismissed bool `json:"dismissed,omitempty"`
}

// FilterActive returns non-dismissed issues as clean SpellIssue values sorted by position.
func FilterActive(issues []CachedIssue) []spellcheck.SpellIssue {
	out := make([]spellcheck.SpellIssue, 0, len(issues))
	for _, it := range issues {
		if it.Dismissed {
			continue
		}
		out = append(out, it.SpellIssue)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ParagraphIndex != out[j].ParagraphIndex {
			return out[i].ParagraphIndex < out[j].ParagraphIndex
		}
		if out[i].Start != out[j].Start {
			return out[i].Start < out[j].Start
		}
		return out[i].End < out[j].End
	})
	return out
}

type byteSpan struct{ start, end int }

// VerifyIssues validates raw LLM output against the exact paragraph texts in batch,
// dropping hallucinations, out-of-bounds indices, invalid replacements, and length-delta violations.
// Returned issues carry exact UTF-16 offsets and source "llm".
func VerifyIssues(chapterID string, batch Batch, raw []RawIssue) map[int][]CachedIssue {
	byIndex := make(map[int]string, len(batch.Paragraphs))
	out := make(map[int][]CachedIssue, len(batch.Paragraphs))
	for _, p := range batch.Paragraphs {
		byIndex[p.Index] = p.Text
		out[p.Index] = []CachedIssue{}
	}
	used := make(map[int][]byteSpan)

	for _, item := range raw {
		text, ok := byIndex[item.ParagraphIndex]
		if !ok {
			continue
		}
		original := item.Original
		origRunes := utf8.RuneCountInString(original)
		if strings.TrimSpace(original) == "" || origRunes > maxOriginalRunes {
			continue
		}
		kind := normalizeKind(item.Kind)

		cands := item.Suggestions
		if len(cands) == 0 && item.Suggestion != "" {
			cands = []string{item.Suggestion}
		}
		allowEmpty := kind == spellcheck.KindPunctuation || isObviousDuplicate(original)
		sugs := filterSuggestions(original, origRunes, cands, allowEmpty)
		if len(sugs) == 0 {
			continue
		}

		bStart, bEnd, found := findUnusedSpan(text, original, used[item.ParagraphIndex])
		if !found {
			continue
		}
		used[item.ParagraphIndex] = append(used[item.ParagraphIndex], byteSpan{start: bStart, end: bEnd})

		start16 := utf16Offset(text, bStart)
		end16 := utf16Offset(text, bEnd)
		reason := strings.TrimSpace(item.Reason)
		if utf8.RuneCountInString(reason) > 300 {
			reason = string([]rune(reason)[:300])
		}

		out[item.ParagraphIndex] = append(out[item.ParagraphIndex], CachedIssue{
			SpellIssue: spellcheck.SpellIssue{
				ID:             issueID(chapterID, start16, end16, kind, original),
				ChapterID:      chapterID,
				ParagraphIndex: item.ParagraphIndex,
				Start:          start16,
				End:            end16,
				Original:       original,
				Suggestions:    sugs,
				Reason:         reason,
				Source:         spellcheck.SourceLLM,
				Kind:           kind,
			},
		})
	}
	for idx := range out {
		sort.Slice(out[idx], func(i, j int) bool {
			if out[idx][i].Start != out[idx][j].Start {
				return out[idx][i].Start < out[idx][j].Start
			}
			return out[idx][i].End < out[idx][j].End
		})
	}
	return out
}

func normalizeKind(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case spellcheck.KindConfusion:
		return spellcheck.KindConfusion
	case spellcheck.KindOCR:
		return spellcheck.KindOCR
	case spellcheck.KindPunctuation:
		return spellcheck.KindPunctuation
	default:
		return spellcheck.KindSpelling
	}
}

func filterSuggestions(original string, origRunes int, raw []string, allowEmpty bool) []string {
	var out []string
	for _, s := range raw {
		if s == original {
			continue
		}
		if strings.TrimSpace(s) == "" {
			if !allowEmpty {
				continue
			}
			s = ""
		}
		if !withinLengthBounds(origRunes, utf8.RuneCountInString(s), allowEmpty && s == "") {
			continue
		}
		if slices.Contains(out, s) {
			continue
		}
		out = append(out, s)
		if len(out) >= maxSuggestions {
			break
		}
	}
	return out
}

func withinLengthBounds(origRunes, sugRunes int, isAllowedDeletion bool) bool {
	if isAllowedDeletion {
		return true
	}
	delta := sugRunes - origRunes
	if delta < 0 {
		delta = -delta
	}
	if origRunes <= 6 {
		return sugRunes <= max(origRunes+4, origRunes*2) && delta <= max(4, origRunes)
	}
	return delta <= max(6, origRunes/2)
}

func isObviousDuplicate(original string) bool {
	fields := strings.Fields(original)
	if len(fields) == 2 && strings.EqualFold(fields[0], fields[1]) {
		return true
	}
	// Repeated single punctuation mark like ".." or ",," handled via kind == punctuation;
	// check doubled identical punctuation tokens here as a fallback.
	if len(fields) == 1 {
		r := []rune(fields[0])
		if len(r) == 2 && r[0] == r[1] && strings.ContainsRune(",.;:!?-", r[0]) {
			return true
		}
	}
	return false
}

func findUnusedSpan(text, needle string, used []byteSpan) (int, int, bool) {
	firstRune, _ := utf8.DecodeRuneInString(needle)
	lastRune, _ := utf8.DecodeLastRuneInString(needle)
	checkLeft := isWordRune(firstRune)
	checkRight := isWordRune(lastRune)

	offset := 0
	for {
		idx := strings.Index(text[offset:], needle)
		if idx < 0 {
			return 0, 0, false
		}
		start := offset + idx
		end := start + len(needle)
		if hasWordBoundaries(text, start, end, checkLeft, checkRight) && !overlaps(start, end, used) {
			return start, end, true
		}
		_, size := utf8.DecodeRuneInString(text[start:])
		offset = start + max(1, size)
	}
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}

func hasWordBoundaries(text string, start, end int, checkLeft, checkRight bool) bool {
	if checkLeft && start > 0 {
		prev, _ := utf8.DecodeLastRuneInString(text[:start])
		if isWordRune(prev) {
			return false
		}
	}
	if checkRight && end < len(text) {
		next, _ := utf8.DecodeRuneInString(text[end:])
		if isWordRune(next) {
			return false
		}
	}
	return true
}

func overlaps(start, end int, used []byteSpan) bool {
	for _, s := range used {
		if start < s.end && end > s.start {
			return true
		}
	}
	return false
}

func utf16Offset(s string, byteIndex int) int {
	if byteIndex <= 0 {
		return 0
	}
	if byteIndex > len(s) {
		byteIndex = len(s)
	}
	n := 0
	for _, r := range s[:byteIndex] {
		n += utf16.RuneLen(r)
	}
	return n
}

func issueID(chapterID string, start, end int, kind, original string) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%d\x00%d\x00%s\x00%s\x00%s",
		chapterID, start, end, spellcheck.SourceLLM, kind, original)))
	return hex.EncodeToString(sum[:8])
}
