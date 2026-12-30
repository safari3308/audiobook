package studio

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/safari3308/audiobook/internal/book"
	studiocfg "github.com/safari3308/audiobook/internal/config/studio"
	"github.com/safari3308/audiobook/internal/narrate"
	"github.com/safari3308/audiobook/internal/server/web"
	"github.com/safari3308/audiobook/internal/tts"
)

// Narration groups the dependencies of the narration routes.
type Narration struct {
	TTS     tts.Service
	Manager *narrate.Manager
	// Voices keeps the added voices. It is set when the TTS Service speaks the OpenAI-compatible API, which
	// lists none.
	Voices *studiocfg.VoiceStore
	// FFmpegAvailable reports whether the encoder can run.
	FFmpegAvailable func() bool
	// PublishRunning reports whether a publish of the Book is uploading its files; clearing audio then
	// would pull files out from under it. Optional.
	PublishRunning func(bookID string) bool
}

var previewText = map[string]string{
	"vi": "Xin chào, đây là giọng đọc của cuốn sách. Bạn thấy giọng này thế nào?",
	"en": "Hello, this is the voice that will read your book. How does it sound?",
}

func registerStudioNarration(mux router, store *book.Store, n *Narration) {
	h := &studioNarration{store: store, n: n}
	mux.HandleFunc("GET /api/studio/tts", h.status)
	mux.HandleFunc("POST /api/studio/tts/preview", h.preview)
	mux.HandleFunc("PUT /api/studio/books/{id}/voice", h.setVoice)
	mux.HandleFunc("GET /api/studio/books/{id}/narration", h.get)
	mux.HandleFunc("POST /api/studio/books/{id}/narration", h.start)
	mux.HandleFunc("DELETE /api/studio/books/{id}/narration", h.cancel)
	mux.HandleFunc("GET /api/studio/books/{id}/narration/storage", h.storage)
	mux.HandleFunc("DELETE /api/studio/books/{id}/narration/audio", h.clearAudio)
	mux.HandleFunc("DELETE /api/studio/books/{id}/narration/cache", h.clearCache)
	mux.HandleFunc("DELETE /api/studio/books/{id}/chapters/{cid}/narration/audio", h.clearChapterAudio)
	mux.HandleFunc("GET /api/studio/books/{id}/chapters/{cid}/narration/storage", h.chapterStorage)
	mux.HandleFunc("GET /api/studio/books/{id}/chapters/{cid}/audio/{part}", h.audio)
	mux.HandleFunc("GET /api/studio/books/{id}/chapters/{cid}/preview", h.chapterPreview)
	if n.Voices != nil {
		registerStudioVoices(mux, store, n.Voices)
	}
}

type studioNarration struct {
	store *book.Store
	n     *Narration
}

type ttsStatus struct {
	Reachable bool        `json:"reachable"`
	FFmpeg    bool        `json:"ffmpeg"`
	Voices    []tts.Voice `json:"voices"`
	Error     string      `json:"error,omitempty"`
	// API is the API the TTS Service speaks; with "openai" the voices are the added ones.
	API string `json:"api"`
	// Refused says the service answers but does not take the token.
	Refused bool `json:"refused,omitempty"`
	// VoicesError says why the added voices, which are Studio's own, could not be read. It is apart from Error,
	// which is about the service.
	VoicesError string `json:"voicesError,omitempty"`
}

