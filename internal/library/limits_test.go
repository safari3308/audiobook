package library

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/safari3308/audiobook/internal/storage"
	s3driver "github.com/safari3308/audiobook/internal/storage/s3"
)

// signedAPI is the in-memory bucket with the presigned URLs of the real S3 driver (signing needs no network).
type signedAPI struct {
	*fakeAPI
	signer *s3driver.Driver
}

func (a signedAPI) PresignPut(ctx context.Context, key string, ttl time.Duration, sha, contentType string) (storage.DirectUpload, error) {
	return a.signer.PresignPut(ctx, key, ttl, sha, contentType)
}

func (a signedAPI) PresignGet(ctx context.Context, key string, ttl time.Duration, contentType string) (string, error) {
	return a.signer.PresignGet(ctx, key, ttl, contentType)
}

// longPkg is a Book of exactly n files with Vietnamese titles; the files themselves do not exist.
func longPkg(n int) (Manifest, []File) {
	m := Manifest{ID: bookID, Title: "Truyện dài", Author: "Khuyết danh", Language: "vi", Voice: "Hải Đăng"}
	var files []File
	add := func(path string) string {
		files = append(files, File{Path: path, Size: 10_485_760, SHA256: sum([]byte(path)), MD5: "900150983cd24fb0d6963f7d28e17f72"})
		return path
	}
	extra := 2 * n % 3 // Parts the first Chapter gets on top of one, so that 3 files a Chapter add up to n
	for i := 0; len(files) < n; i++ {
		id := fmt.Sprintf("%012x", i)
		add("chapters/" + id + ".json")
		c := ChapterRef{ID: id, Title: fmt.Sprintf("Chương %d: Người lữ khách qua sông giữa đêm trăng lạnh", i+1), DurationSeconds: 412.3456789}
		for p := 1; p == 1 || (i == 0 && p <= 1+extra); p++ {
			c.Parts = append(c.Parts, PartRef{Index: p, Audio: add(fmt.Sprintf("audio/%s-%02d.m4a", id, p)), Timing: add(fmt.Sprintf("timing/%s-%02d.json", id, p)),
				DurationSeconds: 412.3456789, Size: 104_857_600,
				FirstSentence: "0a1b2c3d-120", LastSentence: "4e5f6a7b-239"})
		}
		m.Chapters = append(m.Chapters, c)
	}
	return m, files
}

// The largest Book the file limit allows fits every size limit along the way, with room to spare.
func TestSizeLimitsAgreeAtMaxFiles(t *testing.T) {
	signer, err := s3driver.New(storage.Config{
		"endpoint":  "abcdefghijkl.compat.objectstorage.eu-frankfurt-1.oraclecloud.com",
		"region":    "eu-frankfurt-1",
		"bucket":    strings.Repeat("b", 63),
		"accessKey": strings.Repeat("a", 40),
		"secretKey": "s",
	})
	if err != nil {
		t.Fatal(err)
	}
	api := newFake()
	s, err := NewS3Store(signedAPI{api, signer}, 0)
	if err != nil {
		t.Fatal(err)
	}
	m, files := longPkg(MaxFiles)
	if len(files) != MaxFiles {
		t.Fatalf("fixture has %d files", len(files))
	}

	plan, err := s.Plan(bookID, files, false, "")
	if err != nil || len(plan.Need) != MaxFiles {
		t.Fatalf("need %d, %v", len(plan.Need), err)
	}
	answer, _ := json.Marshal(plan)
	request, _ := json.Marshal(CommitRequest{Manifest: m, Files: files, Overwrite: true})
	stored, _ := json.Marshal(record{Manifest: m, Files: files})
	t.Logf("at %d files: plan answer %d, commit request %d, record %d bytes", MaxFiles, len(answer), len(request), len(stored))
	if len(answer)*3/2 > MaxPlanBytes || len(request)*3/2 > MaxPackageBytes || len(stored) > len(request) {
		t.Fatal("too little headroom")
	}

	_, tooMany := longPkg(MaxFiles + 1)
	if len(tooMany) != MaxFiles+1 {
		t.Fatalf("fixture has %d files", len(tooMany))
	}
	if _, err := s.Plan(bookID, tooMany, false, ""); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "20000") {
		t.Fatalf("one file over the limit: %v", err)
	}
}

