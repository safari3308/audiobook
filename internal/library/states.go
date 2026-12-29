package library

// What Studio asks before a publish: the Storages of a Library, how much each holds and whether it can be used.

import (
	"context"
	"errors"
	"sync"
	"time"
)

// stateTimeout bounds the look at one Storage, so that one that is off does not hold up the answer.
const stateTimeout = 5 * time.Second

// StorageState is one Storage as the publish protocol lists it.
type StorageState struct {
	Name  string `json:"name"`
	Label string `json:"label"`
	Main  bool   `json:"main"`
	// UsedBytes is what the Storage holds plus what running plans still have to send; 0 when it cannot be used
	// and with the filesystem.
	UsedBytes  int64 `json:"usedBytes"`
	LimitBytes int64 `json:"limitBytes"`
	// Reachable says that a publish can use the Storage now: it answers, and its bucket is not another Library's or Storage's.
	Reachable bool `json:"reachable"`
}

// Storages lists the Storages, the Main Storage first. They are asked at the same time and nothing is written.
func (s *S3Store) Storages(ctx context.Context) []StorageState {
	buckets := append([]*bucket{s.main}, s.further...)
	out := make([]StorageState, len(buckets))
	var wg sync.WaitGroup
	for i, b := range buckets {
		wg.Go(func() { out[i] = s.state(ctx, b) })
	}
	wg.Wait()
	return out
}

func (s *S3Store) state(ctx context.Context, b *bucket) StorageState {
	st := StorageState{Name: b.name, Label: b.label, Main: b == s.main, LimitBytes: b.limit}
	ctx, cancel := context.WithTimeout(ctx, stateTimeout)
	defer cancel()
	unclaimed := false
	if b != s.main {
		f, err := readLibraryID(ctx, b)
		unclaimed = errors.Is(err, ErrObjectNotFound)
		if !unclaimed && (err != nil || s.ours(b, f) != nil) {
			return st
		}
	}
	have, err := b.blobs(ctx)
	if err != nil || (unclaimed && len(have) > 0) {
		return st
	}
	st.Reachable = true
	for _, o := range have {
		st.UsedBytes += o.Size
	}
	s.op.Lock()
	defer s.op.Unlock()
	st.UsedBytes += s.unsent(b, have, "", nil)
	return st
}

// Storages lists the one Storage of the filesystem, whose space is not counted.
func (s *Store) Storages(context.Context) []StorageState {
	return []StorageState{{Name: mainStorage, Label: mainStorage, Main: true, Reachable: true}}
}
