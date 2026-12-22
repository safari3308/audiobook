package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"mime"
	"net"
	"net/http"
	"os"
	"path"
	"strings"
	"time"

	"github.com/safari3308/audiobook/internal/library"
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
			DurationSeconds: m.DurationSeconds, PublishedAt: m.PublishedAt, ChapterCount: len(m.Chapters),
		})
	}
	w.Header().Set("Cache-Control", "private, no-store")
	writeJSON(w, http.StatusOK, items)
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

// file serves one published file: from disk with Range support, or by redirecting to a short-lived
// presigned URL when the Library lives in object storage.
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
	fh, err := os.Open(loc.Path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeError(w, http.StatusNotFound, "not found")
			return
		}
		log.Printf("library: open file: %v", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	defer fh.Close()
	st, err := fh.Stat()
	if err != nil || st.IsDir() {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	w.Header().Set("Content-Type", contentType(p))
	w.Header().Set("Cache-Control", "private, no-cache") // revalidated with If-Modified-Since
	http.ServeContent(w, r, path.Base(p), st.ModTime(), fh)
}

func contentType(p string) string {
	switch path.Ext(p) {
	case ".m4a":
		return "audio/mp4"
	case ".json":
		return "application/json"
	}
	if t := mime.TypeByExtension(path.Ext(p)); t != "" {
		return t
	}
	return "application/octet-stream"
}
