package library

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/safari3308/audiobook/internal/storage"
)

const cause = "dial tcp 192.0.2.7:443: refused"

// nasAPI is a further bucket that can be switched off, hang, or run a hook after it was listed.
type nasAPI struct {
	*fakeAPI
	signsAs   string // the host of the URLs it signs
	off, hang bool
	calls     atomic.Int64
	afterList func()
	// pages makes a listing arrive in that many pages, pageDelay apart.
	pages     int
	pageDelay time.Duration
	// remove, when set, stands before each delete and can fail it.
	remove func(ctx context.Context, key string) error
	// putStream, when set, overrides PutStream (used by move tests).
	putStream func(ctx context.Context, key string, r io.Reader, size int64, sha256Hex, contentType string) (storage.Object, error)
}

func (a *nasAPI) Delete(ctx context.Context, key string) error {
	if a.off {
		return errors.New(cause)
	}
	if a.remove != nil {
		if err := a.remove(ctx, key); err != nil {
			return err
		}
	}
	return a.fakeAPI.Delete(ctx, key)
}

func (a *nasAPI) fault(ctx context.Context) error {
	a.calls.Add(1)
	if a.hang {
		<-ctx.Done()
		return ctx.Err()
	}
	if a.off {
		return errors.New(cause)
	}
	return nil
}

func (a *nasAPI) List(ctx context.Context, prefix string, fn func([]storage.Object) error) error {
	if err := a.fault(ctx); err != nil {
		return err
	}
	for range a.pages {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(a.pageDelay):
			progressed(ctx)
		}
	}
	err := a.fakeAPI.List(ctx, prefix, fn)
	if hook := a.afterList; hook != nil {
		a.afterList = nil
		hook()
	}
	return err
}

func (a *nasAPI) Open(ctx context.Context, key string, r *storage.Range) (io.ReadCloser, storage.Object, error) {
	if err := a.fault(ctx); err != nil {
		return nil, storage.Object{}, err
	}
	return a.fakeAPI.Open(ctx, key, r)
}

func (a *nasAPI) Put(ctx context.Context, key string, data []byte, contentType string) error {
	if err := a.fault(ctx); err != nil {
		return err
	}
	return a.fakeAPI.Put(ctx, key, data, contentType)
}

func (a *nasAPI) PutStream(ctx context.Context, key string, r io.Reader, size int64, sha256Hex, contentType string) (storage.Object, error) {
	if err := a.fault(ctx); err != nil {
		return storage.Object{}, err
	}
	if a.putStream != nil {
		return a.putStream(ctx, key, r, size, sha256Hex, contentType)
	}
	return a.fakeAPI.PutStream(ctx, key, r, size, sha256Hex, contentType)
}

func (a *nasAPI) PresignPut(_ context.Context, key string, _ time.Duration, sha256Hex, contentType string) (storage.DirectUpload, error) {
	raw, _ := hex.DecodeString(sha256Hex)
	return storage.DirectUpload{
		URL:     "https://" + a.signsAs + "/" + key + "?sig=put",
		Headers: map[string]string{"x-amz-checksum-sha256": base64.StdEncoding.EncodeToString(raw), "content-type": contentType},
	}, nil
}

func (a *nasAPI) PresignGet(_ context.Context, key string, _ time.Duration, _ string) (string, error) {
	return "https://" + a.signsAs + "/" + key, nil // signing asks the bucket nothing
}

type twoStorages struct {
	s         *S3Store
	main, nas *nasAPI
	// The limits and the shown name of the Main Storage, as of the last restart.
	label               string
	mainLimit, nasLimit int64
}

func newTwo(t *testing.T) twoStorages {
	t.Helper()
	two := twoStorages{main: &nasAPI{fakeAPI: newFake(), signsAs: "bucket.test"}, nas: &nasAPI{fakeAPI: newFake(), signsAs: "nas.test"}}
	two.restart(t)
	return two
}

// restart opens the Library again over the same buckets, as after a restart of Hosting.
func (two *twoStorages) restart(t *testing.T) {
	t.Helper()
	s, err := NewS3Store(two.main, 0, WithAudioStorage("nas", two.nas, two.nasLimit), WithMainStorage(two.label, two.mainLimit))
	if err != nil {
		t.Fatal(err)
	}
	s.started = time.Time{} // as if it had been running for long; see stillDeleting
	two.s = s
}

