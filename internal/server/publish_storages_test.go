package server_test

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/safari3308/audiobook/internal/library"
	"github.com/safari3308/audiobook/internal/storage"
)

func md5Hex(b []byte) string {
	sum := md5.Sum(b)
	return hex.EncodeToString(sum[:])
}

const hidden = "dial tcp nas.internal:443 key-AKIA"

// offBucket is an Audio Storage that fails, with an error no answer may repeat.
type offBucket struct{ *memBucket }

func (offBucket) Open(context.Context, string, *storage.Range) (io.ReadCloser, storage.Object, error) {
	return nil, storage.Object{}, errors.New(hidden)
}
func (offBucket) List(context.Context, string, func([]storage.Object) error) error {
	return errors.New(hidden)
}

// hungBucket answers only when the caller gives up.
type hungBucket struct{ *memBucket }

func (hungBucket) Open(ctx context.Context, _ string, _ *storage.Range) (io.ReadCloser, storage.Object, error) {
	<-ctx.Done()
	return nil, storage.Object{}, ctx.Err()
}

func storagesHosting(t *testing.T, opts ...library.S3Option) (library.Storage, http.Handler) {
	t.Helper()
	lib, err := library.NewS3Store(newMemBucket(t), 0, opts...)
	if err != nil {
		t.Fatal(err)
	}
	return lib, hostingFor(lib)
}

