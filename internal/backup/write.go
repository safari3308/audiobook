package backup

import (
	"archive/zip"
	"compress/flate"
	"context"
	"crypto/sha256"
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

// Write makes a Backup: it writes the Books beside File, reads the result again and compares it, and only then
// gives it its name. After an error there is no file of that name.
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
	ids, err := choose(booksDir, o.Books, &res)
	if err != nil {
		return res, err
	}
	if len(ids) == 0 {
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

	st := readState(o.DataDir)
	m := manifest{Format: formatName, Version: formatVersion, BookFormat: book.FormatVersion, CreatedAt: o.Now().UTC()}
	zw := zip.NewWriter(partial)
	zw.RegisterCompressor(zip.Deflate, func(w io.Writer) (io.WriteCloser, error) { return flate.NewWriter(w, flate.BestSpeed) })
	total, count := int64(0), 0
	for _, id := range ids {
		entry, skipped, err := addBook(ctx, zw, filepath.Join(booksDir, id), id, o.WithCache)
		if errors.Is(err, errDamaged) {
			res.Warnings = append(res.Warnings, fmt.Sprintf("LEFT OUT Book %s: %v", id, err))
			res.Incomplete = true
			continue
		}
		if err != nil {
			return res, fmt.Errorf("back up Book %s: %w", id, err)
		}
		for _, rel := range skipped {
			res.Warnings = append(res.Warnings, fmt.Sprintf("left out, not a file of a Book: %q", filepath.Join(booksDir, id, filepath.FromSlash(rel))))
		}
		for _, f := range entry.Files {
			total, count = total+f.Size, count+1
		}
		entry.History = history(entry.Digest, st.Books[id].History)
		m.Books = append(m.Books, entry)
		res.Titles = append(res.Titles, entry.Title)
	}
	if len(m.Books) == 0 {
		return res, fmt.Errorf("no Book could be backed up: %s", strings.Join(res.Warnings, "; "))
	}
	if total > maxTotal || count > maxFiles {
		return res, errors.New("the Books are too large for one file; back them up in parts with --book")
	}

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

// choose gives the ids of the Books to back up.
func choose(booksDir string, wanted []string, res *Result) ([]string, error) {
	entries, err := os.ReadDir(booksDir)
	if errors.Is(err, fs.ErrNotExist) {
		entries = nil
	} else if err != nil {
		return nil, err
	}
	var all []string
	for _, e := range entries {
		if !book.ValidID(e.Name()) {
			continue
		}
		if !e.IsDir() {
			res.Warnings = append(res.Warnings, fmt.Sprintf("LEFT OUT %q: it is a link or a file, not a Book folder", filepath.Join(booksDir, e.Name())))
			res.Incomplete = res.Incomplete || len(wanted) == 0
			continue
		}
		if there, err := exists(filepath.Join(booksDir, e.Name(), bookJSON)); err != nil {
			return nil, err
		} else if there {
			all = append(all, e.Name())
		} else if len(wanted) == 0 {
			res.Warnings = append(res.Warnings, fmt.Sprintf("left out, it has no book.json and Studio does not show it: %q", filepath.Join(booksDir, e.Name())))
		}
	}
	if len(wanted) == 0 {
		return all, nil
	}
	var ids []string
	for _, id := range wanted {
		if !slices.Contains(all, id) {
			return nil, fmt.Errorf("there is no Book %q", id)
		}
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids, nil
}

var errDamaged = errors.New("it is damaged")

// title is the title in a book.json.
func title(data []byte) string {
	var m book.Manifest
	_ = json.Unmarshal(data, &m)
	return short(m.Title)
}

func addBook(ctx context.Context, zw *zip.Writer, dir, id string, withCache bool) (bookList, []string, error) {
	out := bookList{ID: id}
	main := filepath.Join(dir, bookJSON)
	// Not followed: a link would be read, and a pipe would never end.
	info, err := os.Lstat(main)
	if err != nil {
		return out, nil, err
	}
	if !info.Mode().IsRegular() {
		return out, nil, fmt.Errorf("%q %w", main, errLink)
	}
	files, skipped, err := walk(ctx, dir, withCache)
	if err != nil {
		return out, nil, err
	}
	// The whole Book is checked before anything of it goes into the file, as restore will check it.
	for _, f := range files {
		if !hasNames(f.Path) {
			continue
		}
		if f.Size > sizeLimit(f.Path) {
			return out, nil, fmt.Errorf("%w: %q is too large", errDamaged, f.Path)
		}
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(f.Path)))
		if err != nil {
			return out, nil, err
		}
		if err := checkContent(id, f.Path, data); err != nil {
			return out, nil, fmt.Errorf("%w: %q: %v", errDamaged, f.Path, err)
		}
		if f.Path == bookJSON {
			out.Title = title(data)
		}
	}
	for _, f := range files {
		if f.Size > sizeLimit(f.Path) {
			return out, nil, fmt.Errorf("%q is larger than a Book's file can be", filepath.Join(dir, filepath.FromSlash(f.Path)))
		}
		if f.SHA256, err = addFile(ctx, zw, filepath.Join(dir, filepath.FromSlash(f.Path)), bookPrefix+id+"/"+f.Path, f); err != nil {
			return out, nil, err
		}
		out.Files = append(out.Files, f)
	}
	out.Digest = digest(out.Files)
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
