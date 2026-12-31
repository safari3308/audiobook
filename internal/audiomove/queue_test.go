package audiomove

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/safari3308/audiobook/internal/library"
)

func TestMovesRunInTheOrderAskedFor(t *testing.T) {
	f := newFixture(t)
	b := f.add(t, bookB, "nas")
	a := f.add(t, bookA, "nas")
	if a.State != Queued || a.From != "main" || a.To != "nas" || a.Title != "Book a" || a.FilesTotal != 2 || a.BytesTotal == 0 || a.AskedBy != "admin@example.test" {
		t.Fatalf("%+v", a)
	}
	var mu sync.Mutex
	var order []string
	f.nas.set(func() {
		f.nas.put = func(_ context.Context, key string) error {
			mu.Lock()
			defer mu.Unlock()
			for _, id := range []string{bookA, bookB} {
				for _, file := range newBook(id).files {
					if "blobs/"+file.SHA256 == key {
						order = append(order, id[:1])
					}
				}
			}
			return nil
		}
	})
	f.run(t)
	for _, id := range []int64{a.ID, b.ID} {
		if m := f.until(t, id, Done); m.FilesDone != 2 || m.BytesDone != m.BytesTotal || m.Error != "" {
			t.Fatalf("%+v", m)
		}
	}
	if got := strings.Join(order, ""); got != "bbaa" {
		t.Fatalf("order %s", got)
	}
	if f.storageOf(t, bookA) != "nas" || f.storageOf(t, bookB) != "nas" || len(f.q.Moving()) != 0 {
		t.Fatal("not moved")
	}
	moves, err := f.q.List(context.Background())
	if err != nil || len(moves) != 2 || moves[0].ID != b.ID {
		t.Fatalf("%+v %v", moves, err)
	}
	// A later move of a Book replaces the finished one.
	again := f.add(t, bookB, "main")
	f.until(t, again.ID, Done)
	if _, err := f.q.get(context.Background(), b.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestAddRefuses(t *testing.T) {
	f := newFixture(t)
	refused := func(book, to string, want error, text string) {
		t.Helper()
		if _, err := f.q.Add(context.Background(), book, to, ""); !errors.Is(err, want) || !strings.Contains(err.Error(), text) {
			t.Fatal(err)
		}
	}
	refused("cccccccccccc", "nas", library.ErrNotFound, "")
	refused(bookA, "gone", library.ErrStorageRefused, "not configured")
	refused(bookA, "main", library.ErrConflict, "already in storage")
	f.nas.set(func() { f.nas.objs["library.json"] = []byte(`{"id":"another","storage":"nas"}`) })
	refused(bookA, "nas", library.ErrStorageRefused, "another Library")
	f.nas.set(func() { f.nas.objs["library.json"] = []byte("damaged") })
	refused(bookA, "nas", library.ErrStorageRefused, "another Library")
	f.nas.set(func() { delete(f.nas.objs, "library.json") })

	b := newBook(bookA)
	b.files[1].SHA256, b.files[1].MD5 = strings.Repeat("0", 64), strings.Repeat("0", 32)
	if _, err := f.lib.Plan(bookA, b.files, true, ""); err != nil {
		t.Fatal(err)
	}
	refused(bookA, "nas", library.ErrConflict, "being published")

	f.add(t, bookB, "nas")
	refused(bookB, "nas", library.ErrConflict, "being moved")
	if len(f.q.Moving()) != 1 {
		t.Fatal(f.q.Moving())
	}
	// A Storage that is off is accepted: the move waits for it.
	f.publish(t, newBook(bookA))
	f.nas.set(func() { f.nas.off = true })
	f.add(t, bookA, "nas")
}

func TestAMoveGoesOnAfterARestart(t *testing.T) {
	f := newFixture(t)
	first := "blobs/" + newBook(bookA).files[1].SHA256
	stuck := make(chan struct{})
	f.nas.set(func() {
		f.nas.put = func(ctx context.Context, key string) error {
			if key != first {
				close(stuck)
				<-ctx.Done()
				return ctx.Err()
			}
			return nil
		}
	})
	a := f.add(t, bookA, "nas")
	b := f.add(t, bookB, "nas")
	stop := f.run(t)
	<-stuck
	for deadline := time.Now().Add(5 * time.Second); f.move(t, a.ID).FilesDone != 1; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the first file did not arrive")
		}
	}
	began := time.Now()
	stop()
	if time.Since(began) > 2*time.Second {
		t.Fatal("stopping took long")
	}
	if m := f.move(t, a.ID); m.State != Copying || f.storageOf(t, bookA) != "" {
		t.Fatalf("%+v", m)
	}

	f.nas.set(func() { f.nas.put, f.nas.puts = nil, 0 })
	f.open(t)
	if to := f.q.Moving(); to[bookA] != "nas" || to[bookB] != "nas" {
		t.Fatal(to)
	}
	f.run(t)
	f.until(t, a.ID, Done)
	f.until(t, b.ID, Done)
	if f.nas.puts != 3 {
		t.Fatalf("%d uploads after the restart, want the 3 files that had not arrived", f.nas.puts)
	}
}

