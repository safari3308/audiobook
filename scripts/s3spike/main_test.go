package main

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
	"log"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/minio/minio-go/v7"

	"github.com/safari3308/audiobook/internal/library"
)

const (
	testAccess = "AKIDTESTTESTTEST"
	testSecret = "secret-that-must-not-show"
	testOrigin = "https://book.example.com"
	testBucket = "shelf"
	pageLimit  = 1000
)

// faults are the ways a fake store misbehaves.
type faults struct {
	noChecksum      bool   // any body is stored
	storesRefused   bool   // a wrong body is stored and then refused
	crashesOnWrong  bool   // a wrong body is answered with 501
	refusesOther    string // a wrong body is refused with this status and code, for another reason
	badDigest       bool   // a wrong body is refused with BadDigest
	stickyKey       string // the delete of keys with this suffix fails
	refusesUploads  bool   // every upload through a signed URL is refused, with the URL in the answer
	noPreflight     bool   // OPTIONS answers without CORS headers
	noCORS          bool   // no CORS header anywhere
	noPutMethod     bool   // the preflight does not allow PUT
	noHeaders       bool   // the preflight does not allow the signed headers
	ignoreType      bool   // response-content-type is ignored
	refuseType      bool   // response-content-type is refused
	noRange         bool
	public          bool // anyone may read and list
	oneListingPage  bool // never says that a listing goes on
	badETag         bool
	oldClock        bool
	noDelete        bool
	forgetsDelete   bool // delete answers ok and keeps the object
	lostRecords     bool // an overwrite is ignored
	emptyForMissing bool // a missing key reads as empty
	noBucket        bool
}

type object struct {
	body []byte
	typ  string
}

type fakeS3 struct {
	mu      sync.Mutex
	faults  faults
	objects map[string]object
	lists   int
	sizes   []int // of the uploads through signed URLs
}

func s3Error(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(status)
	fmt.Fprintf(w, "<Error><Code>%s</Code><Message>%s</Message></Error>", code, message)
}

func (f *fakeS3) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	key := strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, "/"+testBucket), "/")
	signed := q.Has("X-Amz-Signature") || r.Header.Get("Authorization") != ""
	if origin := r.Header.Get("Origin"); origin != "" && !f.faults.noCORS && r.Method != http.MethodOptions {
		w.Header().Set("Access-Control-Allow-Origin", origin)
	}
	if r.Method == http.MethodOptions {
		if !f.faults.noCORS && !f.faults.noPreflight {
			w.Header().Set("Access-Control-Allow-Origin", r.Header.Get("Origin"))
			if !f.faults.noPutMethod {
				w.Header().Set("Access-Control-Allow-Methods", "GET, PUT")
			}
			if !f.faults.noHeaders {
				w.Header().Set("Access-Control-Allow-Headers", r.Header.Get("Access-Control-Request-Headers"))
			}
		}
		return
	}
	if !signed && !f.faults.public {
		s3Error(w, http.StatusForbidden, "AccessDenied", "anonymous")
		return
	}
	if f.faults.noBucket {
		s3Error(w, http.StatusNotFound, "NoSuchBucket", "no "+testSecret)
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case r.Method == http.MethodGet && key == "":
		f.list(w, q.Get("prefix"), q.Get("continuation-token"))
	case r.Method == http.MethodPut:
		f.put(w, r, key)
	case r.Method == http.MethodGet || r.Method == http.MethodHead:
		f.get(w, r, key)
	case r.Method == http.MethodDelete:
		if f.faults.noDelete || (f.faults.stickyKey != "" && strings.HasSuffix(key, f.faults.stickyKey)) {
			s3Error(w, http.StatusForbidden, "AccessDenied", "no delete")
			return
		}
		if !f.faults.forgetsDelete {
			delete(f.objects, key)
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func (f *fakeS3) put(w http.ResponseWriter, r *http.Request, key string) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return
	}
	if strings.HasPrefix(r.Header.Get("X-Amz-Content-Sha256"), "STREAMING-") {
		body = dechunk(body)
	}
	if want := r.Header.Get("X-Amz-Checksum-Sha256"); r.URL.Query().Has("X-Amz-Signature") {
		if f.faults.refusesUploads {
			s3Error(w, http.StatusForbidden, "SignatureDoesNotMatch",
				"https://"+r.Host+r.URL.String()+" "+testSecret)
			return
		}
		f.sizes = append(f.sizes, len(body))
		sum := sha256.Sum256(body)
		if want != base64.StdEncoding.EncodeToString(sum[:]) && !f.faults.noChecksum {
			if f.faults.crashesOnWrong {
				s3Error(w, http.StatusNotImplemented, "NotImplemented", "")
				return
			}
			if f.faults.storesRefused {
				f.objects[key] = object{body: body, typ: r.Header.Get("Content-Type")}
			}
			if other := f.faults.refusesOther; other != "" {
				status, code, _ := strings.Cut(other, " ")
				n, _ := strconv.Atoi(status)
				s3Error(w, n, code, "")
				return
			}
			if f.faults.badDigest {
				s3Error(w, http.StatusBadRequest, "BadDigest", "")
				return
			}
			s3Error(w, http.StatusBadRequest, "XAmzContentChecksumMismatch", "")
			return
		}
	}
	if _, ok := f.objects[key]; !ok || !f.faults.lostRecords {
		f.objects[key] = object{body: body, typ: r.Header.Get("Content-Type")}
	}
	sum := md5.Sum(body)
	w.Header().Set("ETag", `"`+hex.EncodeToString(sum[:])+`"`)
}

