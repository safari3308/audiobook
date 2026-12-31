package setup

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/disk"
	"github.com/safari3308/audiobook/internal/studiodb"
)

const (
	privateDir = 0o700
	spareSpace = 32 << 20
	studioDB   = "studio.db"
)

// entry is one file or folder below the folder of the Books.
type entry struct {
	rel  string
	dir  bool
	info fs.FileInfo
}

// copier copies the Books (studio.db and/or books/) of one data folder to another. The source is only ever read.
type copier struct {
	from, to  string // data folders
	freeSpace func(string) (uint64, error)
	// copied, when set, runs between copying and comparing. Tests use it.
	copied func(temp string)
}

const tempPrefix = ".books-copy-"

// placed is a finished copy that can still be taken back.
type placed struct {
	books int
	bytes int64
	// undo takes the copy back. It keeps one that was changed since, and then says so.
	undo func() error
}

func nothingPlaced() *placed { return &placed{undo: func() error { return nil }} }

// run copies studio.db (when present, plus a non-empty studio.db-wal) and <from>/books (when present) to <to>.
// It copies into a temporary folder beside the target, compares every file by size and SHA-256, and only then
// moves the copy into place. After an error the target is as it was.
func (c copier) run(ctx context.Context) (result *placed, err error) {
	result = nothingPlaced()
	fromInfo, err := os.Lstat(c.from)
	if err != nil {
		return result, err
	}
	if !fromInfo.IsDir() {
		return result, fmt.Errorf("%s is a link, and links are not followed; to use it, choose %s as the folder for the Books", c.from, c.from)
	}

	source, target := filepath.Join(c.from, book.BooksDir), filepath.Join(c.to, book.BooksDir)
	hasBooks := false
	if info, statErr := os.Lstat(source); statErr == nil {
		if !info.IsDir() {
			return result, fmt.Errorf("%s is a link, and links are not followed; to use it, choose %s as the folder for the Books", source, c.from)
		}
		hasBooks = true
	} else if !errors.Is(statErr, fs.ErrNotExist) {
		return result, statErr
	}

	var dbFiles []entry
	var dbTotal int64
	hasDB := false
	srcDB := filepath.Join(c.from, studioDB)
	if info, statErr := os.Lstat(srcDB); statErr == nil {
		if !info.Mode().IsRegular() {
			return result, fmt.Errorf("%s is a link or not a normal file, and it cannot be copied; remove it or replace it with the file it points to", srcDB)
		}
		hasDB = true
		dbFiles = append(dbFiles, entry{rel: studioDB, info: info})
		dbTotal += info.Size()
		if walInfo, werr := os.Lstat(srcDB + "-wal"); werr == nil {
			if !walInfo.Mode().IsRegular() {
				return result, fmt.Errorf("%s is a link or not a normal file, and it cannot be copied", srcDB+"-wal")
			}
			if walInfo.Size() > 0 {
				dbFiles = append(dbFiles, entry{rel: studioDB + "-wal", info: walInfo})
				dbTotal += walInfo.Size()
			}
		} else if !errors.Is(werr, fs.ErrNotExist) {
			return result, werr
		}
	} else if !errors.Is(statErr, fs.ErrNotExist) {
		return result, statErr
	}

	if !hasBooks && !hasDB {
		return result, os.ErrNotExist
	}
	if hasBooks && (inside(source, target) || inside(target, source)) {
		return result, fmt.Errorf("the new folder %s and the old one %s are inside each other; choose another folder", target, source)
	}
	if !hasBooks && (inside(c.from, c.to) || inside(c.to, c.from)) {
		return result, fmt.Errorf("the new folder %s and the old one %s are inside each other; choose another folder", c.to, c.from)
	}

	var entries []entry
	var total int64
	if hasBooks {
		entries, total, err = list(ctx, source)
		if err != nil {
			return result, err
		}
	}
	total += dbTotal

	if hasBooks || hasDB {
		if _, err := emptyTarget(target); err != nil {
			return result, err
		}
	}
	if hasDB {
		if err := emptyTargetDB(c.to); err != nil {
			return result, err
		}
	}

	made, err := mkdirAll(c.to)
	removeMade := func() {
		for _, dir := range made {
			_ = os.Remove(dir) // only when still empty
		}
	}
	if err != nil {
		removeMade()
		return result, err
	}
	temp := ""
	defer func() {
		if err != nil {
			if temp != "" {
				_ = os.RemoveAll(temp)
			}
			removeMade()
		}
	}()

	free, err := c.freeSpace(c.to)
	if err != nil {
		return result, fmt.Errorf("check free space: %w", err)
	}
	if need := uint64(total) + uint64(total)/20 + spareSpace; free < need {
		return result, fmt.Errorf("not enough free space in %s: the copy needs %s and %s are free", c.to, size(need), size(free))
	}

	if temp, err = os.MkdirTemp(c.to, tempPrefix); err != nil {
		return result, err
	}
	tempBooks := temp
	tempDBDir := ""
	if hasDB {
		tempBooks = filepath.Join(temp, book.BooksDir)
		tempDBDir = filepath.Join(temp, ".db")
		if err = os.Mkdir(tempDBDir, privateDir); err != nil {
			return result, err
		}
		if hasBooks {
			if err = os.Mkdir(tempBooks, privateDir); err != nil {
				return result, err
			}
		}
		for _, f := range dbFiles {
			if err := ctx.Err(); err != nil {
				return result, err
			}
			if err := copyFile(ctx, filepath.Join(c.from, f.rel), filepath.Join(tempDBDir, f.rel), f.info); err != nil {
				return result, fmt.Errorf("copy %s: %w", f.rel, err)
			}
		}
	}
	if hasBooks {
		for _, e := range entries {
			if err := ctx.Err(); err != nil {
				return result, err
			}
			dst := filepath.Join(tempBooks, e.rel)
			if e.dir {
				err = os.Mkdir(dst, privateDir)
			} else {
				err = copyFile(ctx, filepath.Join(source, e.rel), dst, e.info)
			}
			if err != nil {
				return result, fmt.Errorf("copy %s: %w", e.rel, err)
			}
		}
	}
	if c.copied != nil {
		c.copied(temp)
	}
	if hasDB {
		if err = compareFiles(ctx, c.from, tempDBDir, dbFiles); err != nil {
			return result, err
		}
	}
	if hasBooks {
		if err = compare(ctx, source, tempBooks, entries); err != nil {
			return result, err
		}
	}
	disk.Flush()
	if err = ctx.Err(); err != nil {
		return result, err
	}

	var placedBooks bool
	existed := false
	restore := func() {
		if existed {
			_ = os.Mkdir(target, privateDir) // fails, rightly, when something is there again
		}
	}
	if hasBooks {
		existed, err = removeEmpty(target)
		if err != nil {
			return result, err
		}
		// A rename never replaces a folder that has something in it.
		if err = os.Rename(tempBooks, target); err != nil {
			restore()
			return result, fmt.Errorf("something was written to %s during the copy: %w", target, err)
		}
		placedBooks = true
	}

	copiedBooks := countCopiedBooks(tempDBDir, hasDB, hasBooks, entries)
	var placedDB []entry
	if hasDB {
		for _, f := range dbFiles {
			src := filepath.Join(tempDBDir, f.rel)
			dst := filepath.Join(c.to, f.rel)
			if err = placeNewFile(src, dst); err != nil {
				for i := len(placedDB) - 1; i >= 0; i-- {
					_ = os.Remove(filepath.Join(c.to, placedDB[i].rel))
				}
				if placedBooks {
					_ = os.Rename(target, tempBooks)
					restore()
				}
				return result, fmt.Errorf("something was written to %s during the copy: %w", dst, err)
			}
			placedDB = append(placedDB, f)
		}
		disk.SyncDir(c.to)
		_ = os.RemoveAll(temp)
	}

	copiedWAL := hasDB && len(dbFiles) > 1
	result.books = copiedBooks
	result.bytes = total
	result.undo = func() error {
		if hasDB {
			if err := compareFiles(context.Background(), c.from, c.to, dbFiles); err != nil {
				return fmt.Errorf("the copy in %s changed since it was made; it is kept", c.to)
			}
			if !copiedWAL {
				if walInfo, werr := os.Lstat(filepath.Join(c.to, studioDB+"-wal")); werr == nil && walInfo.Size() > 0 {
					return fmt.Errorf("the copy in %s changed since it was made; it is kept", c.to)
				} else if werr != nil && !errors.Is(werr, fs.ErrNotExist) {
					return fmt.Errorf("the copy in %s could not be checked: %w", c.to, werr)
				}
			}
		}
		if placedBooks {
			undoTemp, err := os.MkdirTemp(c.to, tempPrefix)
			if err != nil {
				return fmt.Errorf("the copy in %s could not be taken back: %w", target, err)
			}
			moved := filepath.Join(undoTemp, "books")
			// The copy is moved out of the way first, in one step, so nothing more can be written into it.
			if err := os.Rename(target, moved); err != nil {
				_ = os.RemoveAll(undoTemp)
				return fmt.Errorf("the copy in %s could not be taken back: %w", target, err)
			}
			// Only what was copied is removed. A Book that another Studio wrote there since stays.
			if err := compare(context.Background(), source, moved, entries); err != nil {
				if back := os.Rename(moved, target); back != nil {
					return fmt.Errorf("the copy changed since it was made; it is kept in %s", moved)
				}
				_ = os.RemoveAll(undoTemp)
				return fmt.Errorf("the copy in %s changed since it was made; it is kept", target)
			}
			if err := os.RemoveAll(undoTemp); err != nil {
				return fmt.Errorf("remove the copy: %w", err)
			}
			restore()
		}
		for i := len(placedDB) - 1; i >= 0; i-- {
			if err := os.Remove(filepath.Join(c.to, placedDB[i].rel)); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return fmt.Errorf("remove the copy: %w", err)
			}
		}
		if hasDB {
			if !copiedWAL {
				if walInfo, werr := os.Lstat(filepath.Join(c.to, studioDB+"-wal")); werr == nil && walInfo.Size() == 0 {
					_ = os.Remove(filepath.Join(c.to, studioDB+"-wal"))
				}
			}
			_ = os.Remove(filepath.Join(c.to, studioDB+"-shm"))
		}
		removeMade()
		return nil
	}
	return result, nil
}

