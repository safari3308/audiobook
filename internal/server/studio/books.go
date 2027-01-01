package studio

import (
	"errors"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"strings"

	"github.com/safari3308/audiobook/internal/activity"
	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/importer"
	"github.com/safari3308/audiobook/internal/narrate"
	"github.com/safari3308/audiobook/internal/server/web"
)

type bookSummary struct {
	ID             string  `json:"id"`
	Title          string  `json:"title"`
	Author         string  `json:"author"`
	Language       string  `json:"language"`
	SourceFormat   string  `json:"sourceFormat"`
	SourceFileName string  `json:"sourceFileName"`
	HasCover       bool    `json:"hasCover"`
	Voice          string  `json:"voice"`
	Speed          float64 `json:"speed"`
	Series         string  `json:"series,omitempty"`
	SeriesIndex    float64 `json:"seriesIndex,omitempty"`
	ChapterCount   int     `json:"chapterCount"`
	CreatedAt      string  `json:"createdAt"`
	UpdatedAt      string  `json:"updatedAt"`
}

type bookDetail struct {
	bookSummary
	Chapters     []book.ChapterStat `json:"chapters"`
	Contributors []book.Contributor `json:"contributors"`
	Credits      string             `json:"credits"`
	// UndoSplit is true when the last bulk split can still be undone.
	UndoSplit bool `json:"undoSplit"`
	// UndoReflow is true when the last Reflow can still be undone.
	UndoReflow bool `json:"undoReflow"`
}

func summarize(m book.Manifest) bookSummary {
	return bookSummary{
		ID: m.ID, Title: m.Title, Author: m.Author, Language: m.Language, SourceFormat: m.SourceFormat,
		SourceFileName: m.SourceFileName, HasCover: m.Cover != "", Voice: m.Voice, Speed: speedOrDefault(m.Speed),
		Series: m.Series, SeriesIndex: m.SeriesIndex, ChapterCount: len(m.Chapters),
		CreatedAt: m.CreatedAt.Format("2006-01-02T15:04:05Z07:00"), UpdatedAt: m.UpdatedAt.Format("2006-01-02T15:04:05Z07:00"),
	}
}

// registerStudioBooks adds the book routes. narrating reports whether a narration job is running for a
// book; structure changes in bulk are refused while it is.
func registerStudioBooks(mux router, store *book.Store, jobs studioJobs, log *activity.Log) {
	h := &studioBooks{store: store, studioJobs: jobs, log: log}
	mux.HandleFunc("POST /api/studio/books", h.upload)
	mux.HandleFunc("GET /api/studio/books", h.list)
	mux.HandleFunc("GET /api/studio/books/{id}", h.get)
	mux.HandleFunc("PUT /api/studio/books/{id}", h.updateMetadata)
	mux.HandleFunc("DELETE /api/studio/books/{id}", h.remove)
	mux.HandleFunc("GET /api/studio/books/{id}/cover", h.cover)
	mux.HandleFunc("PUT /api/studio/books/{id}/cover", h.setCover)
	mux.HandleFunc("DELETE /api/studio/books/{id}/cover", h.removeCover)
	mux.HandleFunc("PATCH /api/studio/books/{id}/chapters", h.setChoice)
	h.registerEditor(mux)
	h.registerReflow(mux)
	h.registerSpellcheck(mux)
	mux.HandleFunc("DELETE /api/studio/books/{id}/chapters/{cid}", h.deleteChapter)
	mux.HandleFunc("POST /api/studio/books/{id}/introduction", h.addIntroduction)
	mux.HandleFunc("PATCH /api/studio/books/{id}/chapters/{cid}", h.updateChapter)
	mux.HandleFunc("POST /api/studio/books/{id}/chapters/{cid}/merge-next", h.mergeNext)
	mux.HandleFunc("POST /api/studio/books/{id}/chapters/{cid}/split-many", h.splitMany)
	mux.HandleFunc("POST /api/studio/books/{id}/scan", h.scan)
	mux.HandleFunc("POST /api/studio/books/{id}/split-bulk", h.splitBulk)
	mux.HandleFunc("POST /api/studio/books/{id}/split-bulk/undo", h.undoSplit)
	mux.HandleFunc("POST /api/studio/books/{id}/split-book", h.splitBook)
}

// importSlots bounds concurrent imports; each holds up to 100 MB plus its parse trees.
var importSlots = make(chan struct{}, 2)

// studioJobs is what the book routes need to know about running work. Every field is optional.
type studioJobs struct {
	// narrating reports whether a narration job is running for a book.
	narrating func(bookID string) bool
	// publishing reports whether a publish of a book is uploading its files.
	publishing func(bookID string) bool
	// deleteChapter removes a chapter while no narration job can start; the store's own when nil.
	deleteChapter func(bookID, chapterID string) error
	// takeBackSplit takes back a split at the cursor the same way, which also removes a chapter.
	takeBackSplit func(bookID, chapterID string) error
	// narrationIdle and publishIdle run a change while no job of that kind runs or can start; without them
	// the change is checked with narrating and publishing only.
	narrationIdle, publishIdle func(bookID string, change func() error) error
}

