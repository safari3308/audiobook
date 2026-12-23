package activity

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

func TestReportStampsInOrder(t *testing.T) {
	l := New(Secrets{})
	l.Report(Entry{Kind: "a", Source: SourceStudio})
	l.Report(Entry{Kind: "b", Level: Error})
	got := l.Entries()
	if len(got) != 2 || got[0].Seq != 1 || got[1].Seq != 2 || got[0].Level != Info || got[1].Level != Error || got[0].At.IsZero() {
		t.Fatalf("%+v", got)
	}
	if l.Run() == "" || l.Run() == New(Secrets{}).Run() {
		t.Fatal("a run of Studio must be told from the next")
	}
}

func TestNilLogDropsReports(t *testing.T) {
	var l *Log
	l.Report(Entry{Kind: "a"})
	if l.Clean("x") != "" {
		t.Fatal("clean")
	}
}

func count(entries []Entry, q Quota) (n int) {
	for _, e := range entries {
		if e.Quota == q {
			n++
		}
	}
	return n
}

// Property test: whatever is reported, the list stays in order, inside its limits, and holds the newest of
// each quota.
func TestQuotasAndOrderHold(t *testing.T) {
	for seed := range 6 {
		rng := rand.New(rand.NewPCG(uint64(seed), 7))
		l := New(Secrets{})
		byQuota := map[Quota][]string{}
		weights := []Quota{QuotaPassage, QuotaPassage, QuotaChapter, QuotaOther}
		if seed%2 == 0 {
			weights = []Quota{QuotaPassage, QuotaOther, QuotaOther, QuotaChapter}
		}
		for i := range 4000 {
			q := weights[rng.IntN(len(weights))]
			kind := fmt.Sprint(i)
			l.Report(Entry{Kind: kind, Quota: q})
			byQuota[q] = append(byQuota[q], kind)
			if i%97 != 0 && i != 3999 {
				continue
			}
			got := l.Entries()
			if !slices.IsSortedFunc(got, func(a, b Entry) int { return int(a.Seq - b.Seq) }) {
				t.Fatal("out of order")
			}
			p, c, o := count(got, QuotaPassage), count(got, QuotaChapter), count(got, QuotaOther)
			if p != min(PassageLimit, len(byQuota[QuotaPassage])) {
				t.Fatalf("seed %d: %d passages of %d", seed, p, len(byQuota[QuotaPassage]))
			}
			if want := min(OtherLimit, len(byQuota[QuotaChapter])+len(byQuota[QuotaOther])); c+o != want {
				t.Fatalf("seed %d: %d others, want %d", seed, c+o, want)
			}
			if want := min(len(byQuota[QuotaOther]), OtherLimit-min(ChapterKeep, len(byQuota[QuotaChapter]))); o < want {
				t.Fatalf("seed %d: %d entries of other kinds stayed, want at least %d", seed, o, want)
			}
			for _, quota := range []Quota{QuotaPassage, QuotaChapter, QuotaOther} {
				var kinds []string
				for _, e := range got {
					if e.Quota == quota {
						kinds = append(kinds, e.Kind)
					}
				}
				if !slices.Equal(kinds, byQuota[quota][len(byQuota[quota])-len(kinds):]) {
					t.Fatalf("seed %d: not the newest of %q", seed, quota)
				}
			}
		}
	}
}

// A Narration Job over thousands of passages and Chapters keeps a Publish that failed before it.
func TestLongNarrationKeepsAnEarlierFailure(t *testing.T) {
	l := New(Secrets{})
	l.Report(Entry{Kind: "publish-failed", Source: SourcePublish, Level: Error})
	for i := range 2100 {
		l.Report(Entry{Kind: "chunk-started", Quota: QuotaPassage, Chunk: i})
		l.Report(Entry{Kind: "chunk-done", Quota: QuotaPassage, Chunk: i, Job: i})
		l.Report(Entry{Kind: "chapter-done", Quota: QuotaChapter})
	}
	got := l.Entries()
	if got[0].Kind != "publish-failed" || len(got) != PassageLimit+OtherLimit {
		t.Fatalf("%d entries, first %q", len(got), got[0].Kind)
	}
	jobs := 0
	for _, e := range got {
		if e.Job != nil {
			jobs++
		}
	}
	if jobs != 1 {
		t.Fatalf("%d job snapshots are kept, want the newest one only", jobs)
	}
}

