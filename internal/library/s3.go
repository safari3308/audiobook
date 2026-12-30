package library

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/safari3308/audiobook/internal/storage"
)

const (
	blobPrefix   = "blobs/"
	bookPrefix   = "books/"
	manifestName = "book.json"
	uploadTTL    = 6 * time.Hour
	playTTL      = 6 * time.Hour
	callTimeout  = 2 * time.Minute
	pageSize     = 1000
)

// MaxPlans is how many plans one publish job may ask for. Each gives upload URLs that last uploadTTL, so a
// job can upload for about 5 days.
const MaxPlans = 20

// gcGrace protects uploaded blobs until their Book is committed. It is 2 days longer than the longest publish
// job; a job that still loses blobs, because it resumed an old upload, uploads them again.
const gcGrace = (MaxPlans + 8) * uploadTTL

// An unpublish waits for at most one blob delete or one write of a removed entry of a running cleanup, then
// writes its own entry and deletes its manifest object, so it answers within the sum of these two timeouts: well below the 30 s Studio waits.
const (
	gcCallTimeout    = 5 * time.Second
	unpublishTimeout = 10 * time.Second
	gcMaxFailures    = 5 // deletes in a row that fail before a run gives up on the bucket
)

// planTTL is how long a plan protects its blobs from GC: as long as its upload URLs last, plus time to finish
// the last upload and commit.
const planTTL = uploadTTL + time.Hour

// plannedBook is what the latest plan of a Book relies on: blobs it did not ask for because the bucket has
// them, and blobs it asked for.
type plannedBook struct {
	// blobs are those of each bucket the plan relies on.
	blobs   map[*bucket]map[string]bool
	expires time.Time
	// sending is what the plan asked to be sent, counted against the limits.
	sending wantedBlobs
}

// ObjectInfo describes one object in the bucket.
type ObjectInfo struct {
	Key          string
	Size         int64
	ETag         string
	LastModified time.Time
}

// ErrObjectNotFound is returned for a missing object key. It aliases storage.ErrNotFound.
var ErrObjectNotFound = storage.ErrNotFound

// record is the stored `books/<id>/book.json`: the published manifest plus its file list.
type record struct {
	Manifest Manifest `json:"manifest"`
	Files    []File   `json:"files"`
	// AudioStorage names the Storage that holds the audio; empty is the Main Storage.
	AudioStorage string `json:"audioStorage,omitempty"`
	// Retired lists the old files of moved audio that are still to be deleted (see retired.go).
	Retired []Retired `json:"retired,omitempty"`
}

// S3Store keeps the Library over storage.Driver backends as content-addressed blobs plus one manifest
// object per Book. Commit is a single PUT of that manifest, to the Main Storage.
type S3Store struct {
	main *bucket
	// audio holds the further Storages by name, and libraryID is what marks them as ours. Both are fixed after
	// NewS3Store.
	audio     map[string]*bucket
	further   []*bucket // the same, in the order they were named
	libraryID string
	now       func() time.Time
	// started is when this process opened the Library: see stillDeleting.
	started time.Time

	// gcWanted asks for a GC after an unpublish.
	gcWanted chan struct{}
	// op serialises Commit, Delete and the deletes of GC, so GC never sees a half-finished commit. It also
	// guards plans, the latest plan of each Book that is being published, holds, removed and retrying. Readers
	// only take mu.
	op    *opLock
	plans map[string]plannedBook
	holds map[*plannedBook]bool
	// removed lists the files of unpublished Books that are still to be deleted (see removed.go).
	removed    map[string]*removal
	removedSeq uint64
	retrying   bool
	retryAfter time.Duration
	// inherited holds what an earlier process had listed as removed: see stillDeleting. Fixed after NewS3Store.
	inherited map[storedBlob]bool
	// idle is how long a move copy may stall.
	idle time.Duration
	// checkTimeout bounds the look at one Storage before moves to or from it are queued.
	checkTimeout time.Duration
	// uploadSigner signs Hosting upload URLs for drivers without storage.SignedURLs.
	uploadSigner        UploadSigner
	requireUploadSigner bool
	// moves is the queue of moves; nil without one. Fixed by SetMoves.
	moves Moves
	// retireTimer asks for the cleanup of the next retired files. It is guarded by op.
	retireTimer *time.Timer
	mu          sync.Mutex
	index       map[string]Info
	// oldDrivers holds replaced or removed drivers that implement io.Closer until Close is called.
	oldDrivers []io.Closer
	// skipped counts manifests the startup load could not read; GC refuses to run while it is not zero,
	// because it would delete blobs of Books missing from the index.
	skipped int
	// unread holds the Books whose record the Storage failed to answer at startup. Guarded by mu.
	unread map[string]bool
	// mainClosing is set by BeginRemoveMain to reject new writes while Main is being removed. Guarded by op and mu.
	mainClosing bool
}