type studioBooks struct {
	store *book.Store
	log   *activity.Log
	studioJobs
}

func (h *studioBooks) upload(w http.ResponseWriter, r *http.Request) {
	select {
	case importSlots <- struct{}{}:
		defer func() { <-importSlots }()
	default:
		web.WriteError(w, http.StatusServiceUnavailable, "another import is running; try again in a moment")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, importer.MaxUploadBytes+(1<<20))
	mr, err := r.MultipartReader()
	if err != nil {
		web.WriteError(w, http.StatusBadRequest, "expected a multipart upload with a \"file\" field")
		return
	}
	var (
		name string
		data []byte
	)
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			h.uploadFailed(w, r, name, err)
			return
		}
		if part.FormName() != "file" {
			continue
		}
		name = part.FileName()
		if name != "" {
			h.reportImport(activity.Entry{Kind: KindImportStarted, Name: name})
		}
		data, err = readPart(part)
		if err != nil {
			h.uploadFailed(w, r, name, err)
			return
		}
		break
	}
	if name == "" || len(data) == 0 {
		h.reportImport(activity.Entry{Kind: KindImportFailed, Level: activity.Error, Name: name, Error: "no file was uploaded"})
		web.WriteError(w, http.StatusBadRequest, "no file was uploaded")
		return
	}
	nb, err := importer.Import(name, data)
	if err != nil {
		h.reportImport(activity.Entry{Kind: KindImportFailed, Level: activity.Error, Name: name, Error: reason(err)})
		noteReported(w)
		writeStoreError(w, err)
		return
	}
	m, err := h.store.Create(nb)
	if err != nil {
		h.reportImport(activity.Entry{Kind: KindImportFailed, Level: activity.Error, Name: name, Error: reason(err)})
		noteReported(w)
		writeStoreError(w, err)
		return
	}
	h.reportImport(activity.Entry{Kind: KindImportDone, BookID: m.ID, Name: name, Count: len(m.Chapters)})
	web.WriteJSON(w, http.StatusCreated, summarize(m))
}

func (h *studioBooks) reportImport(e activity.Entry) {
	e.Source = activity.SourceImport
	h.log.Report(e)
}

// uploadFailed answers an upload that could not be read, and tells one the browser gave up from a bad one.
func (h *studioBooks) uploadFailed(w http.ResponseWriter, r *http.Request, name string, err error) {
	if r.Context().Err() != nil || errors.Is(err, io.ErrUnexpectedEOF) {
		h.reportImport(activity.Entry{Kind: KindImportCancelled, Level: activity.Warning, Name: name})
	} else {
		why := "could not read the upload"
		var maxErr *http.MaxBytesError
		if errors.Is(err, errTooLarge) || errors.As(err, &maxErr) {
			why = "the file is larger than 100 MB"
		}
		h.reportImport(activity.Entry{Kind: KindImportFailed, Level: activity.Error, Name: name, Error: why})
	}
	writeUploadError(w, err)
}

func readPart(part *multipart.Part) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(part, importer.MaxUploadBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > importer.MaxUploadBytes {
		return nil, errTooLarge
	}
	return data, nil
}

var errTooLarge = errors.New("upload too large")

func writeUploadError(w http.ResponseWriter, err error) {
	var maxErr *http.MaxBytesError
	if errors.Is(err, errTooLarge) || errors.As(err, &maxErr) {
		web.WriteError(w, http.StatusRequestEntityTooLarge, "the file is larger than 100 MB")
		return
	}
	web.WriteError(w, http.StatusBadRequest, "could not read the upload")
}

func (h *studioBooks) list(w http.ResponseWriter, _ *http.Request) {
	books, err := h.store.List()
	if err != nil {
		writeStoreError(w, err)
		return
	}
	out := make([]bookSummary, 0, len(books))
	for _, m := range books {
		out = append(out, summarize(m))
	}
	web.WriteJSON(w, http.StatusOK, out)
}

