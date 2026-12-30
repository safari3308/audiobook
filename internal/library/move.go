package library

// Move Audio (spec 037, FR-15) copies the audio of one published Book to another Storage and then switches the
// record to it. Until that one write, Listeners are served from the old place.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/safari3308/audiobook/internal/storage"
)

const (
	// moveCopies is how many files a move copies at a time: the destination may be a single disk.
	moveCopies = 2
	// moveIdle is how long the copy of a file may make no progress. A slow disk at home takes 10 seconds and more
	// to store one file, after the last byte of it.
	moveIdle = 2 * time.Minute
)

// MoveProgress counts the audio files of a moving Book, and those that are at the destination.
type MoveProgress struct {
	FilesDone, FilesTotal int
	BytesDone, BytesTotal int64
}

// audioFiles returns the audio of a Book, each content once.
func audioFiles(files []File) []File {
	var out []File
	seen := map[string]bool{}
	for _, f := range files {
		if audioRe.MatchString(f.Path) && !seen[f.SHA256] {
			seen[f.SHA256] = true
			out = append(out, f)
		}
	}
	return out
}

func arrived(have map[string]ObjectInfo, f File) bool {
	o, ok := have[f.SHA256]
	return ok && o.Size == f.Size && strings.Trim(o.ETag, `"`) == f.MD5
}

// published returns the record of a Book, or why there is none.
func (s *S3Store) published(id string) (Info, error) {
	info, err := s.Get(id)
	if errors.Is(err, ErrNotFound) && s.Unread(id) {
		err = ErrUnread
	}
	return info, err
}

// MoveAudio moves the audio of a published Book to the Storage to, and calls report, one call at a time, as files
// arrive. It returns nil when the audio is there already. Files that have arrived are not copied again, so it can
// be called again after any failure. When ctx ends before the switch, the Book stays where it was.
func (s *S3Store) MoveAudio(ctx context.Context, id, to string, report func(MoveProgress)) error {
	info, err := s.published(id)
	if err != nil {
		return err
	}
	src, err := s.bucketNamed(info.AudioStorage)
	if err != nil {
		return err
	}
	dst, err := s.bucketNamed(to)
	if err != nil {
		return err
	}
	if src == dst {
		return nil
	}
	main := s.mainBucket()
	if src != main {
		unclaimed, err := s.identify(ctx, src)
		if unclaimed {
			return foreign(src)
		}
		if err != nil {
			return err
		}
	}

	// Before the listing: from here on no cleanup deletes one of these files at the destination.
	files := audioFiles(info.Files)
	hold, err := s.holdMove(ctx, dst, files)
	if err != nil {
		return err
	}
	keep := false
	defer func() {
		if !keep {
			s.op.Lock()
			defer s.op.Unlock()
			delete(s.holds, hold)
		}
	}()

	have, err := s.destination(ctx, dst, files)
	if err != nil {
		return err
	}
	p := MoveProgress{FilesTotal: len(files)}
	var missing []File
	want := map[string]int64{}
	for _, f := range files {
		p.BytesTotal += f.Size
		if arrived(have, f) {
			p.FilesDone++
			p.BytesDone += f.Size
			continue
		}
		missing = append(missing, f)
		want[f.SHA256] = f.Size
	}
	diskFree, err := freeDisk(ctx, []*bucket{dst})
	if err != nil {
		return err
	}
	if err := s.reserveMove(hold, dst, have, want, diskFree); err != nil {
		return err
	}
	report(p)
	var mu sync.Mutex
	err = s.copyBlobs(ctx, src, dst, missing, func(f File) {
		mu.Lock()
		defer mu.Unlock()
		p.FilesDone++
		p.BytesDone += f.Size
		report(p)
	})
	if err != nil {
		return err
	}

	have, err = s.destination(ctx, dst, files)
	if err != nil {
		return err
	}
	for _, f := range files {
		if !arrived(have, f) {
			return &StorageError{Storage: dst.getLabel(), reason: fmt.Sprintf("does not hold %q as it was sent", f.Path), kind: ErrCopyNotKept}
		}
	}
	keep, err = s.switchAudio(ctx, info, src, dst, have)
	if err == nil {
		s.scheduleRetired()
	}
	return err
}

// destination lists the bucket a move copies to, and refuses it while a delete may still remove one of files.
func (s *S3Store) destination(ctx context.Context, b *bucket, files []File) (map[string]ObjectInfo, error) {
	var have map[string]ObjectInfo
	var err error
	if b == s.mainBucket() {
		listCtx, _, cancel := listContext(ctx, b.timeout, listTotal)
		defer cancel()
		if have, err = b.blobs(listCtx); err != nil {
			err = unreachable(b, err)
		} else {
			s.settle(b, have)
		}
	} else {
		have, err = s.audioListing(ctx, b)
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, err
	}
	return have, s.stillDeleting(b, have, files, b)
}

// holdMove keeps the cleanup away from files in dst until the hold is taken out of s.holds. It returns once none
// of them is being deleted.
func (s *S3Store) holdMove(ctx context.Context, dst *bucket, files []File) (*plannedBook, error) {
	blobs := map[string]bool{}
	for _, f := range files {
		blobs[f.SHA256] = true
	}
	p := &plannedBook{blobs: map[*bucket]map[string]bool{dst: blobs}}
	s.op.Lock()
	s.holds[p] = true
	wait := dst.busy(blobs)
	s.op.Unlock()
	if wait == nil {
		return p, nil
	}
	select {
	case <-wait:
		return p, nil
	case <-ctx.Done():
		s.op.Lock()
		defer s.op.Unlock()
		delete(s.holds, p)
		return nil, ctx.Err()
	}
}

