package library

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

// movable is a Library of the Main Storage and two further ones whose moves write into the fakes, with a clock
// that only the test advances.
type movable struct {
	twoStorages
	other *nasAPI
	now   time.Time
	// sent lists the hosts and keys of the files a move uploaded.
	mu   sync.Mutex
	sent []string
	// before stands before each upload and can fail it or change what arrives.
	before func(host, key string, body []byte) ([]byte, error)
}

func newMovable(t *testing.T) *movable {
	t.Helper()
	m := &movable{now: time.Now()}
	m.main = &nasAPI{fakeAPI: newFake(), signsAs: "bucket.test"}
	m.nas = &nasAPI{fakeAPI: newFake(), signsAs: "nas.test"}
	m.other = &nasAPI{fakeAPI: newFake(), signsAs: "other.test"}
	m.reopen(t)
	return m
}

// reopen is restart, with both further Storages and the clock of the test.
func (m *movable) reopen(t *testing.T) {
	t.Helper()
	s, err := NewS3Store(m.main, 0, WithAudioStorage("nas", m.nas, m.nasLimit), WithAudioStorage("other", m.other, 0),
		WithMainStorage("Cloud", m.mainLimit), func(s *S3Store) { s.now = func() time.Time { return m.now } })
	if err != nil {
		t.Fatal(err)
	}
	s.started = time.Time{}
	s.upload = m.put
	m.s = s
}

func (m *movable) api(host string) *nasAPI {
	return map[string]*nasAPI{"bucket.test": m.main, "nas.test": m.nas, "other.test": m.other}[host]
}

func (m *movable) put(ctx context.Context, up Upload, body io.Reader, size int64) error {
	u, err := url.Parse(up.URL)
	if err != nil {
		return err
	}
	data, err := io.ReadAll(body)
	if err != nil {
		return err
	}
	if up.Headers["x-amz-checksum-sha256"] != base64.StdEncoding.EncodeToString(sha256sumRaw(data)) || int64(len(data)) != size {
		return errors.New("checksum does not match")
	}
	key := strings.TrimPrefix(u.Path, "/")
	if m.before != nil {
		if data, err = m.before(u.Host, key, data); err != nil {
			return err
		}
	}
	m.mu.Lock()
	m.sent = append(m.sent, u.Host+"/"+key)
	m.mu.Unlock()
	return m.api(u.Host).fakeAPI.Put(ctx, key, data)
}

func (m *movable) move(to string) error {
	return m.s.MoveAudio(context.Background(), bookID, to, func(MoveProgress) {})
}

func (m *movable) mustMove(t *testing.T, to string) {
	t.Helper()
	if err := m.move(to); err != nil {
		t.Fatal(err)
	}
}

// onMain returns a Library with a Book published to the Main Storage.
func onMain(t *testing.T) (*movable, pkg) {
	t.Helper()
	m := newMovable(t)
	p := withMD5(newPkg("T", "a1", "a2"))
	publishS3Two(t, m, p, "", m.main)
	return m, p
}

func publishS3Two(t *testing.T, m *movable, p pkg, storage string, audio *nasAPI) {
	t.Helper()
	plan, err := m.s.Plan(bookID, p.files, true, storage)
	if err != nil {
		t.Fatal(err)
	}
	m.upload(t, p, plan, audio)
	if _, err := m.s.Commit(bookID, p.manifest, p.files, true, storage); err != nil {
		t.Fatal(err)
	}
}

func hasAudio(t *testing.T, api *nasAPI, p pkg, want bool) {
	t.Helper()
	audio, _ := blobsOfPkg(api, p)
	if !all(want, audio) {
		t.Fatalf("audio in %s: %v, want %v", api.signsAs, audio, want)
	}
}

