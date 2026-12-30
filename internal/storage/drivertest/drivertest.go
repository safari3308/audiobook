// Package drivertest provides the shared compliance test suite for storage.Driver implementations.
package drivertest

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/safari3308/audiobook/internal/storage"
)

func md5Hex(b []byte) string {
	sum := md5.Sum(b)
	return hex.EncodeToString(sum[:])
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func readAllObject(t *testing.T, d storage.Driver, key string, r *storage.Range) ([]byte, storage.Object) {
	t.Helper()
	rc, obj, err := d.Open(context.Background(), key, r)
	if err != nil {
		t.Fatalf("Open(%q, %+v): %v", key, r, err)
	}
	defer rc.Close()
	data, err := io.ReadAll(rc)
	if err != nil {
		t.Fatalf("ReadAll(%q): %v", key, err)
	}
	return data, obj
}

// Run executes the shared compliance tests against drivers produced by newDriver.
// Each subtest calls newDriver once and expects an isolated, empty storage instance.
// If the driver also implements storage.SignedURLs or storage.FreeSpace, those optional
// interfaces are checked as well.
func Run(t *testing.T, newDriver func(t *testing.T) storage.Driver) {
	t.Run("Kind", func(t *testing.T) {
		d := newDriver(t)
		if strings.TrimSpace(d.Kind()) == "" {
			t.Fatalf("Kind() must return a non-empty string")
		}
	})

	t.Run("PutAndOpen", func(t *testing.T) {
		ctx := context.Background()
		d := newDriver(t)
		key := "books/b1/book.json"
		first := []byte(`{"id":"b1","title":"First"}`)
		if err := d.Put(ctx, key, first, "application/json"); err != nil {
			t.Fatalf("Put first: %v", err)
		}
		got, obj := readAllObject(t, d, key, nil)
		if !bytes.Equal(got, first) {
			t.Fatalf("Open body = %q, want %q", got, first)
		}
		if obj.Key != key || obj.Size != int64(len(first)) || obj.MD5 != md5Hex(first) || obj.LastModified.IsZero() {
			t.Fatalf("unexpected Object after Put: %+v", obj)
		}

		second := []byte(`{"id":"b1","title":"Second"}`)
		if err := d.Put(ctx, key, second, ""); err != nil {
			t.Fatalf("Put overwrite: %v", err)
		}
		got, obj = readAllObject(t, d, key, nil)
		if !bytes.Equal(got, second) {
			t.Fatalf("Open overwritten body = %q, want %q", got, second)
		}
		if obj.Size != int64(len(second)) || obj.MD5 != md5Hex(second) {
			t.Fatalf("unexpected Object after overwrite: %+v", obj)
		}
	})

	t.Run("PutEmptyObject", func(t *testing.T) {
		ctx := context.Background()
		d := newDriver(t)
		key := "empty.bin"
		if err := d.Put(ctx, key, []byte{}, ""); err != nil {
			t.Fatalf("Put empty: %v", err)
		}
		got, obj := readAllObject(t, d, key, nil)
		if len(got) != 0 || obj.Size != 0 || obj.MD5 != md5Hex(nil) {
			t.Fatalf("unexpected empty object: len=%d obj=%+v", len(got), obj)
		}
		objs, err := storage.ListAll(ctx, d, key)
		if err != nil {
			t.Fatalf("ListAll: %v", err)
		}
		if len(objs) != 1 || objs[0].Key != key || objs[0].Size != 0 || objs[0].MD5 != md5Hex(nil) {
			t.Fatalf("unexpected empty object listing: %+v", objs)
		}
	})

	t.Run("OpenNotFound", func(t *testing.T) {
		d := newDriver(t)
		rc, _, err := d.Open(context.Background(), "blobs/does-not-exist", nil)
		if rc != nil {
			_ = rc.Close()
		}
		if !errors.Is(err, storage.ErrNotFound) {
			t.Fatalf("Open missing err = %v, want ErrNotFound", err)
		}
	})

	t.Run("OpenRange", func(t *testing.T) {
		ctx := context.Background()
		d := newDriver(t)
		key := "blobs/range-test"
		payload := []byte("0123456789abcdef")
		if err := d.Put(ctx, key, payload, "application/octet-stream"); err != nil {
			t.Fatalf("Put: %v", err)
		}
		total := int64(len(payload))
		for _, tc := range []struct {
			name string
			r    storage.Range
			want string
		}{
			{name: "single byte", r: storage.Range{Start: 0, End: 0}, want: "0"},
			{name: "full open end", r: storage.Range{Start: 0, End: -1}, want: string(payload)},
			{name: "middle", r: storage.Range{Start: 2, End: 5}, want: "2345"},
			{name: "open end", r: storage.Range{Start: 10, End: -1}, want: "abcdef"},
			{name: "clamped end", r: storage.Range{Start: 12, End: 9999}, want: "cdef"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				got, obj := readAllObject(t, d, key, &tc.r)
				if string(got) != tc.want {
					t.Fatalf("range %+v body = %q, want %q", tc.r, got, tc.want)
				}
				if obj.Size != total {
					t.Fatalf("range %+v reported Size = %d, want total %d", tc.r, obj.Size, total)
				}
			})
		}

		for _, bad := range []storage.Range{
			{Start: -1, End: 2},
			{Start: 5, End: 3},
			{Start: total, End: -1},
			{Start: total + 10, End: -1},
		} {
			rc, _, err := d.Open(ctx, key, &bad)
			if rc != nil {
				_ = rc.Close()
			}
			if !errors.Is(err, storage.ErrInvalidRange) {
				t.Fatalf("Open bad range %+v err = %v, want ErrInvalidRange", bad, err)
			}
		}
	})

	t.Run("OpenRangeEmptyObject", func(t *testing.T) {
		ctx := context.Background()
		d := newDriver(t)
		key := "blobs/empty-range"
		if err := d.Put(ctx, key, nil, ""); err != nil {
			t.Fatalf("Put empty: %v", err)
		}
		for _, bad := range []storage.Range{{Start: 0, End: -1}, {Start: 0, End: 0}} {
			rc, _, err := d.Open(ctx, key, &bad)
			if rc != nil {
				_ = rc.Close()
			}
			if !errors.Is(err, storage.ErrInvalidRange) {
				t.Fatalf("Open empty range %+v err = %v, want ErrInvalidRange", bad, err)
			}
		}
	})

	t.Run("PutStreamValid", func(t *testing.T) {
		ctx := context.Background()
		d := newDriver(t)
		for _, tc := range []struct {
			name string
			key  string
			data []byte
		}{
			{name: "empty", key: "blobs/empty", data: []byte{}},
			{name: "audio-sized", key: "blobs/chunk", data: bytes.Repeat([]byte("audiobook-stream-"), 4096)},
		} {
			t.Run(tc.name, func(t *testing.T) {
				wantSHA := sha256Hex(tc.data)
				wantMD5 := md5Hex(tc.data)
				obj, err := d.PutStream(ctx, tc.key, bytes.NewReader(tc.data), int64(len(tc.data)), wantSHA, "audio/mp4")
				if err != nil {
					t.Fatalf("PutStream: %v", err)
				}
				if obj.Key != tc.key || obj.Size != int64(len(tc.data)) || obj.MD5 != wantMD5 {
					t.Fatalf("PutStream returned unexpected Object: %+v", obj)
				}
				got, opened := readAllObject(t, d, tc.key, nil)
				if !bytes.Equal(got, tc.data) {
					t.Fatalf("Open body mismatch: got %d bytes, want %d bytes", len(got), len(tc.data))
				}
				if opened.Size != int64(len(tc.data)) || opened.MD5 != wantMD5 || opened.LastModified.IsZero() {
					t.Fatalf("Open returned unexpected Object: %+v", opened)
				}
			})
		}
	})

	t.Run("PutStreamRefusesWrongContent", func(t *testing.T) {
		ctx := context.Background()
		payload := []byte("expected content bytes")
		goodSHA := sha256Hex(payload)
		wrongSHA := sha256Hex([]byte("different content bytes"))

		cases := []struct {
			name string
			data []byte
			size int64
			sha  string
		}{
			{name: "wrong sha", data: payload, size: int64(len(payload)), sha: wrongSHA},
			{name: "short stream", data: payload[:5], size: int64(len(payload)), sha: goodSHA},
			{name: "long stream", data: append(append([]byte(nil), payload...), 'x'), size: int64(len(payload)), sha: goodSHA},
			{name: "negative size", data: payload, size: -1, sha: goodSHA},
			{name: "invalid sha", data: payload, size: int64(len(payload)), sha: "not-a-sha256"},
			{name: "uppercase sha", data: payload, size: int64(len(payload)), sha: strings.ToUpper(goodSHA)},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				d := newDriver(t)
				key := "blobs/refused"
				_, err := d.PutStream(ctx, key, bytes.NewReader(tc.data), tc.size, tc.sha, "application/octet-stream")
				if !errors.Is(err, storage.ErrRefusedContent) {
					t.Fatalf("PutStream err = %v, want ErrRefusedContent", err)
				}
				if rc, _, err := d.Open(ctx, key, nil); !errors.Is(err, storage.ErrNotFound) {
					if rc != nil {
						_ = rc.Close()
					}
					t.Fatalf("refused key should not exist, got err=%v", err)
				}
				objs, err := storage.ListAll(ctx, d, key)
				if err != nil {
					t.Fatalf("ListAll: %v", err)
				}
				if len(objs) != 0 {
					t.Fatalf("refused key appeared in listing: %+v", objs)
				}
			})
		}
	})

	t.Run("PutStreamPreservesExistingOnRefusal", func(t *testing.T) {
		ctx := context.Background()
		d := newDriver(t)
		key := "blobs/keep-me"
		orig := []byte("original valid bytes")
		if err := d.Put(ctx, key, orig, "application/octet-stream"); err != nil {
			t.Fatalf("Put orig: %v", err)
		}
		goodSHA := sha256Hex([]byte("replacement bytes"))
		badSHA := sha256Hex([]byte("wrong sha"))
		for _, tc := range []struct {
			data []byte
			size int64
			sha  string
		}{
			{data: []byte("replacement bytes"), size: 17, sha: badSHA},
			{data: []byte("short"), size: 17, sha: goodSHA},
			{data: []byte("much longer replacement bytes"), size: 17, sha: goodSHA},
		} {
			if _, err := d.PutStream(ctx, key, bytes.NewReader(tc.data), tc.size, tc.sha, ""); !errors.Is(err, storage.ErrRefusedContent) {
				t.Fatalf("PutStream err = %v, want ErrRefusedContent", err)
			}
		}
		got, _ := readAllObject(t, d, key, nil)
		if !bytes.Equal(got, orig) {
			t.Fatalf("existing object modified after refused PutStream: got %q, want %q", got, orig)
		}
	})

	t.Run("ListPrefixAndPages", func(t *testing.T) {
		ctx := context.Background()
		d := newDriver(t)
		want := map[string][]byte{
			"blobs/a":            []byte("alpha"),
			"blobs/b":            []byte("beta"),
			"books/1/book.json":  []byte(`{"id":"1"}`),
			"library.json":       []byte(`{"id":"lib"}`),
			"removed/old-record": []byte(`{}`),
		}
		for k, v := range want {
			if err := d.Put(ctx, k, v, ""); err != nil {
				t.Fatalf("Put(%q): %v", k, err)
			}
		}

		// Empty prefix returns everything with no empty pages and no duplicates.
		seen := map[string]storage.Object{}
		err := d.List(ctx, "", func(page []storage.Object) error {
			if len(page) == 0 {
				t.Fatalf("List delivered an empty page")
			}
			for _, o := range page {
				if _, dup := seen[o.Key]; dup {
					t.Fatalf("List returned duplicate key %q", o.Key)
				}
				seen[o.Key] = o
			}
			return nil
		})
		if err != nil {
			t.Fatalf("List all: %v", err)
		}
		if len(seen) != len(want) {
			t.Fatalf("List all got %d objects, want %d: %+v", len(seen), len(want), seen)
		}
		for k, v := range want {
			o, ok := seen[k]
			if !ok {
				t.Fatalf("List all missing key %q", k)
			}
			if o.Size != int64(len(v)) || o.MD5 != md5Hex(v) || strings.Contains(o.MD5, `"`) || o.LastModified.IsZero() {
				t.Fatalf("List metadata mismatch for %q: %+v", k, o)
			}
		}

		// Prefix filter.
		blobs, err := storage.ListAll(ctx, d, "blobs/")
		if err != nil {
			t.Fatalf("List blobs/: %v", err)
		}
		if len(blobs) != 2 {
			t.Fatalf("List blobs/ got %d objects, want 2: %+v", len(blobs), blobs)
		}
		for _, o := range blobs {
			if !strings.HasPrefix(o.Key, "blobs/") {
				t.Fatalf("List blobs/ returned non-matching key %q", o.Key)
			}
		}

		// Missing prefix calls fn zero times.
		calls := 0
		err = d.List(ctx, "missing/", func([]storage.Object) error {
			calls++
			return nil
		})
		if err != nil || calls != 0 {
			t.Fatalf("List missing/: calls=%d err=%v, want 0, nil", calls, err)
		}

		// Early stop propagates callback error.
		stopErr := errors.New("stop listing")
		stopCalls := 0
		err = d.List(ctx, "", func([]storage.Object) error {
			stopCalls++
			return stopErr
		})
		if !errors.Is(err, stopErr) || stopCalls != 1 {
			t.Fatalf("List early stop: calls=%d err=%v, want 1, %v", stopCalls, err, stopErr)
		}
	})

	t.Run("ListCanceledContext", func(t *testing.T) {
		d := newDriver(t)
		if err := d.Put(context.Background(), "blobs/one", []byte("1"), ""); err != nil {
			t.Fatalf("Put: %v", err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, err := storage.ListAll(ctx, d, ""); !errors.Is(err, context.Canceled) {
			t.Fatalf("ListAll canceled err = %v, want context.Canceled", err)
		}
	})

	t.Run("Delete", func(t *testing.T) {
		ctx := context.Background()
		d := newDriver(t)
		key := "blobs/to-delete"
		if err := d.Put(ctx, key, []byte("bye"), ""); err != nil {
			t.Fatalf("Put: %v", err)
		}
		if err := d.Delete(ctx, key); err != nil {
			t.Fatalf("Delete existing: %v", err)
		}
		if rc, _, err := d.Open(ctx, key, nil); !errors.Is(err, storage.ErrNotFound) {
			if rc != nil {
				_ = rc.Close()
			}
			t.Fatalf("Open after Delete err = %v, want ErrNotFound", err)
		}
		if err := d.Delete(ctx, key); err != nil {
			t.Fatalf("Delete missing again: %v", err)
		}
		if err := d.Delete(ctx, "blobs/never-existed"); err != nil {
			t.Fatalf("Delete never-existed: %v", err)
		}
	})

	t.Run("Check", func(t *testing.T) {
		ctx := context.Background()
		d := newDriver(t)
		if err := d.Put(ctx, "library.json", []byte(`{"id":"keep"}`), "application/json"); err != nil {
			t.Fatalf("Put: %v", err)
		}
		if err := d.Check(ctx); err != nil {
			t.Fatalf("Check: %v", err)
		}
		objs, err := storage.ListAll(ctx, d, "")
		if err != nil {
			t.Fatalf("ListAll after Check: %v", err)
		}
		if len(objs) != 1 || objs[0].Key != "library.json" {
			t.Fatalf("Check altered storage contents: %+v", objs)
		}
	})

	t.Run("InvalidKeysAndPrefixes", func(t *testing.T) {
		ctx := context.Background()
		d := newDriver(t)
		badKeys := []string{"", "/abs", "dir/", "a/../b", "a/./b", "a//b", `a\b`, "a\x00b"}
		emptySHA := sha256Hex(nil)
		for _, k := range badKeys {
			if err := d.Put(ctx, k, []byte("x"), ""); !errors.Is(err, storage.ErrInvalidKey) {
				t.Errorf("Put(%q) err = %v, want ErrInvalidKey", k, err)
			}
			if _, err := d.PutStream(ctx, k, bytes.NewReader(nil), 0, emptySHA, ""); !errors.Is(err, storage.ErrInvalidKey) {
				t.Errorf("PutStream(%q) err = %v, want ErrInvalidKey", k, err)
			}
			if rc, _, err := d.Open(ctx, k, nil); !errors.Is(err, storage.ErrInvalidKey) {
				if rc != nil {
					_ = rc.Close()
				}
				t.Errorf("Open(%q) err = %v, want ErrInvalidKey", k, err)
			}
			if err := d.Delete(ctx, k); !errors.Is(err, storage.ErrInvalidKey) {
				t.Errorf("Delete(%q) err = %v, want ErrInvalidKey", k, err)
			}
		}
		badPrefixes := []string{"/", "/blobs/", "blobs//", "../", "a/../"}
		for _, p := range badPrefixes {
			if err := d.List(ctx, p, func([]storage.Object) error { return nil }); !errors.Is(err, storage.ErrInvalidKey) {
				t.Errorf("List(%q) err = %v, want ErrInvalidKey", p, err)
			}
		}
	})

	t.Run("OptionalInterfaces", func(t *testing.T) {
		ctx := context.Background()
		d := newDriver(t)
		if s, ok := d.(storage.SignedURLs); ok {
			sum := sha256Hex([]byte("signed"))
			up, err := s.PresignPut(ctx, "blobs/signed", 5*time.Minute, sum, "audio/mp4")
			if err != nil || up.URL == "" {
				t.Fatalf("PresignPut = (%+v, %v), want non-empty URL", up, err)
			}
			if _, err := s.PresignPut(ctx, "../bad", 5*time.Minute, sum, "audio/mp4"); !errors.Is(err, storage.ErrInvalidKey) {
				t.Fatalf("PresignPut bad key err = %v, want ErrInvalidKey", err)
			}
			if _, err := s.PresignPut(ctx, "blobs/signed", 5*time.Minute, "bad", "audio/mp4"); !errors.Is(err, storage.ErrRefusedContent) {
				t.Fatalf("PresignPut bad sha err = %v, want ErrRefusedContent", err)
			}
			u, err := s.PresignGet(ctx, "blobs/signed", 5*time.Minute, "audio/mp4")
			if err != nil || u == "" {
				t.Fatalf("PresignGet = (%q, %v), want non-empty URL", u, err)
			}
			if _, err := s.PresignGet(ctx, "../bad", 5*time.Minute, "audio/mp4"); !errors.Is(err, storage.ErrInvalidKey) {
				t.Fatalf("PresignGet bad key err = %v, want ErrInvalidKey", err)
			}
		}
		if f, ok := d.(storage.FreeSpace); ok {
			n, err := f.FreeBytes(ctx)
			if err != nil || n < 0 {
				t.Fatalf("FreeBytes = (%d, %v), want >= 0, nil", n, err)
			}
		}
	})
}
