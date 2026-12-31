package book

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"unicode/utf8"
)

// TextHash identifies the narrated text of a chapter by its sentence ids (which hash the text).
func TextHash(paragraphs []Paragraph) string {
	h := sha256.New()
	for _, p := range paragraphs {
		if p.Kind == KindBreak {
			continue // formatting: a scene break has no text to narrate
		}
		for _, s := range p.Sentences {
			h.Write([]byte(s.ID))
			h.Write([]byte{0})
		}
		h.Write([]byte{1})
	}
	return hex.EncodeToString(h.Sum(nil))
}

// chapterStats holds the precomputed metadata metrics stored alongside a chapter row.
type chapterStats struct {
	paragraphs int
	characters int
	long       int
	textHash   string
}

func computeChapterStats(kind string, paragraphs []Paragraph) chapterStats {
	chars := 0
	for _, p := range paragraphs {
		for _, sent := range p.Sentences {
			chars += utf8.RuneCountInString(sent.Text)
		}
	}
	long := 0
	if kind != KindIntroduction {
		long = longParagraphs(paragraphs)
	}
	return chapterStats{
		paragraphs: len(paragraphs),
		characters: chars,
		long:       long,
		textHash:   TextHash(paragraphs),
	}
}

// MarshalChapter serializes a chapter's content in the Book package JSON format.
func MarshalChapter(c ChapterContent) ([]byte, error) {
	return json.MarshalIndent(c, "", "  ")
}
