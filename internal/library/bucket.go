package library

import (
	"context"
	"log"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/safari3308/audiobook/internal/storage"
)

type bucketMeta struct {
	label      string
	limit      int64
	takesAudio bool
}

// bucket is what belongs to one Storage: its driver, its blobs and the requests made to it.
// drv and name are immutable after creation; label, limit and takesAudio may change at run time via meta.
type bucket struct {
	drv storage.Driver
	// name is what records call the Storage.
	name string
	meta atomic.Pointer[bucketMeta]
	// timeout bounds one call made with ctx.
	timeout time.Duration
	now     func() time.Time
	warn    int
	gate    cleanupGate
	// deleteTimeout bounds one delete in an Audio Storage, and del is what is being deleted there.
	deleteTimeout time.Duration
	del           deletion

	// listed is how many bytes of blobs the last complete listing found; nil before the first one.
	listed atomic.Pointer[int64]

	cmu      sync.Mutex
	day      string
	requests int
	warned   bool
}

func newBucket(drv storage.Driver, name, label string, limit int64, takesAudio bool, timeout, deleteTimeout time.Duration, warn int, now func() time.Time) *bucket {
	if label == "" {
		label = name
	}
	b := &bucket{
		drv:           drv,
		name:          name,
		timeout:       timeout,
		deleteTimeout: deleteTimeout,
		warn:          warn,
		now:           now,
		del:           deletion{doubt: map[string]time.Time{}},
	}
	b.setMeta(label, limit, takesAudio)
	return b
}

func (b *bucket) setMeta(label string, limit int64, takesAudio bool) {
	b.meta.Store(&bucketMeta{label: label, limit: limit, takesAudio: takesAudio})
}

func (b *bucket) getMeta() bucketMeta {
	return *b.meta.Load()
}

func (b *bucket) getLabel() string    { return b.meta.Load().label }
func (b *bucket) getLimit() int64     { return b.meta.Load().limit }
func (b *bucket) getTakesAudio() bool { return b.meta.Load().takesAudio }

// count records n requests for today and logs once when the warning threshold is passed.
func (b *bucket) count(n int) {
	b.cmu.Lock()
	defer b.cmu.Unlock()
	today := b.now().UTC().Format("2006-01-02")
	if today != b.day {
		b.day, b.requests, b.warned = today, 0, false
	}
	b.requests += n
	if b.warn > 0 && b.requests > b.warn && !b.warned {
		b.warned = true
		log.Printf("storage: %d object storage requests today, over the warning threshold of %d", b.requests, b.warn)
	}
}

func (b *bucket) ctx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), b.timeout)
}

// list collects all objects under prefix from b.drv, counting each page and reporting progress.
func (b *bucket) list(ctx context.Context, prefix string) ([]ObjectInfo, error) {
	var out []ObjectInfo
	pagesSeen := 0
	err := b.drv.List(ctx, prefix, func(page []storage.Object) error {
		pagesSeen++
		b.count(1)
		progressed(ctx)
		for _, o := range page {
			out = append(out, ObjectInfo{Key: o.Key, Size: o.Size, ETag: o.MD5, LastModified: o.LastModified})
		}
		return nil
	})
	if pagesSeen == 0 {
		b.count(1)
	}
	if err == nil {
		err = ctx.Err() // the driver may end a listing without an error when ctx ends between two pages
	}
	if err != nil {
		return nil, err
	}
	return out, nil
}

// blobs lists the blobs of the Storage by their SHA-256.
func (b *bucket) blobs(ctx context.Context) (map[string]ObjectInfo, error) {
	objs, err := b.list(ctx, blobPrefix)
	if err != nil {
		return nil, err
	}
	out := make(map[string]ObjectInfo, len(objs))
	var size int64
	for _, o := range objs {
		out[strings.TrimPrefix(o.Key, blobPrefix)] = o
		size += o.Size
	}
	b.listed.Store(&size)
	return out, nil
}

// removeBlob deletes one blob; ctx bounds the request.
func (b *bucket) removeBlob(ctx context.Context, sha string) error {
	err := b.drv.Delete(ctx, blobPrefix+sha)
	b.count(1)
	return err
}

// stats reports today's request count against the warning threshold.
func (b *bucket) stats() Stats {
	b.cmu.Lock()
	defer b.cmu.Unlock()
	n := b.requests
	if b.day != b.now().UTC().Format("2006-01-02") {
		n = 0
	}
	return Stats{Kind: b.drv.Kind(), RequestsToday: n, RequestWarn: b.warn, Warning: b.warn > 0 && n > b.warn}
}
