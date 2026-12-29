package library

// library.json says which Storage a bucket is, not only whose: records find their audio by the name, so a
// cleanup that knew a bucket by another name would see nothing of it in use.

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// configured opens the Library of two with other names for its further Storages.
func configured(t *testing.T, main *nasAPI, opts ...S3Option) *S3Store {
	t.Helper()
	s, err := NewS3Store(main, 0, opts...)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func kept(t *testing.T, api *nasAPI, p pkg) {
	t.Helper()
	for _, f := range p.files {
		if audioRe.MatchString(f.Path) && !api.has(blobPrefix+f.SHA256) {
			t.Fatalf("the audio of a published Book was deleted: %s", f.Path)
		}
	}
}

// refusedAs checks that the cleanup, a publish and the list of Storages refuse what is configured as name, and
// that the error says what to do.
func refusedAs(t *testing.T, s *S3Store, name string, say ...string) {
	t.Helper()
	other := withMD5(newPkg("Other", "o1", "o2"))
	_, planErr := s.Plan(otherID, other.files, false, name)
	m := other.manifest
	m.ID = otherID
	_, commitErr := s.Commit(otherID, m, other.files, false, name)
	for what, err := range map[string]error{"cleanup": s.GC(context.Background()), "plan": planErr, "commit": commitErr} {
		if err == nil {
			t.Fatalf("%s accepted %q", what, name)
		}
		for _, part := range say {
			if !strings.Contains(err.Error(), part) {
				t.Fatalf("%s: %q does not say %q", what, err, part)
			}
		}
	}
	if !errors.Is(planErr, ErrStorageUnavailable) {
		t.Fatal(planErr)
	}
	for _, st := range s.Storages(context.Background()) {
		if st.Name == name && st.Reachable {
			t.Fatalf("%q is listed as usable", name)
		}
	}
}

func TestRenamedStorageKeepsItsAudio(t *testing.T) {
	two, p := claimed(t)
	s := configured(t, two.main, WithAudioStorage("home", two.nas, 0))
	refusedAs(t, s, "home", `"home"`, `"nas"`, `configure it under the name "nas" again`)
	kept(t, two.nas, p)
	// Under its name again the Book plays and the cleanup runs (FR-21).
	two.restart(t)
	old := orphan(two.nas, "old")
	if err := two.s.GC(context.Background()); err != nil {
		t.Fatal(err)
	}
	if two.nas.has(old) {
		t.Fatal("the cleanup did not come back")
	}
	kept(t, two.nas, p)
}

func TestSwappedNamesKeepTheirAudio(t *testing.T) {
	two := newTwo(t)
	disk := &nasAPI{fakeAPI: newFake(), signsAs: "disk.test"}
	two.main.now, two.nas.now, disk.now = longAgo, longAgo, longAgo
	s := configured(t, two.main, WithAudioStorage("nas", two.nas, 0), WithAudioStorage("disk", disk, 0))
	books := map[string]pkg{"nas": withMD5(newPkg("A", "a1", "a2")), "disk": withMD5(newPkg("B", "b1", "b2"))}
	for name, api := range map[string]*nasAPI{"nas": two.nas, "disk": disk} {
		p, id := books[name], map[string]string{"nas": bookID, "disk": otherID}[name]
		p.manifest.ID = id
		plan, err := s.Plan(id, p.files, false, name)
		if err != nil {
			t.Fatal(err)
		}
		two.upload(t, p, plan, api)
		if _, err := s.Commit(id, p.manifest, p.files, false, name); err != nil {
			t.Fatal(err)
		}
	}
	swapped := configured(t, two.main, WithAudioStorage("nas", disk, 0), WithAudioStorage("disk", two.nas, 0))
	if err := swapped.GC(context.Background()); err == nil || !strings.Contains(err.Error(), "configure it under the name") {
		t.Fatal(err)
	}
	kept(t, two.nas, books["nas"])
	kept(t, disk, books["disk"])
}

func TestOneBucketUnderTwoNames(t *testing.T) {
	two, p := claimed(t)
	s := configured(t, two.main, WithAudioStorage("nas", two.nas, 0), WithAudioStorage("other", two.nas, 0))
	old := orphan(two.nas, "old")
	err := s.GC(context.Background())
	if err == nil || !strings.Contains(err.Error(), `configure it under the name "nas" again`) {
		t.Fatal(err)
	}
	kept(t, two.nas, p)
	if two.nas.has(old) {
		t.Fatal("the Storage is still cleaned under its own name")
	}
}

func TestMainBucketUnderAnotherAddress(t *testing.T) {
	two := newTwo(t)
	two.main.now = longAgo
	p := withMD5(newPkg("T", "a1", "a2"))
	two.publish(t, p, false, "")
	s := configured(t, two.main, WithAudioStorage("nas", two.main, 0))
	refusedAs(t, s, "nas", `"nas"`, "the Main Storage", "a bucket of its own")
	audio, rest := blobsOfPkg(two.main, p)
	if !all(true, audio) || !all(true, rest) {
		t.Fatalf("files of a published Book were deleted: %v %v", audio, rest)
	}
}

// The other way round: the bucket of a further Storage given as the Main one.
func TestAudioBucketGivenAsMain(t *testing.T) {
	two, _ := claimed(t)
	_, err := NewS3Store(two.nas, 0, WithAudioStorage("nas", newFake(), 0))
	if err == nil || !strings.Contains(err.Error(), `"nas"`) {
		t.Fatal(err)
	}
}

// A record that names a Storage that is not configured could mean any bucket, one configured twice included.
func TestCleanupOfAudioStoragesWaitsForEveryStorage(t *testing.T) {
	two, _ := claimed(t)
	disk := &nasAPI{fakeAPI: newFake()}
	s := configured(t, two.main, WithAudioStorage("nas", two.nas, 0), WithAudioStorage("disk", disk, 0))
	other := withMD5(newPkg("B", "b1", "b2"))
	other.manifest.ID = otherID
	plan, err := s.Plan(otherID, other.files, false, "disk")
	if err != nil {
		t.Fatal(err)
	}
	two.upload(t, other, plan, disk)
	if _, err := s.Commit(otherID, other.manifest, other.files, false, "disk"); err != nil {
		t.Fatal(err)
	}
	old, mainOld := orphan(two.nas, "old"), orphan(two.main, "old")
	two.restart(t) // without disk
	if err := two.s.GC(context.Background()); err == nil || !strings.Contains(err.Error(), `"disk"`) {
		t.Fatal(err)
	}
	if !two.nas.has(old) || two.main.has(mainOld) {
		t.Fatal("only the Main Storage may be cleaned")
	}
}

// What s3spike leaves in a bucket is not a blob, so the bucket still counts as empty.
func TestBucketWithOtherObjectsIsClaimed(t *testing.T) {
	two := newTwo(t)
	two.nas.set("spike/left-over", []byte("x"), longAgo)
	two.publish(t, withMD5(newPkg("T", "a1", "a2")), false, "nas")
}

// A delete that timed out may still happen: a commit must not rely on its blob, whether or not the listing still
// shows it, and an upload of it settles the matter.
func TestCommitDoesNotRelyOnABlobInDoubt(t *testing.T) {
	two, p := claimed(t)
	two.nas.now = longAgo
	if err := two.s.Delete(bookID); err != nil {
		t.Fatal(err)
	}
	two.main.now = longAgo
	two.restart(t) // no plan, and the audio is old and unused
	two.nas.remove = func(context.Context, string) error { return context.DeadlineExceeded }
	if err := two.s.GC(context.Background()); err == nil {
		t.Fatal("the deletes fail")
	}
	// Publish the text again, which the cleanup of the Main Storage took.
	for path, content := range p.content {
		if !audioRe.MatchString(path) {
			two.main.set(blobPrefix+sum(content), content, two.nas.now)
		}
	}
	if _, err := two.s.Commit(bookID, p.manifest, p.files, false, "nas"); !errors.Is(err, ErrConflict) {
		t.Fatalf("committed with audio that may vanish: %v", err)
	}
	plan, err := two.s.Plan(bookID, p.files, false, "nas")
	if err != nil || len(plan.Need) != 2 {
		t.Fatalf("need = %v, %v", plan.Need, err)
	}
	// The NAS clock is behind: an upload is known by being newer than what was there, not newer than now.
	for _, path := range plan.Need {
		two.nas.set(blobPrefix+sum(p.content[path]), p.content[path], longAgo.Add(time.Minute))
	}
	if _, err := two.s.Commit(bookID, p.manifest, p.files, false, "nas"); err != nil {
		t.Fatal(err)
	}
}

func TestBlobInDoubtIsNotCountedTwice(t *testing.T) {
	two := newTwo(t)
	two.nasLimit = 4
	two.restart(t)
	two.main.now, two.nas.now = longAgo, longAgo
	p := withMD5(newPkg("T", "a1", "a2"))
	two.publish(t, p, false, "nas")
	if err := two.s.Delete(bookID); err != nil {
		t.Fatal(err)
	}
	two.nas.remove = func(context.Context, string) error { return context.DeadlineExceeded }
	_ = two.s.GC(context.Background())
	if _, err := two.s.Plan(bookID, p.files, false, "nas"); err != nil {
		t.Fatalf("refused for blobs that are there: %v", err)
	}
}
