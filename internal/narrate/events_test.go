package narrate

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/safari3308/audiobook/internal/activity"
	"github.com/safari3308/audiobook/internal/tts"
)

func kindsOf(entries []activity.Entry) map[string]int {
	kinds := map[string]int{}
	for _, e := range entries {
		kinds[e.Kind]++
	}
	return kinds
}

func TestManagerReportsTheFeed(t *testing.T) {
	store, bk := newBook(t)
	m := NewManager(store, &fakeSynth{}, &fakeEncoder{})
	if err := m.Start(bk.ID, nil); err != nil {
		t.Fatal(err)
	}
	waitDone(t, m, bk.ID)
	entries := m.Log().Entries()
	jobs := 0
	for _, e := range entries {
		if e.Source != activity.SourceNarration || e.BookID != bk.ID || e.Level != activity.Info {
			t.Fatalf("entry = %+v", e)
		}
		if e.Job != nil {
			jobs++
		}
		wantQuota := map[string]activity.Quota{EventChunkStarted: activity.QuotaPassage, EventChunkDone: activity.QuotaPassage, EventChapterDone: activity.QuotaChapter}[e.Kind]
		if e.Quota != wantQuota {
			t.Fatalf("%s has quota %q", e.Kind, e.Quota)
		}
	}
	kinds := kindsOf(entries)
	if kinds[EventJobStarted] != 1 || kinds[EventChunkStarted] != 4 || kinds[EventChunkDone] != 4 || kinds[EventChapterDone] != 2 || kinds[EventJobEnded] != 1 {
		t.Fatalf("kinds = %v", kinds)
	}
	last := entries[len(entries)-1]
	job, _ := last.Job.(*Job)
	if last.Kind != EventJobEnded || last.State != JobDone || jobs != 1 || job == nil || job.State != JobDone || job.ID == "" {
		t.Fatalf("last = %+v, %d snapshots", last, jobs)
	}

	// Narrating again uses the chunk cache, and the entries of the job before stay.
	if err := m.Start(bk.ID, []string{bk.Chapters[0].ID}); err != nil {
		t.Fatal(err)
	}
	waitDone(t, m, bk.ID)
	again := m.Log().Entries()
	if len(again) <= len(entries) || kindsOf(again)[EventJobStarted] != 2 {
		t.Fatalf("entries of the job before are gone: %v", kindsOf(again))
	}
	for _, e := range again[len(entries):] {
		if e.Kind == EventChunkDone && !e.Cached {
			t.Fatalf("second run should come from the cache: %+v", e)
		}
	}
	if m.Job(bk.ID).ID == job.ID {
		t.Fatal("each job has its own id")
	}
}

func TestManagerReportsFailureWithoutSecretsOrBookText(t *testing.T) {
	store, bk := newBook(t)
	const token = "tts-token-123456"
	syn := &fakeSynth{fail: func(string) error { return errors.New("boom " + token + " at http://u:pw123456@host/x?k=1") }}
	m := NewManager(store, syn, &fakeEncoder{})
	m.UseLog(activity.New(activity.Secrets{Values: []string{token}}))
	_ = m.Start(bk.ID, nil)
	waitDone(t, m, bk.ID)
	var failed *activity.Entry
	for _, e := range m.Log().Entries() {
		if e.Kind == EventChapterFailed {
			failed = &e
		}
	}
	if failed == nil || failed.Level != activity.Error || failed.BookID != bk.ID || failed.ChapterID == "" || failed.ChapterTitle == "" || !strings.Contains(failed.Error, "boom") {
		t.Fatalf("failed = %+v", failed)
	}
	all := failed.Error
	for _, f := range m.Job(bk.ID).Failures {
		all += f.Error
	}
	if strings.Contains(all, token) || strings.Contains(all, "pw123456") || strings.Contains(all, "k=1") {
		t.Fatalf("a secret is in %q", all)
	}
	entries := m.Log().Entries()
	ended := entries[len(entries)-1]
	if ended.Kind != EventJobEnded || ended.Level != activity.Warning || ended.State != JobFailed || ended.Count != 2 {
		t.Fatalf("ended = %+v", ended)
	}
}

