package publish

// Where the audio of a Book can go (spec 037, FR-5 and FR-6), as the Publish tab asks for it.

import (
	"context"
	"strings"

	"github.com/safari3308/audiobook/internal/library"
)

// Places is what Hosting offers for the audio of one Book.
type Places struct {
	// Storages is empty when there is nothing to choose or to show: no Hosting, an older one, or one Storage.
	Storages []library.StorageState `json:"storages"`
	// Published says that Hosting holds the Book, which then keeps AudioStorage.
	Published    bool   `json:"published"`
	AudioStorage string `json:"audioStorage,omitempty"`
	// AudioBytes and OtherBytes are what the files of a publish take: the audio, and everything else, which
	// always goes to the Main Storage. Both are 0 while the Book is not ready to publish.
	AudioBytes int64 `json:"audioBytes"`
	OtherBytes int64 `json:"otherBytes"`
}

// Places asks Hosting for its Storages and, when there are several, whether it holds the Book already.
func (m *Manager) Places(ctx context.Context, bookID string) (Places, error) {
	none := Places{Storages: []library.StorageState{}}
	if _, err := m.books.Dir(bookID); err != nil {
		return none, err
	}
	c := m.hosting()
	if c == nil {
		return none, nil
	}
	list, err := c.Storages(ctx)
	var info library.Info
	var found bool
	if err == nil && len(list) > 1 {
		info, found, err = c.Book(ctx, bookID)
	}
	if err != nil {
		if refusedBy(ctx, c, err) {
			m.reportRefused(c)
			return none, ErrRefused
		}
		return none, err
	}
	if len(list) < 2 {
		return none, nil
	}
	p := Places{Storages: list, Published: found}
	if found {
		p.AudioStorage = c.hide(info.AudioStorage)
		for _, s := range list {
			if info.AudioStorage == "" && s.Main {
				p.AudioStorage = s.Name
			}
		}
		return p, nil
	}
	// A Book that cannot be published yet takes no space; Readiness says why it cannot.
	if pkg, err := Prepare(m.books, m.narration, c.Target(), bookID); err == nil {
		for _, f := range pkg.Files {
			if strings.HasPrefix(f.Path, "audio/") {
				p.AudioBytes += f.Size
			} else {
				p.OtherBytes += f.Size
			}
		}
	}
	return p, nil
}
