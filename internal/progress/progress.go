// Package progress keeps each Listener's place in each Book, with a revision counter so an outdated
// device can never silently overwrite a newer place (ADR-0004).
package progress

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"

	_ "modernc.org/sqlite" // pure Go driver
)

// Place is a point in a Book. SentenceID anchors it across republishing; SentenceIndex is the fallback
// when that Sentence no longer exists.
type Place struct {
	ChapterID     string  `json:"chapterId"`
	Part          int     `json:"part"`
	Offset        float64 `json:"offset"`
	SentenceID    string  `json:"sentenceId,omitempty"`
	SentenceIndex int     `json:"sentenceIndex"`
}

// Progress is one Listener's record for one Book.
type Progress struct {
	BookID   string `json:"bookId"`
	Revision int64  `json:"revision"`
	// Device is the device that wrote this revision (a label chosen by the device).
	Device string `json:"device"`
	// Stopped is where audio actually stopped; Interaction is where the Listener last touched the app.
	Stopped     *Place    `json:"stopped,omitempty"`
	Interaction *Place    `json:"interaction,omitempty"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// Save is what a device sends. Revision is the one it last saw (0 for a Book with no Progress yet).
// A nil place leaves the stored one unchanged.
type Save struct {
	Revision    int64  `json:"revision"`
	Device      string `json:"device"`
	Stopped     *Place `json:"stopped,omitempty"`
	Interaction *Place `json:"interaction,omitempty"`
}

// ConflictError means the device's revision is stale. Current is what is stored.
type ConflictError struct{ Current Progress }

func (e *ConflictError) Error() string { return "progress changed on another device" }

// ErrNotFound means the Listener has no Progress for the Book.
var ErrNotFound = errors.New("progress not found")

// ErrInvalid means the request failed validation.
var ErrInvalid = errors.New("invalid progress")

var (
	idPattern     = regexp.MustCompile(`^[0-9a-f]{12}$`)
	sentencePat   = regexp.MustCompile(`^[0-9a-zA-Z_-]{1,64}$`)
	devicePattern = regexp.MustCompile(`^[0-9a-zA-Z _.-]{1,64}$`)
)

const (
	maxOffset   = 24 * 60 * 60
	maxPart     = 9999
	maxSentence = 1_000_000
)

// ValidID reports whether s is a Book or Chapter id (12 lowercase hex digits).
func ValidID(s string) bool { return idPattern.MatchString(s) }

func (p *Place) validate() error {
	switch {
	case p == nil:
		return nil
	case !ValidID(p.ChapterID):
		return fmt.Errorf("%w: chapter id", ErrInvalid)
	case p.Part < 1 || p.Part > maxPart:
		return fmt.Errorf("%w: part", ErrInvalid)
	case math.IsNaN(p.Offset) || math.IsInf(p.Offset, 0) || p.Offset < 0 || p.Offset > maxOffset:
		return fmt.Errorf("%w: offset", ErrInvalid)
	case p.SentenceID != "" && !sentencePat.MatchString(p.SentenceID):
		return fmt.Errorf("%w: sentence id", ErrInvalid)
	case p.SentenceIndex < 0 || p.SentenceIndex > maxSentence:
		return fmt.Errorf("%w: sentence index", ErrInvalid)
	}
	return nil
}

// Validate checks a Save before it is stored.
func (s Save) Validate() error {
	if s.Revision < 0 {
		return fmt.Errorf("%w: revision", ErrInvalid)
	}
	if !devicePattern.MatchString(s.Device) {
		return fmt.Errorf("%w: device", ErrInvalid)
	}
	if s.Stopped == nil && s.Interaction == nil {
		return fmt.Errorf("%w: nothing to save", ErrInvalid)
	}
	if err := s.Stopped.validate(); err != nil {
		return err
	}
	return s.Interaction.validate()
}

// Store is the Progress database.
type Store struct {
	db  *sql.DB
	now func() time.Time
}

// Open opens (creating if needed) the SQLite file at path.
func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", "file:"+strings.NewReplacer("?", "%3f", "#", "%23", "%", "%25").Replace(path)+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)")
	if err != nil {
		return nil, err
	}
	// One writer at a time keeps compare-and-set simple.
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS progress (
		listener    TEXT    NOT NULL,
		book        TEXT    NOT NULL,
		revision    INTEGER NOT NULL,
		device      TEXT    NOT NULL,
		stopped     TEXT,
		interaction TEXT,
		updated_at  TEXT    NOT NULL,
		PRIMARY KEY (listener, book)
	) WITHOUT ROWID`); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("create progress table: %w", err)
	}
	return &Store{db: db, now: time.Now}, nil
}

