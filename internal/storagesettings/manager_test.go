package storagesettings

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/safari3308/audiobook/internal/library"
	"github.com/safari3308/audiobook/internal/secretbox"
	"github.com/safari3308/audiobook/internal/storage"
)

func envMap(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func testMasterKey(t *testing.T) (*secretbox.Box, string) {
	t.Helper()
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		t.Fatal(err)
	}
	b, err := secretbox.New(raw)
	if err != nil {
		t.Fatal(err)
	}
	return b, base64.StdEncoding.EncodeToString(raw)
}

func waitForState(t *testing.T, m *Manager, want string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if m.State() == want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for state %q (current %q)", want, m.State())
}

func TestManagerStartsEmptyThenAddsAndRemovesFolderStorage(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	dataDir := t.TempDir()
	db := openTestDB(t)
	signer, err := library.NewHMACSigner("https://book.example.com", make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}

	m, err := NewManager(Options{
		DB:      db,
		Env:     storage.Env{StorageRoot: filepath.Join(dataDir, "storage")},
		DataDir: dataDir,
		Signer:  signer,
	})
	if err != nil {
		t.Fatal(err)
	}
	m.Start(ctx)
	defer m.Close()

	if m.State() != library.StateNone {
		t.Fatalf("initial state = %q, want none", m.State())
	}
	if _, err := m.Library().List(); !errors.Is(err, library.ErrNotReady) {
		t.Fatalf("List while none: %v", err)
	}
	var nr *library.NotReadyError
	if !errors.As(m.NotReadyErr(), &nr) || nr.Code() != "library_none" {
		t.Fatalf("NotReadyErr = %v", m.NotReadyErr())
	}

	// Add first Storage (folder, no master key required per FR-9).
	rec, err := m.Add(ctx, Input{
		Name:       "local",
		Label:      "Local Disk",
		Kind:       "folder",
		Fields:     map[string]string{"folder": "books"},
		TakesAudio: true,
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	if !rec.Main || m.State() != library.StateReady {
		t.Fatalf("after add: main=%v state=%q", rec.Main, m.State())
	}
	books, err := m.Library().List()
	if err != nil || len(books) != 0 {
		t.Fatalf("List = %v, %v", books, err)
	}

	// Meta-only update works without check.
	updated, err := m.Update(ctx, "local", Input{
		Label:      "Renamed Disk",
		LimitBytes: 1_000_000,
		TakesAudio: false,
	})
	if err != nil || updated.Label != "Renamed Disk" || updated.TakesAudio {
		t.Fatalf("update = %+v err=%v", updated, err)
	}

	// Check endpoint verifies existing settings without error.
	if ex, err := m.Check(ctx, Input{Label: "Renamed Disk", LimitBytes: 1_000_000}, "local"); err != nil || ex != nil {
		t.Fatalf("meta-only check: ex=%+v err=%v", ex, err)
	}

	// Add second folder Storage and verify live attachment.
	rec2, err := m.Add(ctx, Input{
		Name:       "extra",
		Label:      "Extra Disk",
		Kind:       "folder",
		Fields:     map[string]string{"folder": "extra"},
		TakesAudio: true,
	}, false)
	if err != nil || rec2.Main {
		t.Fatalf("add second: %+v err=%v", rec2, err)
	}

	// Main cannot be removed while extra exists.
	if err := m.Remove(ctx, "local"); !errors.Is(err, library.ErrStorageInUse) {
		t.Fatalf("remove main with extra: %v", err)
	}
	if err := m.Remove(ctx, "extra"); err != nil {
		t.Fatal(err)
	}
	if err := m.Remove(ctx, "local"); err != nil {
		t.Fatal(err)
	}
	if m.State() != library.StateNone {
		t.Fatalf("state after removing main = %q, want none", m.State())
	}
}

func TestManagerTakeOverExistingLibrary(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	dataDir := t.TempDir()
	root := filepath.Join(dataDir, "storage")
	db := openTestDB(t)

	// Pre-populate a folder Library with 1 Book.
	drv, err := storage.Open("folder", storage.Config{"folder": "old"}, storage.Env{StorageRoot: root})
	if err != nil {
		t.Fatal(err)
	}
	bookID := "111111111111"
	chID := "222222222222"
	txt := []byte(`{"id":"222222222222","title":"One","paragraphs":[]}`)
	sum := sha256.Sum256(txt)
	shaHex := hex.EncodeToString(sum[:])
	if err := drv.Put(ctx, "library.json", []byte(`{"id":"existing-id","storage":"main"}`), "application/json"); err != nil {
		t.Fatal(err)
	}
	if _, err := drv.PutStream(ctx, "blobs/"+shaHex, strings.NewReader(string(txt)), int64(len(txt)), shaHex, "application/json"); err != nil {
		t.Fatal(err)
	}
	recJSON, _ := json.Marshal(map[string]any{
		"manifest": map[string]any{
			"id": bookID, "title": "Saved Book", "language": "en",
			"chapters": []map[string]any{{"id": chID, "title": "Ch 1", "text": "chapters/" + chID + ".json"}},
		},
		"files": []map[string]any{{"path": "chapters/" + chID + ".json", "size": len(txt), "sha256": shaHex}},
	})
	if err := drv.Put(ctx, "books/"+bookID+"/book.json", recJSON, "application/json"); err != nil {
		t.Fatal(err)
	}
	_ = drv.(interface{ Close() error }).Close()

	m, err := NewManager(Options{DB: db, Env: storage.Env{StorageRoot: root}, DataDir: dataDir})
	if err != nil {
		t.Fatal(err)
	}
	m.Start(ctx)
	defer m.Close()

	// Without confirm: refused with TakeOverRequiredError reporting 1 Book.
	in := Input{Name: "main", Label: "Main", Kind: "folder", Fields: map[string]string{"folder": "old"}, TakesAudio: true}
	_, err = m.Add(ctx, in, false)
	var toErr *TakeOverRequiredError
	if !errors.As(err, &toErr) || toErr.Existing.BookCount != 1 || toErr.Existing.ID != "existing-id" {
		t.Fatalf("expected TakeOverRequiredError(1), got %v", err)
	}
	if m.State() != library.StateNone {
		t.Fatalf("state must stay none before confirmation, got %q", m.State())
	}

	// With confirm: takes over and serves the Book.
	if _, err := m.Add(ctx, in, true); err != nil {
		t.Fatal(err)
	}
	waitForState(t, m, library.StateReady)
	books, err := m.Library().List()
	if err != nil || len(books) != 1 || books[0].Title != "Saved Book" {
		t.Fatalf("books after takeover = %+v err=%v", books, err)
	}
}

func TestManagerUnreachableRecoversAutomatically(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	db := openTestDB(t)
	box, _ := testMasterKey(t)
	store, err := NewStore(db)
	if err != nil {
		t.Fatal(err)
	}
	sealed, _ := sealAll(box, "main", map[string]string{"accessKey": "ak", "secretKey": "sk"})
	if err := store.Insert(ctx, Record{
		Name:       "main",
		Label:      "Main",
		Kind:       "s3",
		Fields:     map[string]string{"endpoint": "s3.example.com", "region": "r", "bucket": "b"},
		Secrets:    sealed,
		TakesAudio: true,
		Main:       true,
	}); err != nil {
		t.Fatal(err)
	}

	var calls atomic.Int32
	mem := newMemDriver()
	m, err := NewManager(Options{
		DB:          db,
		Box:         box,
		RetryPauses: []time.Duration{20 * time.Millisecond},
		OpenDriver: func(string, storage.Config, storage.Env) (storage.Driver, error) {
			if calls.Add(1) < 3 {
				return nil, storage.ErrUnavailable
			}
			return mem, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	m.Start(ctx)
	defer m.Close()

	waitForState(t, m, library.StateReady)
	if calls.Load() < 3 {
		t.Fatalf("expected retries before ready, calls=%d", calls.Load())
	}
}

func TestManagerLockedWrongKeyThenUnlockedByReenteringSecrets(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	db := openTestDB(t)
	box1, _ := testMasterKey(t)
	box2, _ := testMasterKey(t)
	store, err := NewStore(db)
	if err != nil {
		t.Fatal(err)
	}
	sealed, _ := sealAll(box1, "main", map[string]string{"accessKey": "old-ak", "secretKey": "old-sk"})
	if err := store.Insert(ctx, Record{
		Name:       "main",
		Label:      "Main",
		Kind:       "s3",
		Fields:     map[string]string{"endpoint": "s3.example.com", "region": "r", "bucket": "b"},
		Secrets:    sealed,
		TakesAudio: true,
		Main:       true,
	}); err != nil {
		t.Fatal(err)
	}

	mem := newMemDriver()
	m, err := NewManager(Options{
		DB:  db,
		Box: box2, // different master key
		OpenDriver: func(string, storage.Config, storage.Env) (storage.Driver, error) {
			return mem, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	m.Start(ctx)
	defer m.Close()

	if m.State() != library.StateLocked {
		t.Fatalf("state = %q, want locked", m.State())
	}
	if !strings.Contains(m.Status().Reason, "wrong master key") {
		t.Fatalf("reason = %q", m.Status().Reason)
	}

	// Re-entering secrets unlocks and transitions to ready without restart (FR-11).
	if _, err := m.Update(ctx, "main", Input{
		Label:      "Main",
		Fields:     map[string]string{"endpoint": "s3.example.com", "region": "r", "bucket": "b"},
		Secrets:    map[string]string{"accessKey": "new-ak", "secretKey": "new-sk"},
		TakesAudio: true,
	}); err != nil {
		t.Fatal(err)
	}
	waitForState(t, m, library.StateReady)
}

func TestManagerEnvImportAndReadOnlyFallback(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	envVars := map[string]string{
		"AUDIOBOOK_STORAGE":                "s3",
		"AUDIOBOOK_S3_ENDPOINT":            "s3.example.com",
		"AUDIOBOOK_S3_REGION":              "us-east-1",
		"AUDIOBOOK_S3_BUCKET":              "main-bucket",
		"AUDIOBOOK_S3_ACCESS_KEY":          "AK1",
		"AUDIOBOOK_S3_SECRET_KEY":          "SK1",
		"AUDIOBOOK_S3_LABEL":               "Cloud",
		"AUDIOBOOK_AUDIO_STORAGES":         "nas",
		"AUDIOBOOK_STORAGE_NAS_ENDPOINT":   "nas.example.com",
		"AUDIOBOOK_STORAGE_NAS_REGION":     "us-east-1",
		"AUDIOBOOK_STORAGE_NAS_BUCKET":     "nas-bucket",
		"AUDIOBOOK_STORAGE_NAS_ACCESS_KEY": "AK2",
		"AUDIOBOOK_STORAGE_NAS_SECRET_KEY": "SK2",
		"AUDIOBOOK_STORAGE_ROOT":           "/custom/root",
	}

	// Without master key: read-only env fallback, mutations refused (FR-15).
	dbRO := openTestDB(t)
	mRO, err := NewManager(Options{
		DB:     dbRO,
		Getenv: envMap(envVars),
		OpenDriver: func(string, storage.Config, storage.Env) (storage.Driver, error) {
			return newMemDriver(), nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	st := mRO.Status()
	if !st.ReadOnly || st.ReadOnlyReason != "master_key_missing" || st.HasMasterKey {
		t.Fatalf("ro status = %+v", st)
	}
	// Read-only env fallback must populate HasSecrets so the UI shows "one is set" (FR-10).
	roEntries := mRO.Entries()
	if len(roEntries) != 2 || !roEntries[0].HasSecrets["accessKey"] || !roEntries[0].HasSecrets["secretKey"] || !roEntries[1].HasSecrets["accessKey"] || !roEntries[1].HasSecrets["secretKey"] {
		t.Fatalf("read-only entries missing HasSecrets: %+v", roEntries)
	}
	if _, err := mRO.Add(ctx, Input{Name: "x", Label: "X", Kind: "folder", Fields: map[string]string{"folder": "x"}}, false); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("add in read-only: %v", err)
	}
	if _, err := mRO.Update(ctx, "main", Input{Label: "X"}); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("update in read-only: %v", err)
	}
	if err := mRO.Remove(ctx, "nas"); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("remove in read-only: %v", err)
	}
	// Nothing written to app.db yet.
	storeRO, _ := NewStore(dbRO)
	if recs, _ := storeRO.List(ctx); len(recs) != 0 {
		t.Fatalf("read-only mode must not write to app.db, got %d rows", len(recs))
	}
	_ = mRO.Close()

	// With master key: imports once into app.db and exposes removable env vars (excluding STORAGE_ROOT).
	dbImp := openTestDB(t)
	box, _ := testMasterKey(t)
	mImp, err := NewManager(Options{
		DB:     dbImp,
		Box:    box,
		Getenv: envMap(envVars),
		OpenDriver: func(string, storage.Config, storage.Env) (storage.Driver, error) {
			return newMemDriver(), nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	mImp.Start(ctx)
	defer mImp.Close()
	waitForState(t, mImp, library.StateReady)

	stImp := mImp.Status()
	if stImp.ReadOnly || !stImp.HasMasterKey || len(stImp.RemovableEnvVars) == 0 {
		t.Fatalf("imported status = %+v", stImp)
	}
	for _, v := range stImp.RemovableEnvVars {
		if v == "AUDIOBOOK_STORAGE_ROOT" {
			t.Fatal("AUDIOBOOK_STORAGE_ROOT must not be listed as removable")
		}
	}
	if entries := mImp.Entries(); len(entries) != 2 {
		t.Fatalf("entries = %+v, want 2", entries)
	}
	if recs := mImp.List(); len(recs) != 2 {
		t.Fatalf("List = %+v, want 2", recs)
	}
}

func TestManagerProxyCheckAndEnvFS(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Exercise proxy methods while none.
	db := openTestDB(t)
	dataDir := t.TempDir()
	root := filepath.Join(dataDir, "storage")
	m, err := NewManager(Options{
		DB:      db,
		Env:     storage.Env{StorageRoot: root},
		DataDir: dataDir,
		Getenv:  envMap(map[string]string{"AUDIOBOOK_STORAGE": "fs"}),
		Box:     func() *secretbox.Box { b, _ := testMasterKey(t); return b }(),
	})
	if err != nil {
		t.Fatal(err)
	}
	m.Start(ctx)
	defer m.Close()
	waitForState(t, m, library.StateReady)

	lib := m.Library()
	if sr, ok := lib.(interface {
		State() string
		NotReadyErr() error
	}); !ok || sr.State() != library.StateReady || sr.NotReadyErr() != nil {
		t.Fatalf("proxy state mismatch")
	}
	ml := m.MoveLibrary()
	ml.SetMoves(nil)
	m.SetMoves(nil)
	_, _ = lib.List()
	_, _ = lib.Get("111111111111")
	_, _ = lib.Plan("111111111111", nil, false, "")
	_ = lib.Put("111111111111", "a", "", strings.NewReader(""))
	_, _ = lib.Commit("111111111111", library.Manifest{}, nil, false, "")
	_ = lib.Delete("111111111111")
	_, _ = lib.Open("111111111111", "a")
	_, _ = lib.Locate("111111111111", "a")
	_ = lib.GC(ctx)
	_ = lib.GCRequested()
	_ = lib.Stats()
	_ = lib.Storages(ctx)
	_ = lib.Freeing()
	_ = lib.Unread("111111111111")
	_ = lib.AdminStorages(ctx)
	_, _ = lib.AdminBooks()
	if s, ok := lib.(*managedLibrary); ok {
		_, _ = s.OpenStream("111111111111", "a")
		_ = s.PutBlob(ctx, "main", "bad", strings.NewReader(""), 0, "")
	}
	_ = ml.QueueMove(ctx, "111111111111", "main", func(library.MoveBook) error { return nil })
	_ = ml.QueueMoves(ctx, []string{"111111111111"}, "main", func(string, library.MoveBook) error { return nil })
	_ = ml.MoveAudio(ctx, "111111111111", "main", func(library.MoveProgress) {})

	// Check new further storage, missing existing storage, and TakeOverRequiredError.Error().
	if _, err := m.Check(ctx, Input{Name: "extra", Label: "Extra", Kind: "folder", Fields: map[string]string{"folder": "extra"}}, ""); err != nil {
		t.Fatalf("check new extra: %v", err)
	}
	if _, err := m.Check(ctx, Input{Label: "Missing"}, "nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("check missing: %v", err)
	}
	if !strings.Contains((&TakeOverRequiredError{Existing: ExistingLibrary{BookCount: 3}}).Error(), "3 book") {
		t.Fatal("TakeOverRequiredError message missing count")
	}

	// safeStorageErr covers every mapped error.
	for _, want := range []error{storage.ErrAccessDenied, storage.ErrNotFound, storage.ErrRefusedContent, storage.ErrInvalidKey, storage.ErrInvalidRange} {
		if got := safeStorageErr(want); !errors.Is(got, want) {
			t.Errorf("safeStorageErr(%v) = %v", want, got)
		}
	}
	if got := safeStorageErr(errors.New("raw")); !errors.Is(got, storage.ErrUnavailable) {
		t.Errorf("safeStorageErr(raw) = %v", got)
	}
	if !strings.Contains(lockReason(secretbox.ErrDamaged), "damaged") || !strings.Contains(lockReason(errors.New("missing")), "required") {
		t.Fatal("unexpected lockReason output")
	}

	// Exercise proxy error paths when state != ready.
	db2 := openTestDB(t)
	mNone, err := NewManager(Options{DB: db2, Env: storage.Env{StorageRoot: t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	libN := mNone.Library()
	mlN := mNone.MoveLibrary()
	if err := mlN.QueueMoves(ctx, []string{"111111111111"}, "main", nil)[0]; !errors.Is(err, library.ErrNotReady) {
		t.Fatalf("QueueMoves while none: %v", err)
	}
	if err := mlN.QueueMove(ctx, "111111111111", "main", nil); !errors.Is(err, library.ErrNotReady) {
		t.Fatalf("QueueMove while none: %v", err)
	}
	if err := mlN.MoveAudio(ctx, "111111111111", "main", nil); !errors.Is(err, library.ErrNotReady) {
		t.Fatalf("MoveAudio while none: %v", err)
	}
	if _, err := libN.Get("111111111111"); !errors.Is(err, library.ErrNotReady) {
		t.Fatalf("Get while none: %v", err)
	}
	if _, err := libN.Plan("111111111111", nil, false, ""); !errors.Is(err, library.ErrNotReady) {
		t.Fatalf("Plan while none: %v", err)
	}
	if err := libN.Put("111111111111", "a", "", nil); !errors.Is(err, library.ErrNotReady) {
		t.Fatalf("Put while none: %v", err)
	}
	if _, err := libN.Commit("111111111111", library.Manifest{}, nil, false, ""); !errors.Is(err, library.ErrNotReady) {
		t.Fatalf("Commit while none: %v", err)
	}
	if err := libN.Delete("111111111111"); !errors.Is(err, library.ErrNotReady) {
		t.Fatalf("Delete while none: %v", err)
	}
	if _, err := libN.Open("111111111111", "a"); !errors.Is(err, library.ErrNotReady) {
		t.Fatalf("Open while none: %v", err)
	}
	if _, err := libN.Locate("111111111111", "a"); !errors.Is(err, library.ErrNotReady) {
		t.Fatalf("Locate while none: %v", err)
	}
	if err := libN.GC(ctx); !errors.Is(err, library.ErrNotReady) {
		t.Fatalf("GC while none: %v", err)
	}
	if libN.GCRequested() != nil || libN.Unread("x") || len(libN.Storages(ctx)) != 0 || len(libN.Freeing()) != 0 || len(libN.AdminStorages(ctx)) != 0 {
		t.Fatal("expected empty/nil results while none")
	}
	if _, err := libN.AdminBooks(); !errors.Is(err, library.ErrNotReady) {
		t.Fatalf("AdminBooks while none: %v", err)
	}
	_ = libN.Stats()
	mlN.SetMoves(nil)
}

func TestManagerReviewRegressions(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Major 6: Further Storage with TakesAudio=true keeps its custom Label across restart.
	dbLabel := openTestDB(t)
	root := t.TempDir()
	m1, err := NewManager(Options{DB: dbLabel, Env: storage.Env{StorageRoot: root}, DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	m1.Start(ctx)
	if _, err := m1.Add(ctx, Input{Name: "main", Label: "Primary", Kind: "folder", Fields: map[string]string{"folder": "main"}, TakesAudio: true}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := m1.Add(ctx, Input{Name: "nas", Label: "Home NAS", Kind: "folder", Fields: map[string]string{"folder": "nas"}, TakesAudio: true}, false); err != nil {
		t.Fatal(err)
	}
	// Blocker 4: changing folder Storage to non-existent folder fails at ownership without creating directory.
	missingFolder := filepath.Join(root, "does-not-exist")
	_, err = m1.Update(ctx, "nas", Input{Label: "Home NAS", Fields: map[string]string{"folder": "does-not-exist"}, TakesAudio: true})
	if err == nil || !strings.Contains(err.Error(), CheckStepOwnership) {
		t.Fatalf("expected ownership failure for new folder, got %v", err)
	}
	if _, statErr := os.Stat(missingFolder); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("folder.New must not leave behind directory on failed FR-7 check: %v", statErr)
	}
	_ = m1.Close()

	// Restart and confirm custom Label is preserved.
	m2, err := NewManager(Options{DB: dbLabel, Env: storage.Env{StorageRoot: root}, DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	m2.Start(ctx)
	defer m2.Close()
	waitForState(t, m2, library.StateReady)
	foundLabel := ""
	for _, st := range m2.Library().Storages(ctx) {
		if st.Name == "nas" {
			foundLabel = st.Label
		}
	}
	if foundLabel != "Home NAS" {
		t.Fatalf("nas label after restart = %q, want %q", foundLabel, "Home NAS")
	}

	// Major 7 + Blocker 3: Wrong master key marks both Main and non-main Storages locked,
	// and Remove refuses while Main is locked.
	dbLock := openTestDB(t)
	box1, _ := testMasterKey(t)
	box2, _ := testMasterKey(t)
	storeLock, err := NewStore(dbLock)
	if err != nil {
		t.Fatal(err)
	}
	sMain, _ := sealAll(box1, "main", map[string]string{"accessKey": "a1", "secretKey": "s1"})
	sNas, _ := sealAll(box1, "nas", map[string]string{"accessKey": "a2", "secretKey": "s2"})
	_ = storeLock.Insert(ctx, Record{Name: "main", Label: "Main", Kind: "s3", Fields: map[string]string{"endpoint": "a.example.com", "region": "r", "bucket": "b1"}, Secrets: sMain, TakesAudio: true, Main: true, Position: 0})
	_ = storeLock.Insert(ctx, Record{Name: "nas", Label: "NAS", Kind: "s3", Fields: map[string]string{"endpoint": "b.example.com", "region": "r", "bucket": "b2"}, Secrets: sNas, TakesAudio: true, Main: false, Position: 1})

	mLock, err := NewManager(Options{DB: dbLock, Box: box2})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range mLock.Entries() {
		if e.State != library.StateLocked {
			t.Errorf("entry %q state = %q, want locked", e.Name, e.State)
		}
	}
	if err := mLock.Remove(ctx, "main"); !errors.Is(err, library.ErrNotReady) {
		t.Fatalf("Remove(main) while locked: %v, want ErrNotReady", err)
	}
	if err := mLock.Remove(ctx, "nas"); !errors.Is(err, library.ErrNotReady) {
		t.Fatalf("Remove(nas) while locked: %v, want ErrNotReady", err)
	}

	// Blocker 2: stale tryOpenMain (recordsGen incremented mid-open) must close and discard opened Library.
	dbGen := openTestDB(t)
	storeGen, err := NewStore(dbGen)
	if err != nil {
		t.Fatal(err)
	}
	_ = storeGen.Insert(ctx, Record{Name: "main", Label: "Main", Kind: "folder", Fields: map[string]string{"folder": "main"}, TakesAudio: true, Main: true})
	entered := make(chan struct{})
	release := make(chan struct{})
	mGen, err := NewManager(Options{
		DB:  dbGen,
		Env: storage.Env{StorageRoot: t.TempDir()},
		OpenDriver: func(string, storage.Config, storage.Env) (storage.Driver, error) {
			close(entered)
			<-release
			return newMemDriver(), nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	mGen.mu.Lock()
	mGen.bgCtx, mGen.bgCancel = context.WithCancel(ctx)
	mGen.mu.Unlock()
	defer mGen.bgCancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _, _ = mGen.tryOpenMain(mGen.bgCtx)
	}()
	<-entered
	mGen.mu.Lock()
	mGen.recordsGen++
	mGen.mu.Unlock()
	close(release)
	<-done
	if mGen.State() == library.StateReady || mGen.lib != nil {
		t.Fatalf("stale tryOpenMain attached library (state=%q)", mGen.State())
	}

	// M4: single-Storage Library opened by Manager writes library.json and persists storage_meta.library_id.
	if id, err := storeGen.LibraryID(ctx); err != nil {
		t.Fatal(err)
	} else if id != "" {
		t.Fatalf("stale tryOpenMain must not persist library_id, got %q", id)
	}
	dbID := openTestDB(t)
	mID, err := NewManager(Options{DB: dbID, Env: storage.Env{StorageRoot: t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	mID.Start(ctx)
	defer mID.Close()
	if _, err := mID.Add(ctx, Input{Name: "main", Label: "Main", Kind: "folder", Fields: map[string]string{"folder": "main"}, TakesAudio: true}, false); err != nil {
		t.Fatal(err)
	}
	waitForState(t, mID, library.StateReady)
	storeID, _ := NewStore(dbID)
	persistedID, err := storeID.LibraryID(ctx)
	if err != nil || persistedID == "" {
		t.Fatalf("expected persisted library_id on single-Storage Library, got %q err=%v", persistedID, err)
	}

	// B1 + m9: Main with existing library.json and empty storage_meta.library_id can be unlocked,
	// and unlocking a further Storage while Main is locked moves it from locked -> starting.
	dbUnlock := openTestDB(t)
	boxA, _ := testMasterKey(t)
	boxB, _ := testMasterKey(t)
	storeU, _ := NewStore(dbUnlock)
	uMain, _ := sealAll(boxA, "main", map[string]string{"accessKey": "old", "secretKey": "old"})
	uNas, _ := sealAll(boxA, "nas", map[string]string{"accessKey": "old", "secretKey": "old"})
	_ = storeU.Insert(ctx, Record{Name: "main", Label: "Main", Kind: "s3", Fields: map[string]string{"endpoint": "a.example.com", "region": "r", "bucket": "b1"}, Secrets: uMain, TakesAudio: true, Main: true, Position: 0})
	_ = storeU.Insert(ctx, Record{Name: "nas", Label: "NAS", Kind: "s3", Fields: map[string]string{"endpoint": "b.example.com", "region": "r", "bucket": "b2"}, Secrets: uNas, TakesAudio: true, Main: false, Position: 1})
	mainMem := newMemDriver()
	mainMem.objs["library.json"] = []byte(`{"id":"existing-lib","storage":"main"}`)
	nasMem := newMemDriver()
	mU, err := NewManager(Options{
		DB:  dbUnlock,
		Box: boxB,
		OpenDriver: func(_ string, cfg storage.Config, _ storage.Env) (storage.Driver, error) {
			if cfg["bucket"] == "b2" {
				return nasMem, nil
			}
			return mainMem, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	mU.Start(ctx)
	defer mU.Close()

	// Unlock nas FIRST while Main is locked (m9: nas transitions locked -> starting).
	if _, err := mU.Update(ctx, "nas", Input{
		Label: "NAS", Fields: map[string]string{"endpoint": "b.example.com", "region": "r", "bucket": "b2"},
		Secrets: map[string]string{"accessKey": "new", "secretKey": "new"}, TakesAudio: true,
	}); err != nil {
		t.Fatalf("unlock nas while main locked: %v", err)
	}
	for _, e := range mU.Entries() {
		if e.Name == "nas" && e.State != library.StateStarting {
			t.Fatalf("nas state after unlock while main locked = %q, want starting", e.State)
		}
	}
	// Unlock Main even though storage_meta.library_id is empty (B1).
	if _, err := mU.Update(ctx, "main", Input{
		Label: "Main", Fields: map[string]string{"endpoint": "a.example.com", "region": "r", "bucket": "b1"},
		Secrets: map[string]string{"accessKey": "new", "secretKey": "new"}, TakesAudio: true,
	}); err != nil {
		t.Fatalf("unlock main with empty library_id meta: %v", err)
	}
	waitForState(t, mU, library.StateReady)

	// B3: tryOpenMain must not attach while mutating==true.
	mMut, err := NewManager(Options{DB: dbGen, Env: storage.Env{StorageRoot: t.TempDir()}, OpenDriver: func(string, storage.Config, storage.Env) (storage.Driver, error) { return newMemDriver(), nil }})
	if err != nil {
		t.Fatal(err)
	}
	mMut.mu.Lock()
	mMut.mutating = true
	mMut.mu.Unlock()
	if opened, _, _ := mMut.tryOpenMain(ctx); opened || mMut.lib != nil {
		t.Fatal("tryOpenMain must skip when mutating==true")
	}
}

func TestManagerReviewFixesCustomMainCheckAndCleanup(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// 1. Check refuses in read-only env fallback mode and never creates folders.
	roRoot := t.TempDir()
	dbRO := openTestDB(t)
	mRO, err := NewManager(Options{
		DB:  dbRO,
		Env: storage.Env{StorageRoot: roRoot},
		Getenv: envMap(map[string]string{
			"AUDIOBOOK_STORAGE":       "s3",
			"AUDIOBOOK_S3_ENDPOINT":   "s3.example.com",
			"AUDIOBOOK_S3_REGION":     "us-east-1",
			"AUDIOBOOK_S3_BUCKET":     "b",
			"AUDIOBOOK_S3_ACCESS_KEY": "ak",
			"AUDIOBOOK_S3_SECRET_KEY": "sk",
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mRO.Check(ctx, Input{Name: "x", Label: "X", Kind: "folder", Fields: map[string]string{"folder": "probe"}}, ""); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("Check in read-only = %v, want ErrReadOnly", err)
	}
	if _, err := os.Stat(filepath.Join(roRoot, "probe")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("read-only Check created folder on disk")
	}
	_ = mRO.Close()

	// 2. Check cleans up a newly created empty folder, validates format before openDriver,
	//    and probes unchanged existing Storages instead of falsely returning ok.
	root := t.TempDir()
	db := openTestDB(t)
	box, _ := testMasterKey(t)
	var failCheck atomic.Bool
	m, err := NewManager(Options{
		DB:  db,
		Box: box,
		Env: storage.Env{StorageRoot: root},
		OpenDriver: func(kind string, cfg storage.Config, env storage.Env) (storage.Driver, error) {
			if kind == "folder" {
				d, err := storage.Open(kind, cfg, env)
				if err != nil {
					return nil, err
				}
				if failCheck.Load() {
					_ = d.(io.Closer).Close()
					return &memDriver{objs: map[string][]byte{}, checkErr: &storage.CheckError{Step: storage.CheckStepWrite, Err: storage.ErrAccessDenied}}, nil
				}
				return d, nil
			}
			return newMemDriver(), nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	m.Start(ctx)
	defer m.Close()

	// Malformed S3 endpoint/bucket and folder path return ErrInvalid (400), not CheckError (422).
	if _, err := m.Check(ctx, Input{Name: "cloud", Label: "Cloud", Kind: "s3", Fields: map[string]string{"endpoint": "https://bad.example", "region": "r", "bucket": "b"}, Secrets: map[string]string{"accessKey": "a", "secretKey": "s"}}, ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bad endpoint check = %v, want ErrInvalid", err)
	}
	if _, err := m.Check(ctx, Input{Name: "cloud", Label: "Cloud", Kind: "folder", Fields: map[string]string{"folder": "a/b"}}, ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bad folder check = %v, want ErrInvalid", err)
	}

	// New folder Check removes empty temp folder afterwards.
	if _, err := m.Check(ctx, Input{Name: "cloud", Label: "Cloud", Kind: "folder", Fields: map[string]string{"folder": "tempcheck"}}, ""); err != nil {
		t.Fatalf("new folder check: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "tempcheck")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected tempcheck folder to be removed after Check")
	}

	// Custom-named Main Storage ("cloud")!
	if _, err := m.Add(ctx, Input{Name: "cloud", Label: "Cloud", Kind: "folder", Fields: map[string]string{"folder": "cloud"}, TakesAudio: true}, false); err != nil {
		t.Fatal(err)
	}
	waitForState(t, m, library.StateReady)

	// Check on unchanged existing Storage must actually probe the driver.
	failCheck.Store(true)
	if _, err := m.Check(ctx, Input{Label: "Cloud", Fields: map[string]string{"folder": "cloud"}, TakesAudio: true}, "cloud"); err == nil {
		t.Fatal("expected Check on failing unchanged Storage to return error, not nil")
	}
	failCheck.Store(false)

	// Custom-named Main translation on managedLibrary.
	ml := m.MoveLibrary().(*managedLibrary)
	if got := ml.normalizeStorageName("cloud"); got != library.MainStorageName() {
		t.Fatalf("normalizeStorageName(cloud) = %q, want main", got)
	}
	if got := ml.normalizeStorageName("nas"); got != "nas" {
		t.Fatalf("normalizeStorageName(nas) = %q, want nas", got)
	}
	if got := ml.Freeing(); len(got) != 0 {
		t.Fatalf("Freeing on empty = %+v", got)
	}
}

func TestManagerOnStateChangeOnlyOnTransitions(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	box, _ := testMasterKey(t)
	var failOpen atomic.Bool
	failOpen.Store(true)
	m, err := NewManager(Options{
		DB:          db,
		Box:         box,
		RetryPauses: []time.Duration{10 * time.Millisecond},
		OpenDriver: func(string, storage.Config, storage.Env) (storage.Driver, error) {
			if failOpen.Load() {
				return nil, errors.New("offline")
			}
			return newMemDriver(), nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	var changes atomic.Int32
	m.SetOnStateChange(func() { changes.Add(1) })
	// Seed a main storage row directly so Start enters starting -> unreachable -> ready.
	rec := Record{
		Name: "main", Label: "Main", Kind: "s3", Main: true, TakesAudio: true,
		Fields:  map[string]string{"endpoint": "https://s3.example", "region": "us-east-1", "bucket": "b"},
		Secrets: map[string]string{},
	}
	if err := m.store.Insert(ctx, rec); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	m.records = []Record{rec}
	m.entryStates["main"] = library.StateStarting
	m.state = library.StateStarting
	m.mu.Unlock()

	m.Start(ctx)
	defer m.Close()

	waitForState(t, m, library.StateUnreachable)
	time.Sleep(45 * time.Millisecond) // allow multiple failed retries
	if got := changes.Load(); got != 1 {
		t.Fatalf("unreachable retries fired %d times, want 1", got)
	}

	failOpen.Store(false)
	m.wakeOpener()
	waitForState(t, m, library.StateReady)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && changes.Load() < 2 {
		time.Sleep(5 * time.Millisecond)
	}
	if got := changes.Load(); got != 2 {
		t.Fatalf("ready transition changes = %d, want 2", got)
	}
}
