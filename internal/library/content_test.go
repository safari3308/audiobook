package library

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/safari3308/audiobook/internal/storage"
	s3driver "github.com/safari3308/audiobook/internal/storage/s3"
)

func presignedQuery(t *testing.T, raw string) url.Values {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u.Query()
}

// A blob has no extension and may have no stored type, so both directions have to name it, under the signature.
func TestPresignedURLsCarryTheType(t *testing.T) {
	signer, err := s3driver.New(storage.Config{
		"endpoint":  "objects.example.com",
		"region":    "test-1",
		"bucket":    "books",
		"accessKey": "a",
		"secretKey": "s",
	})
	if err != nil {
		t.Fatal(err)
	}
	api := newFake()
	s, err := NewS3Store(signedAPI{api, signer}, 0)
	if err != nil {
		t.Fatal(err)
	}
	p := withMD5(newPkg("one", "a1", "a2"))
	plan, err := s.Plan(bookID, p.files, false, "")
	if err != nil {
		t.Fatal(err)
	}
	for path, up := range plan.Uploads {
		want := ContentType(path)
		if up.Headers["content-type"] != want {
			t.Errorf("%s: upload header %q, want %q", path, up.Headers["content-type"], want)
		}
		if signed := presignedQuery(t, up.URL).Get("X-Amz-SignedHeaders"); !strings.Contains(signed, "content-type") {
			t.Errorf("%s: the type is not signed: %s", path, signed)
		}
		if err := api.Put(context.Background(), blobPrefix+sum(p.content[path]), p.content[path], ""); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Commit(bookID, p.manifest, p.files, false, ""); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, f := range p.files {
		loc, err := s.Locate(bookID, f.Path)
		if err != nil {
			t.Fatal(err)
		}
		got := presignedQuery(t, loc.URL).Get("response-content-type")
		if got != ContentType(f.Path) {
			t.Errorf("%s: response-content-type %q, want %q", f.Path, got, ContentType(f.Path))
		}
		seen[got] = true
	}
	for _, want := range []string{"audio/mp4", "application/json", "image/png"} {
		if !seen[want] {
			t.Errorf("the fixture has no %s file", want)
		}
	}

	// The parameter is part of what is signed: asking for another type changes the signature.
	sign := func(contentType string) string {
		u, err := signer.PresignGet(context.Background(), "blobs/x", time.Minute, contentType)
		if err != nil {
			t.Fatal(err)
		}
		return presignedQuery(t, u).Get("X-Amz-Signature")
	}
	if sign("audio/mp4") == sign("text/html") {
		t.Error("the type is not covered by the signature")
	}
}

func TestContentType(t *testing.T) {
	for path, want := range map[string]string{
		"audio/x-01.m4a": "audio/mp4", "timing/x-01.json": "application/json", "cover.jpg": "image/jpeg",
		"cover.webp": "image/webp", "cover.gif": "image/gif", "unknown.zzz": "application/octet-stream",
	} {
		if got := ContentType(path); got != want {
			t.Errorf("%s: %q, want %q", path, got, want)
		}
	}
}