func TestAFailingStorageStopsAMoveAndTheNextGoesOn(t *testing.T) {
	f := newFixture(t)
	tries := 0
	var mu sync.Mutex
	f.nas.set(func() {
		f.nas.put = func(_ context.Context, key string) error {
			if key == "blobs/"+newBook(bookA).files[4].SHA256 {
				mu.Lock()
				defer mu.Unlock()
				tries++
				return errors.New("disk error")
			}
			return nil
		}
	})
	a := f.add(t, bookA, "nas")
	b := f.add(t, bookB, "nas")
	f.run(t)
	f.until(t, b.ID, Done)
	m := f.until(t, a.ID, Stopped)
	if m.ErrorCode != "storage_unavailable" || m.ErrorStorage != "nas" || m.Error != `storage "nas" is unavailable` || f.storageOf(t, bookA) != "" || len(f.q.Moving()) != 0 {
		t.Fatalf("%+v", m)
	}
	mu.Lock()
	got := tries
	mu.Unlock()
	// 5 tries; one more when the first also had the other file arrive, which starts the count again.
	if got != 5 && got != 6 {
		t.Fatalf("%d tries", got)
	}

	f.nas.set(func() { f.nas.put, f.nas.puts = nil, 0 })
	if err := f.q.Continue(context.Background(), a.ID); err != nil {
		t.Fatal(err)
	}
	if m := f.until(t, a.ID, Done); m.Error != "" || f.nas.puts != 1 {
		t.Fatalf("%+v, %d uploads", m, f.nas.puts)
	}
	if err := f.q.Continue(context.Background(), a.ID); !errors.Is(err, ErrState) {
		t.Fatal(err)
	}
	if err := f.q.Continue(context.Background(), 999); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestContinueGoesBehindTheQueue(t *testing.T) {
	f := newFixture(t)
	a := f.add(t, bookA, "nas")
	if _, err := f.q.db.Exec("UPDATE audio_moves SET state=?", Stopped); err != nil {
		t.Fatal(err)
	}
	delete(f.q.locked, bookA)
	b := f.add(t, bookB, "nas")
	if err := f.q.Continue(context.Background(), a.ID); err != nil {
		t.Fatal(err)
	}
	moves, err := f.q.List(context.Background())
	if err != nil || moves[0].ID != b.ID || moves[1].ID != a.ID {
		t.Fatalf("%+v %v", moves, err)
	}
}

func TestAFullStorageStopsAMoveAtOnce(t *testing.T) {
	f := newFixture(t)
	f.nasLimit = 1
	f.open(t)
	f.q.pauses = []time.Duration{time.Hour}
	a := f.add(t, bookA, "nas")
	f.run(t)
	if m := f.until(t, a.ID, Stopped); !strings.Contains(m.Error, "is full") {
		t.Fatalf("%+v", m)
	}
}

func TestCancel(t *testing.T) {
	ctx := context.Background()
	t.Run("running", func(t *testing.T) {
		f := newFixture(t)
		started, release := waiting(f.nas)
		defer release()
		a := f.add(t, bookA, "nas")
		f.run(t)
		<-started
		if err := f.q.Cancel(ctx, a.ID); err != nil {
			t.Fatal(err)
		}
		if m := f.move(t, a.ID); m.State != Cancelled || m.Error != "" || f.storageOf(t, bookA) != "" || len(f.q.Moving()) != 0 {
			t.Fatalf("%+v", m)
		}
		if err := f.q.Cancel(ctx, a.ID); !errors.Is(err, ErrState) {
			t.Fatal(err)
		}
	})
	t.Run("waiting to try again", func(t *testing.T) {
		f := newFixture(t)
		f.q.pauses = []time.Duration{time.Hour}
		f.nas.set(func() { f.nas.off = true })
		a := f.add(t, bookA, "nas")
		f.run(t)
		for deadline := time.Now().Add(5 * time.Second); f.move(t, a.ID).Error == ""; time.Sleep(time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatal("no try failed")
			}
		}
		if err := f.q.Cancel(ctx, a.ID); err != nil {
			t.Fatal(err)
		}
		f.until(t, a.ID, Cancelled)
	})
	t.Run("queued and stopped", func(t *testing.T) {
		f := newFixture(t)
		a := f.add(t, bookA, "nas")
		if err := f.q.Cancel(ctx, a.ID); err != nil {
			t.Fatal(err)
		}
		if m := f.move(t, a.ID); m.State != Cancelled || len(f.q.Moving()) != 0 {
			t.Fatalf("%+v", m)
		}
		b := f.add(t, bookB, "nas")
		if _, err := f.q.db.Exec("UPDATE audio_moves SET state=? WHERE id=?", Stopped, b.ID); err != nil {
			t.Fatal(err)
		}
		if err := f.q.Cancel(ctx, b.ID); err != nil {
			t.Fatal(err)
		}
		f.until(t, b.ID, Cancelled)
		if err := f.q.Cancel(ctx, 999); !errors.Is(err, ErrNotFound) {
			t.Fatal(err)
		}
		if err := f.q.Continue(ctx, b.ID); !errors.Is(err, ErrState) {
			t.Fatal(err)
		}
	})
}

