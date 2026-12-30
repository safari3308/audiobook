package library

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

type fakeMoves struct{ moving map[string]string }

func (f fakeMoves) Moving() map[string]string { return f.moving }

func TestNotReadyError(t *testing.T) {
	for _, tc := range []struct {
		state string
		code  string
		want  string
	}{
		{StateStarting, "library_starting", "starting"},
		{StateNone, "library_none", "no storage"},
		{StateLocked, "library_locked", "locked"},
		{StateUnreachable, "library_unreachable", "cannot be reached"},
		{"", "library_not_ready", "not ready"},
	} {
		err := &NotReadyError{State: tc.state}
		if !errors.Is(err, ErrNotReady) {
			t.Errorf("%s: want errors.Is ErrNotReady", tc.state)
		}
		if err.Code() != tc.code {
			t.Errorf("%s: code = %q, want %q", tc.state, err.Code(), tc.code)
		}
		if !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: msg = %q, want containing %q", tc.state, err.Error(), tc.want)
		}
	}
	custom := &NotReadyError{State: StateLocked, Reason: "wrong key"}
	if custom.Error() != "wrong key" {
		t.Fatalf("custom reason = %q", custom.Error())
	}
}

func TestRuntimeAddUpdateRemoveAndTakesAudio(t *testing.T) {
	main := newFake()
	s, err := NewS3Store(main, 0, WithMainStorage("Cloud", 0))
	if err != nil {
		t.Fatal(err)
	}
	if s.HasBooks() || s.LibraryID() != "" {
		t.Fatalf("initial: hasBooks=%v id=%q", s.HasBooks(), s.LibraryID())
	}

	// Add a further Storage (creates library.json on Main).
	nas := newFake()
	if err := s.AddStorage("nas", "NAS", nas, 0, true); err != nil {
		t.Fatal(err)
	}
	if s.LibraryID() == "" {
		t.Fatal("expected library id after adding first further Storage")
	}
	if err := s.AddStorage("main", "Bad", newFake(), 0, true); !errors.Is(err, ErrInvalid) {
		t.Fatalf("main name: %v", err)
	}
	if err := s.AddStorage("nas", "Dup", newFake(), 0, true); !errors.Is(err, ErrConflict) {
		t.Fatalf("dup name: %v", err)
	}

	// Toggle takesAudio off on nas: hidden from Studio list, still in Admin list.
	if err := s.UpdateStorageMeta("nas", "Home NAS", 5000, false); err != nil {
		t.Fatal(err)
	}
	for _, st := range s.Storages(context.Background()) {
		if st.Name == "nas" {
			t.Fatal("storage with takesAudio=false must not be offered to Studio")
		}
	}
	foundAdmin := false
	for _, st := range s.AdminStorages(context.Background()) {
		if st.Name == "nas" {
			foundAdmin = true
			if st.Label != "Home NAS" || st.LimitBytes != 5000 || st.TakesAudio {
				t.Fatalf("unexpected admin storage: %+v", st)
			}
		}
	}
	if !foundAdmin {
		t.Fatal("expected nas in AdminStorages")
	}

	// Plan and Commit for a new Book refuse a Storage with takesAudio=false.
	p := withMD5(newPkg("Blocked", "a1", "a2"))
	if _, err := s.Plan(p.manifest.ID, p.files, false, "nas"); !errors.Is(err, ErrNoAudio) {
		t.Fatalf("plan no audio: %v", err)
	}
	if _, err := s.Commit(p.manifest.ID, p.manifest, p.files, false, "nas"); !errors.Is(err, ErrNoAudio) {
		t.Fatalf("commit no audio: %v", err)
	}

	// Publish to main, then verify QueueMove to nas refuses with ErrNoAudio.
	plan, err := s.Plan(p.manifest.ID, p.files, false, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range p.files {
		if _, err := main.PutStream(context.Background(), blobPrefix+f.SHA256, strings.NewReader(string(p.content[f.Path])), f.Size, f.SHA256, ""); err != nil {
			t.Fatal(err)
		}
	}
	_ = plan
	if _, err := s.Commit(p.manifest.ID, p.manifest, p.files, false, ""); err != nil {
		t.Fatal(err)
	}
	if !s.HasBooks() {
		t.Fatal("expected HasBooks true")
	}
	if err := s.QueueMove(context.Background(), p.manifest.ID, "nas", func(MoveBook) error { return nil }); !errors.Is(err, ErrNoAudio) {
		t.Fatalf("queue move no audio: %v", err)
	} else if code, _ := Refusal(err); code != "no_audio" {
		t.Fatalf("refusal code = %q, want no_audio", code)
	}

	// CanRemoveStorage on Main refuses while Books and further Storages exist.
	if err := s.CanRemoveStorage("main"); !errors.Is(err, ErrStorageInUse) {
		t.Fatalf("remove main: %v", err)
	}
	// Empty further Storage can be removed.
	if err := s.RemoveStorage("nas"); err != nil {
		t.Fatalf("remove empty nas: %v", err)
	}
	if err := s.RemoveStorage("nas"); !errors.Is(err, ErrStorageUnconfigured) {
		t.Fatalf("remove missing: %v", err)
	}
	// Main with Book cannot be removed even without further Storages.
	if err := s.CanRemoveStorage("main"); !errors.Is(err, ErrStorageInUse) {
		t.Fatalf("remove main with book: %v", err)
	}
}

func TestRuntimeReplaceAndRemoveRefuseActiveUses(t *testing.T) {
	two := newTwo(t)
	p := withMD5(newPkg("Book", "a1", "a2"))
	two.publish(t, p, false, "nas")

	// Book keeps audio in nas -> RemoveStorage refused; StorageUsage also reports it.
	if err := two.s.RemoveStorage("nas"); !errors.Is(err, ErrStorageInUse) || !strings.Contains(err.Error(), "book(s) keep their audio here") {
		t.Fatalf("remove referenced nas: %v", err)
	}
	if reasons := two.s.StorageUsage("nas"); len(reasons) == 0 {
		t.Fatal("expected StorageUsage reasons for nas")
	}

	// Active plan blocks ReplaceStorage.
	p2 := withMD5(newPkg("Other", "b1", "b2"))
	p2.manifest.ID = otherID
	if _, err := two.s.Plan(otherID, p2.files, false, "nas"); err != nil {
		t.Fatal(err)
	}
	if err := two.s.ReplaceStorage("nas", "NAS2", newFake(), 0, true); !errors.Is(err, ErrStorageInUse) || !strings.Contains(err.Error(), "publish is in progress") {
		t.Fatalf("replace during plan: %v", err)
	}

	// Clear plans, test hold.
	two.s.op.Lock()
	clear(two.s.plans)
	hold := &plannedBook{blobs: map[*bucket]map[string]bool{two.s.audio["nas"]: {"x": true}}}
	two.s.holds[hold] = true
	two.s.op.Unlock()
	if err := two.s.ReplaceStorage("nas", "NAS2", newFake(), 0, true); !errors.Is(err, ErrStorageInUse) || !strings.Contains(err.Error(), "holds") {
		t.Fatalf("replace during hold: %v", err)
	}
	two.s.op.Lock()
	delete(two.s.holds, hold)
	two.s.op.Unlock()

	// Active move blocks ReplaceStorage.
	two.s.SetMoves(fakeMoves{moving: map[string]string{p.manifest.ID: "main"}})
	if err := two.s.ReplaceStorage("nas", "NAS2", newFake(), 0, true); !errors.Is(err, ErrStorageInUse) || !strings.Contains(err.Error(), "move") {
		t.Fatalf("replace during move: %v", err)
	}
	two.s.SetMoves(nil)

	// Active delete blocks ReplaceStorage.
	two.s.op.Lock()
	two.s.audio["nas"].del.sha = "deadbeef"
	two.s.op.Unlock()
	if err := two.s.ReplaceStorage("nas", "NAS2", newFake(), 0, true); !errors.Is(err, ErrStorageInUse) || !strings.Contains(err.Error(), "delete") {
		t.Fatalf("replace during delete: %v", err)
	}
	two.s.op.Lock()
	two.s.audio["nas"].del.sha = ""
	two.s.audio["nas"].del.doubt["keep-doubt"] = time.Now()
	two.s.op.Unlock()

	// When idle, ReplaceStorage succeeds and carries over doubt entries.
	nas2 := newFake()
	if err := two.s.ReplaceStorage("nas", "NAS Two", nas2, 999, true); err != nil {
		t.Fatalf("replace when idle: %v", err)
	}
	two.s.op.Lock()
	_, kept := two.s.audio["nas"].del.doubt["keep-doubt"]
	two.s.op.Unlock()
	if !kept {
		t.Fatal("expected doubt map to carry over across ReplaceStorage")
	}

	// Unpublishing still keeps pending removal in removed/ -> blocks RemoveStorage.
	if err := two.s.Delete(p.manifest.ID); err != nil {
		t.Fatal(err)
	}
	if err := two.s.RemoveStorage("nas"); !errors.Is(err, ErrStorageInUse) || !strings.Contains(err.Error(), "freed") {
		t.Fatalf("remove with pending removal: %v", err)
	}
}

func TestRuntimeReplaceDuringCleanupKeepsOldDriver(t *testing.T) {
	two, _ := claimed(t)
	oldKey := orphan(two.nas, "old-orphan")
	listing := make(chan struct{})
	release := make(chan struct{})
	two.nas.afterList = func() {
		close(listing)
		<-release
	}
	gcDone := make(chan error, 1)
	go func() { gcDone <- two.s.GC(context.Background()) }()

	select {
	case <-listing:
	case <-time.After(5 * time.Second):
		t.Fatal("cleanup did not enter listing")
	}
	// Replace while listing (no active delete yet): allowed, and stale cleanup must NOT delete oldKey.
	nasNew := newFake()
	if err := two.s.ReplaceStorage("nas", "New", nasNew, 0, true); err != nil {
		t.Fatalf("replace during list: %v", err)
	}
	close(release)
	if err := <-gcDone; err != nil {
		t.Fatalf("gc err: %v", err)
	}
	if !two.nas.has(oldKey) {
		t.Fatal("stale cleanup must stop without deleting from replaced driver")
	}
}

func TestRuntimeConcurrentMainReplaceAndFileAccessRaceFree(t *testing.T) {
	main1 := newFake()
	s, err := NewS3Store(main1, 0, WithMainStorage("One", 0))
	if err != nil {
		t.Fatal(err)
	}
	p := withMD5(newPkg("Race", "a1", "a2"))
	if _, err := s.Plan(p.manifest.ID, p.files, false, ""); err != nil {
		t.Fatal(err)
	}
	for _, f := range p.files {
		if _, err := main1.PutStream(context.Background(), blobPrefix+f.SHA256, strings.NewReader(string(p.content[f.Path])), f.Size, f.SHA256, ""); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Commit(p.manifest.ID, p.manifest, p.files, false, ""); err != nil {
		t.Fatal(err)
	}

	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
				_, _ = s.Locate(p.manifest.ID, "chapters/"+chap1+".json")
				s.SetMoves(fakeMoves{moving: map[string]string{}})
				s.SetMoves(nil)
			}
		}
	}()
	for range 20 {
		undo, err := s.ReplaceStorageUndo("main", "Two", newFake(), 0, true)
		if err != nil {
			close(stop)
			<-done
			t.Fatal(err)
		}
		if err := s.ReplaceStorage("main", "Three", main1, 0, true); err != nil {
			close(stop)
			<-done
			t.Fatal(err)
		}
		_ = undo
	}
	close(stop)
	<-done

	// Verify ReplaceStorageUndo rolls back cleanly.
	alt := newFake()
	undo, err := s.ReplaceStorageUndo("main", "Alt", alt, 123, false)
	if err != nil {
		t.Fatal(err)
	}
	if s.mainBucket().drv != alt || s.mainBucket().getLabel() != "Alt" {
		t.Fatal("expected alt bucket after ReplaceStorageUndo")
	}
	undo()
	if s.mainBucket().drv != main1 || s.mainBucket().getLabel() != "Three" {
		t.Fatal("expected original bucket after undo")
	}
}

