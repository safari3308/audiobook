package library

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/safari3308/audiobook/internal/storage"
)

// recordingAPI logs every request made to a bucket.
type recordingAPI struct {
	*fakeAPI
	log []string
}

func (a *recordingAPI) add(format string, args ...any) {
	a.log = append(a.log, fmt.Sprintf(format, args...))
}

func (a *recordingAPI) List(ctx context.Context, prefix string, fn func([]storage.Object) error) error {
	a.add("list %s", prefix)
	return a.fakeAPI.List(ctx, prefix, fn)
}

func (a *recordingAPI) Open(ctx context.Context, key string, r *storage.Range) (io.ReadCloser, storage.Object, error) {
	a.add("get %s", shortKey(key))
	return a.fakeAPI.Open(ctx, key, r)
}

func (a *recordingAPI) Put(ctx context.Context, key string, data []byte, contentType string) error {
	a.add("put %s %x", key, sha256.Sum256(data))
	return a.fakeAPI.Put(ctx, key, data, contentType)
}

func (a *recordingAPI) Delete(ctx context.Context, key string) error {
	a.add("remove %s", shortKey(key))
	return a.fakeAPI.Delete(ctx, key)
}

func (a *recordingAPI) PresignPut(ctx context.Context, key string, ttl time.Duration, sha256Hex, contentType string) (storage.DirectUpload, error) {
	a.add("presign-put %s %s %s", shortKey(key), ttl, contentType)
	return a.fakeAPI.PresignPut(ctx, key, ttl, sha256Hex, contentType)
}

func (a *recordingAPI) PresignGet(ctx context.Context, key string, ttl time.Duration, contentType string) (string, error) {
	a.add("presign-get %s %s %s", shortKey(key), ttl, contentType)
	return a.fakeAPI.PresignGet(ctx, key, ttl, contentType)
}

func shortKey(key string) string {
	if sha, ok := strings.CutPrefix(key, blobPrefix); ok {
		return blobPrefix + sha[:6]
	}
	return key
}

// A Library with only the Main Storage makes the same requests to its bucket and writes the same record as
// before there could be several Storages. The lists below were recorded with the code from before (spec 037),
// plus what `removed/` adds: its listing at the start, and the entry written before the record goes.
func TestMainStorageAloneIsUnchanged(t *testing.T) {
	api := &recordingAPI{fakeAPI: newFake()}
	s, err := NewS3Store(api, 0)
	if err != nil {
		t.Fatal(err)
	}
	clock := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return clock }
	api.fakeAPI.now = clock.Add(-gcGrace - time.Hour)
	var got []string
	step := func(name string) {
		got = append(got, "# "+name)
		got = append(got, api.log...)
		api.log = nil
	}
	step("start")

	publish := func(p pkg, overwrite bool) {
		t.Helper()
		slices.SortFunc(p.files, func(a, b File) int { return strings.Compare(a.Path, b.Path) }) // newPkg has no order
		plan, err := s.Plan(bookID, p.files, overwrite, "")
		if err != nil {
			t.Fatal(err)
		}
		step("plan")
		for _, path := range plan.Need {
			api.upload(t, p, path, plan.Uploads[path])
		}
		api.log = nil
		if _, err := s.Commit(bookID, p.manifest, p.files, overwrite, ""); err != nil {
			t.Fatal(err)
		}
		step("commit")
	}
	publish(withMD5(newPkg("T", "a1", "a2")), false)
	publish(withMD5(newPkg("T2", "a1", "CHANGED")), true)

	audio := "audio/" + chap1 + "-01.m4a"
	if _, err := s.Locate(bookID, audio); err != nil {
		t.Fatal(err)
	}
	rc, err := s.Open(bookID, audio)
	if err != nil {
		t.Fatal(err)
	}
	_ = rc.Close()
	step("listen")
	if err := s.GC(context.Background()); err != nil {
		t.Fatal(err)
	}
	step("cleanup")
	if err := s.Delete(bookID); err != nil {
		t.Fatal(err)
	}
	step("unpublish")

	all := strings.Join(got, "\n")
	sum := sha256.Sum256([]byte(all))
	if h := hex.EncodeToString(sum[:]); h != mainOnlyRequests {
		t.Errorf("requests changed (%s):\n%s", h, all)
	}
	records := slices.DeleteFunc(got, func(l string) bool { return !strings.HasPrefix(l, "put books/") })
	if !slices.Equal(records, mainOnlyRecords) {
		t.Errorf("records changed: %q", records)
	}
}

var mainOnlyRecords = []string{
	"put books/aaaaaaaaaaaa/book.json a4e1010b8841c9877873fe5feabd3c29727c0546c987479a78955583ebf0d3d8",
	"put books/aaaaaaaaaaaa/book.json ef3fc8dc3e6d07ce4bd3403299cc397d7633ebcb84b80f6e7e7b7875624c7087",
}

const mainOnlyRequests = "366ef5e5fa45e84f84f4334a611cd149016198af04892843dc60bb92ecf71cff"
