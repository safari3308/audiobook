package library

import (
	"context"
	"log"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// bucket is what belongs to one bucket of object storage: its client, its blobs and the requests made to it.
type bucket struct {
	api objectAPI
	// name is what records call the Storage, label what people see.
	name, label string
	// limit is how many bytes of blobs it may hold; 0 is no limit.
	limit int64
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

func pages(n int) int { return 1 + n/pageSize }

// blobs lists the blobs of the bucket by their SHA-256.
func (b *bucket) blobs(ctx context.Context) (map[string]ObjectInfo, error) {
	objs, err := b.api.List(ctx, blobPrefix)
	b.count(pages(len(objs)))
	if err == nil {
		err = ctx.Err() // the client ends a listing without an error when ctx ends between two pages
	}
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
	err := b.api.Remove(ctx, blobPrefix+sha)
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
	return Stats{Kind: "s3", RequestsToday: n, RequestWarn: b.warn, Warning: b.warn > 0 && n > b.warn}
}
