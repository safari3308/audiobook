// Package audiomove is Hosting's queue of Move Audio (spec 037, FR-14, FR-17 and FR-18): one move at a time, in
// the order asked for, kept in app.db so that a move goes on after a restart.
package audiomove

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"maps"
	"sync"
	"time"

	"github.com/safari3308/audiobook/internal/library"
)

// Library is what the queue needs of object storage with several Storages.
type Library interface {
	QueueMove(ctx context.Context, id, to string, accept func(library.MoveBook) error) error
	QueueMoves(ctx context.Context, ids []string, to string, accept func(string, library.MoveBook) error) []error
	MoveAudio(ctx context.Context, id, to string, report func(library.MoveProgress)) error
	SetMoves(library.Moves)
}

// State is where a move stands.
type State string

const (
	Queued    State = "queued"
	Copying   State = "copying"
	Stopped   State = "stopped"
	Done      State = "done"
	Cancelled State = "cancelled"
)

// Move is one row of the queue.
type Move struct {
	ID    int64  `json:"id"`
	Book  string `json:"book"`
	Title string `json:"title"`
	// From and To are the names of Storages; "main" is the Main Storage.
	From       string `json:"from"`
	To         string `json:"to"`
	State      State  `json:"state"`
	FilesDone  int    `json:"filesDone"`
	FilesTotal int    `json:"filesTotal"`
	BytesDone  int64  `json:"bytesDone"`
	BytesTotal int64  `json:"bytesTotal"`
	// Error says why a move is stopped, or what a running one waits for. ErrorCode is its name for the page to
	// translate (see library.Refusal), and ErrorStorage the Storage it is about.
	Error        string `json:"error,omitempty"`
	ErrorCode    string `json:"errorCode,omitempty"`
	ErrorStorage string `json:"errorStorage,omitempty"`
	AskedBy      string `json:"askedBy"`
}

var (
	// ErrNotFound is a move that does not exist.
	ErrNotFound = errors.New("no such move")
	// ErrState is a move that is not in a state for what was asked.
	ErrState = errors.New("the move is not in a state for that")
)

// retryPauses are the waits between the tries of a move: it stops after one try more than there are pauses.
var retryPauses = []time.Duration{30 * time.Second, 2 * time.Minute, 5 * time.Minute, 15 * time.Minute}

// deletingPause is how long a move waits for a Storage that is still deleting. That ends by itself, so it is not
// counted as a try.
const deletingPause = time.Minute

// progressEmitInterval throttles live progress callbacks while a move is actively copying.
const progressEmitInterval = 250 * time.Millisecond

// Queue is the queue of moves. Run works it off.
type Queue struct {
	db            *sql.DB
	lib           Library
	pauses        []time.Duration
	deleting      time.Duration
	progressEvery time.Duration
	wake          chan struct{}

	// emitMu serializes snapshot queries and onChange calls so observers never see out-of-order snapshots.
	emitMu sync.Mutex

	// mu guards locked and current, and every change of the state of a row. The Library is never called while it
	// is held.
	mu sync.Mutex
	// locked is the destination of each Book that is queued or copying.
	locked  map[string]string
	current *run
	// unwritten is how a move ended, while the database has not taken it.
	unwritten        *ending
	onChange         func([]Move)
	lastProgressEmit time.Time
	progressTimer    *time.Timer
	progressDirty    bool
}

type ending struct {
	id    int64
	state State
	why   failure
}

// run is the move that is being worked on.
type run struct {
	id        int64
	cancel    context.CancelFunc
	cancelled bool
	done      chan struct{}
}

