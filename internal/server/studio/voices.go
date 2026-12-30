package studio

import (
	"errors"
	"net/http"
	"strings"

	"github.com/safari3308/audiobook/internal/book"
	studiocfg "github.com/safari3308/audiobook/internal/config/studio"
	"github.com/safari3308/audiobook/internal/server/web"
	"github.com/safari3308/audiobook/internal/tts"
)

// registerStudioVoices adds the routes of the added voices, which exist only with an OpenAI-compatible service.
func registerStudioVoices(mux router, store *book.Store, voices *studiocfg.VoiceStore) {
	h := &studioVoices{store: store, voices: voices}
	mux.HandleFunc("POST /api/studio/tts/voices", h.add)
	mux.HandleFunc("PUT /api/studio/tts/voices", h.update)
	mux.HandleFunc("DELETE /api/studio/tts/voices", h.remove)
	mux.HandleFunc("GET /api/studio/tts/voices/usage", h.usage)
}

type studioVoices struct {
	store  *book.Store
	voices *studiocfg.VoiceStore
}

// read takes a voice from the request. The code is in the body, not in the path, since it may hold a slash.
func (h *studioVoices) read(w http.ResponseWriter, r *http.Request) (studiocfg.AddedVoice, bool) {
	var v studiocfg.AddedVoice
	if !web.DecodeJSON(w, r, &v) {
		return v, false
	}
	v.Code, v.Name = strings.TrimSpace(v.Code), strings.TrimSpace(v.Name)
	return v, true
}

func (h *studioVoices) add(w http.ResponseWriter, r *http.Request) {
	if v, ok := h.read(w, r); ok {
		h.saved(w, http.StatusCreated, h.voices.Add(v))
	}
}

func (h *studioVoices) update(w http.ResponseWriter, r *http.Request) {
	if v, ok := h.read(w, r); ok {
		h.saved(w, http.StatusOK, h.voices.Update(v))
	}
}

// remove deletes only the description of the voice. Books that use it keep their audio and the code.
func (h *studioVoices) remove(w http.ResponseWriter, r *http.Request) {
	h.saved(w, http.StatusOK, h.voices.Remove(r.URL.Query().Get("code")))
}

func (h *studioVoices) saved(w http.ResponseWriter, status int, err error) {
	var file *studiocfg.FileError
	switch {
	case err == nil:
		web.WriteJSON(w, status, map[string]bool{"saved": true})
	case errors.Is(err, studiocfg.ErrVoiceExists):
		web.WriteError(w, http.StatusConflict, studiocfg.ErrVoiceExists.Error())
	case errors.Is(err, studiocfg.ErrVoiceUnknown):
		web.WriteError(w, http.StatusNotFound, studiocfg.ErrVoiceUnknown.Error())
	case errors.Is(err, studiocfg.ErrVoiceInvalid):
		web.WriteError(w, http.StatusBadRequest, err.Error())
	case errors.As(err, &file):
		// Not 409, which the form reads as "this code is taken".
		web.WriteError(w, http.StatusUnprocessableEntity, voicesProblem(err))
	default:
		noteFailure(w, err)
		web.WriteError(w, http.StatusInternalServerError, "the voices could not be saved")
	}
}

// voicesProblem says why the settings file could not be used. A FileError names the line and the setting,
// never the content.
func voicesProblem(err error) string {
	var file *studiocfg.FileError
	if errors.As(err, &file) {
		return file.Error()
	}
	return "the added voices could not be read from the settings file"
}

// usage counts the Books whose voice has the code, so removing it can name how many.
func (h *studioVoices) usage(w http.ResponseWriter, r *http.Request) {
	code := r.URL.Query().Get("code")
	books, err := h.store.List()
	if err != nil {
		writeStoreError(w, err)
		return
	}
	n := 0
	for _, b := range books {
		if code != "" && b.Voice == code {
			n++
		}
	}
	web.WriteJSON(w, http.StatusOK, map[string]int{"books": n})
}

// offered reports whether the Book's voice is an added one that speaks its language, and answers when not.
func (h *studioNarration) offered(w http.ResponseWriter, bookID string) bool {
	man, err := h.store.Get(bookID)
	if err != nil {
		writeStoreError(w, err)
		return false
	}
	if man.Voice == "" {
		return true // the job says that a voice is needed
	}
	voices, err := h.n.Voices.List()
	if err != nil {
		web.WriteError(w, http.StatusBadRequest, voicesProblem(err))
		return false
	}
	for _, v := range voices {
		if v.Code == man.Voice && (tts.Voice{Languages: v.Languages}).Supports(man.Language) {
			return true
		}
	}
	web.WriteError(w, http.StatusBadRequest, "the voice of this book is not one of the added voices for its language; choose a voice first")
	return false
}

// writePreviewError says why a sample could not be made, with the service's own message, which the client has
// already cleared of the sent text and the token.
func writePreviewError(w http.ResponseWriter, err error) {
	var se *tts.StatusError
	var fe *tts.FormatError
	switch {
	case errors.Is(err, tts.ErrRefused):
		web.WriteError(w, http.StatusBadGateway, "the TTS service refused the token")
	case errors.As(err, &se) && se.Code == http.StatusBadRequest:
		reason := "the TTS service rejected this voice or text"
		if se.Body != "" {
			reason += ": " + se.Body
		}
		web.WriteError(w, http.StatusBadRequest, reason)
	case errors.As(err, &se), errors.As(err, &fe):
		web.WriteError(w, http.StatusBadGateway, err.Error())
	default:
		web.WriteError(w, http.StatusBadGateway, "the TTS service could not create the preview")
	}
}
