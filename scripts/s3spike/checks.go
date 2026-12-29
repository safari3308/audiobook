package main

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/minio/minio-go/v7"

	"github.com/safari3308/audiobook/internal/library"
)

const (
	// manyKeys is more than one page of a listing.
	manyKeys = 1001
	workers  = 16
	audio    = "audio/mp4"
	// maxSkew is how far the store's clock may be from ours: the cleanup of Hosting judges the age of a blob by
	// the time the store gives it.
	maxSkew = 15 * time.Minute
	// wrongSize is the size of the body of the wrong-body check. It stays small so that -size-mib costs its
	// data only once.
	wrongSize = 64 << 10
	// doNotDeploy ends a failure that would stop publishing or playing.
	doNotDeploy = "do not use this storage"
)

type spike struct {
	api    library.ObjectClient
	cfg    library.S3Config
	origin string
	size   int
	prefix string
	out    io.Writer
	http   *http.Client
	ok     bool

	mu   sync.Mutex
	made map[string]bool // every key that may exist, to be removed at the end
}

func newSpike(api library.ObjectClient, cfg library.S3Config, origin string, size int, out io.Writer) *spike {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return &spike{
		api: api, cfg: cfg, origin: origin, size: size, out: out, ok: true,
		prefix: "spike/" + hex.EncodeToString(b) + "/",
		made:   map[string]bool{},
		http: &http.Client{
			Timeout:       time.Minute,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

var (
	urlRe   = regexp.MustCompile(`(?i)https?://[^\s"'?]*\?[^\s"']*`) // a signed URL has a query
	queryRe = regexp.MustCompile(`(?i)X-Amz-[A-Za-z-]+=[^&\s"']+`)
	codeRe  = regexp.MustCompile(`<Code>([A-Za-z0-9]{1,64})</Code>`)
)

// print writes one line. Everything goes through it, because an error or a header of the store may repeat a
// signed URL or a key.
func (s *spike) print(format string, args ...any) {
	line := fmt.Sprintf(format, args...)
	for _, secret := range []string{s.cfg.SecretKey, s.cfg.AccessKey} {
		line = strings.ReplaceAll(line, secret, "[redacted]")
	}
	line = urlRe.ReplaceAllString(line, "[url]")
	line = queryRe.ReplaceAllString(line, "[redacted]")
	line = strings.Map(func(r rune) rune {
		if r < ' ' {
			return ' '
		}
		return r
	}, line)
	fmt.Fprintln(s.out, line)
}

func (s *spike) result(name string, err error, detail string) bool {
	if err != nil {
		s.ok = false
		s.print("FAIL  %-44s %s", name, describe(err))
		return false
	}
	s.print("PASS  %-44s %s", name, detail)
	return true
}

func (s *spike) warn(name, text string) { s.print("WARN  %-44s %s", name, text) }

// errorCode is the S3 error code in the answer to a refused upload, or "".
func errorCode(up *library.UploadStatusError) string {
	if m := codeRe.FindStringSubmatch(up.Body); m != nil {
		return m[1]
	}
	return ""
}

// describe says what went wrong without the text a server sent: only statuses and error codes.
func describe(err error) string {
	var up *library.UploadStatusError
	if errors.As(err, &up) {
		return strings.TrimSpace(fmt.Sprintf("status %d %s", up.Code, errorCode(up)))
	}
	var resp minio.ErrorResponse
	if errors.As(err, &resp) && resp.StatusCode != 0 {
		return fmt.Sprintf("status %d %s", resp.StatusCode, resp.Code)
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		return fmt.Sprintf("%s request failed: %v", ue.Op, ue.Err)
	}
	return err.Error()
}

func (s *spike) key(name string) string {
	k := s.prefix + name
	s.mu.Lock()
	defer s.mu.Unlock()
	s.made[k] = true
	return k
}

// run goes through the checks and removes what it made, also when ctx ends. It reports whether all passed.
func (s *spike) run(ctx context.Context) (passed bool) {
	_, err := s.api.List(ctx, s.prefix)
	if !s.result("bucket reachable (list)", err, "") {
		return false
	}
	defer func() {
		s.cleanup(context.WithoutCancel(ctx))
		passed = s.ok // the cleanup is a check too
	}()

	data := make([]byte, s.size)
	_, _ = rand.Read(data)
	blob := s.key("blob")
	if s.signedPut(ctx, blob, data) {
		s.listed(ctx, blob, data)
		s.wrongBody(ctx)
		s.download(ctx, blob, data)
	} else {
		s.print("SKIP  the checks of the uploaded blob: there is none")
	}
	s.records(ctx)
	s.paging(ctx)
	if err := ctx.Err(); err != nil {
		s.result("all checks ran", fmt.Errorf("stopped early: %w", err), "")
	}
	return s.ok
}

// put uploads body through the URL Hosting would give Studio for a file with the checksum of declared.
func (s *spike) put(ctx context.Context, key string, declared, body []byte) error {
	sum := sha256.Sum256(declared)
	target, headers, err := s.api.PresignPut(ctx, key, 6*time.Hour, base64.StdEncoding.EncodeToString(sum[:]), audio)
	if err != nil {
		return err
	}
	return library.PutPresigned(ctx, library.Upload{URL: target, Headers: headers}, bytes.NewReader(body), int64(len(body)))
}

func (s *spike) signedPut(ctx context.Context, key string, data []byte) bool {
	start := time.Now()
	err := s.put(ctx, key, data, data)
	if err != nil {
		err = fmt.Errorf("%s after %s: %s", describe(err), time.Since(start).Round(time.Second), doNotDeploy)
	}
	return s.result("presigned PUT with signed checksum and type", err,
		fmt.Sprintf("%d MiB in %s", len(data)>>20, time.Since(start).Round(time.Millisecond)))
}

// find returns the listed object of a key, as the commit of Hosting reads it.
func (s *spike) find(ctx context.Context, key string) (library.ObjectInfo, bool, error) {
	objs, err := s.api.List(ctx, key)
	if err != nil {
		return library.ObjectInfo{}, false, err
	}
	for _, o := range objs {
		if o.Key == key {
			return o, true, nil
		}
	}
	return library.ObjectInfo{}, false, nil
}

func (s *spike) listed(ctx context.Context, key string, data []byte) {
	o, found, err := s.find(ctx, key)
	sum := md5.Sum(data)
	switch {
	case err != nil:
	case !found:
		err = errors.New("the uploaded object is not listed")
	case strings.Trim(o.ETag, `"`) != hex.EncodeToString(sum[:]):
		err = fmt.Errorf("the ETag is not the MD5 of the content: %s", doNotDeploy)
	case o.Size != int64(len(data)):
		err = fmt.Errorf("size %d, want %d", o.Size, len(data))
	}
	if !s.result("listing: size, and ETag equal to MD5", err, "") {
		return
	}
	skew := time.Since(o.LastModified).Abs()
	if skew > maxSkew {
		err = fmt.Errorf("the store's time differs by %s: the cleanup could delete new files; set its clock", skew.Round(time.Minute))
	}
	s.result("listing: modification time is current", err, "")
}

// checksumCodes are the error codes by which a store says that the body does not have the signed checksum.
var checksumCodes = []string{"XAmzContentChecksumMismatch", "BadDigest"}

// wrongBody sends other bytes of the same length under a signed checksum. Integrity rests on the store
// refusing them because of the checksum (ADR-0005), so a refusal for any other reason does not count.
func (s *spike) wrongBody(ctx context.Context) {
	const name = "wrong body against a signed checksum"
	key := s.key("wrong")
	data := make([]byte, wrongSize)
	_, _ = rand.Read(data)
	other := bytes.Clone(data)
	other[0] ^= 0xff
	err := s.put(ctx, key, data, other)
	var up *library.UploadStatusError
	switch {
	case err == nil:
		s.result(name, fmt.Errorf("it was accepted: %s", doNotDeploy), "")
		return
	case !errors.As(err, &up) || up.Code != http.StatusBadRequest || !slices.Contains(checksumCodes, errorCode(up)):
		s.result(name, fmt.Errorf("not clearly refused: %s", describe(err)), "")
		return
	}
	_, found, err := s.find(ctx, key)
	if err == nil && found {
		err = fmt.Errorf("refused with %d, but the object was stored: %s", up.Code, doNotDeploy)
	}
	s.result(name, err, fmt.Sprintf("refused with %d", up.Code))
}

type answer struct {
	status int
	header http.Header
	body   []byte
}

func (s *spike) request(ctx context.Context, method, target string, headers map[string]string) (answer, error) {
	req, err := http.NewRequestWithContext(ctx, method, target, nil)
	if err != nil {
		return answer{}, errors.New("bad URL")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := s.http.Do(req)
	if err != nil {
		return answer{}, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return answer{}, err
	}
	return answer{status: resp.StatusCode, header: resp.Header, body: body}, nil
}

// download checks what a browser does with a presigned GET.
func (s *spike) download(ctx context.Context, key string, data []byte) {
	get, err := s.api.PresignGet(ctx, key, 6*time.Hour, audio)
	if !s.result("presign GET", err, "") {
		return
	}
	a, err := s.request(ctx, http.MethodGet, get, map[string]string{"Range": "bytes=10-109", "Origin": s.origin})
	if err == nil && (a.status != http.StatusPartialContent || !bytes.Equal(a.body, data[10:110])) {
		err = fmt.Errorf("status %d, want 206 with the asked bytes", a.status)
	}
	s.result("presigned GET with Range", err, "206")
	if err == nil {
		acao := a.header.Get("Access-Control-Allow-Origin")
		if !s.allowsOrigin(acao) {
			err = fmt.Errorf("Access-Control-Allow-Origin is %q for origin %s", acao, s.origin)
		}
		s.result("CORS header on GET", err, "allow-origin "+acao)
	}
	s.responseType(ctx)
	s.preflight(ctx, http.MethodGet, get, "range")
	sum := sha256.Sum256(data)
	put, _, err := s.api.PresignPut(ctx, s.key("preflight"), time.Hour, base64.StdEncoding.EncodeToString(sum[:]), audio)
	if s.result("presign PUT", err, "") {
		s.preflight(ctx, http.MethodPut, put, "content-type", "x-amz-checksum-sha256")
	}
	s.anonymous(ctx, get, data)
}

// responseType asks for another type than the object was stored with, so that a store that ignores the
// parameter cannot pass by chance.
func (s *spike) responseType(ctx context.Context) {
	const name = "GET with response-content-type"
	key := s.key("typed.json")
	err := s.api.Put(ctx, key, []byte(`{}`)) // stored as application/json
	var target string
	if err == nil {
		target, err = s.api.PresignGet(ctx, key, time.Hour, audio)
	}
	var a answer
	if err == nil {
		a, err = s.request(ctx, http.MethodGet, target, nil)
	}
	if err == nil && a.status/100 != 2 {
		err = fmt.Errorf("status %d: %s", a.status, doNotDeploy)
	}
	if got := a.header.Get("Content-Type"); err == nil && got != audio {
		// Not a failure: the reader notices and fetches the Part again (ADR-0005).
		s.warn(name, fmt.Sprintf("answered %q: the parameter is ignored; the reader fetches such a Part twice", got))
		return
	}
	s.result(name, err, audio)
}

func (s *spike) allowsOrigin(acao string) bool { return acao == "*" || acao == s.origin }

// preflight asks what a browser asks before a cross-origin request, and judges the answer as a browser does.
func (s *spike) preflight(ctx context.Context, method, target string, headers ...string) {
	a, err := s.request(ctx, http.MethodOptions, target, map[string]string{
		"Origin":                         s.origin,
		"Access-Control-Request-Method":  method,
		"Access-Control-Request-Headers": strings.Join(headers, ","),
	})
	if err == nil {
		list := func(name string) []string {
			var out []string
			for _, v := range a.header.Values(name) {
				for _, part := range strings.Split(v, ",") {
					out = append(out, strings.ToLower(strings.TrimSpace(part)))
				}
			}
			return out
		}
		allowed := func(values []string, want string) bool {
			return slices.Contains(values, "*") || slices.Contains(values, strings.ToLower(want))
		}
		switch acao := a.header.Get("Access-Control-Allow-Origin"); {
		case a.status/100 != 2:
			err = fmt.Errorf("status %d", a.status)
		case !s.allowsOrigin(acao):
			err = fmt.Errorf("Access-Control-Allow-Origin is %q for origin %s", acao, s.origin)
		case method != http.MethodGet && !allowed(list("Access-Control-Allow-Methods"), method):
			err = fmt.Errorf("Access-Control-Allow-Methods lacks %s", method)
		default:
			for _, h := range headers {
				if !allowed(list("Access-Control-Allow-Headers"), h) {
					err = fmt.Errorf("Access-Control-Allow-Headers lacks %s", h)
					break
				}
			}
		}
	}
	s.result("CORS preflight for "+method, err, fmt.Sprintf("status %d", a.status))
}

// anonymous checks that the bucket is private: the same address without a signature is refused.
func (s *spike) anonymous(ctx context.Context, signed string, data []byte) {
	u, err := url.Parse(signed)
	if err != nil {
		s.result("unsigned GET is refused", errors.New("bad URL"), "")
		return
	}
	u.RawQuery = ""
	refused := func(name, target string) {
		a, err := s.request(ctx, http.MethodGet, target, nil)
		if err == nil && (a.status < 400 || a.status >= 500 || bytes.Contains(a.body, data[:64])) {
			err = fmt.Errorf("status %d: the bucket must be private", a.status)
		}
		s.result(name, err, fmt.Sprintf("status %d", a.status))
	}
	refused("unsigned GET is refused", u.String())
	u.Path, u.RawPath = "/"+s.cfg.Bucket, ""
	u.RawQuery = "list-type=2"
	refused("unsigned listing is refused", u.String())
}

func (s *spike) read(ctx context.Context, key string) ([]byte, error) {
	rc, err := s.api.Get(ctx, key)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(io.LimitReader(rc, 1<<20))
}

// records does what Hosting does with the record of a Book: write, read, overwrite, and find a key missing.
func (s *spike) records(ctx context.Context) {
	key := s.key("book.json")
	var err error
	for _, want := range []string{`{"v":1}`, `{"v":2,"longer":true}`} {
		if err = s.api.Put(ctx, key, []byte(want)); err != nil {
			break
		}
		var got []byte
		if got, err = s.read(ctx, key); err == nil && string(got) != want {
			err = errors.New("read back other content than was written")
		}
		if err != nil {
			break
		}
	}
	s.result("write, read and overwrite a record", err, "")
	_, err = s.read(ctx, s.prefix+"absent")
	switch {
	case errors.Is(err, library.ErrObjectNotFound):
		err = nil
	case err == nil:
		err = errors.New("a key that was never written could be read")
	}
	s.result("a missing object is reported as not found", err, "")
}

// each runs f for every item with limited concurrency. It stops taking items after the first error.
func each(ctx context.Context, items []string, f func(context.Context, string) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var (
		wg    sync.WaitGroup
		once  sync.Once
		first error
	)
	ch := make(chan string)
	for range workers {
		wg.Go(func() {
			for item := range ch {
				if ctx.Err() != nil {
					continue
				}
				if err := f(ctx, item); err != nil {
					once.Do(func() { first = err; cancel() })
				}
			}
		})
	}
	for _, item := range items {
		ch <- item
	}
	close(ch)
	wg.Wait()
	if first == nil {
		first = ctx.Err()
	}
	return first
}

func (s *spike) paging(ctx context.Context) {
	const name = "listing over 1,000 keys pages"
	prefix := s.prefix + "many/"
	keys := make([]string, manyKeys)
	for i := range keys {
		keys[i] = fmt.Sprintf("many/%04d", i)
	}
	start := time.Now()
	err := each(ctx, keys, func(ctx context.Context, k string) error {
		return s.api.Put(ctx, s.key(k), []byte("x"))
	})
	var objs []library.ObjectInfo
	if err == nil {
		objs, err = s.api.List(ctx, prefix)
	}
	if err == nil {
		seen := map[string]bool{}
		for _, o := range objs {
			seen[o.Key] = true
		}
		if len(seen) != manyKeys || len(objs) != manyKeys {
			err = fmt.Errorf("listed %d keys (%d different), want %d: %s", len(objs), len(seen), manyKeys, doNotDeploy)
		}
	}
	s.result(name, err, fmt.Sprintf("%d keys in %s", len(objs), time.Since(start).Round(time.Second)))
}

// cleanup removes every object the run made, one by one as Hosting does, and checks that none is left.
func (s *spike) cleanup(ctx context.Context) {
	const name = "delete (cleanup)"
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	s.mu.Lock()
	keys := make([]string, 0, len(s.made))
	for k := range s.made {
		keys = append(keys, k)
	}
	s.mu.Unlock()
	// A missing key is deleted without an error in S3, so keys whose upload failed are no harm.
	// One failed delete must not leave the others behind.
	var (
		once   sync.Once
		failed error
	)
	err := each(ctx, keys, func(ctx context.Context, k string) error {
		if err := s.api.Remove(ctx, k); err != nil {
			once.Do(func() { failed = err })
		}
		return nil
	})
	if failed != nil {
		err = failed
	}
	left, listErr := s.api.List(ctx, s.prefix)
	switch {
	case listErr != nil && err == nil:
		err = listErr
	case len(left) > 0 && err == nil:
		err = fmt.Errorf("%d objects are still there", len(left))
	case len(left) > 0:
		err = fmt.Errorf("%d objects are still there: %s", len(left), describe(err))
	}
	if !s.result(name, err, "no object left") {
		s.print("      remove what is left under %s in bucket %s by hand", s.prefix, s.cfg.Bucket)
	}
}
