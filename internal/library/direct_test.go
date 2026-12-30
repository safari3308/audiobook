package library

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"io"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/safari3308/audiobook/internal/storage"
	"github.com/safari3308/audiobook/internal/storage/folder"
)

func testSessionKey() []byte {
	return []byte("0123456789abcdef0123456789abcdef")
}

func newFolderDriver(t *testing.T, root, name string) *folder.Driver {
	t.Helper()
	drv, err := folder.New(storage.Config{"folder": name}, storage.Env{StorageRoot: root})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = drv.Close() })
	return drv
}

func TestDeriveUploadKeyAndSignerValidation(t *testing.T) {
	if _, err := DeriveUploadKey([]byte("short")); err == nil {
		t.Fatal("short session key must be rejected")
	}
	key, err := DeriveUploadKey(testSessionKey())
	if err != nil || len(key) != 32 {
		t.Fatalf("derive key: len=%d err=%v", len(key), err)
	}
	for _, bad := range []string{
		"",
		"http://book.example.com",
		"https://book.example.com/subpath",
		"https://book.example.com?a=1",
		"https://book.example.com#frag",
		"https://user:pass@book.example.com",
		"ftp://book.example.com",
	} {
		if _, err := NewHMACSigner(bad, key); err == nil {
			t.Errorf("expected error for public URL %q", bad)
		}
	}
	if _, err := NewHMACSigner("https://book.example.com", []byte("short")); err == nil {
		t.Fatal("short signing key must be rejected")
	}
	for _, good := range []string{"https://book.example.com", "https://book.example.com/", "http://127.0.0.1:8080", "http://localhost:8080", "http://[::1]:8080"} {
		if _, err := NewHMACSigner(good, key); err != nil {
			t.Errorf("unexpected error for %q: %v", good, err)
		}
	}
}