// NewS3Store loads the Library index from the Main Storage driver.
func NewS3Store(drv storage.Driver, requestWarn int, opts ...S3Option) (*S3Store, error) {
	return NewS3StoreContext(context.Background(), drv, requestWarn, opts...)
}

// NewS3StoreContext is NewS3Store deriving startup I/O timeouts from ctx so shutdown or config updates can cancel it.
func NewS3StoreContext(ctx context.Context, drv storage.Driver, requestWarn int, opts ...S3Option) (*S3Store, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	s := &S3Store{now: time.Now, index: map[string]Info{}, gcWanted: make(chan struct{}, 1), op: newOpLock(), plans: map[string]plannedBook{},
		audio: map[string]*bucket{}, holds: map[*plannedBook]bool{}, unread: map[string]bool{},
		removed: map[string]*removal{}, inherited: map[storedBlob]bool{}, retryAfter: removedRetry,
		idle: moveIdle, checkTimeout: stateTimeout}
	s.main = newBucket(drv, mainStorage, mainStorage, 0, true, callTimeout, 0, requestWarn, func() time.Time { return s.now() })
	s.started = s.now()
	for _, opt := range opts {
		opt(s)
	}
	if err := s.loadIndexContext(ctx); err != nil {
		return nil, fmt.Errorf("load library index: %w", err)
	}
	if err := s.loadRemovedContext(ctx); err != nil {
		return nil, fmt.Errorf("load removed files: %w", err)
	}
	if len(s.audio) > 0 { // a Library with one Storage needs no id
		if err := s.loadLibraryIDContext(ctx); err != nil {
			return nil, fmt.Errorf("load library id: %w", err)
		}
	}
	s.startRetired()
	return s, nil
}

func (s *S3Store) ctx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), callTimeout)
}

// count records n requests to the Main Storage.
func (s *S3Store) count(n int) { s.mainBucket().count(n) }

func (s *S3Store) loadIndexContext(parent context.Context) error {
	ctx, cancel := context.WithTimeout(parent, callTimeout)
	defer cancel()
	objs, err := s.main.list(ctx, bookPrefix)
	if err != nil {
		return err
	}
	for _, o := range objs {
		if parent.Err() != nil {
			return parent.Err()
		}
		id, ok := strings.CutSuffix(strings.TrimPrefix(o.Key, bookPrefix), "/"+manifestName)
		if !ok || !ValidID(id) {
			continue
		}
		rec, err := s.readRecordContext(parent, o.Key)
		if parent.Err() != nil {
			return parent.Err()
		}
		if err != nil || rec.Manifest.ID != id {
			log.Printf("storage: cannot read the manifest of book %s; garbage collection is off until restart", id)
			s.skipped++
			// A damaged record stays damaged, and publishing again repairs it; a failed read may succeed later.
			if errors.Is(err, errUnread) {
				s.unread[id] = true
			}
			continue
		}
		s.index[id] = infoOf(rec)
	}
	return nil
}

// readRecordContext has its own timeout derived from parent, so many large records cannot exhaust one timeout.
func (s *S3Store) readRecordContext(parent context.Context, key string) (record, error) {
	ctx, cancel := context.WithTimeout(parent, callTimeout)
	defer cancel()
	main := s.mainBucket()
	rc, _, err := main.drv.Open(ctx, key, nil)
	main.count(1)
	if errors.Is(err, storage.ErrNotFound) {
		return record{}, err
	}
	if err != nil {
		return record{}, fmt.Errorf("%w: %v", errUnread, err)
	}
	defer rc.Close()
	data, err := io.ReadAll(io.LimitReader(rc, MaxPackageBytes))
	if err != nil {
		return record{}, fmt.Errorf("%w: %v", errUnread, err)
	}
	var rec record
	if err := json.Unmarshal(data, &rec); err != nil {
		return record{}, err
	}
	return rec, nil
}