func TestMoveAudio(t *testing.T) {
	m, p := onMain(t)
	before := m.record(t)
	var seen []MoveProgress
	if err := m.s.MoveAudio(context.Background(), bookID, "nas", func(p MoveProgress) { seen = append(seen, p) }); err != nil {
		t.Fatal(err)
	}
	last := seen[len(seen)-1]
	if len(seen) != 3 || seen[0].FilesDone != 0 || last.FilesDone != 2 || last.FilesTotal != 2 || last.BytesDone != last.BytesTotal || last.BytesTotal == 0 {
		t.Fatalf("progress %+v", seen)
	}
	rec := m.record(t)
	if rec.AudioStorage != "nas" || !rec.Manifest.PublishedAt.Equal(before.Manifest.PublishedAt) {
		t.Fatalf("record %+v", rec)
	}
	if len(rec.Retired) != 1 || rec.Retired[0].Storage != "main" || !rec.Retired[0].Until.Equal(m.now.Add(retireAfter)) || len(rec.Retired[0].Files) != 2 {
		t.Fatalf("retired %+v", rec.Retired)
	}
	if loc, err := m.s.Locate(bookID, firstAudio); err != nil || !strings.Contains(loc.URL, "nas.test") {
		t.Fatalf("locate %v %v", loc, err)
	}
	if info, _ := m.s.Get(bookID); info.AudioStorage != "nas" {
		t.Fatalf("info %+v", info)
	}

	// The old files stay for a day, then go whatever their age, and the record forgets them.
	m.now = m.now.Add(retireAfter - time.Second)
	clean(t, m.s)
	hasAudio(t, m.main, p, true)
	m.now = m.now.Add(time.Second)
	clean(t, m.s)
	hasAudio(t, m.main, p, false)
	hasAudio(t, m.nas, p, true)
	if _, rest := blobsOfPkg(m.main, p); !all(true, rest) {
		t.Fatal("text was deleted")
	}
	if rec := m.record(t); rec.Retired != nil {
		t.Fatalf("retired stays: %+v", rec.Retired)
	}
	m.mustMove(t, "nas") // already there
	if len(m.sent) != 2 {
		t.Fatalf("sent %v", m.sent)
	}
}

func TestMoveBetweenFurtherStoragesAndBackToMain(t *testing.T) {
	m, p := onMain(t)
	m.mustMove(t, "nas")
	m.now = m.now.Add(retireAfter)
	clean(t, m.s)
	m.mustMove(t, "other")
	hasAudio(t, m.other, p, true)
	m.mustMove(t, "main")
	rec := m.record(t)
	if rec.AudioStorage != "" || len(rec.Retired) != 2 {
		t.Fatalf("record %q %+v", rec.AudioStorage, rec.Retired)
	}
	m.now = m.now.Add(retireAfter)
	clean(t, m.s)
	hasAudio(t, m.main, p, true)
	hasAudio(t, m.nas, p, false)
	hasAudio(t, m.other, p, false)
}

func TestMoveBackWithinADayCopiesNothing(t *testing.T) {
	m, p := onMain(t)
	m.mustMove(t, "nas")
	m.sent = nil
	m.mustMove(t, "main")
	rec := m.record(t)
	if len(m.sent) != 0 || rec.AudioStorage != "" || len(rec.Retired) != 1 || rec.Retired[0].Storage != "nas" {
		t.Fatalf("sent %v, record %q %+v", m.sent, rec.AudioStorage, rec.Retired)
	}
	m.now = m.now.Add(retireAfter)
	clean(t, m.s)
	hasAudio(t, m.main, p, true)
	hasAudio(t, m.nas, p, false)
}

func TestMoveDoesNotSwitchWhenAFileDoesNotArriveAsSent(t *testing.T) {
	for name, fault := range map[string]func(body []byte) []byte{
		"changed": func(body []byte) []byte { return append([]byte("x"), body[1:]...) },
		"short":   func(body []byte) []byte { return body[1:] },
	} {
		t.Run(name, func(t *testing.T) {
			m, p := onMain(t)
			m.before = func(_, key string, body []byte) ([]byte, error) {
				if key == blobPrefix+sum(p.content[firstAudio]) {
					return fault(body), nil
				}
				return body, nil
			}
			if err := m.move("nas"); !errors.Is(err, ErrStorageUnavailable) {
				t.Fatal(err)
			}
			if rec := m.record(t); rec.AudioStorage != "" || rec.Retired != nil {
				t.Fatalf("switched: %+v", rec)
			}
			// What is wrong there is sent again, the rest is not.
			m.before, m.sent = nil, nil
			m.mustMove(t, "nas")
			if len(m.sent) != 1 {
				t.Fatalf("sent %v", m.sent)
			}
		})
	}
	t.Run("missing", func(t *testing.T) {
		m, _ := onMain(t)
		var audio File
		for _, f := range m.record(t).Files {
			if f.Path == firstAudio {
				audio = f
			}
		}
		m.s.upload = func(ctx context.Context, up Upload, body io.Reader, size int64) error {
			if strings.Contains(up.URL, audio.SHA256) {
				_, err := io.Copy(io.Discard, body)
				return err // answered, and not stored
			}
			return m.put(ctx, up, body, size)
		}
		if err := m.move("nas"); !errors.Is(err, ErrStorageUnavailable) || !strings.Contains(err.Error(), firstAudio) {
			t.Fatal(err)
		}
		if m.record(t).AudioStorage != "" {
			t.Fatal("switched")
		}
	})
}

