package library

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func (f *fakeAPI) has(key string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, ok := f.objs[key]
	return ok
}

func (f *fakeAPI) set(key string, data []byte, modified time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.objs[key], f.modified[key] = data, modified
}

var longAgo = time.Now().Add(-gcGrace - time.Hour)

// orphan puts an old blob nothing references into api and returns its key.
func orphan(api *nasAPI, content string) string {
	key := blobPrefix + sum([]byte(content))
	api.set(key, []byte(content), longAgo)
	return key
}

// claimed returns two Storages with a Book whose audio is in nas, and every blob old.
func claimed(t *testing.T) (twoStorages, pkg) {
	t.Helper()
	two := newTwo(t)
	two.main.now, two.nas.now = longAgo, longAgo
	p := withMD5(newPkg("T", "a1", "a2"))
	two.publish(t, p, false, "nas")
	return two, p
}

func recv(t *testing.T, what string, c <-chan struct{}) {
	t.Helper()
	select {
	case <-c:
	case <-time.After(5 * time.Second):
		t.Fatal(what)
	}
}

// slowDeletes makes each delete in api wait until release is closed, and reports on started.
func slowDeletes(api *nasAPI) (started, release chan struct{}) {
	started, release = make(chan struct{}, 100), make(chan struct{})
	api.remove = func(ctx context.Context, _ string) error {
		started <- struct{}{}
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return started, release
}

func cleanInBackground(s *S3Store, ctx context.Context) chan error {
	done := make(chan error, 1)
	go func() { done <- s.GC(ctx) }()
	return done
}

func result(t *testing.T, done chan error) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(5 * time.Second):
		t.Fatal("the cleanup did not end")
		return nil
	}
}

func TestCleanupDeletesOnlyWhatABucketDoesNotUse(t *testing.T) {
	two, p := claimed(t)
	audioSHA, coverSHA := sum([]byte("a1")), sum([]byte("png"))
	// The same blobs in the other bucket are used by nothing there.
	two.main.set(blobPrefix+audioSHA, []byte("a1"), longAgo)
	two.nas.set(blobPrefix+coverSHA, []byte("png"), longAgo)
	old := orphan(two.nas, "old")
	two.nas.set(blobPrefix+sum([]byte("new")), []byte("new"), time.Now())
	if err := two.s.GC(context.Background()); err != nil {
		t.Fatal(err)
	}
	if two.main.has(blobPrefix+audioSHA) || two.nas.has(blobPrefix+coverSHA) || two.nas.has(old) {
		t.Fatal("unused blobs must go")
	}
	if !two.nas.has(blobPrefix + sum([]byte("new"))) {
		t.Fatal("a new blob is kept")
	}
	audio, _ := blobsOfPkg(two.nas, p)
	_, rest := blobsOfPkg(two.main, p)
	if !all(true, audio) || !all(true, rest) {
		t.Fatalf("the Book lost files: %v %v", audio, rest)
	}
	// After an unpublish both lose theirs.
	if err := two.s.Delete(bookID); err != nil {
		t.Fatal(err)
	}
	if err := two.s.GC(context.Background()); err != nil {
		t.Fatal(err)
	}
	audio, _ = blobsOfPkg(two.nas, p)
	if !all(false, audio) {
		t.Fatalf("audio left: %v", audio)
	}
}

func TestSlowDeleteHoldsUpNothing(t *testing.T) {
	two, p := claimed(t)
	for _, c := range []string{"o1", "o2", "o3"} {
		orphan(two.nas, c)
	}
	mainOld := orphan(two.main, "main-old")
	started, release := slowDeletes(two.nas)
	done := cleanInBackground(two.s, context.Background())
	recv(t, "no delete", started)
	if two.s.audio["nas"].deleteTimeout != audioDeleteTimeout {
		t.Fatal("deletes in an Audio Storage have their own timeout")
	}

	// A commit, a publish and an unpublish answer while the delete goes on.
	answered := make(chan struct{})
	go func() {
		defer close(answered)
		if _, err := two.s.Commit(bookID, p.manifest, p.files, true, ""); err != nil {
			t.Error(err)
		}
		other := withMD5(newPkg("Other", "b1", "b2"))
		if _, err := two.s.Plan(otherID, other.files, false, "nas"); err != nil {
			t.Error(err)
		}
		if err := two.s.Delete(bookID); err != nil {
			t.Error(err)
		}
	}()
	recv(t, "the delete held up a request", answered)

	// Another cleanup, such as the one the unpublish asks for, cleans the Main Storage and does not wait.
	mainOld2 := orphan(two.main, "main-old-2")
	if err := result(t, cleanInBackground(two.s, context.Background())); err != nil {
		t.Fatal(err)
	}
	if two.main.has(mainOld) || two.main.has(mainOld2) {
		t.Fatal("the Main Storage was not cleaned")
	}
	if len(started) != 0 {
		t.Fatal("one delete at a time")
	}
	close(release)
	if err := result(t, done); err != nil {
		t.Fatal(err)
	}
}