// scripted answers each try of a move from a list.
type scripted struct {
	mu    sync.Mutex
	tries []func(report func(library.MoveProgress)) error
	n     int
}

func (s *scripted) QueueMove(_ context.Context, _, _ string, accept func(library.MoveBook) error) error {
	return accept(library.MoveBook{Title: "T", From: "main", Files: 3, Bytes: 3})
}

func (s *scripted) MoveAudio(_ context.Context, _, _ string, report func(library.MoveProgress)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	try := s.tries[min(s.n, len(s.tries)-1)]
	s.n++
	return try(report)
}

func (s *scripted) QueueMoves(ctx context.Context, ids []string, to string, accept func(string, library.MoveBook) error) []error {
	errs := make([]error, len(ids))
	for i, id := range ids {
		errs[i] = s.QueueMove(ctx, id, to, func(b library.MoveBook) error { return accept(id, b) })
	}
	return errs
}

func (s *scripted) SetMoves(library.Moves) {}

func failing(err error, arrived int) func(func(library.MoveProgress)) error {
	return func(report func(library.MoveProgress)) error {
		if arrived >= 0 {
			report(library.MoveProgress{FilesDone: arrived, FilesTotal: 3})
		}
		return err
	}
}

func scriptedQueue(t *testing.T, tries ...func(func(library.MoveProgress)) error) (*Queue, *scripted, Move) {
	t.Helper()
	f := newFixture(t)
	lib := &scripted{tries: tries}
	q, err := New(f.db.DB(), lib)
	if err != nil {
		t.Fatal(err)
	}
	q.pauses, q.deleting = []time.Duration{0, 0}, 0
	f.q = q
	m := f.add(t, bookA, "nas")
	f.run(t)
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		if m = f.move(t, m.ID); m.State == Stopped || m.State == Done {
			return q, lib, m
		}
		if time.Now().After(deadline) {
			t.Fatalf("%+v", m)
		}
	}
}

func TestTries(t *testing.T) {
	boom := errors.New("secret cause")
	t.Run("an unknown error is not shown", func(t *testing.T) {
		_, lib, m := scriptedQueue(t, failing(boom, -1))
		if m.State != Stopped || lib.n != 3 || strings.Contains(m.Error, "secret") || m.Error == "" {
			t.Fatalf("%+v after %d", m, lib.n)
		}
	})
	t.Run("files that arrive start the count again", func(t *testing.T) {
		_, lib, m := scriptedQueue(t, failing(boom, 0), failing(boom, 1), failing(boom, 2))
		if m.State != Stopped || lib.n != 5 {
			t.Fatalf("%+v after %d", m, lib.n)
		}
	})
	t.Run("waiting for deletes is not a try", func(t *testing.T) {
		deleting := failing(library.ErrStillDeleting, -1)
		_, lib, m := scriptedQueue(t, deleting, deleting, deleting, deleting, failing(nil, 3))
		if m.State != Done || lib.n != 5 || m.Error != "" {
			t.Fatalf("%+v after %d", m, lib.n)
		}
	})
	for name, err := range map[string]error{"refused": library.ErrStorageRefused, "gone": library.ErrNotFound} {
		t.Run(name, func(t *testing.T) {
			if _, lib, m := scriptedQueue(t, failing(err, -1)); m.State != Stopped || lib.n != 1 {
				t.Fatalf("%+v after %d", m, lib.n)
			}
		})
	}
}

