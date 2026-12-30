package s3

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/safari3308/audiobook/internal/storage"
	"github.com/safari3308/audiobook/internal/storage/drivertest"
)

type s3Entry struct {
	data        []byte
	etag        string
	contentType string
	mod         time.Time
}

// fakeS3 is a minimal path-style S3 server over HTTP for unit and compliance tests.
type fakeS3 struct {
	mu     sync.Mutex
	bucket string
	objs   map[string]s3Entry
	hook   func(w http.ResponseWriter, r *http.Request, key string) bool
	srv    *httptest.Server
}

func newFakeS3(t *testing.T, bucket string) *fakeS3 {
	t.Helper()
	f := &fakeS3{bucket: bucket, objs: map[string]s3Entry{}}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeS3) endpoint() string {
	return strings.TrimPrefix(f.srv.URL, "http://")
}

func (f *fakeS3) driver(t *testing.T, pageSize int) *Driver {
	t.Helper()
	cfg := storage.Config{
		"endpoint":  f.endpoint(),
		"region":    "us-east-1",
		"bucket":    f.bucket,
		"accessKey": "test-access-key",
		"secretKey": "test-secret-key",
	}
	d, err := newDriver(cfg, f.endpoint(), false, f.srv.Client().Transport, pageSize)
	if err != nil {
		t.Fatalf("newDriver: %v", err)
	}
	return d
}

func writeS3Err(w http.ResponseWriter, status int, code, msg string) {
	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(status)
	_ = xml.NewEncoder(w).Encode(struct {
		XMLName xml.Name `xml:"Error"`
		Code    string   `xml:"Code"`
		Message string   `xml:"Message"`
	}{Code: code, Message: msg})
}

func (f *fakeS3) serve(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/")
	bucket, key, _ := strings.Cut(path, "/")
	if bucket != f.bucket {
		writeS3Err(w, http.StatusNotFound, "NoSuchBucket", "bucket not found")
		return
	}
	if f.hook != nil && f.hook(w, r, key) {
		return
	}
	if key == "" && r.Method == http.MethodGet {
		f.serveList(w, r)
		return
	}
	switch r.Method {
	case http.MethodPut:
		f.servePut(w, r, key)
	case http.MethodGet, http.MethodHead:
		f.serveGet(w, r, key)
	case http.MethodDelete:
		f.mu.Lock()
		delete(f.objs, key)
		f.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	default:
		writeS3Err(w, http.StatusMethodNotAllowed, "MethodNotAllowed", "method not allowed")
	}
}

type listResultXML struct {
	XMLName               xml.Name          `xml:"ListBucketResult"`
	Name                  string            `xml:"Name"`
	Prefix                string            `xml:"Prefix"`
	MaxKeys               int               `xml:"MaxKeys"`
	KeyCount              int               `xml:"KeyCount"`
	IsTruncated           bool              `xml:"IsTruncated"`
	NextContinuationToken string            `xml:"NextContinuationToken,omitempty"`
	Contents              []listContentsXML `xml:"Contents"`
}

type listContentsXML struct {
	Key          string `xml:"Key"`
	LastModified string `xml:"LastModified"`
	ETag         string `xml:"ETag"`
	Size         int64  `xml:"Size"`
}

