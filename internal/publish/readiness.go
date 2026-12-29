package publish

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/library"
)

// MaxListed caps the Chapters named in a LoseList, so that a Book with thousands of them stays a small answer.
const MaxListed = 200

// Why a Chapter to narrate goes out without audio.
const (
	ReasonTextChanged = "text"      // its audio was made from another text
	ReasonNoAudio     = "none"      // it has no audio
	ReasonNarrating   = "narrating" // its audio is being made now
)

// LostChapter is a Chapter whose audio Listeners would lose.
type LostChapter struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Reason string `json:"reason"`
}

// LoseList is what the author has to confirm: the number of Chapters, the first MaxListed of them in Book
// order, and a key that stands for the whole list.
type LoseList struct {
	Count    int           `json:"count"`
	Chapters []LostChapter `json:"chapters"`
	Key      string        `json:"key"`
}

func loseList(lose []LostChapter) LoseList {
	l := LoseList{Count: len(lose), Chapters: append([]LostChapter{}, lose[:min(len(lose), MaxListed)]...)}
	if len(lose) > 0 {
		h := sha256.New()
		for _, c := range lose {
			fmt.Fprintln(h, c.ID)
		}
		l.Key = hex.EncodeToString(h.Sum(nil))
	}
	return l
}

// Readiness says what Publish would send now.
type Readiness struct {
	// Included counts the Chapters set to Narrate and Ready those that go out with audio; the others go out as
	// text for now. TextOnly counts the Chapters that are never narrated.
	Included int `json:"included"`
	Ready    int `json:"ready"`
	TextOnly int `json:"textOnly"`
	// NarratedText counts the Chapters set to Narrate without the Introduction, ReadyText those of them that go
	// out with audio; Publish needs one.
	NarratedText int `json:"narratedText"`
	ReadyText    int `json:"readyText"`
	// EarlierVoice counts the Chapters whose audio was made with another voice or speed than the Book's.
	EarlierVoice int      `json:"earlierVoice"`
	Lose         LoseList `json:"lose"`
	// Files is how many files this publish needs on Hosting; FilesWithAllAudio how many the Book needs at least
	// once every Chapter set to Narrate has audio.
	Files             int `json:"files"`
	FilesWithAllAudio int `json:"filesWithAllAudio"`
	MaxFiles          int `json:"maxFiles"`
	// OverLimit names the Hosting limit this publish exceeds: OverFiles, OverSize or empty. OverLimitLater is
	// the same for the Book with all its audio, which does not stop a publish.
	OverLimit      string `json:"overLimit"`
	OverLimitLater string `json:"overLimitLater"`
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

// CheckReadiness applies the rules of Prepare without listing or hashing files.
func CheckReadiness(books *book.Store, narration NarrationStates, target, bookID string) (Readiness, error) {
	o, err := newOutline(books, narration, target, bookID)
	if err != nil {
		return Readiness{}, err
	}
	r := Readiness{
		Included: o.ready + len(o.waiting), Ready: o.ready, TextOnly: o.textOnly, NarratedText: o.narratedText,
		ReadyText: o.textReady, EarlierVoice: o.earlierVoice, Lose: loseList(o.lose), MaxFiles: library.MaxFiles,
	}
	r.Files, r.OverLimit = checkLimits(o.manifest)
	r.FilesWithAllAudio, r.OverLimitLater = checkLimits(o.withAllAudio())
	return r, nil
}

// Readiness checks one Book for the UI.
func (m *Manager) Readiness(bookID string) (Readiness, error) {
	dir, err := m.books.Dir(bookID)
	if err != nil {
		return Readiness{}, err
	}
	// A Book that Hosting no longer holds has no audio there to lose.
	if err := m.noticeRemoved(bookID, dir); err != nil {
		return Readiness{}, err
	}
	return CheckReadiness(m.books, m.narration, m.Target(), bookID)
}
