package drivertest_test

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/url"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/safari3308/audiobook/internal/storage"
	"github.com/safari3308/audiobook/internal/storage/drivertest"
)

type memEntry struct {
	data []byte
	md5  string
	mod  time.Time
}

// memDriver is a minimal in-memory reference Driver implementing SignedURLs and FreeSpace.
type memDriver struct {
	mu       sync.Mutex
	objs     map[string]memEntry
	pageSize int
}

func newMemDriver(pageSize int) *memDriver {
	return &memDriver{objs: map[string]memEntry{}, pageSize: pageSize}
}

func (m *memDriver) Kind() string { return "mem" }

func (m *memDriver) List(ctx context.Context, prefix string, fn func([]storage.Object) error) error {
	if !storage.ValidPrefix(prefix) {
		return storage.ErrInvalidKey
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	var keys []string
	for k := range m.objs {
		if strings.HasPrefix(k, prefix) {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	all := make([]storage.Object, 0, len(keys))
	for _, k := range keys {
		e := m.objs[k]
		all = append(all, storage.Object{Key: k, Size: int64(len(e.data)), MD5: e.md5, LastModified: e.mod})
	}
	m.mu.Unlock()

	for len(all) > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		n := min(m.pageSize, len(all))
		if err := fn(all[:n]); err != nil {
			return err
		}
		all = all[n:]
	}
	return nil
}

func (m *memDriver) Open(ctx context.Context, key string, r *storage.Range) (io.ReadCloser, storage.Object, error) {
	if !storage.ValidKey(key) {
		return nil, storage.Object{}, storage.ErrInvalidKey
	}
	if err := ctx.Err(); err != nil {
		return nil, storage.Object{}, err
	}
	m.mu.Lock()
	e, ok := m.objs[key]
	m.mu.Unlock()
	if !ok {
		return nil, storage.Object{}, storage.ErrNotFound
	}
	start, length, err := r.Resolve(int64(len(e.data)))
	if err != nil {
		return nil, storage.Object{}, err
	}
	obj := storage.Object{Key: key, Size: int64(len(e.data)), MD5: e.md5, LastModified: e.mod}
	return io.NopCloser(bytes.NewReader(e.data[start : start+length])), obj, nil
}

func (m *memDriver) Put(ctx context.Context, key string, data []byte, _ string) error {
	if !storage.ValidKey(key) {
		return storage.ErrInvalidKey
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	cp := append([]byte(nil), data...)
	sum := md5.Sum(cp)
	m.mu.Lock()
	m.objs[key] = memEntry{data: cp, md5: hex.EncodeToString(sum[:]), mod: time.Now().UTC()}
	m.mu.Unlock()
	return nil
}

func (m *memDriver) PutStream(ctx context.Context, key string, r io.Reader, size int64, sha256Hex, _ string) (storage.Object, error) {
	if !storage.ValidKey(key) {
		return storage.Object{}, storage.ErrInvalidKey
	}
	if size < 0 || !storage.ValidSHA256(sha256Hex) {
		return storage.Object{}, storage.ErrRefusedContent
	}
	if err := ctx.Err(); err != nil {
		return storage.Object{}, err
	}
	data, err := io.ReadAll(io.LimitReader(r, size+1))
	if err != nil {
		return storage.Object{}, fmt.Errorf("%w: %v", storage.ErrUnavailable, err)
	}
	if int64(len(data)) != size {
		return storage.Object{}, storage.ErrRefusedContent
	}
	sha := sha256.Sum256(data)
	if hex.EncodeToString(sha[:]) != sha256Hex {
		return storage.Object{}, storage.ErrRefusedContent
	}
	md := md5.Sum(data)
	entry := memEntry{data: data, md5: hex.EncodeToString(md[:]), mod: time.Now().UTC()}
	m.mu.Lock()
	m.objs[key] = entry
	m.mu.Unlock()
	return storage.Object{Key: key, Size: size, MD5: entry.md5, LastModified: entry.mod}, nil
}

func (m *memDriver) Delete(ctx context.Context, key string) error {
	if !storage.ValidKey(key) {
		return storage.ErrInvalidKey
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	delete(m.objs, key)
	m.mu.Unlock()
	return nil
}

func (m *memDriver) Check(ctx context.Context) error {
	key := storage.CheckPrefix + "probe"
	payload := []byte("ok")
	if err := m.Put(ctx, key, payload, "application/octet-stream"); err != nil {
		return &storage.CheckError{Step: storage.CheckStepWrite, Err: err}
	}
	rc, _, err := m.Open(ctx, key, nil)
	if err != nil {
		_ = m.Delete(ctx, key)
		return &storage.CheckError{Step: storage.CheckStepRead, Err: err}
	}
	got, err := io.ReadAll(rc)
	_ = rc.Close()
	if err != nil || !bytes.Equal(got, payload) {
		_ = m.Delete(ctx, key)
		return &storage.CheckError{Step: storage.CheckStepRead, Err: storage.ErrRefusedContent}
	}
	if err := m.Delete(ctx, key); err != nil {
		return &storage.CheckError{Step: storage.CheckStepDelete, Err: err}
	}
	return nil
}

func (m *memDriver) PresignPut(_ context.Context, key string, _ time.Duration, sha256Hex, contentType string) (storage.DirectUpload, error) {
	if !storage.ValidKey(key) {
		return storage.DirectUpload{}, storage.ErrInvalidKey
	}
	if !storage.ValidSHA256(sha256Hex) {
		return storage.DirectUpload{}, storage.ErrRefusedContent
	}
	return storage.DirectUpload{
		URL:     "https://mem.test/" + key + "?sig=put",
		Headers: map[string]string{"content-type": contentType},
	}, nil
}

func (m *memDriver) PresignGet(_ context.Context, key string, _ time.Duration, contentType string) (string, error) {
	if !storage.ValidKey(key) {
		return "", storage.ErrInvalidKey
	}
	return "https://mem.test/" + key + "?sig=get&ct=" + url.QueryEscape(contentType), nil
}

func (m *memDriver) FreeBytes(context.Context) (int64, error) {
	return 1 << 30, nil
}

var (
	_ storage.Driver     = (*memDriver)(nil)
	_ storage.SignedURLs = (*memDriver)(nil)
	_ storage.FreeSpace  = (*memDriver)(nil)
)

func TestMemDriverCompliance(t *testing.T) {
	drivertest.Run(t, func(*testing.T) storage.Driver {
		return newMemDriver(2) // forces multiple pages in ListPrefixAndPages
	})
}