// upload stores what a plan asked for, the audio in audio and the rest in the Main Storage.
func (two twoStorages) upload(t *testing.T, p pkg, plan PlanResult, audio *nasAPI) {
	t.Helper()
	for _, path := range plan.Need {
		api := two.main
		if audioRe.MatchString(path) {
			api = audio
		}
		api.upload(t, p, path, plan.Uploads[path])
	}
}

func (two twoStorages) publish(t *testing.T, p pkg, overwrite bool, storage string) []string {
	t.Helper()
	plan, err := two.s.Plan(bookID, p.files, overwrite, storage)
	if err != nil {
		t.Fatal(err)
	}
	audio := two.nas
	if info, _ := two.s.Get(bookID); (info.ID == "" && storageName(storage) == "") || (info.ID != "" && info.AudioStorage == "") {
		audio = two.main
	}
	two.upload(t, p, plan, audio)
	if _, err := two.s.Commit(bookID, p.manifest, p.files, overwrite, storage); err != nil {
		t.Fatal(err)
	}
	return plan.Need
}

func (two twoStorages) record(t *testing.T) record {
	t.Helper()
	var r record
	if err := json.Unmarshal(two.main.objs["books/"+bookID+"/book.json"], &r); err != nil {
		t.Fatal(err)
	}
	return r
}

// blobsOfPkg returns whether each blob of p is in the bucket, for its audio and for the rest.
func blobsOfPkg(api *nasAPI, p pkg) (audio, rest []bool) {
	for _, f := range p.files {
		_, ok := api.objs[blobPrefix+f.SHA256]
		if audioRe.MatchString(f.Path) {
			audio = append(audio, ok)
		} else {
			rest = append(rest, ok)
		}
	}
	return audio, rest
}

func all(want bool, got []bool) bool { return len(got) > 0 && !slices.Contains(got, !want) }

var firstAudio = "audio/" + chap1 + "-01.m4a"

func TestPublishToAnAudioStorage(t *testing.T) {
	two := newTwo(t)
	p := withMD5(newPkg("T", "a1", "a2"))
	two.publish(t, p, false, "nas")

	if audio, rest := blobsOfPkg(two.nas, p); !all(true, audio) || !all(false, rest) {
		t.Fatalf("nas: audio %v, rest %v", audio, rest)
	}
	if audio, rest := blobsOfPkg(two.main, p); !all(false, audio) || !all(true, rest) {
		t.Fatalf("main: audio %v, rest %v", audio, rest)
	}
	if two.record(t).AudioStorage != "nas" {
		t.Fatal("the record must name the Audio Storage")
	}
	if info, _ := two.s.Get(bookID); info.AudioStorage != "nas" {
		t.Fatalf("info: %q", info.AudioStorage)
	}
	id := string(two.main.objs[libraryKey])
	var mainFile, nasFile libraryFile
	if json.Unmarshal(two.main.objs[libraryKey], &mainFile) != nil || json.Unmarshal(two.nas.objs[libraryKey], &nasFile) != nil ||
		mainFile.ID == "" || nasFile.ID != mainFile.ID || mainFile.Storage != "main" || nasFile.Storage != "nas" {
		t.Fatalf("library files: %q and %q", id, two.nas.objs[libraryKey])
	}
	if loc, err := two.s.Locate(bookID, firstAudio); err != nil || !strings.HasPrefix(loc.URL, "https://nas.test/") {
		t.Fatalf("locate audio: %+v %v", loc, err)
	}
	if loc, err := two.s.Locate(bookID, "cover.png"); err != nil || !strings.HasPrefix(loc.URL, "https://bucket.test/") {
		t.Fatalf("locate cover: %+v %v", loc, err)
	}
	rc, err := two.s.Open(bookID, firstAudio)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(rc)
	_ = rc.Close()
	if string(b) != "a1" {
		t.Fatalf("%q", b)
	}

	// The next publish, with no wish as from an older Studio, stays there.
	next := withMD5(newPkg("T2", "a1", "CHANGED"))
	if need := two.publish(t, next, true, ""); len(need) != 1 {
		t.Fatalf("need = %v", need)
	}
	two.restart(t)
	if info, _ := two.s.Get(bookID); info.AudioStorage != "nas" || info.Title != "T2" {
		t.Fatalf("after a restart: %q %q", info.Title, info.AudioStorage)
	}
	if string(two.main.objs[libraryKey]) != id {
		t.Fatal("the id of the Library must not change")
	}
	// Another wish is a conflict, at plan and at commit.
	for _, wish := range []string{"main", "other"} {
		_, planErr := two.s.Plan(bookID, next.files, true, wish)
		_, commitErr := two.s.Commit(bookID, next.manifest, next.files, true, wish)
		for _, err := range []error{planErr, commitErr} {
			if !errors.Is(err, ErrConflict) || !strings.Contains(err.Error(), `"nas"`) {
				t.Fatalf("%s: %v", wish, err)
			}
		}
	}
	// Without overwrite the answer is still that the Book is published.
	var ex *ExistsError
	if _, err := two.s.Plan(bookID, next.files, false, "main"); !errors.As(err, &ex) {
		t.Fatal(err)
	}
	if _, err := two.s.Commit(bookID, next.manifest, next.files, false, "main"); !errors.As(err, &ex) {
		t.Fatal(err)
	}
	// After an unpublish the Storage can be chosen again.
	if err := two.s.Delete(bookID); err != nil {
		t.Fatal(err)
	}
	two.publish(t, p, false, "main")
	if two.record(t).AudioStorage != "" || strings.Contains(string(two.main.objs["books/"+bookID+"/book.json"]), "audioStorage") {
		t.Fatal("a Book on the Main Storage has no audioStorage")
	}
	if _, err := two.s.Plan(bookID, p.files, true, "nas"); !errors.Is(err, ErrConflict) || !strings.Contains(err.Error(), `"main"`) {
		t.Fatal(err)
	}
}