func TestHMACSignerSignAndVerify(t *testing.T) {
	key, err := DeriveUploadKey(testSessionKey())
	if err != nil {
		t.Fatal(err)
	}
	signer, err := NewHMACSigner("https://book.example.com", key)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	signer.SetClock(func() time.Time { return now })

	sha := sum([]byte("hello audio"))
	up, err := signer.Sign("main", sha, 11, "audio/mp4", now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(up.URL, "https://book.example.com"+UploadRoutePrefix+"main/blobs/"+sha+"?") {
		t.Fatalf("unexpected url: %s", up.URL)
	}
	if up.Headers["content-type"] != "audio/mp4" {
		t.Fatalf("unexpected headers: %+v", up.Headers)
	}
	parsed, err := url.Parse(up.URL)
	if err != nil {
		t.Fatal(err)
	}
	got, err := signer.Verify("main", sha, parsed.Query())
	if err != nil {
		t.Fatal(err)
	}
	if got.StorageName != "main" || got.SHA256 != sha || got.Size != 11 || got.ContentType != "audio/mp4" {
		t.Fatalf("unexpected verified upload: %+v", got)
	}

	// Tampering any signed field fails.
	if _, err := signer.Verify("other", sha, parsed.Query()); !errors.Is(err, ErrBadUploadSignature) {
		t.Fatalf("wrong storage: %v", err)
	}
	if _, err := signer.Verify("main", sum([]byte("other")), parsed.Query()); !errors.Is(err, ErrBadUploadSignature) {
		t.Fatalf("wrong hash: %v", err)
	}
	for _, field := range []string{"size", "type", "expires", "sig"} {
		q := parsed.Query()
		q.Set(field, q.Get(field)+"x")
		if _, err := signer.Verify("main", sha, q); !errors.Is(err, ErrBadUploadSignature) {
			t.Errorf("tampered %s: %v", field, err)
		}
		q = parsed.Query()
		q.Add(field, q.Get(field))
		if _, err := signer.Verify("main", sha, q); !errors.Is(err, ErrBadUploadSignature) {
			t.Errorf("duplicate %s: %v", field, err)
		}
		q = parsed.Query()
		q.Del(field)
		if _, err := signer.Verify("main", sha, q); !errors.Is(err, ErrBadUploadSignature) {
			t.Errorf("missing %s: %v", field, err)
		}
	}

	// Expiry check.
	signer.SetClock(func() time.Time { return now.Add(time.Hour + time.Second) })
	if _, err := signer.Verify("main", sha, parsed.Query()); !errors.Is(err, ErrBadUploadSignature) {
		t.Fatalf("expired URL must fail: %v", err)
	}
	// Invalid sign parameters.
	if _, err := signer.Sign("", sha, 1, "audio/mp4", now); err == nil {
		t.Fatal("empty storage name")
	}
	if _, err := signer.Sign("main", "bad", 1, "audio/mp4", now); err == nil {
		t.Fatal("bad hash")
	}
	if _, err := signer.Sign("main", sha, -1, "audio/mp4", now); err == nil {
		t.Fatal("negative size")
	}
	if _, err := signer.Sign("main", sha, MaxAudioBytes+1, "audio/mp4", now); err == nil {
		t.Fatal("oversized")
	}
}

func TestFolderDriverPlanPutBlobCommitOpenStream(t *testing.T) {
	root := t.TempDir()
	mainDrv := newFolderDriver(t, root, "main")
	key, _ := DeriveUploadKey(testSessionKey())
	signer, err := NewHMACSigner("https://book.example.com", key)
	if err != nil {
		t.Fatal(err)
	}

	// RequireUploadSigner fails closed when no signer is provided, without mutating plans or claiming audio storage.
	unclaimedAudio := newFolderDriver(t, root, "unclaimed")
	noSigner, err := NewS3Store(mainDrv, 0, WithRequireUploadSigner(), WithAudioStorage("unclaimed", unclaimedAudio, 0))
	if err != nil {
		t.Fatal(err)
	}
	p := withMD5(newPkg("Folder Book", "hello-audio-one", "hello-audio-two"))
	if _, err := noSigner.Plan(bookID, p.files, false, "unclaimed"); !errors.Is(err, ErrStorageUnavailable) ||
		!strings.Contains(err.Error(), "AUDIOBOOK_PUBLIC_URL") || !strings.Contains(err.Error(), "AUDIOBOOK_SESSION_KEY") {
		t.Fatalf("expected ErrStorageUnavailable mentioning both env vars, got %v", err)
	}
	if len(noSigner.plans) != 0 {
		t.Fatalf("failed Plan left plans behind: %+v", noSigner.plans)
	}
	if objs, err := storage.ListAll(context.Background(), unclaimedAudio, ""); err != nil || len(objs) != 0 {
		t.Fatalf("failed Plan must not claim audio storage: objs=%v err=%v", objs, err)
	}

	s3Drv := newFake()
	store, err := NewS3Store(mainDrv, 0, WithUploadSigner(signer), WithAudioStorage("s3a", s3Drv, 0))
	if err != nil {
		t.Fatal(err)
	}
	plan, err := store.Plan(bookID, p.files, false, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Need) != len(p.files) || len(plan.Uploads) != len(p.files) {
		t.Fatalf("plan need=%d uploads=%d", len(plan.Need), len(plan.Uploads))
	}
	for _, f := range p.files {
		up := plan.Uploads[f.Path]
		if !strings.HasPrefix(up.URL, "https://book.example.com"+UploadRoutePrefix+"main/blobs/"+f.SHA256+"?") {
			t.Fatalf("unexpected upload URL: %s", up.URL)
		}
		if err := store.PutBlob(context.Background(), "main", f.SHA256, bytes.NewReader(p.content[f.Path]), f.Size, ContentType(f.Path)); err != nil {
			t.Fatalf("PutBlob %s: %v", f.Path, err)
		}
	}
	// Wrong hash and wrong size refused.
	if err := store.PutBlob(context.Background(), "main", p.files[0].SHA256, strings.NewReader("wrong"), 5, "application/json"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("expected ErrInvalid on bad hash, got %v", err)
	}
	if err := store.PutBlob(context.Background(), "main", "bad-hash", strings.NewReader("x"), 1, "application/json"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("expected ErrInvalid on invalid sha256, got %v", err)
	}
	// Direct SignedURLs storage refused.
	if err := store.PutBlob(context.Background(), "s3a", p.files[0].SHA256, bytes.NewReader(p.content[p.files[0].Path]), p.files[0].Size, "application/json"); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("expected ErrUnsupported for S3 storage, got %v", err)
	}
	// Unconfigured storage refused.
	if err := store.PutBlob(context.Background(), "missing", p.files[0].SHA256, bytes.NewReader(nil), 0, "application/json"); !errors.Is(err, ErrStorageUnconfigured) {
		t.Fatalf("expected ErrStorageUnconfigured, got %v", err)
	}
	// Further folder storage: unclaimed is refused, claimed succeeds, off returns ErrStorageUnavailable.
	audioFolder := newFolderDriver(t, root, "audiof")
	offAudio := &nasAPI{fakeAPI: newFake(), off: true}
	multi, err := NewS3Store(mainDrv, 0, WithUploadSigner(signer), WithAudioStorage("audiof", audioFolder, 0), WithAudioStorage("offf", offAudio, 0))
	if err != nil {
		t.Fatal(err)
	}
	if err := multi.PutBlob(context.Background(), "audiof", p.files[0].SHA256, bytes.NewReader(p.content[p.files[0].Path]), p.files[0].Size, "application/json"); !errors.Is(err, ErrStorageForeign) {
		t.Fatalf("unclaimed audio folder must be refused: %v", err)
	}
	if err := multi.PutBlob(context.Background(), "offf", p.files[0].SHA256, bytes.NewReader(p.content[p.files[0].Path]), p.files[0].Size, "application/json"); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("off S3 storage refused as unsupported: %v", err)
	}
	// Plan claims audiof so PutBlob works and OpenStream reads from it.
	if _, err := multi.Plan(bookID, p.files, false, "audiof"); err != nil {
		t.Fatal(err)
	}
	for _, f := range p.files {
		target := "main"
		if audioRe.MatchString(f.Path) {
			target = "audiof"
		}
		if err := multi.PutBlob(context.Background(), target, f.SHA256, bytes.NewReader(p.content[f.Path]), f.Size, ContentType(f.Path)); err != nil {
			t.Fatalf("PutBlob %s/%s: %v", target, f.Path, err)
		}
	}
	if _, err := multi.Commit(bookID, p.manifest, p.files, false, "audiof"); err != nil {
		t.Fatal(err)
	}
	if sf, err := multi.OpenStream(bookID, firstAudio); err != nil {
		t.Fatal(err)
	} else {
		rc, _, err := sf.Open(context.Background(), nil)
		if err != nil {
			t.Fatal(err)
		}
		got, _ := io.ReadAll(rc)
		_ = rc.Close()
		if string(got) != "hello-audio-one" {
			t.Fatalf("OpenStream audiof: %q", got)
		}
	}
	if _, err := multi.OpenStream("missing00000", firstAudio); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing book OpenStream: %v", err)
	}
	// Invalid range on OpenStream is returned unwrapped for both main and further buckets.
	if sf, err := multi.OpenStream(bookID, firstAudio); err != nil {
		t.Fatal(err)
	} else if _, _, err := sf.Open(context.Background(), &storage.Range{Start: 9999, End: 10000}); !errors.Is(err, storage.ErrInvalidRange) {
		t.Fatalf("expected ErrInvalidRange on audiof, got %v", err)
	}
	// Missing blob on further folder storage returns ErrNotFound.
	_ = audioFolder.Delete(context.Background(), blobPrefix+sum(p.content[firstAudio]))
	if sf, err := multi.OpenStream(bookID, firstAudio); err != nil {
		t.Fatal(err)
	} else if _, _, err := sf.Open(context.Background(), nil); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("missing blob OpenStream: %v", err)
	}
	_ = audioFolder.Close()
	if sf, err := multi.OpenStream(bookID, firstAudio); err != nil {
		t.Fatal(err)
	} else if _, _, err := sf.Open(context.Background(), nil); !errors.Is(err, ErrStorageUnavailable) {
		t.Fatalf("closed audio folder OpenStream: %v", err)
	}

	if _, err := store.Commit(bookID, p.manifest, p.files, false, ""); err != nil {
		t.Fatal(err)
	}
	loc, err := store.Locate(bookID, firstAudio)
	if err != nil {
		t.Fatal(err)
	}
	if loc.URL != "" || loc.Path != "" {
		t.Fatalf("folder driver Locate must return empty Location, got %+v", loc)
	}
	sf, err := store.OpenStream(bookID, firstAudio)
	if err != nil {
		t.Fatal(err)
	}
	rc, obj, err := sf.Open(context.Background(), &storage.Range{Start: 6, End: 10})
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(rc)
	_ = rc.Close()
	if string(data) != "audio" || obj.Size != int64(len("hello-audio-one")) {
		t.Fatalf("range got=%q size=%d", data, obj.Size)
	}
	if store.Stats().Kind != "folder" {
		t.Fatalf("expected kind folder, got %q", store.Stats().Kind)
	}
	// Closing store closes the shared main folder driver; OpenStream then returns ErrStorageUnavailable.
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	if sf, err := store.OpenStream(bookID, "chapters/"+chap1+".json"); err != nil {
		t.Fatal(err)
	} else if _, _, err := sf.Open(context.Background(), nil); !errors.Is(err, ErrStorageUnavailable) {
		t.Fatalf("closed main folder OpenStream: %v", err)
	}
}