func (f *fakeS3) serveList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	prefix := q.Get("prefix")
	maxKeys := 1000
	if mk := q.Get("max-keys"); mk != "" {
		if n, err := strconv.Atoi(mk); err == nil && n > 0 {
			maxKeys = n
		}
	}
	start := 0
	if tok := q.Get("continuation-token"); tok != "" {
		if n, err := strconv.Atoi(tok); err == nil && n >= 0 {
			start = n
		}
	}

	f.mu.Lock()
	var keys []string
	for k := range f.objs {
		if strings.HasPrefix(k, prefix) {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	var items []listContentsXML
	end := min(len(keys), start+maxKeys)
	if start < len(keys) {
		for _, k := range keys[start:end] {
			e := f.objs[k]
			items = append(items, listContentsXML{
				Key:          k,
				LastModified: e.mod.UTC().Format(time.RFC3339),
				ETag:         `"` + e.etag + `"`,
				Size:         int64(len(e.data)),
			})
		}
	}
	f.mu.Unlock()

	truncated := end < len(keys)
	next := ""
	if truncated {
		next = strconv.Itoa(end)
	}
	w.Header().Set("Content-Type", "application/xml")
	_ = xml.NewEncoder(w).Encode(listResultXML{
		Name:                  f.bucket,
		Prefix:                prefix,
		MaxKeys:               maxKeys,
		KeyCount:              len(items),
		IsTruncated:           truncated,
		NextContinuationToken: next,
		Contents:              items,
	})
}

func decodeAWSChunked(r io.Reader) ([]byte, error) {
	raw, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	for len(raw) > 0 {
		lineEnd := bytes.Index(raw, []byte("\r\n"))
		if lineEnd < 0 {
			return nil, fmt.Errorf("malformed aws-chunked header")
		}
		header := string(raw[:lineEnd])
		sizeHex, _, _ := strings.Cut(header, ";")
		n, err := strconv.ParseInt(sizeHex, 16, 64)
		if err != nil {
			return nil, err
		}
		raw = raw[lineEnd+2:]
		if n == 0 {
			break
		}
		if int64(len(raw)) < n+2 {
			return nil, fmt.Errorf("truncated aws-chunked payload")
		}
		out.Write(raw[:n])
		raw = raw[n+2:]
	}
	return out.Bytes(), nil
}

func (f *fakeS3) servePut(w http.ResponseWriter, r *http.Request, key string) {
	var data []byte
	var err error
	if strings.HasPrefix(r.Header.Get("X-Amz-Content-Sha256"), "STREAMING-") {
		data, err = decodeAWSChunked(r.Body)
	} else {
		data, err = io.ReadAll(r.Body)
	}
	if err != nil {
		writeS3Err(w, http.StatusBadRequest, "IncompleteBody", "read error")
		return
	}
	if wantSHA := r.Header.Get("X-Amz-Checksum-Sha256"); wantSHA != "" {
		sum := sha256.Sum256(data)
		if base64.StdEncoding.EncodeToString(sum[:]) != wantSHA {
			writeS3Err(w, http.StatusBadRequest, "XAmzContentSHA256Mismatch", "sha256 mismatch")
			return
		}
	}
	sum := md5.Sum(data)
	etag := hex.EncodeToString(sum[:])
	f.mu.Lock()
	f.objs[key] = s3Entry{
		data:        data,
		etag:        etag,
		contentType: r.Header.Get("Content-Type"),
		mod:         time.Now().UTC(),
	}
	f.mu.Unlock()
	w.Header().Set("ETag", `"`+etag+`"`)
	w.WriteHeader(http.StatusOK)
}

func (f *fakeS3) serveGet(w http.ResponseWriter, r *http.Request, key string) {
	f.mu.Lock()
	e, ok := f.objs[key]
	f.mu.Unlock()
	if !ok {
		writeS3Err(w, http.StatusNotFound, "NoSuchKey", "key not found")
		return
	}
	ct := r.URL.Query().Get("response-content-type")
	if ct == "" {
		ct = e.contentType
	}
	if ct == "" {
		ct = "application/octet-stream"
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("ETag", `"`+e.etag+`"`)
	w.Header().Set("Last-Modified", e.mod.UTC().Format(http.TimeFormat))
	w.Header().Set("Accept-Ranges", "bytes")

	total := int64(len(e.data))
	rh := r.Header.Get("Range")
	if rh == "" {
		w.Header().Set("Content-Length", strconv.FormatInt(total, 10))
		w.WriteHeader(http.StatusOK)
		if r.Method == http.MethodGet {
			_, _ = w.Write(e.data)
		}
		return
	}
	spec, ok := strings.CutPrefix(rh, "bytes=")
	if !ok {
		writeS3Err(w, http.StatusRequestedRangeNotSatisfiable, "InvalidRange", "bad range")
		return
	}
	startStr, endStr, ok := strings.Cut(spec, "-")
	if !ok {
		writeS3Err(w, http.StatusRequestedRangeNotSatisfiable, "InvalidRange", "bad range")
		return
	}
	start, err := strconv.ParseInt(startStr, 10, 64)
	if err != nil || start < 0 || start >= total {
		writeS3Err(w, http.StatusRequestedRangeNotSatisfiable, "InvalidRange", "range out of bounds")
		return
	}
	end := total - 1
	if endStr != "" {
		n, err := strconv.ParseInt(endStr, 10, 64)
		if err != nil || n < start {
			writeS3Err(w, http.StatusRequestedRangeNotSatisfiable, "InvalidRange", "range end invalid")
			return
		}
		end = min(n, total-1)
	}
	w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, total))
	w.Header().Set("Content-Length", strconv.FormatInt(end-start+1, 10))
	w.WriteHeader(http.StatusPartialContent)
	if r.Method == http.MethodGet {
		_, _ = w.Write(e.data[start : end+1])
	}
}

func TestDriverCompliance(t *testing.T) {
	drivertest.Run(t, func(t *testing.T) storage.Driver {
		return newFakeS3(t, "test-bucket").driver(t, 2) // forces multiple pages
	})
}