func TestOthersAloneKeepTheNewest(t *testing.T) {
	l := New(Secrets{})
	for i := range OtherLimit + 5 {
		l.Report(Entry{Kind: fmt.Sprint(i)})
	}
	if got := l.Entries(); len(got) != OtherLimit || got[0].Kind != "5" {
		t.Fatalf("%d %s", len(got), got[0].Kind)
	}
}

func TestSubscribeHasNoGapAndNoOverlap(t *testing.T) {
	l := New(Secrets{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for range 200 {
			l.Report(Entry{Kind: "a"})
		}
	}()
	time.Sleep(time.Millisecond)
	backlog, live, cancel := l.Subscribe()
	defer cancel()
	wg.Wait()
	seen := int64(len(backlog))
	for _, e := range backlog {
		if e.Seq > seen {
			t.Fatalf("backlog %d", e.Seq)
		}
	}
	for seen < 200 {
		e := <-live
		if e.Seq != seen+1 {
			t.Fatalf("got %d after %d", e.Seq, seen)
		}
		seen++
	}
}

func TestASlowOrGoneSubscriberNeverDelaysAReport(t *testing.T) {
	l := New(Secrets{})
	_, slow, _ := l.Subscribe()
	_, _, gone := l.Subscribe()
	gone()
	gone() // twice is fine
	done := make(chan struct{})
	go func() {
		defer close(done)
		var wg sync.WaitGroup
		for range 8 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for range 500 {
					l.Report(Entry{Kind: "a"})
					l.Entries()
				}
				_, _, c := l.Subscribe()
				c()
			}()
		}
		wg.Wait()
		l.Clear()
		l.CloseSubscribers()
		l.Report(Entry{Kind: "after"})
	}()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("a report waited for a subscriber")
	}
	n := 0
	for range slow {
		n++
	}
	if n != subscriberBuffer {
		t.Fatalf("the slow subscriber got %d events before it was disconnected", n)
	}
}

func TestClearEmptiesAndTellsSubscribers(t *testing.T) {
	l := New(Secrets{})
	l.Report(Entry{Kind: "a"})
	_, live, cancel := l.Subscribe()
	defer cancel()
	l.Clear()
	e := <-live
	if e.Kind != KindCleared || e.Seq != 2 || len(l.Entries()) != 0 {
		t.Fatalf("%+v %v", e, l.Entries())
	}
}

func TestLengthsAreCountedInCharacters(t *testing.T) {
	l := New(Secrets{})
	long := strings.Repeat("ữ", 5000)
	l.Report(Entry{Error: long, Name: long, Text: long, ChapterTitle: long, Upcoming: []string{long}})
	e := l.Entries()[0]
	for name, v := range map[string]string{"error": e.Error, "name": e.Name, "text": e.Text, "title": e.ChapterTitle, "upcoming": e.Upcoming[0]} {
		if utf8.RuneCountInString(v) != MaxMessage || !utf8.ValidString(v) || !strings.HasSuffix(v, "…") {
			t.Errorf("%s: %d characters", name, utf8.RuneCountInString(v))
		}
	}
	if utf8.RuneCountInString(e.Details) != MaxDetails {
		t.Errorf("details: %d", utf8.RuneCountInString(e.Details))
	}
	exact := strings.Repeat("é", MaxMessage)
	l.Report(Entry{Error: exact})
	if got := l.Entries()[1]; got.Error != exact || got.Details != "" {
		t.Error("a message of exactly the limit was cut")
	}
	l.Report(Entry{Error: "first line\nsecond line"})
	if got := l.Entries()[2]; got.Error != "first line" || got.Details != "first line\nsecond line" {
		t.Errorf("%q %q", got.Error, got.Details)
	}
}
