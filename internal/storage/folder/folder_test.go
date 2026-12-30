package folder

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/safari3308/audiobook/internal/storage"
	"github.com/safari3308/audiobook/internal/storage/drivertest"
)

func TestDriverCompliance(t *testing.T) {
	drivertest.Run(t, func(t *testing.T) storage.Driver {
		root := t.TempDir()
		d, err := newDriver(storage.Config{"folder": "main"}, storage.Env{StorageRoot: root}, 2)
		if err != nil {
			t.Fatalf("newDriver: %v", err)
		}
		t.Cleanup(func() { _ = d.Close() })
		return d
	})
}

func TestRegisteredKindAndValidation(t *testing.T) {
	k, ok := storage.Lookup(KindID)
	if !ok {
		t.Fatalf("kind %q not registered", KindID)
	}
	if k.HasSecrets() {
		t.Fatalf("folder kind must not declare secrets")
	}
	if f, ok := k.Field("folder"); !ok || !f.Required || f.Secret {
		t.Fatalf("unexpected folder field: %+v, %v", f, ok)
	}

	root := t.TempDir()
	d, err := storage.Open(KindID, storage.Config{"folder": "books-1"}, storage.Env{StorageRoot: root})
	if err != nil {
		t.Fatalf("storage.Open(folder): %v", err)
	}
	t.Cleanup(func() { _ = d.(*Driver).Close() })

	if _, err := os.Stat(filepath.Join(root, "books-1")); err != nil {
		t.Fatalf("expected folder to be created: %v", err)
	}

	for _, name := range []string{"main", "nas-1", "my_audio", "Archive2"} {
		if !ValidName(name) {
			t.Errorf("ValidName(%q) = false, want true", name)
		}
	}
	for _, bad := range []string{"", ".", "..", ".hidden", "a/b", "/abs", `a\b`, "a\nb", "a\x00b", "a\x7fb"} {
		if ValidName(bad) {
			t.Errorf("ValidName(%q) = true, want false", bad)
		}
		if _, err := New(storage.Config{"folder": bad}, storage.Env{StorageRoot: root}); err == nil {
			t.Errorf("New(%q) expected error", bad)
		}
	}

	if _, err := New(storage.Config{"folder": "main"}, storage.Env{}); err == nil {
		t.Fatalf("expected error when StorageRoot is empty")
	}
}

