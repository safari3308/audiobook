// Package storagesettings persists Hosting Storage settings in app.db, validates and checks
// changes, imports legacy environment settings once, and manages the Library startup lifecycle (ADR-0015).
package storagesettings

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"
	"time"
)

var (
	// ErrNotFound reports that no Storage row with the given name exists.
	ErrNotFound = errors.New("storage not found")
	// ErrExists reports that a Storage with the given name or Main role already exists.
	ErrExists = errors.New("storage already exists")
	// ErrInvalid reports that Storage settings failed validation.
	ErrInvalid = errors.New("invalid storage settings")
	// ErrReadOnly reports that settings come from the environment until a master key is set.
	ErrReadOnly = errors.New("storage settings are read-only while configured by the environment without a master key")
	// ErrMasterKeyRequired reports that saving a Storage kind with secret fields requires a master key.
	ErrMasterKeyRequired = errors.New("a master key (AUDIOBOOK_MASTER_KEY or AUDIOBOOK_MASTER_KEY_FILE) is required for this storage kind")
)

const (
	metaEnvImported = "env_imported"
	metaLibraryID   = "library_id"
)

// Record is one Storage row stored in app.db. Secrets holds base64-encoded secretbox envelopes
// and is never serialized to JSON.
type Record struct {
	Name       string            `json:"name"`
	Label      string            `json:"label"`
	Kind       string            `json:"kind"`
	Fields     map[string]string `json:"fields"`
	Secrets    map[string]string `json:"-"`
	HasSecrets map[string]bool   `json:"hasSecrets,omitempty"`
	LimitBytes int64             `json:"limitBytes"`
	TakesAudio bool              `json:"takesAudio"`
	Main       bool              `json:"main"`
	Position   int               `json:"position"`
	UpdatedAt  time.Time         `json:"updatedAt"`
}

func (r Record) clone() Record {
	cp := r
	cp.Fields = maps.Clone(r.Fields)
	if cp.Fields == nil {
		cp.Fields = map[string]string{}
	}
	cp.Secrets = maps.Clone(r.Secrets)
	if cp.Secrets == nil {
		cp.Secrets = map[string]string{}
	}
	if len(r.Secrets) > 0 {
		cp.HasSecrets = make(map[string]bool, len(r.Secrets))
		for k := range r.Secrets {
			cp.HasSecrets[k] = true
		}
	} else {
		cp.HasSecrets = maps.Clone(r.HasSecrets)
	}
	return cp
}

// Store reads and writes the storages and storage_meta tables in app.db.
type Store struct {
	db  *sql.DB
	now func() time.Time
}

// NewStore creates the storages tables in db if they do not exist.
func NewStore(db *sql.DB) (*Store, error) {
	const schema = `
CREATE TABLE IF NOT EXISTS storages (
	name         TEXT    PRIMARY KEY,
	label        TEXT    NOT NULL,
	kind         TEXT    NOT NULL,
	fields_json  TEXT    NOT NULL DEFAULT '{}',
	secrets_json TEXT    NOT NULL DEFAULT '{}',
	limit_bytes  INTEGER NOT NULL DEFAULT 0,
	takes_audio  INTEGER NOT NULL DEFAULT 1,
	is_main      INTEGER NOT NULL DEFAULT 0,
	position     INTEGER NOT NULL DEFAULT 0,
	updated_at   TEXT    NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_storages_single_main ON storages(is_main) WHERE is_main = 1;
CREATE TABLE IF NOT EXISTS storage_meta (
	key   TEXT PRIMARY KEY,
	value TEXT NOT NULL
);`
	if _, err := db.Exec(schema); err != nil {
		return nil, fmt.Errorf("create storages schema: %w", err)
	}
	return &Store{db: db, now: time.Now}, nil
}