func TestPlanWaitsForTheDeleteOfABlobItNeeds(t *testing.T) {
	two, _ := claimed(t)
	key := orphan(two.nas, "again")
	started, release := slowDeletes(two.nas)
	done := cleanInBackground(two.s, context.Background())
	recv(t, "no delete", started)

	next := withMD5(newPkg("T2", "a1", "again"))
	var plan PlanResult
	planned := make(chan struct{})
	go func() {
		defer close(planned)
		var err error
		if plan, err = two.s.Plan(bookID, next.files, true, ""); err != nil {
			t.Error(err)
		}
	}()
	select {
	case <-planned:
		t.Fatal("the plan did not wait")
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	recv(t, "the plan did not go on", planned)
	if err := result(t, done); err != nil {
		t.Fatal(err)
	}
	if two.nas.has(key) || len(plan.Need) != 1 || plan.Need[0] != "audio/"+chap2+"-01.m4a" {
		t.Fatalf("need = %v", plan.Need)
	}
}

func TestCommitWaitsForTheDeleteOfABlobItNeeds(t *testing.T) {
	two, p := claimed(t)
	two.nas.now = time.Now()
	orphan(two.nas, "again")
	started, release := slowDeletes(two.nas)
	done := cleanInBackground(two.s, context.Background())
	recv(t, "no delete", started)
	next := withMD5(newPkg("T2", "a1", "again")) // a commit that had no plan since the delete began
	answered := make(chan error, 1)
	go func() {
		_, err := two.s.Commit(bookID, next.manifest, next.files, true, "")
		answered <- err
	}()
	time.Sleep(20 * time.Millisecond)
	close(release)
	// It looks after the delete, so it sees the blob gone and publishes nothing.
	if err := result(t, answered); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if info, _ := two.s.Get(bookID); info.Title != p.manifest.Title {
		t.Fatal("the Book changed")
	}
	if err := result(t, done); err != nil {
		t.Fatal(err)
	}
}

// A delete that timed out may still happen: a plan asks for its blob again, listed or not, until a listing shows
// what became of it.
func TestDeleteThatTimedOut(t *testing.T) {
	two, _ := claimed(t)
	key := orphan(two.nas, "again")
	started, _ := slowDeletes(two.nas)
	nas := two.s.audio["nas"]
	nas.deleteTimeout = 10 * time.Millisecond
	if err := two.s.GC(context.Background()); !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), `"nas"`) {
		t.Fatal(err)
	}
	recv(t, "no delete", started)
	next := withMD5(newPkg("T2", "a1", "again"))
	need := func() []string {
		t.Helper()
		plan, err := two.s.Plan(bookID, next.files, true, "")
		if err != nil {
			t.Fatal(err)
		}
		return plan.Need
	}
	// The text blobs are the same, so only the audio can be asked for.
	if n := need(); len(n) != 1 {
		t.Fatalf("a listed blob in doubt is asked for again: %v", n)
	}
	sha := sum([]byte("again"))
	if _, ok := nas.del.doubt[sha]; !ok {
		t.Fatal("still in doubt")
	}
	// Sent again since: no doubt any more.
	two.nas.set(key, []byte("again"), time.Now().Add(time.Second))
	need()
	if n := need(); len(n) != 0 {
		t.Fatalf("%v", n)
	}
	// Still there long after: the delete is not coming.
	two.nas.set(key, []byte("again"), longAgo)
	nas.del.doubt[sha] = doubted{at: time.Now().Add(-doubtTTL), was: longAgo}
	need()
	if n := need(); len(n) != 0 {
		t.Fatalf("%v", n)
	}
	// Gone: asked for because it is missing.
	nas.del.doubt[sha] = doubted{at: time.Now(), was: longAgo}
	two.nas.mu.Lock()
	delete(two.nas.objs, key)
	two.nas.mu.Unlock()
	if n := need(); len(n) != 1 || len(nas.del.doubt) != 0 {
		t.Fatalf("%v, %d in doubt", n, len(nas.del.doubt))
	}
}

