package hosting

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/safari3308/audiobook/internal/library"
	"github.com/safari3308/audiobook/internal/server/web"
	"github.com/safari3308/audiobook/internal/storage"
)

const libraryBase = "/api/library"

// registerHostingLibrary adds the Listener routes: the Library listing, one Book's manifest and its files.
// Until sign-in exists they answer 401 unless the loopback-only development flag is set.
func registerHostingLibrary(mux *http.ServeMux, lib library.Storage, guard guardFunc) {
	h := &hostingLibrary{lib: lib}
	plain := func(fn http.HandlerFunc) http.HandlerFunc {
		return guard(func(w http.ResponseWriter, r *http.Request, _ string) { fn(w, r) })
	}
	mux.HandleFunc("GET "+libraryBase, plain(h.list))
	mux.HandleFunc("GET "+libraryBase+"/books/{id}", plain(h.manifest))
	mux.HandleFunc("GET "+libraryBase+"/books/{id}/files/{path...}", plain(h.file))
}

func loopbackHost(hostport string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}

type hostingLibrary struct{ lib library.Storage }

type libraryItem struct {
	ID              string    `json:"id"`
	Title           string    `json:"title"`
	Author          string    `json:"author"`
	Language        string    `json:"language"`
	Cover           string    `json:"cover,omitempty"`
	Series          string    `json:"series,omitempty"`
	SeriesIndex     float64   `json:"seriesIndex,omitempty"`
	DurationSeconds float64   `json:"durationSeconds"`
	PublishedAt     time.Time `json:"publishedAt"`
	ChapterCount    int       `json:"chapterCount"`
}

func (h *hostingLibrary) list(w http.ResponseWriter, _ *http.Request) {
	books, err := h.lib.List()
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	items := make([]libraryItem, 0, len(books))
	for _, b := range books {
		info, err := h.lib.Get(b.ID)
		if err != nil {
			continue // unpublished while listing
		}
		m := info.Manifest
		items = append(items, libraryItem{
			ID: m.ID, Title: m.Title, Author: m.Author, Language: m.Language, Cover: m.Cover,
			Series: m.Series, SeriesIndex: m.SeriesIndex,
			DurationSeconds: m.DurationSeconds, PublishedAt: m.PublishedAt, ChapterCount: len(m.Chapters),
		})
	}
	w.Header().Set("Cache-Control", "private, no-store")
	web.WriteJSON(w, http.StatusOK, items)
}

func (h *hostingLibrary) manifest(w http.ResponseWriter, r *http.Request) {
	info, err := h.lib.Get(r.PathValue("id"))
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	data, err := json.Marshal(info.Manifest)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	// Megabytes for a long Book, and the reader asks for it on every screen: the phone keeps its copy and gets
	// a 304 until the Book is published again.
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "private, no-cache")
	w.Header().Set("ETag", fmt.Sprintf(`"%x"`, sha256.Sum256(data)))
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(data))
}

type streamOpener interface {
	OpenStream(id, path string) (library.StreamFile, error)
}

// file serves one published file: by redirecting to a short-lived presigned URL when the Storage
// supports direct downloads, from disk with Range support for legacy fs, or by streaming from the
// storage driver with Range support for drivers without signed URLs.
func (h *hostingLibrary) file(w http.ResponseWriter, r *http.Request) {
	id, p := r.PathValue("id"), r.PathValue("path")
	loc, err := h.lib.Locate(id, p)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	if loc.URL != "" {
		w.Header().Set("Cache-Control", "private, max-age=300")
		http.Redirect(w, r, loc.URL, http.StatusFound)
		return
	}
	if loc.Path == "" {
		h.streamDriverFile(w, r, id, p)
		return
	}
	fh, err := os.Open(loc.Path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			web.WriteError(w, http.StatusNotFound, "not found")
			return
		}
		log.Printf("library: open file: %v", err)
		web.WriteError(w, http.StatusInternalServerError, "internal error")
		return
	}
	defer fh.Close()
	st, err := fh.Stat()
	if err != nil || st.IsDir() {
		web.WriteError(w, http.StatusNotFound, "not found")
		return
	}
	w.Header().Set("Content-Type", library.ContentType(p))
	w.Header().Set("Cache-Control", "private, no-cache") // revalidated with If-Modified-Since
	http.ServeContent(w, r, path.Base(p), st.ModTime(), fh)
}

