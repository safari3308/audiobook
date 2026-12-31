package server_test

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/safari3308/audiobook/internal/book"
	hostingcfg "github.com/safari3308/audiobook/internal/config/hosting"
	studiocfg "github.com/safari3308/audiobook/internal/config/studio"
	"github.com/safari3308/audiobook/internal/library"
	"github.com/safari3308/audiobook/internal/narrate"
	"github.com/safari3308/audiobook/internal/publish"
	"github.com/safari3308/audiobook/internal/server/hosting"
	"github.com/safari3308/audiobook/internal/server/studio"
	"github.com/safari3308/audiobook/internal/server/web"
	"github.com/safari3308/audiobook/internal/storage"
)

const largeChapters = 2010

// largeParts gives every third Chapter three Parts, so 2,010 Chapters make 3,350 Parts and 8,711 files.
func largeParts(i int) int {
	if i%3 == 0 {
		return 3
	}
	return 1
}

type largeBook struct {
	chapters, narrated int           // the first narrated Chapters have audio, the rest have none
	parts              func(int) int // Parts of Chapter i
	recordsOnly        bool          // leave out the audio and timing files themselves
}

// create writes the Book straight into a Studio store: tiny files, realistic text sizes.
func (lb largeBook) create(t testing.TB, store *book.Store) string {
	t.Helper()
	nb := book.NewBook{Title: "Truyện dài nhiều chương", Author: "Khuyết danh", Language: "vi", Cover: &book.Cover{Ext: ".png", Data: []byte("png")}}
	for i := range lb.chapters {
		nb.Chapters = append(nb.Chapters, book.NewChapter{
			Title:      fmt.Sprintf("Chương %d: Người lữ khách qua sông giữa đêm trăng lạnh", i+1),
			Paragraphs: []book.RawParagraph{{Kind: book.KindText, Text: fmt.Sprintf("Câu số %d.", i)}},
		})
	}
	man, err := store.Create(nb)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetVoice(man.ID, "Hải Đăng", 1); err != nil {
		t.Fatal(err)
	}
	dir, err := store.Dir(man.ID)
	if err != nil {
		t.Fatal(err)
	}
	write := func(rel string, v any) {
		data, ok := v.([]byte)
		if !ok {
			data, _ = json.Marshal(v)
		}
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, rel)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, rel), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for i, c := range man.Chapters[:lb.narrated] {
		content, err := store.ChapterContent(man.ID, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		rec := narrate.Record{Voice: "Hải Đăng", Language: "vi", Speed: 1, TextHash: narrate.TextHash(content.Paragraphs), CreatedAt: time.Now()}
		timings := map[int][]byte{}
		for p := 1; p <= lb.parts(i); p++ {
			stem := fmt.Sprintf("%s-%02d", c.ID, p)
			if !lb.recordsOnly {
				write("audio/"+stem+".m4a", []byte("audio "+stem))
				timings[p] = []byte(`{"part":"` + stem + `"}`)
			}
			rec.Parts = append(rec.Parts, narrate.PartInfo{Index: p, File: stem + ".m4a", DurationSeconds: 412.3456789, Size: 9, FirstSentence: "0a1b2c3d-120", LastSentence: "4e5f6a7b-239"})
		}
		if err := narrate.SaveRecord(store.DB(), man.ID, c.ID, rec, timings); err != nil {
			t.Fatal(err)
		}
	}
	return man.ID
}

// memBucket is an in-memory object store whose presigned PUTs are served over loopback HTTP.
type memBucket struct {
	mu   sync.Mutex
	objs map[string][]byte
	url  string
	// refuse answers 403 to an upload, as an object store does once a presigned URL has expired.
	refuse func() bool
}

