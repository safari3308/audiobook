package hosting

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/safari3308/audiobook/internal/library"
	"github.com/safari3308/audiobook/internal/pairing"
	"github.com/safari3308/audiobook/internal/server/web"
)

const publishBase = "/api/publish/v1"

// studioTokens checks and revokes the tokens of paired Studios.
type studioTokens interface {
	Use(ctx context.Context, token string) (time.Time, error)
	RevokeToken(ctx context.Context, token string) (bool, error)
}

// registerHostingPublish adds the publish-receive routes. Every route needs a bearer token: the shared one,
// when it is set, or a Studio Token, when tokens is not nil.
func registerHostingPublish(mux *http.ServeMux, lib library.Storage, shared string, tokens studioTokens, events *AdminEvents) {
	h := &hostingPublish{lib: lib, hasShared: shared != "", sharedDigest: sha256.Sum256([]byte(shared)), tokens: tokens, events: events}
	route := func(pattern string, fn http.HandlerFunc) { mux.HandleFunc(pattern, h.auth(fn)) }
	route("GET "+publishBase+"/storages", h.storages)
	route("GET "+publishBase+"/books", h.list)
	route("GET "+publishBase+"/books/{id}", h.get)
	route("GET "+publishBase+"/books/{id}/frees", h.frees)
	route("POST "+publishBase+"/books/{id}/plan", h.plan)
	route("PUT "+publishBase+"/books/{id}/files/{path...}", h.put)
	route("POST "+publishBase+"/books/{id}/commit", h.commit)
	route("DELETE "+publishBase+"/books/{id}", h.remove)
	// The token that sends the request: whether it is still accepted, and giving it up.
	route("GET "+publishBase+"/token", h.checkToken)
	route("DELETE "+publishBase+"/token", h.revokeToken)
}

type hostingPublish struct {
	lib library.Storage
	// hasShared keeps an empty shared token from matching an empty one in a request.
	hasShared    bool
	sharedDigest [32]byte
	tokens       studioTokens
	events       *AdminEvents
}

func bearerToken(r *http.Request) string {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		return ""
	}
	return token
}

// accepts checks a token: the shared one in constant time (digests make the compared lengths equal), else a
// Studio Token, whose use is noted.
func (h *hostingPublish) accepts(ctx context.Context, token string) (bool, error) {
	if token == "" {
		return false, nil
	}
	digest := sha256.Sum256([]byte(token))
	if h.hasShared && subtle.ConstantTimeCompare(digest[:], h.sharedDigest[:]) == 1 {
		return true, nil
	}
	if h.tokens == nil {
		return false, nil
	}
	_, err := h.tokens.Use(ctx, token)
	if errors.Is(err, pairing.ErrUnknown) {
		return false, nil
	}
	return err == nil, err
}

func (h *hostingPublish) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ok, err := h.accepts(r.Context(), bearerToken(r))
		if err != nil {
			log.Printf("hosting publish: %v", err)
			web.WriteError(w, http.StatusInternalServerError, "internal error")
			return
		}
		if !ok {
			w.Header().Set("WWW-Authenticate", `Bearer realm="publish"`)
			web.WriteError(w, http.StatusUnauthorized, "invalid or missing publish token")
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		next(w, r)
	}
}

func (h *hostingPublish) checkToken(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

func (h *hostingPublish) revokeToken(w http.ResponseWriter, r *http.Request) {
	revoked := false
	if h.tokens != nil {
		var err error
		if revoked, err = h.tokens.RevokeToken(r.Context(), bearerToken(r)); err != nil {
			log.Printf("hosting publish: %v", err)
			web.WriteError(w, http.StatusInternalServerError, "internal error")
			return
		}
	}
	if !revoked {
		web.WriteError(w, http.StatusBadRequest, "the shared token is switched off on the server, not here")
		return
	}
	h.events.EmitInvalidation(EventStudios)
	w.WriteHeader(http.StatusNoContent)
}

func (h *hostingPublish) list(w http.ResponseWriter, _ *http.Request) {
	books, err := h.lib.List()
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	web.WriteJSON(w, http.StatusOK, books)
}

func (h *hostingPublish) get(w http.ResponseWriter, r *http.Request) {
	info, err := h.lib.Get(r.PathValue("id"))
	if errors.Is(err, library.ErrNotFound) && h.lib.Unread(r.PathValue("id")) {
		err = library.ErrUnread
	}
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	web.WriteJSON(w, http.StatusOK, info)
}

// frees says how much an unpublish of the Book gives back, for Studio's question (spec 037, FR-28).
func (h *hostingPublish) frees(w http.ResponseWriter, r *http.Request) {
	books, err := h.lib.AdminBooks()
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	for _, b := range books {
		if b.ID == r.PathValue("id") {
			web.WriteJSON(w, http.StatusOK, map[string]any{"frees": b.Frees})
			return
		}
	}
	writeLibraryError(w, library.ErrNotFound)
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
		web.WriteError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("the book is too large to publish: its manifest and file list may be at most %d MB", library.MaxPackageBytes>>20))
	case err != nil:
		web.WriteError(w, http.StatusBadRequest, "invalid JSON body")
	}
	return err == nil
}