func infoOf(r record) Info {
	m := r.Manifest
	return Info{Summary: Summary{ID: m.ID, Title: m.Title, PublishedAt: m.PublishedAt, DurationSeconds: m.DurationSeconds}, Manifest: m, Files: r.Files, AudioStorage: r.AudioStorage, Retired: r.Retired}
}

var errUnread = errors.New("the record could not be read")

// Unread implements Storage.
func (s *S3Store) Unread(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.unread[id]
}

// List returns published Books, newest first.
func (s *S3Store) List() ([]Summary, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Summary, 0, len(s.index))
	for _, info := range s.index {
		out = append(out, info.Summary)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].PublishedAt.After(out[j].PublishedAt) })
	return out, nil
}

// Get returns one published Book.
func (s *S3Store) Get(id string) (Info, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	info, ok := s.index[id]
	if !ok {
		return Info{}, ErrNotFound
	}
	return info, nil
}

func requireMD5(files []File) error {
	for _, f := range files {
		if f.MD5 == "" {
			return fmt.Errorf("%w: %q needs an md5 for object storage", ErrInvalid, f.Path)
		}
	}
	return nil
}

// Plan lists the blobs the Storages lack and presigns an upload for each. audioStorage is the wished Audio
// Storage, or empty.
func (s *S3Store) Plan(id string, files []File, overwrite bool, audioStorage string) (PlanResult, error) {
	if !ValidID(id) {
		return PlanResult{}, fmt.Errorf("%w: bad book id", ErrInvalid)
	}
	if err := ValidateFiles(files); err != nil {
		return PlanResult{}, err
	}
	if err := requireMD5(files); err != nil {
		return PlanResult{}, err
	}
	res := PlanResult{Need: []string{}, Uploads: map[string]Upload{}}
	s.mu.Lock()
	existing, exists := s.index[id]
	s.mu.Unlock()
	if exists {
		res.Exists = true
		if !overwrite {
			return PlanResult{}, &ExistsError{Existing: existing.Summary}
		}
	}
	name, err := s.wantedStorage(existing, exists, audioStorage)
	if err != nil {
		return PlanResult{}, err
	}
	main := s.mainBucket()
	audio, err := s.bucketNamed(name)
	if err != nil {
		return PlanResult{}, err
	}
	if !exists && !audio.getTakesAudio() {
		return PlanResult{}, &StorageError{Storage: audio.getLabel(), reason: "does not take audio", kind: ErrNoAudio}
	}
	if s.requireUploadSigner && s.uploadSigner == nil {
		for _, b := range []*bucket{main, audio} {
			if _, ok := b.drv.(storage.SignedURLs); !ok {
				return PlanResult{}, &StorageError{
					Storage: b.getLabel(),
					reason:  "requires AUDIOBOOK_PUBLIC_URL and AUDIOBOOK_SESSION_KEY to accept uploads through Hosting",
					kind:    ErrStorageUnavailable,
				}
			}
		}
	}
	if err := s.protect(id, files, main, audio); err != nil {
		return PlanResult{}, err
	}
	var audioHave map[string]ObjectInfo
	if audio != main {
		if audioHave, err = s.audioListing(context.Background(), audio); err != nil {
			return PlanResult{}, err
		}
		if err = s.stillDeleting(audio, audioHave, files, audio); err != nil {
			return PlanResult{}, err
		}
	}
	ctx, cancel := s.ctx()
	defer cancel()
	mainHave, err := main.blobs(ctx)
	if err != nil {
		return PlanResult{}, err
	}
	s.settle(main, mainHave)
	if err = s.stillDeleting(main, mainHave, files, audio); err != nil {
		return PlanResult{}, err
	}
	have := map[*bucket]map[string]ObjectInfo{main: mainHave}
	if audio != main {
		have[audio] = audioHave
	}
	type missing struct {
		f File
		b *bucket
	}
	var send []missing
	want := wantedBlobs{}
	for _, f := range files {
		b := main
		if audioRe.MatchString(f.Path) {
			b = audio
		}
		if o, ok := have[b][f.SHA256]; ok && o.Size == f.Size {
			continue
		}
		if _, ok := want[b][f.SHA256]; ok { // identical content under another path: upload once
			continue
		}
		if want[b] == nil {
			want[b] = map[string]int64{}
		}
		want[b][f.SHA256] = f.Size
		send = append(send, missing{f, b})
	}
	// Before any upload URL is given out. A plan that sends nothing frees what the one before it reserved.
	buckets := []*bucket{main}
	if audio != main {
		buckets = append(buckets, audio)
	}
	diskFree, err := freeDisk(ctx, buckets)
	if err != nil {
		return PlanResult{}, err
	}
	if err := s.reserve(id, buckets, want, have, diskFree); err != nil {
		return PlanResult{}, err
	}
	for _, m := range send {
		f, b := m.f, m.b
		if signed, ok := b.drv.(storage.SignedURLs); ok {
			up, err := signed.PresignPut(ctx, blobPrefix+f.SHA256, uploadTTL, f.SHA256, ContentType(f.Path))
			b.count(1)
			if err != nil {
				return PlanResult{}, err
			}
			res.Need = append(res.Need, f.Path)
			res.Uploads[f.Path] = Upload{URL: up.URL, Headers: up.Headers}
			continue
		}
		if s.uploadSigner != nil {
			up, err := s.uploadSigner.Sign(b.name, f.SHA256, f.Size, ContentType(f.Path), s.now().Add(uploadTTL))
			if err != nil {
				return PlanResult{}, err
			}
			res.Need = append(res.Need, f.Path)
			res.Uploads[f.Path] = up
			continue
		}
		res.Need = append(res.Need, f.Path)
	}
	return res, nil
}

