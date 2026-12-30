package library

import (
	"context"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/safari3308/audiobook/internal/disk"
	"github.com/safari3308/audiobook/internal/storage"
	"github.com/safari3308/audiobook/internal/storage/folder"
)

const (
	fsTmpPrefix = ".tmp-"
	fsMD5Suffix = ".md5"
)

// FSMigrateResult reports what MigrateFSLayout did.
type FSMigrateResult struct {
	Books   int
	Removed int
}

// FSMigrateOption configures MigrateFSLayout (used by tests to inject failures and step hooks).
type FSMigrateOption func(*fsMigrator)

type fsMigrator struct {
	link   func(oldpath, newpath string) error
	rename func(oldpath, newpath string) error
	hook   func(step, id, name string) error
}

// WithFSLink overrides os.Link (for tests exercising the rename fallback).
func WithFSLink(fn func(oldpath, newpath string) error) FSMigrateOption {
	return func(m *fsMigrator) { m.link = fn }
}

// WithFSRename overrides os.Rename for blob placement (for tests exercising cross-device fallback).
func WithFSRename(fn func(oldpath, newpath string) error) FSMigrateOption {
	return func(m *fsMigrator) { m.rename = fn }
}

// WithFSMigrateHook calls fn at each step boundary; returning an error stops the migration cleanly
// so a subsequent call can resume. Steps: "before_blob", "after_blob", "after_sidecar",
// "before_record", "after_record", "before_remove", "after_remove".
func WithFSMigrateHook(fn func(step, id, name string) error) FSMigrateOption {
	return func(m *fsMigrator) { m.hook = fn }
}

func (m *fsMigrator) step(step, id, name string) error {
	if m.hook == nil {
		return nil
	}
	return m.hook(step, id, name)
}