// DB is the database handle, for the other tables of app.db. Sharing it keeps one writer at a time.
func (s *Store) DB() *sql.DB { return s.db }

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

type scanner interface{ Scan(...any) error }

func scan(row scanner, bookID string) (Progress, error) {
	var (
		p                    = Progress{BookID: bookID}
		stopped, interaction sql.NullString
		updated              string
	)
	if err := row.Scan(&p.Revision, &p.Device, &stopped, &interaction, &updated); err != nil {
		return Progress{}, err
	}
	for _, f := range []struct {
		src sql.NullString
		dst **Place
	}{{stopped, &p.Stopped}, {interaction, &p.Interaction}} {
		if f.src.Valid {
			var pl Place
			if err := json.Unmarshal([]byte(f.src.String), &pl); err != nil {
				return Progress{}, fmt.Errorf("stored place: %w", err)
			}
			*f.dst = &pl
		}
	}
	t, err := time.Parse(time.RFC3339Nano, updated)
	if err != nil {
		return Progress{}, err
	}
	p.UpdatedAt = t
	return p, nil
}

// timeLayout has a fixed width, so sorting the stored text sorts by time.
const timeLayout = "2006-01-02T15:04:05.000000000Z"

const columns = "revision, device, stopped, interaction, updated_at"

// Get returns the Listener's Progress for a Book, or ErrNotFound.
func (s *Store) Get(ctx context.Context, listener, bookID string) (Progress, error) {
	p, err := scan(s.db.QueryRowContext(ctx, "SELECT "+columns+" FROM progress WHERE listener=? AND book=?", listener, bookID), bookID)
	if errors.Is(err, sql.ErrNoRows) {
		return Progress{}, ErrNotFound
	}
	return p, err
}

// List returns all of a Listener's Progress, most recently saved first.
func (s *Store) List(ctx context.Context, listener string) ([]Progress, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT book, "+columns+" FROM progress WHERE listener=? ORDER BY updated_at DESC LIMIT 500", listener)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Progress{}
	for rows.Next() {
		var book string
		p, err := scan(&prefixed{rows: rows, book: &book}, "")
		if err != nil {
			return nil, err
		}
		p.BookID = book
		out = append(out, p)
	}
	return out, rows.Err()
}

// prefixed lets scan read a row whose first column is the book id.
type prefixed struct {
	rows *sql.Rows
	book *string
}

func (p *prefixed) Scan(dest ...any) error { return p.rows.Scan(append([]any{p.book}, dest...)...) }

// Put stores a save if its revision matches the stored one, and returns the new Progress. A stale
// revision returns *ConflictError and stores nothing.
func (s *Store) Put(ctx context.Context, listener, bookID string, in Save) (Progress, error) {
	if !ValidID(bookID) {
		return Progress{}, fmt.Errorf("%w: book id", ErrInvalid)
	}
	if err := in.Validate(); err != nil {
		return Progress{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Progress{}, err
	}
	defer func() { _ = tx.Rollback() }()

	cur, err := scan(tx.QueryRowContext(ctx, "SELECT "+columns+" FROM progress WHERE listener=? AND book=?", listener, bookID), bookID)
	exists := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return Progress{}, err
	}
	if (exists && cur.Revision != in.Revision) || (!exists && in.Revision != 0) {
		if !exists {
			// The client believes in a revision the server does not have (for example after a reset).
			return Progress{}, &ConflictError{Current: Progress{BookID: bookID}}
		}
		return Progress{}, &ConflictError{Current: cur}
	}

	next := Progress{BookID: bookID, Revision: in.Revision + 1, Device: in.Device, Stopped: cur.Stopped, Interaction: cur.Interaction, UpdatedAt: s.now().UTC()}
	if in.Stopped != nil {
		next.Stopped = in.Stopped
	}
	if in.Interaction != nil {
		next.Interaction = in.Interaction
	}
	enc := func(p *Place) (any, error) {
		if p == nil {
			return nil, nil
		}
		b, err := json.Marshal(p)
		return string(b), err
	}
	st, err := enc(next.Stopped)
	if err != nil {
		return Progress{}, err
	}
	ia, err := enc(next.Interaction)
	if err != nil {
		return Progress{}, err
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO progress (listener, book, revision, device, stopped, interaction, updated_at) VALUES (?,?,?,?,?,?,?)
		 ON CONFLICT(listener, book) DO UPDATE SET revision=excluded.revision, device=excluded.device,
		   stopped=excluded.stopped, interaction=excluded.interaction, updated_at=excluded.updated_at`,
		listener, bookID, next.Revision, next.Device, st, ia, next.UpdatedAt.Format(timeLayout)); err != nil {
		return Progress{}, err
	}
	if err := tx.Commit(); err != nil {
		return Progress{}, err
	}
	return next, nil
}
