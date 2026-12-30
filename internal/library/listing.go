package library

// A listing is one call that asks for page after page, so how long it takes grows with the blobs a Storage
// holds. It is bounded by the wait for each page, which tells a Storage that hangs from a large one.

import (
	"context"
	"sync/atomic"
	"time"
)

const (
	// listTotal bounds a listing of an Audio Storage that a publish waits for.
	listTotal = 5 * time.Minute
	// cleanListTotal bounds the listing of a cleanup, which nothing waits for and which is what frees space.
	cleanListTotal = time.Hour
)

type progressKey struct{}

// listContext returns a context for one listing: it ends when nothing arrives for idle, and after total.
// answered says whether anything arrived.
func listContext(parent context.Context, idle, total time.Duration) (ctx context.Context, answered func() bool, cancel context.CancelFunc) {
	bounded, stopTotal := context.WithTimeout(parent, total)
	ctx, stop := context.WithCancelCause(bounded)
	timer := time.AfterFunc(idle, func() { stop(context.DeadlineExceeded) })
	var got atomic.Bool
	ctx = context.WithValue(ctx, progressKey{}, func() {
		got.Store(true)
		timer.Reset(idle)
	})
	return ctx, got.Load, func() {
		timer.Stop()
		stop(nil)
		stopTotal()
	}
}

// progressed tells the listing of ctx that the Storage sent something. A driver listing calls it as pages arrive.
func progressed(ctx context.Context) {
	if f, ok := ctx.Value(progressKey{}).(func()); ok {
		f()
	}
}
