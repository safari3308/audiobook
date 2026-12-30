package library

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"net/url"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/safari3308/audiobook/internal/storage"
)

// fakeAPI is an in-memory object store.
type fakeAPI struct {
	mu       sync.Mutex
	objs     map[string][]byte
	modified map[string]time.Time
	now      time.Time
	failList bool
	failPut  bool
	calls    int
}

func newFake() *fakeAPI {
	return &fakeAPI{objs: map[string][]byte{}, modified: map[string]time.Time{}, now: time.Now()}
}

func (f *fakeAPI) Kind() string { return "s3" }

func (f *fakeAPI) List(_ context.Context, prefix string, fn func([]storage.Object) error) error {
	f.mu.Lock()
	f.calls++
	if f.failList {
		f.mu.Unlock()
		return errors.New("list failed")
	}
	var out []storage.Object
	for k, v := range f.objs {
		if strings.HasPrefix(k, prefix) {
			sum := md5.Sum(v)
			out = append(out, storage.Object{Key: k, Size: int64(len(v)), MD5: hex.EncodeToString(sum[:]), LastModified: f.modified[k]})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	f.mu.Unlock()
	if len(out) == 0 {
		return nil
	}
	return fn(out)
}

func (f *fakeAPI) Open(_ context.Context, key string, r *storage.Range) (io.ReadCloser, storage.Object, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	v, ok := f.objs[key]
	if !ok {
		return nil, storage.Object{}, storage.ErrNotFound
	}
	sum := md5.Sum(v)
	obj := storage.Object{Key: key, Size: int64(len(v)), MD5: hex.EncodeToString(sum[:]), LastModified: f.modified[key]}
	start, length, err := r.Resolve(int64(len(v)))
	if err != nil {
		return nil, storage.Object{}, err
	}
	return io.NopCloser(bytes.NewReader(v[start : start+length])), obj, nil
}

func (f *fakeAPI) Put(_ context.Context, key string, data []byte, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.failPut {
		return errors.New("put failed")
	}
	f.objs[key] = append([]byte(nil), data...)
	f.modified[key] = f.now
	return nil
}

func (f *fakeAPI) PutStream(_ context.Context, key string, r io.Reader, size int64, sha256Hex, _ string) (storage.Object, error) {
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
	if err := f.Put(context.Background(), key, data, ""); err != nil {
		return storage.Object{}, err
	}
	md := md5.Sum(data)
	f.mu.Lock()
	mod := f.modified[key]
	f.mu.Unlock()
	return storage.Object{Key: key, Size: size, MD5: hex.EncodeToString(md[:]), LastModified: mod}, nil
}

func (f *fakeAPI) Delete(_ context.Context, key string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	delete(f.objs, key)
	return nil
}

func (f *fakeAPI) Check(context.Context) error { return nil }

func (f *fakeAPI) PresignPut(_ context.Context, key string, _ time.Duration, sha256Hex, contentType string) (storage.DirectUpload, error) {
	raw, _ := hex.DecodeString(sha256Hex)
	return storage.DirectUpload{
		URL:     "https://bucket.test/" + key + "?sig=put",
		Headers: map[string]string{"x-amz-checksum-sha256": base64.StdEncoding.EncodeToString(raw), "content-type": contentType},
	}, nil
}

func (f *fakeAPI) PresignGet(_ context.Context, key string, _ time.Duration, contentType string) (string, error) {
	return "https://bucket.test/" + key + "?sig=get&response-content-type=" + url.QueryEscape(contentType), nil
}

// upload plays Studio's part: it stores the blob the way a presigned PUT would.
func (f *fakeAPI) upload(t *testing.T, p pkg, path string, up Upload) {
	t.Helper()
	body := p.content[path]
	raw := sha256sumRaw(body)
	if up.Headers["x-amz-checksum-sha256"] != base64.StdEncoding.EncodeToString(raw) {
		t.Fatalf("upload header for %s does not match the content", path)
	}
	u, err := url.Parse(up.URL)
	if err != nil {
		t.Fatal(err)
	}
	key := strings.TrimPrefix(u.Path, "/")
	_ = f.Put(context.Background(), key, body, "")
	f.mu.Lock()
	f.calls-- // uploads are not Hosting requests
	f.mu.Unlock()
}

func sha256sumRaw(b []byte) []byte {
	h, _ := hex.DecodeString(sum(b))
	return h
}

func withMD5(p pkg) pkg {
	files := make([]File, len(p.files))
	for i, f := range p.files {
		m := md5.Sum(p.content[f.Path])
		f.MD5 = hex.EncodeToString(m[:])
		files[i] = f
	}
	p.files = files
	return p
}

func newS3(t *testing.T, warn int) (*S3Store, *fakeAPI) {
	t.Helper()
	api := newFake()
	s, err := NewS3Store(api, warn)
	if err != nil {
		t.Fatal(err)
	}
	return s, api
}

func publishS3(t *testing.T, s *S3Store, api *fakeAPI, p pkg, overwrite bool) []string {
	t.Helper()
	plan, err := s.Plan(bookID, p.files, overwrite, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range plan.Need {
		api.upload(t, p, path, plan.Uploads[path])
	}
	if _, err := s.Commit(bookID, p.manifest, p.files, overwrite, ""); err != nil {
		t.Fatal(err)
	}
	return plan.Need
}

func TestS3PublishListGetUnpublish(t *testing.T) {
	s, api := newS3(t, 0)
	p := withMD5(newPkg("Dế Mèn", "a1", "a2"))
	if need := publishS3(t, s, api, p, false); len(need) != 7 {
		t.Fatalf("first publish needs %d files", len(need))
	}
	info, err := s.Get(bookID)
	if err != nil || info.Title != "Dế Mèn" || len(info.Files) != 7 || info.Manifest.Language != "vi" || info.PublishedAt.IsZero() {
		t.Fatalf("%+v %v", info, err)
	}
	if list, _ := s.List(); len(list) != 1 {
		t.Fatalf("%+v", list)
	}
	if _, ok := api.objs["books/"+bookID+"/book.json"]; !ok {
		t.Fatal("manifest object missing")
	}
	if err := s.Delete(bookID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(bookID); !errors.Is(err, ErrNotFound) {
		t.Fatal("still published")
	}
	if err := s.Delete(bookID); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if err := s.Delete("../x"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestS3RepublishUploadsOnlyChangedBlobs(t *testing.T) {
	s, api := newS3(t, 0)
	publishS3(t, s, api, withMD5(newPkg("T", "a1", "a2")), false)

	_, err := s.Plan(bookID, withMD5(newPkg("T", "a1", "a2")).files, false, "")
	var ex *ExistsError
	if !errors.As(err, &ex) {
		t.Fatalf("want ExistsError, got %v", err)
	}
	if _, err := s.Commit(bookID, newPkg("T", "a1", "a2").manifest, withMD5(newPkg("T", "a1", "a2")).files, false, ""); !errors.As(err, &ex) {
		t.Fatalf("commit must refuse a silent overwrite: %v", err)
	}

	need := publishS3(t, s, api, withMD5(newPkg("T2", "a1", "CHANGED")), true)
	if len(need) != 1 || need[0] != "audio/"+chap2+"-01.m4a" {
		t.Fatalf("need = %v", need)
	}
	if info, _ := s.Get(bookID); info.Title != "T2" {
		t.Fatalf("title = %q", info.Title)
	}
}

func TestS3PlanUploadsIdenticalContentOnce(t *testing.T) {
	s, _ := newS3(t, 0)
	p := withMD5(newPkg("T", "same", "same"))
	plan, err := s.Plan(bookID, p.files, false, "")
	if err != nil {
		t.Fatal(err)
	}
	// The two m4a files share a blob; the json files differ, so 7 paths need 6 uploads.
	if len(plan.Need) != 6 || len(plan.Uploads) != 6 {
		t.Fatalf("need=%d uploads=%d", len(plan.Need), len(plan.Uploads))
	}
}

func TestS3CommitVerifiesBlobs(t *testing.T) {
	s, api := newS3(t, 0)
	p := withMD5(newPkg("T", "a1", "a2"))
	plan, _ := s.Plan(bookID, p.files, false, "")
	for _, path := range plan.Need {
		api.upload(t, p, path, plan.Uploads[path])
	}
	// Missing blob.
	var victim File
	for _, f := range p.files {
		if strings.HasSuffix(f.Path, "-01.m4a") {
			victim = f
			break
		}
	}
	saved := api.objs[blobPrefix+victim.SHA256]
	delete(api.objs, blobPrefix+victim.SHA256)
	if _, err := s.Commit(bookID, p.manifest, p.files, false, ""); !errors.Is(err, ErrConflict) {
		t.Fatalf("missing blob: %v", err)
	}
	// Wrong size.
	api.objs[blobPrefix+victim.SHA256] = saved[:len(saved)-1]
	if _, err := s.Commit(bookID, p.manifest, p.files, false, ""); !errors.Is(err, ErrConflict) {
		t.Fatalf("short blob: %v", err)
	}
	// Same size, wrong content: ETag differs.
	api.objs[blobPrefix+victim.SHA256] = bytes.Repeat([]byte("x"), len(saved))
	if _, err := s.Commit(bookID, p.manifest, p.files, false, ""); !errors.Is(err, ErrConflict) {
		t.Fatalf("corrupt blob: %v", err)
	}
	if _, err := s.Get(bookID); err == nil {
		t.Fatal("nothing may be published after a failed commit")
	}
}

func TestS3Validation(t *testing.T) {
	s, _ := newS3(t, 0)
	p := newPkg("T", "a", "b") // no MD5
	if _, err := s.Plan(bookID, p.files, false, ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("plan without md5: %v", err)
	}
	if _, err := s.Commit(bookID, p.manifest, p.files, false, ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("commit without md5: %v", err)
	}
	if _, err := s.Plan("zz", p.files, false, ""); !errors.Is(err, ErrInvalid) {
		t.Fatal("bad id")
	}
	if _, err := s.Plan(bookID, []File{{Path: "x.txt"}}, false, ""); !errors.Is(err, ErrInvalid) {
		t.Fatal("bad path")
	}
	bad := withMD5(p)
	bad.files[0].MD5 = "zz"
	if err := ValidateFiles(bad.files); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bad md5: %v", err)
	}
	other := p.manifest
	other.ID = "bbbbbbbbbbbb"
	if _, err := s.Commit(bookID, other, withMD5(p).files, false, ""); !errors.Is(err, ErrInvalid) {
		t.Fatal("id mismatch")
	}
	if _, err := s.Commit(bookID, p.manifest, nil, false, ""); !errors.Is(err, ErrInvalid) {
		t.Fatal("no files")
	}
	if _, err := s.Commit(bookID, p.manifest, withMD5(p).files[:2], false, ""); !errors.Is(err, ErrInvalid) {
		t.Fatal("manifest mismatch")
	}
	if err := s.Put(bookID, "cover.png", sum(nil), nil); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("put: %v", err)
	}
}

func TestS3OpenAndLocate(t *testing.T) {
	s, api := newS3(t, 0)
	publishS3(t, s, api, withMD5(newPkg("T", "audio-bytes", "a2")), false)
	rc, err := s.Open(bookID, "audio/"+chap1+"-01.m4a")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(rc)
	_ = rc.Close()
	if string(b) != "audio-bytes" {
		t.Fatalf("%q", b)
	}
	loc, err := s.Locate(bookID, "audio/"+chap1+"-01.m4a")
	if err != nil || !strings.Contains(loc.URL, "sig=get") || loc.Path != "" {
		t.Fatalf("%+v %v", loc, err)
	}
	for _, path := range []string{"book.json", "../x", "audio/" + chap1 + "-09.m4a"} {
		if _, err := s.Locate(bookID, path); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s: %v", path, err)
		}
		if _, err := s.Open(bookID, path); !errors.Is(err, ErrNotFound) {
			t.Errorf("open %s: %v", path, err)
		}
	}
	if _, err := s.Locate("bbbbbbbbbbbb", "cover.png"); !errors.Is(err, ErrNotFound) {
		t.Fatal("unknown book")
	}
	// A blob that vanished from the bucket.
	for k := range api.objs {
		if strings.HasPrefix(k, blobPrefix) {
			delete(api.objs, k)
		}
	}
	if _, err := s.Open(bookID, "audio/"+chap1+"-01.m4a"); err == nil {
		t.Fatal("missing blob must fail")
	}
}

func TestS3GCDeletesOnlyOldUnreferencedBlobs(t *testing.T) {
	s, api := newS3(t, 0)
	publishS3(t, s, api, withMD5(newPkg("T", "a1", "a2")), false)
	before := len(api.objs)

	old := blobPrefix + sum([]byte("old-orphan"))
	fresh := blobPrefix + sum([]byte("fresh-orphan"))
	api.objs[old], api.objs[fresh] = []byte("o"), []byte("f")
	api.modified[old] = time.Now().Add(-gcGrace - time.Hour)
	api.modified[fresh] = time.Now()
	for k := range api.objs {
		if strings.HasPrefix(k, blobPrefix) && k != old && k != fresh {
			api.modified[k] = time.Now().Add(-gcGrace - time.Hour) // referenced and old: must stay
		}
	}
	if err := s.GC(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, ok := api.objs[old]; ok {
		t.Fatal("old orphan must go")
	}
	if _, ok := api.objs[fresh]; !ok {
		t.Fatal("fresh orphan is protected by the grace period")
	}
	if len(api.objs) != before+1 {
		t.Fatalf("referenced blobs must stay: %d vs %d", len(api.objs), before+1)
	}

	// Unpublish frees the old blobs.
	if err := s.Delete(bookID); err != nil {
		t.Fatal(err)
	}
	if err := s.GC(context.Background()); err != nil {
		t.Fatal(err)
	}
	for k := range api.objs {
		if strings.HasPrefix(k, blobPrefix) && k != fresh {
			t.Fatalf("blob %s survived unpublish", k)
		}
	}
	api.failList = true
	if err := s.GC(context.Background()); err == nil {
		t.Fatal("list failure must surface")
	}
}

func TestS3IndexRebuildsAtStartup(t *testing.T) {
	s, api := newS3(t, 0)
	publishS3(t, s, api, withMD5(newPkg("Dế Mèn", "a1", "a2")), false)
	api.objs["books/"+chap1+"/book.json"] = []byte("{not json")
	api.objs["books/notanid/book.json"] = []byte("{}")
	api.objs["books/bbbbbbbbbbbb/book.json"] = []byte(`{"manifest":{"id":"cccccccccccc"}}`) // id mismatch
	api.objs["books/"+bookID+"/other.txt"] = []byte("x")

	again, err := NewS3Store(api, 0)
	if err != nil {
		t.Fatal(err)
	}
	list, _ := again.List()
	if len(list) != 1 || list[0].Title != "Dế Mèn" {
		t.Fatalf("%+v", list)
	}
	// Two manifests could not be read: GC must not run, or it would delete their blobs.
	api.objs[blobPrefix+sum([]byte("orphan"))] = []byte("o")
	api.modified[blobPrefix+sum([]byte("orphan"))] = time.Now().Add(-gcGrace - time.Hour)
	if err := again.GC(context.Background()); err == nil {
		t.Fatal("GC must refuse to run after a partial index load")
	}
	if _, ok := api.objs[blobPrefix+sum([]byte("orphan"))]; !ok {
		t.Fatal("nothing may be deleted")
	}
	api.failList = true
	if _, err := NewS3Store(api, 0); err == nil {
		t.Fatal("list failure at startup must surface")
	}
}

func TestS3RequestCountingAndWarning(t *testing.T) {
	s, api := newS3(t, 3)
	clock := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return clock }
	start := s.Stats()
	if start.Kind != "s3" || start.RequestWarn != 3 {
		t.Fatalf("%+v", start)
	}
	publishS3(t, s, api, withMD5(newPkg("T", "a1", "a2")), false)
	st := s.Stats()
	if st.RequestsToday < 3 || !st.Warning {
		t.Fatalf("%+v", st)
	}
	clock = clock.Add(24 * time.Hour)
	if st := s.Stats(); st.RequestsToday != 0 || st.Warning {
		t.Fatalf("counter must reset on a new UTC day: %+v", st)
	}
	s.count(1)
	if st := s.Stats(); st.RequestsToday != 1 {
		t.Fatalf("%+v", st)
	}
	off, _ := newS3(t, 0)
	off.count(10_000)
	if st := off.Stats(); st.Warning {
		t.Fatal("warn 0 turns the warning off")
	}
}

func TestS3CommitFailureKeepsOldBook(t *testing.T) {
	s, api := newS3(t, 0)
	publishS3(t, s, api, withMD5(newPkg("T", "a1", "a2")), false)
	next := withMD5(newPkg("T2", "a1", "CHANGED"))
	plan, _ := s.Plan(bookID, next.files, true, "")
	for _, path := range plan.Need {
		api.upload(t, next, path, plan.Uploads[path])
	}
	api.failPut = true
	if _, err := s.Commit(bookID, next.manifest, next.files, true, ""); err == nil {
		t.Fatal("put failure must surface")
	}
	if info, _ := s.Get(bookID); info.Title != "T" {
		t.Fatalf("old book must stay live, got %q", info.Title)
	}
}

func TestFSBackendThroughInterface(t *testing.T) {
	var st Storage = newStore(t)
	p := newPkg("T", "a1", "a2")
	plan, err := st.Plan(bookID, p.files, false, "")
	if err != nil || plan.Uploads != nil {
		t.Fatalf("%+v %v", plan, err)
	}
	for _, path := range plan.Need {
		if err := st.Put(bookID, path, sum(p.content[path]), bytes.NewReader(p.content[path])); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := st.Commit(bookID, p.manifest, p.files, false, ""); err != nil {
		t.Fatal(err)
	}
	rc, err := st.Open(bookID, "cover.png")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(rc)
	_ = rc.Close()
	if string(b) != "png" {
		t.Fatalf("%q", b)
	}
	loc, err := st.Locate(bookID, "audio/"+chap1+"-01.m4a")
	if err != nil || loc.Path == "" || loc.URL != "" {
		t.Fatalf("%+v %v", loc, err)
	}
	for _, path := range []string{"book.json", "files.json", "../x"} {
		if _, err := st.Locate(bookID, path); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s: %v", path, err)
		}
	}
	if _, err := st.Locate("bbbbbbbbbbbb", "cover.png"); !errors.Is(err, ErrNotFound) {
		t.Fatal("unknown book")
	}
	if _, err := st.Open("bbbbbbbbbbbb", "cover.png"); !errors.Is(err, ErrNotFound) {
		t.Fatal("open unknown book")
	}
	if st.GC(context.Background()) != nil || st.Stats().Kind != "fs" {
		t.Fatal("fs gc/stats")
	}
}

func TestS3CommitAndGCAreSerialised(t *testing.T) {
	s, api := newS3(t, 0)
	p := withMD5(newPkg("T", "a1", "a2"))
	plan, _ := s.Plan(bookID, p.files, false, "")
	for _, path := range plan.Need {
		api.upload(t, p, path, plan.Uploads[path])
	}
	for k := range api.objs {
		api.modified[k] = time.Now().Add(-gcGrace - time.Hour) // every blob is old and, until commit, unreferenced
	}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); _ = s.GC(context.Background()) }()
	go func() { defer wg.Done(); _, _ = s.Commit(bookID, p.manifest, p.files, false, "") }()
	wg.Wait()
	if info, err := s.Get(bookID); err == nil {
		for _, f := range info.Files {
			if _, ok := api.objs[blobPrefix+f.SHA256]; !ok {
				t.Fatalf("a committed book lost the blob of %s", f.Path)
			}
		}
	}
}
