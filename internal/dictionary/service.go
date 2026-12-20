package dictionary

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite" // pure Go driver
)

const (
	foundTTL    = 30 * 24 * time.Hour
	notFoundTTL = 24 * time.Hour
	maxBody     = 1 << 20
	userAgent   = "audiobook-dictionary/1"
)

// Service answers lookups from the cache or from the public sources.
type Service struct {
	db *sql.DB
	// Base URLs of the sources; the word is escaped into the path. Replaced in tests only.
	enBase, viBase string
	client         *http.Client
	now            func() time.Time

	lastPrune time.Time

	mu       sync.Mutex
	inflight map[string]*call
	// Token bucket for upstream calls.
	tokens float64
	last   time.Time
	rate   float64
	burst  float64
}

type call struct {
	done  chan struct{}
	entry Entry
	err   error
}

// Open opens (creating it if needed) the cache at path.
func Open(path string) (*Service, error) {
	// "?" and "#" in a path would otherwise be read as part of the connection string.
	file := strings.NewReplacer("?", "%3f", "#", "%23", "%", "%25").Replace(path)
	db, err := sql.Open("sqlite", "file:"+file+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS dictionary (
		lang TEXT NOT NULL, word TEXT NOT NULL, found INTEGER NOT NULL, body TEXT NOT NULL, fetched_at INTEGER NOT NULL,
		PRIMARY KEY (lang, word)) WITHOUT ROWID`); err != nil {
		db.Close()
		return nil, err
	}
	s := &Service{
		db:       db,
		enBase:   "https://api.dictionaryapi.dev/api/v2/entries/en/",
		viBase:   "https://en.wiktionary.org/api/rest_v1/page/definition/",
		now:      time.Now,
		inflight: map[string]*call{},
		rate:     5, burst: 10, tokens: 10,
	}
	s.client = &http.Client{
		Timeout: 8 * time.Second,
		// A source that redirects is not followed: the hosts are fixed.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return s, nil
}

// Close releases the database.
func (s *Service) Close() error { return s.db.Close() }

// Lookup returns the entry for word in lang. ErrNotFound, ErrInvalid, ErrBusy and ErrUnavailable say why not.
func (s *Service) Lookup(ctx context.Context, lang, word string) (Entry, error) {
	w, err := Normalize(lang, word)
	if err != nil {
		return Entry{}, err
	}
	cached, found, fresh, ok := s.cached(ctx, lang, w)
	if ok && fresh {
		return answer(cached, found)
	}

	key := lang + "\x00" + w
	s.mu.Lock()
	if c, running := s.inflight[key]; running {
		s.mu.Unlock()
		select {
		case <-c.done:
			return s.settle(c.entry, c.err, cached, found, ok)
		case <-ctx.Done():
			return Entry{}, ctx.Err()
		}
	}
	c := &call{done: make(chan struct{})}
	s.inflight[key] = c
	s.mu.Unlock()

	// The shared call must not die with the first caller's request. Whatever happens, waiters are released.
	func() {
		defer func() {
			if r := recover(); r != nil {
				c.entry, c.err = Entry{}, ErrUnavailable
			}
			s.mu.Lock()
			delete(s.inflight, key)
			s.mu.Unlock()
			close(c.done)
		}()
		s.prune(ctx)
		c.entry, c.err = s.fetch(context.WithoutCancel(ctx), lang, w)
	}()
	return s.settle(c.entry, c.err, cached, found, ok)
}

// settle turns an upstream result into an answer, falling back to a stale cache entry on failure.
// An expired "no definition" is not served as an answer: the source may simply have been added to since.
func (s *Service) settle(e Entry, err error, cached Entry, found, ok bool) (Entry, error) {
	if (errors.Is(err, ErrUnavailable) || errors.Is(err, ErrBusy)) && ok && found {
		cached.Stale = true
		return cached, nil
	}
	return e, err
}

const maxRows = 100000

// prune removes expired rows, and the oldest ones beyond maxRows, at most once an hour.
func (s *Service) prune(ctx context.Context) {
	s.mu.Lock()
	now := s.now()
	due := now.Sub(s.lastPrune) > time.Hour
	if due {
		s.lastPrune = now
	}
	s.mu.Unlock()
	if !due {
		return
	}
	_, _ = s.db.ExecContext(ctx, `DELETE FROM dictionary WHERE (found=1 AND fetched_at < ?) OR (found=0 AND fetched_at < ?)`,
		now.Add(-foundTTL).Unix(), now.Add(-notFoundTTL).Unix())
	_, _ = s.db.ExecContext(ctx, `DELETE FROM dictionary WHERE rowid IN (SELECT rowid FROM dictionary ORDER BY fetched_at ASC LIMIT max(0, (SELECT count(*) FROM dictionary) - ?))`, maxRows)
}

func answer(e Entry, found bool) (Entry, error) {
	if !found {
		return Entry{}, ErrNotFound
	}
	return e, nil
}

func (s *Service) cached(ctx context.Context, lang, word string) (e Entry, found, fresh, ok bool) {
	var body string
	var f int
	var at int64
	err := s.db.QueryRowContext(ctx, `SELECT found, body, fetched_at FROM dictionary WHERE lang=? AND word=?`, lang, word).Scan(&f, &body, &at)
	if err != nil {
		return Entry{}, false, false, false
	}
	found = f == 1
	if found && json.Unmarshal([]byte(body), &e) != nil {
		return Entry{}, false, false, false
	}
	ttl := notFoundTTL
	if found {
		ttl = foundTTL
	}
	return e, found, s.now().Sub(time.Unix(at, 0)) < ttl, true
}

func (s *Service) store(ctx context.Context, lang, word string, found bool, e Entry) {
	body := ""
	f := 0
	if found {
		b, err := json.Marshal(e)
		if err != nil {
			return
		}
		body, f = string(b), 1
	}
	_, _ = s.db.ExecContext(ctx, `INSERT INTO dictionary(lang, word, found, body, fetched_at) VALUES (?,?,?,?,?)
		ON CONFLICT(lang, word) DO UPDATE SET found=excluded.found, body=excluded.body, fetched_at=excluded.fetched_at`,
		lang, word, f, body, s.now().Unix())
}

// allow takes a token from the upstream budget.
func (s *Service) allow() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	if !s.last.IsZero() {
		s.tokens = min(s.burst, s.tokens+now.Sub(s.last).Seconds()*s.rate)
	}
	s.last = now
	if s.tokens < 1 {
		return false
	}
	s.tokens--
	return true
}

func (s *Service) fetch(ctx context.Context, lang, word string) (Entry, error) {
	if !s.allow() {
		return Entry{}, ErrBusy
	}
	base := s.enBase
	if lang == "vi" {
		base = s.viBase
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+url.PathEscape(word), nil)
	if err != nil {
		return Entry{}, ErrUnavailable
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		return Entry{}, ErrUnavailable
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		s.store(ctx, lang, word, false, Entry{})
		return Entry{}, ErrNotFound
	case resp.StatusCode != http.StatusOK:
		return Entry{}, ErrUnavailable
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil || len(body) > maxBody {
		return Entry{}, ErrUnavailable
	}
	var e Entry
	if lang == "vi" {
		e, err = parseWiktionary(word, lang, body)
	} else {
		e, err = parseFreeDictionary(word, body)
	}
	switch {
	case errors.Is(err, ErrNotFound):
		s.store(ctx, lang, word, false, Entry{})
		return Entry{}, ErrNotFound
	case err != nil:
		return Entry{}, fmt.Errorf("%w", err)
	}
	s.store(ctx, lang, word, true, e)
	return e, nil
}
