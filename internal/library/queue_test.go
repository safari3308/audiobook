package library

import (
	"context"
	"errors"
	"testing"
)

type queued map[string]string

func (q queued) Moving() map[string]string { return q }

// The files a queued move finds at its destination stay, however old they are.
func TestCleanupKeepsTheFilesOfAQueuedMoveAtItsDestination(t *testing.T) {
	m, p := onMain(t)
	m.mustMove(t, "nas")
	m.now = m.now.Add(retireAfter)
	clean(t, m.s)
	// Copies of a move that did not finish, older than any publish.
	for _, path := range []string{firstAudio} {
		key := blobPrefix + sum(p.content[path])
		m.other.objs[key], m.other.modified[key] = p.content[path], m.now.Add(-2*gcGrace)
	}
	if err := writeLibraryID(m.s.audio["other"], m.s.libraryID); err != nil {
		t.Fatal(err)
	}
	moves := queued{bookID: "other", "0123456789ab": "gone", "ffffffffffff": "main"}
	m.s.SetMoves(moves)
	clean(t, m.s)
	if _, ok := m.other.objs[blobPrefix+sum(p.content[firstAudio])]; !ok {
		t.Fatal("deleted")
	}
	delete(moves, bookID)
	clean(t, m.s)
	if _, ok := m.other.objs[blobPrefix+sum(p.content[firstAudio])]; ok {
		t.Fatal("kept")
	}
}

func TestQueueMove(t *testing.T) {
	m, p := onMain(t)
	ctx := context.Background()
	var got MoveBook
	accept := func(b MoveBook) error { got = b; return nil }
	if err := m.s.QueueMove(ctx, bookID, "nas", accept); err != nil {
		t.Fatal(err)
	}
	var audio int64
	for _, f := range audioFiles(p.files) {
		audio += f.Size
	}
	if got != (MoveBook{Title: "T", From: "main", Files: 2, Bytes: audio}) {
		t.Fatalf("%+v", got)
	}
	for name, want := range map[string]error{"gone": ErrStorageRefused, "main": ErrConflict} {
		if err := m.s.QueueMove(ctx, bookID, name, accept); !errors.Is(err, want) {
			t.Fatal(name, err)
		}
	}
	m.nas.objs[libraryKey] = []byte(`{"id":"another","storage":"nas"}`)
	if err := m.s.QueueMove(ctx, bookID, "nas", accept); !errors.Is(err, ErrStorageRefused) {
		t.Fatal(err)
	}
	m.nas.off = true
	if err := m.s.QueueMove(ctx, bookID, "nas", accept); err != nil {
		t.Fatal("a Storage that is off is waited for:", err)
	}
	if _, err := m.s.Plan(bookID, p.files, true, ""); err != nil {
		t.Fatal(err)
	}
	if err := m.s.QueueMove(ctx, bookID, "other", accept); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if err := m.s.QueueMove(ctx, "0123456789ab", "nas", accept); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestRefusal(t *testing.T) {
	m, _ := onMain(t)
	for name, c := range map[string]struct {
		err           error
		code, storage string
	}{
		"full":         {&StorageError{Storage: "nas", kind: ErrStorageFull}, "storage_full", "nas"},
		"deleting":     {&StorageError{Storage: "nas", kind: ErrStillDeleting}, "storage_deleting", "nas"},
		"foreign":      {foreign(m.s.audio["nas"]), "storage_foreign", "nas"},
		"unavailable":  {storageError("nas", "is unavailable"), "storage_unavailable", "nas"},
		"published":    {ErrBeingPublished, "being_published", ""},
		"there":        {ErrAlreadyThere, "already_there", ""},
		"moving":       {ErrAudioMoving, "audio_moving", ""},
		"gone":         {ErrNotFound, "not_published", ""},
		"anything":     {errors.New("boom"), "", ""},
		"unconfigured": {func() error { _, err := m.s.bucketNamed("gone"); return err }(), "storage_unconfigured", "gone"},
	} {
		if code, storage := Refusal(c.err); code != c.code || storage != c.storage {
			t.Errorf("%s: %q %q", name, code, storage)
		}
	}
}
