package library

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// publishAsStudio publishes p again as Studio does: it uploads what the plan asks for and nothing else.
func publishAsStudio(t *testing.T, m *movable, p pkg) (sent []string) {
	t.Helper()
	plan, err := m.s.Plan(bookID, p.files, true, "")
	if err != nil {
		t.Fatal(err)
	}
	m.upload(t, p, plan, m.main)
	if _, err := m.s.Commit(bookID, p.manifest, p.files, true, ""); err != nil {
		t.Fatal(err)
	}
	return plan.Need
}

func TestPublishingAgainRepairsALostFile(t *testing.T) {
	m, p := onMain(t)
	delete(m.main.objs, blobPrefix+sum(p.content[firstAudio]))
	err := m.move("nas")
	if code, storage := Refusal(err); !errors.Is(err, ErrFileLost) || code != "file_lost" || storage != "Cloud" || errors.Is(err, ErrStorageUnavailable) {
		t.Fatal(code, storage, err)
	}
	publishAsStudio(t, m, p)
	m.mustMove(t, "nas")
}

// A damaged file of the right size is not asked for again, so publishing fails until the Book is deleted.
func TestADamagedFileNeedsDeletingBeforePublishing(t *testing.T) {
	for name, damage := range map[string]func([]byte) []byte{
		"same size": func(b []byte) []byte { return []byte(strings.Repeat("x", len(b))) },
		"shorter":   func(b []byte) []byte { return b[:len(b)-1] },
		"longer":    func(b []byte) []byte { return append([]byte("x"), b...) },
	} {
		t.Run(name, func(t *testing.T) {
			m, p := onMain(t)
			key := blobPrefix + sum(p.content[firstAudio])
			m.main.objs[key] = damage(p.content[firstAudio])
			err := m.move("nas")
			if code, storage := Refusal(err); !errors.Is(err, ErrFileDamaged) || code != "file_damaged" || storage != "Cloud" {
				t.Fatal(code, storage, err)
			}
			if name != "same size" {
				return
			}
			plan, err := m.s.Plan(bookID, p.files, true, "")
			if err != nil || len(plan.Need) != 0 {
				t.Fatal("publishing again sends", plan.Need, err)
			}
			if _, err := m.s.Commit(bookID, p.manifest, p.files, true, ""); !errors.Is(err, ErrConflict) {
				t.Fatal(err)
			}
			// The plan of that attempt keeps its files until it expires.
			m.now = m.now.Add(planTTL)
			if err := m.s.Delete(bookID); err != nil {
				t.Fatal(err)
			}
			clean(t, m.s)
			publishAsStudio(t, m, p)
			m.mustMove(t, "nas")
		})
	}
}

// An answer about the Storage, such as a wrong key or clock, says nothing about the file.
func TestARefusedUploadIsAboutTheStorage(t *testing.T) {
	m, _ := onMain(t)
	m.s.upload = func(_ context.Context, _ Upload, body io.Reader, _ int64) error {
		_, _ = io.ReadAll(body)
		return &UploadStatusError{Code: 403, Body: "RequestTimeTooSkewed"}
	}
	if err := m.move("nas"); !errors.Is(err, ErrStorageUnavailable) || errors.Is(err, ErrFileDamaged) || !strings.Contains(err.Error(), "nas") {
		t.Fatal(err)
	}
}

// hangs is a Storage that answers nothing about its Library id until the caller gives up.
type hangs struct {
	objectAPI
	asked atomic.Int32
}

func (h *hangs) Get(ctx context.Context, _ string) (io.ReadCloser, error) {
	h.asked.Add(1)
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestQueueMovesAsksEachStorageOnceAndNotForLong(t *testing.T) {
	m, _ := onMain(t)
	nas, other := &hangs{objectAPI: m.nas}, &hangs{objectAPI: m.other}
	m.s.audio["nas"].api, m.s.audio["other"].api = nas, other
	if m.s.checkTimeout != stateTimeout {
		t.Fatal(m.s.checkTimeout)
	}
	m.s.checkTimeout = 50 * time.Millisecond
	var queuedBooks []string
	errs := m.s.QueueMoves(context.Background(), []string{bookID, "0123456789ab", bookID, bookID}, "nas", func(id string, _ MoveBook) error {
		queuedBooks = append(queuedBooks, id)
		return nil
	})
	if len(queuedBooks) != 3 || !errors.Is(errs[1], ErrNotFound) || errs[0] != nil || errs[3] != nil || nas.asked.Load() != 1 || other.asked.Load() != 0 {
		t.Fatal(queuedBooks, errs, nas.asked.Load(), other.asked.Load())
	}
}
