package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/minio/minio-go/v7"
)

// A store on a single hard disk syncs every write: one delete can take 20 s, and many at once make each take a
// minute or answer 503. So nothing here has a limit on the whole work, only on a time in which nothing is done.
type pace struct {
	deleters      int           // deletes at once
	deleteTimeout time.Duration // of one attempt
	attempts      int           // of one delete that times out or answers 503
	retryPause    time.Duration // times the number of the attempt
	stall         time.Duration // long work stops when nothing was done for this long
	report        time.Duration // progress is printed at most this often
	now           func() time.Time
}

func defaultPace() pace {
	return pace{
		deleters:      2,
		deleteTimeout: 90 * time.Second,
		attempts:      5,
		retryPause:    5 * time.Second,
		stall:         5 * time.Minute,
		report:        15 * time.Second,
		now:           time.Now,
	}
}

var errStalled = errors.New("nothing was done for too long")

// watch is a long piece of work: it counts what is done, prints how far it is and ends it when it stalls.
type watch struct {
	s     *spike
	what  string
	total int
	timer *time.Timer

	mu      sync.Mutex
	done    int
	start   time.Time
	printed time.Time
}

// watch returns a context that ends, with errStalled as its cause, when step is not called for too long.
func (s *spike) watch(ctx context.Context, what string, total int) (context.Context, *watch, func()) {
	ctx, cancel := context.WithCancelCause(ctx)
	now := s.pace.now()
	w := &watch{s: s, what: what, total: total, start: now, printed: now}
	w.timer = time.AfterFunc(s.pace.stall, func() { cancel(errStalled) })
	return ctx, w, func() {
		w.timer.Stop()
		cancel(nil)
	}
}

// step says that one more is done.
func (w *watch) step() {
	w.timer.Reset(w.s.pace.stall)
	w.mu.Lock()
	defer w.mu.Unlock()
	w.done++
	if now := w.s.pace.now(); now.Sub(w.printed) >= w.s.pace.report {
		w.printed = now
		w.s.print("      %s: %d of %d after %s", w.what, w.done, w.total, now.Sub(w.start).Round(time.Second))
	}
}

// why explains the end of the watched work, when err alone would not.
func (w *watch) why(ctx context.Context, err error) error {
	if !errors.Is(context.Cause(ctx), errStalled) {
		return err
	}
	if err == nil || errors.Is(err, context.Canceled) {
		return fmt.Errorf("stopped: nothing was done for %s", w.s.pace.stall)
	}
	return fmt.Errorf("stopped: nothing was done for %s: %s", w.s.pace.stall, describe(err))
}

// slowDown reports whether a delete failed because the store is too busy, so that trying again may help.
func slowDown(err error) bool {
	var resp minio.ErrorResponse
	if errors.As(err, &resp) {
		return resp.StatusCode == http.StatusServiceUnavailable
	}
	var ne net.Error
	return errors.Is(err, context.DeadlineExceeded) || errors.Is(err, os.ErrDeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout())
}

// remove deletes one object, again while the store is too slow for it.
func (s *spike) remove(ctx context.Context, key string) error {
	for attempt := 1; ; attempt++ {
		one, cancel := context.WithTimeout(ctx, s.pace.deleteTimeout)
		err := s.api.Remove(one, key)
		cancel()
		if err == nil || ctx.Err() != nil || attempt >= s.pace.attempts || !slowDown(err) {
			return err
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(time.Duration(attempt) * s.pace.retryPause):
		}
	}
}

// cleanup removes every object the run made, one by one as Hosting does, and checks that none is left. It ends
// early when nothing is deleted for a long time, or when quit ends.
func (s *spike) cleanup(quit context.Context) {
	const name = "delete (cleanup)"
	s.mu.Lock()
	keys := make([]string, 0, len(s.made))
	for k := range s.made {
		keys = append(keys, k)
	}
	s.mu.Unlock()
	s.print("      removing %d objects; a slow disk takes long (interrupt twice to give up)", len(keys))

	ctx, w, stop := s.watch(quit, "deleted", len(keys))
	defer stop()
	// One failed delete must not leave the others behind. A missing key is deleted without an error in S3, so
	// keys whose upload failed are no harm.
	var (
		once   sync.Once
		failed error
	)
	err := each(ctx, s.pace.deleters, keys, func(ctx context.Context, k string) error {
		if err := s.remove(ctx, k); err != nil {
			once.Do(func() { failed = err })
		} else {
			w.step()
		}
		return nil
	})
	if failed != nil {
		err = failed
	}
	err = w.why(ctx, err)

	switch {
	case quit.Err() != nil:
		err = errors.New("interrupted before everything was deleted")
	default:
		list, cancel := context.WithTimeout(quit, 2*time.Minute)
		defer cancel()
		left, listErr := s.api.List(list, s.prefix)
		switch {
		case listErr != nil && err == nil:
			err = listErr
		case len(left) > 0 && err == nil:
			err = fmt.Errorf("%d objects are still there", len(left))
		case len(left) > 0:
			err = fmt.Errorf("%d objects are still there: %s", len(left), describe(err))
		}
	}
	if !s.result(name, err, "no object left") {
		s.print("      remove what is left under %s in bucket %s by hand", s.prefix, s.cfg.Bucket)
	}
}