// New opens the queue in db and gives it to lib. A move that was running when Hosting stopped is queued again.
func New(db *sql.DB, lib Library) (*Queue, error) {
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS audio_moves (
		id           INTEGER PRIMARY KEY AUTOINCREMENT,
		book         TEXT    NOT NULL,
		title        TEXT    NOT NULL,
		source       TEXT    NOT NULL,
		destination  TEXT    NOT NULL,
		state        TEXT    NOT NULL,
		files_done   INTEGER NOT NULL DEFAULT 0,
		files_total  INTEGER NOT NULL,
		bytes_done   INTEGER NOT NULL DEFAULT 0,
		bytes_total  INTEGER NOT NULL,
		error        TEXT    NOT NULL DEFAULT '',
		error_code   TEXT    NOT NULL DEFAULT '',
		error_store  TEXT    NOT NULL DEFAULT '',
		position     INTEGER NOT NULL,
		asked_by     TEXT    NOT NULL
	)`); err != nil {
		return nil, fmt.Errorf("create audio_moves table: %w", err)
	}
	if _, err := db.Exec("UPDATE audio_moves SET state=? WHERE state=?", Queued, Copying); err != nil {
		return nil, err
	}
	q := &Queue{db: db, lib: lib, pauses: retryPauses, deleting: deletingPause, progressEvery: progressEmitInterval, wake: make(chan struct{}, 1), locked: map[string]string{}}
	moves, err := q.query(context.Background(), "WHERE state=?", Queued)
	if err != nil {
		return nil, err
	}
	for _, m := range moves {
		q.locked[m.Book] = m.To
	}
	lib.SetMoves(q)
	return q, nil
}

// SetOnChange registers an optional callback invoked with the full queue snapshot on state
// transitions (immediately) and during active copying progress (throttled to ~250 ms).
// It is never called while q.mu is held.
func (q *Queue) SetOnChange(fn func([]Move)) {
	q.mu.Lock()
	q.onChange = fn
	q.mu.Unlock()
}

func (q *Queue) stopProgressTimerLocked() {
	if q.progressTimer != nil {
		q.progressTimer.Stop()
		q.progressTimer = nil
	}
	q.progressDirty = false
}

func (q *Queue) emitNow(ctx context.Context) {
	q.mu.Lock()
	q.stopProgressTimerLocked()
	fn := q.onChange
	q.mu.Unlock()
	if fn == nil {
		return
	}
	q.emitMu.Lock()
	defer q.emitMu.Unlock()
	moves, err := q.query(context.WithoutCancel(ctx), "")
	if err != nil {
		return
	}
	fn(moves)
}

func (q *Queue) emitProgress(ctx context.Context) {
	q.mu.Lock()
	fn := q.onChange
	if fn == nil {
		q.mu.Unlock()
		return
	}
	now := time.Now()
	interval := q.progressEvery
	if interval <= 0 {
		interval = progressEmitInterval
	}
	if !q.lastProgressEmit.IsZero() {
		if elapsed := now.Sub(q.lastProgressEmit); elapsed < interval {
			q.progressDirty = true
			if q.progressTimer == nil {
				q.progressTimer = time.AfterFunc(interval-elapsed, func() { q.flushProgress(ctx) })
			}
			q.mu.Unlock()
			return
		}
	}
	q.stopProgressTimerLocked()
	q.lastProgressEmit = now
	q.mu.Unlock()

	q.emitMu.Lock()
	defer q.emitMu.Unlock()
	moves, err := q.query(context.WithoutCancel(ctx), "")
	if err != nil {
		return
	}
	fn(moves)
}

func (q *Queue) flushProgress(ctx context.Context) {
	q.mu.Lock()
	q.progressTimer = nil
	if ctx.Err() != nil || !q.progressDirty || q.onChange == nil {
		q.progressDirty = false
		q.mu.Unlock()
		return
	}
	fn := q.onChange
	q.progressDirty = false
	q.lastProgressEmit = time.Now()
	q.mu.Unlock()

	q.emitMu.Lock()
	defer q.emitMu.Unlock()
	moves, err := q.query(context.WithoutCancel(ctx), "")
	if err != nil {
		return
	}
	fn(moves)
}

// Moving implements library.Moves.
func (q *Queue) Moving() map[string]string {
	q.mu.Lock()
	defer q.mu.Unlock()
	return maps.Clone(q.locked)
}

func (q *Queue) query(ctx context.Context, where string, args ...any) ([]Move, error) {
	rows, err := q.db.QueryContext(ctx, `SELECT id, book, title, source, destination, state, files_done, files_total, bytes_done,
		bytes_total, error, error_code, error_store, asked_by FROM audio_moves `+where+` ORDER BY position`, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Move{}
	for rows.Next() {
		var m Move
		if err := rows.Scan(&m.ID, &m.Book, &m.Title, &m.From, &m.To, &m.State, &m.FilesDone, &m.FilesTotal, &m.BytesDone,
			&m.BytesTotal, &m.Error, &m.ErrorCode, &m.ErrorStorage, &m.AskedBy); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (q *Queue) get(ctx context.Context, id int64) (Move, error) {
	moves, err := q.query(ctx, "WHERE id=?", id)
	if err != nil {
		return Move{}, err
	}
	if len(moves) == 0 {
		return Move{}, ErrNotFound
	}
	return moves[0], nil
}

// List returns the moves in their order: of each Book the last one asked for.
func (q *Queue) List(ctx context.Context) ([]Move, error) {
	_ = q.write(ctx) // Run logs why it cannot, and tries again
	return q.query(ctx, "")
}

// write records the end of a move that could not be written before. Until then no other move starts, so that a
// move that was cancelled cannot come back as queued after a restart.
func (q *Queue) write(ctx context.Context) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.writeLocked(ctx)
}

func (q *Queue) writeLocked(ctx context.Context) error {
	e := q.unwritten
	if e == nil {
		return nil
	}
	_, err := q.db.ExecContext(ctx, "UPDATE audio_moves SET state=?, error=?, error_code=?, error_store=? WHERE id=?",
		e.state, e.why.text, e.why.code, e.why.storage, e.id)
	if err == nil {
		q.unwritten = nil
	}
	return err
}

const nextPosition = "(SELECT COALESCE(MAX(position), 0) + 1 FROM audio_moves)"

func errQueued() error {
	return fmt.Errorf("%w: the audio of this book is being moved", library.ErrConflict)
}

// AddAll queues the move of each Book to the Storage to and returns, in the same order, why one was not taken,
// or nil. A move replaces an earlier one of the Book that is over or stopped.
func (q *Queue) AddAll(ctx context.Context, books []string, to, askedBy string) []error {
	errs := q.lib.QueueMoves(ctx, books, to, func(book string, b library.MoveBook) error {
		return q.insert(ctx, book, to, askedBy, b)
	})
	q.poke()
	for _, err := range errs {
		if err == nil {
			q.emitNow(ctx)
			break
		}
	}
	return errs
}

// Add is AddAll for one Book, and returns its move.
func (q *Queue) Add(ctx context.Context, book, to, askedBy string) (Move, error) {
	if err := q.AddAll(ctx, []string{book}, to, askedBy)[0]; err != nil {
		return Move{}, err
	}
	moves, err := q.query(ctx, "WHERE book=?", book)
	if err != nil || len(moves) == 0 {
		return Move{}, cmp.Or(err, ErrNotFound)
	}
	return moves[0], nil
}

// insert writes the row of a queued move. The Library calls it while it holds its own lock.
func (q *Queue) insert(ctx context.Context, book, to, askedBy string, b library.MoveBook) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if _, ok := q.locked[book]; ok {
		return library.ErrAudioMoving
	}
	tx, err := q.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `INSERT INTO audio_moves (book, title, source, destination, state, files_total, bytes_total, position, asked_by)
		VALUES (?, ?, ?, ?, ?, ?, ?, `+nextPosition+`, ?)`, book, b.Title, b.From, to, Queued, b.Files, b.Bytes, askedBy)
	if err != nil {
		return err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM audio_moves WHERE book=? AND id<>?", book, id); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	q.locked[book] = to
	return nil
}

// Continue queues a stopped move again, behind those that wait.
func (q *Queue) Continue(ctx context.Context, id int64) error {
	if err := q.write(ctx); err != nil {
		return err
	}
	m, err := q.get(ctx, id)
	if err != nil {
		return err
	}
	if m.State != Stopped {
		return ErrState
	}
	err = q.lib.QueueMove(ctx, m.Book, m.To, func(b library.MoveBook) error {
		q.mu.Lock()
		defer q.mu.Unlock()
		if _, ok := q.locked[m.Book]; ok {
			return library.ErrAudioMoving
		}
		res, err := q.db.ExecContext(ctx, `UPDATE audio_moves SET state=?, error='', error_code='', error_store='', title=?, source=?, files_done=0, files_total=?,
			bytes_done=0, bytes_total=?, position=`+nextPosition+` WHERE id=? AND state=?`, Queued, b.Title, b.From, b.Files, b.Bytes, id, Stopped)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			return ErrState
		}
		q.locked[m.Book] = m.To
		return nil
	})
	if err == nil {
		q.poke()
		q.emitNow(ctx)
	}
	return err
}

// Cancel ends a move and leaves the Book where it is. It returns once a running one has stopped, with ErrState
// when that one had switched the Book already.
func (q *Queue) Cancel(ctx context.Context, id int64) error {
	q.mu.Lock()
	if r := q.current; r != nil && r.id == id {
		r.cancelled = true
		r.cancel()
		q.mu.Unlock()
		select {
		case <-r.done:
		case <-ctx.Done():
			return ctx.Err()
		}
		if err := q.write(ctx); err != nil {
			return err
		}
		m, err := q.get(ctx, id)
		if err == nil && m.State != Cancelled {
			err = ErrState
		}
		return err
	}
	if err := q.writeLocked(ctx); err != nil {
		q.mu.Unlock()
		return err
	}
	m, err := q.get(ctx, id)
	if err != nil {
		q.mu.Unlock()
		return err
	}
	if m.State != Queued && m.State != Stopped {
		q.mu.Unlock()
		return ErrState
	}
	if _, err := q.db.ExecContext(ctx, "UPDATE audio_moves SET state=?, error='', error_code='', error_store='' WHERE id=?", Cancelled, id); err != nil {
		q.mu.Unlock()
		return err
	}
	if m.State == Queued {
		delete(q.locked, m.Book)
	}
	q.mu.Unlock()
	q.emitNow(ctx)
	return nil
}

func (q *Queue) poke() {
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

// Run works the queue off until ctx ends. The move that is running then stays, and the next start queues it
// again.
func (q *Queue) Run(ctx context.Context) {
	defer func() { _ = q.write(context.WithoutCancel(ctx)) }()
	for ctx.Err() == nil {
		m, moveCtx, r, err := q.next(ctx)
		if err != nil {
			if ctx.Err() == nil && !errors.Is(err, ErrNotFound) {
				log.Printf("audio moves: %v", err)
			}
			var again <-chan time.Time
			if !errors.Is(err, ErrNotFound) {
				again = time.After(q.deleting)
			}
			select {
			case <-ctx.Done():
			case <-q.wake:
			case <-again:
			}
			continue
		}
		q.emitNow(ctx)
		state, why := q.work(moveCtx, m)
		r.cancel()
		q.finish(ctx, m, r, state, why)
	}
}

// next takes the first queued move, or returns ErrNotFound.
func (q *Queue) next(ctx context.Context) (Move, context.Context, *run, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if err := q.writeLocked(ctx); err != nil {
		return Move{}, nil, nil, err
	}
	moves, err := q.query(ctx, "WHERE state=?", Queued)
	if err != nil {
		return Move{}, nil, nil, err
	}
	if len(moves) == 0 {
		return Move{}, nil, nil, ErrNotFound
	}
	m := moves[0]
	if _, err := q.db.ExecContext(ctx, "UPDATE audio_moves SET state=?, error='', error_code='', error_store='' WHERE id=?", Copying, m.ID); err != nil {
		return Move{}, nil, nil, err
	}
	moveCtx, cancel := context.WithCancel(ctx)
	q.stopProgressTimerLocked()
	q.lastProgressEmit = time.Time{}
	q.current = &run{id: m.ID, cancel: cancel, done: make(chan struct{})}
	return m, moveCtx, q.current, nil
}

// failure is why a move waits or stopped, as the Admin page is told.
type failure struct{ text, code, storage string }

// work tries a move until it is done, has to stop, or ctx ends. The state it returns is Copying when the move is
// to stay as it is.
func (q *Queue) work(ctx context.Context, m Move) (State, failure) {
	// best is the most files that have arrived: a try that adds to them starts the count of failures again.
	tries, best := 0, -1
	for {
		arrived := -1
		err := q.lib.MoveAudio(ctx, m.Book, m.To, func(p library.MoveProgress) {
			arrived = p.FilesDone
			q.note(ctx, m.ID, "UPDATE audio_moves SET files_done=?, files_total=?, bytes_done=?, bytes_total=?, error='', error_code='', error_store='' WHERE id=?",
				p.FilesDone, p.FilesTotal, p.BytesDone, p.BytesTotal)
			q.emitProgress(ctx)
		})
		if err == nil {
			return Done, failure{}
		}
		if ctx.Err() != nil {
			return Copying, failure{}
		}
		pause := q.deleting
		if !errors.Is(err, library.ErrStillDeleting) {
			if errors.Is(err, library.ErrStorageFull) || errors.Is(err, library.ErrStorageRefused) || errors.Is(err, library.ErrNotFound) ||
				errors.Is(err, library.ErrFileLost) || errors.Is(err, library.ErrFileDamaged) {
				return Stopped, reason(err)
			}
			if arrived > best {
				tries, best = 0, arrived
			}
			if tries++; tries > len(q.pauses) {
				return Stopped, reason(err)
			}
			pause = q.pauses[tries-1]
		}
		log.Printf("audio moves: book %s to %s: %v; trying again in %s", m.Book, m.To, err, pause)
		why := reason(err)
		q.note(ctx, m.ID, "UPDATE audio_moves SET error=?, error_code=?, error_store=? WHERE id=?", why.text, why.code, why.storage)
		q.emitNow(ctx)
		select {
		case <-ctx.Done():
			return Copying, failure{}
		case <-time.After(pause):
		}
	}
}

// reason is what the Admin page shows. A StorageError is written for that; other errors go to the log only.
func reason(err error) failure {
	code, storage := library.Refusal(err)
	var se *library.StorageError
	switch {
	case errors.As(err, &se):
		return failure{se.Error(), code, storage}
	case code != "":
		return failure{err.Error(), code, storage}
	}
	log.Printf("audio moves: %v", err)
	return failure{text: "the move failed; the log of Hosting says why"}
}

// note writes about the running move. The id of the move is the last argument of query.
func (q *Queue) note(ctx context.Context, id int64, query string, args ...any) {
	if _, err := q.db.ExecContext(ctx, query, append(args, id)...); err != nil && ctx.Err() == nil {
		log.Printf("audio moves: %v", err)
	}
}

// finish records how the running move ended. ctx is that of Run.
func (q *Queue) finish(ctx context.Context, m Move, r *run, state State, why failure) {
	q.mu.Lock()
	defer close(r.done)
	q.stopProgressTimerLocked()
	q.current = nil
	if state == Copying {
		if !r.cancelled {
			q.mu.Unlock()
			return // Hosting is stopping
		}
		state = Cancelled
	}
	if state == Stopped && r.cancelled {
		state, why = Cancelled, failure{}
	}
	delete(q.locked, m.Book)
	q.unwritten = &ending{m.ID, state, why}
	if err := q.writeLocked(context.WithoutCancel(ctx)); err != nil {
		log.Printf("audio moves: %v", err)
	}
	q.mu.Unlock()
	q.emitNow(ctx)
}
