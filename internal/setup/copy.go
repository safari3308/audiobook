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
)

const (
	privateDir = 0o700
	spareSpace = 32 << 20
)

// entry is one file or folder below the folder of the Books.
type entry struct {
	rel  string
	dir  bool
	info fs.FileInfo
}

// copier copies the Books of one data folder to another. The source is only ever read.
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

// run copies <from>/books to <to>/books. It copies into a temporary folder beside the target, compares every
// file by size and SHA-256, and only then moves the copy into place. After an error the target is as it was.
func (c copier) run(ctx context.Context) (result *placed, err error) {
	result = nothingPlaced()
	source, target := filepath.Join(c.from, book.BooksDir), filepath.Join(c.to, book.BooksDir)
	for _, dir := range []string{c.from, source} {
		info, err := os.Lstat(dir)
		if err != nil {
			return result, err
		}
		if !info.IsDir() {
			return result, fmt.Errorf("%s is a link, and links are not followed; to use it, choose %s as the folder for the Books", dir, c.from)
		}
	}
	if inside(source, target) || inside(target, source) {
		return result, fmt.Errorf("the new folder %s and the old one %s are inside each other; choose another folder", target, source)
	}
	entries, total, err := list(ctx, source)
	if err != nil {
		return result, err
	}
	if _, err := emptyTarget(target); err != nil {
		return result, err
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
	for _, e := range entries {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		dst := filepath.Join(temp, e.rel)
		if e.dir {
			err = os.Mkdir(dst, privateDir)
		} else {
			err = copyFile(ctx, filepath.Join(source, e.rel), dst, e.info)
		}
		if err != nil {
			return result, fmt.Errorf("copy %s: %w", e.rel, err)
		}
	}
	if c.copied != nil {
		c.copied(temp)
	}
	if err = compare(ctx, source, temp, entries); err != nil {
		return result, err
	}
	disk.Flush()
	if err = ctx.Err(); err != nil {
		return result, err
	}

	existed, err := removeEmpty(target)
	if err != nil {
		return result, err
	}
	restore := func() {
		if existed {
			_ = os.Mkdir(target, privateDir) // fails, rightly, when something is there again
		}
	}
	// A rename never replaces a folder that has something in it.
	if err = os.Rename(temp, target); err != nil {
		restore()
		return result, fmt.Errorf("something was written to %s during the copy: %w", target, err)
	}

	for _, e := range entries {
		if e.dir && !strings.ContainsRune(e.rel, filepath.Separator) && book.ValidID(e.rel) {
			result.books++
		}
	}
	result.bytes = total
	result.undo = func() error {
		// The copy is moved out of the way first, in one step, so nothing more can be written into it.
		if err := os.Rename(target, temp); err != nil {
			return fmt.Errorf("the copy in %s could not be taken back: %w", target, err)
		}
		// Only what was copied is removed. A Book that another Studio wrote there since stays.
		if err := compare(context.Background(), source, temp, entries); err != nil {
			if back := os.Rename(temp, target); back != nil {
				return fmt.Errorf("the copy changed since it was made; it is kept in %s", temp)
			}
			return fmt.Errorf("the copy in %s changed since it was made; it is kept", target)
		}
		if err := os.RemoveAll(temp); err != nil {
			return fmt.Errorf("remove the copy: %w", err)
		}
		restore()
		removeMade()
		return nil
	}
	return result, nil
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
	for _, e := range entries {
		if e.dir {
			continue
		}
		a, aSize, err := digest(ctx, filepath.Join(source, e.rel))
		if err != nil {
			return err
		}
		b, bSize, err := digest(ctx, filepath.Join(temp, e.rel))
		if err != nil {
			return err
		}
		if aSize != bSize || a != b {
			return fmt.Errorf("the copy of %s does not match the file in %s; try again", e.rel, source)
		}
	}
	return nil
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