func newMemBucket(t testing.TB) *memBucket {
	b := &memBucket{objs: map[string][]byte{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		if b.refuse != nil && b.refuse() {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if raw, _ := hex.DecodeString(shaHex(data)); r.Header.Get("x-amz-checksum-sha256") != base64.StdEncoding.EncodeToString(raw) {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_ = b.Put(r.Context(), strings.TrimPrefix(r.URL.Path, "/"), data, "")
	}))
	t.Cleanup(srv.Close)
	b.url = srv.URL
	return b
}

func (b *memBucket) Kind() string { return "s3" }

func (b *memBucket) List(_ context.Context, prefix string, fn func([]storage.Object) error) error {
	b.mu.Lock()
	var out []storage.Object
	for k, v := range b.objs {
		if strings.HasPrefix(k, prefix) {
			sum := md5.Sum(v)
			out = append(out, storage.Object{Key: k, Size: int64(len(v)), MD5: hex.EncodeToString(sum[:]), LastModified: time.Now()})
		}
	}
	b.mu.Unlock()
	if len(out) == 0 {
		return nil
	}
	return fn(out)
}

func (b *memBucket) Open(_ context.Context, key string, r *storage.Range) (io.ReadCloser, storage.Object, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	v, ok := b.objs[key]
	if !ok {
		return nil, storage.Object{}, storage.ErrNotFound
	}
	sum := md5.Sum(v)
	obj := storage.Object{Key: key, Size: int64(len(v)), MD5: hex.EncodeToString(sum[:]), LastModified: time.Now()}
	start, length, err := r.Resolve(int64(len(v)))
	if err != nil {
		return nil, storage.Object{}, err
	}
	return io.NopCloser(bytes.NewReader(v[start : start+length])), obj, nil
}

func (b *memBucket) Put(_ context.Context, key string, data []byte, _ string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.objs[key] = bytes.Clone(data)
	return nil
}

func (b *memBucket) PutStream(_ context.Context, key string, r io.Reader, size int64, sha256Hex, _ string) (storage.Object, error) {
	data, err := io.ReadAll(io.LimitReader(r, size+1))
	if err != nil {
		return storage.Object{}, err
	}
	if int64(len(data)) != size || shaHex(data) != sha256Hex {
		return storage.Object{}, storage.ErrRefusedContent
	}
	_ = b.Put(context.Background(), key, data, "")
	sum := md5.Sum(data)
	return storage.Object{Key: key, Size: size, MD5: hex.EncodeToString(sum[:]), LastModified: time.Now()}, nil
}

func (b *memBucket) Delete(_ context.Context, key string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.objs, key)
	return nil
}

func (b *memBucket) Check(context.Context) error { return nil }

// PresignPut pads the query to the length of a real Signature V4 URL (measured in internal/library).
func (b *memBucket) PresignPut(_ context.Context, key string, _ time.Duration, sha, contentType string) (storage.DirectUpload, error) {
	raw, _ := hex.DecodeString(sha)
	return storage.DirectUpload{
		URL:     b.url + "/" + key + "?X-Amz-Signature=" + strings.Repeat("a", 420),
		Headers: map[string]string{"x-amz-checksum-sha256": base64.StdEncoding.EncodeToString(raw), "content-type": contentType},
	}, nil
}

func (b *memBucket) PresignGet(_ context.Context, key string, _ time.Duration, _ string) (string, error) {
	return b.url + "/" + key, nil
}

func newLargeStudio(t testing.TB, lb largeBook) (*book.Store, *narrate.Manager, string) {
	t.Helper()
	store, err := book.NewStore(filepath.Join(t.TempDir(), "books"))
	if err != nil {
		t.Fatal(err)
	}
	return store, narrate.NewManager(store, &fakeTTS{}, copyEncoder{}), lb.create(t, store)
}

func hostingFor(lib library.Storage) http.Handler {
	return hosting.New(hostingcfg.Config{}, nil, "x", hosting.Deps{Library: lib, PublishToken: testToken})
}

func onePart(int) int { return 1 }