// MigrateFSLayout converts a legacy filesystem Library under oldLibDir (<id>/book.json, files.json,
// and package files) to the content-addressed folder layout under <storageRoot>/<folderName>.
//
// Per Book, it hard-links each file into blobs/<sha256> (falling back to rename when hard links are
// not possible, and to a verified copy on cross-device rename), writes its .md5 sidecar, and then
// writes books/<id>/book.json. A Book counts as carried over once its record exists. Old folders are
// removed only after all records exist. Interrupted runs resume safely on the next call.
func MigrateFSLayout(oldLibDir, storageRoot, folderName string, opts ...FSMigrateOption) (FSMigrateResult, error) {
	m := &fsMigrator{link: os.Link, rename: os.Rename}
	for _, opt := range opts {
		opt(m)
	}
	if !folder.ValidName(folderName) {
		return FSMigrateResult{}, fmt.Errorf("invalid folder storage name %q", folderName)
	}
	info, err := os.Lstat(oldLibDir)
	if errors.Is(err, os.ErrNotExist) {
		return FSMigrateResult{}, nil
	}
	if err != nil {
		return FSMigrateResult{}, fmt.Errorf("inspect legacy library: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return FSMigrateResult{}, fmt.Errorf("legacy library cannot be a symbolic link")
	}
	if !info.IsDir() {
		return FSMigrateResult{}, fmt.Errorf("legacy library path is not a directory")
	}

	entries, err := os.ReadDir(oldLibDir)
	if err != nil {
		return FSMigrateResult{}, fmt.Errorf("read legacy library: %w", err)
	}
	// Restore interrupted legacy Store.Commit swaps (.old-<id> -> <id>) before classifying leftovers.
	recovered := false
	for _, e := range entries {
		name := e.Name()
		if e.Type()&os.ModeSymlink != 0 || !e.IsDir() || !strings.HasPrefix(name, ".old-") {
			continue
		}
		id := strings.TrimPrefix(name, ".old-")
		if !ValidID(id) {
			continue
		}
		if _, err := os.Lstat(filepath.Join(oldLibDir, id)); errors.Is(err, os.ErrNotExist) {
			if err := os.Rename(filepath.Join(oldLibDir, name), filepath.Join(oldLibDir, id)); err != nil {
				return FSMigrateResult{}, fmt.Errorf("recover legacy book %q: %w", id, err)
			}
			recovered = true
		}
	}
	if recovered {
		disk.SyncDir(oldLibDir)
		entries, err = os.ReadDir(oldLibDir)
		if err != nil {
			return FSMigrateResult{}, fmt.Errorf("read legacy library: %w", err)
		}
	}
	var bookIDs, leftovers []string
	for _, e := range entries {
		name := e.Name()
		if e.Type()&os.ModeSymlink != 0 {
			if ValidID(name) {
				return FSMigrateResult{}, fmt.Errorf("legacy book %q cannot be a symbolic link", name)
			}
			continue
		}
		if !e.IsDir() {
			continue
		}
		switch {
		case ValidID(name):
			bookIDs = append(bookIDs, name)
		case name == stagingName || strings.HasPrefix(name, ".new-") || strings.HasPrefix(name, ".old-") || strings.HasPrefix(name, ".del-"):
			leftovers = append(leftovers, name)
		}
	}
	slices.Sort(bookIDs)
	slices.Sort(leftovers)

	if len(bookIDs) == 0 && len(leftovers) == 0 {
		if len(entries) == 0 {
			_ = os.Remove(oldLibDir)
		}
		return FSMigrateResult{}, nil
	}

	var res FSMigrateResult
	if len(bookIDs) > 0 {
		if err := m.migrateBooks(oldLibDir, storageRoot, folderName, bookIDs, &res); err != nil {
			return res, err
		}
	}

	// Remove old Book folders and legacy staging dirs only after every record exists.
	toRemove := append(slices.Clone(bookIDs), leftovers...)
	for _, name := range toRemove {
		if err := m.step("before_remove", name, name); err != nil {
			return res, err
		}
		if err := os.RemoveAll(filepath.Join(oldLibDir, name)); err != nil {
			return res, fmt.Errorf("remove legacy folder %q: %w", name, err)
		}
		res.Removed++
		if err := m.step("after_remove", name, name); err != nil {
			return res, err
		}
	}
	disk.SyncDir(oldLibDir)
	if remaining, err := os.ReadDir(oldLibDir); err == nil && len(remaining) == 0 {
		_ = os.Remove(oldLibDir)
	}
	return res, nil
}

func (m *fsMigrator) migrateBooks(oldLibDir, storageRoot, folderName string, bookIDs []string, res *FSMigrateResult) error {
	absRoot, err := filepath.Abs(storageRoot)
	if err != nil {
		return fmt.Errorf("invalid storage root: %w", err)
	}
	if err := os.MkdirAll(absRoot, dirPerm); err != nil {
		return fmt.Errorf("create storage root: %w", err)
	}
	parent, err := os.OpenRoot(absRoot)
	if err != nil {
		return fmt.Errorf("open storage root: %w", err)
	}
	defer parent.Close()

	if st, err := parent.Lstat(folderName); err == nil {
		if st.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("storage folder %q cannot be a symbolic link", folderName)
		}
		if !st.IsDir() {
			return fmt.Errorf("storage folder %q is not a directory", folderName)
		}
	} else if errors.Is(err, os.ErrNotExist) {
		if err := parent.Mkdir(folderName, dirPerm); err != nil {
			return fmt.Errorf("create storage folder %q: %w", folderName, err)
		}
		disk.SyncDir(absRoot)
	} else {
		return fmt.Errorf("inspect storage folder %q: %w", folderName, err)
	}

	dstRoot, err := parent.OpenRoot(folderName)
	if err != nil {
		return fmt.Errorf("open storage folder %q: %w", folderName, err)
	}
	defer dstRoot.Close()
	dstDir := filepath.Join(absRoot, folderName)

	if err := dstRoot.MkdirAll(strings.TrimSuffix(blobPrefix, "/"), dirPerm); err != nil {
		return fmt.Errorf("create blobs dir: %w", err)
	}
	disk.SyncDir(dstDir)

	for _, id := range bookIDs {
		if hasValidRecord(dstRoot, id) {
			continue
		}
		if err := m.migrateOneBook(oldLibDir, dstDir, dstRoot, id); err != nil {
			return fmt.Errorf("migrate book %s: %w", id, err)
		}
		res.Books++
	}
	return nil
}

func hasValidRecord(dstRoot *os.Root, id string) bool {
	key := bookPrefix + id + "/" + manifestName
	data, err := dstRoot.ReadFile(key)
	if err != nil {
		return false
	}
	var rec record
	if json.Unmarshal(data, &rec) != nil || rec.Manifest.ID != id {
		return false
	}
	return true
}