// retrySynth tries each passage again once, the way the TTS client does.
type retrySynth struct{ fakeSynth }

func (s *retrySynth) Synthesize(ctx context.Context, text, lang, voice string, speed float64) (tts.Audio, error) {
	srvCtx := ctx
	client := tts.New("http://127.0.0.1:1", "")
	client.Sleep = func(context.Context, time.Duration) error { return nil }
	_, _ = client.Synthesize(srvCtx, text, lang, voice, speed) // nothing listens: three attempts, two retries
	return s.fakeSynth.Synthesize(ctx, text, lang, voice, speed)
}

func TestManagerReportsAPassageTriedAgain(t *testing.T) {
	store, bk := newBook(t)
	m := NewManager(store, &retrySynth{}, &fakeEncoder{})
	_ = m.Start(bk.ID, []string{bk.Chapters[0].ID})
	waitDone(t, m, bk.ID)
	var got []activity.Entry
	for _, e := range m.Log().Entries() {
		if e.Kind == EventTTSRetry {
			got = append(got, e)
		}
	}
	if len(got) == 0 {
		t.Fatal("no retry reported")
	}
	e := got[0]
	if e.Source != activity.SourceTTS || e.Level != activity.Warning || e.Quota != activity.QuotaPassage || e.BookID != bk.ID || e.ChapterID != bk.Chapters[0].ID || e.Chunk != 1 || e.Attempt != 2 || e.Error == "" {
		t.Fatalf("%+v", e)
	}
}

func TestClearingAudioAndCacheIsReported(t *testing.T) {
	store, bk := newBook(t)
	m := NewManager(store, &fakeSynth{}, &fakeEncoder{})
	_ = m.Start(bk.ID, nil)
	waitDone(t, m, bk.ID)
	cid := bk.Chapters[0].ID
	last := func() activity.Entry {
		all := m.Log().Entries()
		return all[len(all)-1]
	}
	if _, err := m.ClearChapterAudio(bk.ID, cid); err != nil {
		t.Fatal(err)
	}
	if e := last(); e.Kind != EventAudioCleared || e.Source != activity.SourceAudio || e.BookID != bk.ID || e.ChapterID != cid || e.ChapterTitle != bk.Chapters[0].Title || e.Count != 1 || e.Bytes == 0 {
		t.Fatalf("%+v", e)
	}
	if _, err := m.ClearCache(bk.ID); err != nil {
		t.Fatal(err)
	}
	if e := last(); e.Kind != EventCacheCleared || e.BookID != bk.ID || e.ChapterID != "" {
		t.Fatalf("%+v", e)
	}
	if _, err := m.ClearAudio(bk.ID); err != nil {
		t.Fatal(err)
	}
	if e := last(); e.Kind != EventAudioCleared || e.ChapterID != "" || e.Count != 1 {
		t.Fatalf("%+v", e)
	}
	// What was narrated stays in the Console.
	if kindsOf(m.Log().Entries())[EventJobEnded] != 1 {
		t.Fatal("clearing audio emptied the Console")
	}
	n := len(m.Log().Entries())
	if _, err := m.ClearChapterAudio(bk.ID, "0000000000000000"); err == nil {
		t.Fatal("no error")
	}
	if len(m.Log().Entries()) != n {
		t.Fatalf("a Chapter that does not exist is not news: %+v", last())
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

// A tab that reads nothing never delays narration.
func TestNarrationDoesNotWaitForASlowTab(t *testing.T) {
	store, bk := newBook(t)
	m := NewManager(store, &fakeSynth{}, &fakeEncoder{})
	for range 3 {
		_, _, cancel := m.Log().Subscribe()
		defer cancel()
	}
	for range 30 { // fill the queues
		m.Log().Report(activity.Entry{Kind: "x"})
	}
	for range 40 {
		if err := m.Start(bk.ID, []string{bk.Chapters[0].ID, bk.Chapters[1].ID}); err != nil {
			t.Fatal(err)
		}
		waitDone(t, m, bk.ID)
	}
}

func (s *retrySynth) CacheScope() string { return "" }
