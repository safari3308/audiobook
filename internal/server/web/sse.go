package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

// StartSSE sets standard Server-Sent Events headers, checks for http.Flusher, writes 200 OK
// and an optional retry directive, flushes, and returns the flusher.
// If the writer does not support flushing, it responds with a 500 JSON error and returns (nil, false).
func StartSSE(w http.ResponseWriter, retry time.Duration) (http.Flusher, bool) {
	fl, ok := w.(http.Flusher)
	if !ok {
		WriteError(w, http.StatusInternalServerError, "streaming is not supported")
		return nil, false
	}
	hd := w.Header()
	hd.Set("Content-Type", "text/event-stream")
	hd.Set("Cache-Control", "no-store")
	hd.Set("X-Accel-Buffering", "no") // nginx must not buffer the stream
	w.WriteHeader(http.StatusOK)
	if retry > 0 {
		if _, err := fmt.Fprintf(w, "retry: %d\n\n", retry.Milliseconds()); err != nil {
			return nil, false
		}
	}
	fl.Flush()
	return fl, true
}

// WriteSSEEvent writes a named SSE event with a JSON-encoded payload.
// A marshal failure skips the event and returns true; a write failure returns false.
func WriteSSEEvent(w http.ResponseWriter, name string, v any) bool {
	b, err := json.Marshal(v)
	if err != nil {
		return true
	}
	return WriteSSEData(w, name, b)
}

// WriteSSEData writes a named SSE event with a pre-encoded compact JSON payload.
// Returns false if writing to the response fails.
func WriteSSEData(w http.ResponseWriter, name string, data []byte) bool {
	_, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", name, data)
	return err == nil
}

// WriteSSEPing writes an SSE keep-alive comment frame.
// Returns false if writing to the response fails.
func WriteSSEPing(w http.ResponseWriter) bool {
	_, err := fmt.Fprint(w, ": ping\n\n")
	return err == nil
}
