package library

import (
	"context"
	"slices"
	"testing"
)

func TestAdminBooksSayWhatAnUnpublishFrees(t *testing.T) {
	two, p := publishedNow(t)
	two.label = "cloud"
	two.restart(t)
	audio, rest := sizes(p)
	books, err := two.s.AdminBooks()
	if err != nil || len(books) != 1 {
		t.Fatal(books, err)
	}
	b := books[0]
	if b.ID != bookID || b.AudioBytes != audio || b.AudioStorage != "nas" || !b.Configured ||
		!slices.Equal(b.Frees, []Freed{{"cloud", rest}, {"nas", audio}}) {
		t.Fatalf("%+v", b)
	}
	// What another Book has too is not freed.
	other := withMD5(newPkg("Other", "a1", "o2"))
	other.manifest.ID = otherID
	plan, err := two.s.Plan(otherID, other.files, false, "nas")
	if err != nil {
		t.Fatal(err)
	}
	two.upload(t, other, plan, two.nas)
	if _, err := two.s.Commit(otherID, other.manifest, other.files, false, "nas"); err != nil {
		t.Fatal(err)
	}
	books, _ = two.s.AdminBooks()
	if len(books) != 2 || books[0].ID != otherID {
		t.Fatalf("%+v", books)
	}
	for _, f := range books[1].Frees {
		if f.Storage == "nas" && f.Bytes != int64(len("a2")) {
			t.Fatalf("%+v", books[1].Frees)
		}
	}
}

func TestAdminStoragesShowWhatIsStillToBeFreed(t *testing.T) {
	two, p := publishedNow(t)
	audio, _ := sizes(p)
	two.nas.off = true
	unpublish(t, two.s)
	_ = two.s.GC(context.Background())
	got := two.s.AdminStorages(context.Background())
	if len(got) != 2 || !got[0].Main || !got[0].Configured || !got[0].Counted || got[0].FreeingBytes != 0 ||
		got[1].Name != "nas" || got[1].Reachable || got[1].FreeingBytes != audio {
		t.Fatalf("%+v", got)
	}
	// Without its settings the Storage is still named, as is the Audio Storage of a Book.
	s, err := NewS3Store(two.main, 0)
	if err != nil {
		t.Fatal(err)
	}
	got = s.AdminStorages(context.Background())
	if len(got) != 2 || got[1].Name != "nas" || got[1].Configured || got[1].FreeingBytes != audio {
		t.Fatalf("%+v", got)
	}
}

func TestAdminOfAnUnconfiguredBook(t *testing.T) {
	two, _ := publishedNow(t)
	s, err := NewS3Store(two.main, 0)
	if err != nil {
		t.Fatal(err)
	}
	books, _ := s.AdminBooks()
	storages := s.AdminStorages(context.Background())
	if books[0].Configured || books[0].AudioStorage != "nas" || len(storages) != 2 || storages[1].Configured {
		t.Fatalf("%+v %+v", books, storages)
	}
}

func TestAdminOfTheFilesystem(t *testing.T) {
	s := newStore(t)
	p := newPkg("T", "a1", "a2")
	publish(t, s, p, false)
	audio, rest := sizes(p)
	books, err := s.AdminBooks()
	if err != nil || len(books) != 1 || books[0].AudioBytes != audio || books[0].AudioStorage != mainStorage ||
		!slices.Equal(books[0].Frees, []Freed{{mainStorage, audio + rest}}) {
		t.Fatalf("%+v, %v", books, err)
	}
	got := s.AdminStorages(context.Background())
	if len(got) != 1 || got[0].Counted || !got[0].Configured {
		t.Fatalf("%+v", got)
	}
}