func (m *fsMigrator) migrateOneBook(oldLibDir, dstDir string, dstRoot *os.Root, id string) error {
	srcDir := filepath.Join(oldLibDir, id)
	srcRoot, err := os.OpenRoot(srcDir)
	if err != nil {
		return err
	}
	defer srcRoot.Close()

	var manifest Manifest
	if err := readRootJSON(srcRoot, "book.json", &manifest); err != nil {
		return fmt.Errorf("read book.json: %w", err)
	}
	if manifest.ID != id {
		return fmt.Errorf("manifest id %q does not match folder %q", manifest.ID, id)
	}
	var files []File
	if err := readRootJSON(srcRoot, filesName, &files); err != nil {
		return fmt.Errorf("read %s: %w", filesName, err)
	}
	if err := ValidateFiles(files); err != nil {
		return err
	}
	if err := ValidateManifest(manifest, files); err != nil {
		return err
	}

	outFiles := make([]File, len(files))
	for i, f := range files {
		md5Hex, err := m.migrateBlob(srcDir, srcRoot, dstDir, dstRoot, id, f)
		if err != nil {
			return fmt.Errorf("file %q: %w", f.Path, err)
		}
		f.MD5 = md5Hex
		outFiles[i] = f
	}

	rec := record{Manifest: manifest, Files: outFiles}
	data, err := encodeRecord(rec)
	if err != nil {
		return err
	}
	if err := m.step("before_record", id, manifestName); err != nil {
		return err
	}
	recKey := bookPrefix + id + "/" + manifestName
	if err := writeAtomicWithSidecar(dstRoot, dstDir, recKey, data); err != nil {
		return err
	}
	return m.step("after_record", id, manifestName)
}

func (m *fsMigrator) migrateBlob(srcDir string, srcRoot *os.Root, dstDir string, dstRoot *os.Root, id string, f File) (string, error) {
	blobKey := blobPrefix + f.SHA256
	dstAbs := filepath.Join(dstDir, filepath.FromSlash(blobKey))

	if st, err := dstRoot.Lstat(blobKey); err == nil {
		if !st.Mode().IsRegular() || st.Size() != f.Size {
			return "", fmt.Errorf("existing blob has unexpected type or size")
		}
		sum := readValidSidecar(dstRoot, blobKey, f.Size)
		if sum == "" {
			var herr error
			sum, herr = hashRootFile(dstRoot, blobKey)
			if herr != nil {
				return "", herr
			}
			if err := writeSidecarAtomic(dstRoot, dstDir, blobKey, f.Size, sum); err != nil {
				return "", err
			}
		}
		return sum, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}

	st, err := srcRoot.Lstat(f.Path)
	if err != nil {
		return "", err
	}
	if !st.Mode().IsRegular() {
		return "", fmt.Errorf("source file is not a regular file")
	}
	if st.Size() != f.Size {
		return "", fmt.Errorf("source size %d does not match %d", st.Size(), f.Size)
	}
	sum := f.MD5
	if sum == "" {
		sum, err = hashRootFile(srcRoot, f.Path)
		if err != nil {
			return "", err
		}
	}

	if err := m.step("before_blob", id, f.Path); err != nil {
		return "", err
	}
	srcAbs := filepath.Join(srcDir, filepath.FromSlash(f.Path))
	if err := m.link(srcAbs, dstAbs); err != nil {
		if rerr := m.rename(srcAbs, dstAbs); rerr != nil {
			if !errors.Is(rerr, syscall.EXDEV) && !errors.Is(err, syscall.EXDEV) {
				return "", fmt.Errorf("place blob: %w", rerr)
			}
			if cerr := copyVerifiedBlob(srcRoot, dstRoot, dstDir, f); cerr != nil {
				return "", cerr
			}
		}
	}
	disk.SyncDir(filepath.Dir(dstAbs))
	if err := m.step("after_blob", id, f.Path); err != nil {
		return "", err
	}

	if err := writeSidecarAtomic(dstRoot, dstDir, blobKey, f.Size, sum); err != nil {
		return "", err
	}
	if err := m.step("after_sidecar", id, f.Path); err != nil {
		return "", err
	}
	return sum, nil
}

