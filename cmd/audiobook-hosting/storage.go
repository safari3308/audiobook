package main

import (
	"context"
	"crypto/rand"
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
	"github.com/safari3308/audiobook/internal/auth"
	hostingcfg "github.com/safari3308/audiobook/internal/config/hosting"
	"github.com/safari3308/audiobook/internal/library"
	"github.com/safari3308/audiobook/internal/storage"
	"github.com/safari3308/audiobook/internal/storage/folder"
)

const gcInterval = 24 * time.Hour

func storageRoot(getenv func(string) string, dataDir string) string {
	if r := strings.TrimSpace(getenv("AUDIOBOOK_STORAGE_ROOT")); r != "" {
		return r
	}
	return filepath.Join(dataDir, "storage")
}

// buildUploadSigner derives the Hosting upload signing key from AUDIOBOOK_SESSION_KEY and binds
// URLs to Hosting's configured public URL (never to request headers). In loopback dev mode without
// OIDC, it falls back to the bound listen address and an ephemeral key.
func buildUploadSigner(getenv func(string) string, authCfg *auth.Config, cfg hostingcfg.Config, listenAddr string) (*library.HMACSigner, error) {
	var publicURL string
	var sessionKey []byte
	if authCfg != nil {
		publicURL = authCfg.PublicURL
		sessionKey = authCfg.SessionKey
	} else {
		publicURL = strings.TrimRight(strings.TrimSpace(getenv("AUDIOBOOK_PUBLIC_URL")), "/")
		sessionKey = []byte(getenv("AUDIOBOOK_SESSION_KEY"))
	}
	if publicURL == "" && cfg.DevNoAuth {
		publicURL = "http://" + listenAddr
	}
	if publicURL == "" {
		return nil, nil
	}
	var key []byte
	if len(sessionKey) > 0 {
		var err error
		key, err = library.DeriveUploadKey(sessionKey)
		if err != nil {
			return nil, fmt.Errorf("upload signing key: %w", err)
		}
	} else if cfg.DevNoAuth {
		key = make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			return nil, err
		}
	} else {
		return nil, nil
	}
	return library.NewHMACSigner(publicURL, key)
}

// openStorage opens the Library backend described by st without requiring an upload signer
// (used by tests and offline CLI commands).
func openStorage(st hostingcfg.Storage, dataDir string) (library.Storage, error) {
	return openStorageWithRoot(st, dataDir, filepath.Join(dataDir, "storage"), nil, false)
}

// openHostingStorage migrates any legacy fs Library layout and opens the Library backend for Hosting.
func openHostingStorage(st hostingcfg.Storage, dataDir, root string, signer *library.HMACSigner) (library.Storage, error) {
	if st.Kind == hostingcfg.StorageFS {
		res, err := library.MigrateFSLayout(filepath.Join(dataDir, "library"), root, hostingcfg.MainStorage)
		if err != nil {
			return nil, fmt.Errorf("migrate legacy fs library: %w", err)
		}
		if res.Books > 0 || res.Removed > 0 {
			log.Printf("storage: migrated %d books from legacy fs layout (removed %d legacy folders)", res.Books, res.Removed)
		}
	}
	return openStorageWithRoot(st, dataDir, root, signer, true)
}

func openStorageWithRoot(st hostingcfg.Storage, dataDir, root string, signer *library.HMACSigner, requireSigner bool) (library.Storage, error) {
	if st.Kind == hostingcfg.StorageS3 {
		return library.NewMinioStore(library.S3Config{
			Endpoint: st.Endpoint, Region: st.Region, Bucket: st.Bucket, AccessKey: st.AccessKey, SecretKey: st.SecretKey,
		}, st.RequestWarn, st.Label, st.Limit, audioBuckets(st.Audio)...)
	}
	drv, err := folder.New(storage.Config{"folder": hostingcfg.MainStorage}, storage.Env{StorageRoot: root})
	if err != nil {
		return nil, err
	}
	opts := []library.S3Option{library.WithMainStorage(hostingcfg.MainStorage, 0)}
	if signer != nil {
		opts = append(opts, library.WithUploadSigner(signer))
	}
	if requireSigner {
		opts = append(opts, library.WithRequireUploadSigner())
	}
	lib, err := library.NewS3Store(drv, 0, opts...)
	if err != nil {
		_ = drv.Close()
		return nil, err
	}
	return lib, nil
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
	root := storageRoot(getenv, dir)
	open := func(kind string, isSource bool) (library.Storage, error) {
		st, err := hostingcfg.LoadStorage(func(k string) string {
			if k == "AUDIOBOOK_STORAGE" {
				return kind
			}
			return getenv(k)
		})
		if err != nil {
			return nil, err
		}
		if st.Kind == hostingcfg.StorageFS && isSource {
			legacyDir := filepath.Join(dir, "library")
			if hasLegacy, err := library.HasLegacyFSBooks(ctx, legacyDir); err != nil {
				return nil, err
			} else if hasLegacy {
				return library.NewStore(legacyDir)
			}
		}
		return openStorageWithRoot(st, dir, root, nil, false)
	}
	src, err := open(*from, true)
	if err != nil {
		return fmt.Errorf("source: %w", err)
	}
	if c, ok := src.(io.Closer); ok {
		defer func() { _ = c.Close() }()
	}
	dst, err := open(*to, false)
	if err != nil {
		return fmt.Errorf("destination: %w", err)
	}
	if c, ok := dst.(io.Closer); ok {
		defer func() { _ = c.Close() }()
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