// Commit must refuse a record that readRecord could not read after a restart.
func TestS3CommitRefusesARecordItCouldNotReadBack(t *testing.T) {
	s, api := newS3(t, 0)
	p := withMD5(newPkg("T", "a1", "a2"))
	plan, _ := s.Plan(bookID, p.files, false, "")
	for _, path := range plan.Need {
		api.upload(t, p, path, plan.Uploads[path])
	}
	size := func(m Manifest) int {
		m.PublishedAt = s.now().UTC()
		data, _ := json.Marshal(record{Manifest: m, Files: p.files})
		return len(data)
	}
	s.now = func() time.Time { return time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC) }
	m := p.manifest
	m.Author = strings.Repeat("a", MaxPackageBytes-size(m)+1)
	if _, err := s.Commit(bookID, m, p.files, false, ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("one byte over: %v", err)
	}
	m.Author = m.Author[1:]
	if _, err := s.Commit(bookID, m, p.files, false, ""); err != nil {
		t.Fatalf("at the limit: %v", err)
	}
	again, err := NewS3Store(api, 0)
	if err != nil {
		t.Fatal(err)
	}
	if info, err := again.Get(bookID); err != nil || info.Manifest.Author != m.Author {
		t.Fatalf("lost after a restart: %v", err)
	}
	if err := again.GC(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestStagedFilesSurviveARestart(t *testing.T) {
	s := newStore(t)
	p := newPkg("T", "a1", "a2")
	for path, body := range p.content {
		if err := s.Put(bookID, path, sum(body), bytes.NewReader(body)); err != nil {
			t.Fatal(err)
		}
	}
	// A file cut short, as after a power loss, is needed again.
	if err := os.Truncate(s.stagedPath(bookID, sum([]byte("a1"))), 1); err != nil {
		t.Fatal(err)
	}
	again, err := NewStore(s.dir)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := again.Plan(bookID, p.files, false, "")
	if err != nil || len(plan.Need) != 1 || plan.Need[0] != "audio/"+chap1+"-01.m4a" {
		t.Fatalf("%+v %v", plan, err)
	}
}

// An upload that takes days keeps its staging fresh, so a restart in the middle does not throw it away.
func TestAnUploadKeepsItsStagingFresh(t *testing.T) {
	s := newStore(t)
	put := func(body string) {
		if err := s.Put(bookID, "cover.png", sum([]byte(body)), strings.NewReader(body)); err != nil {
			t.Fatal(err)
		}
	}
	put("first")
	old := time.Now().Add(-2 * stagingTTL)
	if err := os.Chtimes(s.stagingDir(bookID), old, old); err != nil {
		t.Fatal(err)
	}
	put("second")
	if _, err := NewStore(s.dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.stagedPath(bookID, sum([]byte("first")))); err != nil {
		t.Fatal(err)
	}
}

func TestASlowUploadDoesNotBlockListeners(t *testing.T) {
	s := newStore(t)
	publish(t, s, newPkg("T", "a1", "a2"), false)
	body, w := io.Pipe()
	done := make(chan error, 1)
	go func() { done <- s.Put(bookID, "cover.png", sum([]byte("new")), body) }()
	if _, err := w.Write([]byte("n")); err != nil { // Put is now in the middle of the body
		t.Fatal(err)
	}
	located := make(chan error, 1)
	go func() {
		_, err := s.Locate(bookID, "cover.png")
		located <- err
	}()
	select {
	case err := <-located:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Locate waits for the upload")
	}
	_, _ = w.Write([]byte("ew"))
	_ = w.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestLocateRefusesASymlink(t *testing.T) {
	s := newStore(t)
	publish(t, s, newPkg("T", "a1", "a2"), false)
	cover := filepath.Join(s.dir, bookID, "cover.png")
	_ = os.Remove(cover)
	if err := os.Symlink("/etc/hosts", cover); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Locate(bookID, "cover.png"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

// A publish job may last MaxPlans * uploadTTL. Daily garbage collection must not take its first files.
func TestS3GCKeepsTheBlobsOfALongPublish(t *testing.T) {
	s, api := newS3(t, 0)
	p := withMD5(newPkg("T", "a1", "a2"))
	start := time.Now()
	at := func(d time.Duration) {
		api.now = start.Add(d)
		s.now = func() time.Time { return start.Add(d) }
	}
	send := func(n int) {
		t.Helper()
		plan, err := s.Plan(bookID, p.files, false, "")
		if err != nil {
			t.Fatal(err)
		}
		for _, path := range plan.Need[:min(n, len(plan.Need))] {
			api.upload(t, p, path, plan.Uploads[path])
		}
	}
	const longest = MaxPlans * uploadTTL
	at(0)
	send(1)
	for d := 24 * time.Hour; d < longest; d += 24 * time.Hour {
		at(d)
		send(1)
		if err := s.GC(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	at(longest)
	send(len(p.files))
	if err := s.GC(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Commit(bookID, p.manifest, p.files, false, ""); err != nil {
		t.Fatalf("commit after %v: %v", longest, err)
	}

	// What an abandoned publish left behind still goes, and a job that resumes it is asked for it again.
	orphans := withMD5(newPkg("T2", "b1", "b2"))
	p = orphans
	plan, err := s.Plan(bookID, p.files, true, "")
	if err != nil || len(plan.Need) != 2 {
		t.Fatalf("%v %v", plan.Need, err)
	}
	for _, path := range plan.Need {
		api.upload(t, p, path, plan.Uploads[path])
	}
	at(longest + gcGrace + time.Hour)
	if err := s.GC(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Commit(bookID, p.manifest, p.files, true, ""); !errors.Is(err, ErrConflict) {
		t.Fatalf("commit without the blobs: %v", err)
	}
	if plan, err := s.Plan(bookID, p.files, true, ""); err != nil || len(plan.Need) != 2 {
		t.Fatalf("%v %v", plan.Need, err)
	}
}

// `storage migrate` writes to the same folder from another process while Hosting runs.
func TestStoreSeesChangesMadeByAnotherProcess(t *testing.T) {
	s := newStore(t)
	other, err := NewStore(s.dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, title := range []string{"One", "Two"} { // same length: only the file itself differs
		publish(t, other, newPkg(title, "a1", "a2"), true)
		for range 2 {
			if info, err := s.Get(bookID); err != nil || info.Title != title || len(info.Files) != 7 {
				t.Fatalf("%q: %+v %v", title, info.Summary, err)
			}
		}
	}
	if err := other.Delete(bookID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(bookID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("after an unpublish: %v", err)
	}
}