func TestMoveDoesNotSwitchARecordThatChanged(t *testing.T) {
	m, p := onMain(t)
	var once sync.Once
	next := withMD5(newPkg("T2", "b1", "b2"))
	m.before = func(_, _ string, body []byte) ([]byte, error) {
		once.Do(func() { publishS3Two(t, m, next, "", m.main) })
		return body, nil
	}
	if err := m.move("nas"); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if rec := m.record(t); rec.AudioStorage != "" || rec.Manifest.Title != "T2" {
		t.Fatalf("record %+v", rec)
	}
	hasAudio(t, m.main, next, true)
	hasAudio(t, m.main, p, true) // old and young: the ordinary cleanup has them
}

func TestRetiredSurvivesARestart(t *testing.T) {
	m, p := onMain(t)
	m.mustMove(t, "nas")
	m.now = m.now.Add(time.Hour)
	m.reopen(t)
	clean(t, m.s)
	hasAudio(t, m.main, p, true)
	select {
	case <-m.s.GCRequested():
		t.Fatal("nothing is due")
	default:
	}
	m.now = m.now.Add(retireAfter)
	m.reopen(t)
	<-m.s.GCRequested()
	clean(t, m.s)
	hasAudio(t, m.main, p, false)
	if m.record(t).Retired != nil {
		t.Fatal("retired stays")
	}
}

func TestTheProcessBeforeMayStillBeDeletingRetiredFiles(t *testing.T) {
	m, _ := onMain(t)
	m.mustMove(t, "nas")
	m.now = m.now.Add(retireAfter)
	m.reopen(t)
	m.s.started = m.now
	if err := m.move("main"); !errors.Is(err, ErrStillDeleting) || !errors.Is(err, ErrStorageUnavailable) {
		t.Fatal(err)
	}
	m.now = m.now.Add(doubtTTL)
	m.mustMove(t, "main")
}

func TestABlobInDoubtAtTheDestinationHasNotArrived(t *testing.T) {
	m, p := onMain(t)
	m.mustMove(t, "nas")
	m.now = m.now.Add(retireAfter)
	clean(t, m.s)
	// A delete in nas timed out; the blob is still listed.
	sha := sum(p.content[firstAudio])
	m.s.audio["nas"].del.doubt[sha] = m.now
	m.mustMove(t, "main")
	m.now = m.now.Add(time.Minute)
	if err := m.move("nas"); !errors.Is(err, ErrStillDeleting) {
		t.Fatal(err)
	}
	if m.record(t).AudioStorage != "" {
		t.Fatal("switched")
	}
	m.now = m.now.Add(doubtTTL)
	m.mustMove(t, "nas")
}

func TestUnpublishWithinADayFreesTheRetiredFiles(t *testing.T) {
	m, p := onMain(t)
	m.mustMove(t, "nas")
	books, err := m.s.AdminBooks()
	if err != nil || len(books) != 1 {
		t.Fatal(books, err)
	}
	var cloud int64
	for _, f := range books[0].Frees {
		if f.Storage == "Cloud" {
			cloud = f.Bytes
		}
	}
	var audio, total int64
	for _, f := range p.files {
		total += f.Size
		if audioRe.MatchString(f.Path) {
			audio += f.Size
		}
	}
	if cloud != total {
		t.Fatalf("main frees %d, want the text and the retired audio %d", cloud, total)
	}
	for _, st := range m.s.AdminStorages(context.Background()) {
		if st.Name == "main" && (st.RetiringBytes != audio || st.RetiringUntil == nil || !st.RetiringUntil.Equal(m.now.Add(retireAfter))) {
			t.Fatalf("retiring %+v", st)
		}
		if st.Name != "main" && st.RetiringUntil != nil {
			t.Fatalf("retiring %+v", st)
		}
	}
	unpublish(t, m.s)
	clean(t, m.s)
	m.gone(t)
}