func TestPublishLargeBook(t *testing.T) {
	store, narration, id := newLargeStudio(t, largeBook{chapters: largeChapters, narrated: largeChapters, parts: largeParts})
	const wantFiles = 1 + largeChapters + 2*3350

	libDir, bucket := filepath.Join(t.TempDir(), "library"), newMemBucket(t)
	for name, open := range map[string]func() (library.Storage, error){
		"filesystem": func() (library.Storage, error) { return library.NewStore(libDir) },
		"s3":         func() (library.Storage, error) { return library.NewS3Store(bucket, 0) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			lib, err := open()
			if err != nil {
				t.Fatal(err)
			}
			hosting := httptest.NewServer(hostingFor(lib))
			defer hosting.Close()
			mgr := publish.NewManager(store, narration, publish.NewClient(hosting.URL, testToken))

			if err := mgr.Start(id, publish.Options{}); err != nil {
				t.Fatal(err)
			}
			mgr.Wait()
			if j := mgr.Job(id); j.State != publish.JobDone || j.FilesDone != wantFiles || j.FilesTotal != wantFiles {
				t.Fatalf("job = %+v", j)
			}

			reopened, err := open()
			if err != nil {
				t.Fatal(err)
			}
			info, err := reopened.Get(id)
			if err != nil || len(info.Manifest.Chapters) != largeChapters || len(info.Files) != wantFiles {
				t.Fatalf("after a restart: %d chapters, %d files, %v", len(info.Manifest.Chapters), len(info.Files), err)
			}
			if err := reopened.GC(context.Background()); err != nil {
				t.Fatal(err)
			}
			rc, err := reopened.Open(id, info.Manifest.Chapters[0].Parts[2].Audio)
			if err != nil {
				t.Fatal(err)
			}
			defer rc.Close()
			if data, _ := io.ReadAll(rc); !strings.HasPrefix(string(data), "audio ") {
				t.Fatalf("audio = %q", data)
			}
		})
	}
}

// Only the files of this publish can block it; the forecast with all audio is there from the start.
func TestReadinessReportsTheFileLimitNowAndWithAllAudio(t *testing.T) {
	many := func(int) int { return 999 }
	// 10 narrated Chapters of 999 Parts and the cover are 19,991 files. Each Chapter without audio adds 1 now
	// and 3 once it has audio.
	for _, c := range []struct {
		chapters, files, later int
		over, overLater        string
	}{
		{13, 19_994, library.MaxFiles, "", ""},
		{14, 19_995, library.MaxFiles + 3, "", publish.OverFiles},
		{19, library.MaxFiles, library.MaxFiles + 18, "", publish.OverFiles},
		{20, library.MaxFiles + 1, library.MaxFiles + 21, publish.OverFiles, publish.OverFiles},
	} {
		store, narration, id := newLargeStudio(t, largeBook{chapters: c.chapters, narrated: 10, parts: many, recordsOnly: true})
		r, err := publish.CheckReadiness(store, narration, "", id)
		if err != nil || r.Files != c.files || r.FilesWithAllAudio != c.later || r.MaxFiles != library.MaxFiles ||
			r.OverLimit != c.over || r.OverLimitLater != c.overLater || r.Ready != 10 || r.Included != c.chapters {
			t.Fatalf("%+v %v", r, err)
		}
		_, err = publish.Prepare(store, narration, "", id)
		// Without the audio files Prepare fails anyway; the limit is checked first.
		if !errors.Is(err, publish.ErrNotReady) || strings.Contains(err.Error(), "at most 20000") != (c.over != "") {
			t.Fatalf("%d chapters: %v", c.chapters, err)
		}
	}
}

