package progress

import (
	"context"
	"errors"
	"math"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

const (
	book  = "aaaaaaaaaaaa"
	book2 = "bbbbbbbbbbbb"
	chap  = "cccccccccccc"
)

func place(offset float64) *Place {
	return &Place{ChapterID: chap, Part: 1, Offset: offset, SentenceID: "s1", SentenceIndex: 3}
}

func openTemp(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestFirstSaveSecondSaveAndStaleRevision(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	if _, err := s.Get(ctx, "u1", book); !errors.Is(err, ErrNotFound) {
		t.Fatalf("empty get = %v", err)
	}

	p1, err := s.Put(ctx, "u1", book, Save{Revision: 0, Device: "phone", Stopped: place(10), Interaction: place(5)})
	if err != nil || p1.Revision != 1 || p1.Device != "phone" || p1.Stopped.Offset != 10 || p1.Interaction.Offset != 5 {
		t.Fatalf("first save: %v %+v", err, p1)
	}
	// A tick only moves the Stopped Place; the Last Interaction Place stays.
	p2, err := s.Put(ctx, "u1", book, Save{Revision: 1, Device: "phone", Stopped: place(60)})
	if err != nil || p2.Revision != 2 || p2.Stopped.Offset != 60 || p2.Interaction.Offset != 5 {
		t.Fatalf("second save: %v %+v", err, p2)
	}

	// Another device that still has revision 1 must be refused and nothing may change.
	_, err = s.Put(ctx, "u1", book, Save{Revision: 1, Device: "tablet", Stopped: place(1), Interaction: place(1)})
	var ce *ConflictError
	if !errors.As(err, &ce) || ce.Current.Revision != 2 || ce.Current.Device != "phone" || ce.Current.Stopped.Offset != 60 {
		t.Fatalf("stale save: %v", err)
	}
	if ce.Error() == "" {
		t.Fatal("empty message")
	}
	got, _ := s.Get(ctx, "u1", book)
	if got.Revision != 2 || got.Device != "phone" || got.Stopped.Offset != 60 {
		t.Fatalf("stale save changed data: %+v", got)
	}

	// "Keep this place" is a save with the fresh revision, so a deliberate backward seek is allowed.
	p3, err := s.Put(ctx, "u1", book, Save{Revision: 2, Device: "tablet", Stopped: place(1), Interaction: place(1)})
	if err != nil || p3.Revision != 3 || p3.Stopped.Offset != 1 {
		t.Fatalf("keep: %v %+v", err, p3)
	}
}

func TestRevisionZeroForExistingAndUnknownRevision(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	if _, err := s.Put(ctx, "u1", book, Save{Revision: 0, Device: "d", Stopped: place(1)}); err != nil {
		t.Fatal(err)
	}
	// A device that never saw this Book's Progress (revision 0) is stale too.
	var ce *ConflictError
	if _, err := s.Put(ctx, "u1", book, Save{Revision: 0, Device: "d2", Stopped: place(2)}); !errors.As(err, &ce) || ce.Current.Revision != 1 {
		t.Fatalf("revision 0 over existing: %v", err)
	}
	// A revision the server never had (for example after a reset) conflicts with an empty record.
	if _, err := s.Put(ctx, "u1", book2, Save{Revision: 7, Device: "d", Stopped: place(2)}); !errors.As(err, &ce) || ce.Current.Revision != 0 || ce.Current.BookID != book2 {
		t.Fatalf("unknown revision: %v %+v", err, ce)
	}
}

func TestListenersAreIsolatedAndListed(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	base := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return base }
	_, _ = s.Put(ctx, "u1", book, Save{Device: "d", Stopped: place(1)})
	s.now = func() time.Time { return base.Add(time.Hour) }
	_, _ = s.Put(ctx, "u1", book2, Save{Device: "d", Stopped: place(2)})
	_, _ = s.Put(ctx, "u2", book, Save{Device: "d", Stopped: place(99)})

	list, err := s.List(ctx, "u1")
	if err != nil || len(list) != 2 || list[0].BookID != book2 || list[1].BookID != book || list[0].Revision != 1 {
		t.Fatalf("list: %v %+v", err, list)
	}
	other, _ := s.Get(ctx, "u2", book)
	if other.Stopped.Offset != 99 {
		t.Fatal("listeners share data")
	}
	if l, _ := s.List(ctx, "nobody"); l == nil || len(l) != 0 {
		t.Fatalf("empty list must be a non-nil empty slice, got %#v", l)
	}
}

func TestValidation(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	ok := Save{Device: "phone 1", Stopped: place(1)}
	bad := map[string]Save{
		"negative revision": {Revision: -1, Device: "d", Stopped: place(1)},
		"no device":         {Stopped: place(1)},
		"bad device":        {Device: "x<script>", Stopped: place(1)},
		"nothing":           {Device: "d"},
		"bad chapter":       {Device: "d", Stopped: &Place{ChapterID: "../x", Part: 1}},
		"part zero":         {Device: "d", Stopped: &Place{ChapterID: chap, Part: 0}},
		"part huge":         {Device: "d", Stopped: &Place{ChapterID: chap, Part: 100000}},
		"negative offset":   {Device: "d", Stopped: &Place{ChapterID: chap, Part: 1, Offset: -1}},
		"huge offset":       {Device: "d", Stopped: &Place{ChapterID: chap, Part: 1, Offset: maxOffset + 1}},
		"nan offset":        {Device: "d", Stopped: &Place{ChapterID: chap, Part: 1, Offset: math.NaN()}},
		"inf offset":        {Device: "d", Stopped: &Place{ChapterID: chap, Part: 1, Offset: math.Inf(1)}},
		"bad sentence":      {Device: "d", Stopped: &Place{ChapterID: chap, Part: 1, SentenceID: "a b"}},
		"bad index":         {Device: "d", Stopped: &Place{ChapterID: chap, Part: 1, SentenceIndex: -1}},
		"bad interaction":   {Device: "d", Interaction: &Place{ChapterID: "x", Part: 1}},
	}
	for name, in := range bad {
		if _, err := s.Put(ctx, "u1", book, in); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if _, err := s.Put(ctx, "u1", "not-an-id", ok); !errors.Is(err, ErrInvalid) {
		t.Errorf("bad book id: %v", err)
	}
	if _, err := s.Put(ctx, "u1", book, ok); err != nil {
		t.Errorf("valid save: %v", err)
	}
	if !ValidID(book) || ValidID("ABCDEFABCDEF") || ValidID("") {
		t.Error("ValidID")
	}
}

func TestConcurrentSavesWithTheSameRevisionAllowExactlyOne(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	if _, err := s.Put(ctx, "u1", book, Save{Device: "d", Stopped: place(1)}); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	results := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := s.Put(ctx, "u1", book, Save{Revision: 1, Device: "d", Stopped: place(float64(i))})
			results <- err
		}()
	}
	wg.Wait()
	close(results)
	won := 0
	for err := range results {
		var ce *ConflictError
		switch {
		case err == nil:
			won++
		case !errors.As(err, &ce):
			t.Fatalf("unexpected error %v", err)
		}
	}
	if won != 1 {
		t.Fatalf("%d saves won, want exactly 1", won)
	}
}

func TestPersistsAcrossReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = s.Put(context.Background(), "u1", book, Save{Device: "d", Stopped: place(42)})
	_ = s.Close()
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	p, err := s.Get(context.Background(), "u1", book)
	if err != nil || p.Stopped.Offset != 42 || p.UpdatedAt.IsZero() {
		t.Fatalf("%v %+v", err, p)
	}
}

func TestOpenFailsOnBadPath(t *testing.T) {
	if _, err := Open(filepath.Join(t.TempDir(), "missing", "dir", "app.db")); err == nil {
		t.Fatal("want error")
	}
}

func TestListSortsByTimeEvenWithTrailingZeros(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	base := time.Date(2026, 12, 20, 10, 0, 5, 0, time.UTC)
	s.now = func() time.Time { return base.Add(500 * time.Millisecond) }
	_, _ = s.Put(ctx, "u1", book, Save{Device: "d", Stopped: place(1)})
	s.now = func() time.Time { return base.Add(time.Second) } // exact second: no fraction digits
	_, _ = s.Put(ctx, "u1", book2, Save{Device: "d", Stopped: place(2)})
	list, _ := s.List(ctx, "u1")
	if len(list) != 2 || list[0].BookID != book2 {
		t.Fatalf("newest must come first: %+v", list)
	}
}
