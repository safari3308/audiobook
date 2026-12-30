package library

// What Studio asks before a publish: the Storages of a Library, how much each holds and whether it can be used.

import (
	"context"
	"errors"
	"sync"
	"time"
)

// stateTimeout bounds the look at one Storage, so that one that is off or slow does not hold up the answer.
const stateTimeout = 5 * time.Second

// StorageState is one Storage as the publish protocol lists it.
type StorageState struct {
	Name  string `json:"name"`
	Label string `json:"label"`
	Main  bool   `json:"main"`
	// UsedBytes is what the Storage holds plus what running plans still have to send; 0 when it cannot be used
	// and with the filesystem. When the listing is too slow to finish, what it holds is that of the last listing
	// that did; nil, not known, when none has finished since the start.
	UsedBytes  *int64 `json:"usedBytes"`
	LimitBytes int64  `json:"limitBytes"`
	// Reachable says that a publish can use the Storage now: it answers, and its bucket is not another Library's or Storage's.
	Reachable bool `json:"reachable"`
}

// Storages lists the Storages that take audio, the Main Storage first. They are asked at the same time and nothing is written.
func (s *S3Store) Storages(ctx context.Context) []StorageState {
	all := s.allBuckets()
	var buckets []*bucket
	for _, b := range all {
		if b.getTakesAudio() {
			buckets = append(buckets, b)
		}
	}
	out := make([]StorageState, len(buckets))
	var wg sync.WaitGroup
	for i, b := range buckets {
		wg.Go(func() { out[i] = s.state(ctx, b) })
	}
	wg.Wait()
	return out
}

func (s *S3Store) state(ctx context.Context, b *bucket) StorageState {
	m := b.getMeta()
	isMain := b.name == mainStorage
	st := StorageState{Name: b.name, Label: m.label, Main: isMain, UsedBytes: new(int64), LimitBytes: m.limit}
	ctx, cancel := context.WithTimeout(ctx, stateTimeout)
	defer cancel()
	unclaimed := false
	if !isMain {
		f, err := readLibraryID(ctx, b)
		unclaimed = errors.Is(err, ErrObjectNotFound)
		if !unclaimed && (err != nil || s.ours(b, f) != nil) {
			return st
		}
	}
	listCtx, answered, stop := listContext(ctx, stateTimeout, stateTimeout)
	defer stop()
	have, err := b.blobs(listCtx)
	// A Storage that was still sending pages when the time was up is large, not away.
	slow := err != nil && listCtx.Err() != nil && answered()
	if (err != nil && !slow) || (unclaimed && (slow || len(have) > 0)) {
		return st
	}
	st.Reachable = true
	listed := b.listed.Load()
	if listed == nil {
		st.UsedBytes = nil
		return st
	}
	s.op.Lock()
	defer s.op.Unlock()
	*st.UsedBytes = *listed + s.unsent(b, have, "", nil)
	return st
}

// Storages lists the one Storage of the filesystem, whose space is not counted.
func (s *Store) Storages(context.Context) []StorageState {
	return []StorageState{{Name: mainStorage, Label: mainStorage, Main: true, UsedBytes: new(int64), Reachable: true}}
}