func TestPublishAsksForANewPlanWhenUploadURLsExpire(t *testing.T) {
	for name, c := range map[string]struct {
		perPlan     int // uploads accepted after each plan; the rest get 403
		state       string
		done, plans int
	}{
		"carries on":           {perPlan: 10, state: publish.JobDone, done: 25, plans: 3},
		"refused for good":     {perPlan: 0, state: publish.JobFailed, done: 0, plans: 2},
		"stops after 20 plans": {perPlan: 1, state: publish.JobFailed, done: 20, plans: 20},
	} {
		t.Run(name, func(t *testing.T) {
			store, narration, id := newLargeStudio(t, largeBook{chapters: 8, narrated: 8, parts: onePart})
			var plans, left atomic.Int32
			bucket := newMemBucket(t)
			bucket.refuse = func() bool { return left.Add(-1) < 0 }
			lib, err := library.NewS3Store(bucket, 0)
			if err != nil {
				t.Fatal(err)
			}
			hh := hostingFor(lib)
			hosting := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, "/plan") {
					plans.Add(1)
					left.Store(int32(c.perPlan))
				}
				hh.ServeHTTP(w, r)
			}))
			defer hosting.Close()
			mgr := publish.NewManager(store, narration, publish.NewClient(hosting.URL, testToken))
			if err := mgr.Start(id, publish.Options{}); err != nil {
				t.Fatal(err)
			}
			mgr.Wait()
			j := mgr.Job(id)
			if j.State != c.state || j.FilesDone != c.done || j.FilesTotal != 25 || int(plans.Load()) != c.plans {
				t.Fatalf("plans = %d, job = %+v", plans.Load(), j)
			}
			if c.state == publish.JobFailed && !strings.Contains(j.Error, "403") {
				t.Fatalf("error = %q", j.Error)
			}
			if c.state == publish.JobDone && j.BytesDone != j.BytesTotal {
				t.Fatalf("bytes: %+v", j)
			}
		})
	}
}

func TestStatusWhilePublishingUsesTheJobsOwnPackage(t *testing.T) {
	store, narration, id := newLargeStudio(t, largeBook{chapters: 2, narrated: 2, parts: onePart})
	lib, err := library.NewStore(filepath.Join(t.TempDir(), "library"))
	if err != nil {
		t.Fatal(err)
	}
	hh := hostingFor(lib)
	hold := make(chan struct{})
	var publishes atomic.Int32
	hosting := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/plan") && publishes.Add(1) == 2 {
			<-hold
		}
		hh.ServeHTTP(w, r)
	}))
	defer hosting.Close()
	mgr := publish.NewManager(store, narration, publish.NewClient(hosting.URL, testToken))
	if err := mgr.Start(id, publish.Options{}); err != nil {
		t.Fatal(err)
	}
	mgr.Wait()
	if err := mgr.Start(id, publish.Options{Overwrite: true}); err != nil {
		t.Fatal(err)
	}
	st, err := mgr.Status(id)
	close(hold)
	if err != nil || st.State != "published" || st.Job.State != publish.JobRunning {
		t.Errorf("%+v %v", st, err)
	}
	mgr.Wait()
}

func TestPublishBodyLimit(t *testing.T) {
	h, _ := hostingHandler(t, testToken)
	// JSON white space, so that only the size can be wrong.
	pad := func(n int) []byte { return append(bytes.Repeat([]byte(" "), n-2), "{}"...) }
	for _, route := range []string{"plan", "commit"} {
		url := publishBase + "/books/aaaaaaaaaaaa/" + route
		if rec := hcall(h, http.MethodPost, url, testToken, pad(library.MaxPackageBytes+1), nil); rec.Code != http.StatusRequestEntityTooLarge || !strings.Contains(rec.Body.String(), "at most 16 MB") {
			t.Fatalf("%s over the limit = %d %s", route, rec.Code, rec.Body)
		}
		if rec := hcall(h, http.MethodPost, url, testToken, pad(library.MaxPackageBytes), nil); rec.Code != http.StatusBadRequest || strings.Contains(rec.Body.String(), "invalid JSON") {
			t.Fatalf("%s at the limit = %d %s", route, rec.Code, rec.Body)
		}
	}
	// Every other route keeps 1 MB.
	studio, _ := studioHandler(t)
	if rec := call(t, studio, http.MethodPut, "/api/studio/books/aaaaaaaaaaaa", string(pad(web.MaxJSONBody+1))); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid JSON") {
		t.Fatalf("studio body = %d %s", rec.Code, rec.Body)
	}
}

