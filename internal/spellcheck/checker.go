package spellcheck

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"sync"

	"golang.org/x/text/unicode/norm"
)

// Checker performs offline English and Vietnamese spell checking with embedded dictionaries.
// It is safe for concurrent use.
type Checker struct {
	en *englishDict
	vi *vietnameseChecker
}

var (
	defaultOnce    sync.Once
	defaultChecker *Checker
	defaultErr     error
)

// DefaultChecker returns the lazily initialized process-wide offline Checker.
func DefaultChecker() (*Checker, error) {
	defaultOnce.Do(func() {
		defaultChecker, defaultErr = NewChecker()
	})
	return defaultChecker, defaultErr
}

// NewChecker loads embedded wordlists and confusion pairs into a new Checker instance.
func NewChecker() (*Checker, error) {
	en, err := loadEnglishDict()
	if err != nil {
		return nil, fmt.Errorf("load english dictionary: %w", err)
	}
	vi, err := loadVietnameseChecker()
	if err != nil {
		return nil, fmt.Errorf("load vietnamese dictionary: %w", err)
	}
	return &Checker{en: en, vi: vi}, nil
}

// NormalizeDictWord normalizes a dictionary entry for case-insensitive NFC matching.
func NormalizeDictWord(word string) string {
	return strings.ToLower(norm.NFC.String(strings.Join(strings.Fields(word), " ")))
}

// DictSet converts a slice of dictionary entries into a normalized lookup map.
func DictSet(words []string) map[string]bool {
	if len(words) == 0 {
		return nil
	}
	out := make(map[string]bool, len(words))
	for _, w := range words {
		if n := NormalizeDictWord(w); n != "" {
			out[n] = true
		}
	}
	return out
}

// CheckParagraphs checks all paragraphs in a single Chapter and returns a CheckResult.
func (c *Checker) CheckParagraphs(paragraphs []string, opts CheckOptions) CheckResult {
	limit := opts.MaxIssues
	if limit <= 0 {
		limit = defaultMaxBookIssues
	}
	res := CheckResult{
		ChapterID: opts.ChapterID,
		Issues:    []SpellIssue{},
	}
	for i, p := range paragraphs {
		remaining := limit - len(res.Issues)
		if remaining <= 0 {
			res.Truncated = true
			break
		}
		found := c.CheckParagraph(p, opts, i)
		if len(found) > remaining {
			res.Issues = append(res.Issues, found[:remaining]...)
			res.Truncated = true
			break
		}
		res.Issues = append(res.Issues, found...)
	}
	res.Total = len(res.Issues)
	return res
}

// CheckParagraph checks one plain-text paragraph and returns all detected SpellIssues with UTF-16 offsets.
func (c *Checker) CheckParagraph(text string, opts CheckOptions, paragraphIndex int) []SpellIssue {
	if text == "" {
		return nil
	}
	maxSug := opts.MaxSuggestions
	if maxSug <= 0 {
		maxSug = defaultMaxSuggestions
	}
	lang := strings.ToLower(strings.TrimSpace(opts.Language))
	if lang != "vi" {
		lang = "en"
	}

	toks := tokenize(text)
	if len(toks) == 0 {
		return nil
	}

	var issues []SpellIssue
	consumed := make([]bool, len(toks))

	if lang == "vi" && c.vi.maxConfusionLen > 0 {
		for i := 0; i < len(toks); i++ {
			if consumed[i] {
				continue
			}
			maxLen := min(c.vi.maxConfusionLen, len(toks)-i)
			for n := maxLen; n >= 2; n-- {
				// Ensure adjacent tokens are separated only by simple whitespace (no sentence punctuation).
				if !tokensAdjacent(text, toks[i:i+n]) {
					continue
				}
				phraseParts := make([]string, n)
				for k := range n {
					phraseParts[k] = toks[i+k].norm
				}
				key := strings.Join(phraseParts, " ")
				rule, ok := c.vi.confusions[key]
				if !ok {
					continue
				}
				if inDict(key, opts.BookDict, opts.StudioDict) {
					for k := range n {
						consumed[i+k] = true
					}
					break
				}
				start := toks[i].start
				end := toks[i+n-1].end
				original := text[toks[i].byteStart:toks[i+n-1].byteEnd]
				suggestion := matchPhraseCase(original, rule.Right)
				issues = append(issues, SpellIssue{
					ID:             issueID(opts.ChapterID, paragraphIndex, start, end, SourceOffline, KindConfusion, original),
					ChapterID:      opts.ChapterID,
					ParagraphIndex: paragraphIndex,
					Start:          start,
					End:            end,
					Original:       original,
					Suggestions:    []string{suggestion},
					Reason:         rule.Reason,
					Source:         SourceOffline,
					Kind:           KindConfusion,
				})
				for k := range n {
					consumed[i+k] = true
				}
				break
			}
		}
	}

	for i, tok := range toks {
		if consumed[i] {
			continue
		}
		if inDict(tok.norm, opts.BookDict, opts.StudioDict) {
			continue
		}
		if lang == "en" {
			if !isASCIIWord(tok.raw) {
				continue
			}
			if c.en.isValid(tok.raw) {
				continue
			}
			sugs := c.en.suggest(tok.raw, maxSug)
			if sugs == nil {
				sugs = []string{}
			}
			issues = append(issues, SpellIssue{
				ID:             issueID(opts.ChapterID, paragraphIndex, tok.start, tok.end, SourceOffline, KindSpelling, tok.raw),
				ChapterID:      opts.ChapterID,
				ParagraphIndex: paragraphIndex,
				Start:          tok.start,
				End:            tok.end,
				Original:       tok.raw,
				Suggestions:    sugs,
				Source:         SourceOffline,
				Kind:           KindSpelling,
			})
			continue
		}

		// Vietnamese mode:
		if opts.AllowEnglish && isASCIIWord(tok.raw) && c.en.isValid(tok.raw) {
			continue
		}
		if c.isValidVietnameseToken(tok.raw, opts) {
			continue
		}
		var sugs []string
		kind := KindSyllable
		if isASCIIWord(tok.raw) && opts.AllowEnglish {
			kind = KindSpelling
			sugs = mergeSuggestions(c.en.suggest(tok.raw, maxSug), c.vi.suggestSyllable(tok.raw, maxSug), maxSug)
		} else {
			sugs = c.vi.suggestSyllable(tok.raw, maxSug)
		}
		if sugs == nil {
			sugs = []string{}
		}
		issues = append(issues, SpellIssue{
			ID:             issueID(opts.ChapterID, paragraphIndex, tok.start, tok.end, SourceOffline, kind, tok.raw),
			ChapterID:      opts.ChapterID,
			ParagraphIndex: paragraphIndex,
			Start:          tok.start,
			End:            tok.end,
			Original:       tok.raw,
			Suggestions:    sugs,
			Source:         SourceOffline,
			Kind:           kind,
		})
	}
	sort.Slice(issues, func(i, j int) bool {
		if issues[i].Start != issues[j].Start {
			return issues[i].Start < issues[j].Start
		}
		return issues[i].End < issues[j].End
	})
	return issues
}

