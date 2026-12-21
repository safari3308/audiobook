package publish

import (
	"github.com/safari3308/audiobook/internal/book"
)

// MaxNotReadyListed caps the Chapters named in a Readiness so a Book with thousands of unnarrated Chapters
// stays a small response; Included and Ready still give the full counts.
const MaxNotReadyListed = 200

// NotReadyChapter is an included Chapter that Publish would refuse.
type NotReadyChapter struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	State string `json:"state"` // the narration state: none, stale, failed, running
}

// Readiness says how much of a Book can be published now.
type Readiness struct {
	Included int               `json:"included"`
	Ready    int               `json:"ready"`
	NotReady []NotReadyChapter `json:"notReady"`
}

// CheckReadiness applies the rule Prepare enforces without listing or hashing files.
func CheckReadiness(books *book.Store, narration NarrationStates, bookID string) (Readiness, error) {
	man, err := books.Get(bookID)
	if err != nil {
		return Readiness{}, err
	}
	dir, err := books.Dir(bookID)
	if err != nil {
		return Readiness{}, err
	}
	states, err := narration.Chapters(bookID)
	if err != nil {
		return Readiness{}, err
	}
	state := map[string]string{}
	for _, s := range states {
		state[s.ID] = s.State
	}
	r := Readiness{NotReady: []NotReadyChapter{}}
	for _, cm := range man.Chapters {
		if cm.Excluded {
			continue
		}
		r.Included++
		if readyRecord(dir, cm.ID, state[cm.ID]) != nil {
			r.Ready++
			continue
		}
		if len(r.NotReady) < MaxNotReadyListed {
			st := state[cm.ID]
			if st == "" {
				st = "none"
			}
			r.NotReady = append(r.NotReady, NotReadyChapter{ID: cm.ID, Title: cm.Title, State: st})
		}
	}
	return r, nil
}

// Readiness checks one Book for the UI.
func (m *Manager) Readiness(bookID string) (Readiness, error) {
	return CheckReadiness(m.books, m.narration, bookID)
}
