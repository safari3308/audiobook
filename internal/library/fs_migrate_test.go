package library

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/safari3308/audiobook/internal/storage"
	"github.com/safari3308/audiobook/internal/storage/folder"
)

func seedLegacyFS(t *testing.T, libDir string) (p1, p2 pkg) {
	t.Helper()
	s, err := NewStore(libDir)
	if err != nil {
		t.Fatal(err)
	}
	p1 = newPkg("Book One", "shared-audio-data", "unique-audio-one")
	publish(t, s, p1, false)

	// Second Book shares one audio blob with Book One.
	id2 := "bbbbbbbbbbbb"
	p2 = pkg{
		content: map[string][]byte{},
	}
	m2 := Manifest{ID: id2, Title: "Book Two", Author: "Author", Language: "en", Voice: "v"}
	ch := ChapterRef{ID: chap1, Title: "Ch 1", DurationSeconds: 1, Parts: []PartRef{{
		Index: 1, Audio: "audio/" + chap1 + "-01.m4a", Timing: "timing/" + chap1 + "-01.json", DurationSeconds: 1,
	}}}
	m2.Chapters = []ChapterRef{ch}
	add := func(p string, b []byte) {
		p2.content[p] = b
		p2.files = append(p2.files, File{Path: p, Size: int64(len(b)), SHA256: sum(b)})
	}
	add("chapters/"+chap1+".json", []byte(`{"id":"two"}`))
	add("audio/"+chap1+"-01.m4a", []byte("shared-audio-data"))
	add("timing/"+chap1+"-01.json", []byte(`[]`))
	p2.manifest = m2
	for _, f := range p2.files {
		if err := s.Put(id2, f.Path, f.SHA256, bytesReader(p2.content[f.Path])); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Commit(id2, p2.manifest, p2.files, false, ""); err != nil {
		t.Fatal(err)
	}

	// Add legacy leftover dirs (.old- for an ID that already has a live folder).
	for _, name := range []string{".staging/leftover", ".new-123456789abc", ".old-" + p1.manifest.ID, ".del-123456789abc"} {
		if err := os.MkdirAll(filepath.Join(libDir, name), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return p1, p2
}

func verifyMigratedLibrary(t *testing.T, storageRoot string, p1, p2 pkg) {
	t.Helper()
	drv, err := folder.New(storage.Config{"folder": "main"}, storage.Env{StorageRoot: storageRoot})
	if err != nil {
		t.Fatal(err)
	}
	defer drv.Close()
	lib, err := NewS3Store(drv, 0)
	if err != nil {
		t.Fatal(err)
	}
	books, err := lib.List()
	if err != nil || len(books) != 2 {
		t.Fatalf("expected 2 books, got %d err=%v", len(books), err)
	}
	for _, p := range []pkg{p1, p2} {
		id := p.manifest.ID
		info, err := lib.Get(id)
		if err != nil {
			t.Fatalf("get %s: %v", id, err)
		}
		for _, f := range info.Files {
			if f.MD5 == "" {
				t.Fatalf("book %s file %s missing MD5 after migration", id, f.Path)
			}
			rc, err := lib.Open(id, f.Path)
			if err != nil {
				t.Fatalf("open %s/%s: %v", id, f.Path, err)
			}
			got, _ := io.ReadAll(rc)
			_ = rc.Close()
			if string(got) != string(p.content[f.Path]) {
				t.Fatalf("content mismatch %s/%s", id, f.Path)
			}
		}
	}
}

func TestMigrateFSLayoutHardLinksAndIdempotent(t *testing.T) {
	dataDir := t.TempDir()
	libDir := filepath.Join(dataDir, "library")
	storageRoot := filepath.Join(dataDir, "storage")
	p1, p2 := seedLegacyFS(t, libDir)

	srcStat, err := os.Stat(filepath.Join(libDir, p1.manifest.ID, firstAudio))
	if err != nil {
		t.Fatal(err)
	}

	var linkedSameInode bool
	res, err := MigrateFSLayout(libDir, storageRoot, "main", WithFSMigrateHook(func(step, id, name string) error {
		if step == "after_blob" && id == p1.manifest.ID && name == firstAudio {
			blobPath := filepath.Join(storageRoot, "main", "blobs", sum(p1.content[firstAudio]))
			dstStat, err := os.Stat(blobPath)
			if err != nil {
				return err
			}
			linkedSameInode = os.SameFile(srcStat, dstStat)
		}
		return nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	if !linkedSameInode {
		t.Fatal("expected blob to be hard-linked (same inode) so space is not doubled")
	}
	if res.Books != 2 || res.Removed < 5 {
		t.Fatalf("unexpected result: %+v", res)
	}
	if _, err := os.Stat(libDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected empty legacy library dir to be removed, err=%v", err)
	}
	verifyMigratedLibrary(t, storageRoot, p1, p2)

	// Second run is a no-op.
	res, err = MigrateFSLayout(libDir, storageRoot, "main")
	if err != nil || res.Books != 0 || res.Removed != 0 {
		t.Fatalf("second run: %+v err=%v", res, err)
	}
}

func TestMigrateFSLayoutFallbacks(t *testing.T) {
	t.Run("rename_fallback", func(t *testing.T) {
		dataDir := t.TempDir()
		libDir := filepath.Join(dataDir, "library")
		storageRoot := filepath.Join(dataDir, "storage")
		p1, p2 := seedLegacyFS(t, libDir)

		res, err := MigrateFSLayout(libDir, storageRoot, "main", WithFSLink(func(string, string) error {
			return syscall.EPERM
		}))
		if err != nil || res.Books != 2 {
			t.Fatalf("%+v %v", res, err)
		}
		verifyMigratedLibrary(t, storageRoot, p1, p2)
	})

	t.Run("exdev_copy_fallback", func(t *testing.T) {
		dataDir := t.TempDir()
		libDir := filepath.Join(dataDir, "library")
		storageRoot := filepath.Join(dataDir, "storage")
		p1, p2 := seedLegacyFS(t, libDir)

		res, err := MigrateFSLayout(libDir, storageRoot, "main",
			WithFSLink(func(string, string) error { return syscall.EXDEV }),
			WithFSRename(func(string, string) error { return syscall.EXDEV }),
		)
		if err != nil || res.Books != 2 {
			t.Fatalf("%+v %v", res, err)
		}
		verifyMigratedLibrary(t, storageRoot, p1, p2)
	})
}

func TestMigrateFSLayoutStopAndResumeAtEveryStep(t *testing.T) {
	for _, mode := range []string{"hardlink", "rename"} {
		t.Run(mode, func(t *testing.T) {
			// First discover total step count.
			probeDir := t.TempDir()
			probeLib := filepath.Join(probeDir, "library")
			probeRoot := filepath.Join(probeDir, "storage")
			seedLegacyFS(t, probeLib)
			var steps []string
			opts := []FSMigrateOption{WithFSMigrateHook(func(step, id, name string) error {
				steps = append(steps, step+":"+id+":"+name)
				return nil
			})}
			if mode == "rename" {
				opts = append(opts, WithFSLink(func(string, string) error { return syscall.EPERM }))
			}
			if _, err := MigrateFSLayout(probeLib, probeRoot, "main", opts...); err != nil {
				t.Fatal(err)
			}
			if len(steps) < 10 {
				t.Fatalf("expected many step boundaries, got %d", len(steps))
			}

			stopErr := errors.New("simulated crash")
			for stopAt := range steps {
				dataDir := t.TempDir()
				libDir := filepath.Join(dataDir, "library")
				storageRoot := filepath.Join(dataDir, "storage")
				p1, p2 := seedLegacyFS(t, libDir)

				seen := 0
				stopOpts := []FSMigrateOption{WithFSMigrateHook(func(string, string, string) error {
					if seen == stopAt {
						return stopErr
					}
					seen++
					return nil
				})}
				if mode == "rename" {
					stopOpts = append(stopOpts, WithFSLink(func(string, string) error { return syscall.EPERM }))
				}
				_, err := MigrateFSLayout(libDir, storageRoot, "main", stopOpts...)
				if !errors.Is(err, stopErr) {
					t.Fatalf("step %d (%s): expected stopErr, got %v", stopAt, steps[stopAt], err)
				}

				// Before removal starts, every legacy Book folder must still exist.
				if !hasPrefix(steps[stopAt], "before_remove:") && !hasPrefix(steps[stopAt], "after_remove:") {
					for _, id := range []string{p1.manifest.ID, p2.manifest.ID} {
						if _, statErr := os.Stat(filepath.Join(libDir, id)); statErr != nil {
							t.Fatalf("step %d (%s): legacy book %s removed too early", stopAt, steps[stopAt], id)
						}
					}
				}

				// Resume cleanly.
				var resumeOpts []FSMigrateOption
				if mode == "rename" {
					resumeOpts = append(resumeOpts, WithFSLink(func(string, string) error { return syscall.EPERM }))
				}
				if _, err := MigrateFSLayout(libDir, storageRoot, "main", resumeOpts...); err != nil {
					t.Fatalf("resume after step %d (%s): %v", stopAt, steps[stopAt], err)
				}
				if _, err := os.Stat(libDir); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("resume after step %d (%s): legacy dir still exists", stopAt, steps[stopAt])
				}
				verifyMigratedLibrary(t, storageRoot, p1, p2)
			}
		})
	}
}

func TestMigrateFSLayoutSafetyChecks(t *testing.T) {
	// Invalid folder name.
	if _, err := MigrateFSLayout(t.TempDir(), t.TempDir(), "../escape"); err == nil {
		t.Fatal("expected error for invalid folder name")
	}
	// Symlink legacy library refused.
	target := t.TempDir()
	link := filepath.Join(t.TempDir(), "library")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if _, err := MigrateFSLayout(link, t.TempDir(), "main"); err == nil {
		t.Fatal("expected error for symlink legacy library")
	}
	// Damaged Book leaves all old folders intact.
	dataDir := t.TempDir()
	libDir := filepath.Join(dataDir, "library")
	storageRoot := filepath.Join(dataDir, "storage")
	p1, p2 := seedLegacyFS(t, libDir)
	if err := os.WriteFile(filepath.Join(libDir, p2.manifest.ID, filesName), []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := MigrateFSLayout(libDir, storageRoot, "main"); err == nil {
		t.Fatal("expected error for damaged legacy book")
	}
	if _, err := os.Stat(filepath.Join(libDir, p1.manifest.ID)); err != nil {
		t.Fatal("old folder of healthy book must remain when another book fails")
	}
	if _, err := os.Stat(filepath.Join(libDir, p2.manifest.ID)); err != nil {
		t.Fatal("old folder of broken book must remain")
	}
	// HasLegacyFSBooks checks.
	has, err := HasLegacyFSBooks(context.Background(), libDir)
	if err != nil || !has {
		t.Fatalf("has=%v err=%v", has, err)
	}
	has, err = HasLegacyFSBooks(context.Background(), filepath.Join(t.TempDir(), "missing"))
	if err != nil || has {
		t.Fatalf("missing: has=%v err=%v", has, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := HasLegacyFSBooks(ctx, libDir); err == nil {
		t.Fatal("expected context error")
	}
}

func TestMigrateFSLayoutRecoversInterruptedOldSwap(t *testing.T) {
	dataDir := t.TempDir()
	libDir := filepath.Join(dataDir, "library")
	storageRoot := filepath.Join(dataDir, "storage")
	p1, p2 := seedLegacyFS(t, libDir)

	// Simulate crash in Store.Commit after renaming <id> -> .old-<id> and before renaming .new-<id> -> <id>.
	_ = os.RemoveAll(filepath.Join(libDir, ".old-"+p1.manifest.ID))
	if err := os.Rename(filepath.Join(libDir, p1.manifest.ID), filepath.Join(libDir, ".old-"+p1.manifest.ID)); err != nil {
		t.Fatal(err)
	}
	// Also keep an obsolete .old-<p2.ID> alongside the live <p2.ID>, which must be removed as a leftover.
	if err := os.MkdirAll(filepath.Join(libDir, ".old-"+p2.manifest.ID), 0o700); err != nil {
		t.Fatal(err)
	}

	res, err := MigrateFSLayout(libDir, storageRoot, "main")
	if err != nil {
		t.Fatal(err)
	}
	if res.Books != 2 {
		t.Fatalf("expected 2 books migrated (including recovered .old-<id>), got %+v", res)
	}
	if _, err := os.Stat(libDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected legacy library dir removed, err=%v", err)
	}
	verifyMigratedLibrary(t, storageRoot, p1, p2)
}

func hasPrefix(s, p string) bool {
	return len(s) >= len(p) && s[:len(p)] == p
}

func bytesReader(b []byte) io.Reader {
	return &sliceReader{b: b}
}

type sliceReader struct {
	b []byte
	i int
}

func (r *sliceReader) Read(p []byte) (int, error) {
	if r.i >= len(r.b) {
		return 0, io.EOF
	}
	n := copy(p, r.b[r.i:])
	r.i += n
	return n, nil
}