func (c *Checker) isValidVietnameseToken(raw string, opts CheckOptions) bool {
	if !strings.ContainsRune(raw, '-') {
		return isValidVietnameseSyllable(raw)
	}
	parts := strings.Split(raw, "-")
	hasPart := false
	for _, part := range parts {
		if part == "" {
			continue
		}
		hasPart = true
		normPart := NormalizeDictWord(part)
		if inDict(normPart, opts.BookDict, opts.StudioDict) {
			continue
		}
		if opts.AllowEnglish && isASCIIWord(part) && c.en.isValid(part) {
			continue
		}
		if !isValidVietnameseSyllable(part) {
			return false
		}
	}
	return hasPart
}

func mergeSuggestions(primary, secondary []string, limit int) []string {
	if limit <= 0 {
		limit = defaultMaxSuggestions
	}
	var out []string
	for i := 0; len(out) < limit && (i < len(primary) || i < len(secondary)); i++ {
		if i < len(primary) && !containsFold(out, primary[i]) {
			out = append(out, primary[i])
			if len(out) >= limit {
				break
			}
		}
		if i < len(secondary) && !containsFold(out, secondary[i]) {
			out = append(out, secondary[i])
		}
	}
	return out
}

func inDict(normWord string, bookDict, studioDict map[string]bool) bool {
	if bookDict != nil && bookDict[normWord] {
		return true
	}
	if studioDict != nil && studioDict[normWord] {
		return true
	}
	return false
}

func tokensAdjacent(text string, toks []token) bool {
	for i := 0; i < len(toks)-1; i++ {
		if toks[i].byteEnd >= toks[i+1].byteStart {
			return false
		}
		between := text[toks[i].byteEnd:toks[i+1].byteStart]
		for _, r := range between {
			if r != ' ' && r != '\t' && r != '\u00a0' {
				return false
			}
		}
	}
	return true
}

func sliceUTF16(s string, start, end int) string {
	pos := 0
	byteStart, byteEnd := -1, len(s)
	for bi, r := range s {
		if pos == start && byteStart < 0 {
			byteStart = bi
		}
		if pos == end {
			byteEnd = bi
			break
		}
		if r > 0xFFFF {
			pos += 2
		} else {
			pos++
		}
	}
	if byteStart < 0 {
		if start == pos {
			byteStart = len(s)
		} else {
			return ""
		}
	}
	if byteEnd < byteStart {
		return ""
	}
	return s[byteStart:byteEnd]
}

func matchPhraseCase(original, right string) string {
	if original == "" || right == "" {
		return right
	}
	or := []rune(original)
	if len(or) > 0 && isUpperRune(or[0]) {
		rr := []rune(right)
		rr[0] = toUpperRune(rr[0])
		return string(rr)
	}
	return right
}

func isUpperRune(r rune) bool {
	return strings.ToUpper(string(r)) == string(r) && strings.ToLower(string(r)) != string(r)
}

func toUpperRune(r rune) rune {
	rs := []rune(strings.ToUpper(string(r)))
	if len(rs) > 0 {
		return rs[0]
	}
	return r
}

func containsFold(list []string, target string) bool {
	t := strings.ToLower(target)
	for _, s := range list {
		if strings.ToLower(s) == t {
			return true
		}
	}
	return false
}

func issueID(chapterID string, paraIdx, start, end int, source, kind, original string) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%d\x00%d\x00%d\x00%s\x00%s\x00%s",
		chapterID, paraIdx, start, end, source, kind, original)))
	return hex.EncodeToString(sum[:8])
}