func TestSameContentAsAudioAndAsAnotherFileIsUploadedToBoth(t *testing.T) {
	two := newTwo(t)
	p := withMD5(newPkg("T", "png", "a2")) // the first audio file and the cover are the same bytes
	if need := two.publish(t, p, false, "nas"); len(need) != len(p.files) {
		t.Fatalf("need = %v", need)
	}
}

func TestAudioStorageThatIsOff(t *testing.T) {
	two := newTwo(t)
	p := withMD5(newPkg("T", "a1", "a2"))
	two.publish(t, p, false, "nas")
	record := string(two.main.objs["books/"+bookID+"/book.json"])

	two.nas.off = true
	two.nas.calls.Store(0)
	two.restart(t) // Hosting starts, and asks the Audio Storage nothing
	if n := two.nas.calls.Load(); n != 0 {
		t.Fatalf("startup made %d requests to the Audio Storage", n)
	}
	refused := func(err error) {
		t.Helper()
		var se *StorageError
		if !errors.Is(err, ErrStorageUnavailable) || !errors.As(err, &se) || se.Storage != "nas" {
			t.Fatalf("err = %v", err)
		}
		if strings.Contains(err.Error(), "192.0.2.7") {
			t.Fatal("the cause must not be repeated to the publisher")
		}
	}
	next := withMD5(newPkg("T2", "a1", "a2"))
	_, err := two.s.Plan(bookID, next.files, true, "")
	refused(err)
	_, err = two.s.Commit(bookID, next.manifest, next.files, true, "")
	refused(err)
	_, err = two.s.Open(bookID, firstAudio)
	refused(err)
	if len(two.s.holds) != 0 {
		t.Fatal("a refused commit must release its blobs")
	}
	if string(two.main.objs["books/"+bookID+"/book.json"]) != record {
		t.Fatal("the published Book must stay as it is")
	}
	if _, err := two.s.Locate(bookID, firstAudio); err != nil {
		t.Fatalf("signing needs no request: %v", err)
	}
	if _, err := two.s.Locate(bookID, "chapters/"+chap1+".json"); err != nil {
		t.Fatalf("text: %v", err)
	}
	if err := two.s.Delete(bookID); err != nil {
		t.Fatalf("unpublish: %v", err)
	}
}