func TestCleanupGivesUpOnAStorageAfterFiveFailures(t *testing.T) {
	two, _ := claimed(t)
	for i := range 8 {
		orphan(two.nas, strings.Repeat("o", i+1))
	}
	var deletes atomic.Int64
	two.nas.remove = func(context.Context, string) error { deletes.Add(1); return errors.New("503") }
	err := two.s.GC(context.Background())
	if err == nil || deletes.Load() != gcMaxFailures || !strings.Contains(err.Error(), "left for the next run") {
		t.Fatalf("%d deletes: %v", deletes.Load(), err)
	}
	// One failure alone is reported and does not end the run.
	deletes.Store(0)
	two.nas.remove = func(context.Context, string) error {
		if deletes.Add(1) == 1 {
			return errors.New("503")
		}
		return nil
	}
	if err := two.s.GC(context.Background()); err == nil || deletes.Load() != 8 {
		t.Fatalf("%d deletes: %v", deletes.Load(), err)
	}
}

func TestShutdownDoesNotWaitForASlowDelete(t *testing.T) {
	two, _ := claimed(t)
	orphan(two.nas, "o1")
	orphan(two.nas, "o2")
	started, _ := slowDeletes(two.nas)
	ctx, cancel := context.WithCancel(context.Background())
	done := cleanInBackground(two.s, ctx)
	recv(t, "no delete", started)
	cancel()
	if err := result(t, done); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if len(started) != 0 {
		t.Fatal("no delete after the shutdown")
	}
}

func TestCleanupLeavesOtherBucketsAlone(t *testing.T) {
	for name, fill := range map[string]string{"another id": `{"id":"0123"}`, "no id": "", "an unreadable id": "x"} {
		two := newTwo(t)
		key := orphan(two.nas, "not ours")
		if fill != "" {
			two.nas.set(libraryKey, []byte(fill), longAgo)
		}
		mainOld := orphan(two.main, "old")
		err := two.s.GC(context.Background())
		if (err != nil) != (fill != "") {
			t.Fatalf("%s: %v", name, err)
		}
		if !two.nas.has(key) || two.nas.has(mainOld) {
			t.Fatalf("%s: nas kept %v", name, two.nas.has(key))
		}
	}
}

// Hosting pointed at an empty Main Storage deletes nothing on the NAS (acceptance 7).
func TestEmptyMainStorageDeletesNothingElsewhere(t *testing.T) {
	two, p := claimed(t)
	two.main = &nasAPI{fakeAPI: newFake(), signsAs: "bucket.test"}
	two.restart(t)
	if err := two.s.GC(context.Background()); err == nil || !strings.Contains(err.Error(), "another Library") {
		t.Fatal(err)
	}
	if audio, _ := blobsOfPkg(two.nas, p); !all(true, audio) {
		t.Fatal("audio was deleted")
	}
}

func TestUnreadableRecordStopsEveryCleanup(t *testing.T) {
	two, _ := claimed(t)
	key := orphan(two.nas, "old")
	two.main.set("books/"+chap1+"/book.json", []byte("{not json"), longAgo)
	two.restart(t)
	if err := two.s.GC(context.Background()); err == nil {
		t.Fatal("the cleanup is off")
	}
	if !two.nas.has(key) {
		t.Fatal("deleted while a record cannot be read")
	}
}

func TestUnreachableStorageDoesNotStopTheOthers(t *testing.T) {
	two, _ := claimed(t)
	other := &nasAPI{fakeAPI: newFake()}
	s, err := NewS3Store(two.main, 0, WithAudioStorage("nas", two.nas, 0), WithAudioStorage("other", other, 0))
	if err != nil {
		t.Fatal(err)
	}
	other.off = true
	nasOld, mainOld := orphan(two.nas, "old"), orphan(two.main, "old")
	if err := s.GC(context.Background()); err == nil || !strings.Contains(err.Error(), `"other"`) {
		t.Fatal(err)
	}
	if two.nas.has(nasOld) || two.main.has(mainOld) {
		t.Fatal("the other Storages were not cleaned")
	}
	// A listing that fails, and a Book whose Storage is gone from the configuration.
	two.nas.failList = true
	if err := s.GC(context.Background()); err == nil {
		t.Fatal("list failure must surface")
	}
	alone, err := NewS3Store(two.main, 0, WithAudioStorage("other", other, 0))
	if err != nil {
		t.Fatal(err)
	}
	other.off = false
	if err := alone.GC(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// A cleanup asked for while one runs is done after it, not lost.
func TestCleanupGate(t *testing.T) {
	var g cleanupGate
	runs := 0
	err := g.run(context.Background(), func() error {
		if runs++; runs == 1 {
			if err := g.run(context.Background(), func() error { t.Error("two at once"); return nil }); err != nil {
				t.Error(err)
			}
		}
		return nil
	})
	if err != nil || runs != 2 {
		t.Fatalf("%d runs, %v", runs, err)
	}
}