func (h *hostingPublish) plan(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Files     []library.File `json:"files"`
		Overwrite bool           `json:"overwrite"`
		// AudioStorage is absent from the request of an older Studio.
		AudioStorage string `json:"audioStorage"`
	}
	if !decodePackage(w, r, &in) {
		return
	}
	res, err := h.lib.Plan(r.PathValue("id"), in.Files, in.Overwrite, in.AudioStorage)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	web.WriteJSON(w, http.StatusOK, res)
}

func (h *hostingPublish) put(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, library.MaxAudioBytes+1)
	err := h.lib.Put(r.PathValue("id"), r.PathValue("path"), r.Header.Get("X-Content-SHA256"), r.Body)
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) {
		web.WriteError(w, http.StatusRequestEntityTooLarge, "the file is too large")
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
	sum, err := h.lib.Commit(r.PathValue("id"), in.Manifest, in.Files, in.Overwrite, in.AudioStorage)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	h.events.EmitInvalidation(EventBooks)
	web.WriteJSON(w, http.StatusOK, sum)
}

func (h *hostingPublish) remove(w http.ResponseWriter, r *http.Request) {
	if err := h.lib.Delete(r.PathValue("id")); err != nil {
		writeLibraryError(w, err)
		return
	}
	h.events.EmitInvalidation(EventBooks)
	if h.events != nil {
		h.events.EmitFreeing(h.lib.Freeing())
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *hostingPublish) storages(w http.ResponseWriter, r *http.Request) {
	if sr, ok := h.lib.(stateReporter); ok {
		if err := sr.NotReadyErr(); err != nil {
			writeLibraryError(w, err)
			return
		}
	}
	web.WriteJSON(w, http.StatusOK, h.lib.Storages(r.Context()))
}

func writeLibraryError(w http.ResponseWriter, err error) {
	var nr *library.NotReadyError
	var ex *library.ExistsError
	var se *library.StorageError // its message names the Storage and nothing else
	switch {
	case errors.As(err, &nr):
		web.WriteJSON(w, http.StatusServiceUnavailable, map[string]any{"error": nr.Error(), "code": nr.Code()})
	case errors.As(err, &se) && errors.Is(err, library.ErrStorageFull):
		web.WriteJSON(w, http.StatusInsufficientStorage, map[string]any{"error": se.Error(), "code": "storage_full"})
	case errors.As(err, &se):
		web.WriteJSON(w, http.StatusServiceUnavailable, map[string]any{"error": se.Error(), "code": "storage_unavailable"})
	case errors.As(err, &ex):
		web.WriteJSON(w, http.StatusConflict, map[string]any{"error": "this book is already published", "existing": ex.Existing})
	case errors.Is(err, library.ErrAudioMoving):
		web.WriteJSON(w, http.StatusConflict, map[string]any{"error": strings.TrimPrefix(err.Error(), library.ErrConflict.Error()+": "), "code": "audio_moving"})
	case errors.Is(err, library.ErrUnsupported):
		web.WriteError(w, http.StatusBadRequest, "this storage takes uploads directly; use the upload URLs from the plan")
	case errors.Is(err, library.ErrUnread):
		web.WriteError(w, http.StatusServiceUnavailable, library.ErrUnread.Error())
	case errors.Is(err, library.ErrNotFound):
		web.WriteError(w, http.StatusNotFound, "not found")
	case errors.Is(err, library.ErrInvalid):
		web.WriteError(w, http.StatusBadRequest, strings.TrimPrefix(err.Error(), library.ErrInvalid.Error()+": "))
	case errors.Is(err, library.ErrConflict):
		web.WriteError(w, http.StatusConflict, strings.TrimPrefix(err.Error(), library.ErrConflict.Error()+": "))
	default:
		log.Printf("hosting publish: %v", err)
		web.WriteError(w, http.StatusInternalServerError, "internal error")
	}
}