func TestADatabaseThatFails(t *testing.T) {
	f := newFixture(t)
	a := f.add(t, bookA, "nas")
	_ = f.db.Close()
	ctx := context.Background()
	if _, err := f.q.List(ctx); err == nil {
		t.Fatal("no error")
	}
	if _, err := f.q.Add(ctx, bookB, "nas", ""); err == nil {
		t.Fatal("no error")
	}
	if err := f.q.Continue(ctx, a.ID); err == nil {
		t.Fatal("no error")
	}
	if err := f.q.Cancel(ctx, a.ID); err == nil {
		t.Fatal("no error")
	}
	if _, err := New(f.db.DB(), f.lib); err == nil {
		t.Fatal("no error")
	}
	stop := f.run(t) // it waits and does not spin
	time.Sleep(10 * time.Millisecond)
	stop()
}

func TestALostFileStopsAMoveAtOnce(t *testing.T) {
	f := newFixture(t)
	f.main.set(func() {
		for key := range f.main.objs {
			if strings.HasPrefix(key, "blobs/") {
				delete(f.main.objs, key)
			}
		}
	})
	f.q.pauses = []time.Duration{time.Hour}
	defer f.run(t)()
	m := f.until(t, f.add(t, bookA, "nas").ID, Stopped)
	if m.ErrorCode != "file_lost" || m.ErrorStorage != "main" {
		t.Fatalf("%+v", m)
	}
}

// A final state that cannot be written is written before anything else happens, so that a cancelled move does
// not come back.
func TestAFinalStateThatCannotBeWritten(t *testing.T) {
	f := newFixture(t)
	started, release := waiting(f.nas)
	defer release()
	stop := f.run(t)
	defer stop()
	id := f.add(t, bookA, "nas").ID
	<-started
	exec := func(query string) {
		t.Helper()
		if _, err := f.db.DB().Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	exec("CREATE TRIGGER full BEFORE UPDATE OF state ON audio_moves WHEN NEW.state='cancelled' BEGIN SELECT RAISE(FAIL, 'disk full'); END")
	ctx := context.Background()
	if err := f.q.Cancel(ctx, id); err == nil || errors.Is(err, ErrState) {
		t.Fatal(err)
	}
	if err := f.q.Cancel(ctx, id); err == nil || errors.Is(err, ErrState) {
		t.Fatal(err)
	}
	exec("DROP TRIGGER full")
	if _, err := f.q.List(ctx); err != nil {
		t.Fatal(err)
	}
	if m := f.move(t, id); m.State != Cancelled {
		t.Fatal(m.State)
	}
	stop()
	f.open(t)
	if m := f.move(t, id); m.State != Cancelled {
		t.Fatal(m.State)
	}
}

func TestAddAllTakesOrRefusesEachBook(t *testing.T) {
	f := newFixture(t)
	errs := f.q.AddAll(context.Background(), []string{bookA, "0123456789ab", bookB, bookA}, "nas", "x")
	list, err := f.q.List(context.Background())
	if err != nil || len(list) != 2 || errs[0] != nil || errs[2] != nil || !errors.Is(errs[1], library.ErrNotFound) || !errors.Is(errs[3], library.ErrAudioMoving) {
		t.Fatal(errs, list, err)
	}
}

func TestOnChangeEmitsTransitionsAndThrottlesProgress(t *testing.T) {
	f := newFixture(t)
	lib := &scripted{tries: []func(func(library.MoveProgress)) error{
		func(report func(library.MoveProgress)) error {
			for i := 1; i <= 10; i++ {
				report(library.MoveProgress{FilesDone: i, FilesTotal: 10, BytesDone: int64(i * 10), BytesTotal: 100})
				time.Sleep(10 * time.Millisecond)
			}
			return nil
		},
	}}
	q, err := New(f.db.DB(), lib)
	if err != nil {
		t.Fatal(err)
	}
	q.progressEvery = 250 * time.Millisecond
	f.q = q

	var mu sync.Mutex
	var events [][]Move
	done := make(chan struct{}, 1)
	q.SetOnChange(func(list []Move) {
		mu.Lock()
		cp := make([]Move, len(list))
		copy(cp, list)
		events = append(events, cp)
		if len(list) == 1 && list[0].State == Done {
			select {
			case done <- struct{}{}:
			default:
			}
		}
		mu.Unlock()
	})

	m := f.add(t, bookA, "nas")
	f.run(t)
	f.until(t, m.ID, Done)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for Done event callback")
	}

	mu.Lock()
	defer mu.Unlock()
	var states []State
	copyingCount := 0
	for _, snap := range events {
		if len(snap) != 1 {
			t.Fatalf("unexpected snap len: %+v", snap)
		}
		states = append(states, snap[0].State)
		if snap[0].State == Copying {
			copyingCount++
		}
	}
	if len(states) < 3 || states[0] != Queued || states[len(states)-1] != Done {
		t.Fatalf("states = %v", states)
	}
	// 10 progress ticks over ~100ms with 250ms throttle: 1 copying transition + 1 first progress emit (<= 3 total copying).
	if copyingCount > 3 {
		t.Fatalf("progress not throttled: copyingCount=%d states=%v", copyingCount, states)
	}
}