func TestAudioStorageThatDoesNotAnswer(t *testing.T) {
	two := newTwo(t)
	if two.s.audio["nas"].timeout != audioTimeout {
		t.Fatal("calls to an Audio Storage have their own timeout")
	}
	p := withMD5(newPkg("T", "a1", "a2"))
	two.publish(t, p, false, "nas")
	two.nas.hang = true
	two.s.audio["nas"].timeout = 20 * time.Millisecond
	start := time.Now()
	if _, err := two.s.Plan(bookID, p.files, true, ""); !errors.Is(err, ErrStorageUnavailable) {
		t.Fatal(err)
	}
	if _, err := two.s.Open(bookID, firstAudio); !errors.Is(err, ErrStorageUnavailable) {
		t.Fatal(err)
	}
	if time.Since(start) > 5*time.Second {
		t.Fatal("Hosting must not wait long")
	}
}

// endedListing answers as the client does when its context ends between two pages: some objects and no error.
type endedListing struct{ *nasAPI }

func (a endedListing) List(ctx context.Context, _ string, _ func([]storage.Object) error) error {
	<-ctx.Done()
	return nil
}

func TestCutListingIsAnError(t *testing.T) {
	b := &bucket{drv: endedListing{&nasAPI{fakeAPI: newFake()}}, now: time.Now, timeout: time.Millisecond}
	ctx, cancel := b.ctx()
	defer cancel()
	if _, err := b.blobs(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
}

func TestOpenReportsAMissingAudioBlob(t *testing.T) {
	two := newTwo(t)
	p := withMD5(newPkg("T", "a1", "a2"))
	two.publish(t, p, false, "nas")
	for k := range two.nas.objs {
		delete(two.nas.objs, k)
	}
	if _, err := two.s.Open(bookID, firstAudio); !errors.Is(err, ErrObjectNotFound) {
		t.Fatal(err)
	}
}

func TestBookFromBeforeSeveralStorages(t *testing.T) {
	s, api := newS3(t, 0)
	p := withMD5(newPkg("T", "a1", "a2"))
	publishS3(t, s, api, p, false)

	two := twoStorages{main: &nasAPI{fakeAPI: api, signsAs: "bucket.test"}, nas: &nasAPI{fakeAPI: newFake(), signsAs: "nas.test"}}
	two.restart(t)
	if loc, err := two.s.Locate(bookID, firstAudio); err != nil || !strings.HasPrefix(loc.URL, "https://bucket.test/") {
		t.Fatalf("%+v %v", loc, err)
	}
	if _, err := two.s.Plan(bookID, p.files, true, "nas"); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	two.nas.off = true
	two.publish(t, withMD5(newPkg("T2", "a1", "a2")), true, "") // needs the Main Storage only
	if two.record(t).AudioStorage != "" {
		t.Fatal("it stays on the Main Storage")
	}
}

func TestForeignAudioStorageIsRefused(t *testing.T) {
	for name, fill := range map[string]map[string]string{
		"another id":           {libraryKey: `{"id":"0123","storage":"nas"}`},
		"blobs and no id":      {blobPrefix + sum([]byte("x")): "x"},
		"an unreadable id":     {libraryKey: "not json"},
		"an id without a name": {libraryKey: `{}`},
	} {
		two := newTwo(t)
		for k, v := range fill {
			two.nas.objs[k] = []byte(v)
		}
		p := withMD5(newPkg("T", "a1", "a2"))
		_, planErr := two.s.Plan(bookID, p.files, false, "nas")
		_, commitErr := two.s.Commit(bookID, p.manifest, p.files, false, "nas")
		for _, err := range []error{planErr, commitErr} {
			if !errors.Is(err, ErrStorageUnavailable) || !strings.Contains(err.Error(), "another Library") {
				t.Fatalf("%s: %v", name, err)
			}
		}
		if len(two.nas.objs) != len(fill) || string(two.nas.objs[libraryKey]) != fill[libraryKey] {
			t.Fatalf("%s: nothing may be written there", name)
		}
	}
}

func TestAudioStorageWithOurIDIsUsed(t *testing.T) {
	two := newTwo(t)
	two.nas.objs[libraryKey] = []byte(strings.Replace(string(two.main.objs[libraryKey]), `"main"`, `"nas"`, 1))
	two.nas.objs[blobPrefix+sum([]byte("x"))] = []byte("x")
	two.publish(t, withMD5(newPkg("T", "a1", "a2")), false, "nas")
}

func TestStorageThatIsNotConfigured(t *testing.T) {
	two := newTwo(t)
	p := withMD5(newPkg("T", "a1", "a2"))
	if _, err := two.s.Plan(bookID, p.files, false, "gone"); !errors.Is(err, ErrStorageUnavailable) || err.Error() != `storage "gone" is not configured` {
		t.Fatal(err)
	}
	if _, err := two.s.Commit(bookID, p.manifest, p.files, false, "gone"); !errors.Is(err, ErrStorageUnavailable) {
		t.Fatal(err)
	}
	two.publish(t, p, false, "nas")

	s, err := NewS3Store(two.main, 0) // the Storage was removed from the configuration
	if err != nil {
		t.Fatal(err)
	}
	if list, _ := s.List(); len(list) != 1 {
		t.Fatal("the Book stays listed")
	}
	if _, err := s.Locate(bookID, "chapters/"+chap1+".json"); err != nil {
		t.Fatalf("it can be read: %v", err)
	}
	_, locate := s.Locate(bookID, firstAudio)
	_, open := s.Open(bookID, firstAudio)
	_, plan := s.Plan(bookID, p.files, true, "")
	_, commit := s.Commit(bookID, p.manifest, p.files, true, "")
	for _, err := range []error{locate, open, plan, commit} {
		if !errors.Is(err, ErrStorageUnavailable) || !strings.Contains(err.Error(), `"nas"`) {
			t.Fatal(err)
		}
	}
	two.restart(t) // and configured again
	if _, err := two.s.Locate(bookID, firstAudio); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(bookID); err != nil {
		t.Fatal(err)
	}
}

func TestLibraryIDMustBeReadable(t *testing.T) {
	broken := newFake()
	broken.objs[libraryKey] = []byte("not json")
	refusing := newFake()
	refusing.failPut = true
	for name, main := range map[string]storage.Driver{
		"unreadable":   broken,
		"not writable": refusing,
		"no answer":    &nasAPI{fakeAPI: newFake(), off: true},
	} {
		if _, err := NewS3Store(main, 0, WithAudioStorage("nas", newFake(), 0)); err == nil {
			t.Errorf("%s: Hosting must not start", name)
		}
	}
	// Without further Storages the id is neither read nor made.
	alone := newFake()
	alone.objs[libraryKey] = []byte("not json")
	if _, err := NewS3Store(alone, 0); err != nil {
		t.Fatal(err)
	}
}

func TestAudioStorageThatRefusesItsID(t *testing.T) {
	two := newTwo(t)
	two.nas.failPut = true
	p := withMD5(newPkg("T", "a1", "a2"))
	if _, err := two.s.Plan(bookID, p.files, false, "nas"); !errors.Is(err, ErrStorageUnavailable) {
		t.Fatal(err)
	}
	two.nas.failPut, two.nas.failList = false, true
	if _, err := two.s.Plan(bookID, p.files, false, "nas"); !errors.Is(err, ErrStorageUnavailable) {
		t.Fatal(err)
	}
}

// Hosting restarted after the uploads, so the commit has no plan. A cleanup runs after the Audio Storage was
// listed and before the record is written: it must take nothing of the Book.
func TestCommitWithoutPlanIsSafeFromCleanup(t *testing.T) {
	two := newTwo(t)
	p := withMD5(newPkg("T", "a1", "a2"))
	plan, err := two.s.Plan(bookID, p.files, false, "nas")
	if err != nil {
		t.Fatal(err)
	}
	two.main.now = time.Now().Add(-gcGrace - time.Hour)
	two.upload(t, p, plan, two.nas)
	two.restart(t)
	ran := false
	two.nas.afterList = func() {
		ran = true
		two.s.op.Lock()
		byBucket := two.s.blobsInUse()
		two.s.op.Unlock()
		for _, f := range p.files {
			used := byBucket[two.s.main]
			if audioRe.MatchString(f.Path) {
				used = byBucket[two.s.audio["nas"]]
			}
			if !used[f.SHA256] {
				t.Errorf("%s is not held", f.Path)
			}
		}
		if err := two.s.GC(context.Background()); err != nil {
			t.Error(err)
		}
	}
	if _, err := two.s.Commit(bookID, p.manifest, p.files, false, "nas"); err != nil {
		t.Fatal(err)
	}
	if !ran || len(two.s.holds) != 0 {
		t.Fatalf("ran = %v, holds = %d", ran, len(two.s.holds))
	}
	if _, rest := blobsOfPkg(two.main, p); !all(true, rest) {
		t.Fatal("the cleanup took files of the Book")
	}
}

func TestBookChangedWhileItsAudioWasChecked(t *testing.T) {
	p := withMD5(newPkg("T", "a1", "a2"))
	other := withMD5(newPkg("Other", "a1", "a2"))
	for name, tc := range map[string]struct {
		publishedFirst bool
		meanwhile      func(t *testing.T, two twoStorages)
	}{
		"unpublished": {true, func(t *testing.T, two twoStorages) {
			if err := two.s.Delete(bookID); err != nil {
				t.Fatal(err)
			}
		}},
		"published by another":          {false, func(t *testing.T, two twoStorages) { two.publish(t, other, false, "nas") }},
		"published on the Main Storage": {false, func(t *testing.T, two twoStorages) { two.publish(t, other, false, "") }},
	} {
		two := newTwo(t)
		if tc.publishedFirst {
			two.publish(t, p, false, "nas")
		} else {
			plan, err := two.s.Plan(bookID, p.files, false, "nas")
			if err != nil {
				t.Fatal(err)
			}
			two.upload(t, p, plan, two.nas)
		}
		two.nas.afterList = func() { tc.meanwhile(t, two) }
		if _, err := two.s.Commit(bookID, p.manifest, p.files, true, "nas"); !errors.Is(err, ErrConflict) {
			t.Errorf("%s: %v", name, err)
		}
		if info, err := two.s.Get(bookID); (tc.publishedFirst && err == nil) || info.Title == "T" {
			t.Errorf("%s: nothing may be written", name)
		}
		if len(two.s.holds) != 0 {
			t.Errorf("%s: not released", name)
		}
	}
}

func TestFilesystemHasNoFurtherStorage(t *testing.T) {
	s := newStore(t)
	p := newPkg("T", "a1", "a2")
	if _, err := s.Plan(bookID, p.files, false, "main"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Plan(bookID, p.files, false, "nas"); !errors.Is(err, ErrStorageUnavailable) {
		t.Fatal(err)
	}
	if _, err := s.Commit(bookID, p.manifest, p.files, false, "nas"); !errors.Is(err, ErrStorageUnavailable) {
		t.Fatal(err)
	}
}

func TestAudioOptions(t *testing.T) {
	ok := S3Config{Endpoint: "nas.example.com", Region: "r", Bucket: "b", AccessKey: "a", SecretKey: "s"}
	opts, err := audioOptions([]AudioBucket{{Name: "nas", Config: ok}})
	if err != nil || len(opts) != 1 {
		t.Fatal(err)
	}
	bad := ok
	bad.Endpoint = "not a host"
	if _, err := audioOptions([]AudioBucket{{Name: "nas", Config: bad}}); err == nil || !strings.Contains(err.Error(), `"nas"`) {
		t.Fatal(err)
	}
}

func TestMigrateRefusesBooksWithAudioElsewhere(t *testing.T) {
	two := newTwo(t)
	two.publish(t, withMD5(newPkg("T", "a1", "a2")), false, "nas")
	dst := newStore(t)
	_, err := Migrate(context.Background(), two.s, dst, nil, t.Logf)
	if err == nil || !strings.Contains(err.Error(), `storage "nas"`) {
		t.Fatal(err)
	}
	if list, _ := dst.List(); len(list) != 0 {
		t.Fatal("nothing may be copied")
	}
}
