package studio

import (
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/safari3308/audiobook/internal/activity"
	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/export"
	"github.com/safari3308/audiobook/internal/server/web"
)

// registerStudioExport adds the EPUB Export routes (ADR-0007). n is optional: without narration there is
// no stale-audio warning.
func registerStudioExport(mux router, store *book.Store, n *Narration, log *activity.Log) {
	h := &studioExport{store: store, n: n, log: log}
	mux.HandleFunc("GET /api/studio/books/{id}/export/check", h.check)
	mux.HandleFunc("GET /api/studio/books/{id}/export.epub", h.download)
}

type studioExport struct {
	store *book.Store
	n     *Narration
	log   *activity.Log
}

func (h *studioExport) report(bookID string, e activity.Entry) {
	e.Source, e.BookID = activity.SourceExport, bookID
	h.log.Report(e)
}

func includeExcluded(r *http.Request) bool {
	v := r.URL.Query().Get("includeExcluded")
	return v == "1" || v == "true"
}

// check says what an Export would contain and what to look at first. It never blocks an Export.
func (h *studioExport) check(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	m, err := h.store.Get(id)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	include := includeExcluded(r)
	stale := 0
	if h.n != nil {
		statuses, err := h.n.Manager.Chapters(id)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		selected := map[string]bool{}
		for _, c := range export.Selected(m, include) {
			// Only Chapters to narrate are expected to have current audio.
			selected[c.ID] = c.Choice() == book.Narrate
		}
		for _, st := range statuses {
			if selected[st.ID] && st.State == "stale" {
				stale++
			}
		}
	}
	web.WriteJSON(w, http.StatusOK, export.Check(m, include, stale))
}

// download streams the EPUB. Nothing is written to the Book or to Hosting.
func (h *studioExport) download(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	m, err := h.store.Get(id)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	include := includeExcluded(r)
	chapters := len(export.Selected(m, include))
	if chapters == 0 {
		h.report(id, activity.Entry{Kind: KindExportFailed, Level: activity.Error, Error: "no chapters to export"})
		web.WriteError(w, http.StatusBadRequest, "no chapters to export; every chapter is set to Leave out")
		return
	}
	src := export.Source{
		Manifest: m,
		Chapter: func(cid string) (book.ChapterContent, error) {
			return h.store.ChapterContent(id, cid)
		},
		Cover: func() ([]byte, string, bool, error) {
			p, err := h.store.CoverPath(id)
			if err != nil {
				return nil, "", false, nil // no cover
			}
			data, err := os.ReadFile(p)
			return data, filepath.Ext(p), err == nil, err
		},
	}
	name := exportFileName(m.Title)
	hd := w.Header()
	hd.Set("Content-Type", "application/epub+zip")
	hd.Set("Cache-Control", "no-store")
	hd.Set("Content-Disposition", `attachment; filename="`+asciiName(name)+`"; filename*=UTF-8''`+url.PathEscape(name))
	// Once bytes are sent a failure cannot change the status. Ending the response normally would hand the
	// browser a truncated zip as if it were complete, so abort the connection and the download fails.
	out := &countingWriter{to: w}
	if err := export.Write(out, src, export.Options{IncludeExcluded: include}); err != nil {
		log.Printf("studio export %s: %v", id, err)
		// A browser that stopped the download is not a failure of the Export.
		if out.err != nil || r.Context().Err() != nil {
			h.report(id, activity.Entry{Kind: KindExportCancelled, Level: activity.Warning})
		} else {
			h.report(id, activity.Entry{Kind: KindExportFailed, Level: activity.Error, Error: err.Error()})
		}
		panic(http.ErrAbortHandler)
	}
	if r.Method != http.MethodHead {
		h.report(id, activity.Entry{Kind: KindExportDone, Count: chapters, Bytes: out.n})
	}
}

// countingWriter counts what was sent and keeps why sending failed.
type countingWriter struct {
	to  io.Writer
	n   int64
	err error
}

func (c *countingWriter) Write(p []byte) (int, error) {
	n, err := c.to.Write(p)
	c.n += int64(n)
	if err != nil {
		c.err = err
	}
	return n, err
}

// exportFileName turns a title into a file name: letters, digits and a few separators, spaces as dashes.
func exportFileName(title string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.TrimSpace(title) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
			dash = false
		case !dash && b.Len() > 0:
			b.WriteByte('-')
			dash = true
		}
	}
	name := strings.Trim(b.String(), "-")
	if r := []rune(name); len(r) > 80 {
		name = strings.Trim(string(r[:80]), "-")
	}
	if name == "" {
		name = "book"
	}
	return name + ".epub"
}

// asciiName is the fallback file name for clients that ignore filename*.
func asciiName(name string) string {
	var b strings.Builder
	for _, r := range name {
		if r < 0x80 && r >= 0x20 && r != '"' && r != '\\' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	return b.String()
}
