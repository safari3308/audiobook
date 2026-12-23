package pairing

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode"
)

const (
	// TokenLifetime is how long a Studio Token lasts after its last use.
	TokenLifetime = 90 * 24 * time.Hour
	// useGranularity is how often the time of the last use is written at most.
	useGranularity = time.Hour
	tokenBytes     = 32
	maxName        = 80
)

// ErrUnknown means the token is not accepted: never issued, revoked or expired.
var ErrUnknown = errors.New("unknown studio token")

// Studio is one connected Studio, as the Admin sees it.
type Studio struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	CreatedAt  time.Time `json:"createdAt"`
	CreatedBy  string    `json:"createdBy"`
	LastUsedAt time.Time `json:"lastUsedAt"`
	ExpiresAt  time.Time `json:"expiresAt"`
	Expired    bool      `json:"expired"`
}

// Store keeps the Studio Tokens. Only the SHA-256 digest of a token is stored.
type Store struct {
	db   *sql.DB
	now  func() time.Time
	rand io.Reader
}

// NewStore creates the table in db when it is not there yet. A Hosting that predates it ignores it. A nil now
// is time.Now.
func NewStore(db *sql.DB, now func() time.Time) (*Store, error) {
	if now == nil {
		now = time.Now
	}
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS studio_tokens (
		id         TEXT    NOT NULL PRIMARY KEY,
		digest     BLOB    NOT NULL UNIQUE,
		name       TEXT    NOT NULL,
		created_at INTEGER NOT NULL,
		created_by TEXT    NOT NULL,
		used_at    INTEGER NOT NULL
	) WITHOUT ROWID`); err != nil {
		return nil, fmt.Errorf("create studio token table: %w", err)
	}
	return &Store{db: db, now: now, rand: rand.Reader}, nil
}

// CleanName makes the name a Studio sends fit to be shown: without control characters and not too long.
func CleanName(name string) string {
	name = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(name, "")))
	if runes := []rune(name); len(runes) > maxName {
		name = string(runes[:maxName])
	}
	if name == "" {
		return "Studio"
	}
	return name
}

// Issue creates a token for a Studio. It is returned only here.
func (s *Store) Issue(ctx context.Context, name, by string) (string, error) {
	b := make([]byte, tokenBytes+6)
	if _, err := io.ReadFull(s.rand, b); err != nil {
		return "", fmt.Errorf("random source: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(b[:tokenBytes])
	digest := sha256.Sum256([]byte(token))
	now := s.now().Unix()
	if _, err := s.db.ExecContext(ctx,
		"INSERT INTO studio_tokens (id, digest, name, created_at, created_by, used_at) VALUES (?,?,?,?,?,?)",
		hex.EncodeToString(b[tokenBytes:]), digest[:], CleanName(name), now, by, now); err != nil {
		return "", fmt.Errorf("save studio token: %w", err)
	}
	return token, nil
}

// Use accepts a token and notes that it was used. It returns when the token expires now.
func (s *Store) Use(ctx context.Context, token string) (time.Time, error) {
	digest := sha256.Sum256([]byte(token))
	var used int64
	err := s.db.QueryRowContext(ctx, "SELECT used_at FROM studio_tokens WHERE digest=?", digest[:]).Scan(&used)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, ErrUnknown
	}
	if err != nil {
		return time.Time{}, fmt.Errorf("check studio token: %w", err)
	}
	now, last := s.now(), time.Unix(used, 0)
	if !now.Before(last.Add(TokenLifetime)) {
		return time.Time{}, ErrUnknown
	}
	if now.Sub(last) >= useGranularity {
		if _, err := s.db.ExecContext(ctx, "UPDATE studio_tokens SET used_at=? WHERE digest=?", now.Unix(), digest[:]); err != nil {
			return time.Time{}, fmt.Errorf("note studio token use: %w", err)
		}
		last = now
	}
	return last.Add(TokenLifetime).UTC(), nil
}

// List returns the connected Studios, newest first.
func (s *Store) List(ctx context.Context) ([]Studio, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id, name, created_at, created_by, used_at FROM studio_tokens ORDER BY created_at DESC, id")
	if err != nil {
		return nil, fmt.Errorf("list studios: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out, now := []Studio{}, s.now()
	for rows.Next() {
		var st Studio
		var created, used int64
		if err := rows.Scan(&st.ID, &st.Name, &created, &st.CreatedBy, &used); err != nil {
			return nil, fmt.Errorf("list studios: %w", err)
		}
		st.CreatedAt, st.LastUsedAt = time.Unix(created, 0).UTC(), time.Unix(used, 0).UTC()
		st.ExpiresAt = st.LastUsedAt.Add(TokenLifetime)
		st.Expired = !now.Before(st.ExpiresAt)
		out = append(out, st)
	}
	return out, rows.Err()
}

// Revoke removes a Studio by its id and reports whether it was there.
func (s *Store) Revoke(ctx context.Context, id string) (bool, error) {
	return s.delete(ctx, "DELETE FROM studio_tokens WHERE id=?", id)
}

// RevokeToken removes the Studio that holds this token.
func (s *Store) RevokeToken(ctx context.Context, token string) (bool, error) {
	digest := sha256.Sum256([]byte(token))
	return s.delete(ctx, "DELETE FROM studio_tokens WHERE digest=?", digest[:])
}

func (s *Store) delete(ctx context.Context, query string, arg any) (bool, error) {
	res, err := s.db.ExecContext(ctx, query, arg)
	if err != nil {
		return false, fmt.Errorf("revoke studio: %w", err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}