func TestPublishSendsAgainWhatHostingLostBeforeCommit(t *testing.T) {
	for name, c := range map[string]struct {
		losses, commits, done int
		state                 string
	}{
		"once":  {losses: 1, commits: 2, done: 8, state: publish.JobDone},
		"twice": {losses: 2, commits: 3, done: 9, state: publish.JobDone},
		"every": {losses: 99, commits: 3, done: 9, state: publish.JobFailed},
	} {
		t.Run(name, func(t *testing.T) {
			store, narration, id := newLargeStudio(t, largeBook{chapters: 2, narrated: 2, parts: onePart}) // 7 files
			bucket := newMemBucket(t)
			lib, err := library.NewS3Store(bucket, 0)
			if err != nil {
				t.Fatal(err)
			}
			hh := hostingFor(lib)
			var commits atomic.Int32
			hosting := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, "/commit") && int(commits.Add(1)) <= c.losses {
					_ = bucket.Delete(r.Context(), "blobs/"+shaHex([]byte("png")))
				}
				hh.ServeHTTP(w, r)
			}))
			defer hosting.Close()
			mgr := publish.NewManager(store, narration, publish.NewClient(hosting.URL, testToken))
			if err := mgr.Start(id, publish.Options{}); err != nil {
				t.Fatal(err)
			}
			mgr.Wait()
			j := mgr.Job(id)
			if j.State != c.state || int(commits.Load()) != c.commits || j.FilesDone != c.done || j.FilesTotal != c.done {
				t.Fatalf("commits = %d, job = %+v", commits.Load(), j)
			}
			if c.state == publish.JobFailed && !strings.Contains(j.Error, "was not uploaded") {
				t.Fatalf("error = %q", j.Error)
			}
		})
	}
}

// Hosting unpublishes, but the answer never reaches Studio. Clicking Unpublish again must settle it.
func TestUnpublishAgainAfterALostAnswer(t *testing.T) {
	store, narration, id := newLargeStudio(t, largeBook{chapters: 2, narrated: 2, parts: onePart})
	lib, err := library.NewS3Store(newMemBucket(t), 0)
	if err != nil {
		t.Fatal(err)
	}
	hh := hostingFor(lib)
	var deletes atomic.Int32
	hosting := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete && deletes.Add(1) == 1 {
			hh.ServeHTTP(httptest.NewRecorder(), r)
			panic(http.ErrAbortHandler) // closes the connection without an answer
		}
		hh.ServeHTTP(w, r)
	}))
	defer hosting.Close()
	mgr := publish.NewManager(store, narration, publish.NewClient(hosting.URL, testToken))
	studio := studio.New(studiocfg.Config{}, nil, "x", studio.Deps{Books: store, Publish: mgr})
	if err := mgr.Start(id, publish.Options{}); err != nil {
		t.Fatal(err)
	}
	mgr.Wait()

	url := "/api/studio/books/" + id + "/publish"
	if rec := call(t, studio, http.MethodDelete, url, ""); rec.Code != http.StatusBadGateway {
		t.Fatalf("lost answer = %d %s", rec.Code, rec.Body)
	}
	if _, err := lib.Get(id); !errors.Is(err, library.ErrNotFound) {
		t.Fatalf("Hosting still has the book: %v", err)
	}
	if st, err := mgr.Status(id); err != nil || st.State != "none" {
		t.Fatalf("Studio asks Hosting and notices: %+v %v", st, err)
	}
	if rec := call(t, studio, http.MethodDelete, url, ""); rec.Code != http.StatusNoContent {
		t.Fatalf("again = %d %s", rec.Code, rec.Body)
	}
	if st, err := mgr.Status(id); err != nil || st.State != "none" || st.PublishedAt != "" || st.Job != nil {
		t.Fatalf("%+v %v", st, err)
	}
}
