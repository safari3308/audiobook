package bookmark

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

const (
	book    = "aaaaaaaaaaaa"
	chapter = "cccccccccccc"
)

var now = time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)

func open(t *testing.T) (*Store, *sql.DB) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	s, err := NewStore(db, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	return s, db
}

func mark(words string, created time.Time) Bookmark {
	return Bookmark{Key: Key{ChapterID: chapter, SentenceID: "abcd1234-3", Start: 2, Text: words}, SentenceIndex: 3, CreatedAt: created}
}

func apply(t *testing.T, s *Store, listener string, in Changes) ([]Bookmark, []Key) {
	t.Helper()
	all, refused, err := s.Apply(context.Background(), listener, book, in)
	if err != nil {
		t.Fatal(err)
	}
	return all, refused
}

func TestSameTwiceKeepsTheEarlierTime(t *testing.T) {
	s, _ := open(t)
	first := now.Add(-2 * time.Hour)
	apply(t, s, "one", Changes{Add: []Bookmark{mark("made up words", now.Add(-time.Hour))}})
	all, _ := apply(t, s, "one", Changes{Add: []Bookmark{mark("made up words", first)}})
	if len(all) != 1 || !all[0].CreatedAt.Equal(first) || all[0].SentenceIndex != 3 {
		t.Fatalf("%+v", all)
	}
	all, _ = apply(t, s, "one", Changes{Add: []Bookmark{mark("made up words", now)}})
	if len(all) != 1 || !all[0].CreatedAt.Equal(first) {
		t.Fatalf("a later time replaced the first: %+v", all)
	}
	// Other words at the same place are another Bookmark.
	if all, _ = apply(t, s, "one", Changes{Add: []Bookmark{mark("made up", now)}}); len(all) != 2 {
		t.Fatalf("%+v", all)
	}
}

func TestFutureAndMissingTimesBecomeNow(t *testing.T) {
	s, _ := open(t)
	all, _ := apply(t, s, "one", Changes{Add: []Bookmark{mark("later", now.Add(time.Hour)), mark("never", time.Time{})}})
	for _, b := range all {
		if !b.CreatedAt.Equal(now) {
			t.Fatalf("%+v", b)
		}
	}
}

func TestRemoveWhatIsGone(t *testing.T) {
	s, _ := open(t)
	k := mark("made up words", now).Key
	apply(t, s, "one", Changes{Add: []Bookmark{mark("made up words", now)}})
	for range 2 {
		if all, _ := apply(t, s, "one", Changes{Remove: []Key{k}}); len(all) != 0 {
			t.Fatalf("%+v", all)
		}
	}
}

func TestLimitPerBook(t *testing.T) {
	s, _ := open(t)
	for i := 0; i < MaxPerBook; i += MaxChanges {
		var in Changes
		for j := range MaxChanges {
			in.Add = append(in.Add, mark(fmt.Sprint("words ", i+j), now))
		}
		apply(t, s, "one", in)
	}
	over := mark("one too many", now)
	all, refused := apply(t, s, "one", Changes{Add: []Bookmark{over, mark("words 0", now)}})
	if len(all) != MaxPerBook || len(refused) != 1 || refused[0] != over.Key {
		t.Fatalf("%d %+v", len(all), refused)
	}
	// A removal in the same request makes room.
	all, refused = apply(t, s, "one", Changes{Add: []Bookmark{over}, Remove: []Key{mark("words 0", now).Key}})
	if len(all) != MaxPerBook || len(refused) != 0 {
		t.Fatalf("%d %+v", len(all), refused)
	}
	// The limit is per Listener.
	if _, refused = apply(t, s, "two", Changes{Add: []Bookmark{over}}); len(refused) != 0 {
		t.Fatalf("%+v", refused)
	}
}

func TestListenersAreApart(t *testing.T) {
	s, db := open(t)
	apply(t, s, "one", Changes{Add: []Bookmark{mark("made up words", now)}})
	if all, _ := apply(t, s, "two", Changes{Remove: []Key{mark("made up words", now).Key}}); len(all) != 0 {
		t.Fatalf("two sees %+v", all)
	}
	for listener, want := range map[string]int{"one": 1, "two": 0} {
		all, err := s.List(context.Background(), listener, book)
		if err != nil || len(all) != want {
			t.Fatalf("%s: %d %v", listener, len(all), err)
		}
	}
	// The table is made again without harm, and keeps what it holds.
	again, err := NewStore(db, nil)
	if err != nil {
		t.Fatal(err)
	}
	if all, err := again.List(context.Background(), "one", book); err != nil || len(all) != 1 {
		t.Fatalf("%d %v", len(all), err)
	}
}

func TestInvalid(t *testing.T) {
	s, _ := open(t)
	good := mark("made up words", now)
	with := func(change func(*Bookmark)) Changes {
		b := good
		change(&b)
		return Changes{Add: []Bookmark{b}}
	}
	many := Changes{}
	for range MaxChanges + 1 {
		many.Remove = append(many.Remove, good.Key)
	}
	cases := map[string]Changes{
		"chapter":            with(func(b *Bookmark) { b.ChapterID = "x" }),
		"sentence":           with(func(b *Bookmark) { b.SentenceID = "" }),
		"start":              with(func(b *Bookmark) { b.Start = -1 }),
		"index":              with(func(b *Bookmark) { b.SentenceIndex = -1 }),
		"no words":           with(func(b *Bookmark) { b.Text = "  " }),
		"too long":           with(func(b *Bookmark) { b.Text = strings.Repeat("ệ", 201) }),
		"not text":           with(func(b *Bookmark) { b.Text = "\xff" }),
		"bad removal":        {Remove: []Key{{}}},
		"added and removed":  {Add: []Bookmark{good}, Remove: []Key{good.Key}},
		"too many at a time": many,
	}
	for name, in := range cases {
		if _, _, err := s.Apply(context.Background(), "one", book, in); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, _, err := s.Apply(context.Background(), "one", "nope", Changes{}); !errors.Is(err, ErrInvalid) {
		t.Error("book id", err)
	}
	if _, err := s.List(context.Background(), "one", "nope"); !errors.Is(err, ErrInvalid) {
		t.Error("book id", err)
	}
	if _, refused := apply(t, s, "one", with(func(b *Bookmark) { b.Text = strings.Repeat("ệ", 200) })); len(refused) != 0 {
		t.Error("200 code points are kept")
	}
}

func TestClosedDatabase(t *testing.T) {
	s, db := open(t)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := NewStore(db, nil); err == nil {
		t.Error("new")
	}
	if _, err := s.List(context.Background(), "one", book); err == nil {
		t.Error("list")
	}
	if _, _, err := s.Apply(context.Background(), "one", book, Changes{}); err == nil {
		t.Error("apply")
	}
}
