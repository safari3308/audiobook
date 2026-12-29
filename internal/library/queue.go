package library

// What the queue of moves and the Storage ask of each other (spec 037, "Move Audio"). The queue is in
// internal/audiomove; it is told here which moves it may take, and tells which Books it has.

import (
	"context"
	"errors"
	"fmt"
)

// Moves is the queue of moves, as the Storage sees it.
type Moves interface {
	// Moving returns the destination of each Book whose move is queued or running. The Storage calls it while it
	// holds its own lock, so it must not call the Storage.
	Moving() map[string]string
}

// ErrAudioMoving refuses to publish or unpublish a Book whose move is queued or running (FR-19).
var ErrAudioMoving = fmt.Errorf("%w: the audio of this book is being moved", ErrConflict)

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

// SetMoves makes the files of queued and running moves count as used at their destination. It is called once,
// before the Storage is served or cleaned.
func (s *S3Store) SetMoves(m Moves) { s.moves = m }

// QueueMove calls accept when the audio of a published Book may be moved to the Storage to, with nothing able to
// publish or unpublish a Book in between. A Storage that cannot be reached now is accepted: the move waits for
// it.
func (s *S3Store) QueueMove(ctx context.Context, id, to string, accept func(MoveBook) error) error {
	info, err := s.published(id)
	if err != nil {
		return err
	}
	for _, name := range []string{info.AudioStorage, to} {
		b, err := s.bucketNamed(name)
		if err != nil {
			return err
		}
		if b == s.main {
			continue
		}
		f, err := readLibraryID(ctx, b)
		switch {
		case errors.Is(err, errBadLibraryID):
			return foreign(b)
		case err == nil:
			if err := s.ours(b, f); err != nil {
				return err
			}
		}
	}

	s.op.Lock()
	defer s.op.Unlock()
	if info, err = s.published(id); err != nil {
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
		return fmt.Errorf("%w: the audio of this book is already in storage %q", ErrConflict, dst.label)
	}
	if p, ok := s.plans[id]; ok && s.now().Before(p.expires) {
		return fmt.Errorf("%w: this book is being published", ErrConflict)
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
