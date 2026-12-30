package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/safari3308/audiobook/internal/audiomove"
	hostingcfg "github.com/safari3308/audiobook/internal/config/hosting"
	"github.com/safari3308/audiobook/internal/library"
)

const gcInterval = 24 * time.Hour

// openStorage opens the Library backend described by st.
func openStorage(st hostingcfg.Storage, dataDir string) (library.Storage, error) {
	if st.Kind == hostingcfg.StorageS3 {
		return library.NewMinioStore(library.S3Config{
			Endpoint: st.Endpoint, Region: st.Region, Bucket: st.Bucket, AccessKey: st.AccessKey, SecretKey: st.SecretKey,
		}, st.RequestWarn, st.Label, st.Limit, audioBuckets(st.Audio)...)
	}
	return library.NewStore(filepath.Join(dataDir, "library"))
}

func audioBuckets(further []hostingcfg.NamedS3) []library.AudioBucket {
	out := make([]library.AudioBucket, len(further))
	for i, a := range further {
		out[i] = library.AudioBucket{Name: a.Name, Limit: a.Limit, Config: library.S3Config{
			Endpoint: a.Endpoint, Region: a.Region, Bucket: a.Bucket, AccessKey: a.AccessKey, SecretKey: a.SecretKey,
		}}
	}
	return out
}

// startMoves works the queue of moves off until the returned function is called, which waits for it to stop. The
// move that is running then goes on after the next start.
func startMoves(ctx context.Context, moves *audiomove.Queue) (stop func()) {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); moves.Run(ctx) }()
	return func() { cancel(); <-done }
}

// gcLoop removes unreferenced blobs once a day, and when the storage asks for it, until ctx ends. A request
// made while a cleanup runs is answered by another one after it. Each request runs beside the ones before it,
// so that a Storage that deletes slowly holds up no cleanup of another; the Storage runs one per bucket.
func gcLoop(ctx context.Context, st library.Storage) {
	var running sync.WaitGroup
	defer running.Wait()
	t := time.NewTicker(gcInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-st.GCRequested():
		}
		running.Go(func() {
			if err := st.GC(ctx); err != nil && ctx.Err() == nil {
				log.Printf("storage: garbage collection: %v", err)
			}
		})
	}
}

// runStorage handles `audiobook-hosting storage migrate --from fs|s3 --to fs|s3`.
func runStorage(ctx context.Context, args []string, getenv func(string) string, out io.Writer) error {
	if len(args) == 0 || args[0] != "migrate" {
		return errors.New("usage: audiobook-hosting storage migrate --from fs|s3 --to fs|s3 [--data-dir DIR]")
	}
	fs := flag.NewFlagSet("storage migrate", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	from := fs.String("from", "", "source storage: fs or s3")
	to := fs.String("to", "", "destination storage: fs or s3")
	dataDir := fs.String("data-dir", "", "data directory holding the fs library")
	if err := fs.Parse(args[1:]); err != nil {
		return fmt.Errorf("storage migrate: %w", err)
	}
	*from, *to = strings.ToLower(*from), strings.ToLower(*to)
	if (*from != hostingcfg.StorageFS && *from != hostingcfg.StorageS3) || (*to != hostingcfg.StorageFS && *to != hostingcfg.StorageS3) {
		return errors.New("storage migrate: --from and --to must each be fs or s3")
	}
	if *from == *to {
		return library.ErrSameStorage
	}
	// Before a side is loaded: the fs one would fail for another reason.
	if strings.TrimSpace(getenv("AUDIOBOOK_AUDIO_STORAGES")) != "" {
		return errors.New("storage migrate: AUDIOBOOK_AUDIO_STORAGES names further Storages; migrate copies the Main Storage only and would leave their audio behind")
	}
	dir := *dataDir
	if dir == "" {
		dir = getenv("AUDIOBOOK_DATA_DIR")
	}
	if dir == "" {
		dir = "./data"
	}
	open := func(kind string) (library.Storage, error) {
		st, err := hostingcfg.LoadStorage(func(k string) string {
			if k == "AUDIOBOOK_STORAGE" {
				return kind
			}
			return getenv(k)
		})
		if err != nil {
			return nil, err
		}
		return openStorage(st, dir)
	}
	src, err := open(*from)
	if err != nil {
		return fmt.Errorf("source: %w", err)
	}
	dst, err := open(*to)
	if err != nil {
		return fmt.Errorf("destination: %w", err)
	}
	res, err := library.Migrate(ctx, src, dst, library.PutPresigned, func(format string, a ...any) {
		fmt.Fprintf(out, format+"\n", a...)
	})
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "migrated %d books, %d failed\n", res.Books, res.Failed)
	if res.Failed > 0 {
		return fmt.Errorf("%d books failed to migrate", res.Failed)
	}
	return nil
}