type closableFake struct {
	*fakeAPI
	closed bool
}

func (c *closableFake) Close() error { c.closed = true; return nil }

func TestRuntimeUndoBeginRemoveMainAndProtectStale(t *testing.T) {
	main := newFake()
	s, err := NewS3Store(main, 0, WithMainStorage("Main", 0))
	if err != nil {
		t.Fatal(err)
	}

	// B2: AddStorageUndo removes unconditionally (even when a Book references the Storage)
	// and defers Close to s.Close().
	nas := &closableFake{fakeAPI: newFake()}
	undoAdd, err := s.AddStorageUndo("nas", "NAS", nas, 0, true)
	if err != nil {
		t.Fatal(err)
	}
	p := withMD5(newPkg("Ref", "a1", "a2"))
	if _, err := s.Plan(p.manifest.ID, p.files, false, "nas"); err != nil {
		t.Fatal(err)
	}
	for _, f := range p.files {
		dst := main
		if audioRe.MatchString(f.Path) {
			dst = nas.fakeAPI
		}
		if _, err := dst.PutStream(context.Background(), blobPrefix+f.SHA256, strings.NewReader(string(p.content[f.Path])), f.Size, f.SHA256, ""); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Commit(p.manifest.ID, p.manifest, p.files, false, "nas"); err != nil {
		t.Fatal(err)
	}
	undoAdd()
	if nas.closed {
		t.Fatal("AddStorageUndo must defer Close until s.Close()")
	}
	if _, err := s.bucketNamed("nas"); !errors.Is(err, ErrStorageUnconfigured) {
		t.Fatalf("expected nas removed by undoAdd even while referenced, got %v", err)
	}

	// M5: RemoveStorageUndo restores removed bucket.
	extra := &closableFake{fakeAPI: newFake()}
	if err := s.AddStorage("extra", "Extra", extra, 0, true); err != nil {
		t.Fatal(err)
	}
	undoRm, err := s.RemoveStorageUndo("extra")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.bucketNamed("extra"); !errors.Is(err, ErrStorageUnconfigured) {
		t.Fatal("expected extra removed")
	}
	undoRm()
	if _, err := s.bucketNamed("extra"); err != nil || extra.closed {
		t.Fatalf("expected extra restored and open: err=%v closed=%v", err, extra.closed)
	}

	// B2: ReplaceStorageUndo's undo defers closing the replaced-in driver.
	alt := &closableFake{fakeAPI: newFake()}
	undoRep, err := s.ReplaceStorageUndo("extra", "Alt", alt, 0, true)
	if err != nil {
		t.Fatal(err)
	}
	undoRep()
	if alt.closed {
		t.Fatal("ReplaceStorageUndo undo must defer Close until s.Close()")
	}

	// M7: protect refuses stale/replaced buckets with ErrConflict.
	staleMain := newBucket(newFake(), mainStorage, "Stale", 0, true, callTimeout, 0, 0, time.Now)
	if err := s.protect("222222222222", p.files, staleMain, s.mainBucket()); !errors.Is(err, ErrConflict) {
		t.Fatalf("protect stale main: %v, want ErrConflict", err)
	}

	// M5: BeginRemoveMain blocks Plan/Commit/Delete/QueueMove/AddStorage while empty.
	empty, err := NewS3Store(newFake(), 0, WithMainStorage("Empty", 0))
	if err != nil {
		t.Fatal(err)
	}
	cancel, err := empty.BeginRemoveMain()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := empty.Plan(p.manifest.ID, p.files, false, ""); !errors.Is(err, ErrNotReady) {
		t.Fatalf("Plan while mainClosing: %v", err)
	}
	if _, err := empty.Commit(p.manifest.ID, p.manifest, p.files, false, ""); !errors.Is(err, ErrNotReady) {
		t.Fatalf("Commit while mainClosing: %v", err)
	}
	if err := empty.Delete(p.manifest.ID); !errors.Is(err, ErrNotReady) {
		t.Fatalf("Delete while mainClosing: %v", err)
	}
	if err := empty.QueueMove(context.Background(), p.manifest.ID, "main", nil); !errors.Is(err, ErrNotReady) {
		t.Fatalf("QueueMove while mainClosing: %v", err)
	}
	if err := empty.AddStorage("x", "X", newFake(), 0, true); !errors.Is(err, ErrNotReady) {
		t.Fatalf("AddStorage while mainClosing: %v", err)
	}
	cancel()
	if err := empty.AddStorage("x", "X", newFake(), 0, true); err != nil {
		t.Fatalf("AddStorage after cancel: %v", err)
	}

	// M6: NewS3StoreContext respects cancelled ctx.
	canceled, stopCtx := context.WithCancel(context.Background())
	stopCtx()
	if _, err := NewS3StoreContext(canceled, &nasAPI{fakeAPI: newFake(), hang: true}, 0); err == nil {
		t.Fatal("expected error for cancelled context in NewS3StoreContext")
	}

	// Deferred closes execute in s.Close().
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if !nas.closed || !alt.closed || !extra.closed {
		t.Fatalf("expected all drivers closed on s.Close(): nas=%v alt=%v extra=%v", nas.closed, alt.closed, extra.closed)
	}
}

func TestAddStorageSchedulesRetiredAndCloseStopsTimer(t *testing.T) {
	main := newFake()
	s, err := NewS3Store(main, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.EnsureLibraryID(); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	s.now = func() time.Time { return now }
	// Seed a book with a future retired entry on "nas" (not yet attached) and a due retired entry.
	s.mu.Lock()
	s.index["111111111111"] = Info{
		Summary: Summary{ID: "111111111111"},
		Retired: []Retired{
			{Storage: "nas", Until: now.Add(time.Hour), Files: []File{{Path: "audio/a.m4a", SHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Size: 1}}},
			{Storage: "nas", Until: now.Add(-time.Minute), Files: []File{{Path: "audio/b.m4a", SHA256: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", Size: 1}}},
		},
	}
	s.mu.Unlock()

	if err := s.AddStorage("nas", "NAS", newFake(), 0, true); err != nil {
		t.Fatal(err)
	}
	s.op.Lock()
	hasTimer := s.retireTimer != nil
	hasInherited := s.inherited[storedBlob{"nas", "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}]
	s.op.Unlock()
	if !hasTimer {
		t.Fatal("expected retireTimer scheduled when attaching storage with future retired files")
	}
	if !hasInherited {
		t.Fatal("expected due retired blob recorded in inherited")
	}
	select {
	case <-s.GCRequested():
	default:
		t.Fatal("expected GC requested when attaching storage with due retired files")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s.op.Lock()
	cleared := s.retireTimer == nil
	s.op.Unlock()
	if !cleared {
		t.Fatal("expected Close to stop and clear retireTimer")
	}
}

type freeSpaceFake struct {
	*fakeAPI
	free int64
}

func (f freeSpaceFake) FreeBytes(context.Context) (int64, error) { return f.free, nil }

func TestAdminStoragesIncludeFreeBytes(t *testing.T) {
	s, err := NewS3Store(freeSpaceFake{fakeAPI: newFake(), free: 42_000_000_000}, 0, WithAudioStorage("s3", newFake(), 0))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	got := s.AdminStorages(context.Background())
	if len(got) != 2 {
		t.Fatalf("got %d storages, want 2", len(got))
	}
	if got[0].FreeBytes == nil || *got[0].FreeBytes != 42_000_000_000 {
		t.Fatalf("main FreeBytes = %v, want 42000000000", got[0].FreeBytes)
	}
	if got[1].FreeBytes != nil {
		t.Fatalf("s3 FreeBytes = %v, want nil", got[1].FreeBytes)
	}
}