// List returns all saved Storage records ordered by position, then name.
func (s *Store) List(ctx context.Context) ([]Record, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT name, label, kind, fields_json, secrets_json, limit_bytes, takes_audio, is_main, position, updated_at
		FROM storages
		ORDER BY position ASC, name ASC`)
	if err != nil {
		return nil, fmt.Errorf("list storages: %w", err)
	}
	defer rows.Close()

	var out []Record
	for rows.Next() {
		rec, err := scanRecord(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate storages: %w", err)
	}
	return out, nil
}

// Get returns the saved Storage record with name, or ErrNotFound.
func (s *Store) Get(ctx context.Context, name string) (Record, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT name, label, kind, fields_json, secrets_json, limit_bytes, takes_audio, is_main, position, updated_at
		FROM storages
		WHERE name = ?`, name)
	rec, err := scanRecord(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Record{}, ErrNotFound
	}
	return rec, err
}

// Insert inserts a new Storage record.
func (s *Store) Insert(ctx context.Context, rec Record) error {
	if rec.UpdatedAt.IsZero() {
		rec.UpdatedAt = s.now().UTC()
	}
	return insertRecord(ctx, s.db, rec)
}

// Update replaces label, fields, secrets, limit, takes_audio, and updated_at of an existing Storage record.
func (s *Store) Update(ctx context.Context, rec Record) error {
	if rec.UpdatedAt.IsZero() {
		rec.UpdatedAt = s.now().UTC()
	}
	fieldsJSON, err := encodeMap(rec.Fields)
	if err != nil {
		return fmt.Errorf("encode fields: %w", err)
	}
	secretsJSON, err := encodeMap(rec.Secrets)
	if err != nil {
		return fmt.Errorf("encode secrets: %w", err)
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE storages
		SET label = ?, fields_json = ?, secrets_json = ?, limit_bytes = ?, takes_audio = ?, updated_at = ?
		WHERE name = ?`,
		rec.Label, fieldsJSON, secretsJSON, rec.LimitBytes, boolInt(rec.TakesAudio), rec.UpdatedAt.UTC().Format(time.RFC3339Nano), rec.Name)
	if err != nil {
		return fmt.Errorf("update storage %q: %w", rec.Name, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("update storage %q: %w", rec.Name, err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// Delete removes the Storage row with name.
func (s *Store) Delete(ctx context.Context, name string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM storages WHERE name = ?`, name)
	if err != nil {
		return fmt.Errorf("delete storage %q: %w", name, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("delete storage %q: %w", name, err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// EnvImported reports whether the one-time environment import already ran.
func (s *Store) EnvImported(ctx context.Context) (bool, error) {
	var v string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM storage_meta WHERE key = ?`, metaEnvImported).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read storage meta: %w", err)
	}
	return v == "1", nil
}

// LibraryID returns the persisted Library id from storage_meta, or empty when unknown.
func (s *Store) LibraryID(ctx context.Context) (string, error) {
	var v string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM storage_meta WHERE key = ?`, metaLibraryID).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read library id meta: %w", err)
	}
	return v, nil
}

// SetLibraryID persists the known Library id (or removes it when empty) in storage_meta.
func (s *Store) SetLibraryID(ctx context.Context, id string) error {
	if id == "" {
		_, err := s.db.ExecContext(ctx, `DELETE FROM storage_meta WHERE key = ?`, metaLibraryID)
		if err != nil {
			return fmt.Errorf("clear library id meta: %w", err)
		}
		return nil
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO storage_meta (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, metaLibraryID, id)
	if err != nil {
		return fmt.Errorf("save library id meta: %w", err)
	}
	return nil
}

// ImportEnv writes all records from the environment and marks the import complete in one transaction.
// It returns imported=false without changes if the import already ran or the storages table is non-empty.
func (s *Store) ImportEnv(ctx context.Context, records []Record) (imported bool, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("begin env import: %w", err)
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()
	var flag string
	err = tx.QueryRowContext(ctx, `SELECT value FROM storage_meta WHERE key = ?`, metaEnvImported).Scan(&flag)
	if err == nil && flag == "1" {
		return false, tx.Commit()
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, fmt.Errorf("check env import flag: %w", err)
	}
	var count int
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM storages`).Scan(&count); err != nil {
		return false, fmt.Errorf("count storages: %w", err)
	}
	if count > 0 {
		return false, tx.Commit()
	}
	now := s.now().UTC()
	for _, rec := range records {
		if rec.UpdatedAt.IsZero() {
			rec.UpdatedAt = now
		}
		if err = insertRecord(ctx, tx, rec); err != nil {
			return false, err
		}
	}
	if _, err = tx.ExecContext(ctx, `
		INSERT INTO storage_meta (key, value) VALUES (?, '1')
		ON CONFLICT(key) DO UPDATE SET value = '1'`, metaEnvImported); err != nil {
		return false, fmt.Errorf("record env import: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return false, fmt.Errorf("commit env import: %w", err)
	}
	return true, nil
}

type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func insertRecord(ctx context.Context, db execer, rec Record) error {
	fieldsJSON, err := encodeMap(rec.Fields)
	if err != nil {
		return fmt.Errorf("encode fields: %w", err)
	}
	secretsJSON, err := encodeMap(rec.Secrets)
	if err != nil {
		return fmt.Errorf("encode secrets: %w", err)
	}
	_, err = db.ExecContext(ctx, `
		INSERT INTO storages (name, label, kind, fields_json, secrets_json, limit_bytes, takes_audio, is_main, position, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		rec.Name, rec.Label, rec.Kind, fieldsJSON, secretsJSON, rec.LimitBytes,
		boolInt(rec.TakesAudio), boolInt(rec.Main), rec.Position, rec.UpdatedAt.UTC().Format(time.RFC3339Nano))
	if err != nil {
		if isUniqueConstraintErr(err) {
			return fmt.Errorf("%w: %v", ErrExists, err)
		}
		return fmt.Errorf("insert storage %q: %w", rec.Name, err)
	}
	return nil
}

func isUniqueConstraintErr(err error) bool {
	msg := err.Error()
	return strings.Contains(msg, "UNIQUE constraint failed") || strings.Contains(msg, "PRIMARY KEY constraint failed")
}

type scanner interface {
	Scan(dest ...any) error
}

func scanRecord(row scanner) (Record, error) {
	var (
		rec         Record
		fieldsJSON  string
		secretsJSON string
		takesAudio  int
		isMain      int
		updatedRaw  string
	)
	if err := row.Scan(&rec.Name, &rec.Label, &rec.Kind, &fieldsJSON, &secretsJSON, &rec.LimitBytes, &takesAudio, &isMain, &rec.Position, &updatedRaw); err != nil {
		return Record{}, err
	}
	var err error
	if rec.Fields, err = decodeMap(fieldsJSON); err != nil {
		return Record{}, fmt.Errorf("decode fields for storage %q: %w", rec.Name, err)
	}
	if rec.Secrets, err = decodeMap(secretsJSON); err != nil {
		return Record{}, fmt.Errorf("decode secrets for storage %q: %w", rec.Name, err)
	}
	rec.TakesAudio = takesAudio != 0
	rec.Main = isMain != 0
	rec.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updatedRaw)
	if len(rec.Secrets) > 0 {
		rec.HasSecrets = make(map[string]bool, len(rec.Secrets))
		for k := range rec.Secrets {
			rec.HasSecrets[k] = true
		}
	}
	return rec, nil
}

func encodeMap(m map[string]string) (string, error) {
	if len(m) == 0 {
		return "{}", nil
	}
	data, err := json.Marshal(m)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func decodeMap(raw string) (map[string]string, error) {
	if raw == "" || raw == "{}" {
		return map[string]string{}, nil
	}
	var out map[string]string
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, err
	}
	if out == nil {
		out = map[string]string{}
	}
	return out, nil
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