// Put is not offered: uploads go straight to the bucket.
func (s *S3Store) Put(string, string, string, io.Reader) error { return ErrUnsupported }

// Commit checks every referenced blob and writes the manifest object. storage is the wished Audio Storage, or
// empty. An Audio Storage is looked at before op is taken, so that one that is slow holds up no other Book.
func (s *S3Store) Commit(id string, m Manifest, files []File, overwrite bool, storage string) (Summary, error) {
	if !ValidID(id) || m.ID != id {
		return Summary{}, fmt.Errorf("%w: manifest id does not match the book id", ErrInvalid)
	}
	if err := ValidateFiles(files); err != nil {
		return Summary{}, err
	}
	if err := ValidateManifest(m, files); err != nil {
		return Summary{}, err
	}
	if err := requireMD5(files); err != nil {
		return Summary{}, err
	}
	s.mu.Lock()
	before, existed := s.index[id]
	s.mu.Unlock()
	if existed && !overwrite {
		return Summary{}, &ExistsError{Existing: before.Summary}
	}
	name, err := s.wantedStorage(before, existed, storage)
	if err != nil {
		return Summary{}, err
	}
	main := s.mainBucket()
	audio, err := s.bucketNamed(name)
	if err != nil {
		return Summary{}, err
	}
	if !existed && !audio.getTakesAudio() {
		return Summary{}, &StorageError{Storage: audio.getLabel(), reason: "does not take audio", kind: ErrNoAudio}
	}
	if err := s.refuseMoving(id); err != nil {
		return Summary{}, err
	}
	var audioHave map[string]ObjectInfo
	if audio != main {
		defer s.hold(files, audio)() // released after op, which is deferred later
		if audioHave, err = s.audioListing(context.Background(), audio); err != nil {
			return Summary{}, err
		}
		// The hold has waited for the deletes, so no more come for these files.
		if err = s.stillDeleting(audio, audioHave, files, audio); err != nil {
			return Summary{}, err
		}
	}
	s.op.Lock()
	defer s.op.Unlock()
	if s.mainClosing {
		return Summary{}, &NotReadyError{State: StateNone, Reason: "the Main Storage is being removed"}
	}
	if s.moving(id) {
		return Summary{}, ErrAudioMoving
	}
	s.mu.Lock()
	existing, exists := s.index[id]
	s.mu.Unlock()
	if exists && !overwrite {
		return Summary{}, &ExistsError{Existing: existing.Summary}
	}
	now, err := s.wantedStorage(existing, exists, storage)
	if err != nil {
		return Summary{}, err
	}
	// What was looked at before op was chosen from the record as it was then.
	if now != name || (audio != main && (exists != existed || !existing.PublishedAt.Equal(before.PublishedAt))) {
		return Summary{}, fmt.Errorf("%w: the book changed while its audio was checked; publish it again", ErrConflict)
	}
	if !s.isCurrentBucket(main) || !s.isCurrentBucket(audio) {
		return Summary{}, fmt.Errorf("%w: storage settings changed during publish; publish again", ErrConflict)
	}
	if !exists && !audio.getTakesAudio() {
		return Summary{}, &StorageError{Storage: audio.getLabel(), reason: "does not take audio", kind: ErrNoAudio}
	}
	ctx, cancel := s.ctx()
	defer cancel()
	mainHave, err := main.blobs(ctx)
	if err != nil {
		return Summary{}, err
	}
	s.settleLocked(main, mainHave)
	if err = s.stillDeletingLocked(main, mainHave, files, audio); err != nil {
		return Summary{}, err
	}
	for _, f := range files {
		have := mainHave
		if audioRe.MatchString(f.Path) && audio != main {
			have = audioHave
		}
		o, ok := have[f.SHA256]
		if !ok || o.Size != f.Size || strings.Trim(o.ETag, `"`) != f.MD5 {
			return Summary{}, fmt.Errorf("%w: %q was not uploaded", ErrConflict, f.Path)
		}
	}
	m.PublishedAt = s.now().UTC()
	rec := record{Manifest: m, Files: files, AudioStorage: name, Retired: keepRetired(existing.Retired, files, name)}
	data, err := encodeRecord(rec)
	if errors.Is(err, errRecordTooLarge) && rec.Retired != nil {
		rec.Retired = nil // the old files are then left to the ordinary cleanup
		data, err = encodeRecord(rec)
	}
	if err != nil {
		return Summary{}, err
	}
	if err = s.putRecord(ctx, id, data); err != nil {
		return Summary{}, err
	}
	info := infoOf(rec)
	s.unprotect(id, files, audio)
	s.mu.Lock()
	s.index[id] = info
	delete(s.unread, id)
	s.mu.Unlock()
	return info.Summary, nil
}

