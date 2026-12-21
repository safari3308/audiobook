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
	EventJobStarted   = "job-started"
	EventChunkStarted = "chunk-started"
	EventChunkDone    = "chunk-done"
	EventChunkFailed  = "chunk-failed"
	EventChapterDone  = "chapter-done"
	EventJobEnded     = "job-ended"
	EventCleared      = "cleared"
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
	events []Event
	subs   map[chan Event]struct{}
	timer  *time.Timer
	now    func() time.Time
}

// NewFeed returns an empty feed.
func NewFeed() *Feed {
	return &Feed{subs: map[chan Event]struct{}{}, now: time.Now}
}

// Publish stamps e with the next sequence number and the time, stores it and sends it to subscribers.
// It never blocks: a subscriber whose queue is full misses the event.
func (f *Feed) Publish(e Event) Event {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.seq++
	e.Seq, e.At = f.seq, f.now().UTC()
	f.events = append(f.events, e)
	if len(f.events) > FeedSize {
		f.events = append([]Event(nil), f.events[len(f.events)-FeedSize:]...)
	}
	for ch := range f.subs {
		select {
		case ch <- e:
		default:
		}
	}
	return e
}

// Since returns the stored events with a sequence number greater than seq, oldest first.
func (f *Feed) Since(seq int64) []Event {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []Event
	for _, e := range f.events {
		if e.Seq > seq {
			out = append(out, e)
		}
	}
	return out
}

// Subscribe returns the stored events after seq and a channel of later ones, without a gap between
// them. Call cancel when done.
func (f *Feed) Subscribe(seq int64) (backlog []Event, live <-chan Event, cancel func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, e := range f.events {
		if e.Seq > seq {
			backlog = append(backlog, e)
		}
	}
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

// Clear empties the feed and tells subscribers with a "cleared" event.
func (f *Feed) Clear() {
	f.stopTimer()
	f.mu.Lock()
	f.events = nil
	f.mu.Unlock()
	f.Publish(Event{Kind: EventCleared})
	// The "cleared" event itself is not kept: a client that joins later sees an empty feed.
	f.mu.Lock()
	f.events = nil
	f.mu.Unlock()
}

// ClearAfter clears the feed once d has passed, unless a new job restarts the feed first.
func (f *Feed) ClearAfter(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.timer != nil {
		f.timer.Stop()
	}
	f.timer = time.AfterFunc(d, f.Clear)
}

// Reset starts a fresh feed for a new job: stored events go and the pending timer stops. Subscribers
// are told with "cleared" so their view restarts.
func (f *Feed) Reset() { f.Clear() }

func (f *Feed) stopTimer() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.timer != nil {
		f.timer.Stop()
		f.timer = nil
	}
}
