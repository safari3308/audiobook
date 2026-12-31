// Package backup writes whole Books to one file and puts them back (spec 030). Its caller holds the lock on
// the data folder, so nothing else writes the Books meanwhile.
package backup

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/narrate"
)

const (
	formatName = "audiobook-backup"
	// formatVersion is the version of the Backup file itself; book.FormatVersion is that of the Books in it.
	formatVersion = 2
	manifestName  = "backup.json"
	dbName        = "studio.db"
	bookPrefix    = "books/"
	bookJSON      = "book.json"
	publishJSON   = "publish.json"
	cacheDir      = "cache"
)

// Limits of a Backup. Writing applies the same ones as reading, so no Backup is made that restore refuses.
// They are far above anything Studio makes.
const (
	maxManifest  = 256 << 20
	maxDB        = 64 << 30
	maxBookJSON  = 64 << 20
	maxJSON      = 512 << 20
	maxImage     = 100 << 20
	maxAudio     = 2 << 30
	maxFiles     = 1_000_000
	maxTotal     = 1 << 40
	maxSegments  = 6
	maxHistory   = 200
	maxTitleRune = 500
)

// kinds are the file types a Book has, with the largest size of each.
var kinds = map[string]int64{
	".json": maxJSON, ".m4a": maxAudio, ".wav": maxAudio,
	".jpg": maxImage, ".jpeg": maxImage, ".png": maxImage, ".gif": maxImage, ".webp": maxImage,
}

// dbEntry describes the studio.db entry in a version 2 Backup.
type dbEntry struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// manifest is backup.json.
type manifest struct {
	Format     string     `json:"format"`
	Version    int        `json:"version"`
	BookFormat int        `json:"bookFormat"`
	CreatedAt  time.Time  `json:"createdAt"`
	DB         *dbEntry   `json:"db,omitempty"`
	Books      []bookList `json:"books"`
}

type bookList struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Digest   string `json:"digest"`
	DBDigest string `json:"dbDigest,omitempty"`
	// History has the digests this Book had at earlier backups and restores, this one last. It tells whether
	// the Book in the file grew out of the Book a computer has.
	History []string `json:"history,omitempty"`
	Files   []file   `json:"files"`
}

type file struct {
	Path   string `json:"path"` // inside the Book folder, with forward slashes
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
	// ModTime is in nanoseconds. Studio tells from it whether a Book changed since it was published.
	ModTime int64 `json:"modTime"`
}

func inCache(rel string) bool { return strings.HasPrefix(rel, cacheDir+"/") }

// digest identifies the content of a v1 Book: the names, sizes and hashes of its files. No clock and nothing of
// the Chunk cache is in it.
func digest(files []file) string {
	lines := make([]string, 0, len(files))
	for _, f := range files {
		if !inCache(f.Path) {
			lines = append(lines, fmt.Sprintf("%s\x00%d\x00%s\n", f.Path, f.Size, f.SHA256))
		}
	}
	slices.Sort(lines)
	h := sha256.New()
	for _, l := range lines {
		_, _ = io.WriteString(h, l)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// digestV2 identifies the content of a v2 Book: its SQLite digest plus its non-cache disk files.
func digestV2(dbDigest string, files []file) string {
	lines := make([]string, 0, len(files)+1)
	lines = append(lines, "db\x00"+dbDigest+"\n")
	for _, f := range files {
		if !inCache(f.Path) {
			lines = append(lines, fmt.Sprintf("%s\x00%d\x00%s\n", f.Path, f.Size, f.SHA256))
		}
	}
	slices.Sort(lines)
	h := sha256.New()
	for _, l := range lines {
		_, _ = io.WriteString(h, l)
	}
	return hex.EncodeToString(h.Sum(nil))
}

var segmentPattern = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]{0,127}$`)

// deviceNames are names Windows gives to devices, with any extension.
var deviceNames = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com[0-9]|lpt[0-9]|conin\$|conout\$)$`)

// checkPath refuses every path inside a Book that is not a plain relative one of a known file type, on any of
// the systems a Backup may be restored on.
func checkPath(rel string) error {
	parts := strings.Split(rel, "/")
	if len(parts) > maxSegments {
		return errors.New("it is too deeply nested")
	}
	for _, p := range parts {
		base, _, _ := strings.Cut(p, ".")
		if !segmentPattern.MatchString(p) || strings.HasSuffix(p, ".") || deviceNames.MatchString(base) {
			return errors.New("the name is not one Studio uses")
		}
	}
	if _, ok := kinds[path.Ext(rel)]; !ok {
		return errors.New("it is not a kind of file a Book has")
	}
	return nil
}

func sizeLimit(rel string) int64 {
	if rel == bookJSON {
		return maxBookJSON
	}
	return kinds[path.Ext(rel)]
}

