package hosting

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"

	"github.com/safari3308/audiobook/internal/audiomove"
	"github.com/safari3308/audiobook/internal/library"
	"github.com/safari3308/audiobook/internal/server/web"
)

// AudioMoves is the queue of Move Audio.
type AudioMoves interface {
	List(ctx context.Context) ([]audiomove.Move, error)
	AddAll(ctx context.Context, books []string, to, askedBy string) []error
	Continue(ctx context.Context, id int64) error
	Cancel(ctx context.Context, id int64) error
}

// maxMoveBody is enough for every Book of a large Library.
const maxMoveBody = 64 << 10

// moveRefusal is why a move was not taken. Code is for the page to translate (see library.Refusal).
type moveRefusal struct {
	Book    string `json:"book,omitempty"`
	Error   string `json:"error"`
	Code    string `json:"code,omitempty"`
	Storage string `json:"storage,omitempty"`
}

// refusalOf turns an error of the queue into a status and an answer with no internal text in it.
func refusalOf(err error) (int, moveRefusal) {
	code, storage := library.Refusal(err)
	out := moveRefusal{Code: code, Storage: storage}
	var nr *library.NotReadyError
	var se *library.StorageError // its message names the Storage and nothing else
	status := http.StatusConflict
	switch {
	case errors.As(err, &nr):
		status, out.Error, out.Code = http.StatusServiceUnavailable, nr.Error(), nr.Code()
	case errors.Is(err, audiomove.ErrNotFound):
		status, out.Error = http.StatusNotFound, audiomove.ErrNotFound.Error()
	case errors.Is(err, audiomove.ErrState):
		out.Error, out.Code = audiomove.ErrState.Error(), "move_state"
	case errors.As(err, &se):
		status, out.Error = http.StatusServiceUnavailable, se.Error()
		if errors.Is(err, library.ErrStorageFull) {
			status = http.StatusInsufficientStorage
		}
	case errors.Is(err, library.ErrNotFound):
		status, out.Error = http.StatusNotFound, "not found"
	case errors.Is(err, library.ErrUnread):
		status, out.Error = http.StatusServiceUnavailable, library.ErrUnread.Error()
	case errors.Is(err, library.ErrConflict):
		out.Error = strings.TrimPrefix(err.Error(), library.ErrConflict.Error()+": ")
	default:
		log.Printf("hosting audio moves: %v", err)
		status, out.Error = http.StatusInternalServerError, "internal error"
	}
	return status, out
}

// registerHostingAdminMoves adds the Admin routes of Move Audio (spec 037, FR-13 and FR-14).
func registerHostingAdminMoves(mux *http.ServeMux, moves AudioMoves, admin adminFunc, normalizeTo func(string) string) {
	route := func(pattern string, fn func(http.ResponseWriter, *http.Request, string)) {
		mux.HandleFunc(pattern, admin(func(w http.ResponseWriter, r *http.Request, name string) {
			w.Header().Set("Cache-Control", "no-store")
			fn(w, r, name)
		}))
	}
	answer := func(w http.ResponseWriter, err error) {
		if err != nil {
			status, body := refusalOf(err)
			web.WriteJSON(w, status, body)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
	route("GET "+adminBase+"/audio-moves", func(w http.ResponseWriter, r *http.Request, _ string) {
		list, err := moves.List(r.Context())
		if err != nil {
			answer(w, err)
			return
		}
		web.WriteJSON(w, http.StatusOK, map[string]any{"moves": list})
	})
	// Each Book is taken or refused on its own, in the order given.
	route("POST "+adminBase+"/audio-moves", func(w http.ResponseWriter, r *http.Request, name string) {
		var in struct {
			Books []string `json:"books"`
			To    string   `json:"to"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxMoveBody)).Decode(&in); err != nil || len(in.Books) == 0 || in.To == "" {
			web.WriteError(w, http.StatusBadRequest, "name the books and the destination")
			return
		}
		to := in.To
		if normalizeTo != nil {
			to = normalizeTo(to)
		}
		refused := []moveRefusal{}
		// A request that was received is carried out in full, though whoever sent it has gone.
		for i, err := range moves.AddAll(context.WithoutCancel(r.Context()), in.Books, to, name) {
			if err != nil {
				_, why := refusalOf(err)
				why.Book = in.Books[i]
				refused = append(refused, why)
			}
		}
		web.WriteJSON(w, http.StatusOK, map[string]any{"refused": refused})
	})
	id := func(w http.ResponseWriter, r *http.Request, fn func(context.Context, int64) error) {
		n, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil {
			answer(w, audiomove.ErrNotFound)
			return
		}
		answer(w, fn(r.Context(), n))
	}
	route("POST "+adminBase+"/audio-moves/{id}/continue", func(w http.ResponseWriter, r *http.Request, _ string) { id(w, r, moves.Continue) })
	route("DELETE "+adminBase+"/audio-moves/{id}", func(w http.ResponseWriter, r *http.Request, _ string) { id(w, r, moves.Cancel) })
}