func TestRepublishWithinADayKeepsRetired(t *testing.T) {
	m, p := onMain(t)
	m.mustMove(t, "nas")
	next := withMD5(newPkg("T2", "b1", "b2"))
	publishS3Two(t, m, next, "", m.nas)
	rec := m.record(t)
	if rec.AudioStorage != "nas" || len(rec.Retired) != 1 || len(rec.Retired[0].Files) != 2 {
		t.Fatalf("record %q %+v", rec.AudioStorage, rec.Retired)
	}
	clean(t, m.s)
	hasAudio(t, m.main, p, true)
	m.now = m.now.Add(retireAfter)
	clean(t, m.s)
	hasAudio(t, m.main, p, false)
	hasAudio(t, m.nas, next, true)
}

func TestARetiredFileThatAnotherBookUsesStays(t *testing.T) {
	m, p := onMain(t)
	otherID := "0123456789ab"
	q := p
	q.manifest.ID = otherID
	plan, err := m.s.Plan(otherID, q.files, false, "")
	if err != nil {
		t.Fatal(err)
	}
	m.upload(t, q, plan, m.main)
	if _, err := m.s.Commit(otherID, q.manifest, q.files, false, ""); err != nil {
		t.Fatal(err)
	}
	m.mustMove(t, "nas")
	m.now = m.now.Add(retireAfter)
	clean(t, m.s)
	hasAudio(t, m.main, p, true)
	if m.record(t).Retired != nil {
		t.Fatal("the other Book looks after them now")
	}
}

func TestMoveRefusesAStorageItCannotUse(t *testing.T) {
	refused := func(t *testing.T, m *movable, to, want string) {
		t.Helper()
		if err := m.move(to); !errors.Is(err, ErrStorageUnavailable) || !strings.Contains(err.Error(), want) {
			t.Fatal(err)
		}
		if len(m.sent) != 0 {
			t.Fatalf("sent %v", m.sent)
		}
	}
	t.Run("not configured", func(t *testing.T) {
		m, _ := onMain(t)
		refused(t, m, "gone", "is not configured")
	})
	t.Run("foreign", func(t *testing.T) {
		m, _ := onMain(t)
		m.nas.objs[libraryKey] = []byte(`{"id":"another","storage":"nas"}`)
		refused(t, m, "nas", "another Library")
	})
	t.Run("renamed source", func(t *testing.T) {
		m, _ := onMain(t)
		m.mustMove(t, "nas")
		m.sent = nil
		m.nas.objs[libraryKey] = []byte(`{"id":"` + m.s.libraryID + `","storage":"old"}`)
		refused(t, m, "main", `under the name "old"`)
	})
	t.Run("emptied source", func(t *testing.T) {
		m, _ := onMain(t)
		m.mustMove(t, "nas")
		m.sent = nil
		delete(m.nas.objs, libraryKey)
		refused(t, m, "other", "another Library")
	})
	t.Run("off", func(t *testing.T) {
		m, _ := onMain(t)
		m.nas.off = true
		refused(t, m, "nas", "is unavailable")
		m.nas.off = false
		m.mustMove(t, "nas")
		m.sent = nil
		m.nas.off = true
		refused(t, m, "other", "is unavailable")
	})
	t.Run("unpublished", func(t *testing.T) {
		m := newMovable(t)
		if err := m.move("nas"); !errors.Is(err, ErrNotFound) {
			t.Fatal(err)
		}
		m.s.unread[bookID] = true
		if err := m.move("nas"); !errors.Is(err, ErrUnread) {
			t.Fatal(err)
		}
	})
}

