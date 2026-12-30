package library

// What the queue of moves and the Storage ask of each other (spec 037, "Move Audio"). The queue is in
// internal/audiomove; it is told here which moves it may take, and tells which Books it has.

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"sync"
)

// Moves is the queue of moves, as the Storage sees it.
type Moves interface {
	// Moving returns the destination of each Book whose move is queued or running. The Storage calls it while it
	// holds its own lock, so it must not call the Storage.
	Moving() map[string]string
}

// ErrAudioMoving refuses to publish or unpublish a Book whose move is queued or running (FR-19).
var ErrAudioMoving = fmt.Errorf("%w: the audio of this book is being moved", ErrConflict)

// What a move finds wrong with a file of a Book. Waiting does not end these; the *StorageError that wraps one
// names the Storage the file is in.
var (
	ErrFileLost    = errors.New("file lost")
	ErrFileDamaged = errors.New("file damaged")
	// ErrCopyNotKept is a destination that does not list a file as it was sent.
	ErrCopyNotKept = errors.New("copy not kept")
)

// Refusals of a move that waiting a while or choosing something else ends.
var (
	ErrBeingPublished = fmt.Errorf("%w: this book is being published", ErrConflict)
	ErrAlreadyThere   = fmt.Errorf("%w: the audio of this book is already in storage", ErrConflict)
)

// Refusal names, for the Admin page to translate, the errors of a move that a person can act on, and the Storage
// concerned, by the name people see. The code is empty for any other error.
func Refusal(err error) (code, storage string) {
	var se *StorageError
	if errors.As(err, &se) {
		storage = se.Storage
	}
	for _, r := range []struct {
		kind error
		code string
	}{
		{ErrStorageFull, "storage_full"},
		{ErrStillDeleting, "storage_deleting"},
		{ErrStorageForeign, "storage_foreign"},
		{ErrStorageUnconfigured, "storage_unconfigured"},
		{ErrFileLost, "file_lost"},
		{ErrFileDamaged, "file_damaged"},
		{ErrCopyNotKept, "copy_not_kept"},
		{ErrStorageUnavailable, "storage_unavailable"},
		{ErrBeingPublished, "being_published"},
		{ErrAlreadyThere, "already_there"},
		{ErrNoAudio, "no_audio"},
		{ErrAudioMoving, "audio_moving"},
		{ErrNotFound, "not_published"},
	} {
		if errors.Is(err, r.kind) {
			return r.code, storage
		}
	}
	return "", storage
}

// moving says whether the move of a Book is queued or running. The caller holds op, under which a move is
// queued, so the answer holds until op is let go.
func (s *S3Store) moving(id string) bool { return s.moves != nil && s.moves.Moving()[id] != "" }

// refuseMoving is moving as an error, for a caller that does not hold op.
func (s *S3Store) refuseMoving(id string) error {
	s.op.Lock()
	defer s.op.Unlock()
	if s.moving(id) {
		return ErrAudioMoving
	}
	return nil
}

// MoveBook is what a move is about to copy.
type MoveBook struct {
	Title string
	// From is the name of the Storage the audio is in.
	From  string
	Files int
	Bytes int64
}

// SetMoves makes the files of queued and running moves count as used at their destination.
func (s *S3Store) SetMoves(m Moves) {
	s.op.Lock()
	defer s.op.Unlock()
	s.moves = m
}

// QueueMoves calls accept, in the order given, for each Book whose audio may be moved to the Storage to, with
// nothing able to publish or unpublish a Book in between. It returns why each Book was not taken, or nil. A
// Storage that cannot be reached now is accepted: the move waits for it.
func (s *S3Store) QueueMoves(ctx context.Context, ids []string, to string, accept func(string, MoveBook) error) []error {
	names := []string{to}
	for _, id := range ids {
		if info, err := s.published(id); err == nil {
			names = append(names, info.AudioStorage)
		}
	}
	refused := s.foreignStorages(ctx, names)
	errs := make([]error, len(ids))
	for i, id := range ids {
		errs[i] = s.queueMove(id, to, refused, func(b MoveBook) error { return accept(id, b) })
	}
	return errs
}

// QueueMove is QueueMoves for one Book.
func (s *S3Store) QueueMove(ctx context.Context, id, to string, accept func(MoveBook) error) error {
	return s.QueueMoves(ctx, []string{id}, to, func(_ string, b MoveBook) error { return accept(b) })[0]
}

// foreignStorages asks each Audio Storage of names once, all at the same time and each for checkTimeout at most,
// whose it is, and returns why those of another Library or name are refused. One that does not answer is not:
// the move looks again before it copies.
func (s *S3Store) foreignStorages(ctx context.Context, names []string) map[*bucket]error {
	ask := map[*bucket]bool{}
	main := s.mainBucket()
	for _, name := range names {
		if b, err := s.bucketNamed(name); err == nil && b != main {
			ask[b] = true
		}
	}
	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		refused = map[*bucket]error{}
	)
	for b := range ask {
		wg.Go(func() {
			ctx, cancel := context.WithTimeout(ctx, s.checkTimeout)
			defer cancel()
			f, err := readLibraryID(ctx, b)
			switch {
			case errors.Is(err, errBadLibraryID):
				err = foreign(b)
			case err == nil:
				err = s.ours(b, f)
			default:
				err = nil
			}
			if err != nil {
				mu.Lock()
				defer mu.Unlock()
				refused[b] = err
			}
		})
	}
	wg.Wait()
	return refused
}

func (s *S3Store) queueMove(id, to string, refused map[*bucket]error, accept func(MoveBook) error) error {
	s.op.Lock()
	defer s.op.Unlock()
	if s.mainClosing {
		return &NotReadyError{State: StateNone, Reason: "the Main Storage is being removed"}
	}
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
	if err := cmp.Or(refused[src], refused[dst]); err != nil {
		return err
	}
	if src == dst {
		return fmt.Errorf("%w %q", ErrAlreadyThere, dst.getLabel())
	}
	if !dst.getTakesAudio() {
		return &StorageError{Storage: dst.getLabel(), reason: "does not take audio", kind: ErrNoAudio}
	}
	if p, ok := s.plans[id]; ok && s.now().Before(p.expires) {
		return ErrBeingPublished
	}
	book := MoveBook{Title: info.Title, From: src.name}
	for _, f := range audioFiles(info.Files) {
		book.Files++
		book.Bytes += f.Size
	}
	return accept(book)
}

// movingBlobs adds to used the audio of the Books that are queued or moving, in their destination. The caller
// holds op and mu.
func (s *S3Store) movingBlobs(used map[*bucket]map[string]bool) {
	if s.moves == nil {
		return
	}
	for id, to := range s.moves.Moving() {
		b := s.main
		if storageName(to) != "" {
			b = s.audio[to]
		}
		if b == nil {
			continue
		}
		if used[b] == nil {
			used[b] = map[string]bool{}
		}
		for _, f := range audioFiles(s.index[id].Files) {
			used[b][f.SHA256] = true
		}
	}
}
