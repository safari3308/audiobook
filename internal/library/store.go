package library

import (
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
}

// NewStore creates the library directory, restores an interrupted swap and removes stale leftovers.
func NewStore(dir string) (*Store, error) {
	if err := os.MkdirAll(filepath.Join(dir, stagingName), dirPerm); err != nil {
		return nil, fmt.Errorf("create library: %w", err)
	}
	s := &Store{dir: dir, now: time.Now, locks: map[string]*sync.Mutex{}}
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

// Get returns a published Book with its files.
func (s *Store) Get(id string) (Info, error) {
	if !ValidID(id) {
		return Info{}, ErrNotFound
	}
	defer s.lock(id)()
	return s.read(id)
}

func (s *Store) read(id string) (Info, error) {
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
	return Info{Summary: Summary{ID: m.ID, Title: m.Title, PublishedAt: m.PublishedAt, DurationSeconds: m.DurationSeconds}, Manifest: m, Files: files}, nil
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
func (s *Store) Plan(id string, files []File, overwrite bool) (PlanResult, error) {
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
		if h, size, err := hashFile(filepath.Join(s.stagingDir(id), filepath.FromSlash(f.Path))); err == nil && h == f.SHA256 && size == f.Size {
			continue
		}
		res.Need = append(res.Need, f.Path)
	}
	return res, nil
}

// Put stores one uploaded file in staging after checking its hash.
func (s *Store) Put(id, path, sha string, body io.Reader) error {
	limit := MaxBytes(path)
	if !ValidID(id) || limit == 0 || !ValidHash(sha) {
		return fmt.Errorf("%w: bad book id, path or hash", ErrInvalid)
	}
	defer s.lock(id)()
	dst := filepath.Join(s.stagingDir(id), filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(dst), dirPerm); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".upload-*")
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
	return os.Rename(tmp.Name(), dst)
}

// Commit builds the new Book folder from staged and live files and swaps it in.
func (s *Store) Commit(id string, m Manifest, files []File, overwrite bool) (Summary, error) {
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
		staged := filepath.Join(s.stagingDir(id), filepath.FromSlash(f.Path))
		switch {
		case fileHasHash(staged, f):
			if err := linkOrCopy(staged, dst); err != nil {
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
	trash := filepath.Join(s.dir, ".del-"+id) // recovery only removes .del-, never restores it
	_ = os.RemoveAll(trash)
	if err := os.Rename(liveDir, trash); err != nil {
		return err
	}
	return os.RemoveAll(trash)
}

func fileHasHash(path string, f File) bool {
	h, size, err := hashFile(path)
	return err == nil && h == f.SHA256 && size == f.Size
}

func hashFile(path string) (string, int64, error) {
	fh, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer fh.Close()
	h := sha256.New()
	n, err := io.Copy(h, fh)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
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

// Locate returns the local path of a published file. Only files listed for the Book are served.
func (s *Store) Locate(id, path string) (Location, error) {
	if !ValidID(id) || MaxBytes(path) == 0 {
		return Location{}, ErrNotFound
	}
	info, err := s.Get(id)
	if err != nil {
		return Location{}, err
	}
	for _, f := range info.Files {
		if f.Path == path {
			return Location{Path: filepath.Join(s.bookDir(id), filepath.FromSlash(path))}, nil
		}
	}
	return Location{}, ErrNotFound
}

// GC has nothing to do on the filesystem: unpublish and commit remove what they replace.
func (s *Store) GC() error { return nil }

// Stats reports the backend kind.
func (s *Store) Stats() Stats { return Stats{Kind: "fs"} }