// reserveMove refuses a move that does not fit the limit or free disk space of dst, and otherwise counts what
// it has to send as used while its hold lasts.
func (s *S3Store) reserveMove(hold *plannedBook, dst *bucket, have map[string]ObjectInfo, want map[string]int64, diskFree map[*bucket]int64) error {
	s.op.Lock()
	defer s.op.Unlock()
	disk, hasDisk := diskFree[dst]
	if err := s.fits(dst, have, "", want, disk, hasDisk, "moving this book"); err != nil {
		return err
	}
	hold.sending = wantedBlobs{dst: want}
	return nil
}

// copyBlobs copies files from src to dst, moveCopies at a time, and calls done for each that was sent. The first
// failure stops the others.
func (s *S3Store) copyBlobs(ctx context.Context, src, dst *bucket, files []File, done func(File)) error {
	copyCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	var (
		wg    sync.WaitGroup
		once  sync.Once
		first error
		next  atomic.Int64
	)
	for range min(moveCopies, len(files)) {
		wg.Go(func() {
			for i := next.Add(1) - 1; i < int64(len(files)) && copyCtx.Err() == nil; i = next.Add(1) - 1 {
				if err := s.copyBlob(copyCtx, src, dst, files[i]); err != nil {
					once.Do(func() { first = err; cancel() })
					return
				}
				done(files[i])
			}
		})
	}
	wg.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return first
}

// copyBlob streams one file from src directly into dst's driver via PutStream, so that every pair of
// Storage kinds works and dst checks the exact size and SHA-256. It gives up when neither side moves for s.idle.
func (s *S3Store) copyBlob(ctx context.Context, src, dst *bucket, f File) error {
	if !storage.ValidSHA256(f.SHA256) {
		return fmt.Errorf("%w: bad sha256", ErrInvalid)
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stalled := time.AfterFunc(s.idle, cancel)
	defer stalled.Stop()

	rc, _, err := src.drv.Open(ctx, blobPrefix+f.SHA256, nil)
	src.count(1)
	if errors.Is(err, storage.ErrNotFound) {
		return &StorageError{Storage: src.getLabel(), reason: fmt.Sprintf("has lost %q of this book", f.Path), kind: ErrFileLost}
	}
	if err != nil {
		return unreachable(src, err)
	}
	defer rc.Close()
	stalled.Reset(s.idle)
	body := &moving{r: rc, stalled: stalled, idle: s.idle, sum: sha256.New()}

	_, err = dst.drv.PutStream(ctx, blobPrefix+f.SHA256, body, f.Size, f.SHA256, ContentType(f.Path))
	dst.count(1)
	// The file itself is judged by what was read of it, whatever dst answered.
	if body.damaged(f) {
		return &StorageError{Storage: src.getLabel(), reason: fmt.Sprintf("holds a damaged copy of %q", f.Path), kind: ErrFileDamaged}
	}
	if err != nil {
		if readErr := body.err.Load(); readErr != nil {
			return unreachable(src, *readErr)
		}
		return unreachable(dst, err)
	}
	return nil
}

// moving is the body of a copy. Each read puts off the end of a copy that stalls, and a failed one is kept, to
// tell which side failed. What was read is counted and hashed.
type moving struct {
	r       io.Reader
	stalled *time.Timer
	idle    time.Duration
	err     atomic.Pointer[error]
	// mu guards what follows: an upload that has answered may still be reading.
	mu    sync.Mutex
	sum   hash.Hash
	read  int64
	ended bool
}

func (m *moving) Read(p []byte) (int, error) {
	n, err := m.r.Read(p)
	m.stalled.Reset(m.idle)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sum.Write(p[:n])
	m.read += int64(n)
	m.ended = m.ended || err == io.EOF
	if err != nil && err != io.EOF {
		m.err.Store(&err)
	}
	return n, err
}

// damaged says whether what was read cannot be f: it ended too soon, went on too long, or all of it is there
// with another hash. A read that was given up says nothing.
func (m *moving) damaged(f File) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.read == f.Size {
		return hex.EncodeToString(m.sum.Sum(nil)) != f.SHA256
	}
	return m.read > f.Size || m.ended
}

// switchAudio writes the record with its audio in dst and the old place in retired, unless it is not the one the
// files were copied for. keep is true when the write failed: it may have happened all the same, so the files at
// the destination stay held until Hosting starts again and reads what the record says.
func (s *S3Store) switchAudio(ctx context.Context, before Info, src, dst *bucket, have map[string]ObjectInfo) (keep bool, err error) {
	s.op.Lock()
	defer s.op.Unlock()
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	s.mu.Lock()
	info, ok := s.index[before.ID]
	s.mu.Unlock()
	if !ok || !info.PublishedAt.Equal(before.PublishedAt) || info.AudioStorage != before.AudioStorage || !slices.Equal(info.Files, before.Files) {
		return false, fmt.Errorf("%w: the book changed while its audio was copied", ErrConflict)
	}
	files := audioFiles(info.Files)
	if err := s.stillDeletingLocked(dst, have, files, dst); err != nil {
		return false, err
	}
	info.AudioStorage = storageName(dst.name)
	info.Retired = keepRetired(addRetired(info.Retired, Retired{Storage: src.name, Until: s.now().UTC().Add(retireAfter), Files: files}),
		info.Files, info.AudioStorage)
	data, err := encodeRecord(recordOf(info))
	if err != nil {
		return false, err
	}
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), unpublishTimeout)
	defer cancel()
	if err := s.putRecord(writeCtx, info.ID, data); err != nil {
		return true, unreachable(s.mainBucket(), err)
	}
	s.mu.Lock()
	s.index[info.ID] = info
	s.mu.Unlock()
	return false, nil
}
