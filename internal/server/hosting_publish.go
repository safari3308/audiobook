package server

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"

	"github.com/safari3308/audiobook/internal/library"
)

const publishBase = "/api/publish/v1"

// registerHostingPublish adds the publish-receive routes. Every route needs the bearer token.
func registerHostingPublish(mux *http.ServeMux, lib library.Storage, token string) {
	h := &hostingPublish{lib: lib, tokenDigest: sha256.Sum256([]byte(token))}
	route := func(pattern string, fn http.HandlerFunc) { mux.HandleFunc(pattern, h.auth(fn)) }
	route("GET "+publishBase+"/books", h.list)
	route("GET "+publishBase+"/books/{id}", h.get)
	route("POST "+publishBase+"/books/{id}/plan", h.plan)
	route("PUT "+publishBase+"/books/{id}/files/{path...}", h.put)
	route("POST "+publishBase+"/books/{id}/commit", h.commit)
	route("DELETE "+publishBase+"/books/{id}", h.remove)
}

type hostingPublish struct {
	lib         library.Storage
	tokenDigest [32]byte
}

// auth checks the bearer token in constant time (digests make the compared lengths equal).
func (h *hostingPublish) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		digest := sha256.Sum256([]byte(got))
		if !ok || subtle.ConstantTimeCompare(digest[:], h.tokenDigest[:]) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="publish"`)
			writeError(w, http.StatusUnauthorized, "invalid or missing publish token")
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		next(w, r)
	}
}

func (h *hostingPublish) list(w http.ResponseWriter, _ *http.Request) {
	books, err := h.lib.List()
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, books)
}

func (h *hostingPublish) get(w http.ResponseWriter, r *http.Request) {
	info, err := h.lib.Get(r.PathValue("id"))
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, info)
}

// decodePackage reads a plan or commit body. These describe every file of a Book, so they may be larger than
// the bodies decodeJSON accepts on every other route.
func decodePackage(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, library.MaxPackageBytes))
	dec.DisallowUnknownFields()
	err := dec.Decode(v)
	var tooBig *http.MaxBytesError
	switch {
	case errors.As(err, &tooBig):
		writeError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("the book is too large to publish: its manifest and file list may be at most %d MB", library.MaxPackageBytes>>20))
	case err != nil:
		writeError(w, http.StatusBadRequest, "invalid JSON body")
	}
	return err == nil
}

func (h *hostingPublish) plan(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Files     []library.File `json:"files"`
		Overwrite bool           `json:"overwrite"`
	}
	if !decodePackage(w, r, &in) {
		return
	}
	res, err := h.lib.Plan(r.PathValue("id"), in.Files, in.Overwrite)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *hostingPublish) put(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, library.MaxAudioBytes+1)
	err := h.lib.Put(r.PathValue("id"), r.PathValue("path"), r.Header.Get("X-Content-SHA256"), r.Body)
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) {
		writeError(w, http.StatusRequestEntityTooLarge, "the file is too large")
		return
	}
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *hostingPublish) commit(w http.ResponseWriter, r *http.Request) {
	var in library.CommitRequest
	if !decodePackage(w, r, &in) {
		return
	}
	sum, err := h.lib.Commit(r.PathValue("id"), in.Manifest, in.Files, in.Overwrite)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sum)
}

func (h *hostingPublish) remove(w http.ResponseWriter, r *http.Request) {
	if err := h.lib.Delete(r.PathValue("id")); err != nil {
		writeLibraryError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func writeLibraryError(w http.ResponseWriter, err error) {
	var ex *library.ExistsError
	switch {
	case errors.As(err, &ex):
		writeJSON(w, http.StatusConflict, map[string]any{"error": "this book is already published", "existing": ex.Existing})
	case errors.Is(err, library.ErrUnsupported):
		writeError(w, http.StatusBadRequest, "this storage takes uploads directly; use the upload URLs from the plan")
	case errors.Is(err, library.ErrNotFound):
		writeError(w, http.StatusNotFound, "not found")
	case errors.Is(err, library.ErrInvalid):
		writeError(w, http.StatusBadRequest, strings.TrimPrefix(err.Error(), library.ErrInvalid.Error()+": "))
	case errors.Is(err, library.ErrConflict):
		writeError(w, http.StatusConflict, strings.TrimPrefix(err.Error(), library.ErrConflict.Error()+": "))
	default:
		log.Printf("hosting publish: %v", err)
		writeError(w, http.StatusInternalServerError, "internal error")
	}
}