// dechunk removes the aws-chunked framing of a streamed upload.
func dechunk(in []byte) []byte {
	var out []byte
	for {
		head, rest, ok := bytes.Cut(in, []byte("\r\n"))
		if !ok {
			return out
		}
		size, _, _ := strings.Cut(string(head), ";")
		n, err := strconv.ParseInt(size, 16, 64)
		if err != nil || n == 0 || int(n)+2 > len(rest) {
			return out
		}
		out = append(out, rest[:n]...)
		in = rest[n+2:]
	}
}

func (f *fakeS3) get(w http.ResponseWriter, r *http.Request, key string) {
	o, ok := f.objects[key]
	if !ok {
		if f.faults.emptyForMissing {
			o = object{}
		} else {
			s3Error(w, http.StatusNotFound, "NoSuchKey", "missing")
			return
		}
	}
	typ := o.typ
	if asked := r.URL.Query().Get("response-content-type"); asked != "" {
		if f.faults.refuseType {
			s3Error(w, http.StatusNotImplemented, "NotImplemented", "")
			return
		}
		if !f.faults.ignoreType {
			typ = asked
		}
	}
	w.Header().Set("Content-Type", typ)
	sum := md5.Sum(o.body)
	w.Header().Set("ETag", `"`+hex.EncodeToString(sum[:])+`"`)
	w.Header().Set("Last-Modified", time.Now().UTC().Format(http.TimeFormat))
	if f.faults.noRange {
		r.Header.Del("Range")
	}
	http.ServeContent(w, r, "", time.Now(), bytes.NewReader(o.body))
}

func (f *fakeS3) list(w http.ResponseWriter, prefix, token string) {
	f.lists++
	type content struct {
		Key          string
		Size         int
		ETag         string
		LastModified string
	}
	var res struct {
		XMLName               xml.Name `xml:"ListBucketResult"`
		IsTruncated           bool
		NextContinuationToken string
		Contents              []content
	}
	modified := time.Now()
	if f.faults.oldClock {
		modified = modified.Add(-24 * time.Hour)
	}
	for _, k := range slices.Sorted(maps.Keys(f.objects)) {
		if !strings.HasPrefix(k, prefix) || k <= token {
			continue
		}
		if len(res.Contents) == pageLimit {
			if !f.faults.oneListingPage {
				res.IsTruncated, res.NextContinuationToken = true, res.Contents[pageLimit-1].Key
			}
			break
		}
		sum := md5.Sum(f.objects[k].body)
		etag := hex.EncodeToString(sum[:])
		if f.faults.badETag {
			etag = "0123-1"
		}
		res.Contents = append(res.Contents, content{k, len(f.objects[k].body), `"` + etag + `"`, modified.UTC().Format("2006-01-02T15:04:05.000Z")})
	}
	w.Header().Set("Content-Type", "application/xml")
	_ = xml.NewEncoder(w).Encode(res)
}