func (h *studioBooks) get(w http.ResponseWriter, r *http.Request) {
	m, err := h.store.Get(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	stats, err := h.store.Stats(m.ID)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	web.WriteJSON(w, http.StatusOK, bookDetail{bookSummary: summarize(m), Chapters: stats, Contributors: nonNilContributors(m.Contributors), Credits: m.Credits, UndoSplit: h.store.HasUndo(m.ID), UndoReflow: h.store.HasReflowUndo(m.ID)})
}

func (h *studioBooks) updateMetadata(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Title    string `json:"title"`
		Author   string `json:"author"`
		Language string `json:"language"`
		// Omitted keeps the Book's value; an empty list or string clears it.
		Contributors *[]book.Contributor `json:"contributors"`
		Credits      *string             `json:"credits"`
		Series       *string             `json:"series"`
		SeriesIndex  *float64            `json:"seriesIndex"`
	}
	if !web.DecodeJSON(w, r, &in) {
		return
	}
	m, err := h.store.Update(r.PathValue("id"), book.MetadataUpdate{
		Title: in.Title, Author: in.Author, Language: in.Language,
		Contributors: in.Contributors, Credits: in.Credits,
		Series: in.Series, SeriesIndex: in.SeriesIndex,
	})
	if err != nil {
		writeStoreError(w, err)
		return
	}
	web.WriteJSON(w, http.StatusOK, summarize(m))
}

func (h *studioBooks) remove(w http.ResponseWriter, r *http.Request) {
	if err := h.store.Delete(r.PathValue("id")); err != nil {
		writeStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *studioBooks) cover(w http.ResponseWriter, r *http.Request) {
	p, err := h.store.CoverPath(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	http.ServeFile(w, r, p)
}

func (h *studioBooks) setCover(w http.ResponseWriter, r *http.Request) {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, book.MaxCoverBytes+1))
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) {
		web.WriteError(w, http.StatusRequestEntityTooLarge, "the cover is too large")
		return
	}
	if err != nil {
		web.WriteError(w, http.StatusBadRequest, "could not read the cover")
		return
	}
	if err := h.store.SetCover(r.PathValue("id"), data); err != nil {
		writeStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *studioBooks) removeCover(w http.ResponseWriter, r *http.Request) {
	if err := h.store.RemoveCover(r.PathValue("id")); err != nil {
		writeStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *studioBooks) updateChapter(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Title  *string      `json:"title"`
		Choice *book.Choice `json:"choice"`
	}
	if !web.DecodeJSON(w, r, &in) {
		return
	}
	meta, err := h.store.UpdateChapter(r.PathValue("id"), r.PathValue("cid"), in.Title, in.Choice)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	web.WriteJSON(w, http.StatusOK, meta)
}