func TestRegisteredKindAndValidation(t *testing.T) {
	k, ok := storage.Lookup(KindID)
	if !ok {
		t.Fatalf("kind %q not registered", KindID)
	}
	if !k.HasSecrets() {
		t.Fatalf("s3 kind must report HasSecrets() = true")
	}
	for _, addr := range []string{"endpoint", "bucket"} {
		f, ok := k.Field(addr)
		if !ok || !f.ClearsSecrets {
			t.Fatalf("field %q should set ClearsSecrets = true, got %+v", addr, f)
		}
	}
	for _, secret := range []string{"accessKey", "secretKey"} {
		f, ok := k.Field(secret)
		if !ok || !f.Secret {
			t.Fatalf("field %q should set Secret = true, got %+v", secret, f)
		}
	}

	valid := storage.Config{
		"endpoint":  "s3.example.com",
		"region":    "us-east-1",
		"bucket":    "books",
		"accessKey": "ak",
		"secretKey": "sk",
	}
	d, err := storage.Open(KindID, valid, storage.Env{})
	if err != nil || d == nil {
		t.Fatalf("storage.Open(s3): (%v, %v)", d, err)
	}

	badEndpoints := []string{
		"https://secret:pass@s3.example.com",
		"http://s3.example.com",
		"s3.example.com:9000",
		"s3.example.com/path",
		"s3.example.com?x=1",
		"s3.example.com#frag",
		`s3.example.com\x`,
		"s3.example.com\n",
		"s3.example.com\x00",
		"bad host",
	}
	for _, ep := range badEndpoints {
		cfg := storage.Config{
			"endpoint":  ep,
			"region":    "us-east-1",
			"bucket":    "books",
			"accessKey": "ak",
			"secretKey": "sk",
		}
		_, err := New(cfg)
		if err == nil {
			t.Fatalf("expected error for endpoint %q", ep)
		}
		if strings.Contains(err.Error(), ep) || strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "pass") {
			t.Fatalf("error leaked endpoint value: %v", err)
		}
	}

	// Missing required field.
	if _, err := New(storage.Config{"endpoint": "s3.example.com"}); err == nil {
		t.Fatalf("expected validation error for missing fields")
	}
	// Invalid bucket names.
	for _, b := range []string{"bad/bucket", ".", "..", "mybucket?x=1", "mybucket#frag", `bad\bucket`, "a b", "a\nb", "a\x7fb"} {
		badBucket := storage.Config{
			"endpoint":  "s3.example.com",
			"region":    "us-east-1",
			"bucket":    b,
			"accessKey": "ak",
			"secretKey": "sk",
		}
		if _, err := New(badBucket); err == nil {
			t.Fatalf("expected error for invalid bucket name %q", b)
		} else if err.Error() != `storage kind "s3": bucket name is invalid` {
			t.Fatalf("unexpected error for bucket %q: %v", b, err)
		}
	}
}

func TestSafeDialContextBlocksLoopbackAndLinkLocal(t *testing.T) {
	for _, addr := range []string{"127.0.0.1", "::1", "0.0.0.0", "::", "169.254.169.254", "fe80::1", "224.0.0.1", "ff02::1"} {
		if !isBlockedIP(net.ParseIP(addr)) {
			t.Errorf("expected %s to be blocked", addr)
		}
	}
	for _, addr := range []string{"8.8.8.8", "192.168.1.10", "10.0.0.5", "2001:db8::1"} {
		if isBlockedIP(net.ParseIP(addr)) {
			t.Errorf("expected %s to be allowed", addr)
		}
	}
	dial := safeDialContext(&net.Dialer{}, net.DefaultResolver)
	for _, target := range []string{"127.0.0.1:443", "[::1]:443", "169.254.169.254:443"} {
		if _, err := dial(context.Background(), "tcp", target); !errors.Is(err, storage.ErrAccessDenied) {
			t.Errorf("dial %s = %v, want ErrAccessDenied", target, err)
		}
	}
}

