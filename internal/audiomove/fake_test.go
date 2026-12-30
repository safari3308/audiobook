package audiomove

// An in-memory object storage for a real library.S3Store, whose presigned PUTs go to a local server.

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/safari3308/audiobook/internal/library"
	"github.com/safari3308/audiobook/internal/progress"
	"github.com/safari3308/audiobook/internal/storage"
)

type memStore struct {
	mu       sync.Mutex
	objs     map[string][]byte
	modified map[string]time.Time
	url      string
	// off makes every call fail; put stands before each upload and can refuse it or make it wait.
	off  bool
	put  func(ctx context.Context, key string) error
	puts int
}

func newMem(t *testing.T) *memStore {
	t.Helper()
	m := &memStore{objs: map[string][]byte{}, modified: map[string]time.Time{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, err := io.ReadAll(r.Body)
		if err != nil {
			return
		}
		key := strings.TrimPrefix(r.URL.Path, "/")
		m.mu.Lock()
		hook, off := m.put, m.off
		m.mu.Unlock()
		if hook != nil {
			if err := hook(r.Context(), key); err != nil {
				http.Error(w, "refused", http.StatusServiceUnavailable)
				return
			}
		}
		raw := sha256.Sum256(data)
		if off || r.Header.Get("x-amz-checksum-sha256") != base64.StdEncoding.EncodeToString(raw[:]) {
			http.Error(w, "refused", http.StatusBadRequest)
			return
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		m.puts++
		m.objs[key], m.modified[key] = data, time.Now()
	}))
	t.Cleanup(srv.Close)
	m.url = srv.URL
	return m
}

func (m *memStore) set(fn func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	fn()
}

func (m *memStore) err() error {
	if m.off {
		return errors.New("off")
	}
	return nil
}

func (m *memStore) Kind() string { return "s3" }

func (m *memStore) List(_ context.Context, prefix string, fn func([]storage.Object) error) error {
	m.mu.Lock()
	var out []storage.Object
	for k, v := range m.objs {
		if strings.HasPrefix(k, prefix) {
			sum := md5.Sum(v)
			out = append(out, storage.Object{Key: k, Size: int64(len(v)), MD5: hex.EncodeToString(sum[:]), LastModified: m.modified[k]})
		}
	}
	err := m.err()
	m.mu.Unlock()
	if err != nil {
		return err
	}
	if len(out) == 0 {
		return nil
	}
	return fn(out)
}

func (m *memStore) Open(_ context.Context, key string, r *storage.Range) (io.ReadCloser, storage.Object, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.err(); err != nil {
		return nil, storage.Object{}, err
	}
	v, ok := m.objs[key]
	if !ok {
		return nil, storage.Object{}, storage.ErrNotFound
	}
	sum := md5.Sum(v)
	obj := storage.Object{Key: key, Size: int64(len(v)), MD5: hex.EncodeToString(sum[:]), LastModified: m.modified[key]}
	start, length, err := r.Resolve(int64(len(v)))
	if err != nil {
		return nil, storage.Object{}, err
	}
	return io.NopCloser(bytes.NewReader(v[start : start+length])), obj, nil
}

func (m *memStore) Put(_ context.Context, key string, data []byte, _ string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.err(); err != nil {
		return err
	}
	m.objs[key], m.modified[key] = bytes.Clone(data), time.Now()
	return nil
}

func (m *memStore) PutStream(ctx context.Context, key string, r io.Reader, size int64, sha256Hex, _ string) (storage.Object, error) {
	m.mu.Lock()
	hook, off := m.put, m.off
	m.mu.Unlock()
	if hook != nil {
		if err := hook(ctx, key); err != nil {
			return storage.Object{}, storage.ErrUnavailable
		}
	}
	if off {
		return storage.Object{}, storage.ErrUnavailable
	}
	data, err := io.ReadAll(io.LimitReader(r, size+1))
	if err != nil {
		return storage.Object{}, err
	}
	if int64(len(data)) != size {
		return storage.Object{}, storage.ErrRefusedContent
	}
	h := sha256.Sum256(data)
	if hex.EncodeToString(h[:]) != sha256Hex {
		return storage.Object{}, storage.ErrRefusedContent
	}
	m.mu.Lock()
	now := time.Now()
	m.puts++
	m.objs[key], m.modified[key] = data, now
	m.mu.Unlock()
	sum := md5.Sum(data)
	return storage.Object{Key: key, Size: size, MD5: hex.EncodeToString(sum[:]), LastModified: now}, nil
}

func (m *memStore) Delete(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.objs, key)
	return m.err()
}

func (m *memStore) Check(context.Context) error { return m.err() }

func (m *memStore) PresignPut(_ context.Context, key string, _ time.Duration, sha256Hex, contentType string) (storage.DirectUpload, error) {
	raw, _ := hex.DecodeString(sha256Hex)
	return storage.DirectUpload{
		URL:     m.url + "/" + key,
		Headers: map[string]string{"x-amz-checksum-sha256": base64.StdEncoding.EncodeToString(raw), "content-type": contentType},
	}, nil
}

