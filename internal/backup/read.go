package backup

import (
	"archive/zip"
	"bytes"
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
	"path/filepath"
	"regexp"
	"strings"

	"github.com/safari3308/audiobook/internal/book"
)

// Archive is a Backup that was checked from end to end.
type Archive struct {
	f        *os.File
	manifest manifest
	entries  map[string]*zip.File // by entry name
	db       *sql.DB              // opened read-only for version 2
	dbPath   string               // extracted studio.db for version 2
	tmpDir   string               // cleaned up in Close
}

// Version returns the Backup archive format version (1 or 2).
func (a *Archive) Version() int { return a.manifest.Version }

// Close closes the archive and cleans up any temporary files.
func (a *Archive) Close() error {
	var err error
	if a.db != nil {
		if derr := a.db.Close(); err == nil {
			err = derr
		}
		a.db = nil
	}
	if a.tmpDir != "" {
		if rerr := os.RemoveAll(a.tmpDir); err == nil {
			err = rerr
		}
		a.tmpDir = ""
	}
	if a.f != nil {
		if ferr := a.f.Close(); err == nil {
			err = ferr
		}
		a.f = nil
	}
	return err
}

var errDamagedFile = errors.New("the file is damaged or cut off, or is not a Backup")

var hashPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

// Open reads a Backup (version 1 or version 2) and checks all of it: every name, size, hash and (for version 2)
// SQLite integrity. The file is treated as hostile. It only reads the archive.
func Open(ctx context.Context, name string) (_ *Archive, err error) {
	info, err := os.Stat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%q is not a normal file", name)
	}
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	a := &Archive{f: f, entries: map[string]*zip.File{}}
	defer func() {
		if err != nil {
			_ = a.Close()
		}
	}()
	zr, err := zip.NewReader(f, info.Size())
	// ErrInsecurePath comes with a reader; the names are checked below.
	if err != nil && !errors.Is(err, zip.ErrInsecurePath) {
		return nil, fmt.Errorf("%w (%v)", errDamagedFile, err)
	}
	if err := a.index(zr.File); err != nil {
		return nil, err
	}
	if err := a.readManifest(ctx); err != nil {
		return nil, err
	}
	if a.manifest.Version == 2 {
		err = a.checkV2(ctx)
	} else {
		err = a.checkV1(ctx)
	}
	if err != nil {
		return nil, err
	}
	return a, nil
}

// index refuses entries that no Backup has, before any of them is read.
func (a *Archive) index(files []*zip.File) error {
	if len(files) > maxFiles+2 {
		return errors.New("the file has too many entries")
	}
	folded := map[string]bool{}
	for _, f := range files {
		if f.Mode()&fs.ModeType != 0 || strings.HasSuffix(f.Name, "/") {
			return fmt.Errorf("the entry %q is a link, a folder or another special file", f.Name)
		}
		if f.Method != zip.Store && f.Method != zip.Deflate || f.Flags&0x1 != 0 {
			return fmt.Errorf("the entry %q is packed or encrypted in a way no Backup is", f.Name)
		}
		if f.Name != manifestName && f.Name != dbName {
			rest, ok := strings.CutPrefix(f.Name, bookPrefix)
			id, rel, sub := strings.Cut(rest, "/")
			if !ok || !sub || !book.ValidID(id) {
				return fmt.Errorf("the entry %q is outside the Books", f.Name)
			}
			if err := checkPath(rel); err != nil {
				return fmt.Errorf("the entry %q is refused: %w", f.Name, err)
			}
		}
		// Two names that differ only in case are one file on many disks.
		key := strings.ToLower(f.Name)
		if folded[key] {
			return fmt.Errorf("the file has two entries named %q", f.Name)
		}
		folded[key] = true
		a.entries[f.Name] = f
	}
	// No entry may also be the folder of another one.
	for key := range folded {
		for i := strings.LastIndexByte(key, '/'); i > 0; i = strings.LastIndexByte(key[:i], '/') {
			if folded[key[:i]] {
				return fmt.Errorf("the entry %q is both a file and a folder", key[:i])
			}
		}
	}
	return nil
}

func (a *Archive) readManifest(ctx context.Context) error {
	f := a.entries[manifestName]
	if f == nil {
		return errDamagedFile
	}
	if f.UncompressedSize64 > maxManifest {
		return errors.New("the list of the Books is too large")
	}
	r, err := f.Open()
	if err != nil {
		return fmt.Errorf("%w (%v)", errDamagedFile, err)
	}
	defer r.Close()
	data, err := io.ReadAll(io.LimitReader(reader{ctx, r}, maxManifest+1))
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("%w (%v)", errDamagedFile, err)
	}
	// The versions come first: a newer format may differ in everything else.
	var head struct {
		Format     string `json:"format"`
		Version    int    `json:"version"`
		BookFormat int    `json:"bookFormat"`
	}
	if json.Unmarshal(data, &head) != nil || head.Format != formatName {
		return errDamagedFile
	}
	if head.Version > formatVersion || head.BookFormat > book.FormatVersion {
		return errors.New("the file was made by a newer audiobook; update this one and try again")
	}
	if head.Version < 1 || head.BookFormat < 1 || json.Unmarshal(data, &a.manifest) != nil || len(a.manifest.Books) == 0 {
		return errDamagedFile
	}
	return nil
}

