// Package folder implements the storage.Driver API over a directory confined below a storage root.
package folder

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/safari3308/audiobook/internal/disk"
	"github.com/safari3308/audiobook/internal/storage"
)

// KindID is the registered kind identifier for folder-backed storage.
const KindID = "folder"

const (
	dirPerm         = 0o700
	filePerm        = 0o600
	defaultPageSize = 1000
	tmpPrefix       = ".tmp-"
	md5Suffix       = ".md5"
	copyBufSize     = 32 << 10
	emptySHA256Hex  = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
)

var checkPayload = []byte("audiobook-storage-check")

var kind = storage.Kind{
	ID: KindID,
	Fields: []storage.Field{
		{Name: "folder", Label: "Folder", Required: true, ChangesLocation: true},
	},
}

func init() {
	k := kind
	k.Open = func(cfg storage.Config, env storage.Env) (storage.Driver, error) {
		return New(cfg, env)
	}
	storage.Register(k)
}

// Driver implements storage.Driver and storage.FreeSpace over one directory below Env.StorageRoot.
type Driver struct {
	dir      string
	root     *os.Root
	pageSize int
	// mu serializes the short rename/remove pair of an object and its .md5 sidecar, and the
	// matching Open lookup, so callers never observe a half-replaced pair.
	mu sync.RWMutex
}

// ValidName reports whether name is a single folder name (not a path, hidden name, or dot segment).
func ValidName(name string) bool {
	if name == "" || name == "." || name == ".." || strings.HasPrefix(name, ".") {
		return false
	}
	for _, r := range name {
		if r == '/' || r == '\\' || r < ' ' || r == 0x7f {
			return false
		}
	}
	return true
}

// New validates cfg and env, creates the storage root and folder if needed, and opens a confined
// handle to <env.StorageRoot>/<cfg["folder"]>. Symlinks in place of the folder are refused.
func New(cfg storage.Config, env storage.Env) (*Driver, error) {
	return newDriver(cfg, env, defaultPageSize)
}

func newDriver(cfg storage.Config, env storage.Env, pageSize int) (*Driver, error) {
	if err := kind.Validate(cfg); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(cfg["folder"])
	if !ValidName(name) {
		return nil, fmt.Errorf("storage kind %q: folder must be a single name, not a path", KindID)
	}
	if strings.TrimSpace(env.StorageRoot) == "" {
		return nil, fmt.Errorf("storage kind %q: storage root is not configured", KindID)
	}
	absRoot, err := filepath.Abs(env.StorageRoot)
	if err != nil {
		return nil, fmt.Errorf("storage kind %q: invalid storage root", KindID)
	}
	if err := os.MkdirAll(absRoot, dirPerm); err != nil {
		return nil, fmt.Errorf("storage kind %q: create storage root: %w", KindID, mapError(err))
	}
	parent, err := os.OpenRoot(absRoot)
	if err != nil {
		return nil, fmt.Errorf("storage kind %q: open storage root: %w", KindID, mapError(err))
	}
	defer parent.Close()

	if info, err := parent.Lstat(name); err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("storage kind %q: %w: folder cannot be a symbolic link", KindID, storage.ErrAccessDenied)
		}
		if !info.IsDir() {
			return nil, fmt.Errorf("storage kind %q: target is not a directory", KindID)
		}
	} else if errors.Is(err, os.ErrNotExist) {
		if err := parent.Mkdir(name, dirPerm); err != nil {
			return nil, fmt.Errorf("storage kind %q: create folder: %w", KindID, mapError(err))
		}
		disk.SyncDir(absRoot)
	} else {
		return nil, fmt.Errorf("storage kind %q: inspect folder: %w", KindID, mapError(err))
	}

	root, err := parent.OpenRoot(name)
	if err != nil {
		return nil, fmt.Errorf("storage kind %q: open folder: %w", KindID, mapError(err))
	}
	return &Driver{dir: filepath.Join(absRoot, name), root: root, pageSize: pageSize}, nil
}

// Close releases the underlying directory handle.
func (d *Driver) Close() error {
	return d.root.Close()
}