// start serves a fake over https and makes the clients of minio and of the uploader trust it. Tests that use
// it cannot run in parallel.
func start(t *testing.T, fl faults) (*fakeS3, string) {
	t.Helper()
	f := &fakeS3{faults: fl, objects: map[string]object{"blobs/keep": {body: []byte("a Book's blob")}}}
	srv := httptest.NewUnstartedServer(f)
	srv.Config.ErrorLog = log.New(io.Discard, "", 0) // dropped connections are expected
	srv.StartTLS()
	t.Cleanup(srv.Close)
	transport := srv.Client().Transport.(*http.Transport)
	transport.MaxIdleConnsPerHost = workers
	oldMinio, oldDefault := minio.DefaultTransport, http.DefaultTransport
	minio.DefaultTransport = func(bool) (*http.Transport, error) { return transport.Clone(), nil }
	http.DefaultTransport = transport
	t.Cleanup(func() { minio.DefaultTransport, http.DefaultTransport = oldMinio, oldDefault })
	return f, strings.TrimPrefix(srv.URL, "https://")
}

func envFile(t *testing.T, extra string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "env")
	data := "# test\nexport S3_ACCESS_KEY=" + testAccess + "\nS3_SECRET_KEY='" + testSecret +
		"'\nS3_REGION=us-east-1\nS3_BUCKET=" + testBucket + "\nnot a variable\n" + extra
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func spikeRun(t *testing.T, fl faults) (int, string, *fakeS3) {
	t.Helper()
	f, host := start(t, fl)
	var out bytes.Buffer
	code := run(context.Background(), context.Background(), []string{"-env", envFile(t, ""), "-endpoint", host, "-origin", testOrigin + "/"}, &out)
	text := out.String()
	for _, secret := range []string{testSecret, testAccess, "X-Amz-Signature", "X-Amz-Credential", "https://" + host} {
		if strings.Contains(text, secret) {
			t.Errorf("the output holds %q:\n%s", secret, text)
		}
	}
	return code, text, f
}

