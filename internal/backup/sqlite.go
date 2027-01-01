package backup

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/studiodb"
)

type dbTable struct {
	name     string
	idCol    string
	orderBy  string
	cols     []string
	optional bool // added in later schema migrations; skipped when absent in older backup DBs
}

// studioTables lists all Book tables in foreign-key insertion order.
var studioTables = []dbTable{
	{
		name: "books", idCol: "id", orderBy: "id",
		cols: []string{
			"id", "title", "author", "language", "source_format", "source_file_name",
			"cover", "contributors_json", "credits", "voice", "speed", "voice_name",
			"series", "series_index", "allow_english", "created_at", "updated_at",
		},
	},
	{
		name: "chapters", idCol: "book_id", orderBy: "book_id, id",
		cols: []string{
			"book_id", "id", "ord", "title", "excluded", "text_only", "opening_pages",
			"kind", "edited", "paragraph_count", "character_count", "long_paragraph_count", "text_hash",
		},
	},
	{
		name: "chapter_contents", idCol: "book_id", orderBy: "book_id, chapter_id",
		cols: []string{"book_id", "chapter_id", "content_json"},
	},
	{
		name: "chapter_history", idCol: "book_id", orderBy: "book_id, chapter_id, version_num",
		cols: []string{"book_id", "chapter_id", "version_num", "created_at", "title", "content_json"},
	},
	{
		name: "chapter_edit_sessions", idCol: "book_id", orderBy: "book_id, chapter_id",
		cols: []string{"book_id", "chapter_id", "last_changed_at"},
	},
	{
		name: "undo_snapshots", idCol: "book_id", orderBy: "book_id, kind",
		cols: []string{"book_id", "kind", "payload_json"},
	},
	{
		name: "narration_records", idCol: "book_id", orderBy: "book_id, chapter_id",
		cols: []string{"book_id", "chapter_id", "voice", "language", "speed", "text_hash", "created_at"},
	},
	{
		name: "narration_parts", idCol: "book_id", orderBy: "book_id, chapter_id, part_index",
		cols: []string{
			"book_id", "chapter_id", "part_index", "file", "duration_seconds",
			"first_sentence", "last_sentence", "size", "timing_json",
		},
	},
	{
		name: "book_dictionary", idCol: "book_id", orderBy: "book_id, word",
		cols:     []string{"book_id", "word", "created_at"},
		optional: true,
	},
}

type dbBookRow struct {
	id    string
	title string
	cover string
}

func openReadOnlyDB(dbPath string) (*sql.DB, error) {
	target := dbPath
	if walInfo, err := os.Lstat(dbPath + "-wal"); os.IsNotExist(err) || (err == nil && walInfo.Size() == 0) {
		target = "file:" + strings.NewReplacer("?", "%3f", "#", "%23", "%", "%25").Replace(dbPath) + "?immutable=1"
	}
	return studiodb.OpenReadOnly(target)
}

func verifyDBIntegrity(ctx context.Context, db *sql.DB) error {
	var result string
	if err := db.QueryRowContext(ctx, `PRAGMA integrity_check`).Scan(&result); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("%w: integrity check failed (%v)", errDamagedFile, err)
	}
	if result != "ok" {
		return fmt.Errorf("%w: integrity check reported %q", errDamagedFile, result)
	}
	for _, tbl := range studioTables {
		if tbl.optional {
			continue
		}
		var name string
		err := db.QueryRowContext(ctx, `SELECT name FROM sqlite_master WHERE type='table' AND name=?`, tbl.name).Scan(&name)
		if err != nil {
			return fmt.Errorf("%w: missing table %s", errDamagedFile, tbl.name)
		}
	}
	fkRows, err := db.QueryContext(ctx, `PRAGMA foreign_key_check`)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("%w: foreign key check failed (%v)", errDamagedFile, err)
	}
	defer fkRows.Close()
	if fkRows.Next() {
		var tbl, parent string
		var rowid, fkid sql.NullInt64
		_ = fkRows.Scan(&tbl, &rowid, &parent, &fkid)
		return fmt.Errorf("%w: foreign key violation in table %s", errDamagedFile, tbl)
	}
	if err := fkRows.Err(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("%w: foreign key check failed (%v)", errDamagedFile, err)
	}
	return nil
}