// leftover reports the files and folders an interrupted write of Studio leaves behind, and those a file manager
// adds. They are no part of a Book.
func leftover(rel string, dir bool) bool {
	name := path.Base(rel)
	if dir {
		return strings.HasSuffix(name, ".tmp") && !strings.Contains(rel, "/")
	}
	switch strings.ToLower(name) {
	case ".ds_store", "thumbs.db", "desktop.ini":
		return true
	}
	return strings.HasPrefix(name, "._") || strings.HasPrefix(name, ".write-") ||
		strings.HasSuffix(name, ".tmp") || strings.HasSuffix(name, ".tmp.m4a")
}

// checkContent checks the names and ids inside a JSON file of a Book that Studio joins to a path.
func checkContent(id, rel string, data []byte) error {
	if name, ok := strings.CutPrefix(rel, "audio/"); ok {
		if cid := strings.TrimSuffix(name, ".json"); book.ValidID(cid) {
			return narrate.CheckRecord(cid, data)
		}
		return nil
	}
	return book.CheckFile(id, rel, data)
}

// hasNames reports whether checkContent has to see the file rel.
func hasNames(rel string) bool { return path.Ext(rel) == ".json" && !inCache(rel) }

// errLink marks a Book that holds something that is not a normal file or folder.
var errLink = errors.New("is a link or not a normal file")

// walk lists the files of the Book folder dir, sorted by path, without following links. skipped names files
// that are no part of a Book and are not leftovers either.
func walk(ctx context.Context, dir string, withCache bool) (files []file, skipped []string, err error) {
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if p == dir {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if leftover(rel, true) || (rel == cacheDir && !withCache) {
				return fs.SkipDir
			}
			return nil
		}
		if leftover(rel, false) {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%q %w", p, errLink)
		}
		if checkPath(rel) != nil {
			skipped = append(skipped, rel)
			return nil
		}
		files = append(files, file{Path: rel, Size: info.Size(), ModTime: info.ModTime().UnixNano()})
		return nil
	})
	slices.SortFunc(files, func(a, b file) int { return strings.Compare(a.Path, b.Path) })
	return files, skipped, err
}

// hashFile reads a normal file and returns its SHA-256 and size.
func hashFile(ctx context.Context, p string) (string, int64, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, reader{ctx, f})
	return hex.EncodeToString(h.Sum(nil)), n, err
}

// localDigest is the digest of the Book in the folder dir as it is now.
func localDigest(ctx context.Context, dir string) (string, error) {
	files, skipped, err := walk(ctx, dir, false)
	if err != nil {
		return "", err
	}
	// A file Studio does not know is still a change somebody made.
	for _, rel := range skipped {
		files = append(files, file{Path: rel})
	}
	for i := range files {
		if files[i].SHA256, files[i].Size, err = hashFile(ctx, filepath.Join(dir, filepath.FromSlash(files[i].Path))); err != nil {
			return "", err
		}
	}
	return digest(files), nil
}

// localDigestV2 is the digest of a v2 Book in db and media folder dir as it is now.
func localDigestV2(ctx context.Context, db *sql.DB, id, dir string) (string, error) {
	dbDig, err := bookDBDigest(ctx, db, id)
	if err != nil {
		return "", err
	}
	if dbDig == "" {
		return "", errors.New("the Book is missing from studio.db")
	}
	var files []file
	var skipped []string
	if there, err := exists(dir); err != nil {
		return "", err
	} else if there {
		info, err := os.Lstat(dir)
		if err != nil {
			return "", err
		}
		if !info.IsDir() {
			return "", fmt.Errorf("%q %w", dir, errLink)
		}
		files, skipped, err = walk(ctx, dir, false)
		if err != nil {
			return "", err
		}
	}
	// A file Studio does not know is still a change somebody made.
	for _, rel := range skipped {
		files = append(files, file{Path: rel})
	}
	for i := range files {
		if files[i].SHA256, files[i].Size, err = hashFile(ctx, filepath.Join(dir, filepath.FromSlash(files[i].Path))); err != nil {
			return "", err
		}
	}
	return digestV2(dbDig, files), nil
}

// isV2MediaPath reports whether rel is allowed in a v2 Book media folder.
func isV2MediaPath(rel string) bool {
	if rel == publishJSON || inCache(rel) {
		return true
	}
	if book.ValidCoverName(rel) {
		return true
	}
	if name, ok := strings.CutPrefix(rel, "audio/"); ok && !strings.Contains(name, "/") {
		ext := path.Ext(name)
		return ext == ".m4a" || ext == ".wav"
	}
	return false
}

// reader stops reading when ctx ends.
type reader struct {
	ctx context.Context
	r   io.Reader
}

func (r reader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(p)
}

func short(s string) string {
	if r := []rune(s); len(r) > maxTitleRune {
		return string(r[:maxTitleRune])
	}
	return s
}