func TestSymlinkConfinement(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	outside := t.TempDir()
	secretPath := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(secretPath, []byte("top-secret"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Folder itself is a symlink pointing outside StorageRoot.
	linkFolder := filepath.Join(root, "linked")
	if err := os.Symlink(outside, linkFolder); err != nil {
		t.Fatal(err)
	}
	if _, err := New(storage.Config{"folder": "linked"}, storage.Env{StorageRoot: root}); !errors.Is(err, storage.ErrAccessDenied) {
		t.Fatalf("symlink folder err = %v, want ErrAccessDenied", err)
	}

	// Folder target is a regular file.
	fileFolder := filepath.Join(root, "notadir")
	if err := os.WriteFile(fileFolder, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := New(storage.Config{"folder": "notadir"}, storage.Env{StorageRoot: root}); err == nil {
		t.Fatalf("expected error when target is a file")
	}

	// Symlink inside the folder pointing outside must be refused.
	d, err := New(storage.Config{"folder": "safe"}, storage.Env{StorageRoot: root})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })

	escapeLink := filepath.Join(root, "safe", "escape.txt")
	if err := os.Symlink(secretPath, escapeLink); err != nil {
		t.Fatal(err)
	}
	if rc, _, err := d.Open(ctx, "escape.txt", nil); !errors.Is(err, storage.ErrAccessDenied) {
		if rc != nil {
			_ = rc.Close()
		}
		t.Fatalf("Open escape symlink err = %v, want ErrAccessDenied", err)
	}
	if err := d.List(ctx, "", func([]storage.Object) error { return nil }); !errors.Is(err, storage.ErrAccessDenied) {
		t.Fatalf("List escape symlink err = %v, want ErrAccessDenied", err)
	}
	// Secret file outside must remain untouched.
	got, err := os.ReadFile(secretPath)
	if err != nil || string(got) != "top-secret" {
		t.Fatalf("outside file altered: got=%q err=%v", got, err)
	}
}

func TestMD5SidecarAndFallbacks(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	d, err := New(storage.Config{"folder": "main"}, storage.Env{StorageRoot: root})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })

	payload := []byte("hello audio")
	sum := md5.Sum(payload)
	wantMD5 := hex.EncodeToString(sum[:])

	if err := d.Put(ctx, "blobs/one", payload, "audio/mp4"); err != nil {
		t.Fatal(err)
	}
	sidecarPath := filepath.Join(root, "main", "blobs", "one.md5")
	sidecar, err := os.ReadFile(sidecarPath)
	if err != nil {
		t.Fatalf("expected sidecar file: %v", err)
	}
	if got := strings.TrimSpace(string(sidecar)); got != fmt.Sprintf("%d %s", len(payload), wantMD5) {
		t.Fatalf("sidecar = %q, want %q", got, fmt.Sprintf("%d %s", len(payload), wantMD5))
	}

	// Prove List trusts a valid matching-size sidecar without reading the data file.
	sentinelMD5 := strings.Repeat("a", 32)
	if err := os.WriteFile(sidecarPath, []byte(fmt.Sprintf("%d %s\n", len(payload), sentinelMD5)), 0o600); err != nil {
		t.Fatal(err)
	}
	objs, err := storage.ListAll(ctx, d, "blobs/")
	if err != nil {
		t.Fatal(err)
	}
	if len(objs) != 1 || objs[0].MD5 != sentinelMD5 {
		t.Fatalf("expected List to use sidecar MD5 %s, got %+v", sentinelMD5, objs)
	}

	// Leftover temp files and temp directories must be skipped by List.
	if err := os.WriteFile(filepath.Join(root, "main", "blobs", ".tmp-stale.data"), []byte("tmp"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "main", "blobs", ".tmp-dir"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "main", "blobs", ".tmp-dir", "x"), []byte("tmp"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Missing or invalid sidecar falls back to computing MD5 from the data file.
	for _, content := range []string{"", "bad", "999 " + sentinelMD5, fmt.Sprintf("%d %s", len(payload), strings.Repeat("Z", 32))} {
		if content == "" {
			_ = os.Remove(sidecarPath)
		} else {
			_ = os.WriteFile(sidecarPath, []byte(content), 0o600)
		}
		objs, err := storage.ListAll(ctx, d, "blobs/")
		if err != nil {
			t.Fatalf("ListAll fallback (%q): %v", content, err)
		}
		if len(objs) != 1 || objs[0].MD5 != wantMD5 {
			t.Fatalf("fallback (%q) got %+v, want md5 %s", content, objs, wantMD5)
		}
	}

	// Open also falls back to computing MD5 when sidecar is missing.
	rc, obj, err := d.Open(ctx, "blobs/one", nil)
	if err != nil {
		t.Fatalf("Open fallback: %v", err)
	}
	_ = rc.Close()
	if obj.MD5 != wantMD5 {
		t.Fatalf("Open fallback md5 = %q, want %q", obj.MD5, wantMD5)
	}

	// Deleting removes data, sidecar, and empty parent directory.
	if err := os.Remove(filepath.Join(root, "main", "blobs", ".tmp-stale.data")); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(root, "main", "blobs", ".tmp-dir")); err != nil {
		t.Fatal(err)
	}
	if err := d.Delete(ctx, "blobs/one"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "main", "blobs")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected empty blobs dir to be pruned, got err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "main")); err != nil {
		t.Fatalf("storage root folder itself must remain: %v", err)
	}
}