func listDBBooks(ctx context.Context, db *sql.DB) ([]dbBookRow, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, title, cover FROM books ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []dbBookRow
	for rows.Next() {
		var r dbBookRow
		if err := rows.Scan(&r.id, &r.title, &r.cover); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func validateDBBook(ctx context.Context, db *sql.DB, row dbBookRow) error {
	if !book.ValidID(row.id) {
		return fmt.Errorf("bad Book id %q in studio.db", row.id)
	}
	if row.cover != "" && !book.ValidCoverName(row.cover) {
		return fmt.Errorf("Book %s has refused cover name %q", row.id, row.cover)
	}
	rows, err := db.QueryContext(ctx, `SELECT id FROM chapters WHERE book_id = ?`, row.id)
	if err != nil {
		return err
	}
	for rows.Next() {
		var cid string
		if err := rows.Scan(&cid); err != nil {
			_ = rows.Close()
			return err
		}
		if !book.ValidID(cid) {
			_ = rows.Close()
			return fmt.Errorf("Book %s has bad Chapter id %q", row.id, cid)
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	_ = rows.Close()

	prows, err := db.QueryContext(ctx, `SELECT chapter_id, file FROM narration_parts WHERE book_id = ?`, row.id)
	if err != nil {
		return err
	}
	for prows.Next() {
		var cid, file string
		if err := prows.Scan(&cid, &file); err != nil {
			_ = prows.Close()
			return err
		}
		if !book.ValidID(cid) {
			_ = prows.Close()
			return fmt.Errorf("Book %s has bad Chapter id %q in narration_parts", row.id, cid)
		}
		rest, ok := strings.CutPrefix(file, cid+"-")
		num, isM4A := strings.CutSuffix(rest, ".m4a")
		if !ok || !isM4A || num == "" || strings.Trim(num, "0123456789") != "" {
			_ = prows.Close()
			return fmt.Errorf("Book %s has refused audio part filename %q", row.id, file)
		}
	}
	if err := prows.Err(); err != nil {
		_ = prows.Close()
		return err
	}
	_ = prows.Close()

	urows, err := db.QueryContext(ctx, `SELECT kind, payload_json FROM undo_snapshots WHERE book_id = ?`, row.id)
	if err != nil {
		return err
	}
	defer urows.Close()
	for urows.Next() {
		var kind, payload string
		if err := urows.Scan(&kind, &payload); err != nil {
			return err
		}
		if err := validateUndoPayload(kind, payload); err != nil {
			return fmt.Errorf("Book %s undo snapshot %q is refused: %w", row.id, kind, err)
		}
	}
	return urows.Err()
}

func validateUndoPayload(kind, payload string) error {
	switch kind {
	case "bulk_split":
		var snap struct {
			Entries []struct {
				Chapter string   `json:"chapter"`
				Created []string `json:"created"`
			} `json:"entries"`
		}
		if json.Unmarshal([]byte(payload), &snap) == nil {
			for _, e := range snap.Entries {
				if !book.ValidID(e.Chapter) {
					return errors.New("bad chapter id")
				}
				for _, c := range e.Created {
					if !book.ValidID(c) {
						return errors.New("bad created chapter id")
					}
				}
			}
		}
	case "reflow":
		var snap struct {
			Entries []struct {
				Chapter string `json:"chapter"`
			} `json:"entries"`
		}
		if json.Unmarshal([]byte(payload), &snap) == nil {
			for _, e := range snap.Entries {
				if !book.ValidID(e.Chapter) {
					return errors.New("bad chapter id")
				}
			}
		}
	case "cursor_split":
		var snap struct {
			Undo struct {
				Chapter string `json:"chapter"`
				Created string `json:"created"`
			} `json:"undo"`
		}
		if json.Unmarshal([]byte(payload), &snap) == nil {
			if !book.ValidID(snap.Undo.Chapter) || !book.ValidID(snap.Undo.Created) {
				return errors.New("bad chapter id")
			}
		}
	}
	return nil
}

// bookDBDigest returns a deterministic SHA-256 over all rows of Book bookID across all Book tables.
// Returns ("", nil) when the Book does not exist in books.
func bookDBDigest(ctx context.Context, db *sql.DB, bookID string) (string, error) {
	return hashBookDB(ctx, db, bookID, nil)
}

// archiveTargetDigest returns the digest expected in the target (current-schema) studio.db after
// restoring bookID from archiveDB. For current-schema archives it returns fallback unchanged; for
// legacy archives missing newly added defaulted columns it computes the target digest using the
// migration defaults so crash-recovery journalCommitted matches after replaceBooksTx.
func archiveTargetDigest(ctx context.Context, archiveDB *sql.DB, bookID, fallback string) (string, error) {
	if archiveDB == nil {
		return fallback, nil
	}
	cols, err := presentTableCols(ctx, archiveDB, studioTables[0])
	if err != nil {
		return "", err
	}
	if len(cols) == len(studioTables[0].cols) {
		return fallback, nil
	}
	defaults := map[string]any{
		"series":        "",
		"series_index":  float64(0),
		"allow_english": int64(1),
	}
	return hashBookDB(ctx, archiveDB, bookID, defaults)
}

func hashBookDB(ctx context.Context, db *sql.DB, bookID string, bookColDefaults map[string]any) (string, error) {
	var one int
	err := db.QueryRowContext(ctx, `SELECT 1 FROM books WHERE id = ?`, bookID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	h := sha256.New()
	for _, tbl := range studioTables {
		var defs map[string]any
		if tbl.name == "books" {
			defs = bookColDefaults
		}
		if err := hashTableRows(ctx, h, db, tbl, bookID, defs); err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func presentTableCols(ctx context.Context, db *sql.DB, tbl dbTable) ([]string, error) {
	rows, err := db.QueryContext(ctx, fmt.Sprintf("PRAGMA table_info(%s)", tbl.name))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	have := make(map[string]bool, len(tbl.cols))
	for rows.Next() {
		var (
			cid        int
			name, typ  string
			notNull    int
			dfltValue  sql.NullString
			primaryKey int
		)
		if err := rows.Scan(&cid, &name, &typ, &notNull, &dfltValue, &primaryKey); err != nil {
			return nil, err
		}
		have[name] = true
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	cols := make([]string, 0, len(tbl.cols))
	for _, c := range tbl.cols {
		if have[c] {
			cols = append(cols, c)
		}
	}
	if len(cols) == 0 {
		return nil, fmt.Errorf("%w: table %s has no expected columns", errDamagedFile, tbl.name)
	}
	return cols, nil
}

func tableExists(ctx context.Context, db *sql.DB, name string) (bool, error) {
	var found string
	err := db.QueryRowContext(ctx, `SELECT name FROM sqlite_master WHERE type='table' AND name=?`, name).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func hashTableRows(ctx context.Context, h hash.Hash, db *sql.DB, tbl dbTable, bookID string, colDefaults map[string]any) error {
	if tbl.optional {
		ok, err := tableExists(ctx, db, tbl.name)
		if err != nil {
			return err
		}
		if !ok {
			return nil
		}
	}
	present, err := presentTableCols(ctx, db, tbl)
	if err != nil {
		return err
	}
	presentIdx := make(map[string]int, len(present))
	for i, c := range present {
		presentIdx[c] = i
	}
	query := fmt.Sprintf("SELECT %s FROM %s WHERE %s = ? ORDER BY %s",
		strings.Join(present, ", "), tbl.name, tbl.idCol, tbl.orderBy)
	rows, err := db.QueryContext(ctx, query, bookID)
	if err != nil {
		return err
	}
	defer rows.Close()
	// For optional tables, emit the table header only when rows exist so older DBs without
	// the table hash identically to upgraded DBs where the table is empty.
	wroteHeader := false
	if !tbl.optional {
		writeFramed(h, "T:"+tbl.name)
		wroteHeader = true
	}
	vals := make([]any, len(present))
	ptrs := make([]any, len(present))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	for rows.Next() {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := rows.Scan(ptrs...); err != nil {
			return err
		}
		if !wroteHeader {
			writeFramed(h, "T:"+tbl.name)
			wroteHeader = true
		}
		if len(colDefaults) > 0 {
			for _, col := range tbl.cols {
				if idx, ok := presentIdx[col]; ok {
					writeValue(h, vals[idx])
				} else if def, hasDef := colDefaults[col]; hasDef {
					writeValue(h, def)
				}
			}
		} else {
			for _, v := range vals {
				writeValue(h, v)
			}
		}
		_, _ = io.WriteString(h, "\n")
	}
	return rows.Err()
}

func writeFramed(h hash.Hash, s string) {
	_, _ = io.WriteString(h, strconv.Itoa(len(s)))
	_, _ = io.WriteString(h, ":")
	_, _ = io.WriteString(h, s)
	_, _ = io.WriteString(h, "\x00")
}

func writeValue(h hash.Hash, v any) {
	switch x := v.(type) {
	case nil:
		writeFramed(h, "N")
	case int64:
		writeFramed(h, "I"+strconv.FormatInt(x, 10))
	case float64:
		writeFramed(h, "F"+strconv.FormatFloat(x, 'g', -1, 64))
	case string:
		writeFramed(h, "S"+x)
	case []byte:
		writeFramed(h, "B"+string(x))
	default:
		writeFramed(h, fmt.Sprintf("?%v", x))
	}
}

func removeSQLiteSidecars(dbPath string) {
	_ = os.Remove(dbPath + "-wal")
	_ = os.Remove(dbPath + "-shm")
}

// vacuumDBInto creates a self-contained, WAL-free SQLite copy of srcDB at dstPath.
func vacuumDBInto(ctx context.Context, srcDB *sql.DB, dstPath string) error {
	escaped := strings.ReplaceAll(dstPath, "'", "''")
	if _, err := srcDB.ExecContext(ctx, fmt.Sprintf("VACUUM INTO '%s'", escaped)); err != nil {
		return fmt.Errorf("vacuum studio.db: %w", err)
	}
	// Convert to DELETE journal mode so the archive copy opens standalone without creating sidecars.
	dstDB, err := sql.Open("sqlite", "file:"+strings.NewReplacer("?", "%3f", "#", "%23", "%", "%25").Replace(dstPath))
	if err != nil {
		return err
	}
	_, jerr := dstDB.ExecContext(ctx, `PRAGMA journal_mode=DELETE`)
	cerr := dstDB.Close()
	removeSQLiteSidecars(dstPath)
	if jerr != nil {
		return fmt.Errorf("finalize studio.db snapshot: %w", jerr)
	}
	return cerr
}

// copyFilteredDB creates a fresh SQLite database at dstPath containing only the specified bookIDs.
func copyFilteredDB(ctx context.Context, srcDB *sql.DB, dstPath string, bookIDs []string) error {
	dstDB, err := studiodb.Open(dstPath)
	if err != nil {
		return err
	}
	tx, err := dstDB.BeginTx(ctx, nil)
	if err != nil {
		_ = dstDB.Close()
		return err
	}
	for _, id := range bookIDs {
		if err := copyBookRowsTx(ctx, tx, srcDB, id); err != nil {
			_ = tx.Rollback()
			_ = dstDB.Close()
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		_ = dstDB.Close()
		return err
	}
	_, jerr := dstDB.ExecContext(ctx, `PRAGMA journal_mode=DELETE`)
	cerr := dstDB.Close()
	removeSQLiteSidecars(dstPath)
	if jerr != nil {
		return fmt.Errorf("finalize filtered studio.db: %w", jerr)
	}
	return cerr
}

func copyBookRowsTx(ctx context.Context, dstTx *sql.Tx, srcDB *sql.DB, bookID string) error {
	for _, tbl := range studioTables {
		if err := copyTableRowsTx(ctx, dstTx, srcDB, tbl, bookID); err != nil {
			return fmt.Errorf("copy %s for Book %s: %w", tbl.name, bookID, err)
		}
	}
	return nil
}

func copyTableRowsTx(ctx context.Context, dstTx *sql.Tx, srcDB *sql.DB, tbl dbTable, bookID string) error {
	if tbl.optional {
		ok, err := tableExists(ctx, srcDB, tbl.name)
		if err != nil {
			return err
		}
		if !ok {
			return nil
		}
	}
	cols, err := presentTableCols(ctx, srcDB, tbl)
	if err != nil {
		return err
	}
	colList := strings.Join(cols, ", ")
	selectSQL := fmt.Sprintf("SELECT %s FROM %s WHERE %s = ? ORDER BY %s", colList, tbl.name, tbl.idCol, tbl.orderBy)
	rows, err := srcDB.QueryContext(ctx, selectSQL, bookID)
	if err != nil {
		return err
	}
	defer rows.Close()

	placeholders := strings.TrimSuffix(strings.Repeat("?, ", len(cols)), ", ")
	insertSQL := fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s)", tbl.name, colList, placeholders)
	var stmt *sql.Stmt
	defer func() {
		if stmt != nil {
			_ = stmt.Close()
		}
	}()

	vals := make([]any, len(cols))
	ptrs := make([]any, len(cols))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	for rows.Next() {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := rows.Scan(ptrs...); err != nil {
			return err
		}
		if stmt == nil {
			stmt, err = dstTx.PrepareContext(ctx, insertSQL)
			if err != nil {
				return err
			}
		}
		if _, err := stmt.ExecContext(ctx, vals...); err != nil {
			return err
		}
	}
	return rows.Err()
}

// replaceBooksTx atomically replaces the given Books in dstDB with their rows from srcDB.
func replaceBooksTx(ctx context.Context, dstDB, srcDB *sql.DB, bookIDs []string) error {
	tx, err := dstDB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, id := range bookIDs {
		if _, err := tx.ExecContext(ctx, `DELETE FROM books WHERE id = ?`, id); err != nil {
			return fmt.Errorf("delete Book %s: %w", id, err)
		}
		if err := copyBookRowsTx(ctx, tx, srcDB, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}
