package backup

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"regexp"
	"strings"

	"github.com/safari3308/audiobook/internal/book"
)

// Archive is a Backup that was checked from end to end.
type Archive struct {
	f        *os.File
	manifest manifest
	entries  map[string]*zip.File // by entry name
}

// Close closes the file.
func (a *Archive) Close() error { return a.f.Close() }

var errDamagedFile = errors.New("the file is damaged or cut off, or is not a Backup")

var hashPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

// Open reads a Backup and checks all of it: every name, size and hash. The file is treated as hostile. It only
// reads.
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
	defer func() {
		if err != nil {
			_ = f.Close()
		}
	}()
	zr, err := zip.NewReader(f, info.Size())
	// ErrInsecurePath comes with a reader; the names are checked below.
	if err != nil && !errors.Is(err, zip.ErrInsecurePath) {
		return nil, fmt.Errorf("%w (%v)", errDamagedFile, err)
	}
	a := &Archive{f: f, entries: map[string]*zip.File{}}
	if err := a.index(zr.File); err != nil {
		return nil, err
	}
	if err := a.readManifest(ctx); err != nil {
		return nil, err
	}
	if err := a.check(ctx); err != nil {
		return nil, err
	}
	return a, nil
}

// index refuses entries that no Backup has, before any of them is read.
func (a *Archive) index(files []*zip.File) error {
	if len(files) > maxFiles+1 {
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
		if f.Name != manifestName {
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

// check holds the list against the entries and reads every one of them.
func (a *Archive) check(ctx context.Context) error {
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
