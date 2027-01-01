package spellcheck

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

var (
	skipSpanPattern = regexp.MustCompile(`(?i)(?:https?://\S+|www\.\S+|[\w.+-]+@[\w-]+\.[\w.-]+)`)
	romanPattern    = regexp.MustCompile(`^M{0,4}(CM|CD|D?C{0,3})(XC|XL|L?X{0,3})(IX|IV|V?I{0,3})$`)
)

type token struct {
	raw        string // exact slice of the original paragraph text
	norm       string // NFC, lowercased form used for lookups
	byteStart  int    // byte offset in original paragraph text (inclusive)
	byteEnd    int    // byte offset in original paragraph text (exclusive)
	start      int    // UTF-16 code unit offset (inclusive)
	end        int    // UTF-16 code unit offset (exclusive)
	isWord     bool   // false when skipped (punctuation gap or ignored)
	hasCombine bool   // true if raw contains combining marks in invalid sequence
}

// tokenize extracts word tokens with exact UTF-16 offsets while skipping URLs, emails,
// pure numbers, mixed digit-letter codes, and uppercase Roman numerals.
func tokenize(text string) []token {
	if text == "" {
		return nil
	}
	skipRanges := skipSpanPattern.FindAllStringIndex(text, -1)
	skipIdx := 0

	var tokens []token
	bytePos := 0
	utf16Pos := 0

	for bytePos < len(text) {
		for skipIdx < len(skipRanges) && skipRanges[skipIdx][1] <= bytePos {
			skipIdx++
		}
		if skipIdx < len(skipRanges) && bytePos >= skipRanges[skipIdx][0] && bytePos < skipRanges[skipIdx][1] {
			seg := text[bytePos:skipRanges[skipIdx][1]]
			utf16Pos += utf16Len(seg)
			bytePos = skipRanges[skipIdx][1]
			continue
		}

		r, size := utf8.DecodeRuneInString(text[bytePos:])
		if !isTokenRune(r) {
			utf16Pos += utf16.RuneLen(r)
			bytePos += size
			continue
		}

		tokByteStart := bytePos
		tokUTF16Start := utf16Pos
		hasDigit := false
		hasLetter := false
		hasNonASCII := false
		for bytePos < len(text) {
			if skipIdx < len(skipRanges) && bytePos >= skipRanges[skipIdx][0] {
				break
			}
			nr, nsize := utf8.DecodeRuneInString(text[bytePos:])
			if !isTokenRune(nr) {
				break
			}
			if unicode.IsDigit(nr) {
				hasDigit = true
			}
			if unicode.IsLetter(nr) {
				hasLetter = true
			}
			if nr > unicode.MaxASCII {
				hasNonASCII = true
			}
			utf16Pos += utf16.RuneLen(nr)
			bytePos += nsize
		}

		raw := text[tokByteStart:bytePos]
		tokBStart, tokBEnd := tokByteStart, bytePos
		tokStart, tokEnd := tokUTF16Start, utf16Pos

		// Trim leading/trailing apostrophes/hyphens while keeping exact byte and UTF-16 offsets.
		trimmedLeft := strings.TrimLeftFunc(raw, isEdgeJoiner)
		if len(trimmedLeft) != len(raw) {
			dropped := raw[:len(raw)-len(trimmedLeft)]
			tokBStart += len(dropped)
			tokStart += utf16Len(dropped)
			raw = trimmedLeft
		}
		trimmedRight := strings.TrimRightFunc(raw, isEdgeJoiner)
		if len(trimmedRight) != len(raw) {
			dropped := raw[len(trimmedRight):]
			tokBEnd -= len(dropped)
			tokEnd -= utf16Len(dropped)
			raw = trimmedRight
		}

		if raw == "" || !hasLetter || hasDigit {
			continue
		}

		// Skip single ASCII letters (initials like "J.", pronouns "I", "a").
		if !hasNonASCII && len(raw) == 1 {
			continue
		}

		// Skip uppercase Roman numerals of length >= 2 (or standalone I/V/X handled above or here).
		if isRomanNumeral(raw) {
			continue
		}

		nfc := norm.NFC.String(raw)
		hasCombine := false
		for _, nr := range nfc {
			if unicode.Is(unicode.Mn, nr) {
				hasCombine = true
				break
			}
		}

		tokens = append(tokens, token{
			raw:        raw,
			norm:       strings.ToLower(nfc),
			byteStart:  tokBStart,
			byteEnd:    tokBEnd,
			start:      tokStart,
			end:        tokEnd,
			isWord:     true,
			hasCombine: hasCombine,
		})
	}
	return tokens
}

func isTokenRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.Mn, r) || r == '\'' || r == '\u2019' || r == '-'
}

func isEdgeJoiner(r rune) bool {
	return r == '\'' || r == '\u2019' || r == '-'
}

func isRomanNumeral(raw string) bool {
	if len(raw) < 2 {
		return false
	}
	for _, r := range raw {
		if r != 'I' && r != 'V' && r != 'X' && r != 'L' && r != 'C' && r != 'D' && r != 'M' {
			return false
		}
	}
	return romanPattern.MatchString(raw)
}

func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		n += utf16.RuneLen(r)
	}
	return n
}

func isASCIIWord(s string) bool {
	for _, r := range s {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r == '\'' || r == '\u2019' || r == '-') {
			return false
		}
	}
	return len(s) > 0
}