func TestGoodStorePasses(t *testing.T) {
	code, out, f := spikeRun(t, faults{})
	if code != 0 || strings.Contains(out, "FAIL") || strings.Contains(out, "WARN") {
		t.Fatalf("code %d:\n%s", code, out)
	}
	for _, want := range []string{"listing over 1,000 keys pages", "1001 keys", "unsigned listing is refused", "CORS preflight for PUT", "no object left"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
	if len(f.objects) != 1 {
		t.Errorf("objects left besides the one that was there: %d", len(f.objects)-1)
	}
}

func TestMisbehavingStores(t *testing.T) {
	tests := []struct {
		name   string
		faults faults
		fail   string // the start of a line of the output
		leaves bool   // the fault keeps objects in the bucket
	}{
		{"checksum not enforced", faults{noChecksum: true}, "FAIL  wrong body against a signed checksum", false},
		{"refused but stored", faults{storesRefused: true}, "FAIL  wrong body against a signed checksum", false},
		{"no clear refusal", faults{crashesOnWrong: true}, "FAIL  wrong body against a signed checksum", false},
		{"refused for another reason", faults{refusesOther: "403 AccessDenied"}, "FAIL  wrong body against a signed checksum", false},
		{"refused as too slow", faults{refusesOther: "408 RequestTimeout"}, "FAIL  wrong body against a signed checksum", false},
		{"refused with another 400", faults{refusesOther: "400 EntityTooLarge"}, "FAIL  wrong body against a signed checksum", false},
		{"uploads refused", faults{refusesUploads: true}, "FAIL  presigned PUT with signed checksum", false},
		{"no CORS on preflight", faults{noPreflight: true}, "FAIL  CORS preflight for PUT", false},
		{"no CORS at all", faults{noCORS: true}, "FAIL  CORS header on GET", false},
		{"PUT not allowed", faults{noPutMethod: true}, "FAIL  CORS preflight for PUT", false},
		{"headers not allowed", faults{noHeaders: true}, "FAIL  CORS preflight for GET", false},
		{"type refused", faults{refuseType: true}, "FAIL  GET with response-content-type", false},
		{"no Range", faults{noRange: true}, "FAIL  presigned GET with Range", false},
		{"public bucket", faults{public: true}, "FAIL  unsigned GET is refused", false},
		{"listing does not page", faults{oneListingPage: true}, "FAIL  listing over 1,000 keys pages", false},
		{"ETag is not MD5", faults{badETag: true}, "FAIL  listing: size, and ETag equal to MD5", false},
		{"clock is off", faults{oldClock: true}, "FAIL  listing: modification time", false},
		{"delete refused", faults{noDelete: true}, "FAIL  delete (cleanup)", true},
		{"delete does nothing", faults{forgetsDelete: true}, "FAIL  delete (cleanup)", true},
		{"overwrite ignored", faults{lostRecords: true}, "FAIL  write, read and overwrite", false},
		{"missing key reads", faults{emptyForMissing: true}, "FAIL  a missing object", false},
		{"no bucket", faults{noBucket: true}, "FAIL  bucket reachable", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, out, f := spikeRun(t, tt.faults)
			if code != 1 || !strings.Contains(out, "\n"+tt.fail) {
				t.Fatalf("code %d, want a line %q:\n%s", code, tt.fail, out)
			}
			if !tt.leaves && len(f.objects) != 1 {
				t.Errorf("%d objects left:\n%s", len(f.objects)-1, out)
			}
		})
	}
}

func TestBadDigestIsARefusal(t *testing.T) {
	code, out, _ := spikeRun(t, faults{badDigest: true})
	if code != 0 || !strings.Contains(out, "refused with 400") {
		t.Fatalf("code %d:\n%s", code, out)
	}
}

func TestLargeUploadIsSentOnce(t *testing.T) {
	f, host := start(t, faults{})
	var out bytes.Buffer
	code := run(context.Background(), context.Background(), []string{"-env", envFile(t, ""), "-endpoint", host, "-origin", testOrigin, "-size-mib", "3"}, &out)
	if code != 0 || !slices.Equal(f.sizes, []int{3 << 20, wrongSize}) {
		t.Fatalf("code %d, uploads %v:\n%s", code, f.sizes, out.String())
	}
}

func TestCleanupGoesOnAfterAFailedDelete(t *testing.T) {
	code, out, f := spikeRun(t, faults{stickyKey: "many/0000"})
	if code != 1 || !strings.Contains(out, "1 objects are still there: status 403 AccessDenied") || len(f.objects) != 2 {
		t.Fatalf("code %d, %d objects:\n%s", code, len(f.objects), out)
	}
}

func TestIgnoredResponseTypeWarns(t *testing.T) {
	code, out, _ := spikeRun(t, faults{ignoreType: true})
	if code != 0 || !strings.Contains(out, "WARN  GET with response-content-type") {
		t.Fatalf("code %d:\n%s", code, out)
	}
}

