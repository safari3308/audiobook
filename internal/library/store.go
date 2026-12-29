package library

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	dirPerm     = 0o700
	filePerm    = 0o600
	stagingName = ".staging"
	filesName   = "files.json"
	stagingTTL  = 24 * time.Hour
)

// Store is Hosting's library on disk: `<dir>/<book-id>/` per published Book.
type Store struct {
	dir string
	now func() time.Time

	mu    sync.Mutex
	locks map[string]*sync.Mutex
	// cache holds the parsed JSON of published Books, megabytes for a long one. Callers share it read-only.
	cache map[string]cachedInfo
}

// cachedInfo is valid while book.json is the file it was read from. Every commit writes a new file, also one
// made by another process, such as storage migrate, so nothing has to invalidate it.
type cachedInfo struct {
	from os.FileInfo
	info Info
}

func (c cachedInfo) validFor(st os.FileInfo) bool {
	return c.from != nil && os.SameFile(c.from, st) && c.from.ModTime().Equal(st.ModTime()) && c.from.Size() == st.Size()
}

// NewStore creates the library directory, restores an interrupted swap and removes stale leftovers.
func NewStore(dir string) (*Store, error) {
	if err := os.MkdirAll(filepath.Join(dir, stagingName), dirPerm); err != nil {
		return nil, fmt.Errorf("create library: %w", err)
	}
	s := &Store{dir: dir, now: time.Now, locks: map[string]*sync.Mutex{}, cache: map[string]cachedInfo{}}
	s.recover()
	return s, nil
}

// recover finishes or undoes a swap that a crash interrupted, and drops stale staging.
func (s *Store) recover() {
	entries, _ := os.ReadDir(s.dir)
	for _, e := range entries {
		name := e.Name()
		switch {
		case strings.HasPrefix(name, ".new-"), strings.HasPrefix(name, ".del-"):
			_ = os.RemoveAll(filepath.Join(s.dir, name))
		case strings.HasPrefix(name, ".old-"):
			id := strings.TrimPrefix(name, ".old-")
			if _, err := os.Stat(filepath.Join(s.dir, id)); err != nil && ValidID(id) {
				_ = os.Rename(filepath.Join(s.dir, name), filepath.Join(s.dir, id))
			} else {
				_ = os.RemoveAll(filepath.Join(s.dir, name))
			}
		}
	}
	staged, _ := os.ReadDir(filepath.Join(s.dir, stagingName))
	for _, e := range staged {
		if info, err := e.Info(); err == nil && s.now().Sub(info.ModTime()) > stagingTTL {
			_ = os.RemoveAll(filepath.Join(s.dir, stagingName, e.Name()))
		}
	}
}

func (s *Store) lock(id string) func() {
	s.mu.Lock()
	l, ok := s.locks[id]
	if !ok {
		l = &sync.Mutex{}
		s.locks[id] = l
	}
	s.mu.Unlock()
	l.Lock()
	return l.Unlock
}

func (s *Store) bookDir(id string) string    { return filepath.Join(s.dir, id) }
func (s *Store) stagingDir(id string) string { return filepath.Join(s.dir, stagingName, id) }

// stagedPath is where an uploaded file waits for its commit. It is named by its hash, and Put gives it that
// name only after checking the content, so Plan and Commit never hash a staged file again: for a long Book
// that would take minutes, longer than a proxy in front of Hosting keeps a request open.
func (s *Store) stagedPath(id, sha string) string { return filepath.Join(s.stagingDir(id), sha) }

// isStaged reports whether f was uploaded. The size also catches a file cut short by a power loss.
func (s *Store) isStaged(id string, f File) bool {
	st, err := os.Lstat(s.stagedPath(id, f.SHA256))
	return err == nil && st.Mode().IsRegular() && st.Size() == f.Size
}

// Get returns a published Book with its files.
func (s *Store) Get(id string) (Info, error) {
	if !ValidID(id) {
		return Info{}, ErrNotFound
	}
	defer s.lock(id)()
	return s.read(id)
}

// read returns a Book from the cache or from disk. The caller holds the Book's lock.
func (s *Store) read(id string) (Info, error) {
	st, err := os.Stat(filepath.Join(s.bookDir(id), "book.json"))
	s.mu.Lock()
	hit := s.cache[id]
	if err != nil {
		delete(s.cache, id) // unpublished
	}
	s.mu.Unlock()
	if err == nil && hit.validFor(st) {
		return hit.info, nil
	}
	var m Manifest
	if err := readJSON(filepath.Join(s.bookDir(id), "book.json"), &m); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Info{}, ErrNotFound
		}
		return Info{}, err
	}
	var files []File
	if err := readJSON(filepath.Join(s.bookDir(id), filesName), &files); err != nil {
		return Info{}, err
	}
	info := infoOf(record{Manifest: m, Files: files})
	s.mu.Lock()
	s.cache[id] = cachedInfo{from: st, info: info}
	s.mu.Unlock()
	return info, nil
}

