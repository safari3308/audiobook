// Package bookmark keeps the words each Listener has marked in each Book (spec 035). A Bookmark is known by its
// content: Chapter, Sentence, start and words, so sending it again, or making it on two devices, keeps one.
// The words are text of a Book and are never logged.
package bookmark

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/safari3308/audiobook/internal/progress"
)

const (
	// MaxPerBook is how many Bookmarks one Listener may have in one Book.
	MaxPerBook = 500
	// MaxChanges is how many additions and removals one request may hold.
	MaxChanges = 50
	// maxWords is how many code points of the selected words are kept.
	maxWords    = 200
	maxPosition = 1_000_000
)

// ErrInvalid means the request failed validation. It never carries what was sent.
var ErrInvalid = errors.New("invalid bookmark")

var sentencePat = regexp.MustCompile(`^[0-9a-zA-Z_-]{1,64}$`)

// Key is what makes a Bookmark the one it is. Start counts code points in the Sentence (ADR-0009).
type Key struct {
	ChapterID  string `json:"chapterId"`
	SentenceID string `json:"sentenceId"`
	Start      int    `json:"start"`
	Text       string `json:"text"`
}

// Bookmark is one Listener's mark in a Book. SentenceIndex is where the Sentence stood in the order of the text.
type Bookmark struct {
	Key
	SentenceIndex int       `json:"sentenceIndex"`
	CreatedAt     time.Time `json:"createdAt"`
}

// Changes is what a device sends.
type Changes struct {
	Add    []Bookmark `json:"add"`
	Remove []Key      `json:"remove"`
}

func (k Key) validate() error {
	switch {
	case !progress.ValidID(k.ChapterID):
		return fmt.Errorf("%w: chapter id", ErrInvalid)
	case !sentencePat.MatchString(k.SentenceID):
		return fmt.Errorf("%w: sentence id", ErrInvalid)
	case k.Start < 0 || k.Start > maxPosition:
		return fmt.Errorf("%w: start", ErrInvalid)
	case !utf8.ValidString(k.Text) || strings.TrimSpace(k.Text) == "" || utf8.RuneCountInString(k.Text) > maxWords:
		return fmt.Errorf("%w: text", ErrInvalid)
	}
	return nil
}

// Validate checks the changes before they are stored. A Bookmark both added and removed is refused.
func (c Changes) Validate() error {
	if len(c.Add)+len(c.Remove) > MaxChanges {
		return fmt.Errorf("%w: too many changes", ErrInvalid)
	}
	removed := make(map[Key]bool, len(c.Remove))
	for _, k := range c.Remove {
		if err := k.validate(); err != nil {
			return err
		}
		removed[k] = true
	}
	for _, b := range c.Add {
		if err := b.validate(); err != nil {
			return err
		}
		if b.SentenceIndex < 0 || b.SentenceIndex > maxPosition {
			return fmt.Errorf("%w: sentence index", ErrInvalid)
		}
		if removed[b.Key] {
			return fmt.Errorf("%w: added and removed", ErrInvalid)
		}
	}
	return nil
}

// Store is the Bookmark table of app.db.
type Store struct {
	db  *sql.DB
	now func() time.Time
}

// NewStore creates the table in db when it is not there yet. A Hosting that predates it ignores it. A nil now
// is time.Now.
func NewStore(db *sql.DB, now func() time.Time) (*Store, error) {
	if now == nil {
		now = time.Now
	}
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS bookmarks (
		listener       TEXT    NOT NULL,
		book           TEXT    NOT NULL,
		chapter        TEXT    NOT NULL,
		sentence       TEXT    NOT NULL,
		start          INTEGER NOT NULL,
		words          TEXT    NOT NULL,
		sentence_index INTEGER NOT NULL,
		created_at     INTEGER NOT NULL,
		PRIMARY KEY (listener, book, chapter, sentence, start, words)
	) WITHOUT ROWID`); err != nil {
		return nil, fmt.Errorf("create bookmark table: %w", err)
	}
	return &Store{db: db, now: now}, nil
}

type querier interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func list(ctx context.Context, q querier, listener, book string) ([]Bookmark, error) {
	rows, err := q.QueryContext(ctx, `SELECT chapter, sentence, start, words, sentence_index, created_at FROM bookmarks
		WHERE listener=? AND book=? ORDER BY created_at, chapter, sentence_index, start`, listener, book)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Bookmark{}
	for rows.Next() {
		var (
			b       Bookmark
			created int64
		)
		if err := rows.Scan(&b.ChapterID, &b.SentenceID, &b.Start, &b.Text, &b.SentenceIndex, &created); err != nil {
			return nil, err
		}
		b.CreatedAt = time.UnixMilli(created).UTC()
		out = append(out, b)
	}
	return out, rows.Err()
}

// List returns the Listener's Bookmarks of a Book, the oldest first.
func (s *Store) List(ctx context.Context, listener, book string) ([]Bookmark, error) {
	if !progress.ValidID(book) {
		return nil, fmt.Errorf("%w: book id", ErrInvalid)
	}
	return list(ctx, s.db, listener, book)
}

const match = "listener=? AND book=? AND chapter=? AND sentence=? AND start=? AND words=?"

// Apply stores the changes of one Listener in one transaction, removals first, and returns the whole list after
// them, with the additions refused because the Book has MaxPerBook. Adding what exists keeps the earlier time,
// removing what is gone is no error, and a time in the future becomes now.
func (s *Store) Apply(ctx context.Context, listener, book string, in Changes) ([]Bookmark, []Key, error) {
	if !progress.ValidID(book) {
		return nil, nil, fmt.Errorf("%w: book id", ErrInvalid)
	}
	if err := in.Validate(); err != nil {
		return nil, nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = tx.Rollback() }()

	of := func(k Key) []any { return []any{listener, book, k.ChapterID, k.SentenceID, k.Start, k.Text} }
	for _, k := range in.Remove {
		if _, err := tx.ExecContext(ctx, "DELETE FROM bookmarks WHERE "+match, of(k)...); err != nil {
			return nil, nil, err
		}
	}
	var count int
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM bookmarks WHERE listener=? AND book=?", listener, book).Scan(&count); err != nil {
		return nil, nil, err
	}
	refused := []Key{}
	for _, b := range in.Add {
		now := s.now()
		created := b.CreatedAt
		if created.IsZero() || created.After(now) {
			created = now
		}
		res, err := tx.ExecContext(ctx, "UPDATE bookmarks SET created_at=MIN(created_at, ?) WHERE "+match,
			append([]any{created.UnixMilli()}, of(b.Key)...)...)
		if err != nil {
			return nil, nil, err
		}
		if n, err := res.RowsAffected(); err != nil {
			return nil, nil, err
		} else if n > 0 {
			continue
		}
		if count >= MaxPerBook {
			refused = append(refused, b.Key)
			continue
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO bookmarks (listener, book, chapter, sentence, start, words, sentence_index, created_at) VALUES (?,?,?,?,?,?,?,?)`,
			append(of(b.Key), b.SentenceIndex, created.UnixMilli())...); err != nil {
			return nil, nil, err
		}
		count++
	}
	all, err := list(ctx, tx, listener, book)
	if err != nil {
		return nil, nil, err
	}
	return all, refused, tx.Commit()
}
