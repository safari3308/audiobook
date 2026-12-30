package audiomove

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/safari3308/audiobook/internal/library"
)

// tryPublish publishes b again, and reports the refusal of the plan or the commit.
func (f *fixture) tryPublish(t *testing.T, b book) error {
	t.Helper()
	plan, err := f.lib.Plan(b.manifest.ID, b.files, true, "")
	if err != nil {
		return err
	}
	info, _ := f.lib.Get(b.manifest.ID)
	for _, path := range plan.Need {
		m := f.main
		if path[:5] == "audio" && info.AudioStorage == "nas" {
			m = f.nas
		}
		for _, file := range b.files {
			if file.Path == path {
				_ = m.Put(context.Background(), "blobs/"+file.SHA256, b.content[path], "")
			}
		}
	}
	_, err = f.lib.Commit(b.manifest.ID, b.manifest, b.files, true, "")
	return err
}

func TestAQueuedOrMovingBookCannotBePublishedOrUnpublished(t *testing.T) {
	f := newFixture(t)
	a, b := newBook(bookA), newBook(bookB)
	refused := func(id string, p book) {
		t.Helper()
		if _, err := f.lib.Plan(id, p.files, true, ""); !errors.Is(err, library.ErrAudioMoving) {
			t.Fatal("plan:", err)
		}
		if _, err := f.lib.Commit(id, p.manifest, p.files, true, ""); !errors.Is(err, library.ErrAudioMoving) {
			t.Fatal("commit:", err)
		}
		if err := f.lib.Delete(id); !errors.Is(err, library.ErrAudioMoving) {
			t.Fatal("unpublish:", err)
		}
	}
	started, release := waiting(f.nas)
	defer release()
	moveA := f.add(t, bookA, "nas")
	f.add(t, bookB, "nas")
	refused(bookB, b) // queued
	f.run(t)
	<-started
	refused(bookA, a) // moving
	release()
	f.until(t, moveA.ID, Done)
	f.until(t, f.moveOf(t, bookB), Done)
	if err := f.tryPublish(t, a); err != nil {
		t.Fatal(err)
	}
	if err := f.lib.Delete(bookB); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) moveOf(t *testing.T, book string) int64 {
	t.Helper()
	moves, err := f.q.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range moves {
		if m.Book == book {
			return m.ID
		}
	}
	t.Fatal("no move of " + book)
	return 0
}

// Moves, publishes, unpublishes and cleanups at once: whatever wins, a published Book has its files where its
// record says.
func TestMovesPublishesAndUnpublishesAtOnce(t *testing.T) {
	f := newFixture(t)
	f.run(t)
	var wg sync.WaitGroup
	do := func(fn func(i int)) {
		wg.Go(func() {
			for i := range 30 {
				fn(i)
			}
		})
	}
	allowed := func(err error) {
		if err != nil && !errors.Is(err, library.ErrConflict) && !errors.Is(err, library.ErrNotFound) {
			t.Error(err)
		}
	}
	ctx := context.Background()
	do(func(i int) {
		_, err := f.q.Add(ctx, bookA, []string{"nas", "main"}[i%2], "")
		allowed(err)
	})
	do(func(int) { allowed(f.tryPublish(t, newBook(bookA))) })
	do(func(i int) {
		if i%5 == 0 {
			allowed(f.lib.Delete(bookA))
		}
	})
	do(func(int) { allowed(f.lib.GC(ctx)) })
	wg.Wait()
	for deadline := time.Now().Add(5 * time.Second); len(f.q.Moving()) > 0; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			moves, _ := f.q.List(ctx)
			t.Fatalf("moves do not end: %+v", moves)
		}
	}
	if err := f.lib.GC(ctx); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{bookA, bookB} {
		info, err := f.lib.Get(id)
		if errors.Is(err, library.ErrNotFound) {
			continue
		}
		for _, file := range info.Files {
			m := f.main
			if info.AudioStorage == "nas" && file.Path[:5] == "audio" {
				m = f.nas
			}
			if _, _, err := m.Open(ctx, "blobs/"+file.SHA256, nil); err != nil {
				t.Errorf("book %s (audio in %q) lost %s: %v", id, info.AudioStorage, file.Path, err)
			}
		}
	}
}
