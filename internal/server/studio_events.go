package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/safari3308/audiobook/internal/narrate"
)

// pingEvery keeps proxies from closing an idle stream.
const pingEvery = 15 * time.Second

func registerStudioEvents(mux *http.ServeMux, n *Narration) {
	h := &studioEvents{feed: n.Manager.Feed()}
	mux.HandleFunc("GET /api/studio/events", h.stream)
	mux.HandleFunc("DELETE /api/studio/narration/feed", h.clear)
}

type studioEvents struct {
	feed *narrate.Feed
	ping time.Duration // overridden by tests
}

// stream sends the Narration Feed as Server-Sent Events: first what the feed already holds (only
// events after Last-Event-ID when the browser reconnects), then live events, until the client leaves.
func (h *studioEvents) stream(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming is not supported")
		return
	}
	var after int64
	if v := r.Header.Get("Last-Event-ID"); v != "" {
		after, _ = strconv.ParseInt(v, 10, 64)
	}
	backlog, live, cancel := h.feed.Subscribe(after)
	defer cancel()

	hd := w.Header()
	hd.Set("Content-Type", "text/event-stream")
	hd.Set("Cache-Control", "no-store")
	hd.Set("X-Accel-Buffering", "no") // nginx must not buffer the stream
	w.WriteHeader(http.StatusOK)
	// A first comment makes the browser see the open stream at once.
	fmt.Fprint(w, ": ok\n\n")
	fl.Flush()

	for _, e := range backlog {
		if !writeEvent(w, e) {
			return
		}
	}
	fl.Flush()

	every := h.ping
	if every == 0 {
		every = pingEvery
	}
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case e, open := <-live:
			if !open {
				return
			}
			if !writeEvent(w, e) {
				return
			}
		case <-tick.C:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
		}
		fl.Flush()
	}
}

func writeEvent(w http.ResponseWriter, e narrate.Event) bool {
	b, err := json.Marshal(e)
	if err != nil {
		return true // skip an event that cannot be encoded
	}
	_, err = fmt.Fprintf(w, "id: %d\nevent: narration\ndata: %s\n\n", e.Seq, b)
	return err == nil
}

func (h *studioEvents) clear(w http.ResponseWriter, _ *http.Request) {
	h.feed.Clear()
	w.WriteHeader(http.StatusNoContent)
}