func publishCall(h http.Handler, method, path, token, body string) *httptest.ResponseRecorder {
	req := localRequest(method, publishBase+path, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// packageBody is a plan or commit request for a Book of one Chapter, with audioStorage when it is not empty.
func packageBody(storage string, commit bool) string {
	contents := map[string]string{"chapters/222222222222.json": `{}`, "audio/222222222222-01.m4a": "audio", "timing/222222222222-01.json": `[]`}
	var files []library.File
	for path, c := range contents {
		files = append(files, library.File{Path: path, Size: int64(len(c)), SHA256: shaHex([]byte(c)), MD5: md5Hex([]byte(c))})
	}
	body := map[string]any{"files": files, "overwrite": true}
	if commit {
		body["manifest"] = library.Manifest{ID: "111111111111", Title: "T", Language: "en", Chapters: []library.ChapterRef{{
			ID: "222222222222", Title: "One", DurationSeconds: 1, Parts: []library.PartRef{{Index: 1,
				Audio: "audio/222222222222-01.m4a", Timing: "timing/222222222222-01.json", DurationSeconds: 1}},
		}}}
	}
	if storage != "" {
		body["audioStorage"] = storage
	}
	data, _ := json.Marshal(body)
	return string(data)
}

func TestPublishStorages(t *testing.T) {
	_, h := storagesHosting(t, library.WithMainStorage("Cloud", 100),
		library.WithAudioStorage("nas", newMemBucket(t), 200), library.WithAudioStorage("off", offBucket{newMemBucket(t)}, 0))
	if rec := publishCall(h, http.MethodGet, "/storages", "", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("no token: %d", rec.Code)
	}
	if rec := publishCall(h, http.MethodGet, "/storages", "wrong", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong token: %d", rec.Code)
	}
	rec := publishCall(h, http.MethodGet, "/storages", testToken, "")
	want := `[{"name":"main","label":"Cloud","main":true,"usedBytes":0,"limitBytes":100,"reachable":true},` +
		`{"name":"nas","label":"nas","main":false,"usedBytes":0,"limitBytes":200,"reachable":true},` +
		`{"name":"off","label":"off","main":false,"usedBytes":0,"limitBytes":0,"reachable":false}]`
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != want {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}

func TestPublishStoragesDoesNotWaitLong(t *testing.T) {
	_, h := storagesHosting(t, library.WithAudioStorage("a", hungBucket{newMemBucket(t)}, 0),
		library.WithAudioStorage("b", hungBucket{newMemBucket(t)}, 0))
	start := time.Now()
	rec := publishCall(h, http.MethodGet, "/storages", testToken, "")
	if took := time.Since(start); rec.Code != http.StatusOK || took > 9*time.Second {
		t.Fatalf("%d after %s: the Storages must be asked at the same time, each for a short while", rec.Code, took)
	}
	if strings.Count(rec.Body.String(), `"reachable":false`) != 2 {
		t.Fatal(rec.Body)
	}
}

func TestPublishStoragesOnFilesystem(t *testing.T) {
	lib, err := library.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	rec := publishCall(hostingFor(lib), http.MethodGet, "/storages", testToken, "")
	want := `[{"name":"main","label":"main","main":true,"usedBytes":0,"limitBytes":0,"reachable":true}]`
	if strings.TrimSpace(rec.Body.String()) != want {
		t.Fatal(rec.Body)
	}
}

func TestPublishWithAudioStorage(t *testing.T) {
	_, h := storagesHosting(t, library.WithMainStorage("Cloud", 0), library.WithAudioStorage("nas", newMemBucket(t), 0),
		library.WithAudioStorage("small", newMemBucket(t), 1), library.WithAudioStorage("off", offBucket{newMemBucket(t)}, 0))
	for _, commit := range []bool{false, true} {
		path := "/books/111111111111/plan"
		if commit {
			path = "/books/111111111111/commit"
		}
		for storage, want := range map[string]struct {
			status int
			body   string
		}{
			"off":  {http.StatusServiceUnavailable, `{"code":"storage_unavailable","error":"storage \"off\" is unavailable"}`},
			"gone": {http.StatusServiceUnavailable, `{"code":"storage_unavailable","error":"storage \"gone\" is not configured"}`},
		} {
			rec := publishCall(h, http.MethodPost, path, testToken, packageBody(storage, commit))
			if rec.Code != want.status || strings.TrimSpace(rec.Body.String()) != want.body {
				t.Fatalf("%s %s: %d %s", path, storage, rec.Code, rec.Body)
			}
		}
	}
	rec := publishCall(h, http.MethodPost, "/books/111111111111/plan", testToken, packageBody("small", false))
	if rec.Code != http.StatusInsufficientStorage || !strings.Contains(rec.Body.String(), `"code":"storage_full"`) ||
		!strings.Contains(rec.Body.String(), `needs 5 B and 1 B is free`) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}

func TestPublishKeepsItsAudioStorage(t *testing.T) {
	nas := newMemBucket(t)
	lib, h := storagesHosting(t, library.WithAudioStorage("nas", nas, 0))
	call := func(path, body string, status int) string {
		t.Helper()
		rec := publishCall(h, http.MethodPost, "/books/111111111111/"+path, testToken, body)
		if rec.Code != status {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
		}
		return rec.Body.String()
	}
	var plan library.PlanResult
	if err := json.Unmarshal([]byte(call("plan", packageBody("nas", false), http.StatusOK)), &plan); err != nil {
		t.Fatal(err)
	}
	for path, up := range plan.Uploads {
		content := map[string]string{"chapters": `{}`, "audio": "audio", "timing": `[]`}[strings.SplitN(path, "/", 2)[0]]
		if strings.HasPrefix(path, "audio/") {
			_ = nas.Put(context.Background(), "blobs/"+shaHex([]byte(content)), []byte(content), "")
		} else if err := library.PutPresigned(context.Background(), up, strings.NewReader(content), int64(len(content))); err != nil {
			t.Fatal(err)
		}
	}
	call("commit", packageBody("nas", true), http.StatusOK)
	if info, err := lib.Get("111111111111"); err != nil || info.AudioStorage != "nas" {
		t.Fatalf("%q %v", info.AudioStorage, err)
	}
	if got := publishCall(h, http.MethodGet, "/books/111111111111", testToken, ""); !strings.Contains(got.Body.String(), `"audioStorage":"nas"`) {
		t.Fatal(got.Body)
	}
	// An older Studio names no Storage, and one that wishes for another is told.
	call("plan", packageBody("", false), http.StatusOK)
	call("commit", packageBody("", true), http.StatusOK)
	if body := call("plan", packageBody("main", false), http.StatusConflict); !strings.Contains(body, `storage \"nas\"`) {
		t.Fatal(body)
	}
}

type movingAll struct{}

func (movingAll) Moving() map[string]string { return map[string]string{"111111111111": "nas"} }

// Studio and the Admin page get the same answer for a Book whose audio is being moved (spec 037, FR-19).
func TestPublishAndUnpublishOfAMovingBookAreRefused(t *testing.T) {
	lib, h := storagesHosting(t, library.WithAudioStorage("nas", newMemBucket(t), 0))
	lib.(interface{ SetMoves(library.Moves) }).SetMoves(movingAll{})
	for _, path := range []string{"plan", "commit"} {
		rec := publishCall(h, http.MethodPost, "/books/111111111111/"+path, testToken, packageBody("", path == "commit"))
		if want := `{"code":"audio_moving","error":"the audio of this book is being moved"}`; rec.Code != http.StatusConflict || strings.TrimSpace(rec.Body.String()) != want {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
		}
	}
}