func (h *studioNarration) status(w http.ResponseWriter, r *http.Request) {
	lang := r.URL.Query().Get("lang")
	if lang == "" {
		lang = "vi"
	}
	if lang != "vi" && lang != "en" {
		web.WriteError(w, http.StatusBadRequest, "language must be vi or en")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	st := ttsStatus{FFmpeg: h.n.FFmpegAvailable(), Voices: []tts.Voice{}, API: tts.APIAudiobook}
	added := h.n.Voices != nil
	if added {
		st.API = tts.APIOpenAI
	}
	switch err := h.n.TTS.Ping(ctx); {
	case err == nil:
		st.Reachable = true
	case added && errors.Is(err, tts.ErrRefused):
		// A refused token does not hide the added voices.
		st.Reachable, st.Refused, st.Error = true, true, "The TTS service refused the token."
	default:
		st.Error = "The TTS service is not reachable."
		if !added {
			web.WriteJSON(w, http.StatusOK, st)
			return
		}
	}
	voices, err := h.n.TTS.Voices(ctx, lang)
	switch {
	case err != nil && added:
		st.VoicesError = voicesProblem(err)
	case err != nil:
		st.Reachable, st.Error = true, "The TTS service did not return its voices."
	}
	for _, v := range voices {
		// Every added voice is listed, so that one for another language can still be edited and removed.
		if added || v.Supports(lang) {
			st.Voices = append(st.Voices, v)
		}
	}
	web.WriteJSON(w, http.StatusOK, st)
}

func validSpeed(s float64) bool { return s >= book.MinSpeed && s <= book.MaxSpeed }

func (h *studioNarration) preview(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Voice    string  `json:"voice"`
		Language string  `json:"language"`
		Speed    float64 `json:"speed"`
	}
	if !web.DecodeJSON(w, r, &in) {
		return
	}
	text, ok := previewText[in.Language]
	if !ok || in.Voice == "" || utf8.RuneCountInString(in.Voice) > studiocfg.MaxVoiceCode || !validSpeed(in.Speed) {
		web.WriteError(w, http.StatusBadRequest, "voice, language (vi or en) and speed (0.5 to 1.5) are required")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), tts.RequestTimeout)
	defer cancel()
	a, err := h.n.TTS.Synthesize(ctx, text, in.Language, in.Voice, in.Speed)
	if err != nil {
		var se *tts.StatusError
		if h.n.Voices != nil {
			// The voice was typed by the author, so what the service says about it helps.
			writePreviewError(w, err)
			return
		}
		if errors.As(err, &se) && se.Code == http.StatusBadRequest {
			web.WriteError(w, http.StatusBadRequest, "the TTS service rejected this voice or text")
			return
		}
		web.WriteError(w, http.StatusBadGateway, "the TTS service could not create the preview")
		return
	}
	w.Header().Set("Content-Type", "audio/wav")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(a.WAV)
}

func (h *studioNarration) setVoice(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Voice string  `json:"voice"`
		Speed float64 `json:"speed"`
		// VoiceName is the name shown for the voice; the Introduction says it.
		VoiceName string `json:"voiceName"`
	}
	if !web.DecodeJSON(w, r, &in) {
		return
	}
	if utf8.RuneCountInString(in.Voice) > studiocfg.MaxVoiceCode {
		web.WriteError(w, http.StatusBadRequest, "voice name is too long")
		return
	}
	m, err := h.n.Manager.SetNamedVoice(r.PathValue("id"), in.Voice, in.VoiceName, in.Speed)
	if errors.Is(err, narrate.ErrBusy) {
		web.WriteError(w, http.StatusConflict, "narration is running for this book; pause it before changing the voice")
		return
	}
	if err != nil {
		writeStoreError(w, err)
		return
	}
	web.WriteJSON(w, http.StatusOK, summarize(m))
}

func (h *studioNarration) get(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	chapters, err := h.n.Manager.Chapters(id)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	web.WriteJSON(w, http.StatusOK, map[string]any{"job": h.n.Manager.Job(id), "chapters": chapters})
}

func (h *studioNarration) start(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Chapters []string `json:"chapters"`
		// Replace narrates the named chapters again from scratch instead of reusing cached passages.
		Replace bool `json:"replace"`
	}
	if r.ContentLength != 0 && !web.DecodeJSON(w, r, &in) {
		return
	}
	if !h.n.FFmpegAvailable() {
		web.WriteError(w, http.StatusBadRequest, "ffmpeg was not found on PATH; install it to create audio")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	if err := h.n.TTS.Ping(ctx); err != nil {
		if h.n.Voices != nil && errors.Is(err, tts.ErrRefused) {
			web.WriteError(w, http.StatusBadRequest, "the TTS service refused the token")
			return
		}
		web.WriteError(w, http.StatusBadRequest, "the TTS service is not reachable")
		return
	}
	if h.n.Voices != nil && !h.offered(w, r.PathValue("id")) {
		return
	}
	start := h.n.Manager.Start
	if in.Replace {
		start = h.n.Manager.StartReplace
	}
	switch err := start(r.PathValue("id"), in.Chapters); {
	case errors.Is(err, narrate.ErrBusy):
		web.WriteError(w, http.StatusConflict, "a narration job is already running")
	case err != nil:
		writeStoreError(w, err)
	default:
		web.WriteJSON(w, http.StatusAccepted, map[string]bool{"started": true})
	}
}

