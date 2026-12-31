package studio

import (
	"net/http"

	"github.com/safari3308/audiobook/internal/activity"
	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/server/web"
)

func (h *studioBooks) splitBook(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Parts           []book.SplitBookPart `json:"parts"`
		SkipLeaveOut    *bool                `json:"skipLeaveOut"`
		AddIntroduction *bool                `json:"addIntroduction"`
	}
	if !web.DecodeJSON(w, r, &in) {
		return
	}
	skipLeaveOut := true
	if in.SkipLeaveOut != nil {
		skipLeaveOut = *in.SkipLeaveOut
	}
	addIntro := true
	if in.AddIntroduction != nil {
		addIntro = *in.AddIntroduction
	}
	sourceID := r.PathValue("id")
	created, err := h.store.SplitBook(sourceID, book.SplitBookRequest{
		Parts:           in.Parts,
		SkipLeaveOut:    skipLeaveOut,
		AddIntroduction: addIntro,
	})
	entry := activity.Entry{Source: activity.SourceText, Kind: KindSplitBook, BookID: sourceID, Count: len(created)}
	h.reportText(w, entry, err)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	out := make([]bookSummary, 0, len(created))
	for _, m := range created {
		out = append(out, summarize(m))
	}
	web.WriteJSON(w, http.StatusCreated, map[string]any{"books": out})
}
