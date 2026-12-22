package library

import (
	"context"
	"sync"
)

// opLock is a mutex with two ranks. A cleanup takes it with LockIdle, which lets everyone waiting in Lock go
// first; a sync.Mutex would let the cleanup take the lock back before a waiter wakes up.
type opLock struct {
	mu      sync.Mutex
	changed *sync.Cond
	held    bool
	waiting int // calls blocked in Lock
}

func newOpLock() *opLock {
	l := &opLock{}
	l.changed = sync.NewCond(&l.mu)
	return l
}

// Lock waits for the holder only.
func (l *opLock) Lock() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.waiting++
	for l.held {
		l.changed.Wait()
	}
	l.waiting--
	l.held = true
}

// LockIdle takes the lock once nobody holds it or waits in Lock. It gives up when ctx ends.
func (l *opLock) LockIdle(ctx context.Context) error {
	stop := context.AfterFunc(ctx, func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		l.changed.Broadcast()
	})
	defer stop()
	l.mu.Lock()
	defer l.mu.Unlock()
	for l.held || l.waiting > 0 {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		l.changed.Wait()
	}
	l.held = true
	return nil
}

func (l *opLock) Unlock() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.held = false
	l.changed.Broadcast()
}

// Wanted reports whether a call is blocked in Lock.
func (l *opLock) Wanted() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.waiting > 0
}