// Delete unpublishes a Book: it lists the files as removed, removes the record and asks for a GC. It does not
// wait for that: deleting the blobs of a long Book one by one takes minutes, and in a slow Storage hours. The
// plan of a publish that may still be running stays, so that the cleanup keeps what it relies on until the plan
// expires.
func (s *S3Store) Delete(id string) error {
	if !ValidID(id) {
		return ErrNotFound
	}
	s.op.Lock()
	defer s.op.Unlock()
	if s.mainClosing {
		return &NotReadyError{State: StateNone, Reason: "the Main Storage is being removed"}
	}
	s.mu.Lock()
	info, ok := s.index[id]
	unread := s.unread[id]
	s.mu.Unlock()
	if !ok {
		if unread {
			return ErrUnread
		}
		return ErrNotFound
	}
	if s.moving(id) {
		return ErrAudioMoving
	}
	ctx, cancel := context.WithTimeout(context.Background(), unpublishTimeout)
	defer cancel()
	records := s.addRemoved(id, info)
	if err := s.saveRemoved(ctx, id, records); err != nil {
		return err
	}
	main := s.mainBucket()
	err := main.drv.Delete(ctx, bookPrefix+id+"/"+manifestName)
	main.count(1)
	if err != nil {
		return err
	}
	s.removedSeq++
	s.removed[id] = &removal{records: records, seq: s.removedSeq}
	s.mu.Lock()
	delete(s.index, id)
	s.mu.Unlock()
	s.requestGC()
	return nil
}

// Open streams one published file.
func (s *S3Store) Open(id, path string) (io.ReadCloser, error) {
	f, b, err := s.file(id, path)
	if err != nil {
		return nil, err
	}
	main := s.mainBucket()
	if b != main {
		return s.openAudio(b, blobPrefix+f.SHA256)
	}
	ctx, cancel := s.ctx()
	rc, _, err := main.drv.Open(ctx, blobPrefix+f.SHA256, nil)
	main.count(1)
	if err != nil {
		cancel()
		return nil, err
	}
	return &cancelCloser{ReadCloser: rc, cancel: cancel}, nil
}