func (h *studioNarration) cancel(w http.ResponseWriter, r *http.Request) {
	if _, err := h.store.Get(r.PathValue("id")); err != nil {
		writeStoreError(w, err)
		return
	}
	if j := h.n.Manager.Job(r.PathValue("id")); j != nil {
		h.n.Manager.Cancel()
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *studioNarration) audio(w http.ResponseWriter, r *http.Request) {
	dir, err := h.store.Dir(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	part, err := strconv.Atoi(r.PathValue("part"))
	if err != nil {
		web.WriteError(w, http.StatusNotFound, "not found")
		return
	}
	p, err := narrate.PartPath(dir, r.PathValue("cid"), part)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	w.Header().Set("Content-Type", "audio/mp4")
	// Narrating again replaces the file at the same path: a browser may keep a copy but must check it first.
	w.Header().Set("Cache-Control", "private, no-cache")
	http.ServeFile(w, r, p)
}

// chapterPreview gives the Studio Preview a Chapter's Parts and Sentence times (read-only).
func (h *studioNarration) chapterPreview(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	man, err := h.store.Get(id)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	_, content, err := h.store.Chapter(id, r.PathValue("cid"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	dir, err := h.store.Dir(id)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	speed := man.Speed
	if speed == 0 {
		speed = book.DefaultSpeed
	}
	info, err := h.n.Manager.Preview(dir, r.PathValue("cid"), man.Voice, speed, content.Paragraphs)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	web.WriteJSON(w, http.StatusOK, info)
}

func (h *studioNarration) storage(w http.ResponseWriter, r *http.Request) {
	st, err := h.n.Manager.Storage(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	web.WriteJSON(w, http.StatusOK, st)
}

// cleared answers a clear request: 409 while the Book's job runs, otherwise what was removed.
func cleared(w http.ResponseWriter, c narrate.Cleared, err error) {
	switch {
	case errors.Is(err, narrate.ErrBusy):
		web.WriteError(w, http.StatusConflict, "narration is running for this book; pause it first")
	case err != nil:
		noteReported(w) // the Manager put it into the Console
		writeStoreError(w, err)
	default:
		web.WriteJSON(w, http.StatusOK, c)
	}
}

func (h *studioNarration) chapterStorage(w http.ResponseWriter, r *http.Request) {
	st, err := h.n.Manager.ChapterStorage(r.PathValue("id"), r.PathValue("cid"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	web.WriteJSON(w, http.StatusOK, st)
}

// publishing answers 409 and returns true while a publish of the Book is running.
func (h *studioNarration) publishing(w http.ResponseWriter, r *http.Request) bool {
	if h.n.PublishRunning == nil || !h.n.PublishRunning(r.PathValue("id")) {
		return false
	}
	web.WriteError(w, http.StatusConflict, "a publish of this book is running; wait for it to finish")
	return true
}

func (h *studioNarration) clearAudio(w http.ResponseWriter, r *http.Request) {
	if h.publishing(w, r) {
		return
	}
	c, err := h.n.Manager.ClearAudio(r.PathValue("id"))
	cleared(w, c, err)
}

func (h *studioNarration) clearChapterAudio(w http.ResponseWriter, r *http.Request) {
	if h.publishing(w, r) {
		return
	}
	c, err := h.n.Manager.ClearChapterAudio(r.PathValue("id"), r.PathValue("cid"))
	cleared(w, c, err)
}

func (h *studioNarration) clearCache(w http.ResponseWriter, r *http.Request) {
	c, err := h.n.Manager.ClearCache(r.PathValue("id"))
	cleared(w, c, err)
}
