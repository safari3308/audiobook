package narrate

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/safari3308/audiobook/internal/book"
)

// MaxChunkChars is the longest text sent to the TTS service in one request.
const MaxChunkChars = 300

// Chunk is text sent to the TTS service in one request: whole sentences of one paragraph.
type Chunk struct {
	Paragraph int
	Heading   bool
	// Sentences are indexes into the chapter's flat sentence list. A long sentence that was split
	// appears in several chunks, one index each.
	Sentences []int
	Text      string
	// Weights hold the share of the chunk's audio that each of Sentences takes (same length).
	Weights []int
	// ParagraphEnd is true for the last chunk of a paragraph.
	ParagraphEnd bool
	// Continues is true for the second and later pieces of a long sentence; a Part never starts here.
	Continues bool
}

// ChunkChapter groups the sentences of a chapter into chunks of at most MaxChunkChars characters.
func ChunkChapter(paragraphs []book.Paragraph) []Chunk {
	var chunks []Chunk
	flat := 0
	for pi, p := range paragraphs {
		start := len(chunks)
		var cur *Chunk
		flush := func() {
			if cur != nil {
				chunks = append(chunks, *cur)
				cur = nil
			}
		}
		for _, s := range p.Sentences {
			idx := flat
			flat++
			text := strings.TrimSpace(s.Text)
			if text == "" {
				continue
			}
			if utf8.RuneCountInString(text) > MaxChunkChars {
				flush()
				for k, piece := range splitLong(text) {
					chunks = append(chunks, Chunk{
						Paragraph: pi, Heading: p.Kind == book.KindHeading, Sentences: []int{idx},
						Text: piece, Weights: []int{utf8.RuneCountInString(piece)}, Continues: k > 0,
					})
				}
				continue
			}
			n := utf8.RuneCountInString(text)
			if cur != nil && utf8.RuneCountInString(cur.Text)+1+n > MaxChunkChars {
				flush()
			}
			if cur == nil {
				cur = &Chunk{Paragraph: pi, Heading: p.Kind == book.KindHeading, Sentences: []int{idx}, Text: text, Weights: []int{n}}
				continue
			}
			cur.Text += " " + text
			cur.Sentences = append(cur.Sentences, idx)
			cur.Weights = append(cur.Weights, n)
		}
		flush()
		if len(chunks) > start {
			chunks[len(chunks)-1].ParagraphEnd = true
		}
	}
	return chunks
}

// splitLong cuts text longer than MaxChunkChars at ';', ':', ',' and finally at a space, so no word is split.
func splitLong(text string) []string {
	var out []string
	rest := []rune(text)
	for len(rest) > MaxChunkChars {
		cut := bestCut(rest[:MaxChunkChars+1])
		out = append(out, strings.TrimSpace(string(rest[:cut])))
		rest = []rune(strings.TrimSpace(string(rest[cut:])))
	}
	if len(rest) > 0 {
		out = append(out, string(rest))
	}
	return out
}

// bestCut returns the length of the prefix to keep: after the last separator in the second half of the
// window, else after the last space, else the whole window.
func bestCut(window []rune) int {
	half := len(window) / 2
	for _, seps := range []string{";:", ","} {
		for i := len(window) - 1; i >= half; i-- {
			if strings.ContainsRune(seps, window[i]) {
				return i + 1
			}
		}
	}
	for i := len(window) - 1; i > 0; i-- {
		if unicode.IsSpace(window[i]) {
			return i
		}
	}
	return len(window) - 1
}
