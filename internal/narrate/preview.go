package narrate

import (
	"github.com/safari3308/audiobook/internal/book"
)

// PreviewPart is one Part of a Chapter's narrated audio.
type PreviewPart struct {
	Index           int     `json:"index"`
	DurationSeconds float64 `json:"durationSeconds"`
}

// PreviewInfo is what the Studio Preview needs to play a Chapter: its Parts and the time of every
// Sentence from the start of the Chapter (not of its Part).
type PreviewInfo struct {
	State string `json:"state"`
	// TextChanged says that the audio was made from another text, which Publish leaves out; "stale" audio
	// without it was only made with another voice or speed.
	TextChanged     bool           `json:"textChanged,omitempty"`
	DurationSeconds float64        `json:"durationSeconds"`
	AudioVersion    string         `json:"audioVersion,omitempty"` // see Record.Version; empty without audio
	Parts           []PreviewPart  `json:"parts"`
	Sentences       []SentenceTime `json:"sentences"`
}

// Preview reads a Chapter's record and Part timings from studio.db. A Chapter without usable audio answers state
// "none" with no Parts: a missing or damaged timing entry must not break the Preview of its text.
func (m *Manager) Preview(bookID, chapterID, voice string, speed float64, paragraphs []book.Paragraph) (PreviewInfo, error) {
	info := PreviewInfo{State: StateNone, Parts: []PreviewPart{}, Sentences: []SentenceTime{}}
	rec, err := LoadRecord(m.books.DB(), bookID, chapterID)
	if err != nil {
		return info, nil // a damaged record hides the audio; the Chapter text still previews
	}
	state := m.stateOf(rec, voice, speed, paragraphs)
	if state == StateNone {
		return info, nil
	}
	var offset float64
	parts := make([]PreviewPart, 0, len(rec.Parts))
	var sentences []SentenceTime
	for _, p := range rec.Parts {
		t, err := LoadTiming(m.books.DB(), bookID, chapterID, p.Index)
		if err != nil || t == nil {
			return info, nil
		}
		for _, s := range t.Sentences {
			sentences = append(sentences, SentenceTime{ID: s.ID, Start: s.Start + offset, End: s.End + offset})
		}
		parts = append(parts, PreviewPart{Index: p.Index, DurationSeconds: p.DurationSeconds})
		offset += p.DurationSeconds
	}
	return PreviewInfo{State: state, TextChanged: rec.TextHash != TextHash(paragraphs), DurationSeconds: offset, AudioVersion: rec.Version(), Parts: parts, Sentences: sentences}, nil
}
