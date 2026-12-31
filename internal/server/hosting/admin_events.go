package hosting

import (
	"encoding/json"
	"maps"
	"net/http"
	"sync"
	"time"

	"github.com/safari3308/audiobook/internal/audiomove"
	"github.com/safari3308/audiobook/internal/server/web"
)

// Admin SSE event names pushed on GET /api/admin/events (spec 041, ADR-0017).
const (
	EventMoves    = "moves"
	EventFreeing  = "freeing"
	EventStudios  = "studios"
	EventStorages = "storages"
	EventBooks    = "books"

	adminStreamCap    = 32
	adminStreamBuffer = 32
	adminStreamRetry  = time.Second
	adminStreamPing   = 15 * time.Second
	freeingWatchEvery = 2 * time.Second
)

type sseMessage struct {
	event string
	data  []byte
}

// AdminEvents is Hosting's in-memory SSE hub for Admin live updates (spec 041).
// All methods are safe for concurrent use and no-ops on a nil receiver.
type AdminEvents struct {
	mu          sync.Mutex
	subs        map[chan sseMessage]struct{}
	closed      bool
	ping        time.Duration
	lastFreeing map[string]int64
	freeingGen  uint64
	freeingWake chan struct{}
	seenDone    map[int64]bool
}

// NewAdminEvents returns a ready AdminEvents hub.
func NewAdminEvents() *AdminEvents {
	return &AdminEvents{
		subs:        make(map[chan sseMessage]struct{}),
		freeingWake: make(chan struct{}, 1),
	}
}

func registerHostingAdminEvents(mux *http.ServeMux, events *AdminEvents, admin adminFunc) {
	mux.HandleFunc("GET "+adminBase+"/events", admin(events.stream))
}

// EmitInvalidation broadcasts an empty JSON payload for a REST-authoritative topic
// (books, storages, or studios).
func (e *AdminEvents) EmitInvalidation(event string) {
	if e == nil || !e.hasSubscribers() {
		return
	}
	e.broadcast(event, []byte("{}"))
}

// EmitMoves broadcasts an inline Move Audio queue snapshot and wakes WatchFreeing
// whenever a move newly reaches the done state.
func (e *AdminEvents) EmitMoves(moves []audiomove.Move) {
	if e == nil {
		return
	}
	if moves == nil {
		moves = []audiomove.Move{}
	}
	var payload []byte
	e.mu.Lock()
	newlyDone := false
	var doneNow map[int64]bool
	for _, m := range moves {
		if m.State == audiomove.Done {
			if doneNow == nil {
				doneNow = make(map[int64]bool)
			}
			doneNow[m.ID] = true
			if !e.seenDone[m.ID] {
				newlyDone = true
			}
		}
	}
	e.seenDone = doneNow
	hasSubs := len(e.subs) > 0
	if hasSubs {
		b, err := json.Marshal(struct {
			Moves []audiomove.Move `json:"moves"`
		}{Moves: moves})
		if err == nil {
			payload = b
			e.broadcastLocked(EventMoves, payload)
		}
	}
	e.mu.Unlock()
	if newlyDone && hasSubs {
		e.WakeFreeing()
	}
}

// StorageStateChanged emits a storages invalidation and wakes WatchFreeing so pending
// freeing bytes are picked up as soon as Main Storage becomes ready.
func (e *AdminEvents) StorageStateChanged() {
	if e == nil {
		return
	}
	e.EmitInvalidation(EventStorages)
	e.WakeFreeing()
}

// Close shuts down the hub for graceful server shutdown: rejects new subscriptions
// and closes every active subscriber channel so open SSE handlers return immediately.
func (e *AdminEvents) Close() {
	if e == nil {
		return
	}
	e.mu.Lock()
	e.closed = true
	for ch := range e.subs {
		delete(e.subs, ch)
		close(ch)
	}
	e.lastFreeing = nil
	e.mu.Unlock()
	e.WakeFreeing()
}

// EmitFreeing records the latest freeing-bytes snapshot, broadcasts it inline to connected
// subscribers under the hub lock (preserving total order with WatchFreeing), and wakes
// WatchFreeing when bytes are non-zero.
func (e *AdminEvents) EmitFreeing(freeing map[string]int64) {
	if e == nil {
		return
	}
	cur := normalizeFreeing(freeing)
	e.mu.Lock()
	hasSubs := len(e.subs) > 0
	if hasSubs {
		e.lastFreeing = cur
		e.freeingGen++
		e.broadcastFreeingLocked(cur)
	}
	e.mu.Unlock()
	if hasSubs && hasNonZero(cur) {
		e.WakeFreeing()
	}
}

// WakeFreeing nudges WatchFreeing to re-check its source if subscribers are connected.
func (e *AdminEvents) WakeFreeing() {
	if e == nil {
		return
	}
	select {
	case e.freeingWake <- struct{}{}:
	default:
	}
}

