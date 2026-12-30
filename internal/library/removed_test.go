package library

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/safari3308/audiobook/internal/storage"
)

var removedBook = removedPrefix + bookID + ".json"

func unpublish(t *testing.T, s *S3Store) {
	t.Helper()
	if err := s.Delete(bookID); err != nil {
		t.Fatal(err)
	}
}

func clean(t *testing.T, s *S3Store) {
	t.Helper()
	if err := s.GC(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func blobsIn(api *nasAPI) int {
	objs, _ := storage.ListAll(context.Background(), api.fakeAPI, blobPrefix)
	return len(objs)
}

func stored(t *testing.T, api *fakeAPI) removedEntry {
	t.Helper()
	api.mu.Lock()
	defer api.mu.Unlock()
	var e removedEntry
	if err := json.Unmarshal(api.objs[removedBook], &e); err != nil {
		t.Fatal(err)
	}
	return e
}

func files(e removedEntry) (n int) {
	for _, r := range e.Records {
		n += len(r.Files)
	}
	return n
}

// publishedNow returns two Storages with a Book published a moment ago, its audio in nas.
func publishedNow(t *testing.T) (twoStorages, pkg) {
	t.Helper()
	two := newTwo(t)
	p := withMD5(newPkg("T", "a1", "a2"))
	two.publish(t, p, false, "nas")
	return two, p
}

func (two twoStorages) gone(t *testing.T) {
	t.Helper()
	if m, n := blobsIn(two.main), blobsIn(two.nas); m != 0 || n != 0 {
		t.Fatalf("%d blobs left in main, %d in nas", m, n)
	}
	if two.main.has(removedBook) || len(two.s.removed) != 0 {
		t.Fatal("the entry is still there")
	}
}

func TestUnpublishFreesNewFilesAtOnce(t *testing.T) {
	two, p := publishedNow(t)
	unpublish(t, two.s)
	if n := files(stored(t, two.main.fakeAPI)); n != len(p.files) {
		t.Fatalf("%d files listed", n)
	}
	if !requested(two.s) {
		t.Fatal("no cleanup asked for")
	}
	clean(t, two.s)
	two.gone(t)
}

func TestUnpublishKeepsWhatAnotherBookUses(t *testing.T) {
	two, _ := publishedNow(t)
	other := withMD5(newPkg("Other", "a1", "o2")) // shares a1, the cover and the timings
	other.manifest.ID = otherID
	plan, err := two.s.Plan(otherID, other.files, false, "nas")
	if err != nil {
		t.Fatal(err)
	}
	two.upload(t, other, plan, two.nas)
	if _, err := two.s.Commit(otherID, other.manifest, other.files, false, "nas"); err != nil {
		t.Fatal(err)
	}
	unpublish(t, two.s)
	clean(t, two.s)
	audio, rest := blobsOfPkg(two.nas, other)
	if !all(true, audio) {
		t.Fatalf("the other Book lost audio: %v %v", audio, rest)
	}
	if _, rest := blobsOfPkg(two.main, other); !all(true, rest) {
		t.Fatalf("the other Book lost files: %v", rest)
	}
	if two.nas.has(blobPrefix + sum([]byte("a2"))) {
		t.Fatal("what only the unpublished Book had is left")
	}
	// What the other Book uses is listed again by its own unpublish, so the entry has nothing left.
	if two.main.has(removedBook) {
		t.Fatalf("entry left: %+v", stored(t, two.main.fakeAPI))
	}
}

func TestPublishAgainAtOnceLosesNothing(t *testing.T) {
	two, p := publishedNow(t)
	unpublish(t, two.s)
	two.publish(t, p, false, "nas") // nothing is uploaded again
	clean(t, two.s)
	audio, _ := blobsOfPkg(two.nas, p)
	_, rest := blobsOfPkg(two.main, p)
	if !all(true, audio) || !all(true, rest) || two.main.has(removedBook) {
		t.Fatalf("%v %v, entry %v", audio, rest, two.main.has(removedBook))
	}
}

func TestPublishWhileTheRemovedFilesAreBeingDeleted(t *testing.T) {
	two, p := publishedNow(t)
	unpublish(t, two.s)
	started, release := slowDeletes(two.nas)
	done := cleanInBackground(two.s, context.Background())
	recv(t, "no delete", started)
	planned := make(chan []string, 1)
	go func() { planned <- two.publish(t, p, false, "nas") }()
	time.Sleep(50 * time.Millisecond)
	close(release)
	select {
	case need := <-planned:
		if len(need) == 0 {
			t.Fatal("the deleted blob was not asked for")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the publish did not end")
	}
	if err := result(t, done); err != nil {
		t.Fatal(err)
	}
	audio, _ := blobsOfPkg(two.nas, p)
	if !all(true, audio) {
		t.Fatalf("lost audio: %v", audio)
	}
}

func TestPublishToAnotherStorageAfterAnUnpublish(t *testing.T) {
	two, p := publishedNow(t)
	unpublish(t, two.s)
	two.publish(t, p, false, "") // counts as the first publish
	clean(t, two.s)
	if audio, _ := blobsOfPkg(two.nas, p); !all(false, audio) {
		t.Fatalf("audio left in nas: %v", audio)
	}
	audio, rest := blobsOfPkg(two.main, p)
	if !all(true, audio) || !all(true, rest) || two.main.has(removedBook) {
		t.Fatalf("%v %v", audio, rest)
	}
}

func TestUnpublishWhileTheAudioStorageIsOff(t *testing.T) {
	two, _ := publishedNow(t)
	two.nas.off = true
	unpublish(t, two.s)
	if err := two.s.GC(context.Background()); err == nil {
		t.Fatal("the nas cannot be cleaned")
	}
	if blobsIn(two.main) != 0 || files(stored(t, two.main.fakeAPI)) != 2 {
		t.Fatalf("%d blobs in main, entry %+v", blobsIn(two.main), stored(t, two.main.fakeAPI))
	}
	two.restart(t)
	if !requested(two.s) {
		t.Fatal("a start with entries asks for a cleanup")
	}
	two.nas.off = false
	clean(t, two.s)
	two.gone(t)
}

func TestUnpublishingAgainAddsToTheEntry(t *testing.T) {
	two, _ := publishedNow(t)
	two.nas.off = true
	unpublish(t, two.s)
	_ = two.s.GC(context.Background())
	next := withMD5(newPkg("T2", "b1", "b2"))
	two.publish(t, next, false, "")
	unpublish(t, two.s)
	if e := stored(t, two.main.fakeAPI); len(e.Records) != 2 {
		t.Fatalf("%+v", e)
	}
	two.nas.off = false
	clean(t, two.s)
	two.gone(t)
}

// Hosting stopped between the two writes of an unpublish, in either order of what reached the bucket.
func TestRestartBetweenTheTwoWrites(t *testing.T) {
	t.Run("the record is still there", func(t *testing.T) {
		two, p := publishedNow(t)
		e := removedEntry{Records: []removedRecord{{PublishedAt: two.record(t).Manifest.PublishedAt, AudioStorage: "nas", Files: p.files}}}
		data, err := json.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}
		two.main.set(removedBook, data, time.Now())
		two.restart(t)
		if two.main.has(removedBook) || requested(two.s) {
			t.Fatal("the entry of an interrupted unpublish is dropped")
		}
		clean(t, two.s)
		if audio, _ := blobsOfPkg(two.nas, p); !all(true, audio) {
			t.Fatalf("lost audio: %v", audio)
		}
	})
	t.Run("the record is gone", func(t *testing.T) {
		two, _ := publishedNow(t)
		unpublish(t, two.s)
		two.restart(t)
		clean(t, two.s)
		two.gone(t)
	})
}

// A Book published again while files of the unpublish before wait for a Storage is not that interrupted
// unpublish.
func TestRestartAfterPublishingAgainKeepsTheEntry(t *testing.T) {
	two, p := publishedNow(t)
	two.nas.off = true
	unpublish(t, two.s)
	_ = two.s.GC(context.Background())
	two.publish(t, withMD5(newPkg("T2", "b1", "b2")), false, "")
	two.restart(t)
	two.nas.off = false
	clean(t, two.s)
	if audio, _ := blobsOfPkg(two.nas, p); !all(false, audio) {
		t.Fatalf("audio left in nas: %v", audio)
	}
	if two.main.has(removedBook) {
		t.Fatal("the entry is still there")
	}
}

func TestAFailedDeleteOfARemovedFileIsInDoubt(t *testing.T) {
	two, p := publishedNow(t)
	unpublish(t, two.s)
	two.nas.remove = func(context.Context, string) error { return context.DeadlineExceeded }
	if err := two.s.GC(context.Background()); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	_, err := two.s.Plan(bookID, p.files, false, "nas")
	inDoubt(t, err)
	// After a restart too, although the files are new.
	two.restart(t)
	two.s.started = time.Now()
	_, err = two.s.Plan(bookID, p.files, false, "nas")
	inDoubt(t, err)
	_, err = two.s.Commit(bookID, p.manifest, p.files, false, "nas")
	inDoubt(t, err)
	later(two.s)
	if _, err := two.s.Plan(bookID, p.files, false, "nas"); err != nil {
		t.Fatal(err)
	}
}

// failingAPI is a Main Storage whose writes can fail.
type failingAPI struct {
	*fakeAPI
	removeErr error
	putErr    error
}

func (a *failingAPI) Delete(ctx context.Context, key string) error {
	if a.removeErr != nil {
		return a.removeErr
	}
	return a.fakeAPI.Delete(ctx, key)
}

func (a *failingAPI) Put(ctx context.Context, key string, data []byte, contentType string) error {
	if a.putErr != nil && strings.HasPrefix(key, removedPrefix) {
		return a.putErr
	}
	return a.fakeAPI.Put(ctx, key, data, contentType)
}

func newFailing(t *testing.T) (*S3Store, *failingAPI, pkg) {
	t.Helper()
	api := &failingAPI{fakeAPI: newFake()}
	s, err := NewS3Store(api, 0)
	if err != nil {
		t.Fatal(err)
	}
	p := withMD5(newPkg("T", "a1", "a2"))
	publishS3(t, s, api.fakeAPI, p, false)
	return s, api, p
}

func TestUnpublishThatCannotWriteKeepsTheBook(t *testing.T) {
	for name, fail := range map[string]func(*failingAPI){
		"the entry":  func(a *failingAPI) { a.putErr = errors.New("down") },
		"the record": func(a *failingAPI) { a.removeErr = errors.New("down") },
	} {
		t.Run(name, func(t *testing.T) {
			s, api, p := newFailing(t)
			fail(api)
			if err := s.Delete(bookID); err == nil {
				t.Fatal("no error")
			}
			if _, err := s.Get(bookID); err != nil {
				t.Fatal(err)
			}
			api.putErr, api.removeErr = nil, nil
			clean(t, s)
			for _, f := range p.files {
				if !api.has(blobPrefix + f.SHA256) {
					t.Fatalf("lost %s", f.Path)
				}
			}
		})
	}
}

func TestARecentFileOfTheMainStorageIsInDoubtAfterAFailedDelete(t *testing.T) {
	s, api, p := newFailing(t)
	unpublish(t, s)
	api.removeErr = errors.New("503")
	if err := s.GC(context.Background()); err == nil {
		t.Fatal("no error")
	}
	api.removeErr = nil
	_, err := s.Plan(bookID, p.files, false, "")
	if !errors.Is(err, ErrStorageUnavailable) || !strings.Contains(err.Error(), "still deleting") {
		t.Fatal(err)
	}
	_, err = s.Commit(bookID, p.manifest, p.files, false, "")
	if !errors.Is(err, ErrStorageUnavailable) {
		t.Fatal(err)
	}
}

func TestEntryThatCannotBeReadDeletesNothing(t *testing.T) {
	two, _ := publishedNow(t)
	unpublish(t, two.s)
	two.main.set(removedBook, []byte("not json"), time.Now())
	two.main.set(removedPrefix+"other.txt", []byte("x"), time.Now())
	before := blobsIn(two.nas)
	two.restart(t)
	clean(t, two.s)
	if blobsIn(two.nas) != before {
		t.Fatal("files deleted without an entry")
	}
}

func TestUnreadableRecordKeepsRemovedFiles(t *testing.T) {
	two, _ := publishedNow(t)
	unpublish(t, two.s)
	two.main.set(bookPrefix+otherID+"/"+manifestName, []byte("{"), time.Now())
	main, nas := blobsIn(two.main), blobsIn(two.nas)
	two.restart(t)
	_ = two.s.GC(context.Background())
	if blobsIn(two.main) != main || blobsIn(two.nas) != nas {
		t.Fatal("deleted while a record could not be read")
	}
}

func TestRemovedFilesOfAStorageThatIsNotConfiguredWait(t *testing.T) {
	two, p := publishedNow(t)
	unpublish(t, two.s)
	s, err := NewS3Store(two.main, 0)
	if err != nil {
		t.Fatal(err)
	}
	clean(t, s)
	if audio, _ := blobsOfPkg(two.nas, p); !all(true, audio) || files(stored(t, two.main.fakeAPI)) != 2 {
		t.Fatalf("%v, %+v", audio, stored(t, two.main.fakeAPI))
	}
	if s.retrying {
		t.Fatal("nothing to try again")
	}
	two.restart(t)
	clean(t, two.s)
	two.gone(t)
}

func TestForeignBucketKeepsRemovedFiles(t *testing.T) {
	two, p := publishedNow(t)
	unpublish(t, two.s)
	two.nas.set(libraryKey, []byte(`{"id":"other","storage":"nas"}`), time.Now())
	if err := two.s.GC(context.Background()); !errors.Is(err, ErrStorageUnavailable) {
		t.Fatal(err)
	}
	if audio, _ := blobsOfPkg(two.nas, p); !all(true, audio) {
		t.Fatalf("deleted in a foreign bucket: %v", audio)
	}
}

func TestCleanupIsAskedForAgainWhileFilesAreLeft(t *testing.T) {
	two, _ := publishedNow(t)
	two.s.retryAfter = time.Millisecond
	two.nas.off = true
	unpublish(t, two.s)
	requested(two.s)
	_ = two.s.GC(context.Background())
	recv(t, "not asked again", two.s.GCRequested())
}

func TestMigrateIntoALibraryWithRemovedFiles(t *testing.T) {
	src := newStore(t)
	p := withMD5(newPkg("T", "a1", "a2"))
	publish(t, src, p, false)
	api := &failingAPI{fakeAPI: newFake()}
	dst, err := NewS3Store(api, 0)
	if err != nil {
		t.Fatal(err)
	}
	publishS3(t, dst, api.fakeAPI, p, false)
	unpublish(t, dst)
	// The command is a process that has just started.
	if dst, err = NewS3Store(api, 0); err != nil {
		t.Fatal(err)
	}
	api.removeErr = errors.New("down")
	if _, err := Migrate(context.Background(), src, dst, fakeUpload(api.fakeAPI), t.Logf); err == nil {
		t.Fatal("the entry could not be dropped")
	}
	api.removeErr = nil
	res, err := Migrate(context.Background(), src, dst, fakeUpload(api.fakeAPI), t.Logf)
	if err != nil || res.Books != 1 || res.Failed != 0 || api.has(removedBook) {
		t.Fatalf("%+v, %v", res, err)
	}
}

// A Storage that was emptied or made anew has no library.json and nothing left to delete.
func TestAnEntryEndsWhenItsStorageWasEmptied(t *testing.T) {
	two, _ := publishedNow(t)
	unpublish(t, two.s)
	two.nas.fakeAPI = newFake()
	clean(t, two.s)
	clean(t, two.s)
	if two.main.has(removedBook) || len(two.s.removed) != 0 {
		t.Fatalf("entry left: %+v", stored(t, two.main.fakeAPI))
	}
}

// A bucket with blobs and no library.json is not ours: nothing in it is deleted or forgotten.
func TestAnEntryStaysWhileAnUnclaimedStorageHoldsBlobs(t *testing.T) {
	two, _ := publishedNow(t)
	unpublish(t, two.s)
	if err := two.nas.Delete(context.Background(), libraryKey); err != nil {
		t.Fatal(err)
	}
	before := blobsIn(two.nas)
	clean(t, two.s)
	if blobsIn(two.nas) != before || !two.main.has(removedBook) {
		t.Fatalf("%d of %d blobs, entry %v", blobsIn(two.nas), before, two.main.has(removedBook))
	}
}

// An entry that cannot be written after a cleanup is reported and kept for the next one.
func TestCleanupSaysWhenAnEntryCannotBeWritten(t *testing.T) {
	two, _ := publishedNow(t)
	unpublish(t, two.s)
	if two.s.Freeing()["nas"] == 0 {
		t.Fatal("nothing listed as being freed")
	}
	two.nas.off = true
	two.main.failPut = true
	err := two.s.GC(context.Background())
	if err == nil || !strings.Contains(err.Error(), "removed files of book") {
		t.Fatalf("err = %v", err)
	}
	two.main.failPut, two.nas.off = false, false
	clean(t, two.s)
	two.gone(t)
}
