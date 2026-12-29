package library

// A delete in an Audio Storage that failed may still be carried out, so its blob is in doubt: no publish relies
// on it or sends it again.

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

// inDoubt checks that err asks to try again later, and does not ask for the blob.
func inDoubt(t *testing.T, err error) {
	t.Helper()
	var se *StorageError
	if !errors.As(err, &se) || !errors.Is(err, ErrStorageUnavailable) || se.Storage != "nas" ||
		!strings.Contains(err.Error(), "still deleting") || !strings.Contains(err.Error(), "10 minutes") {
		t.Fatalf("want the Storage to be still deleting, got %v", err)
	}
}

// later moves the clock of s past the time a blob stays in doubt.
func later(s *S3Store) {
	at := time.Now().Add(doubtTTL)
	s.now = func() time.Time { return at }
}

func TestLateDeleteDoesNotTakeAPublishedBlob(t *testing.T) {
	two, _ := claimed(t)
	key := orphan(two.nas, "again")
	two.nas.remove = func(context.Context, string) error { return context.DeadlineExceeded }
	if err := two.s.GC(context.Background()); !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), `"nas"`) {
		t.Fatal(err)
	}
	next := withMD5(newPkg("T2", "a1", "again"))
	for path, content := range next.content {
		if !audioRe.MatchString(path) {
			two.main.set(blobPrefix+sum(content), content, time.Now())
		}
	}
	check := func() {
		t.Helper()
		plan, err := two.s.Plan(bookID, next.files, true, "")
		inDoubt(t, err)
		if len(plan.Need) != 0 {
			t.Fatalf("asked for a blob in doubt: %v", plan.Need)
		}
		_, err = two.s.Commit(bookID, next.manifest, next.files, true, "")
		inDoubt(t, err)
	}
	check()
	// A newer blob says nothing about whether the old delete is over.
	two.nas.set(key, []byte("again"), time.Now().Add(time.Hour))
	check()
	// The Storage carries the delete out late: the blob is missing, and asked for.
	two.nas.mu.Lock()
	delete(two.nas.objs, key)
	two.nas.mu.Unlock()
	plan, err := two.s.Plan(bookID, next.files, true, "")
	if err != nil || len(plan.Need) != 1 {
		t.Fatalf("need = %v, %v", plan.Need, err)
	}
}

func TestDoubtEndsLongAfterTheDeleteFailed(t *testing.T) {
	two, _ := claimed(t)
	orphan(two.nas, "again")
	two.nas.remove = func(context.Context, string) error { return errors.New("503") }
	_ = two.s.GC(context.Background())
	next := withMD5(newPkg("T2", "a1", "again"))
	_, err := two.s.Plan(bookID, next.files, true, "")
	inDoubt(t, err)
	later(two.s)
	// The text blobs are there already, and the listed audio is trusted again.
	if plan, err := two.s.Plan(bookID, next.files, true, ""); err != nil || len(plan.Need) != 0 {
		t.Fatalf("need = %v, %v", plan.Need, err)
	}
}

// A process that was stopped may have left a delete running that this one knows nothing about.
func TestAfterARestartOldUnusedBlobsAreInDoubt(t *testing.T) {
	two, _ := claimed(t)
	orphan(two.nas, "again")
	s, err := NewS3Store(two.main, 0, WithAudioStorage("nas", two.nas, 0))
	if err != nil {
		t.Fatal(err)
	}
	two.s = s
	next := withMD5(newPkg("T2", "a1", "again"))
	_, err = two.s.Plan(bookID, next.files, true, "")
	inDoubt(t, err)
	_, err = two.s.Commit(bookID, next.manifest, next.files, true, "")
	inDoubt(t, err)
	// Blobs that a record uses, and new ones, are not.
	two.nas.set(blobPrefix+sum([]byte("fresh")), []byte("fresh"), time.Now())
	if _, err := two.s.Plan(bookID, withMD5(newPkg("T3", "a1", "fresh")).files, true, ""); err != nil {
		t.Fatal(err)
	}
	later(two.s)
	if _, err := two.s.Plan(bookID, next.files, true, ""); err != nil {
		t.Fatal(err)
	}
}

