package hosting

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	hostingcfg "github.com/safari3308/audiobook/internal/config/hosting"
	"github.com/safari3308/audiobook/internal/library"
	"github.com/safari3308/audiobook/internal/storage"
	"github.com/safari3308/audiobook/internal/storage/folder"
)

func sha256Hex(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func md5Hex(b []byte) string {
	h := md5.Sum(b)
	return hex.EncodeToString(h[:])
}

func newFolderHosting(t *testing.T, publicURL string, devNoAuth bool) (http.Handler, *library.S3Store, *library.HMACSigner, string) {
	t.Helper()
	root := t.TempDir()
	drv, err := folder.New(storage.Config{"folder": "main"}, storage.Env{StorageRoot: root})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = drv.Close() })
	key, err := library.DeriveUploadKey([]byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	signer, err := library.NewHMACSigner(publicURL, key)
	if err != nil {
		t.Fatal(err)
	}
	lib, err := library.NewS3Store(drv, 0, library.WithUploadSigner(signer), library.WithAudioStorage("s3a", countedBucket{}, 0))
	if err != nil {
		t.Fatal(err)
	}
	h := New(hostingcfg.Config{DevNoAuth: devNoAuth}, nil, "test", Deps{
		Library:      lib,
		PublishToken: "pub-token",
		UploadSigner: signer,
	})
	return h, lib, signer, root
}