type cancelCloser struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (c *cancelCloser) Close() error {
	err := c.ReadCloser.Close()
	c.cancel()
	return err
}

// file returns one published file and the bucket that holds it.
func (s *S3Store) file(id, path string) (File, *bucket, error) {
	if !ValidID(id) || MaxBytes(path) == 0 {
		return File{}, nil, ErrNotFound
	}
	info, err := s.Get(id)
	if err != nil {
		return File{}, nil, err
	}
	for _, f := range info.Files {
		if f.Path != path {
			continue
		}
		if !audioRe.MatchString(path) {
			return f, s.mainBucket(), nil
		}
		b, err := s.bucketNamed(info.AudioStorage)
		return f, b, err
	}
	return File{}, nil, ErrNotFound
}

// Locate presigns a short-lived GET for one published file when the Storage supports SignedURLs,
// and returns an empty Location when Hosting streams the file itself. Signing asks the Storage
// nothing, so it works while an Audio Storage is off.
func (s *S3Store) Locate(id, path string) (Location, error) {
	f, b, err := s.file(id, path)
	if err != nil {
		return Location{}, err
	}
	signed, ok := b.drv.(storage.SignedURLs)
	if !ok {
		return Location{}, nil
	}
	ctx, cancel := b.ctx()
	defer cancel()
	url, err := signed.PresignGet(ctx, blobPrefix+f.SHA256, playTTL, ContentType(f.Path))
	b.count(1)
	if err != nil {
		return Location{}, err
	}
	return Location{URL: url}, nil
}

// GCRequested receives after an unpublish. One pending request is enough: a cleanup looks at every blob.
func (s *S3Store) GCRequested() <-chan struct{} { return s.gcWanted }

// cleanMain cleans the Main Storage bucket captured when the run starts.
func (s *S3Store) cleanMain(ctx context.Context, main *bucket) (err error) {
	if s.skipped > 0 {
		return fmt.Errorf("garbage collection is off: %d manifests could not be read at startup", s.skipped)
	}
	removal, err := s.startRemoval(ctx, main)
	if err != nil {
		return err
	}
	listCtx, cancel := context.WithTimeout(ctx, callTimeout)
	have, err := main.blobs(listCtx)
	cancel()
	if err != nil {
		return err
	}
	s.settle(main, have)
	defer func() {
		if ferr := s.finishRemoval(ctx, main, removal, have); err == nil {
			err = ferr
		}
	}()
	old := s.dueBlobs(have, removal)
	var firstErr error
	failed := 0 // deletes in a row
	for len(old) > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !s.isCurrentBucket(main) {
			return nil
		}
		n, err := s.removeUnused(ctx, main, old, removal.first, have)
		old = old[n:]
		if err == nil {
			failed = 0
			continue
		}
		if firstErr == nil {
			firstErr = err
		}
		if failed++; failed == gcMaxFailures {
			return fmt.Errorf("%d blobs left for the next run: %w", len(old), firstErr)
		}
	}
	return firstErr
}

// removeUnused goes through shas until a Commit, Delete or Plan wants the lock or a delete fails, and returns how
// many it handled. It holds op, so nothing can start using a blob between the check and the delete. What is in
// use is collected again on every call, because it may have changed since the last one. A delete of a blob in
// listed that failed leaves it in doubt: it may be younger than any cleanup would have taken.
func (s *S3Store) removeUnused(ctx context.Context, main *bucket, shas []string, listed map[string]bool, have map[string]ObjectInfo) (int, error) {
	if err := s.op.LockIdle(ctx); err != nil {
		return 0, err
	}
	defer s.op.Unlock()
	if !s.isCurrentBucket(main) {
		return len(shas), nil
	}
	used := s.blobsInUse()[main]
	gone := map[string]bool{}
	defer func() {
		s.forget(main, gone)
		for sha := range gone {
			delete(have, sha)
		}
	}()
	for i, sha := range shas {
		if i > 0 && s.op.Wanted() {
			return i, nil
		}
		if used[sha] {
			continue
		}
		rmCtx, cancel := context.WithTimeout(ctx, gcCallTimeout)
		err := main.removeBlob(rmCtx, sha)
		cancel()
		if err != nil {
			if listed[sha] {
				main.del.doubt[sha] = s.now()
			}
			return i + 1, err
		}
		if listed[sha] {
			gone[sha] = true
		}
	}
	return len(shas), nil
}