// Kind implements storage.Driver.
func (d *Driver) Kind() string { return KindID }

// FreeBytes implements storage.FreeSpace, reporting bytes available on the folder's volume.
func (d *Driver) FreeBytes(ctx context.Context) (int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, mapError(err)
	}
	n, err := disk.Free(d.dir)
	if err != nil {
		return 0, mapError(err)
	}
	if n > math.MaxInt64 {
		return math.MaxInt64, nil
	}
	return int64(n), nil
}

// List implements storage.Driver, delivering objects in non-empty pages of up to pageSize.
// MD5 values are read from sidecar files kept beside objects, without reading object contents.
func (d *Driver) List(ctx context.Context, prefix string, fn func(page []storage.Object) error) error {
	if !storage.ValidPrefix(prefix) {
		return storage.ErrInvalidKey
	}
	if err := ctx.Err(); err != nil {
		return mapError(err)
	}
	startDir := walkStart(prefix)
	if _, err := d.root.Stat(startDir); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return mapError(err)
	}

	fsys := d.root.FS()
	page := make([]storage.Object, 0, d.pageSize)
	var callbackErr error
	err := fs.WalkDir(fsys, startDir, func(p string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if p == "." {
			return nil
		}
		base := entry.Name()
		if entry.IsDir() {
			if strings.HasPrefix(base, tmpPrefix) {
				return fs.SkipDir
			}
			return nil
		}
		if strings.HasPrefix(base, tmpPrefix) || strings.HasSuffix(base, md5Suffix) {
			return nil
		}
		if !strings.HasPrefix(p, prefix) {
			return nil
		}
		obj, ok, err := d.statObject(p)
		if err != nil {
			return err
		}
		if !ok {
			return nil
		}
		page = append(page, obj)
		if len(page) == d.pageSize {
			if err := fn(page); err != nil {
				callbackErr = err
				return err
			}
			page = make([]storage.Object, 0, d.pageSize)
		}
		return nil
	})
	if callbackErr != nil {
		return callbackErr
	}
	if err != nil {
		return mapError(err)
	}
	if err := ctx.Err(); err != nil {
		return mapError(err)
	}
	if len(page) > 0 {
		return fn(page)
	}
	return nil
}

// statObject snapshots Object metadata consistently under d.mu.RLock. If the sidecar is missing or
// invalid, it hashes the opened file descriptor itself so Size, LastModified, and MD5 share one inode.
func (d *Driver) statObject(p string) (storage.Object, bool, error) {
	d.mu.RLock()
	info, err := d.root.Stat(p)
	if err != nil {
		d.mu.RUnlock()
		if errors.Is(err, os.ErrNotExist) {
			return storage.Object{}, false, nil
		}
		return storage.Object{}, false, err
	}
	if info.IsDir() {
		d.mu.RUnlock()
		return storage.Object{}, false, nil
	}
	if sum := d.readSidecar(p, info.Size()); sum != "" {
		d.mu.RUnlock()
		return storage.Object{
			Key:          p,
			Size:         info.Size(),
			MD5:          sum,
			LastModified: info.ModTime().UTC(),
		}, true, nil
	}
	f, err := d.root.Open(p)
	d.mu.RUnlock()
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return storage.Object{}, false, nil
		}
		return storage.Object{}, false, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return storage.Object{}, false, err
	}
	if fi.IsDir() {
		return storage.Object{}, false, nil
	}
	sum, err := hashFile(f)
	if err != nil {
		return storage.Object{}, false, err
	}
	return storage.Object{
		Key:          p,
		Size:         fi.Size(),
		MD5:          sum,
		LastModified: fi.ModTime().UTC(),
	}, true, nil
}

func walkStart(prefix string) string {
	if prefix == "" {
		return "."
	}
	if strings.HasSuffix(prefix, "/") {
		return strings.TrimSuffix(prefix, "/")
	}
	dir := path.Dir(prefix)
	if dir == "" {
		return "."
	}
	return dir
}

