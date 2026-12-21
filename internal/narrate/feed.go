package narrate

import (
	"sync"
	"time"
)

// Feed limits.
const (
	// FeedSize is how many events the Narration Feed keeps.
	FeedSize = 200
	// FeedLinger is how long the feed stays after a job ends before it clears itself.
	FeedLinger = 10 * time.Minute
	// subscriberBuffer is each subscriber's queue; a subscriber that falls this far behind loses events.
	subscriberBuffer = 64
)

// Event kinds.
const (
	EventJobStarted    = "job-started"
	EventChunkStarted  = "chunk-started"
	EventChunkDone     = "chunk-done"
	EventChapterFailed = "chapter-failed"
	EventChapterDone   = "chapter-done"
	EventJobEnded      = "job-ended"
	EventCleared       = "cleared"
	// EventAudioCleared tells open tabs that audio was deleted (ChapterID is empty for the whole Book).
	EventAudioCleared = "audio-cleared"
)

// Event is one entry of the Narration Feed. Job is the job snapshot right after the event, so a
// client can follow progress from the stream alone.
type Event struct {
	Seq          int64     `json:"seq"`
	At           time.Time `json:"at"`
	Kind         string    `json:"kind"`
	BookID       string    `json:"bookId,omitempty"`
	ChapterID    string    `json:"chapterId,omitempty"`
	ChapterTitle string    `json:"chapterTitle,omitempty"`
	Chunk        int       `json:"chunk,omitempty"`
	Chunks       int       `json:"chunks,omitempty"`
	Text         string    `json:"text,omitempty"`
	Cached       bool      `json:"cached,omitempty"`
	Upcoming     []string  `json:"upcoming,omitempty"`
	Error        string    `json:"error,omitempty"`
	Job          *Job      `json:"job,omitempty"`
}

// Feed keeps the newest FeedSize events in memory and fans them out to live subscribers. It is not a
// log: restarts lose it, matching a Narration Job that does not survive a restart.
type Feed struct {
	mu     sync.Mutex
	seq    int64
	gen    int64 // bumps on every clear, so a stale timer callback can tell it is out of date
	events []Event
	subs   map[chan Event]struct{}
	timer  *time.Timer
	now    func() time.Time
}

// NewFeed returns an empty feed.
func NewFeed() *Feed {
	return &Feed{subs: map[chan Event]struct{}{}, now: time.Now}
}

// publishLocked stamps e, optionally stores it, and sends it to subscribers without blocking. A
// subscriber whose queue is full is disconnected: its stream ends and the browser reconnects with
// Last-Event-ID, which replays what it missed.
func (f *Feed) publishLocked(e Event, store bool) Event {
	f.seq++
	e.Seq, e.At = f.seq, f.now().UTC()
	if store {
		f.events = append(f.events, e)
		if len(f.events) > FeedSize {
			f.events = append([]Event(nil), f.events[len(f.events)-FeedSize:]...)
		}
	}
	for ch := range f.subs {
		select {
		case ch <- e:
		default:
			delete(f.subs, ch)
			close(ch)
		}
	}
	return e
}

// Publish stamps e with the next sequence number and the time, stores it and sends it to subscribers.
func (f *Feed) Publish(e Event) Event {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.publishLocked(e, true)
}

// Notify sends e to subscribers without storing it: a client that joins later does not need it.
func (f *Feed) Notify(e Event) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.publishLocked(e, false)
}

// Since returns the stored events with a sequence number greater than seq, oldest first.
func (f *Feed) Since(seq int64) []Event {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.sinceLocked(seq)
}

func (f *Feed) sinceLocked(seq int64) []Event {
	var out []Event
	for _, e := range f.events {
		if e.Seq > seq {
			out = append(out, e)
		}
	}
	return out
}

// Subscribe returns the stored events after seq and a channel of later ones, without a gap between
// them. The channel closes when the subscriber falls too far behind or the feed shuts down. Call
// cancel when done.
func (f *Feed) Subscribe(seq int64) (backlog []Event, live <-chan Event, cancel func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	backlog = f.sinceLocked(seq)
	ch := make(chan Event, subscriberBuffer)
	f.subs[ch] = struct{}{}
	return backlog, ch, func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		if _, ok := f.subs[ch]; ok {
			delete(f.subs, ch)
			close(ch)
		}
	}
}

// CloseSubscribers ends every live stream, so a server shutdown does not wait for open tabs.
func (f *Feed) CloseSubscribers() {
	f.mu.Lock()
	defer f.mu.Unlock()
	for ch := range f.subs {
		delete(f.subs, ch)
		close(ch)
	}
}

// Clear empties the feed and tells subscribers with a "cleared" event, in one step. The cleared event
// itself is not stored: a client that joins later sees an empty feed.
func (f *Feed) Clear() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.clearLocked()
}

func (f *Feed) clearLocked() {
	f.gen++
	if f.timer != nil {
		f.timer.Stop()
		f.timer = nil
	}
	f.events = nil
	f.publishLocked(Event{Kind: EventCleared}, false)
}

// ClearAfter clears the feed once d has passed, unless the feed is cleared or restarted first.
func (f *Feed) ClearAfter(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.timer != nil {
		f.timer.Stop()
	}
	gen := f.gen
	f.timer = time.AfterFunc(d, func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.gen == gen { // a newer clear or reset makes this callback a no-op
			f.clearLocked()
		}
	})
}

// Reset starts a fresh feed for a new job: stored events go and the pending timer stops.
func (f *Feed) Reset() { f.Clear() }
