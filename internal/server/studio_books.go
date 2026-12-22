package server

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"

	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/importer"
	"github.com/safari3308/audiobook/internal/narrate"
)

const maxJSONBody = 1 << 20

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
}

type chapterResponse struct {
	book.ChapterMeta
	Paragraphs []book.Paragraph `json:"paragraphs"`
}

func summarize(m book.Manifest) bookSummary {
	return bookSummary{
		ID: m.ID, Title: m.Title, Author: m.Author, Language: m.Language, SourceFormat: m.SourceFormat,
		SourceFileName: m.SourceFileName, HasCover: m.Cover != "", Voice: m.Voice, Speed: speedOrDefault(m.Speed), ChapterCount: len(m.Chapters),
		CreatedAt: m.CreatedAt.Format("2006-01-02T15:04:05Z07:00"), UpdatedAt: m.UpdatedAt.Format("2006-01-02T15:04:05Z07:00"),
	}
}

// registerStudioBooks adds the book routes. narrating reports whether a narration job is running for a
// book; structure changes in bulk are refused while it is.
func registerStudioBooks(mux *http.ServeMux, store *book.Store, jobs studioJobs) {
	h := &studioBooks{store: store, studioJobs: jobs}
	mux.HandleFunc("POST /api/studio/books", h.upload)
	mux.HandleFunc("GET /api/studio/books", h.list)
	mux.HandleFunc("GET /api/studio/books/{id}", h.get)
	mux.HandleFunc("PUT /api/studio/books/{id}", h.updateMetadata)
	mux.HandleFunc("DELETE /api/studio/books/{id}", h.remove)
	mux.HandleFunc("GET /api/studio/books/{id}/cover", h.cover)
	mux.HandleFunc("PUT /api/studio/books/{id}/cover", h.setCover)
	mux.HandleFunc("DELETE /api/studio/books/{id}/cover", h.removeCover)
	mux.HandleFunc("PATCH /api/studio/books/{id}/chapters", h.setExcluded)
	mux.HandleFunc("GET /api/studio/books/{id}/chapters/{cid}", h.chapter)
	mux.HandleFunc("DELETE /api/studio/books/{id}/chapters/{cid}", h.deleteChapter)
	mux.HandleFunc("POST /api/studio/books/{id}/introduction", h.addIntroduction)
	mux.HandleFunc("PATCH /api/studio/books/{id}/chapters/{cid}", h.updateChapter)
	mux.HandleFunc("POST /api/studio/books/{id}/chapters/{cid}/merge-next", h.mergeNext)
	mux.HandleFunc("POST /api/studio/books/{id}/chapters/{cid}/split", h.split)
	mux.HandleFunc("POST /api/studio/books/{id}/chapters/{cid}/split-many", h.splitMany)
	mux.HandleFunc("POST /api/studio/books/{id}/scan", h.scan)
	mux.HandleFunc("POST /api/studio/books/{id}/split-bulk", h.splitBulk)
	mux.HandleFunc("POST /api/studio/books/{id}/split-bulk/undo", h.undoSplit)
	mux.HandleFunc("PUT /api/studio/books/{id}/chapters/{cid}/paragraphs/{n}", h.editParagraph)
	mux.HandleFunc("DELETE /api/studio/books/{id}/chapters/{cid}/paragraphs/{n}", h.deleteParagraph)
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
}

type studioBooks struct {
	store *book.Store
	studioJobs
}

func (h *studioBooks) upload(w http.ResponseWriter, r *http.Request) {
	select {
	case importSlots <- struct{}{}:
		defer func() { <-importSlots }()
	default:
		writeError(w, http.StatusServiceUnavailable, "another import is running; try again in a moment")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, importer.MaxUploadBytes+(1<<20))
	mr, err := r.MultipartReader()
	if err != nil {
		writeError(w, http.StatusBadRequest, "expected a multipart upload with a \"file\" field")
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
			writeUploadError(w, err)
			return
		}
		if part.FormName() != "file" {
			continue
		}
		name = part.FileName()
		data, err = readPart(part)
		if err != nil {
			writeUploadError(w, err)
			return
		}
		break
	}
	if name == "" || len(data) == 0 {
		writeError(w, http.StatusBadRequest, "no file was uploaded")
		return
	}
	nb, err := importer.Import(name, data)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	m, err := h.store.Create(nb)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, summarize(m))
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
		writeError(w, http.StatusRequestEntityTooLarge, "the file is larger than 100 MB")
		return
	}
	writeError(w, http.StatusBadRequest, "could not read the upload")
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
	writeJSON(w, http.StatusOK, out)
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
	writeJSON(w, http.StatusOK, bookDetail{bookSummary: summarize(m), Chapters: stats, Contributors: nonNilContributors(m.Contributors), Credits: m.Credits, UndoSplit: h.store.HasUndo(m.ID)})
}

func (h *studioBooks) updateMetadata(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Title    string `json:"title"`
		Author   string `json:"author"`
		Language string `json:"language"`
		// Omitted keeps the Book's value; an empty list or string clears it.
		Contributors *[]book.Contributor `json:"contributors"`
		Credits      *string             `json:"credits"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	m, err := h.store.Update(r.PathValue("id"), book.MetadataUpdate{
		Title: in.Title, Author: in.Author, Language: in.Language, Contributors: in.Contributors, Credits: in.Credits,
	})
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, summarize(m))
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
		writeError(w, http.StatusRequestEntityTooLarge, "the cover is too large")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, "could not read the cover")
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

func (h *studioBooks) chapter(w http.ResponseWriter, r *http.Request) {
	meta, content, err := h.store.Chapter(r.PathValue("id"), r.PathValue("cid"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, chapterResponse{ChapterMeta: meta, Paragraphs: content.Paragraphs})
}

func (h *studioBooks) updateChapter(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Title    *string `json:"title"`
		Excluded *bool   `json:"excluded"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	meta, err := h.store.UpdateChapter(r.PathValue("id"), r.PathValue("cid"), in.Title, in.Excluded)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, meta)
}