// List returns published Books, newest first.
func (s *Store) List() ([]Summary, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, err
	}
	out := []Summary{}
	for _, e := range entries {
		if !e.IsDir() || !ValidID(e.Name()) {
			continue
		}
		if info, err := s.Get(e.Name()); err == nil {
			out = append(out, info.Summary)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].PublishedAt.After(out[j].PublishedAt) })
	return out, nil
}

// PlanResult tells Studio which files to upload.
type PlanResult struct {
	Exists bool     `json:"exists"`
	Need   []string `json:"need"`
	// Uploads is set by backends with direct upload; the key is a path in Need.
	Uploads map[string]Upload `json:"uploads,omitempty"`
}

// ExistsError carries the details of a Book that would be overwritten.
type ExistsError struct{ Existing Summary }

func (e *ExistsError) Error() string { return ErrExists.Error() }
func (e *ExistsError) Unwrap() error { return ErrExists }

// Plan compares the wanted files with what is live and staged.
func (s *Store) Plan(id string, files []File, overwrite bool, storage string) (PlanResult, error) {
	if err := onlyMain(storage); err != nil {
		return PlanResult{}, err
	}
	if !ValidID(id) {
		return PlanResult{}, fmt.Errorf("%w: bad book id", ErrInvalid)
	}
	if err := ValidateFiles(files); err != nil {
		return PlanResult{}, err
	}
	defer s.lock(id)()
	res := PlanResult{Need: []string{}}
	live := map[string]string{}
	if info, err := s.read(id); err == nil {
		res.Exists = true
		if !overwrite {
			return PlanResult{}, &ExistsError{Existing: info.Summary}
		}
		for _, f := range info.Files {
			live[f.Path] = f.SHA256
		}
	} else if !errors.Is(err, ErrNotFound) {
		return PlanResult{}, err
	}
	for _, f := range files {
		if live[f.Path] == f.SHA256 {
			continue
		}
		if s.isStaged(id, f) {
			continue
		}
		res.Need = append(res.Need, f.Path)
	}
	return res, nil
}

// Put stores one uploaded file in staging after checking its hash. The Book is locked only for the rename, so
// Listeners can use a published Book while a slow upload replaces it.
func (s *Store) Put(id, path, sha string, body io.Reader) error {
	limit := MaxBytes(path)
	if !ValidID(id) || limit == 0 || !ValidHash(sha) {
		return fmt.Errorf("%w: bad book id, path or hash", ErrInvalid)
	}
	if err := os.MkdirAll(s.stagingDir(id), dirPerm); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.stagingDir(id), ".upload-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, h), io.LimitReader(body, limit+1))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if n > limit {
		return fmt.Errorf("%w: %q is larger than %d bytes", ErrInvalid, path, limit)
	}
	if hex.EncodeToString(h.Sum(nil)) != sha {
		return fmt.Errorf("%w: the upload of %q does not match its hash", ErrInvalid, path)
	}
	if err := os.Chmod(tmp.Name(), filePerm); err != nil {
		return err
	}
	defer s.lock(id)()
	return os.Rename(tmp.Name(), s.stagedPath(id, sha))
}