func TestInterruptedRunStillCleansUp(t *testing.T) {
	f, host := start(t, faults{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var out bytes.Buffer
	// Ends the run as an interrupt would, once the upload has passed.
	w := writerFunc(func(p []byte) (int, error) {
		if bytes.Contains(p, []byte("presigned PUT with signed checksum")) {
			cancel()
		}
		return out.Write(p)
	})
	code := run(ctx, context.Background(), []string{"-env", envFile(t, "S3_ENDPOINT="+host+"\n")}, w)
	if code != 1 || !strings.Contains(out.String(), "stopped early") || !strings.Contains(out.String(), "no object left") {
		t.Fatalf("code %d:\n%s", code, out.String())
	}
	if len(f.objects) != 1 {
		t.Errorf("%d objects left", len(f.objects)-1)
	}
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

func TestUnreachableHost(t *testing.T) {
	var out bytes.Buffer
	// Port 1 of the loopback address refuses connections.
	code := run(context.Background(), context.Background(), []string{"-env", envFile(t, ""), "-endpoint", "127.0.0.1:1"}, &out)
	if code != 1 || !strings.Contains(out.String(), "FAIL  bucket reachable") || strings.Contains(out.String(), "https://") {
		t.Fatalf("code %d:\n%s", code, out.String())
	}
}

func TestConfig(t *testing.T) {
	full := envFile(t, "")
	missing := filepath.Join(t.TempDir(), "env")
	if err := os.WriteFile(missing, []byte("S3_ACCESS_KEY="+testAccess+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, tt := range map[string]struct {
		args []string
		code int
		want string
	}{
		"no env":        {nil, 1, "-env is required"},
		"no such file":  {[]string{"-env", missing + "x"}, 1, "no such file"},
		"missing value": {[]string{"-env", missing}, 1, "S3_SECRET_KEY is missing"},
		"no endpoint":   {[]string{"-env", full}, 1, "pass -endpoint"},
		"scheme":        {[]string{"-env", full, "-endpoint", "https://s3.example.com"}, 1, "no https://"},
		"bad endpoint":  {[]string{"-env", full, "-endpoint", "a b"}, 1, "check the endpoint"},
		"size":          {[]string{"-env", full, "-endpoint", "s3.example.com", "-size-mib", "201"}, 1, "-size-mib"},
		"unknown flag":  {[]string{"-nope"}, 2, "flag provided"},
	} {
		var out bytes.Buffer
		code := run(context.Background(), context.Background(), tt.args, &out)
		if code != tt.code || !strings.Contains(out.String(), tt.want) || strings.Contains(out.String(), testSecret) {
			t.Errorf("%s: code %d, output %q", name, code, out.String())
		}
	}
}

func TestOracleEndpointFromNamespace(t *testing.T) {
	for _, tt := range []struct{ env, flag string }{{"", "ns"}, {"S3_NAMESPACE=ns\n", ""}} {
		cfg, err := config(envFile(t, tt.env), "", tt.flag)
		if err != nil || cfg.Endpoint != "ns.compat.objectstorage.us-east-1.oraclecloud.com" {
			t.Errorf("endpoint %q, %v", cfg.Endpoint, err)
		}
	}
	cfg, err := config(envFile(t, "S3_ENDPOINT=s3.example.com\n"), "", "ns")
	if err != nil || cfg.Endpoint != "s3.example.com" {
		t.Errorf("endpoint %q, %v", cfg.Endpoint, err)
	}
}

func TestDescribeKeepsServerTextOut(t *testing.T) {
	for _, tt := range []struct {
		err  error
		want string
	}{
		{&library.UploadStatusError{Code: 403, Body: "<Code>Denied</Code><Message>x</Message>"}, "status 403 Denied"},
		{&library.UploadStatusError{Code: 502, Body: "<html>x</html>"}, "status 502"},
		{minio.ErrorResponse{StatusCode: 403, Code: "AccessDenied", Message: "x"}, "status 403 AccessDenied"},
		{errors.New("plain"), "plain"},
	} {
		if got := describe(tt.err); got != tt.want {
			t.Errorf("describe = %q, want %q", got, tt.want)
		}
	}
}

func TestQuickLeavesOutTheLongListing(t *testing.T) {
	f, host := start(t, faults{oneListingPage: true})
	var out bytes.Buffer
	code := run(context.Background(), context.Background(), []string{"-env", envFile(t, ""), "-endpoint", host, "-origin", testOrigin, "-quick"}, &out)
	text := out.String()
	if code != 0 || !strings.Contains(text, "SKIP  listing over 1,000 keys pages") || strings.Contains(text, "written:") || len(f.objects) != 1 {
		t.Fatalf("code %d, %d objects:\n%s", code, len(f.objects), text)
	}
}