// A Storage that goes off in the middle: the files that arrived are not copied again.
func TestMoveGoesOnAfterAStorageFailed(t *testing.T) {
	for _, side := range []string{"source", "destination"} {
		t.Run(side, func(t *testing.T) {
			m, p := onMain(t)
			m.mustMove(t, "nas")
			m.now = m.now.Add(retireAfter)
			clean(t, m.s)
			m.sent = nil
			first := sum(p.content[firstAudio])
			// The other file of the two fails once the first has arrived.
			fail := func(key string) bool {
				if key == blobPrefix+first {
					return false
				}
				for range 1000 {
					if m.other.has(blobPrefix + first) {
						break
					}
					time.Sleep(time.Millisecond)
				}
				return true
			}
			if side == "source" {
				m.s.audio["nas"].api = &failingGet{objectAPI: m.nas, fail: fail}
			} else {
				m.before = func(_, key string, body []byte) ([]byte, error) {
					if fail(key) {
						return nil, errors.New(cause)
					}
					return body, nil
				}
			}
			err := m.move("other")
			if !errors.Is(err, ErrStorageUnavailable) || strings.Contains(err.Error(), "192.0.2.7") {
				t.Fatal(err)
			}
			m.before, m.sent, m.s.audio["nas"].api = nil, nil, m.nas
			m.mustMove(t, "other")
			if len(m.sent) != 1 {
				t.Fatalf("sent %v", m.sent)
			}
		})
	}
}

// failingGet fails to read the blobs that fail answers true for.
type failingGet struct {
	objectAPI
	fail func(key string) bool
}

func (a *failingGet) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	if strings.HasPrefix(key, blobPrefix) && a.fail(key) {
		return nil, errors.New(cause)
	}
	return a.objectAPI.Get(ctx, key)
}

func TestMoveFailsOnALostOrUnreadableSourceFile(t *testing.T) {
	m, p := onMain(t)
	delete(m.main.objs, blobPrefix+sum(p.content[firstAudio]))
	if err := m.move("nas"); !errors.Is(err, ErrStorageUnavailable) || !strings.Contains(err.Error(), `"Cloud" has lost`) {
		t.Fatal(err)
	}
}

// stuckAPI answers a read with a body that never comes.
type stuckAPI struct {
	objectAPI
	ctx context.Context
}

func (a *stuckAPI) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	if !strings.HasPrefix(key, blobPrefix) {
		return a.objectAPI.Get(ctx, key)
	}
	return io.NopCloser(&stuckReader{ctx}), nil
}

type stuckReader struct{ ctx context.Context }

func (r *stuckReader) Read([]byte) (int, error) {
	<-r.ctx.Done()
	return 0, r.ctx.Err()
}

func TestMoveGivesUpACopyThatStalls(t *testing.T) {
	t.Run("source", func(t *testing.T) {
		m, _ := onMain(t)
		m.s.idle = 20 * time.Millisecond
		m.s.main.api = &stuckAPI{objectAPI: m.main}
		if err := m.move("nas"); !errors.Is(err, ErrStorageUnavailable) || !strings.Contains(err.Error(), "Cloud") {
			t.Fatal(err)
		}
	})
	t.Run("destination", func(t *testing.T) {
		m, _ := onMain(t)
		m.s.idle = 20 * time.Millisecond
		m.s.upload = func(ctx context.Context, _ Upload, _ io.Reader, _ int64) error {
			<-ctx.Done()
			return ctx.Err()
		}
		if err := m.move("nas"); !errors.Is(err, ErrStorageUnavailable) || !strings.Contains(err.Error(), "nas") {
			t.Fatal(err)
		}
	})
}