// Commit builds the new Book folder from staged and live files and swaps it in.
func (s *Store) Commit(id string, m Manifest, files []File, overwrite bool, storage string) (Summary, error) {
	if err := onlyMain(storage); err != nil {
		return Summary{}, err
	}
	if !ValidID(id) || m.ID != id {
		return Summary{}, fmt.Errorf("%w: manifest id does not match the book id", ErrInvalid)
	}
	if err := ValidateFiles(files); err != nil {
		return Summary{}, err
	}
	if err := ValidateManifest(m, files); err != nil {
		return Summary{}, err
	}
	defer s.lock(id)()

	live := map[string]File{}
	if info, err := s.read(id); err == nil {
		if !overwrite {
			return Summary{}, &ExistsError{Existing: info.Summary}
		}
		for _, f := range info.Files {
			live[f.Path] = f
		}
	}
	newDir := filepath.Join(s.dir, ".new-"+id)
	_ = os.RemoveAll(newDir)
	if err := os.MkdirAll(newDir, dirPerm); err != nil {
		return Summary{}, err
	}
	ok := false
	defer func() {
		if !ok {
			_ = os.RemoveAll(newDir)
		}
	}()

	for _, f := range files {
		dst := filepath.Join(newDir, filepath.FromSlash(f.Path))
		if err := os.MkdirAll(filepath.Dir(dst), dirPerm); err != nil {
			return Summary{}, err
		}
		switch {
		case s.isStaged(id, f):
			if err := linkOrCopy(s.stagedPath(id, f.SHA256), dst); err != nil {
				return Summary{}, err
			}
		case live[f.Path].SHA256 == f.SHA256 && live[f.Path].Size == f.Size && live[f.Path].Path != "":
			if err := linkOrCopy(filepath.Join(s.bookDir(id), filepath.FromSlash(f.Path)), dst); err != nil {
				return Summary{}, err
			}
		default:
			return Summary{}, fmt.Errorf("%w: %q was not uploaded", ErrConflict, f.Path)
		}
	}

	m.PublishedAt = s.now().UTC()
	if err := writeJSON(filepath.Join(newDir, "book.json"), m); err != nil {
		return Summary{}, err
	}
	if err := writeJSON(filepath.Join(newDir, filesName), files); err != nil {
		return Summary{}, err
	}

	liveDir, oldDir := s.bookDir(id), filepath.Join(s.dir, ".old-"+id)
	_ = os.RemoveAll(oldDir)
	hadLive := false
	if _, err := os.Stat(liveDir); err == nil {
		hadLive = true
		if err := os.Rename(liveDir, oldDir); err != nil {
			return Summary{}, err
		}
	}
	if err := os.Rename(newDir, liveDir); err != nil {
		if hadLive {
			_ = os.Rename(oldDir, liveDir)
		}
		return Summary{}, err
	}
	ok = true
	_ = os.RemoveAll(oldDir)
	_ = os.RemoveAll(s.stagingDir(id))
	return Summary{ID: m.ID, Title: m.Title, PublishedAt: m.PublishedAt, DurationSeconds: m.DurationSeconds}, nil
}

// Delete unpublishes a Book and drops its staging.
func (s *Store) Delete(id string) error {
	if !ValidID(id) {
		return ErrNotFound
	}
	defer s.lock(id)()
	_ = os.RemoveAll(s.stagingDir(id))
	liveDir := s.bookDir(id)
	if _, err := os.Stat(liveDir); err != nil {
		return ErrNotFound
	}
	s.mu.Lock()
	delete(s.cache, id)
	s.mu.Unlock()
	trash := filepath.Join(s.dir, ".del-"+id) // recovery only removes .del-, never restores it
	_ = os.RemoveAll(trash)
	if err := os.Rename(liveDir, trash); err != nil {
		return err
	}
	return os.RemoveAll(trash)
}

func linkOrCopy(src, dst string) error {
	if err := os.Link(src, dst); err == nil {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, filePerm)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, filePerm)
}

func readJSON(path string, v any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, v)
}

// Open reads one file of a published Book.
func (s *Store) Open(id, path string) (io.ReadCloser, error) {
	loc, err := s.Locate(id, path)
	if err != nil {
		return nil, err
	}
	return os.Open(loc.Path)
}

// Locate returns the local path of a published file. Commit puts exactly the listed files in the Book folder
// (MaxBytes rejects book.json and files.json), so the folder answers for the list: a player asks for many
// ranges, and parsing the list of a long Book for each would be slow.
func (s *Store) Locate(id, path string) (Location, error) {
	if !ValidID(id) || MaxBytes(path) == 0 {
		return Location{}, ErrNotFound
	}
	defer s.lock(id)()
	abs := filepath.Join(s.bookDir(id), filepath.FromSlash(path))
	if st, err := os.Lstat(abs); err != nil || !st.Mode().IsRegular() {
		return Location{}, ErrNotFound
	}
	return Location{Path: abs}, nil
}

// GC has nothing to do on the filesystem: unpublish and commit remove what they replace.
func (s *Store) GC(context.Context) error { return nil }

// GCRequested never receives.
func (s *Store) GCRequested() <-chan struct{} { return nil }

// Stats reports the backend kind.
func (s *Store) Stats() Stats { return Stats{Kind: "fs"} }

// onlyMain refuses a wish for a further Storage: the filesystem has none.
func onlyMain(storage string) error {
	if storageName(storage) != "" {
		return storageError(storage, "is not configured")
	}
	return nil
}