// deleteChapter removes one chapter with its text and audio. It cannot be undone.
func (h *studioBooks) deleteChapter(w http.ResponseWriter, r *http.Request) {
	id, cid := r.PathValue("id"), r.PathValue("cid")
	if h.refuseText(w, KindChapterDeleted, id, cid, true) {
		return
	}
	remove := h.store.DeleteChapter
	if h.studioJobs.deleteChapter != nil {
		remove = h.studioJobs.deleteChapter
	}
	entry := h.textEntry(KindChapterDeleted, id, cid)
	err := remove(id, cid)
	h.reportText(w, entry, err)
	switch {
	case errors.Is(err, narrate.ErrBusy):
		web.WriteError(w, http.StatusConflict, "a narration job is running for this book; wait for it to finish")
	case err != nil:
		writeStoreError(w, err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// addIntroduction adds the Introduction, or makes it follow the Book details again.
func (h *studioBooks) addIntroduction(w http.ResponseWriter, r *http.Request) {
	var in struct {
		VoiceName string `json:"voiceName"`
	}
	if r.ContentLength != 0 && !web.DecodeJSON(w, r, &in) {
		return
	}
	meta, err := h.store.AddIntroduction(r.PathValue("id"), in.VoiceName)
	if err != nil {
		h.reportText(w, h.textEntry(KindIntroduction, r.PathValue("id"), ""), err)
		writeStoreError(w, err)
		return
	}
	web.WriteJSON(w, http.StatusOK, meta)
}

// setChoice sets Narrate, Text only or Leave out for many chapters with one write of the manifest.
func (h *studioBooks) setChoice(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs    []string    `json:"ids"`
		Choice book.Choice `json:"choice"`
		// OpeningPages says that a review found these front pages, so chapters split out of them later are narrated.
		OpeningPages bool `json:"openingPages"`
	}
	if !web.DecodeJSON(w, r, &in) {
		return
	}
	set := h.store.SetChoice
	if in.OpeningPages {
		set = h.store.SetFrontPages
	}
	if err := set(r.PathValue("id"), in.IDs, in.Choice); err != nil {
		writeStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *studioBooks) mergeNext(w http.ResponseWriter, r *http.Request) {
	entry := h.textEntry(KindMerge, r.PathValue("id"), r.PathValue("cid"))
	err := h.store.MergeNext(r.PathValue("id"), r.PathValue("cid"))
	h.reportText(w, entry, err)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// splitMany and splitBulk answer how many of the places asked for did not become a chapter: a cut with nothing but
// scene breaks before it is left out.
func (h *studioBooks) splitMany(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Paragraphs []int `json:"paragraphs"`
	}
	if !web.DecodeJSON(w, r, &in) {
		return
	}
	entry := h.textEntry(KindSplit, r.PathValue("id"), r.PathValue("cid"))
	created, err := h.store.SplitMany(r.PathValue("id"), r.PathValue("cid"), in.Paragraphs)
	entry.Count = len(created)
	h.reportText(w, entry, err)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	web.WriteJSON(w, http.StatusCreated, map[string]any{"created": created, "skipped": distinct(in.Paragraphs) - len(created)})
}

func (h *studioBooks) scan(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Pattern string `json:"pattern"`
	}
	if !web.DecodeJSON(w, r, &in) {
		return
	}
	found, err := h.store.Scan(r.Context(), r.PathValue("id"), in.Pattern)
	if err != nil {
		if r.Context().Err() != nil {
			return // the author left the page; nobody reads the answer
		}
		writeStoreError(w, err)
		return
	}
	web.WriteJSON(w, http.StatusOK, found)
}

// refuseText answers 409 and returns true while narration, or with publishToo a publish, of the Book runs. A
// refused change of text is a Warning in the Console.
func (h *studioBooks) refuseText(w http.ResponseWriter, kind, id, cid string, publishToo bool) bool {
	var err error
	switch {
	case h.narrating != nil && h.narrating(id):
		err = errNarrating
	case publishToo && h.publishing != nil && h.publishing(id):
		err = errPublishing
	default:
		return false
	}
	h.reportText(w, h.textEntry(kind, id, cid), err)
	web.WriteError(w, http.StatusConflict, err.Error())
	return true
}

func (h *studioBooks) splitBulk(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Cuts  []book.ChapterCuts `json:"cuts"`
		First *book.FirstChange  `json:"first"`
	}
	if !web.DecodeJSON(w, r, &in) || h.refuseText(w, KindBulkSplit, r.PathValue("id"), "", false) {
		return
	}
	asked := 0
	for _, c := range in.Cuts {
		places := map[[2]int]bool{}
		for _, p := range c.Paragraphs {
			places[[2]int{p, 0}] = true
		}
		for _, cut := range c.Cuts {
			places[[2]int{cut.Paragraph, cut.Offset}] = true
		}
		asked += len(places)
	}
	created, err := h.store.SplitBulk(r.PathValue("id"), in.Cuts, in.First)
	entry := h.textEntry(KindBulkSplit, r.PathValue("id"), "")
	entry.Count = created
	h.reportText(w, entry, err)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	web.WriteJSON(w, http.StatusOK, map[string]int{"created": created, "skipped": asked - created})
}

func (h *studioBooks) undoSplit(w http.ResponseWriter, r *http.Request) {
	if h.refuseText(w, KindBulkUndone, r.PathValue("id"), "", false) {
		return
	}
	restored, skipped, err := h.store.UndoSplit(r.PathValue("id"))
	entry := h.textEntry(KindBulkUndone, r.PathValue("id"), "")
	entry.Count, entry.Skipped = restored, skipped
	h.reportText(w, entry, err)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	web.WriteJSON(w, http.StatusOK, map[string]int{"restored": restored, "skipped": skipped})
}

// writeStoreError maps store and importer errors to HTTP statuses without leaking internals.
func writeStoreError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, book.ErrNotFound):
		web.WriteError(w, http.StatusNotFound, "not found")
	case errors.Is(err, book.ErrInvalid):
		web.WriteError(w, http.StatusBadRequest, strings.TrimPrefix(err.Error(), book.ErrInvalid.Error()+": "))
	case errors.Is(err, book.ErrConflict):
		web.WriteError(w, http.StatusConflict, strings.TrimPrefix(err.Error(), book.ErrConflict.Error()+": "))
	default:
		log.Printf("studio books: %v", err)
		noteFailure(w, err)
		web.WriteError(w, http.StatusInternalServerError, "internal error")
	}
}

func speedOrDefault(s float64) float64 {
	if s == 0 {
		return book.DefaultSpeed
	}
	return s
}

// writeStoreErrorIfKnown answers book-store errors (not found, invalid) and reports whether it did.
func writeStoreErrorIfKnown(w http.ResponseWriter, err error) bool {
	if errors.Is(err, book.ErrNotFound) || errors.Is(err, book.ErrInvalid) {
		writeStoreError(w, err)
		return true
	}
	return false
}

func nonNilContributors(c []book.Contributor) []book.Contributor {
	if c == nil {
		return []book.Contributor{}
	}
	return c
}

// distinct counts the different numbers.
func distinct(numbers []int) int {
	seen := map[int]bool{}
	for _, n := range numbers {
		seen[n] = true
	}
	return len(seen)
}
