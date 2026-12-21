package narrate

import (
	"errors"
	"testing"
	"time"
)

func TestFeedKeepsNewestEventsAndSequence(t *testing.T) {
	f := NewFeed()
	for i := 0; i < FeedSize+25; i++ {
		f.Publish(Event{Kind: EventChunkDone, Chunk: i})
	}
	all := f.Since(0)
	if len(all) != FeedSize || all[0].Seq != 26 || all[len(all)-1].Seq != FeedSize+25 {
		t.Fatalf("kept %d events from %d to %d", len(all), all[0].Seq, all[len(all)-1].Seq)
	}
	if got := f.Since(FeedSize + 20); len(got) != 5 {
		t.Fatalf("since = %d events", len(got))
	}
}

func TestFeedSubscribeHasNoGapAndDropsForSlowClient(t *testing.T) {
	f := NewFeed()
	f.Publish(Event{Kind: EventJobStarted})
	backlog, live, cancel := f.Subscribe(0)
	if len(backlog) != 1 {
		t.Fatalf("backlog = %d", len(backlog))
	}
	f.Publish(Event{Kind: EventChunkStarted})
	if e := <-live; e.Kind != EventChunkStarted || e.Seq != 2 {
		t.Fatalf("live = %+v", e)
	}
	for i := 0; i < subscriberBuffer+10; i++ { // never read: Publish must not block
		f.Publish(Event{Kind: EventChunkDone})
	}
	cancel()
	cancel() // idempotent
	if _, open := <-drain(live); open {
		t.Fatal("channel should be closed after cancel")
	}
}

func drain(ch <-chan Event) <-chan Event {
	out := make(chan Event)
	go func() {
		defer close(out)
		for range ch {
		}
	}()
	return out
}

func TestFeedClearTellsSubscribersAndEmpties(t *testing.T) {
	f := NewFeed()
	f.Publish(Event{Kind: EventJobStarted})
	_, live, cancel := f.Subscribe(0)
	defer cancel()
	f.Clear()
	if e := <-live; e.Kind != EventCleared {
		t.Fatalf("event = %+v", e)
	}
	if n := len(f.Since(0)); n != 0 {
		t.Fatalf("feed has %d events after clear", n)
	}
}

func TestFeedClearAfterAndReset(t *testing.T) {
	f := NewFeed()
	f.Publish(Event{Kind: EventJobEnded})
	f.ClearAfter(10 * time.Millisecond)
	deadline := time.Now().Add(2 * time.Second)
	for len(f.Since(0)) != 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if len(f.Since(0)) != 0 {
		t.Fatal("timer did not clear the feed")
	}
	// A new job cancels the pending clear.
	f.Publish(Event{Kind: EventJobStarted})
	f.ClearAfter(30 * time.Millisecond)
	f.Reset()
	f.Publish(Event{Kind: EventJobStarted})
	time.Sleep(80 * time.Millisecond)
	if len(f.Since(0)) != 1 {
		t.Fatal("reset must stop the pending clear")
	}
}

func TestManagerPublishesFeedEvents(t *testing.T) {
	store, bk := newBook(t)
	m := NewManager(store, &fakeSynth{}, &fakeEncoder{})
	if err := m.Start(bk.ID, nil); err != nil {
		t.Fatal(err)
	}
	waitDone(t, m, bk.ID)
	kinds := map[string]int{}
	var last Event
	for _, e := range m.Feed().Since(0) {
		kinds[e.Kind]++
		last = e
		if e.Job == nil || e.BookID != bk.ID {
			t.Fatalf("event without job or book: %+v", e)
		}
	}
	if kinds[EventJobStarted] != 1 || kinds[EventChunkStarted] != 4 || kinds[EventChunkDone] != 4 || kinds[EventChapterDone] != 2 || kinds[EventJobEnded] != 1 {
		t.Fatalf("kinds = %v", kinds)
	}
	if last.Kind != EventJobEnded || last.Job.State != JobDone {
		t.Fatalf("last = %+v", last)
	}
	// Narrating again uses the chunk cache: events say so, and the feed starts fresh.
	_ = m.Start(bk.ID, []string{bk.Chapters[0].ID})
	waitDone(t, m, bk.ID)
	for _, e := range m.Feed().Since(0) {
		if e.Kind == EventJobStarted && e.Seq <= last.Seq {
			t.Fatal("previous job's events should be gone")
		}
		if e.Kind == EventChunkDone && !e.Cached {
			t.Fatalf("second run should come from the cache: %+v", e)
		}
	}
}

func TestManagerFeedReportsFailure(t *testing.T) {
	store, bk := newBook(t)
	syn := &fakeSynth{fail: func(string) error { return errors.New("boom") }}
	m := NewManager(store, syn, &fakeEncoder{})
	_ = m.Start(bk.ID, nil)
	waitDone(t, m, bk.ID)
	var failed *Event
	for _, e := range m.Feed().Since(0) {
		if e.Kind == EventChapterFailed {
			e := e
			failed = &e
		}
	}
	if failed == nil || failed.Error == "" || failed.Job.State != JobRunning && failed.Job.State != JobFailed {
		t.Fatalf("failed = %+v", failed)
	}
}

func TestUpcomingLimitsToThree(t *testing.T) {
	cs := []Chunk{{Text: "a"}, {Text: "b"}, {Text: "c"}, {Text: "d"}, {Text: "e"}}
	if got := upcoming(cs, 0); len(got) != 3 || got[0] != "b" {
		t.Fatalf("upcoming = %v", got)
	}
	if got := upcoming(cs, 4); len(got) != 0 {
		t.Fatalf("upcoming at end = %v", got)
	}
}

func TestFeedDisconnectsSlowSubscriberSoItCanReplay(t *testing.T) {
	f := NewFeed()
	_, live, cancel := f.Subscribe(0)
	defer cancel()
	for i := 0; i < subscriberBuffer+5; i++ { // never read
		f.Publish(Event{Kind: EventChunkDone})
	}
	n := 0
	for range live { // drains the buffer, then sees the close
		n++
	}
	if n != subscriberBuffer {
		t.Fatalf("got %d buffered events", n)
	}
	// A reconnect with the last seen id replays what was missed.
	if got := f.Since(int64(n)); len(got) != 5 {
		t.Fatalf("replay = %d events", len(got))
	}
}

func TestFeedStaleTimerDoesNotClearNewFeed(t *testing.T) {
	f := NewFeed()
	f.ClearAfter(20 * time.Millisecond)
	f.Reset() // new job
	f.Publish(Event{Kind: EventJobStarted})
	time.Sleep(120 * time.Millisecond)
	if len(f.Since(0)) != 1 {
		t.Fatal("an old timer wiped the new job's events")
	}
}

func TestFeedCloseSubscribers(t *testing.T) {
	f := NewFeed()
	_, live, _ := f.Subscribe(0)
	f.CloseSubscribers()
	if _, open := <-live; open {
		t.Fatal("stream should be closed")
	}
}