// blobsInUse returns, for each bucket, the blobs of published Books, of plans that have not expired and of
// holds. The caller holds op.
func (s *S3Store) blobsInUse() map[*bucket]map[string]bool {
	used := map[*bucket]map[string]bool{}
	add := func(p plannedBook) {
		for b, blobs := range p.blobs {
			if used[b] == nil {
				used[b] = map[string]bool{}
			}
			maps.Copy(used[b], blobs)
		}
	}
	for id, p := range s.plans {
		if !s.now().Before(p.expires) {
			delete(s.plans, id)
			continue
		}
		add(p)
	}
	for p := range s.holds {
		add(*p)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.movingBlobs(used)
	s.retiredBlobs(func(_ string, b *bucket, r Retired) {
		if s.due(r) {
			return
		}
		if used[b] == nil {
			used[b] = map[string]bool{}
		}
		for _, f := range r.Files {
			used[b][f.SHA256] = true
		}
	})
	for _, info := range s.index {
		audio := s.main
		if name := storageName(info.AudioStorage); name != "" {
			audio = s.audio[name] // nil when it is not configured
		}
		s.blobsByBucketWithMain(used, info.Files, audio, s.main)
	}
	return used
}

// protect keeps GC away from the blobs a new plan relies on. It returns once none of them is being deleted, so a
// listing made after it shows only blobs that stay. It verifies both buckets remain current and refuses Books
// that are queued or moving.
func (s *S3Store) protect(id string, files []File, main, audio *bucket) error {
	s.op.Lock()
	if s.mainClosing {
		s.op.Unlock()
		return &NotReadyError{State: StateNone, Reason: "the Main Storage is being removed"}
	}
	if !s.isCurrentBucket(main) || !s.isCurrentBucket(audio) {
		s.op.Unlock()
		return fmt.Errorf("%w: storage settings changed during plan; try again", ErrConflict)
	}
	if s.moving(id) {
		s.op.Unlock()
		return ErrAudioMoving
	}
	p := plannedBook{blobs: map[*bucket]map[string]bool{}}
	s.blobsByBucketWithMain(p.blobs, files, audio, main)
	p.expires = s.now().Add(planTTL)
	// The space of the plan before stays taken until this one has looked at the Storages and reserved its own.
	if old, ok := s.plans[id]; ok && s.now().Before(old.expires) {
		p.sending = old.sending
	}
	s.plans[id] = p
	wait := audio.busy(p.blobs[audio])
	s.op.Unlock()
	if wait != nil {
		<-wait
	}
	return nil
}

// unprotect drops the plan of a Book that was committed with files, unless a newer plan needs other blobs. The
// caller holds op.
func (s *S3Store) unprotect(id string, files []File, audio *bucket) {
	committed := map[*bucket]map[string]bool{}
	s.blobsByBucket(committed, files, audio)
	for b, blobs := range s.plans[id].blobs {
		for sha := range blobs {
			if !committed[b][sha] {
				return
			}
		}
	}
	delete(s.plans, id)
}

// Stats reports today's requests to the Main Storage against the warning threshold.
func (s *S3Store) Stats() Stats { return s.mainBucket().stats() }

// Close releases any underlying driver handles that implement io.Closer.
func (s *S3Store) Close() error {
	var errs []error
	s.op.Lock()
	if s.retireTimer != nil {
		s.retireTimer.Stop()
		s.retireTimer = nil
	}
	s.op.Unlock()
	s.mu.Lock()
	buckets := append([]*bucket{s.main}, s.further...)
	old := slices.Clone(s.oldDrivers)
	s.oldDrivers = nil
	s.mu.Unlock()
	for _, b := range buckets {
		if c, ok := b.drv.(io.Closer); ok {
			if err := c.Close(); err != nil {
				errs = append(errs, err)
			}
		}
	}
	for _, c := range old {
		if err := c.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

var _ Storage = (*S3Store)(nil)