func countCopiedBooks(dataDir string, hasDB, hasBooks bool, entries []entry) int {
	ids := map[string]bool{}
	if hasBooks {
		for _, e := range entries {
			if e.dir && !strings.ContainsRune(e.rel, filepath.Separator) && book.ValidID(e.rel) {
				ids[e.rel] = true
			}
		}
	}
	if hasDB {
		dbPath := filepath.Join(dataDir, studioDB)
		target := dbPath
		if walInfo, werr := os.Lstat(dbPath + "-wal"); os.IsNotExist(werr) || (werr == nil && walInfo.Size() == 0) {
			target = "file:" + strings.NewReplacer("?", "%3f", "#", "%23", "%", "%25").Replace(dbPath) + "?immutable=1"
		}
		if db, err := studiodb.OpenReadOnly(target); err == nil {
			if rows, qerr := db.Query(`SELECT id FROM books`); qerr == nil {
				for rows.Next() {
					var id string
					if rows.Scan(&id) == nil && book.ValidID(id) {
						ids[id] = true
					}
				}
				_ = rows.Close()
			}
			_ = db.Close()
		}
	}
	return len(ids)
}

func emptyTargetDB(dir string) error {
	for _, name := range []string{studioDB, studioDB + "-wal", studioDB + "-shm"} {
		p := filepath.Join(dir, name)
		if _, err := os.Lstat(p); err == nil {
			return fmt.Errorf("%s already exists; move it away or choose another folder for the Books", p)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

func placeNewFile(src, dst string) error {
	err := os.Link(src, dst)
	if err == nil {
		return nil
	}
	if errors.Is(err, fs.ErrExist) {
		return err
	}
	if _, statErr := os.Lstat(dst); statErr == nil {
		return fs.ErrExist
	} else if !errors.Is(statErr, fs.ErrNotExist) {
		return statErr
	}
	return os.Rename(src, dst)
}

// removeEmpty takes away the empty folder that may be at target, and reports whether there was one. Removing
// is what proves that it is empty at the moment of the swap: a folder with something in it stays as it is.
func removeEmpty(target string) (bool, error) {
	written := fmt.Errorf("something was written to %s during the copy; close what writes there and try again", target)
	there, err := emptyTarget(target)
	if err != nil {
		return false, written
	}
	if !there {
		return false, nil
	}
	_ = os.Remove(filepath.Join(target, ".DS_Store")) // only what Finder writes
	if err := os.Remove(target); err != nil {
		return false, written
	}
	return true, nil
}

// list walks root without following links and returns what is below it, folders before their content.
func list(ctx context.Context, root string) (entries []entry, total int64, err error) {
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if path == root {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !info.IsDir() && !info.Mode().IsRegular() {
			return fmt.Errorf("%s is a link or not a normal file, and it cannot be copied; remove it or replace it with the file it points to", path)
		}
		if !info.IsDir() {
			total += info.Size()
		}
		entries = append(entries, entry{rel: rel, dir: info.IsDir(), info: info})
		return nil
	})
	return entries, total, err
}

// emptyTarget checks that the copy may be moved to target. It reports whether an empty folder is there.
func emptyTarget(target string) (bool, error) {
	info, err := os.Lstat(target)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.IsDir() {
		return false, fmt.Errorf("%s is not a folder; choose another folder for the Books", target)
	}
	entries, err := os.ReadDir(target)
	if err != nil {
		return false, err
	}
	for _, e := range entries {
		if e.Name() != ".DS_Store" {
			return false, fmt.Errorf("%s has other files (%s); move them away or choose another folder for the Books", target, e.Name())
		}
	}
	return true, nil
}

// openRegular opens a normal file, and refuses a link and a file that is swapped while it is opened.
func openRegular(path string) (*os.File, error) {
	now, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !now.Mode().IsRegular() {
		return nil, errors.New("it is no longer a normal file")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	opened, err := f.Stat()
	if err != nil || !os.SameFile(now, opened) {
		_ = f.Close()
		return nil, errors.New("it changed while it was opened")
	}
	return f, nil
}

func copyFile(ctx context.Context, src, dst string, info fs.FileInfo) (err error) {
	in, err := openRegular(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, info.Mode().Perm()&privateDir|0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, contextReader{ctx, in})
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Chtimes(dst, info.ModTime(), info.ModTime())
}

// compareFiles verifies each file in entries matches between srcDir and dstDir by size and SHA-256.
func compareFiles(ctx context.Context, srcDir, dstDir string, entries []entry) error {
	for _, e := range entries {
		if e.dir {
			continue
		}
		a, aSize, err := digest(ctx, filepath.Join(srcDir, e.rel))
		if err != nil {
			return err
		}
		b, bSize, err := digest(ctx, filepath.Join(dstDir, e.rel))
		if err != nil {
			return err
		}
		if aSize != bSize || a != b {
			return fmt.Errorf("the copy of %s does not match the file in %s; try again", e.rel, srcDir)
		}
	}
	return nil
}

// compare reads the source and the copy again: the same files and folders, each file with the same size and
// SHA-256. A source that changed during the copy does not pass.
func compare(ctx context.Context, source, temp string, entries []entry) error {
	for _, root := range []string{source, temp} {
		now, _, err := list(ctx, root)
		if err != nil {
			return err
		}
		if len(now) != len(entries) {
			return fmt.Errorf("the files in %s changed during the copy; close what writes there and try again", source)
		}
		for i, e := range now {
			if e.rel != entries[i].rel || e.dir != entries[i].dir {
				return fmt.Errorf("the files in %s changed during the copy; close what writes there and try again", source)
			}
		}
	}
	return compareFiles(ctx, source, temp, entries)
}

func digest(ctx context.Context, path string) (string, int64, error) {
	f, err := openRegular(path)
	if err != nil {
		return "", 0, fmt.Errorf("%s: %w", path, err)
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, contextReader{ctx, f})
	return hex.EncodeToString(h.Sum(nil)), n, err
}

// contextReader stops reading when ctx ends, so Ctrl-C also stops the copy of a large file.
type contextReader struct {
	ctx context.Context
	r   io.Reader
}

func (c contextReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

// mkdirAll creates dir for the owner only and returns the folders it created, deepest first.
func mkdirAll(dir string) ([]string, error) {
	var missing []string
	for d := filepath.Clean(dir); ; d = filepath.Dir(d) {
		if _, err := os.Stat(d); !errors.Is(err, fs.ErrNotExist) || d == filepath.Dir(d) {
			break
		}
		missing = append(missing, d)
	}
	return missing, os.MkdirAll(dir, privateDir)
}

// inside reports whether path is parent or below it, after links in the existing part are resolved.
func inside(parent, path string) bool {
	rel, err := filepath.Rel(resolve(parent), resolve(path))
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func resolve(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	rest := ""
	for d := abs; ; d = filepath.Dir(d) {
		if real, err := filepath.EvalSymlinks(d); err == nil {
			return filepath.Join(real, rest)
		}
		if d == filepath.Dir(d) {
			return abs
		}
		rest = filepath.Join(filepath.Base(d), rest)
	}
}

// sameFolder reports whether two paths are one folder.
func sameFolder(a, b string) bool {
	ai, aerr := os.Stat(a)
	bi, berr := os.Stat(b)
	if aerr == nil && berr == nil {
		return os.SameFile(ai, bi)
	}
	return resolve(a) == resolve(b)
}

func size(n uint64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	default:
		return fmt.Sprintf("%d KB", (n+1023)/1024)
	}
}
