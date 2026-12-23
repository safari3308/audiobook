// Package activity holds what Studio did, for the Console (ADR-0008): a list of entries in memory and the
// open tabs that follow it. Reporting never blocks or fails the work it describes.
package activity

import (
	"crypto/rand"
	"encoding/hex"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Level says how much an entry matters.
type Level string

// Levels.
const (
	Info    Level = "info"
	Warning Level = "warning"
	Error   Level = "error"
)

// Source is the part of Studio an entry comes from.
type Source string

// Sources.
const (
	SourceImport    Source = "import"
	SourceNarration Source = "narration"
	SourceTTS       Source = "tts"
	SourceText      Source = "text"
	SourceAudio     Source = "audio"
	SourcePublish   Source = "publish"
	SourceExport    Source = "export"
	SourceStudio    Source = "studio"
)

// Quota is the limit an entry counts against, so that a long Narration Job cannot push out the rest.
type Quota string

// Quotas. Passage entries have a limit of their own. Chapter results share the limit of the other entries,
// but give way first: a Book has thousands of Chapters.
const (
	QuotaOther   Quota = ""
	QuotaPassage Quota = "passage"
	QuotaChapter Quota = "chapter"
)

// Limits.
const (
	// PassageLimit is how many passage entries are kept.
	PassageLimit = 200
	// OtherLimit is how many other entries are kept.
	OtherLimit = 800
	// ChapterKeep is how many Chapter results stay before older entries of other kinds have to give way.
	ChapterKeep = 200
	// MaxMessage is the most characters of a message, or of any one value in it.
	MaxMessage = 500
	// MaxDetails is the most characters of the details of an entry.
	MaxDetails = 4000
	// subscriberBuffer is each subscriber's queue; a subscriber that falls this far behind is disconnected.
	subscriberBuffer = 256
)

// KindCleared tells open tabs to empty their list. It is never stored.
const KindCleared = "cleared"

// Entry is one thing Studio did. The web app turns Kind and the values into a sentence in the author's
// language; no translated text is sent. Level defaults to Info.
type Entry struct {
	Seq          int64     `json:"seq"`
	At           time.Time `json:"at"`
	Level        Level     `json:"level"`
	Source       Source    `json:"source"`
	Kind         string    `json:"kind"`
	Quota        Quota     `json:"quota,omitempty"`
	BookID       string    `json:"bookId,omitempty"`
	ChapterID    string    `json:"chapterId,omitempty"`
	ChapterTitle string    `json:"chapterTitle,omitempty"`

	// Values for the message.
	Chunk    int      `json:"chunk,omitempty"`
	Chunks   int      `json:"chunks,omitempty"`
	Text     string   `json:"text,omitempty"`
	Cached   bool     `json:"cached,omitempty"`
	Upcoming []string `json:"upcoming,omitempty"`
	State    string   `json:"state,omitempty"`
	Name     string   `json:"name,omitempty"`
	Count    int      `json:"count,omitempty"`
	Total    int      `json:"total,omitempty"`
	Skipped  int      `json:"skipped,omitempty"`
	Bytes    int64    `json:"bytes,omitempty"`
	Attempt  int      `json:"attempt,omitempty"`

	// Error is the reason of a failure and Details the rest of it. Both may come from outside Studio.
	Error   string `json:"error,omitempty"`
	Details string `json:"details,omitempty"`

	// Job is the job snapshot after a narration entry. Only the newest entry that had one keeps it, and its
	// texts must already be clean.
	Job any `json:"job,omitempty"`
}

// Reporter takes entries. A report returns nothing: it cannot fail the work it describes.
type Reporter interface {
	Report(Entry)
}

// Log keeps the newest entries in memory and hands them to the open tabs. It is not kept on disk. A nil Log
// accepts reports and drops them.
type Log struct {
	// scrub is replaced as a whole when a secret is added.
	scrub atomic.Pointer[scrubber]
	run   string

	secretsMu sync.Mutex
	secrets   Secrets

	mu      sync.Mutex
	seq     int64
	entries []Entry
	subs    map[chan Entry]struct{}
}

// New returns an empty Log that removes secrets from what is reported.
func New(secrets Secrets) *Log {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	l := &Log{run: hex.EncodeToString(b), secrets: secrets, subs: map[chan Entry]struct{}{}}
	sc := newScrubber(secrets)
	l.scrub.Store(&sc)
	return l
}

// AddSecret removes value too from whatever is reported from now on, such as a token Studio has just got.
func (l *Log) AddSecret(value string) {
	if l == nil || value == "" {
		return
	}
	l.secretsMu.Lock()
	defer l.secretsMu.Unlock()
	l.secrets.Values = append(slices.Clone(l.secrets.Values), value)
	sc := newScrubber(l.secrets)
	l.scrub.Store(&sc)
}

// Run names this run of Studio: numbers start over with a new one.
func (l *Log) Run() string { return l.run }

// Clean removes secrets from a text that came from outside, such as an error, and limits its length to the
// details of an entry.
func (l *Log) Clean(s string) string {
	if l == nil {
		return ""
	}
	return truncate(l.scrub.Load().external(s), MaxDetails)
}

// clean is the one entrance: every string of an entry passes here before it is stored or sent. It runs outside
// the lock, so a long error text delays nobody else.
func (l *Log) clean(e Entry) Entry {
	scrub := l.scrub.Load()
	value := func(s string) string { return truncate(scrub.known(s), MaxMessage) }
	e.ChapterTitle, e.Name, e.Text = value(e.ChapterTitle), value(e.Name), value(e.Text)
	if len(e.Upcoming) > 0 {
		up := make([]string, len(e.Upcoming))
		for i, s := range e.Upcoming {
			up[i] = value(s)
		}
		e.Upcoming = up
	}
	reason := scrub.external(e.Error)
	details := scrub.external(e.Details)
	line, _, more := strings.Cut(strings.TrimSpace(reason), "\n")
	e.Error = truncate(strings.TrimSpace(line), MaxMessage)
	if details == "" && (more || e.Error != line) {
		details = reason
	}
	e.Details = truncate(details, MaxDetails)
	return e
}

// Report stamps e with the next number and the time, stores it and sends it to the open tabs.
func (l *Log) Report(e Entry) {
	if l == nil {
		return
	}
	e = l.clean(e)
	if e.Level == "" {
		e.Level = Info
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	e = l.stampLocked(e)
	stored := e
	if stored.Job != nil {
		for i := range l.entries {
			l.entries[i].Job = nil
		}
	}
	l.entries = append(l.entries, stored)
	l.trimLocked(stored.Quota)
	l.sendLocked(e)
}

func (l *Log) stampLocked(e Entry) Entry {
	l.seq++
	e.Seq, e.At = l.seq, time.Now().UTC()
	return e
}

// trimLocked drops the oldest entry that has to give way after one of quota q was added.
func (l *Log) trimLocked(q Quota) {
	passages, chapters := 0, 0
	for _, e := range l.entries {
		switch e.Quota {
		case QuotaPassage:
			passages++
		case QuotaChapter:
			chapters++
		}
	}
	var gives func(Entry) bool
	switch {
	case q == QuotaPassage && passages > PassageLimit:
		gives = func(e Entry) bool { return e.Quota == QuotaPassage }
	case q == QuotaPassage || len(l.entries)-passages <= OtherLimit:
		return
	case chapters > ChapterKeep:
		gives = func(e Entry) bool { return e.Quota == QuotaChapter }
	default:
		gives = func(e Entry) bool { return e.Quota != QuotaPassage }
	}
	if i := slices.IndexFunc(l.entries, gives); i >= 0 {
		l.entries = slices.Delete(l.entries, i, i+1)
	}
}

// sendLocked hands e to every subscriber without waiting. A subscriber whose queue is full is disconnected:
// its stream ends, and the tab connects again and gets the whole list.
func (l *Log) sendLocked(e Entry) {
	for ch := range l.subs {
		select {
		case ch <- e:
		default:
			delete(l.subs, ch)
			close(ch)
		}
	}
}

// Entries returns the stored entries, oldest first.
func (l *Log) Entries() []Entry {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.entries)
}

// Subscribe returns the stored entries and a channel of later ones, without a gap or an overlap between them.
// The channel closes when the subscriber falls too far behind or the Log closes. Call cancel when done.
func (l *Log) Subscribe() (entries []Entry, live <-chan Entry, cancel func()) {
	l.mu.Lock()
	defer l.mu.Unlock()
	ch := make(chan Entry, subscriberBuffer)
	l.subs[ch] = struct{}{}
	return slices.Clone(l.entries), ch, func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		if _, ok := l.subs[ch]; ok {
			delete(l.subs, ch)
			close(ch)
		}
	}
}

// Clear empties the list and tells the open tabs, in one step.
func (l *Log) Clear() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.entries = nil
	l.sendLocked(l.stampLocked(Entry{Kind: KindCleared, Level: Info, Source: SourceStudio}))
}

// CloseSubscribers ends every live stream, so a server shutdown does not wait for open tabs.
func (l *Log) CloseSubscribers() {
	l.mu.Lock()
	defer l.mu.Unlock()
	for ch := range l.subs {
		delete(l.subs, ch)
		close(ch)
	}
}
