package text

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// abbreviations never end a sentence when followed by a period (lowercase, without the dot).
var abbreviations = map[string]bool{
	"mr": true, "mrs": true, "ms": true, "dr": true, "prof": true, "st": true, "jr": true, "sr": true,
	"vs": true, "inc": true, "ltd": true, "e.g": true, "i.e": true,
	"ts": true, "pgs": true, "gs": true, "ths": true, "tp": true,
}

const closers = `"')]}”’»`

// SplitSentences splits clean paragraph text into sentences. Language is accepted for future
// language-specific rules; the current rules cover English and Vietnamese.
func SplitSentences(paragraph, _ string) []string {
	paragraph = strings.TrimSpace(paragraph)
	if paragraph == "" {
		return nil
	}
	runes := []rune(paragraph)
	var out []string
	start := 0
	for i := 0; i < len(runes); i++ {
		if !isTerminator(runes[i]) {
			continue
		}
		// Swallow runs like "?!" or "..." and closing quotes/brackets.
		j := i
		for j+1 < len(runes) && isTerminator(runes[j+1]) {
			j++
		}
		for j+1 < len(runes) && strings.ContainsRune(closers, runes[j+1]) {
			j++
		}
		if j+1 >= len(runes) {
			break // end of paragraph: the tail is added below
		}
		if !unicode.IsSpace(runes[j+1]) {
			i = j
			continue // "3.14", "e.g.x"
		}
		k := j + 1
		for k < len(runes) && unicode.IsSpace(runes[k]) {
			k++
		}
		if k >= len(runes) || !startsSentence(runes[k]) {
			i = j
			continue
		}
		if runes[i] == '.' && i == j && endsWithAbbreviation(runes[start:i]) {
			continue
		}
		out = append(out, strings.TrimSpace(string(runes[start:j+1])))
		start = k
		i = j
	}
	if tail := strings.TrimSpace(string(runes[start:])); tail != "" {
		out = append(out, tail)
	}
	return out
}

func isTerminator(r rune) bool { return r == '.' || r == '!' || r == '?' || r == '…' }

// startsSentence reports whether r can open a new sentence: capital letter, digit or opening quote.
func startsSentence(r rune) bool {
	return unicode.IsUpper(r) || unicode.IsDigit(r) || strings.ContainsRune(`"'([{“‘«—-–`, r)
}

func endsWithAbbreviation(before []rune) bool {
	end := len(before)
	i := end
	for i > 0 && (unicode.IsLetter(before[i-1]) || before[i-1] == '.') {
		i--
	}
	word := strings.ToLower(string(before[i:end]))
	word = strings.Trim(word, ".")
	if word == "" {
		return false
	}
	if abbreviations[word] {
		return true
	}
	// A single capital letter ("J. Smith") is an initial.
	// "I" and "A" are ordinary words that often end sentences.
	r := []rune(word)[0]
	return utf8.RuneCountInString(word) == 1 && unicode.IsLetter(r) && r != 'i' && r != 'a'

}

// SentenceID returns the stable id of the sentence at index in its chapter:
// the first 8 hex digits of the SHA-256 of the clean text, then "-index".
func SentenceID(sentence string, index int) string {
	sum := sha256.Sum256([]byte(Clean(sentence)))
	return fmt.Sprintf("%s-%d", hex.EncodeToString(sum[:])[:8], index)
}