func (h *hostingLibrary) streamDriverFile(w http.ResponseWriter, r *http.Request, id, p string) {
	opener, ok := h.lib.(streamOpener)
	if !ok {
		web.WriteError(w, http.StatusInternalServerError, "internal error")
		return
	}
	sf, err := opener.OpenStream(id, p)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	etag := `"` + sf.File.SHA256 + `"`
	if etagMatches(r.Header.Get("If-None-Match"), etag) {
		w.Header().Set("ETag", etag)
		w.Header().Set("Cache-Control", "private, no-cache")
		w.WriteHeader(http.StatusNotModified)
		return
	}

	size := sf.File.Size
	var rg *storage.Range
	status := http.StatusOK
	contentLen := size
	contentRange := ""
	if raw := r.Header.Get("Range"); raw != "" {
		ifMatch := r.Header.Get("If-Range")
		if ifMatch == "" || ifMatch == etag {
			start, end, state := parseSingleRange(raw, size)
			switch state {
			case rangeUnsatisfiable:
				w.Header().Set("Cache-Control", "private, no-cache")
				w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", size))
				w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
				return
			case rangeOK:
				rg = &storage.Range{Start: start, End: end}
				status = http.StatusPartialContent
				contentLen = end - start + 1
				contentRange = fmt.Sprintf("bytes %d-%d/%d", start, end, size)
			}
		}
	}

	rc, obj, err := sf.Open(r.Context(), rg)
	if err != nil {
		switch {
		case errors.Is(err, storage.ErrNotFound):
			web.WriteError(w, http.StatusNotFound, "not found")
		case errors.Is(err, storage.ErrInvalidRange):
			w.Header().Set("Cache-Control", "private, no-cache")
			w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", size))
			w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
		default:
			writeLibraryError(w, err)
		}
		return
	}
	defer rc.Close()

	w.Header().Set("ETag", etag)
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Content-Type", sf.ContentType)
	w.Header().Set("Cache-Control", "private, no-cache")
	if contentRange != "" {
		w.Header().Set("Content-Range", contentRange)
	}
	if !obj.LastModified.IsZero() {
		w.Header().Set("Last-Modified", obj.LastModified.UTC().Format(http.TimeFormat))
	}
	w.Header().Set("Content-Length", strconv.FormatInt(contentLen, 10))
	w.WriteHeader(status)
	if r.Method == http.MethodHead {
		return
	}
	_, _ = io.Copy(w, rc)
}

type rangeState int

const (
	rangeIgnore rangeState = iota
	rangeOK
	rangeUnsatisfiable
)

// parseSingleRange parses a single HTTP byte range spec (bytes=start-end, bytes=start-, bytes=-suffix).
// Malformed or multi-range headers return rangeIgnore (serve 200 full content, per RFC 9110).
func parseSingleRange(header string, size int64) (start, end int64, state rangeState) {
	spec, ok := strings.CutPrefix(header, "bytes=")
	if !ok || strings.Contains(spec, ",") {
		return 0, 0, rangeIgnore
	}
	spec = strings.TrimSpace(spec)
	sStr, eStr, ok := strings.Cut(spec, "-")
	if !ok {
		return 0, 0, rangeIgnore
	}
	sStr, eStr = strings.TrimSpace(sStr), strings.TrimSpace(eStr)
	if sStr == "" && eStr == "" {
		return 0, 0, rangeIgnore
	}
	if sStr == "" {
		suffix, err := strconv.ParseInt(eStr, 10, 64)
		if err != nil || suffix <= 0 {
			return 0, 0, rangeUnsatisfiable
		}
		if size == 0 {
			return 0, 0, rangeUnsatisfiable
		}
		if suffix >= size {
			return 0, size - 1, rangeOK
		}
		return size - suffix, size - 1, rangeOK
	}
	s, err := strconv.ParseInt(sStr, 10, 64)
	if err != nil || s < 0 {
		return 0, 0, rangeIgnore
	}
	if s >= size {
		return 0, 0, rangeUnsatisfiable
	}
	if eStr == "" {
		return s, size - 1, rangeOK
	}
	e, err := strconv.ParseInt(eStr, 10, 64)
	if err != nil || e < s {
		return 0, 0, rangeIgnore
	}
	if e >= size {
		e = size - 1
	}
	return s, e, rangeOK
}

func etagMatches(header, etag string) bool {
	if header == "" {
		return false
	}
	for part := range strings.SplitSeq(header, ",") {
		p := strings.TrimSpace(part)
		if p == "*" || p == etag || strings.TrimPrefix(p, "W/") == etag {
			return true
		}
	}
	return false
}