func TestPresignedHTTPRoundTrip(t *testing.T) {
	ctx := context.Background()
	f := newFakeS3(t, "test-bucket")
	d := f.driver(t, 10)
	payload := []byte("presigned audio bytes")
	sum := sha256.Sum256(payload)
	shaHex := hex.EncodeToString(sum[:])

	up, err := d.PresignPut(ctx, "blobs/presigned", 5*time.Minute, shaHex, "audio/mp4")
	if err != nil {
		t.Fatalf("PresignPut: %v", err)
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPut, up.URL, bytes.NewReader(payload))
	for k, v := range up.Headers {
		req.Header.Set(k, v)
	}
	resp, err := f.srv.Client().Do(req)
	if err != nil {
		t.Fatalf("PUT presigned: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PUT presigned status = %d, want 200", resp.StatusCode)
	}

	// Wrong payload fails checksum check.
	reqBad, _ := http.NewRequestWithContext(ctx, http.MethodPut, up.URL, bytes.NewReader([]byte("tampered")))
	for k, v := range up.Headers {
		reqBad.Header.Set(k, v)
	}
	respBad, err := f.srv.Client().Do(reqBad)
	if err != nil {
		t.Fatalf("PUT bad presigned: %v", err)
	}
	respBad.Body.Close()
	if respBad.StatusCode != http.StatusBadRequest {
		t.Fatalf("PUT bad presigned status = %d, want 400", respBad.StatusCode)
	}

	getURL, err := d.PresignGet(ctx, "blobs/presigned", 5*time.Minute, "audio/mp4")
	if err != nil {
		t.Fatalf("PresignGet: %v", err)
	}
	getResp, err := f.srv.Client().Get(getURL)
	if err != nil {
		t.Fatalf("GET presigned: %v", err)
	}
	defer getResp.Body.Close()
	got, _ := io.ReadAll(getResp.Body)
	if !bytes.Equal(got, payload) || getResp.Header.Get("Content-Type") != "audio/mp4" {
		t.Fatalf("GET presigned got body=%q ct=%q", got, getResp.Header.Get("Content-Type"))
	}
}

func TestRedirectsAreRefused(t *testing.T) {
	ctx := context.Background()
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("redirect target was contacted!")
		w.WriteHeader(http.StatusOK)
	}))
	defer target.Close()

	f := newFakeS3(t, "test-bucket")
	f.hook = func(w http.ResponseWriter, r *http.Request, _ string) bool {
		http.Redirect(w, r, target.URL, http.StatusFound)
		return true
	}
	d := f.driver(t, 10)
	if err := d.Put(ctx, "blobs/x", []byte("hi"), ""); !errors.Is(err, storage.ErrUnavailable) {
		t.Fatalf("Put redirect err = %v, want ErrUnavailable", err)
	}
}

func TestErrorMappingAndCheckSteps(t *testing.T) {
	ctx := context.Background()

	t.Run("connect access denied hides remote message", func(t *testing.T) {
		f := newFakeS3(t, "test-bucket")
		f.hook = func(w http.ResponseWriter, r *http.Request, _ string) bool {
			writeS3Err(w, http.StatusForbidden, "AccessDenied", "RAW-SECRET-RESPONSE")
			return true
		}
		err := f.driver(t, 10).Check(ctx)
		var ce *storage.CheckError
		if !errors.As(err, &ce) || ce.Step != storage.CheckStepConnect || !errors.Is(err, storage.ErrAccessDenied) {
			t.Fatalf("unexpected Check error: %v", err)
		}
		if strings.Contains(err.Error(), "RAW-SECRET-RESPONSE") || strings.Contains(err.Error(), "test-secret-key") {
			t.Fatalf("Check error leaked details: %v", err)
		}
	})

	t.Run("write denied", func(t *testing.T) {
		f := newFakeS3(t, "test-bucket")
		f.hook = func(w http.ResponseWriter, r *http.Request, _ string) bool {
			if r.Method == http.MethodPut {
				writeS3Err(w, http.StatusForbidden, "AccessDenied", "no write")
				return true
			}
			return false
		}
		err := f.driver(t, 10).Check(ctx)
		var ce *storage.CheckError
		if !errors.As(err, &ce) || ce.Step != storage.CheckStepWrite || !errors.Is(err, storage.ErrAccessDenied) {
			t.Fatalf("unexpected Check write error: %v", err)
		}
	})

	t.Run("read mismatch", func(t *testing.T) {
		f := newFakeS3(t, "test-bucket")
		f.hook = func(w http.ResponseWriter, r *http.Request, key string) bool {
			if (r.Method == http.MethodGet || r.Method == http.MethodHead) && strings.HasPrefix(key, storage.CheckPrefix) {
				bad := []byte("corrupted")
				sum := md5.Sum(bad)
				w.Header().Set("Content-Type", "application/octet-stream")
				w.Header().Set("Content-Length", strconv.Itoa(len(bad)))
				w.Header().Set("ETag", `"`+hex.EncodeToString(sum[:])+`"`)
				w.Header().Set("Last-Modified", time.Now().UTC().Format(http.TimeFormat))
				w.WriteHeader(http.StatusOK)
				if r.Method == http.MethodGet {
					_, _ = w.Write(bad)
				}
				return true
			}
			return false
		}
		err := f.driver(t, 10).Check(ctx)
		var ce *storage.CheckError
		if !errors.As(err, &ce) || ce.Step != storage.CheckStepRead || !errors.Is(err, storage.ErrRefusedContent) {
			t.Fatalf("unexpected Check read error: %v", err)
		}
		// Probe object must have been cleaned up.
		objs, _ := storage.ListAll(ctx, f.driver(t, 10), storage.CheckPrefix)
		if len(objs) != 0 {
			t.Fatalf("probe left behind after failed read: %+v", objs)
		}
	})

	t.Run("delete denied", func(t *testing.T) {
		f := newFakeS3(t, "test-bucket")
		f.hook = func(w http.ResponseWriter, r *http.Request, _ string) bool {
			if r.Method == http.MethodDelete {
				writeS3Err(w, http.StatusForbidden, "AccessDenied", "no delete")
				return true
			}
			return false
		}
		err := f.driver(t, 10).Check(ctx)
		var ce *storage.CheckError
		if !errors.As(err, &ce) || ce.Step != storage.CheckStepDelete || !errors.Is(err, storage.ErrAccessDenied) {
			t.Fatalf("unexpected Check delete error: %v", err)
		}
	})

	t.Run("status mapping", func(t *testing.T) {
		cases := []struct {
			code int
			want error
		}{
			{http.StatusNotFound, storage.ErrNotFound},
			{http.StatusUnauthorized, storage.ErrAccessDenied},
			{http.StatusForbidden, storage.ErrAccessDenied},
			{http.StatusRequestedRangeNotSatisfiable, storage.ErrInvalidRange},
			{http.StatusBadRequest, storage.ErrRefusedContent},
			{http.StatusInternalServerError, storage.ErrUnavailable},
		}
		for _, tc := range cases {
			if got := mapStatusError(tc.code); !errors.Is(got, tc.want) {
				t.Errorf("mapStatusError(%d) = %v, want %v", tc.code, got, tc.want)
			}
		}
	})
}