// checkV1 holds the v1 list against the entries and reads every one of them.
func (a *Archive) checkV1(ctx context.Context) error {
	if a.manifest.DB != nil || a.entries[dbName] != nil {
		return errDamagedFile
	}
	ids := map[string]bool{}
	listed := map[string]bool{manifestName: true}
	var total uint64
	for _, b := range a.manifest.Books {
		if !book.ValidID(b.ID) || ids[b.ID] {
			return fmt.Errorf("the list has a bad or repeated Book id %q", b.ID)
		}
		ids[b.ID] = true
		hasBookJSON := false
		for _, fl := range b.Files {
			name := bookPrefix + b.ID + "/" + fl.Path
			f := a.entries[name]
			if f == nil || listed[name] {
				return fmt.Errorf("the list and the entries differ at %q", name)
			}
			listed[name] = true
			hasBookJSON = hasBookJSON || fl.Path == bookJSON
			if fl.Size < 0 || fl.Size > sizeLimit(fl.Path) || uint64(fl.Size) != f.UncompressedSize64 {
				return fmt.Errorf("the entry %q has a size a Backup cannot have", name)
			}
			if !hashPattern.MatchString(fl.SHA256) {
				return fmt.Errorf("the entry %q has no checksum", name)
			}
			if total += uint64(fl.Size); total > maxTotal {
				return errors.New("the Books in the file are too large")
			}
		}
		if !hasBookJSON {
			return fmt.Errorf("Book %s has no book.json in the file", b.ID)
		}
		if b.Digest != digest(b.Files) || len(b.History) > maxHistory {
			return fmt.Errorf("the list of Book %s does not agree with itself", b.ID)
		}
	}
	if len(listed) != len(a.entries) {
		return errors.New("the file has entries that its list does not name")
	}
	for i := range a.manifest.Books {
		b := &a.manifest.Books[i]
		for _, fl := range b.Files {
			var into io.Writer = io.Discard
			var content bytes.Buffer
			if hasNames(fl.Path) {
				into = &content
			}
			if err := a.copy(ctx, into, b.ID, fl); err != nil {
				return err
			}
			if !hasNames(fl.Path) {
				continue
			}
			if err := checkContent(b.ID, fl.Path, content.Bytes()); err != nil {
				return fmt.Errorf("Book %s, %q is refused: %w", b.ID, fl.Path, err)
			}
			if fl.Path == bookJSON && title(content.Bytes()) != b.Title {
				return fmt.Errorf("the list of Book %s does not agree with its book.json", b.ID)
			}
		}
	}
	return nil
}

