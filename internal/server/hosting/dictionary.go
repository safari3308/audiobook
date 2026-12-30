package hosting

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/safari3308/audiobook/internal/dictionary"
	"github.com/safari3308/audiobook/internal/server/web"
)

// Dictionary looks words up; *dictionary.Service implements it.
type Dictionary interface {
	Lookup(ctx context.Context, lang, word string) (dictionary.Entry, error)
}

// lookupLimiter gives each Listener a small budget of lookups, so one Listener cannot use up the
// shared upstream budget or fill the cache.
type lookupLimiter struct {
	mu      sync.Mutex
	now     func() time.Time
	rate    float64 // tokens per second
	burst   float64
	buckets map[string]*bucket
}

type bucket struct {
	tokens float64
	at     time.Time
}

func newLookupLimiter() *lookupLimiter {
	return &lookupLimiter{now: time.Now, rate: 0.5, burst: 20, buckets: map[string]*bucket{}}
}

func (l *lookupLimiter) allow(listener string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	b := l.buckets[listener]
	if b == nil {
		if len(l.buckets) > 1000 { // forget Listeners who have been quiet long enough to be full again
			for k, v := range l.buckets {
				if now.Sub(v.at).Seconds()*l.rate >= l.burst {
					delete(l.buckets, k)
				}
			}
		}
		b = &bucket{tokens: l.burst, at: now}
		l.buckets[listener] = b
	}
	b.tokens = min(l.burst, b.tokens+now.Sub(b.at).Seconds()*l.rate)
	b.at = now
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

// registerHostingDictionary adds the word lookup route for signed-in Listeners.
func registerHostingDictionary(mux *http.ServeMux, dict Dictionary, guard guardFunc) {
	limit := newLookupLimiter()
	mux.HandleFunc("GET /api/dictionary", guard(func(w http.ResponseWriter, r *http.Request, listener string) {
		if !limit.allow(listener) {
			w.Header().Set("Retry-After", "2")
			web.WriteError(w, http.StatusTooManyRequests, "too many lookups; try again shortly")
			return
		}
		q := r.URL.Query()
		e, err := dict.Lookup(r.Context(), q.Get("lang"), q.Get("word"))
		switch {
		case errors.Is(err, dictionary.ErrInvalid):
			web.WriteError(w, http.StatusBadRequest, "invalid word")
		case errors.Is(err, dictionary.ErrNotFound):
			w.Header().Set("Cache-Control", "private, max-age=3600")
			web.WriteError(w, http.StatusNotFound, "no definition found")
		case errors.Is(err, dictionary.ErrBusy):
			w.Header().Set("Retry-After", "2")
			web.WriteError(w, http.StatusTooManyRequests, "too many lookups; try again shortly")
		case err != nil:
			web.WriteError(w, http.StatusBadGateway, "the dictionary is not available")
		default:
			if e.Stale {
				w.Header().Set("Cache-Control", "no-store") // the source was down; do not let the browser keep this
			} else {
				w.Header().Set("Cache-Control", "private, max-age=86400")
			}
			web.WriteJSON(w, http.StatusOK, map[string]any{"entry": e})
		}
	}))
}