// deleteChapter removes one chapter with its text and audio. It cannot be undone.
func (h *studioBooks) deleteChapter(w http.ResponseWriter, r *http.Request) {
	id, cid := r.PathValue("id"), r.PathValue("cid")
	if h.busy(w, id) {
		return
	}
	if h.publishing != nil && h.publishing(id) {
		writeError(w, http.StatusConflict, "a publish of this book is running; wait for it to finish")
		return
	}
	remove := h.store.DeleteChapter
	if h.studioJobs.deleteChapter != nil {
		remove = h.studioJobs.deleteChapter
	}
	switch err := remove(id, cid); {
	case errors.Is(err, narrate.ErrBusy):
		writeError(w, http.StatusConflict, "a narration job is running for this book; wait for it to finish")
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
	if r.ContentLength != 0 && !decodeJSON(w, r, &in) {
		return
	}
	meta, err := h.store.AddIntroduction(r.PathValue("id"), in.VoiceName)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, meta)
}

// setExcluded includes or excludes many chapters with one write of the manifest.
func (h *studioBooks) setExcluded(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs      []string `json:"ids"`
		Excluded *bool    `json:"excluded"`
		// OpeningPages excludes front pages the review found, so chapters split out of them later are included.
		OpeningPages bool `json:"openingPages"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	if in.Excluded == nil {
		writeError(w, http.StatusBadRequest, "excluded is required")
		return
	}
	var err error
	if in.OpeningPages && *in.Excluded {
		err = h.store.ExcludeFrontPages(r.PathValue("id"), in.IDs)
	} else {
		err = h.store.SetExcluded(r.PathValue("id"), in.IDs, *in.Excluded)
	}
	if err != nil {
		writeStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *studioBooks) mergeNext(w http.ResponseWriter, r *http.Request) {
	if err := h.store.MergeNext(r.PathValue("id"), r.PathValue("cid")); err != nil {
		writeStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *studioBooks) split(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Paragraph int    `json:"paragraph"`
		Title     string `json:"title"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	meta, err := h.store.Split(r.PathValue("id"), r.PathValue("cid"), in.Paragraph, in.Title)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, meta)
}

// splitMany and splitBulk answer "skipped": 0 because every cut now makes a chapter; the field stays for the UI.
func (h *studioBooks) splitMany(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Paragraphs []int `json:"paragraphs"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	created, err := h.store.SplitMany(r.PathValue("id"), r.PathValue("cid"), in.Paragraphs)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"created": created, "skipped": 0})
}

func (h *studioBooks) scan(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Pattern string `json:"pattern"`
	}
	if !decodeJSON(w, r, &in) {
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
	writeJSON(w, http.StatusOK, found)
}

func (h *studioBooks) busy(w http.ResponseWriter, id string) bool {
	if h.narrating != nil && h.narrating(id) {
		writeError(w, http.StatusConflict, "a narration job is running for this book; wait for it to finish")
		return true
	}
	return false
}

func (h *studioBooks) splitBulk(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Cuts  []book.ChapterCuts `json:"cuts"`
		First *book.FirstChange  `json:"first"`
	}
	if !decodeJSON(w, r, &in) || h.busy(w, r.PathValue("id")) {
		return
	}
	created, err := h.store.SplitBulk(r.PathValue("id"), in.Cuts, in.First)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"created": created, "skipped": 0})
}

func (h *studioBooks) undoSplit(w http.ResponseWriter, r *http.Request) {
	if h.busy(w, r.PathValue("id")) {
		return
	}
	restored, skipped, err := h.store.UndoSplit(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"restored": restored, "skipped": skipped})
}

func (h *studioBooks) editParagraph(w http.ResponseWriter, r *http.Request) {
	n, ok := paragraphIndex(w, r)
	if !ok {
		return
	}
	var in struct {
		Text string `json:"text"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	if err := h.store.EditParagraph(r.PathValue("id"), r.PathValue("cid"), n, in.Text); err != nil {
		writeStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *studioBooks) deleteParagraph(w http.ResponseWriter, r *http.Request) {
	n, ok := paragraphIndex(w, r)
	if !ok {
		return
	}
	if err := h.store.DeleteParagraph(r.PathValue("id"), r.PathValue("cid"), n); err != nil {
		writeStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func paragraphIndex(w http.ResponseWriter, r *http.Request) (int, bool) {
	n, err := strconv.Atoi(r.PathValue("n"))
	if err != nil || n < 0 {
		writeError(w, http.StatusBadRequest, "paragraph index must be a non-negative number")
		return 0, false
	}
	return n, true
}

func decodeJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxJSONBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return false
	}
	return true
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// writeStoreError maps store and importer errors to HTTP statuses without leaking internals.
func writeStoreError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, book.ErrNotFound):
		writeError(w, http.StatusNotFound, "not found")
	case errors.Is(err, book.ErrInvalid):
		writeError(w, http.StatusBadRequest, strings.TrimPrefix(err.Error(), book.ErrInvalid.Error()+": "))
	case errors.Is(err, book.ErrConflict):
		writeError(w, http.StatusConflict, strings.TrimPrefix(err.Error(), book.ErrConflict.Error()+": "))
	default:
		log.Printf("studio books: %v", err)
		writeError(w, http.StatusInternalServerError, "internal error")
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