func TestFreeSpaceAndErrors(t *testing.T) {
	root := t.TempDir()
	d, err := New(storage.Config{"folder": "main"}, storage.Env{StorageRoot: root})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })

	free, err := d.FreeBytes(context.Background())
	if err != nil || free <= 0 {
		t.Fatalf("FreeBytes = (%d, %v), want > 0, nil", free, err)
	}

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := d.FreeBytes(canceled); !errors.Is(err, context.Canceled) {
		t.Fatalf("FreeBytes canceled err = %v, want context.Canceled", err)
	}
	if err := d.Check(canceled); err == nil {
		t.Fatalf("Check canceled expected error")
	} else {
		var ce *storage.CheckError
		if !errors.As(err, &ce) || ce.Step != storage.CheckStepConnect {
			t.Fatalf("unexpected Check canceled error: %v", err)
		}
	}
	if err := d.Put(canceled, "a", []byte("x"), ""); !errors.Is(err, context.Canceled) {
		t.Fatalf("Put canceled err = %v", err)
	}
	if err := d.Delete(canceled, "a"); !errors.Is(err, context.Canceled) {
		t.Fatalf("Delete canceled err = %v", err)
	}
	if _, _, err := d.Open(canceled, "a", nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("Open canceled err = %v", err)
	}
}

type failReader struct{ err error }

func (f failReader) Read([]byte) (int, error) { return 0, f.err }

func TestPutStreamErrorsAndDirectoryOpen(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	d, err := New(storage.Config{"folder": "main"}, storage.Env{StorageRoot: root})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })

	payload := []byte("hello")
	sum := sha256.Sum256(payload)
	shaHex := hex.EncodeToString(sum[:])

	if _, err := d.PutStream(ctx, "blobs/err", failReader{err: errors.New("boom")}, int64(len(payload)), shaHex, ""); !errors.Is(err, storage.ErrUnavailable) {
		t.Fatalf("PutStream reader error = %v, want ErrUnavailable", err)
	}
	if _, err := d.PutStream(ctx, "blobs/empty-bad", bytes.NewReader(nil), 0, shaHex, ""); !errors.Is(err, storage.ErrRefusedContent) {
		t.Fatalf("PutStream empty bad sha = %v, want ErrRefusedContent", err)
	}
	if _, err := d.PutStream(ctx, "blobs/empty-extra", bytes.NewReader([]byte("x")), 0, emptySHA256Hex, ""); !errors.Is(err, storage.ErrRefusedContent) {
		t.Fatalf("PutStream empty extra = %v, want ErrRefusedContent", err)
	}
	if _, err := d.PutStream(ctx, "blobs/empty-err", failReader{err: errors.New("boom")}, 0, emptySHA256Hex, ""); !errors.Is(err, storage.ErrUnavailable) {
		t.Fatalf("PutStream empty err = %v, want ErrUnavailable", err)
	}

	// Opening a directory key returns ErrNotFound.
	if err := d.Put(ctx, "books/b1/book.json", []byte(`{}`), "application/json"); err != nil {
		t.Fatal(err)
	}
	if rc, _, err := d.Open(ctx, "books/b1", nil); !errors.Is(err, storage.ErrNotFound) {
		if rc != nil {
			_ = rc.Close()
		}
		t.Fatalf("Open directory err = %v, want ErrNotFound", err)
	}

	// Partial-segment prefix lists only matching keys.
	if err := d.Put(ctx, "books/b1/other.json", []byte(`{}`), "application/json"); err != nil {
		t.Fatal(err)
	}
	objs, err := storage.ListAll(ctx, d, "books/b1/book")
	if err != nil {
		t.Fatal(err)
	}
	if len(objs) != 1 || objs[0].Key != "books/b1/book.json" {
		t.Fatalf("partial prefix got %+v", objs)
	}

	// No temp files left behind anywhere.
	entries, err := os.ReadDir(filepath.Join(root, "main", "blobs"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), tmpPrefix) {
			t.Fatalf("leftover temp file: %s", e.Name())
		}
	}
}