// checkV2 verifies studio.db, all DB rows, and all binary media entries in a version 2 Backup.
func (a *Archive) checkV2(ctx context.Context) error {
	if a.manifest.DB == nil || a.manifest.DB.Path != dbName {
		return errDamagedFile
	}
	dbZip := a.entries[dbName]
	if dbZip == nil {
		return errDamagedFile
	}
	if a.manifest.DB.Size < 0 || a.manifest.DB.Size > maxDB || uint64(a.manifest.DB.Size) != dbZip.UncompressedSize64 {
		return fmt.Errorf("the entry %q has a size a Backup cannot have", dbName)
	}
	if !hashPattern.MatchString(a.manifest.DB.SHA256) {
		return fmt.Errorf("the entry %q has no checksum", dbName)
	}

	tmpDir, err := os.MkdirTemp("", "audiobook-backup-open-*")
	if err != nil {
		return err
	}
	a.tmpDir = tmpDir
	a.dbPath = filepath.Join(tmpDir, dbName)
	if err := a.extractDB(ctx, a.dbPath, *a.manifest.DB); err != nil {
		return err
	}
	db, err := openReadOnlyDB(a.dbPath)
	if err != nil {
		return fmt.Errorf("%w: %v", errDamagedFile, err)
	}
	a.db = db
	if err := verifyDBIntegrity(ctx, a.db); err != nil {
		return err
	}
	dbRows, err := listDBBooks(ctx, a.db)
	if err != nil {
		return fmt.Errorf("%w: %v", errDamagedFile, err)
	}
	dbByID := make(map[string]dbBookRow, len(dbRows))
	for _, r := range dbRows {
		if err := validateDBBook(ctx, a.db, r); err != nil {
			return fmt.Errorf("Book %s is refused: %w", r.id, err)
		}
		dbByID[r.id] = r
	}

	ids := map[string]bool{}
	listed := map[string]bool{manifestName: true, dbName: true}
	total := uint64(a.manifest.DB.Size)
	for _, b := range a.manifest.Books {
		if !book.ValidID(b.ID) || ids[b.ID] {
			return fmt.Errorf("the list has a bad or repeated Book id %q", b.ID)
		}
		ids[b.ID] = true
		row, ok := dbByID[b.ID]
		if !ok {
			return fmt.Errorf("Book %s is missing from studio.db", b.ID)
		}
		if short(row.title) != b.Title {
			return fmt.Errorf("the list of Book %s does not agree with studio.db", b.ID)
		}
		if !hashPattern.MatchString(b.DBDigest) {
			return fmt.Errorf("the list of Book %s has no database checksum", b.ID)
		}
		dbDig, err := bookDBDigest(ctx, a.db, b.ID)
		if err != nil {
			return err
		}
		if dbDig != b.DBDigest {
			return fmt.Errorf("%w: Book %s database content does not match its checksum", errDamagedFile, b.ID)
		}
		for _, fl := range b.Files {
			name := bookPrefix + b.ID + "/" + fl.Path
			f := a.entries[name]
			if f == nil || listed[name] {
				return fmt.Errorf("the list and the entries differ at %q", name)
			}
			if !isV2MediaPath(fl.Path) {
				return fmt.Errorf("the entry %q is not allowed in a version 2 Backup", name)
			}
			listed[name] = true
			if fl.Size < 0 || fl.Size > sizeLimit(fl.Path) || uint64(fl.Size) != f.UncompressedSize64 {
				return fmt.Errorf("the entry %q has a size a Backup cannot have", name)
			}
			if !hashPattern.MatchString(fl.SHA256) {
				return fmt.Errorf("the entry %q has no checksum", name)
			}
			if total += uint64(fl.Size); total > maxTotal {
				return errors.New("the Books in the file are too large")
			}
		}
		if b.Digest != digestV2(b.DBDigest, b.Files) || len(b.History) > maxHistory {
			return fmt.Errorf("the list of Book %s does not agree with itself", b.ID)
		}
	}
	if len(dbByID) != len(ids) {
		return errors.New("studio.db has Books that the list does not name")
	}
	if len(listed) != len(a.entries) {
		return errors.New("the file has entries that its list does not name")
	}
	for i := range a.manifest.Books {
		b := &a.manifest.Books[i]
		for _, fl := range b.Files {
			if err := a.copy(ctx, io.Discard, b.ID, fl); err != nil {
				return err
			}
		}
	}
	return nil
}

func (a *Archive) extractDB(ctx context.Context, dst string, entry dbEntry) (err error) {
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := out.Close(); err == nil {
			err = cerr
		}
	}()
	r, err := a.entries[dbName].Open()
	if err != nil {
		return fmt.Errorf("%w: %q (%v)", errDamagedFile, dbName, err)
	}
	defer r.Close()
	h := sha256.New()
	src := &reading{r: reader{ctx, r}}
	n, err := io.Copy(io.MultiWriter(out, h), io.LimitReader(src, entry.Size+1))
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if src.err != nil {
			return fmt.Errorf("%w: %q (%v)", errDamagedFile, dbName, err)
		}
		return fmt.Errorf("unpack %q: %w", dbName, err)
	}
	if n != entry.Size || hex.EncodeToString(h.Sum(nil)) != entry.SHA256 {
		return fmt.Errorf("%w: %q does not match its checksum", errDamagedFile, dbName)
	}
	return out.Sync()
}

// copy unpacks one file into w and checks that it is what the list says, to the byte.
func (a *Archive) copy(ctx context.Context, w io.Writer, id string, fl file) error {
	name := bookPrefix + id + "/" + fl.Path
	r, err := a.entries[name].Open()
	if err != nil {
		return fmt.Errorf("%w: %q (%v)", errDamagedFile, name, err)
	}
	defer r.Close()
	h := sha256.New()
	src := &reading{r: reader{ctx, r}}
	// One byte more than declared is enough to know the size was wrong.
	n, err := io.Copy(io.MultiWriter(w, h), io.LimitReader(src, fl.Size+1))
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if src.err != nil {
			return fmt.Errorf("%w: %q (%v)", errDamagedFile, name, err)
		}
		return fmt.Errorf("unpack %q: %w", name, err)
	}
	if n != fl.Size || hex.EncodeToString(h.Sum(nil)) != fl.SHA256 {
		return fmt.Errorf("%w: %q does not match its checksum", errDamagedFile, name)
	}
	return nil
}

// reading remembers a failure to read, which is not a failure to write.
type reading struct {
	r   io.Reader
	err error
}

func (r *reading) Read(p []byte) (int, error) {
	n, err := r.r.Read(p)
	if err != nil && err != io.EOF {
		r.err = err
	}
	return n, err
}
