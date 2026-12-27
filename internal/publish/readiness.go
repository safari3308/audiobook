package publish

import (
	"encoding/json"
	"strings"

	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/library"
)

// MaxNotReadyListed caps the Chapters named in a Readiness so a Book with thousands of unnarrated Chapters
// stays a small response; Included and Ready still give the full counts.
const MaxNotReadyListed = 200

// NotReadyChapter is a Chapter to narrate that Publish would refuse.
type NotReadyChapter struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	State string `json:"state"` // the narration state: none, stale, failed, running
}

// Readiness says how much of a Book can be published now.
type Readiness struct {
	// Included and Ready count the Chapters set to Narrate, TextOnly those published without audio.
	Included int `json:"included"`
	Ready    int `json:"ready"`
	TextOnly int `json:"textOnly"`
	// NarratedText counts the Chapters set to Narrate without the Introduction; Publish needs one.
	NarratedText int               `json:"narratedText"`
	NotReady     []NotReadyChapter `json:"notReady"`
	// Files is how many files the Book needs on Hosting. While Chapters are not ready it is a lower bound.
	Files    int `json:"files"`
	MaxFiles int `json:"maxFiles"`
	// OverLimit names the Hosting limit the Book already exceeds: OverFiles, OverSize or empty.
	OverLimit string `json:"overLimit"`
}

// Values of Readiness.OverLimit.
const (
	OverFiles = "files" // more than library.MaxFiles files
	OverSize  = "size"  // the manifest and file list exceed library.MaxPackageBytes, because of long titles
)

// checkLimits counts the files a manifest references and names the limit they exceed, if any. It sizes the
// commit request with every number at its longest, so a Book it accepts also fits once sizes and hashes are
// known, and the answer does not depend on them.
func checkLimits(m library.Manifest) (files int, over string) {
	req := library.CommitRequest{Manifest: m}
	add := func(path string) {
		req.Files = append(req.Files, library.File{
			Path: path, Size: library.MaxAudioBytes, SHA256: strings.Repeat("0", 64), MD5: strings.Repeat("0", 32),
		})
	}
	req.Manifest.Chapters = make([]library.ChapterRef, len(m.Chapters))
	for i, c := range m.Chapters {
		add("chapters/" + c.ID + ".json")
		parts := make([]library.PartRef, len(c.Parts))
		for j, p := range c.Parts {
			add(p.Audio)
			add(p.Timing)
			p.Size = library.MaxAudioBytes
			parts[j] = p
		}
		c.Parts = parts
		req.Manifest.Chapters[i] = c
	}
	if m.Cover != "" {
		add(m.Cover)
	}
	if len(req.Files) > library.MaxFiles {
		return len(req.Files), OverFiles
	}
	if data, err := json.Marshal(req); err != nil || len(data) > library.MaxPackageBytes {
		return len(req.Files), OverSize
	}
	return len(req.Files), ""
}

// CheckReadiness applies the rules Prepare enforces without listing or hashing files.
func CheckReadiness(books *book.Store, narration NarrationStates, bookID string) (Readiness, error) {
	o, err := newOutline(books, narration, bookID)
	if err != nil {
		return Readiness{}, err
	}
	r := Readiness{
		Included: len(o.manifest.Chapters) - o.textOnly, Ready: o.ready, TextOnly: o.textOnly, NarratedText: o.narratedText,
		NotReady: []NotReadyChapter{}, MaxFiles: library.MaxFiles,
	}
	r.NotReady = append(r.NotReady, o.notReady[:min(len(o.notReady), MaxNotReadyListed)]...)
	r.Files, r.OverLimit = checkLimits(o.manifest)
	return r, nil
}

// Readiness checks one Book for the UI.
func (m *Manager) Readiness(bookID string) (Readiness, error) {
	return CheckReadiness(m.books, m.narration, bookID)
}
