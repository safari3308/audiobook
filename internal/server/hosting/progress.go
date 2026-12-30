package hosting

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime"
	"net/http"

	"github.com/safari3308/audiobook/internal/library"
	"github.com/safari3308/audiobook/internal/progress"
	"github.com/safari3308/audiobook/internal/server/web"
)

const maxProgressBody = 4 << 10

// registerHostingProgress adds the Listener's Progress routes. Every route is scoped to the signed-in
// Listener; one Listener can never read or write another's Progress.
func registerHostingProgress(mux *http.ServeMux, store *progress.Store, lib library.Storage, guard guardFunc) {
	mux.HandleFunc("GET /api/progress", guard(func(w http.ResponseWriter, r *http.Request, listener string) {
		list, err := store.List(r.Context(), listener)
		if err != nil {
			web.WriteError(w, http.StatusInternalServerError, "could not read progress")
			return
		}
		items := make([]progressItem, 0, len(list))
		for _, p := range list {
			items = append(items, progressItem{Progress: p, Book: publishedPlaces(lib, p)})
		}
		noStore(w)
		web.WriteJSON(w, http.StatusOK, items)
	}))
	mux.HandleFunc("GET /api/progress/{id}", guard(func(w http.ResponseWriter, r *http.Request, listener string) {
		id := r.PathValue("id")
		if !progress.ValidID(id) {
			web.WriteError(w, http.StatusBadRequest, "invalid book id")
			return
		}
		p, err := store.Get(r.Context(), listener, id)
		switch {
		case errors.Is(err, progress.ErrNotFound):
			web.WriteError(w, http.StatusNotFound, "no progress yet")
		case err != nil:
			web.WriteError(w, http.StatusInternalServerError, "could not read progress")
		default:
			noStore(w)
			web.WriteJSON(w, http.StatusOK, p)
		}
	}))
	mux.HandleFunc("PUT /api/progress/{id}", guard(func(w http.ResponseWriter, r *http.Request, listener string) {
		// A cross-site page can send a "simple" request with a JSON body; only a real JSON content type
		// forces the browser to ask first.
		if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "application/json" {
			web.WriteError(w, http.StatusUnsupportedMediaType, "send application/json")
			return
		}
		var in progress.Save
		dec := json.NewDecoder(io.LimitReader(r.Body, maxProgressBody+1))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&in); err != nil || dec.Decode(&struct{}{}) != io.EOF {
			web.WriteError(w, http.StatusBadRequest, "invalid progress")
			return
		}
		p, err := saveProgress(r.Context(), store, lib, listener, r.PathValue("id"), in)
		var ce *progress.ConflictError
		switch {
		case errors.As(err, &ce):
			noStore(w)
			web.WriteJSON(w, http.StatusConflict, map[string]any{"error": "progress changed on another device", "current": ce.Current})
		case errors.Is(err, progress.ErrInvalid):
			web.WriteError(w, http.StatusBadRequest, "invalid progress")
		case err != nil:
			web.WriteError(w, http.StatusInternalServerError, "could not save progress")
		default:
			noStore(w)
			web.WriteJSON(w, http.StatusOK, p)
		}
	}))
}

// saveProgress stores a save, without the places that a reader from before spec 033 makes in a Chapter without
// audio: it plays on into one, stays silent there and saves its start. Reading such a Chapter never moves a
// place. An installed reader cannot be changed, so this is done here.
func saveProgress(ctx context.Context, store *progress.Store, lib library.Storage, listener, bookID string, in progress.Save) (progress.Progress, error) {
	if !progress.ValidID(bookID) || in.Validate() != nil {
		return store.Put(ctx, listener, bookID, in) // which says what is wrong
	}
	in.Stopped, in.Interaction = placesWithAudio(lib, bookID, in.Stopped, in.Interaction)
	if in.Stopped != nil || in.Interaction != nil {
		return store.Put(ctx, listener, bookID, in)
	}
	// Nothing is left to store: the answer is what is stored, which the device then remembers.
	current, err := store.Get(ctx, listener, bookID)
	if errors.Is(err, progress.ErrNotFound) {
		current, err = progress.Progress{BookID: bookID}, nil
	}
	if err == nil && current.Revision != in.Revision {
		err = &progress.ConflictError{Current: current}
	}
	return current, err
}

// placesWithAudio returns the two places, each nil when it is the bare start of a Chapter that the published
// Book has without audio. A place with a Sentence or an offset was made while the Chapter had audio.
func placesWithAudio(lib library.Storage, bookID string, stopped, interaction *progress.Place) (*progress.Place, *progress.Place) {
	info, err := lib.Get(bookID)
	if err != nil {
		if !errors.Is(err, library.ErrNotFound) {
			log.Printf("progress: read book: %v", err)
		}
		return stopped, interaction
	}
	silent := map[string]bool{}
	for _, c := range info.Manifest.Chapters {
		if len(c.Parts) == 0 {
			silent[c.ID] = true
		}
	}
	keep := func(p *progress.Place) *progress.Place {
		if p != nil && silent[p.ChapterID] && p.SentenceID == "" && p.Offset == 0 {
			return nil
		}
		return p
	}
	return keep(stopped), keep(interaction)
}

func noStore(w http.ResponseWriter) { w.Header().Set("Cache-Control", "private, no-store") }

// progressItem is one record of the Progress list, with where its places are in the published Book, so the
// Reading tab needs no manifest. Nothing of it is stored.
type progressItem struct {
	progress.Progress
	Book *progressBook `json:"book,omitempty"`
}

type progressBook struct {
	DurationSeconds float64 `json:"durationSeconds"`
	ChapterCount    int     `json:"chapterCount"`
	// Whether a Chapter with audio follows a place is its chapterNumber compared with LastAudioChapterNumber.
	LastAudioChapterNumber int              `json:"lastAudioChapterNumber"`
	AudioLater             bool             `json:"audioLater"`
	AudioEndsForNow        bool             `json:"audioEndsForNow"`
	Stopped                *library.PlaceAt `json:"stopped,omitempty"`
	Interaction            *library.PlaceAt `json:"interaction,omitempty"`
}

// publishedPlaces is nil when the Book is not published. A place whose Chapter is gone is left out.
func publishedPlaces(lib library.Storage, p progress.Progress) *progressBook {
	info, err := lib.Get(p.BookID)
	if err != nil {
		if !errors.Is(err, library.ErrNotFound) {
			log.Printf("progress: read book: %v", err)
		}
		return nil
	}
	m := info.Manifest
	at := func(pl *progress.Place) *library.PlaceAt {
		if pl == nil {
			return nil
		}
		found, ok := m.PlaceAt(pl.ChapterID, pl.Part, pl.Offset)
		if !ok {
			return nil
		}
		return &found
	}
	last, later, endsForNow := m.AudioSummary()
	return &progressBook{DurationSeconds: m.DurationSeconds, ChapterCount: len(m.Chapters), LastAudioChapterNumber: last, AudioLater: later, AudioEndsForNow: endsForNow,
		Stopped: at(p.Stopped), Interaction: at(p.Interaction)}
}