type errReader struct{ err error }

func (e errReader) Read([]byte) (int, error) { return 0, e.err }

func TestPutStreamReaderErrorAndZeroLengthExtra(t *testing.T) {
	ctx := context.Background()
	f := newFakeS3(t, "test-bucket")
	d := f.driver(t, 10)
	payload := []byte("hello")
	sum := sha256.Sum256(payload)
	if _, err := d.PutStream(ctx, "blobs/err", errReader{err: errors.New("boom")}, int64(len(payload)), hex.EncodeToString(sum[:]), ""); !errors.Is(err, storage.ErrUnavailable) {
		t.Fatalf("PutStream reader error = %v, want ErrUnavailable", err)
	}
	if _, err := d.PutStream(ctx, "blobs/empty-extra", bytes.NewReader([]byte("x")), 0, emptySHA256Hex, ""); !errors.Is(err, storage.ErrRefusedContent) {
		t.Fatalf("PutStream empty with extra byte = %v, want ErrRefusedContent", err)
	}
	if _, err := d.PutStream(ctx, "blobs/empty-bad-sha", bytes.NewReader(nil), 0, hex.EncodeToString(sum[:]), ""); !errors.Is(err, storage.ErrRefusedContent) {
		t.Fatalf("PutStream empty bad sha = %v, want ErrRefusedContent", err)
	}
	if _, err := d.PutStream(ctx, "blobs/empty-err", errReader{err: errors.New("boom")}, 0, emptySHA256Hex, ""); !errors.Is(err, storage.ErrUnavailable) {
		t.Fatalf("PutStream empty read err = %v, want ErrUnavailable", err)
	}

	canceled, cancel := context.WithCancel(ctx)
	cancel()
	for _, tc := range []struct {
		name string
		err  error
	}{
		{"List", d.List(canceled, "", func([]storage.Object) error { return nil })},
		{"Open", func() error { _, _, err := d.Open(canceled, "blobs/a", nil); return err }()},
		{"Put", d.Put(canceled, "blobs/a", payload, "")},
		{"PutStream", func() error {
			_, err := d.PutStream(canceled, "blobs/a", bytes.NewReader(payload), int64(len(payload)), hex.EncodeToString(sum[:]), "")
			return err
		}()},
		{"Delete", d.Delete(canceled, "blobs/a")},
	} {
		if !errors.Is(tc.err, context.Canceled) || !errors.Is(tc.err, storage.ErrUnavailable) {
			t.Fatalf("%s canceled err = %v, want ErrUnavailable wrapping context.Canceled", tc.name, tc.err)
		}
	}
}