// WatchFreeing polls source every interval while at least one Admin subscriber is connected
// and freeing bytes are non-zero (or immediately after a subscriber connects or WakeFreeing
// fires). It emits freeing whenever the map changes and goes idle once all counts reach zero.
func (e *AdminEvents) WatchFreeing(done <-chan struct{}, source func() map[string]int64, interval time.Duration) {
	if e == nil || source == nil {
		return
	}
	if interval <= 0 {
		interval = freeingWatchEvery
	}
	for {
		select {
		case <-done:
			return
		default:
		}
		if !e.hasSubscribers() {
			select {
			case <-done:
				return
			case <-e.freeingWake:
			}
			continue
		}
		e.mu.Lock()
		gen := e.freeingGen
		e.mu.Unlock()

		cur := normalizeFreeing(source())

		e.mu.Lock()
		if e.freeingGen != gen {
			e.mu.Unlock()
			continue
		}
		changed := !maps.Equal(cur, e.lastFreeing)
		prevNonZero := hasNonZero(e.lastFreeing)
		curNonZero := hasNonZero(cur)
		e.lastFreeing = cur
		if changed && (curNonZero || prevNonZero) {
			e.broadcastFreeingLocked(cur)
		}
		e.mu.Unlock()
		if !curNonZero {
			select {
			case <-done:
				return
			case <-e.freeingWake:
			}
			continue
		}
		timer := time.NewTimer(interval)
		select {
		case <-done:
			timer.Stop()
			return
		case <-e.freeingWake:
			timer.Stop()
		case <-timer.C:
		}
	}
}

func (e *AdminEvents) hasSubscribers() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.subs) > 0
}

func (e *AdminEvents) broadcastFreeingLocked(cur map[string]int64) {
	b, err := json.Marshal(struct {
		Freeing map[string]int64 `json:"freeing"`
	}{Freeing: cur})
	if err != nil {
		return
	}
	e.broadcastLocked(EventFreeing, b)
}

func (e *AdminEvents) broadcast(event string, data []byte) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.broadcastLocked(event, data)
}

func (e *AdminEvents) broadcastLocked(event string, data []byte) {
	msg := sseMessage{event: event, data: data}
	for ch := range e.subs {
		select {
		case ch <- msg:
		default:
			// Slow or stalled subscriber: close it so workers and other tabs never block.
			delete(e.subs, ch)
			close(ch)
		}
	}
	e.clearIfEmptyLocked()
}

func (e *AdminEvents) clearIfEmptyLocked() {
	if len(e.subs) == 0 {
		e.lastFreeing = nil
		e.freeingGen++
	}
}

func (e *AdminEvents) subscribe() (chan sseMessage, func(), int) {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return nil, nil, http.StatusServiceUnavailable
	}
	if len(e.subs) >= adminStreamCap {
		e.mu.Unlock()
		return nil, nil, http.StatusTooManyRequests
	}
	ch := make(chan sseMessage, adminStreamBuffer)
	e.subs[ch] = struct{}{}
	e.mu.Unlock()
	e.WakeFreeing()
	cancel := func() {
		e.mu.Lock()
		if _, ok := e.subs[ch]; ok {
			delete(e.subs, ch)
			close(ch)
			e.clearIfEmptyLocked()
		}
		e.mu.Unlock()
	}
	return ch, cancel, http.StatusOK
}

func (e *AdminEvents) stream(w http.ResponseWriter, r *http.Request, _ string) {
	w.Header().Set("Cache-Control", "no-store")
	end, limited := r.Context().Value(sessionEndKey{}).(sessionEnd)
	signedOut := func() bool {
		if end.signOut == nil {
			return false
		}
		select {
		case <-end.signOut:
			return true
		default:
			return false
		}
	}
	over := func() bool { return limited && (end.over() || signedOut()) }
	if over() {
		web.WriteJSON(w, http.StatusUnauthorized, map[string]string{"error": "sign in required", "code": "signin_required"})
		return
	}
	ch, cancel, status := e.subscribe()
	if status != http.StatusOK {
		msg := "too many open event streams"
		if status == http.StatusServiceUnavailable {
			msg = "server is shutting down"
		}
		web.WriteError(w, status, msg)
		return
	}
	defer cancel()

	fl, ok := web.StartSSE(w, adminStreamRetry)
	if !ok {
		return
	}

	every := e.ping
	if every <= 0 {
		every = adminStreamPing
	}
	tick := time.NewTicker(every)
	defer tick.Stop()

	var expired <-chan time.Time
	if limited {
		timer := time.NewTimer(end.left)
		defer timer.Stop()
		expired = timer.C
	}

	for {
		select {
		case <-r.Context().Done():
			return
		case <-end.signOut: // nil without sign-in
			return
		case <-expired:
			return
		case msg, open := <-ch:
			if !open || over() {
				return
			}
			if !web.WriteSSEData(w, msg.event, msg.data) {
				return
			}
		case <-tick.C:
			if over() {
				return
			}
			if !web.WriteSSEPing(w) {
				return
			}
		}
		fl.Flush()
	}
}

func normalizeFreeing(m map[string]int64) map[string]int64 {
	if len(m) == 0 {
		return map[string]int64{}
	}
	return maps.Clone(m)
}

func hasNonZero(m map[string]int64) bool {
	for _, v := range m {
		if v > 0 {
			return true
		}
	}
	return false
}