func (m *memStore) PresignGet(_ context.Context, key string, _ time.Duration, _ string) (string, error) {
	return m.url + "/" + key, nil
}

const (
	bookA = "aaaaaaaaaaaa"
	bookB = "bbbbbbbbbbbb"
	chap  = "111111111111"
	chap2 = "222222222222"
)

type book struct {
	manifest library.Manifest
	files    []library.File
	content  map[string][]byte
}

// newBook is a Book with two Parts of its own.
func newBook(id string) book {
	part := func(c string) library.PartRef {
		return library.PartRef{Index: 1, Audio: "audio/" + c + "-01.m4a", Timing: "timing/" + c + "-01.json", DurationSeconds: 60}
	}
	b := book{
		manifest: library.Manifest{ID: id, Title: "Book " + id[:1], Language: "en", DurationSeconds: 120, Chapters: []library.ChapterRef{
			{ID: chap, Title: "One", DurationSeconds: 60, Parts: []library.PartRef{part(chap)}},
			{ID: chap2, Title: "Two", DurationSeconds: 60, Parts: []library.PartRef{part(chap2)}},
		}},
		content: map[string][]byte{},
	}
	for _, c := range []string{chap, chap2} {
		for _, p := range []string{"chapters/" + c + ".json", "audio/" + c + "-01.m4a", "timing/" + c + "-01.json"} {
			data := []byte(id + p)
			b.content[p] = data
			s, m := sha256.Sum256(data), md5.Sum(data)
			b.files = append(b.files, library.File{Path: p, Size: int64(len(data)), SHA256: hex.EncodeToString(s[:]), MD5: hex.EncodeToString(m[:])})
		}
	}
	return b
}

type fixture struct {
	main, nas *memStore
	lib       *library.S3Store
	db        *progress.Store
	dbPath    string
	q         *Queue
	nasLimit  int64
}

// newFixture is a Library with the Books A and B published to the Main Storage, and its queue.
func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{main: newMem(t), nas: newMem(t), dbPath: filepath.Join(t.TempDir(), "app.db")}
	f.open(t)
	for _, id := range []string{bookA, bookB} {
		f.publish(t, newBook(id))
	}
	return f
}

// open opens the Library and the queue over the same buckets and database, as a start of Hosting does.
func (f *fixture) open(t *testing.T) {
	t.Helper()
	if f.db != nil {
		_ = f.db.Close()
	}
	var err error
	if f.lib, err = library.NewS3Store(f.main, 0, library.WithAudioStorage("nas", f.nas, f.nasLimit)); err != nil {
		t.Fatal(err)
	}
	if f.db, err = progress.Open(f.dbPath); err != nil {
		t.Fatal(err)
	}
	db := f.db
	t.Cleanup(func() { _ = db.Close() })
	if f.q, err = New(f.db.DB(), f.lib); err != nil {
		t.Fatal(err)
	}
	f.q.pauses = []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond, time.Millisecond}
	f.q.deleting = time.Millisecond
}

func (f *fixture) publish(t *testing.T, b book) {
	t.Helper()
	plan, err := f.lib.Plan(b.manifest.ID, b.files, true, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range plan.Need {
		for _, file := range b.files {
			if file.Path == path {
				f.main.set(func() {
					f.main.objs["blobs/"+file.SHA256], f.main.modified["blobs/"+file.SHA256] = b.content[path], time.Now()
				})
			}
		}
	}
	if _, err := f.lib.Commit(b.manifest.ID, b.manifest, b.files, true, ""); err != nil {
		t.Fatal(err)
	}
}

// run works the queue off in the background until the returned function is called.
func (f *fixture) run(t *testing.T) (stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	q := f.q
	go func() { defer close(done); q.Run(ctx) }()
	stop = func() { cancel(); <-done }
	t.Cleanup(stop)
	return stop
}

func (f *fixture) add(t *testing.T, book, to string) Move {
	t.Helper()
	m, err := f.q.Add(context.Background(), book, to, "admin@example.test")
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func (f *fixture) move(t *testing.T, id int64) Move {
	t.Helper()
	m, err := f.q.get(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// until waits for a move to reach a state.
func (f *fixture) until(t *testing.T, id int64, state State) Move {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		m := f.move(t, id)
		if m.State == state {
			return m
		}
		if time.Now().After(deadline) {
			t.Fatalf("move %d stays %s (%s), want %s", id, m.State, m.Error, state)
		}
	}
}

func (f *fixture) storageOf(t *testing.T, id string) string {
	t.Helper()
	info, err := f.lib.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	return info.AudioStorage
}

func blobs(m *memStore) (n int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for k := range m.objs {
		if strings.HasPrefix(k, "blobs/") {
			n++
		}
	}
	return n
}

// waiting makes every upload to m wait until release is called or the upload is given up, and tells of each.
func waiting(m *memStore) (started chan string, release func()) {
	started = make(chan string, 100)
	gate := make(chan struct{})
	m.set(func() {
		m.put = func(ctx context.Context, key string) error {
			started <- key
			select {
			case <-gate:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	})
	return started, sync.OnceFunc(func() { close(gate) })
}