// Open implements storage.Driver. The returned Object always carries the full object size.
func (d *Driver) Open(ctx context.Context, key string, r *storage.Range) (io.ReadCloser, storage.Object, error) {
	if !validObjectKey(key) {
		return nil, storage.Object{}, storage.ErrInvalidKey
	}
	if err := ctx.Err(); err != nil {
		return nil, storage.Object{}, mapError(err)
	}

	d.mu.RLock()
	f, err := d.root.Open(key)
	if err != nil {
		d.mu.RUnlock()
		return nil, storage.Object{}, mapError(err)
	}
	info, err := f.Stat()
	if err != nil {
		d.mu.RUnlock()
		_ = f.Close()
		return nil, storage.Object{}, mapError(err)
	}
	if info.IsDir() {
		d.mu.RUnlock()
		_ = f.Close()
		return nil, storage.Object{}, storage.ErrNotFound
	}
	sum := d.readSidecar(key, info.Size())
	d.mu.RUnlock()

	if sum == "" {
		// Hash the already-open file descriptor so concurrent deletes or replacements cannot mismatch.
		var herr error
		sum, herr = hashFile(f)
		if herr != nil {
			_ = f.Close()
			return nil, storage.Object{}, mapError(herr)
		}
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			_ = f.Close()
			return nil, storage.Object{}, mapError(err)
		}
	}

	start, length, err := r.Resolve(info.Size())
	if err != nil {
		_ = f.Close()
		return nil, storage.Object{}, err
	}
	var reader io.Reader = f
	if r != nil {
		if start > 0 {
			if _, err := f.Seek(start, io.SeekStart); err != nil {
				_ = f.Close()
				return nil, storage.Object{}, mapError(err)
			}
		}
		reader = io.LimitReader(f, length)
	}
	return &rangeReadCloser{r: reader, c: f}, storage.Object{
		Key:          key,
		Size:         info.Size(),
		MD5:          sum,
		LastModified: info.ModTime().UTC(),
	}, nil
}

type rangeReadCloser struct {
	r io.Reader
	c io.Closer
}

func (rc *rangeReadCloser) Read(p []byte) (int, error) { return rc.r.Read(p) }
func (rc *rangeReadCloser) Close() error               { return rc.c.Close() }

// Put implements storage.Driver, writing atomically via temp files in the same directory.
func (d *Driver) Put(ctx context.Context, key string, data []byte, _ string) error {
	if !validObjectKey(key) {
		return storage.ErrInvalidKey
	}
	if err := ctx.Err(); err != nil {
		return mapError(err)
	}
	_, err := d.writeAtomic(ctx, key, bytes.NewReader(data), int64(len(data)), "")
	return err
}

// PutStream implements storage.Driver, checking exact size and SHA-256 before renaming into place.
func (d *Driver) PutStream(ctx context.Context, key string, r io.Reader, size int64, sha256Hex, _ string) (storage.Object, error) {
	if !validObjectKey(key) {
		return storage.Object{}, storage.ErrInvalidKey
	}
	if size < 0 || !storage.ValidSHA256(sha256Hex) {
		return storage.Object{}, storage.ErrRefusedContent
	}
	if err := ctx.Err(); err != nil {
		return storage.Object{}, mapError(err)
	}
	if size == 0 && sha256Hex != emptySHA256Hex {
		return storage.Object{}, fmt.Errorf("%w: sha256 mismatch", storage.ErrRefusedContent)
	}
	return d.writeAtomic(ctx, key, r, size, sha256Hex)
}