func TestHostingSignedUploadAndRangeDownloads(t *testing.T) {
	h, lib, signer, root := newFolderHosting(t, "http://127.0.0.1:8080", true)
	now := time.Now().UTC()
	signer.SetClock(func() time.Time { return now })

	bookID := "111111111111"
	chapID := "222222222222"
	contents := map[string][]byte{
		"chapters/" + chapID + ".json":  []byte(`{"id":"c1"}`),
		"audio/" + chapID + "-01.m4a":   []byte("0123456789abcdef"),
		"timing/" + chapID + "-01.json": []byte(`[]`),
	}
	var files []library.File
	for p, b := range contents {
		files = append(files, library.File{Path: p, Size: int64(len(b)), SHA256: sha256Hex(b), MD5: md5Hex(b)})
	}

	// Plan with a spoofed Host and X-Forwarded-Host: signed URL must use configured PublicURL.
	planBody, _ := json.Marshal(map[string]any{"files": files, "overwrite": true})
	planReq := httptest.NewRequest(http.MethodPost, "/api/publish/v1/books/"+bookID+"/plan", bytes.NewReader(planBody))
	planReq.Host = "evil.example.com"
	planReq.Header.Set("X-Forwarded-Host", "evil.example.com")
	planReq.Header.Set("Authorization", "Bearer pub-token")
	planRec := httptest.NewRecorder()
	h.ServeHTTP(planRec, planReq)
	if planRec.Code != http.StatusOK {
		t.Fatalf("plan: %d %s", planRec.Code, planRec.Body)
	}
	var plan library.PlanResult
	if err := json.Unmarshal(planRec.Body.Bytes(), &plan); err != nil {
		t.Fatal(err)
	}

	// Upload each file via Hosting's signed URL (NO Authorization header!).
	for p, up := range plan.Uploads {
		if !strings.HasPrefix(up.URL, "http://127.0.0.1:8080/api/storage/v1/main/blobs/") {
			t.Fatalf("upload URL ignored configured public URL: %s", up.URL)
		}
		u, _ := url.Parse(up.URL)
		req := httptest.NewRequest(http.MethodPut, u.RequestURI(), bytes.NewReader(contents[p]))
		for k, v := range up.Headers {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusNoContent || rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("upload %s: %d %s", p, rec.Code, rec.Body)
		}
	}

	// Commit.
	manifest := library.Manifest{
		ID: bookID, Title: "Folder Book", Language: "en",
		Chapters: []library.ChapterRef{{
			ID: chapID, Title: "Ch 1", DurationSeconds: 1,
			Parts: []library.PartRef{{Index: 1, Audio: "audio/" + chapID + "-01.m4a", Timing: "timing/" + chapID + "-01.json", DurationSeconds: 1}},
		}},
	}
	commitBody, _ := json.Marshal(library.CommitRequest{Manifest: manifest, Files: files, Overwrite: true})
	commitReq := httptest.NewRequest(http.MethodPost, "/api/publish/v1/books/"+bookID+"/commit", bytes.NewReader(commitBody))
	commitReq.Header.Set("Authorization", "Bearer pub-token")
	commitRec := httptest.NewRecorder()
	h.ServeHTTP(commitRec, commitReq)
	if commitRec.Code != http.StatusOK {
		t.Fatalf("commit: %d %s", commitRec.Code, commitRec.Body)
	}

	audioPath := "audio/" + chapID + "-01.m4a"
	audioURL := "/api/library/books/" + bookID + "/files/" + audioPath
	full := func(method string, hdr map[string]string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, audioURL, nil)
		r.Host = "127.0.0.1:8080"
		for k, v := range hdr {
			r.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec
	}

	// Full GET.
	rec := full(http.MethodGet, nil)
	if rec.Code != http.StatusOK || rec.Body.String() != "0123456789abcdef" || rec.Header().Get("Content-Type") != "audio/mp4" ||
		rec.Header().Get("Accept-Ranges") != "bytes" || rec.Header().Get("Cache-Control") != "private, no-cache" {
		t.Fatalf("full GET: %d %q headers=%v", rec.Code, rec.Body, rec.Header())
	}
	etag := rec.Header().Get("ETag")

	// HEAD.
	rec = full(http.MethodHead, nil)
	if rec.Code != http.StatusOK || rec.Body.Len() != 0 || rec.Header().Get("Content-Length") != "16" {
		t.Fatalf("HEAD: %d len=%d cl=%q", rec.Code, rec.Body.Len(), rec.Header().Get("Content-Length"))
	}

	// If-None-Match -> 304.
	rec = full(http.MethodGet, map[string]string{"If-None-Match": etag})
	if rec.Code != http.StatusNotModified {
		t.Fatalf("If-None-Match: %d", rec.Code)
	}

	// Byte ranges.
	for hdr, want := range map[string]struct {
		code int
		body string
		cr   string
	}{
		"bytes=2-5":     {http.StatusPartialContent, "2345", "bytes 2-5/16"},
		"bytes=12-":     {http.StatusPartialContent, "cdef", "bytes 12-15/16"},
		"bytes=-4":      {http.StatusPartialContent, "cdef", "bytes 12-15/16"},
		"bytes=10-99":   {http.StatusPartialContent, "abcdef", "bytes 10-15/16"},
		"bytes=20-30":   {http.StatusRequestedRangeNotSatisfiable, "", "bytes */16"},
		"bytes=-0":      {http.StatusRequestedRangeNotSatisfiable, "", "bytes */16"},
		"bytes=5-2":     {http.StatusOK, "0123456789abcdef", ""},
		"bytes=0-1,3-4": {http.StatusOK, "0123456789abcdef", ""},
	} {
		rec = full(http.MethodGet, map[string]string{"Range": hdr})
		if rec.Code != want.code || rec.Body.String() != want.body || rec.Header().Get("Content-Range") != want.cr {
			t.Errorf("Range %q: code=%d body=%q cr=%q want=%+v", hdr, rec.Code, rec.Body, rec.Header().Get("Content-Range"), want)
		}
	}

	// If-Range mismatch serves full 200.
	rec = full(http.MethodGet, map[string]string{"Range": "bytes=0-3", "If-Range": `"other"`})
	if rec.Code != http.StatusOK || rec.Body.String() != "0123456789abcdef" {
		t.Fatalf("If-Range mismatch: %d %q", rec.Code, rec.Body)
	}

	// Missing blob on disk returns 404 without stale content/range headers.
	blobFile := filepath.Join(root, "main", "blobs", sha256Hex(contents[audioPath]))
	if err := os.Remove(blobFile); err != nil {
		t.Fatal(err)
	}
	rec = full(http.MethodGet, map[string]string{"Range": "bytes=0-3"})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing blob: %d %s", rec.Code, rec.Body)
	}
	for _, h := range []string{"ETag", "Accept-Ranges", "Content-Range"} {
		if v := rec.Header().Get(h); v != "" {
			t.Errorf("404 response leaked header %s=%q", h, v)
		}
	}

	// Upload validation failures.
	sha := sha256Hex([]byte("data"))
	valid, _ := signer.Sign("main", sha, 4, "audio/mp4", now.Add(time.Minute))
	vu, _ := url.Parse(valid.URL)
	put := func(target, body, ct string, cl int64) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPut, target, strings.NewReader(body))
		if ct != "" {
			r.Header.Set("Content-Type", ct)
		}
		r.ContentLength = cl
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec
	}
	if rec := put(vu.RequestURI(), "data", "text/plain", 4); rec.Code != http.StatusBadRequest {
		t.Fatalf("wrong content-type: %d", rec.Code)
	}
	if rec := put(vu.RequestURI(), "data", "audio/mp4", 99); rec.Code != http.StatusBadRequest {
		t.Fatalf("wrong content-length: %d", rec.Code)
	}
	if rec := put(vu.RequestURI(), "nope", "audio/mp4", 4); rec.Code != http.StatusBadRequest {
		t.Fatalf("wrong hash: %d", rec.Code)
	}
	if rec := put(vu.RequestURI(), "data-too-long", "audio/mp4", -1); rec.Code != http.StatusBadRequest {
		t.Fatalf("oversized body: %d", rec.Code)
	}
	// Driver with SignedURLs refuses Hosting upload.
	s3Up, _ := signer.Sign("s3a", sha, 4, "audio/mp4", now.Add(time.Minute))
	su, _ := url.Parse(s3Up.URL)
	if rec := put(su.RequestURI(), "data", "audio/mp4", 4); rec.Code != http.StatusBadRequest {
		t.Fatalf("S3 storage upload must be refused: %d", rec.Code)
	}
	// Unknown storage refused.
	unkUp, _ := signer.Sign("nope", sha, 4, "audio/mp4", now.Add(time.Minute))
	uu, _ := url.Parse(unkUp.URL)
	if rec := put(uu.RequestURI(), "data", "audio/mp4", 4); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown storage: %d", rec.Code)
	}
	// Expired URL refused.
	signer.SetClock(func() time.Time { return now.Add(time.Hour) })
	if rec := put(vu.RequestURI(), "data", "audio/mp4", 4); rec.Code != http.StatusForbidden {
		t.Fatalf("expired URL: %d", rec.Code)
	}

	// Auth guard still applies to Listener downloads when DevNoAuth is off.
	closed := New(hostingcfg.Config{DevNoAuth: false}, nil, "test", Deps{Library: lib, UploadSigner: signer})
	rec = httptest.NewRecorder()
	closed.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, audioURL, nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("closed download: %d", rec.Code)
	}

	// Closed driver returns 503 without stale content/range headers.
	if err := lib.Close(); err != nil {
		t.Fatal(err)
	}
	rec = full(http.MethodGet, map[string]string{"Range": "bytes=0-3"})
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("closed driver: %d %s", rec.Code, rec.Body)
	}
	for _, h := range []string{"ETag", "Accept-Ranges", "Content-Range"} {
		if v := rec.Header().Get(h); v != "" {
			t.Errorf("503 response leaked header %s=%q", h, v)
		}
	}

	// Silence unused context import.
	_ = context.Background()
}
