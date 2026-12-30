package studio

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/safari3308/audiobook/internal/activity"
	"github.com/safari3308/audiobook/internal/server/web"
)

// pingEvery keeps proxies from closing an idle stream.
const pingEvery = 15 * time.Second

func registerStudioEvents(mux router, log *activity.Log) {
	h := &studioEvents{log: log}
	mux.HandleFunc("GET /api/studio/events", h.stream)
	mux.HandleFunc("DELETE /api/studio/console", h.clear)
}

type studioEvents struct {
	log  *activity.Log
	ping time.Duration // overridden by tests
}

// snapshot is what a stream starts with: the whole list and the run of Studio it belongs to.
type snapshot struct {
	Run     string           `json:"run"`
	Entries []activity.Entry `json:"entries"`
}

// stream sends the Console as Server-Sent Events: a "snapshot" of everything stored, then each new "entry",
// until the client leaves. A browser that connects again, after a lost connection or a restart of Studio,
// gets a new snapshot and replaces its list with it, so nothing is missing or shown twice.
func (h *studioEvents) stream(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		web.WriteError(w, http.StatusInternalServerError, "streaming is not supported")
		return
	}
	entries, live, cancel := h.log.Subscribe()
	defer cancel()
	if entries == nil {
		entries = []activity.Entry{}
	}

	hd := w.Header()
	hd.Set("Content-Type", "text/event-stream")
	hd.Set("Cache-Control", "no-store")
	hd.Set("X-Accel-Buffering", "no") // nginx must not buffer the stream
	w.WriteHeader(http.StatusOK)
	// A tab that fell behind, or met a restart, is back within a second.
	fmt.Fprint(w, "retry: 1000\n\n")
	if !writeEvent(w, "snapshot", snapshot{Run: h.log.Run(), Entries: entries}) {
		return
	}
	fl.Flush()

	every := h.ping
	if every == 0 {
		every = pingEvery
	}
	tick := time.NewTicker(every)
	defer tick.Stop()
	// With sign-in the stream ends with its session: at sign-out, or when the time is up.
	end, limited := r.Context().Value(sessionEndKey{}).(sessionEnd)
	var expired <-chan time.Time
	if limited {
		timer := time.NewTimer(end.left)
		defer timer.Stop()
		expired = timer.C
	}
	// Asked before anything is written too: a timer stands still while the computer sleeps.
	over := func() bool { return limited && end.over() }
	for {
		select {
		case <-r.Context().Done():
			return
		case <-end.signOut: // nil without sign-in
			return
		case <-expired:
			return
		case e, open := <-live:
			if !open || over() {
				return
			}
			if !writeEvent(w, "entry", e) {
				return
			}
		case <-tick.C:
			if over() {
				return
			}
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
		}
		fl.Flush()
	}
}

func writeEvent(w http.ResponseWriter, name string, v any) bool {
	b, err := json.Marshal(v)
	if err != nil {
		return true // skip an event that cannot be encoded
	}
	_, err = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", name, b)
	return err == nil
}

func (h *studioEvents) clear(w http.ResponseWriter, _ *http.Request) {
	h.log.Clear()
	w.WriteHeader(http.StatusNoContent)
}
