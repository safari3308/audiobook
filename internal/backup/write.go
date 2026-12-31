package backup

import (
	"archive/zip"
	"compress/flate"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/disk"
	"github.com/safari3308/audiobook/internal/studiodb"
)

// Options of a backup.
type Options struct {
	DataDir string
	// File is the Backup to write; it must not exist.
	File string
	// Books limits the Backup to these Book ids; empty means all.
	Books     []string
	WithCache bool
	Now       func() time.Time
	// written, set by tests, runs between writing the file and reading it again.
	written func(partial string)
}

// Result says what a backup wrote.
type Result struct {
	Titles []string
	// Bytes is the size of the file.
	Bytes int64
	// Warnings names what was left out.
	Warnings []string
	// Incomplete is true when a Book that was asked for is not in the file.
	Incomplete bool
}

// Write makes a version 2 Backup: it writes studio.db (via VACUUM INTO for full backups or a filtered SQLite
// copy for --book ID) and binary media files beside File, reads the result again and compares it, and only
// then gives it its name. After an error there is no file of that name.
func Write(ctx context.Context, o Options) (res Result, err error) {
	if o.Now == nil {
		o.Now = time.Now
	}
	booksDir := filepath.Join(o.DataDir, book.BooksDir)
	target, err := filepath.Abs(o.File)
	if err != nil {
		return res, err
	}
	for _, dir := range []string{booksDir, ReplacedDir(o.DataDir)} {
		if inside(dir, filepath.Dir(target)) {
			return res, fmt.Errorf("choose a place outside %s for the file", dir)
		}
	}
	if there, err := exists(target); err != nil {
		return res, err
	} else if there {
		return res, fmt.Errorf("%s exists already; a Backup never overwrites a file", target)
	}

	if err := checkLegacyBooks(booksDir, &res, len(o.Books) == 0); err != nil {
		return res, err
	}
	dbPath := filepath.Join(o.DataDir, dbName)
	dbInfo, err := os.Lstat(dbPath)
	if errors.Is(err, fs.ErrNotExist) {
		return res, fmt.Errorf("there is no Book to back up in %s", o.DataDir)
	}
	if err != nil {
		return res, err
	}
	if !dbInfo.Mode().IsRegular() {
		return res, fmt.Errorf("%q %w", dbPath, errLink)
	}
	srcDB, err := studiodb.Open(dbPath)
	if err != nil {
		return res, err
	}
	defer func() { _ = srcDB.Close() }()
	if err := verifyDBIntegrity(ctx, srcDB); err != nil {
		return res, err
	}
	allRows, err := listDBBooks(ctx, srcDB)
	if err != nil {
		return res, err
	}
	rows, err := chooseDBBooks(allRows, o.Books)
	if err != nil {
		return res, err
	}
	if len(rows) == 0 {
		return res, fmt.Errorf("there is no Book to back up in %s", o.DataDir)
	}

	partial, err := os.CreateTemp(filepath.Dir(target), ".audiobook-backup-*.partial") // created 0600
	if err != nil {
		return res, fmt.Errorf("create the file: %w", err)
	}
	defer func() {
		_ = partial.Close()
		_ = os.Remove(partial.Name()) // gone already after success
	}()

	tmpDir, err := os.MkdirTemp(filepath.Dir(target), ".audiobook-backup-db-*")
	if err != nil {
		return res, fmt.Errorf("create temp folder: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	st := readState(o.DataDir)
	m := manifest{Format: formatName, Version: formatVersion, BookFormat: book.FormatVersion, CreatedAt: o.Now().UTC()}
	zw := zip.NewWriter(partial)
	zw.RegisterCompressor(zip.Deflate, func(w io.Writer) (io.WriteCloser, error) { return flate.NewWriter(w, flate.BestSpeed) })
	total, count := int64(0), 0
	var backedUpIDs []string
	for _, row := range rows {
		entry, skipped, err := addBookV2(ctx, zw, srcDB, filepath.Join(booksDir, row.id), row, o.WithCache)
		if errors.Is(err, errDamaged) {
			res.Warnings = append(res.Warnings, fmt.Sprintf("LEFT OUT Book %s: %v", row.id, err))
			res.Incomplete = true
			continue
		}
		if err != nil {
			return res, fmt.Errorf("back up Book %s: %w", row.id, err)
		}
		for _, rel := range skipped {
			res.Warnings = append(res.Warnings, fmt.Sprintf("left out, not a file of a Book: %q", filepath.Join(booksDir, row.id, filepath.FromSlash(rel))))
		}
		for _, f := range entry.Files {
			total, count = total+f.Size, count+1
		}
		entry.History = history(entry.Digest, st.Books[row.id].History)
		m.Books = append(m.Books, entry)
		backedUpIDs = append(backedUpIDs, row.id)
		res.Titles = append(res.Titles, entry.Title)
	}
	if len(m.Books) == 0 {
		return res, fmt.Errorf("no Book could be backed up: %s", strings.Join(res.Warnings, "; "))
	}

	snapPath := filepath.Join(tmpDir, dbName)
	if len(o.Books) == 0 && len(backedUpIDs) == len(allRows) {
		err = vacuumDBInto(ctx, srcDB, snapPath)
	} else {
		err = copyFilteredDB(ctx, srcDB, snapPath, backedUpIDs)
	}
	if err != nil {
		return res, err
	}
	snapInfo, err := os.Stat(snapPath)
	if err != nil {
		return res, err
	}
	if snapInfo.Size() > maxDB {
		return res, errors.New("studio.db is too large for one Backup; back up Books in parts with --book")
	}
	total += snapInfo.Size()
	if total > maxTotal || count > maxFiles {
		return res, errors.New("the Books are too large for one file; back them up in parts with --book")
	}
	dbSum, err := addFile(ctx, zw, snapPath, dbName, file{Path: dbName, Size: snapInfo.Size(), ModTime: m.CreatedAt.UnixNano()})
	if err != nil {
		return res, fmt.Errorf("write studio.db: %w", err)
	}
	m.DB = &dbEntry{Path: dbName, Size: snapInfo.Size(), SHA256: dbSum}

	data, err := json.Marshal(m)
	if err != nil {
		return res, err
	}
	if len(data) > maxManifest {
		return res, errors.New("the Books have too many files for one Backup; back them up in parts with --book")
	}
	w, err := zw.CreateHeader(&zip.FileHeader{Name: manifestName, Method: zip.Deflate, Modified: m.CreatedAt})
	if err != nil {
		return res, err
	}
	if _, err := w.Write(data); err != nil {
		return res, fmt.Errorf("write the file: %w", err)
	}
	if err := zw.Close(); err != nil {
		return res, fmt.Errorf("write the file: %w", err)
	}
	if err := partial.Sync(); err != nil {
		return res, fmt.Errorf("write the file: %w", err)
	}
	if err := partial.Close(); err != nil {
		return res, fmt.Errorf("write the file: %w", err)
	}
	if o.written != nil {
		o.written(partial.Name())
	}

	// Read it again as restore will.
	a, err := Open(ctx, partial.Name())
	if err != nil {
		return res, fmt.Errorf("the finished file does not read back: %w", err)
	}
	back := a.manifest
	_ = a.Close()
	again, err := json.Marshal(back)
	if err != nil || string(again) != string(data) {
		return res, errors.New("the finished file does not hold what was written; try again")
	}
	info, err := os.Stat(partial.Name())
	if err != nil {
		return res, err
	}
	res.Bytes = info.Size()
	if err := place(partial.Name(), target); err != nil {
		return res, err
	}
	disk.SyncDir(filepath.Dir(target))

	st.LastAt = m.CreatedAt
	for _, b := range m.Books {
		st.note(b.ID, b.Digest, b.History)
	}
	if err := writeState(o.DataDir, st); err != nil {
		res.Warnings = append(res.Warnings, fmt.Sprintf("the file is complete, but %v; a later restore will ask about these Books", err))
	}
	return res, nil
}

// place gives partial the name target without ever replacing a file.
func place(partial, target string) error {
	err := os.Link(partial, target)
	if err == nil {
		return nil
	}
	if errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("%s exists already; a Backup never overwrites a file", target)
	}
	// The file systems of many USB drives have no links.
	if there, err := exists(target); err != nil || there {
		return fmt.Errorf("%s exists already or cannot be checked; a Backup never overwrites a file", target)
	}
	if err := os.Rename(partial, target); err != nil {
		return fmt.Errorf("name the file: %w", err)
	}
	return nil
}

func checkLegacyBooks(booksDir string, res *Result, warnAll bool) error {
	entries, err := os.ReadDir(booksDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		if !book.ValidID(e.Name()) {
			continue
		}
		if !e.IsDir() {
			res.Warnings = append(res.Warnings, fmt.Sprintf("LEFT OUT %q: it is a link or a file, not a Book folder", filepath.Join(booksDir, e.Name())))
			res.Incomplete = res.Incomplete || warnAll
			continue
		}
		if there, err := exists(filepath.Join(booksDir, e.Name(), bookJSON)); err != nil {
			return err
		} else if there {
			return fmt.Errorf("Book %s has not been migrated to studio.db yet; start Studio once before backing up", e.Name())
		}
	}
	return nil
}

func chooseDBBooks(all []dbBookRow, wanted []string) ([]dbBookRow, error) {
	if len(wanted) == 0 {
		return all, nil
	}
	byID := make(map[string]dbBookRow, len(all))
	for _, r := range all {
		byID[r.id] = r
	}
	var ids []string
	for _, id := range wanted {
		if _, ok := byID[id]; !ok {
			return nil, fmt.Errorf("there is no Book %q", id)
		}
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	out := make([]dbBookRow, 0, len(ids))
	for _, id := range ids {
		out = append(out, byID[id])
	}
	return out, nil
}

var errDamaged = errors.New("it is damaged")

// title is the title in a v1 book.json.
func title(data []byte) string {
	var m book.Manifest
	_ = json.Unmarshal(data, &m)
	return short(m.Title)
}

func addBookV2(ctx context.Context, zw *zip.Writer, db *sql.DB, dir string, row dbBookRow, withCache bool) (bookList, []string, error) {
	out := bookList{ID: row.id, Title: short(row.title)}
	if err := validateDBBook(ctx, db, row); err != nil {
		return out, nil, fmt.Errorf("%w: %v", errDamaged, err)
	}
	dbDig, err := bookDBDigest(ctx, db, row.id)
	if err != nil {
		return out, nil, err
	}
	out.DBDigest = dbDig

	var files []file
	var skipped []string
	if there, err := exists(dir); err != nil {
		return out, nil, err
	} else if there {
		info, err := os.Lstat(dir)
		if err != nil {
			return out, nil, err
		}
		if !info.IsDir() {
			return out, nil, fmt.Errorf("%q %w", dir, errLink)
		}
		var walked []file
		walked, skipped, err = walk(ctx, dir, withCache)
		if err != nil {
			return out, nil, err
		}
		for _, f := range walked {
			if !isV2MediaPath(f.Path) {
				skipped = append(skipped, f.Path)
				continue
			}
			files = append(files, f)
		}
	}

	for _, f := range files {
		if f.Size > sizeLimit(f.Path) {
			return out, nil, fmt.Errorf("%q is larger than a Book's file can be", filepath.Join(dir, filepath.FromSlash(f.Path)))
		}
		if f.SHA256, err = addFile(ctx, zw, filepath.Join(dir, filepath.FromSlash(f.Path)), bookPrefix+row.id+"/"+f.Path, f); err != nil {
			return out, nil, err
		}
		out.Files = append(out.Files, f)
	}
	out.Digest = digestV2(out.DBDigest, out.Files)
	return out, skipped, nil
}

// addFile streams one file into the zip and returns its SHA-256.
func addFile(ctx context.Context, zw *zip.Writer, src, name string, f file) (string, error) {
	in, err := os.Open(src)
	if err != nil {
		return "", err
	}
	defer in.Close()
	method := zip.Deflate
	switch path.Ext(f.Path) {
	case ".m4a", ".jpg", ".jpeg", ".png", ".gif", ".webp":
		method = zip.Store // already compressed
	}
	w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: method, Modified: time.Unix(0, f.ModTime)})
	if err != nil {
		return "", err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(w, h), reader{ctx, in})
	if err != nil {
		return "", fmt.Errorf("write %q: %w", src, err)
	}
	if n != f.Size {
		return "", fmt.Errorf("%q changed while it was read; close what writes there and try again", src)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// inside reports whether p is dir or below it, after links are resolved.
func inside(dir, p string) bool {
	a, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return false
	}
	b, err := filepath.EvalSymlinks(p)
	if err != nil {
		return false
	}
	a, _ = filepath.Abs(a)
	b, _ = filepath.Abs(b)
	rel, err := filepath.Rel(a, b)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
