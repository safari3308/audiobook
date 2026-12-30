package library

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/safari3308/audiobook/internal/storage"
	"github.com/safari3308/audiobook/internal/storage/folder"
)

func fakeUpload(api *fakeAPI) UploadFunc {
	return func(_ context.Context, up Upload, body io.Reader, _ int64) error {
		data, err := io.ReadAll(body)
		if err != nil {
			return err
		}
		key := strings.TrimPrefix(strings.SplitN(up.URL, "?", 2)[0], "https://bucket.test/")
		_ = api.Put(context.Background(), key, data, "")
		return nil
	}
}

func TestMigrateFSToS3AndBack(t *testing.T) {
	src := newStore(t)
	p := newPkg("Dế Mèn", "audio-one", "audio-two")
	publish(t, src, p, false)

	s3, api := newS3(t, 0)
	var lines []string
	logf := func(f string, a ...any) { lines = append(lines, fmt.Sprintf(f, a...)) }
	res, err := Migrate(context.Background(), src, s3, fakeUpload(api), logf)
	if err != nil || res.Books != 1 || res.Failed != 0 {
		t.Fatalf("%+v %v %v", res, err, lines)
	}
	info, err := s3.Get(bookID)
	if err != nil || info.Title != "Dế Mèn" || len(info.Files) != 7 {
		t.Fatalf("%+v %v", info, err)
	}
	rc, _ := s3.Open(bookID, "audio/"+chap2+"-01.m4a")
	b, _ := io.ReadAll(rc)
	_ = rc.Close()
	if string(b) != "audio-two" {
		t.Fatalf("%q", b)
	}

	// And back to a fresh filesystem Library.
	back := newStore(t)
	res, err = Migrate(context.Background(), s3, back, nil, logf)
	if err != nil || res.Books != 1 || res.Failed != 0 {
		t.Fatalf("%+v %v", res, err)
	}
	got, err := os.ReadFile(filepath.Join(back.dir, bookID, "audio", chap1+"-01.m4a"))
	if err != nil || string(got) != "audio-one" {
		t.Fatalf("%q %v", got, err)
	}
	if info, _ := back.Get(bookID); info.Manifest.Title != "Dế Mèn" || info.Manifest.Cover != "cover.png" {
		t.Fatalf("%+v", info.Manifest)
	}

	// Running it again replaces the Book and uploads nothing new.
	res, err = Migrate(context.Background(), src, s3, fakeUpload(api), logf)
	if err != nil || res.Books != 1 {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestMigrateReportsFailuresAndContinues(t *testing.T) {
	src := newStore(t)
	publish(t, src, newPkg("One", "a1", "a2"), false)
	s3, api := newS3(t, 0)

	failing := func(context.Context, Upload, io.Reader, int64) error { return errors.New("network down") }
	var lines []string
	res, err := Migrate(context.Background(), src, s3, failing, func(f string, a ...any) { lines = append(lines, fmt.Sprintf(f, a...)) })
	if err != nil || res.Books != 0 || res.Failed != 1 || len(lines) != 1 || !strings.Contains(lines[0], "network down") {
		t.Fatalf("%+v %v %v", res, err, lines)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Migrate(ctx, src, s3, fakeUpload(api), func(string, ...any) {}); err == nil {
		t.Fatal("cancelled migration must stop")
	}
	api.failList = true
	if _, err := Migrate(context.Background(), s3, src, nil, func(string, ...any) {}); err != nil {
		t.Fatal(err) // s3 list comes from the in-memory index, not the bucket
	}
	empty := newStore(t)
	if res, err := Migrate(context.Background(), empty, s3, nil, func(string, ...any) {}); err != nil || res.Books != 0 {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestPutPresigned(t *testing.T) {
	var gotAuth, gotHeader, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotHeader = r.Header.Get("Authorization"), r.Header.Get("x-amz-checksum-sha256")
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		switch r.URL.Path {
		case "/busy":
			w.WriteHeader(503)
			_, _ = w.Write([]byte("slow down"))
		case "/redirect":
			http.Redirect(w, r, "/ok", http.StatusTemporaryRedirect)
		case "/bad":
			w.WriteHeader(400)
		}
	}))
	defer srv.Close()
	ctx := context.Background()

	up := Upload{URL: srv.URL + "/ok?sig=secret", Headers: map[string]string{"x-amz-checksum-sha256": "abc"}}
	if err := PutPresigned(ctx, up, strings.NewReader("data"), 4); err != nil || gotAuth != "" || gotHeader != "abc" || gotBody != "data" {
		t.Fatalf("%v auth=%q header=%q body=%q", err, gotAuth, gotHeader, gotBody)
	}
	err := PutPresigned(ctx, Upload{URL: srv.URL + "/busy?sig=secret"}, strings.NewReader("x"), 1)
	var se *UploadStatusError
	if !errors.As(err, &se) || !se.Retryable() || se.Code != 503 || strings.Contains(err.Error(), "secret") {
		t.Fatalf("%v", err)
	}
	err = PutPresigned(ctx, Upload{URL: srv.URL + "/bad"}, strings.NewReader("x"), 1)
	if !errors.As(err, &se) || se.Retryable() {
		t.Fatalf("%v", err)
	}
	if err := PutPresigned(ctx, Upload{URL: srv.URL + "/redirect"}, strings.NewReader("x"), 1); err == nil {
		t.Fatal("redirects must not be followed")
	}
	if err := PutPresigned(ctx, Upload{URL: srv.URL + "/ok", Headers: map[string]string{"Host": "evil.example.com"}}, strings.NewReader("x"), 1); !errors.Is(err, ErrBadUploadURL) {
		t.Fatalf("only x-amz-* and content-* headers may be sent: %v", err)
	}
	for _, bad := range []string{"http://bucket.example.com/x?sig=secret", "ftp://x/y", "://bad", "https:///x", ""} {
		err := PutPresigned(ctx, Upload{URL: bad}, bytes.NewReader(nil), 0)
		if err == nil || strings.Contains(err.Error(), "secret") {
			t.Errorf("%q: %v", bad, err)
		}
	}
	srv.Close()
	err = PutPresigned(ctx, up, strings.NewReader("x"), 1)
	if err == nil || strings.Contains(err.Error(), "secret") {
		t.Fatalf("connection error must not leak the URL: %v", err)
	}
	if !isLoopbackHost("localhost") || !isLoopbackHost("::1") || isLoopbackHost("example.com") {
		t.Fatal("loopback check")
	}
}

func TestMigrateS3AndFolderDriverStore(t *testing.T) {
	s3Store, s3API := newS3(t, 0)
	p := withMD5(newPkg("Driver Migrate", "audio-one", "audio-two"))
	publishS3(t, s3Store, s3API, p, false)

	folderDrv, err := folder.New(storage.Config{"folder": "main"}, storage.Env{StorageRoot: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer folderDrv.Close()
	folderStore, err := NewS3Store(folderDrv, 0)
	if err != nil {
		t.Fatal(err)
	}
	logf := func(string, ...any) {}

	// S3 -> folder-backed S3Store (uses direct PutStream branch).
	res, err := Migrate(context.Background(), s3Store, folderStore, nil, logf)
	if err != nil || res.Books != 1 || res.Failed != 0 {
		t.Fatalf("s3->folder: %+v %v", res, err)
	}
	rc, err := folderStore.Open(bookID, firstAudio)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(rc)
	_ = rc.Close()
	if string(got) != "audio-one" {
		t.Fatalf("folder content=%q", got)
	}

	// folder-backed S3Store -> fresh S3Store.
	back, backAPI := newS3(t, 0)
	res, err = Migrate(context.Background(), folderStore, back, fakeUpload(backAPI), logf)
	if err != nil || res.Books != 1 || res.Failed != 0 {
		t.Fatalf("folder->s3: %+v %v", res, err)
	}
	if info, err := back.Get(bookID); err != nil || info.Title != "Driver Migrate" {
		t.Fatalf("back: %+v %v", info, err)
	}
}