func TestMoveStopsWithItsContext(t *testing.T) {
	m, _ := onMain(t)
	ctx, cancel := context.WithCancel(context.Background())
	m.s.upload = func(ctx context.Context, _ Upload, _ io.Reader, _ int64) error {
		cancel()
		<-ctx.Done()
		return ctx.Err()
	}
	if err := m.s.MoveAudio(ctx, bookID, "nas", func(MoveProgress) {}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if len(m.s.holds) != 0 || m.record(t).AudioStorage != "" {
		t.Fatal("the move left something behind")
	}
	// Waiting for a delete ends with the context too.
	nas := m.s.audio["nas"]
	nas.del.sha, nas.del.done = sum([]byte("x")), make(chan struct{})
	if _, err := m.s.holdMove(ctx, nas, []File{{Path: firstAudio, SHA256: nas.del.sha}}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestMoveChecksTheLimitAndReservesTheSpace(t *testing.T) {
	m := newMovable(t)
	p := withMD5(newPkg("T", "a1", "a2"))
	publishS3Two(t, m, p, "", m.main)
	var audio int64
	for _, f := range p.files {
		if audioRe.MatchString(f.Path) {
			audio += f.Size
		}
	}
	m.nasLimit = audio - 1
	m.reopen(t)
	if err := m.move("nas"); !errors.Is(err, ErrStorageFull) || !strings.Contains(err.Error(), "moving this book needs") {
		t.Fatal(err)
	}
	m.nasLimit = audio + 1
	m.reopen(t)
	q := withMD5(newPkg("Other", "c1", "c2"))
	q.manifest.ID = "0123456789ab"
	m.before = func(_, _ string, body []byte) ([]byte, error) {
		// While it runs, a publish cannot take the space the move still needs.
		if _, err := m.s.Plan(q.manifest.ID, q.files, false, "nas"); !errors.Is(err, ErrStorageFull) {
			t.Errorf("plan: %v", err)
		}
		return body, nil
	}
	m.mustMove(t, "nas")
	// What arrived is not counted twice: moving back and forth fits.
	m.before = nil
	m.mustMove(t, "main")
	m.mustMove(t, "nas")
}

func TestMoveWhoseWriteFailedKeepsTheCopies(t *testing.T) {
	m, p := onMain(t)
	m.before = func(_, _ string, body []byte) ([]byte, error) {
		m.main.mu.Lock()
		defer m.main.mu.Unlock()
		m.main.failPut = true
		return body, nil
	}
	if err := m.move("nas"); !errors.Is(err, ErrStorageUnavailable) {
		t.Fatal(err)
	}
	m.main.failPut, m.before = false, nil
	m.now = m.now.Add(gcGrace)
	clean(t, m.s)
	hasAudio(t, m.nas, p, true)
}

func TestMoveRefusesARecordTooLargeToReadBack(t *testing.T) {
	rec := record{Manifest: Manifest{Title: strings.Repeat("x", MaxPackageBytes)}}
	if _, err := encodeRecord(rec); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
}

func TestAddRetiredKeepsOneEntryPerStorage(t *testing.T) {
	at := time.Now()
	a, b := File{Path: firstAudio, SHA256: "a"}, File{Path: firstAudio, SHA256: "b"}
	got := addRetired([]Retired{{Storage: "nas", Until: at.Add(time.Hour), Files: []File{a, b}}}, Retired{Storage: "nas", Until: at, Files: []File{b}})
	if len(got) != 1 || !got[0].Until.Equal(at.Add(time.Hour)) || len(got[0].Files) != 2 {
		t.Fatalf("%+v", got)
	}
}

func TestCleanupIsAskedForWhenRetiredFilesAreDue(t *testing.T) {
	m, _ := onMain(t)
	m.mustMove(t, "nas")
	m.now = m.now.Add(retireAfter - time.Millisecond)
	m.s.scheduleRetired()
	select {
	case <-m.s.GCRequested():
	case <-time.After(time.Second):
		t.Fatal("no cleanup was asked for")
	}
}

// The default upload of a move is a real presigned PUT.
func TestMoveSendsAPresignedPut(t *testing.T) {
	var mu sync.Mutex
	got := map[string][]byte{}
	var store *nasAPI
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		mu.Lock()
		defer mu.Unlock()
		got[r.URL.Path] = data
		_ = store.fakeAPI.Put(r.Context(), strings.TrimPrefix(r.URL.Path, "/"), data)
	}))
	defer srv.Close()
	m, p := onMain(t)
	store = m.nas
	m.s.audio["nas"].api = &loopbackAPI{m.nas, srv.URL}
	m.s.upload = putPresigned
	m.mustMove(t, "nas")
	if !bytes.Equal(got["/"+blobPrefix+sum(p.content[firstAudio])], p.content[firstAudio]) {
		t.Fatal("not sent")
	}
}

type loopbackAPI struct {
	*nasAPI
	url string
}

func (a *loopbackAPI) PresignPut(_ context.Context, key string, _ time.Duration, _, contentType string) (string, map[string]string, error) {
	return a.url + "/" + key, map[string]string{"content-type": contentType}, nil
}