func (d *Driver) writeAtomic(ctx context.Context, key string, r io.Reader, wantSize int64, wantSHA string) (storage.Object, error) {
	parent := path.Dir(key)
	token := randomHex(8)
	tmpData := joinParent(parent, tmpPrefix+token+".data")
	tmpMeta := joinParent(parent, tmpPrefix+token+md5Suffix)
	cleanup := func() {
		_ = d.root.Remove(tmpData)
		_ = d.root.Remove(tmpMeta)
	}

	// Hold RLock while creating parent and tmpData so Delete.pruneEmptyDirs cannot remove parent in between.
	d.mu.RLock()
	if parent != "." {
		if err := d.root.MkdirAll(parent, dirPerm); err != nil {
			d.mu.RUnlock()
			return storage.Object{}, mapError(err)
		}
	}
	f, err := d.root.OpenFile(tmpData, os.O_CREATE|os.O_EXCL|os.O_WRONLY, filePerm)
	d.mu.RUnlock()
	if err != nil {
		return storage.Object{}, mapError(err)
	}

	md := md5.New()
	sha := sha256.New()
	buf := make([]byte, copyBufSize)
	var written int64
	for written < wantSize {
		if err := ctx.Err(); err != nil {
			_ = f.Close()
			cleanup()
			return storage.Object{}, mapError(err)
		}
		chunk := buf
		if rem := wantSize - written; rem < int64(len(chunk)) {
			chunk = buf[:rem]
		}
		n, rerr := r.Read(chunk)
		if n > 0 {
			if _, werr := f.Write(chunk[:n]); werr != nil {
				_ = f.Close()
				cleanup()
				return storage.Object{}, mapError(werr)
			}
			md.Write(chunk[:n])
			if wantSHA != "" {
				sha.Write(chunk[:n])
			}
			written += int64(n)
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			_ = f.Close()
			cleanup()
			return storage.Object{}, mapError(rerr)
		}
	}

	if written != wantSize {
		_ = f.Close()
		cleanup()
		return storage.Object{}, fmt.Errorf("%w: stream ended early", storage.ErrRefusedContent)
	}
	if wantSHA != "" {
		// Reject any trailing bytes beyond wantSize.
		var peek [1]byte
		for {
			n, rerr := r.Read(peek[:])
			if n > 0 {
				_ = f.Close()
				cleanup()
				return storage.Object{}, fmt.Errorf("%w: stream longer than declared size", storage.ErrRefusedContent)
			}
			if rerr == io.EOF {
				break
			}
			if rerr != nil {
				_ = f.Close()
				cleanup()
				return storage.Object{}, mapError(rerr)
			}
		}
		if hex.EncodeToString(sha.Sum(nil)) != wantSHA {
			_ = f.Close()
			cleanup()
			return storage.Object{}, fmt.Errorf("%w: sha256 mismatch", storage.ErrRefusedContent)
		}
	}

	if err := f.Sync(); err != nil {
		_ = f.Close()
		cleanup()
		return storage.Object{}, mapError(err)
	}
	if err := f.Close(); err != nil {
		cleanup()
		return storage.Object{}, mapError(err)
	}

	sum := hex.EncodeToString(md.Sum(nil))
	if err := d.writeTempFile(tmpMeta, []byte(fmt.Sprintf("%d %s\n", wantSize, sum))); err != nil {
		cleanup()
		return storage.Object{}, mapError(err)
	}

	d.mu.Lock()
	if err := d.root.Rename(tmpData, key); err != nil {
		d.mu.Unlock()
		cleanup()
		return storage.Object{}, mapError(err)
	}
	if err := d.root.Rename(tmpMeta, key+md5Suffix); err != nil {
		d.mu.Unlock()
		_ = d.root.Remove(tmpMeta)
		return storage.Object{}, mapError(err)
	}
	info, statErr := d.root.Stat(key)
	d.mu.Unlock()

	disk.SyncDir(d.absPath(parent))

	mod := time.Now().UTC()
	if statErr == nil {
		mod = info.ModTime().UTC()
	}
	return storage.Object{Key: key, Size: wantSize, MD5: sum, LastModified: mod}, nil
}

func (d *Driver) writeTempFile(name string, data []byte) error {
	f, err := d.root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, filePerm)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// Delete implements storage.Driver. Deleting a missing key returns nil.
func (d *Driver) Delete(ctx context.Context, key string) error {
	if !validObjectKey(key) {
		return storage.ErrInvalidKey
	}
	if err := ctx.Err(); err != nil {
		return mapError(err)
	}
	d.mu.Lock()
	err := d.root.Remove(key)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		d.mu.Unlock()
		return mapError(err)
	}
	metaErr := d.root.Remove(key + md5Suffix)
	if metaErr != nil && !errors.Is(metaErr, os.ErrNotExist) {
		d.mu.Unlock()
		return mapError(metaErr)
	}
	d.pruneEmptyDirs(path.Dir(key))
	d.mu.Unlock()

	disk.SyncDir(d.absPath(path.Dir(key)))
	return nil
}