// A listing may take longer than one call may: only a page that does not come ends it.
func TestSlowListingIsNotAHungOne(t *testing.T) {
	two, _ := claimed(t)
	key := orphan(two.nas, "old")
	two.nas.pages, two.nas.pageDelay = 8, 30*time.Millisecond
	two.s.audio["nas"].timeout = 150 * time.Millisecond
	next := withMD5(newPkg("T2", "a1", "a3"))
	if _, err := two.s.Plan(bookID, next.files, true, ""); err != nil {
		t.Fatalf("plan: %v", err)
	}
	if err := two.s.GC(context.Background()); err != nil || two.nas.has(key) {
		t.Fatalf("cleanup: %v", err)
	}
	two.nas.pageDelay = time.Second
	if _, err := two.s.Plan(bookID, next.files, true, ""); !errors.Is(err, ErrStorageUnavailable) {
		t.Fatalf("a page that does not come: %v", err)
	}
}

func TestSlowStorageIsListedAsReachable(t *testing.T) {
	two, _ := claimed(t)
	want := two.s.Storages(context.Background())
	for _, api := range []*nasAPI{two.main, two.nas} {
		api.pages, api.pageDelay = 1000, 10*time.Millisecond
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	for i, st := range two.s.Storages(ctx) {
		if !st.Reachable || st.UsedBytes == nil || *st.UsedBytes != *want[i].UsedBytes || *st.UsedBytes == 0 {
			t.Fatalf("%+v, want %d bytes of the last listing", st, *want[i].UsedBytes)
		}
	}
	two.nas.pageDelay = time.Hour // not one page
	ctx, cancel = context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if st := two.s.Storages(ctx)[1]; st.Reachable {
		t.Fatalf("%+v", st)
	}
}

// Without one complete listing since the start, what a slow Storage holds is not known, which is not the same as
// nothing.
func TestSlowStorageNeverListedHasNoKnownUse(t *testing.T) {
	two, _ := claimed(t)
	for _, b := range []*bucket{two.s.main, two.s.audio["nas"]} {
		b.listed.Store(nil) // as after a start
	}
	for _, api := range []*nasAPI{two.main, two.nas} {
		api.pages, api.pageDelay = 1000, 10*time.Millisecond
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	for _, st := range two.s.Storages(ctx) {
		data, err := json.Marshal(st)
		if err != nil || !st.Reachable || st.UsedBytes != nil || !strings.Contains(string(data), `"usedBytes":null`) {
			t.Fatalf("%s %v", data, err)
		}
	}
}

// A new plan of a Book keeps the space of the plan before it while it looks at the Storages.
func TestPlanningAgainKeepsTheSpace(t *testing.T) {
	two := newTwo(t)
	two.nasLimit = 4
	two.restart(t)
	p, other := withMD5(newPkg("T", "a1", "a2")), withMD5(newPkg("Other", "o1", "o2"))
	if _, err := two.s.Plan(bookID, p.files, false, "nas"); err != nil {
		t.Fatal(err)
	}
	var meanwhile error
	two.nas.afterList = func() { _, meanwhile = two.s.Plan(otherID, other.files, false, "nas") }
	if _, err := two.s.Plan(bookID, p.files, false, "nas"); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(meanwhile, ErrStorageFull) {
		t.Fatalf("another Book took the space: %v", meanwhile)
	}
	// A plan that sends nothing frees what the one before it reserved.
	two.nas.set(blobPrefix+sum([]byte("a1")), []byte("a1"), time.Now())
	two.nas.set(blobPrefix+sum([]byte("a2")), []byte("a2"), time.Now())
	if _, err := two.s.Plan(bookID, p.files, false, "nas"); err != nil {
		t.Fatal(err)
	}
	if len(two.s.plans[bookID].sending[two.s.audio["nas"]]) != 0 {
		t.Fatal("space kept for blobs that are there")
	}
}

func TestLostLibraryIDIsNotReplaced(t *testing.T) {
	two, _ := claimed(t)
	two.main.mu.Lock()
	delete(two.main.objs, libraryKey)
	two.main.mu.Unlock()
	_, err := NewS3Store(two.main, 0, WithAudioStorage("nas", two.nas, 0))
	if err == nil || !strings.Contains(err.Error(), "restore") || !strings.Contains(err.Error(), libraryKey) || !strings.Contains(err.Error(), `"nas"`) {
		t.Fatal(err)
	}
	if two.main.has(libraryKey) {
		t.Fatal("a new id was written")
	}
}