func TestMoveAudioAcrossAllKindPairs(t *testing.T) {
	pairs := []struct {
		name     string
		fromKind string
		toKind   string
	}{
		{"s3_to_folder", "s3", "folder"},
		{"folder_to_folder", "folder", "folder"},
		{"folder_to_s3", "folder", "s3"},
		{"s3_to_s3", "s3", "s3"},
	}
	for _, tc := range pairs {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			makeDrv := func(kind, name string) storage.Driver {
				if kind == "folder" {
					return newFolderDriver(t, root, name)
				}
				return newFake()
			}
			mainDrv := makeDrv(tc.fromKind, "main")
			dstDrv := makeDrv(tc.toKind, "dst")
			key, _ := DeriveUploadKey(testSessionKey())
			signer, _ := NewHMACSigner("https://book.example.com", key)

			s, err := NewS3Store(mainDrv, 0, WithUploadSigner(signer), WithAudioStorage("dst", dstDrv, 0))
			if err != nil {
				t.Fatal(err)
			}
			s.started = time.Time{}

			p := withMD5(newPkg("Move Pair", "audio-content-one", "audio-content-two"))
			plan, err := s.Plan(bookID, p.files, false, "")
			if err != nil {
				t.Fatal(err)
			}
			if len(plan.Need) != len(p.files) {
				t.Fatalf("expected all files needed")
			}
			for _, f := range p.files {
				if tc.fromKind == "folder" {
					if err := s.PutBlob(context.Background(), "main", f.SHA256, bytes.NewReader(p.content[f.Path]), f.Size, ContentType(f.Path)); err != nil {
						t.Fatal(err)
					}
				} else {
					if err := mainDrv.Put(context.Background(), blobPrefix+f.SHA256, p.content[f.Path], ContentType(f.Path)); err != nil {
						t.Fatal(err)
					}
				}
			}
			if _, err := s.Commit(bookID, p.manifest, p.files, false, ""); err != nil {
				t.Fatal(err)
			}

			var reported MoveProgress
			if err := s.MoveAudio(context.Background(), bookID, "dst", func(mp MoveProgress) { reported = mp }); err != nil {
				t.Fatalf("MoveAudio %s: %v", tc.name, err)
			}
			if reported.FilesDone != reported.FilesTotal || reported.BytesDone != reported.BytesTotal {
				t.Fatalf("progress mismatch: %+v", reported)
			}
			info, err := s.Get(bookID)
			if err != nil || info.AudioStorage != "dst" {
				t.Fatalf("after move audioStorage=%q err=%v", info.AudioStorage, err)
			}
			// Audio is readable from dst.
			rc, err := s.Open(bookID, firstAudio)
			if err != nil {
				t.Fatal(err)
			}
			got, _ := io.ReadAll(rc)
			_ = rc.Close()
			if string(got) != "audio-content-one" {
				t.Fatalf("got %q", got)
			}
			// Verify MD5 matches on destination listing.
			objs, err := storage.ListAll(context.Background(), dstDrv, blobPrefix)
			if err != nil || len(objs) == 0 {
				t.Fatalf("dst list: len=%d err=%v", len(objs), err)
			}
			wantSum := md5.Sum(p.content[firstAudio])
			wantMD5 := hex.EncodeToString(wantSum[:])
			found := false
			for _, o := range objs {
				if o.Key == blobPrefix+sum(p.content[firstAudio]) {
					found = true
					if o.MD5 != wantMD5 {
						t.Fatalf("dst MD5=%q want=%q", o.MD5, wantMD5)
					}
				}
			}
			if !found {
				t.Fatalf("moved audio blob missing in dst")
			}
		})
	}
}