func copyVerifiedBlob(srcRoot, dstRoot *os.Root, dstDir string, f File) error {
	in, err := srcRoot.Open(f.Path)
	if err != nil {
		return err
	}
	defer in.Close()
	parent := path.Dir(blobPrefix + f.SHA256)
	tmpKey := parent + "/" + fsTmpPrefix + randomHex(8) + ".data"
	out, err := dstRoot.OpenFile(tmpKey, os.O_CREATE|os.O_EXCL|os.O_WRONLY, filePerm)
	if err != nil {
		return err
	}
	cleanup := func() { _ = dstRoot.Remove(tmpKey) }
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(out, h), io.LimitReader(in, f.Size+1))
	if err != nil {
		_ = out.Close()
		cleanup()
		return err
	}
	if n != f.Size || hex.EncodeToString(h.Sum(nil)) != f.SHA256 {
		_ = out.Close()
		cleanup()
		return storage.ErrRefusedContent
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		cleanup()
		return err
	}
	if err := out.Close(); err != nil {
		cleanup()
		return err
	}
	if err := dstRoot.Rename(tmpKey, blobPrefix+f.SHA256); err != nil {
		cleanup()
		return err
	}
	disk.SyncDir(filepath.Join(dstDir, filepath.FromSlash(parent)))
	return nil
}

func writeAtomicWithSidecar(dstRoot *os.Root, dstDir, key string, data []byte) error {
	parent := path.Dir(key)
	if parent != "." {
		if err := dstRoot.MkdirAll(parent, dirPerm); err != nil {
			return err
		}
	}
	token := randomHex(8)
	tmpData := parent + "/" + fsTmpPrefix + token + ".data"
	tmpMeta := parent + "/" + fsTmpPrefix + token + fsMD5Suffix
	cleanup := func() {
		_ = dstRoot.Remove(tmpData)
		_ = dstRoot.Remove(tmpMeta)
	}
	if err := writeTempRootFile(dstRoot, tmpData, data); err != nil {
		cleanup()
		return err
	}
	sum := md5.Sum(data)
	meta := fmt.Sprintf("%d %s\n", len(data), hex.EncodeToString(sum[:]))
	if err := writeTempRootFile(dstRoot, tmpMeta, []byte(meta)); err != nil {
		cleanup()
		return err
	}
	if err := dstRoot.Rename(tmpData, key); err != nil {
		cleanup()
		return err
	}
	if err := dstRoot.Rename(tmpMeta, key+fsMD5Suffix); err != nil {
		_ = dstRoot.Remove(tmpMeta)
		return err
	}
	disk.SyncDir(filepath.Join(dstDir, filepath.FromSlash(parent)))
	return nil
}

func writeSidecarAtomic(dstRoot *os.Root, dstDir, key string, size int64, md5Hex string) error {
	parent := path.Dir(key)
	tmpMeta := parent + "/" + fsTmpPrefix + randomHex(8) + fsMD5Suffix
	meta := fmt.Sprintf("%d %s\n", size, md5Hex)
	if err := writeTempRootFile(dstRoot, tmpMeta, []byte(meta)); err != nil {
		_ = dstRoot.Remove(tmpMeta)
		return err
	}
	if err := dstRoot.Rename(tmpMeta, key+fsMD5Suffix); err != nil {
		_ = dstRoot.Remove(tmpMeta)
		return err
	}
	disk.SyncDir(filepath.Join(dstDir, filepath.FromSlash(parent)))
	return nil
}

func writeTempRootFile(root *os.Root, name string, data []byte) error {
	f, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, filePerm)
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

func readValidSidecar(root *os.Root, key string, wantSize int64) string {
	data, err := root.ReadFile(key + fsMD5Suffix)
	if err != nil {
		return ""
	}
	sizeStr, sum, ok := strings.Cut(strings.TrimSpace(string(data)), " ")
	if !ok || !md5Re.MatchString(sum) {
		return ""
	}
	size, err := strconv.ParseInt(sizeStr, 10, 64)
	if err != nil || size != wantSize {
		return ""
	}
	return sum
}

func readRootJSON(root *os.Root, name string, v any) error {
	st, err := root.Lstat(name)
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", name)
	}
	data, err := root.ReadFile(name)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, v)
}

func hashRootFile(root *os.Root, name string) (string, error) {
	f, err := root.Open(name)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := md5.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// LegacyFSContext checks whether oldLibDir still contains any legacy Book directories.
func HasLegacyFSBooks(ctx context.Context, oldLibDir string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	entries, err := os.ReadDir(oldLibDir)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	for _, e := range entries {
		if e.IsDir() && ValidID(e.Name()) {
			return true, nil
		}
	}
	return false, nil
}