func (d *Driver) pruneEmptyDirs(dir string) {
	for dir != "." && dir != "" && dir != "/" {
		if err := d.root.Remove(dir); err != nil {
			return
		}
		dir = path.Dir(dir)
	}
}

// Check implements storage.Driver by verifying directory access and a write/read/delete probe.
func (d *Driver) Check(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return &storage.CheckError{Step: storage.CheckStepConnect, Err: mapError(err)}
	}
	if info, err := d.root.Stat("."); err != nil || !info.IsDir() {
		if err == nil {
			err = storage.ErrUnavailable
		}
		return &storage.CheckError{Step: storage.CheckStepConnect, Err: mapError(err)}
	}
	key := storage.CheckPrefix + randomHex(16)
	if err := d.Put(ctx, key, checkPayload, "application/octet-stream"); err != nil {
		return &storage.CheckError{Step: storage.CheckStepWrite, Err: err}
	}
	rc, _, err := d.Open(ctx, key, nil)
	if err != nil {
		_ = d.Delete(ctx, key)
		return &storage.CheckError{Step: storage.CheckStepRead, Err: err}
	}
	got, err := io.ReadAll(io.LimitReader(rc, int64(len(checkPayload)+1)))
	_ = rc.Close()
	if err != nil {
		_ = d.Delete(ctx, key)
		return &storage.CheckError{Step: storage.CheckStepRead, Err: mapError(err)}
	}
	if !bytes.Equal(got, checkPayload) {
		_ = d.Delete(ctx, key)
		return &storage.CheckError{Step: storage.CheckStepRead, Err: storage.ErrRefusedContent}
	}
	if err := d.Delete(ctx, key); err != nil {
		return &storage.CheckError{Step: storage.CheckStepDelete, Err: err}
	}
	return nil
}

func (d *Driver) readSidecar(key string, wantSize int64) string {
	data, err := d.root.ReadFile(key + md5Suffix)
	if err != nil {
		return ""
	}
	sizeStr, sum, ok := strings.Cut(strings.TrimSpace(string(data)), " ")
	if !ok || len(sum) != 32 {
		return ""
	}
	size, err := strconv.ParseInt(sizeStr, 10, 64)
	if err != nil || size != wantSize {
		return ""
	}
	for i := range len(sum) {
		c := sum[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return ""
		}
	}
	return sum
}

func hashFile(f *os.File) (string, error) {
	h := md5.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// validObjectKey extends storage.ValidKey by rejecting segments reserved for temp files and MD5 sidecars.
func validObjectKey(key string) bool {
	if !storage.ValidKey(key) {
		return false
	}
	for seg := range strings.SplitSeq(key, "/") {
		if strings.HasPrefix(seg, tmpPrefix) || strings.HasSuffix(seg, md5Suffix) {
			return false
		}
	}
	return true
}

func (d *Driver) absPath(rel string) string {
	if rel == "." || rel == "" {
		return d.dir
	}
	return filepath.Join(d.dir, filepath.FromSlash(rel))
}

func joinParent(parent, name string) string {
	if parent == "." || parent == "" {
		return name
	}
	return parent + "/" + name
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func mapError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, storage.ErrNotFound) ||
		errors.Is(err, storage.ErrRefusedContent) ||
		errors.Is(err, storage.ErrUnavailable) ||
		errors.Is(err, storage.ErrAccessDenied) ||
		errors.Is(err, storage.ErrInvalidRange) ||
		errors.Is(err, storage.ErrInvalidKey) {
		return err
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("%w: %w", storage.ErrUnavailable, err)
	}
	if errors.Is(err, os.ErrNotExist) {
		return storage.ErrNotFound
	}
	if errors.Is(err, os.ErrPermission) || strings.Contains(err.Error(), "escapes from parent") {
		return storage.ErrAccessDenied
	}
	return storage.ErrUnavailable
}

var (
	_ storage.Driver    = (*Driver)(nil)
	_ storage.FreeSpace = (*Driver)(nil)
)