type freeSpaceDriver struct {
	*fakeAPI
	free int64
	err  error
}

func (f *freeSpaceDriver) Kind() string { return "folder" }

func (f *freeSpaceDriver) FreeBytes(context.Context) (int64, error) {
	if f.err != nil {
		return 0, f.err
	}
	return f.free, nil
}

func TestFreeSpaceCheckedBeforePublishAndMove(t *testing.T) {
	mainDrv := &freeSpaceDriver{fakeAPI: newFake(), free: 1000}
	dstDrv := &freeSpaceDriver{fakeAPI: newFake(), free: 5}
	key, _ := DeriveUploadKey(testSessionKey())
	signer, _ := NewHMACSigner("https://book.example.com", key)

	s, err := NewS3Store(mainDrv, 0, WithUploadSigner(signer), WithAudioStorage("dst", dstDrv, 0))
	if err != nil {
		t.Fatal(err)
	}
	s.started = time.Time{}

	p := withMD5(newPkg("Disk Check", "audio-one-1234", "audio-two-5678"))
	var totalBytes int64
	for _, f := range p.files {
		totalBytes += f.Size
	}

	// Publish refused when disk free < needed (even with limit == 0).
	mainDrv.free = totalBytes - 1
	if _, err := s.Plan(bookID, p.files, false, ""); !errors.Is(err, ErrStorageFull) {
		t.Fatalf("expected ErrStorageFull on tight disk, got %v", err)
	}

	// Publish succeeds when disk fits, and reserves space against a concurrent plan.
	mainDrv.free = totalBytes + 10
	if _, err := s.Plan(bookID, p.files, false, ""); err != nil {
		t.Fatalf("expected plan to fit: %v", err)
	}
	p2 := withMD5(newPkg("Disk Check Two", "other-audio-aa", "other-audio-bb"))
	if _, err := s.Plan("bbbbbbbbbbbb", p2.files, false, ""); !errors.Is(err, ErrStorageFull) {
		t.Fatalf("expected second concurrent plan to fail free space check, got %v", err)
	}

	// FreeBytes failure returns ErrStorageUnavailable.
	mainDrv.err = errors.New("statvfs failed")
	if _, err := s.Plan("cccccccccccc", p2.files, false, ""); !errors.Is(err, ErrStorageUnavailable) {
		t.Fatalf("expected ErrStorageUnavailable when FreeBytes fails, got %v", err)
	}
	mainDrv.err = nil

	// Upload and commit p, then verify MoveAudio checks destination free disk space.
	for _, f := range p.files {
		if err := mainDrv.Put(context.Background(), blobPrefix+f.SHA256, p.content[f.Path], ContentType(f.Path)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Commit(bookID, p.manifest, p.files, false, ""); err != nil {
		t.Fatal(err)
	}
	if err := s.MoveAudio(context.Background(), bookID, "dst", func(MoveProgress) {}); !errors.Is(err, ErrStorageFull) {
		t.Fatalf("expected ErrStorageFull moving to tight disk, got %v", err)
	}
	dstDrv.free = 1000
	if err := s.MoveAudio(context.Background(), bookID, "dst", func(MoveProgress) {}); err != nil {
		t.Fatalf("expected move to succeed with enough free space: %v", err)
	}
}