func TestOnChangeEmitsContinueAndCancel(t *testing.T) {
	f := newFixture(t)
	var mu sync.Mutex
	var states []State
	f.q.SetOnChange(func(list []Move) {
		mu.Lock()
		if len(list) == 1 {
			states = append(states, list[0].State)
		}
		mu.Unlock()
	})
	m := f.add(t, bookA, "nas")
	if _, err := f.q.db.Exec("UPDATE audio_moves SET state=? WHERE id=?", Stopped, m.ID); err != nil {
		t.Fatal(err)
	}
	f.q.mu.Lock()
	delete(f.q.locked, bookA)
	f.q.mu.Unlock()
	if err := f.q.Continue(context.Background(), m.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.q.Cancel(context.Background(), m.ID); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	want := []State{Queued, Queued, Cancelled}
	if len(states) != len(want) || states[0] != want[0] || states[1] != want[1] || states[2] != want[2] {
		t.Fatalf("states = %v, want %v", states, want)
	}
}

func TestOnChangeTrailingProgressFlush(t *testing.T) {
	f := newFixture(t)
	release := make(chan struct{})
	lib := &scripted{tries: []func(func(library.MoveProgress)) error{
		func(report func(library.MoveProgress)) error {
			report(library.MoveProgress{FilesDone: 0, FilesTotal: 4, BytesDone: 0, BytesTotal: 400})
			report(library.MoveProgress{FilesDone: 1, FilesTotal: 4, BytesDone: 100, BytesTotal: 400})
			report(library.MoveProgress{FilesDone: 2, FilesTotal: 4, BytesDone: 200, BytesTotal: 400})
			report(library.MoveProgress{FilesDone: 3, FilesTotal: 4, BytesDone: 300, BytesTotal: 400})
			<-release // simulate slow final chapter while ticks 1..3 were inside throttle window
			return nil
		},
	}}
	q, err := New(f.db.DB(), lib)
	if err != nil {
		t.Fatal(err)
	}
	q.progressEvery = 80 * time.Millisecond
	f.q = q

	sawTrailing := make(chan int, 1)
	sawDone := make(chan struct{}, 1)
	q.SetOnChange(func(list []Move) {
		if len(list) != 1 {
			return
		}
		if list[0].State == Copying && list[0].FilesDone == 3 {
			select {
			case sawTrailing <- list[0].FilesDone:
			default:
			}
		}
		if list[0].State == Done {
			select {
			case sawDone <- struct{}{}:
			default:
			}
		}
	})

	m := f.add(t, bookA, "nas")
	f.run(t)
	select {
	case got := <-sawTrailing:
		if got != 3 {
			t.Fatalf("trailing FilesDone = %d, want 3", got)
		}
	case <-time.After(time.Second):
		close(release)
		t.Fatal("timed out waiting for coalesced trailing progress flush while copying")
	}
	close(release)
	select {
	case <-sawDone:
	case <-time.After(2 * time.Second):
		t.Fatalf("move %d did not emit Done", m.ID)
	}
}
