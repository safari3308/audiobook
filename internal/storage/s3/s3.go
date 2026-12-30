// Package s3 implements the storage.Driver API for S3-compatible object storage.
package s3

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
	"hash"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"

	"github.com/safari3308/audiobook/internal/storage"
)

// KindID is the registered kind identifier for S3-compatible object storage.
const KindID = "s3"

const (
	defaultPageSize              = 1000
	defaultContentType           = "application/octet-stream"
	streamPresignTTL             = 15 * time.Minute
	emptySHA256Hex               = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	defaultDialTimeout           = 10 * time.Second
	defaultResponseHeaderTimeout = 15 * time.Second
)

var (
	errRedirectRefused = fmt.Errorf("%w: redirect refused", storage.ErrUnavailable)
	checkPayload       = []byte("audiobook-storage-check")
)

var kind = storage.Kind{
	ID: KindID,
	Fields: []storage.Field{
		{Name: "endpoint", Label: "Endpoint", Required: true, ClearsSecrets: true, ChangesLocation: true},
		{Name: "region", Label: "Region", Required: true},
		{Name: "bucket", Label: "Bucket", Required: true, ClearsSecrets: true, ChangesLocation: true},
		{Name: "accessKey", Label: "Access key", Required: true, Secret: true},
		{Name: "secretKey", Label: "Secret key", Required: true, Secret: true},
	},
}

func init() {
	k := kind
	k.Open = func(cfg storage.Config, _ storage.Env) (storage.Driver, error) {
		return New(cfg)
	}
	storage.Register(k)
}

// Driver implements storage.Driver and storage.SignedURLs over an S3-compatible API
// using path-style addressing.
type Driver struct {
	client   *minio.Client
	http     *http.Client
	bucket   string
	pageSize int
}

// New validates cfg and creates an S3 Driver that always uses HTTPS and refuses redirects.
func New(cfg storage.Config) (*Driver, error) {
	if err := kind.Validate(cfg); err != nil {
		return nil, err
	}
	if hasControlChar(cfg["endpoint"]) {
		return nil, errors.New("storage kind \"s3\": endpoint must be a host name without scheme, port or path (https is always used)")
	}
	endpoint := strings.TrimSpace(cfg["endpoint"])
	if err := CheckEndpoint(endpoint); err != nil {
		return nil, err
	}
	base := http.DefaultTransport.(*http.Transport).Clone()
	base.ResponseHeaderTimeout = defaultResponseHeaderTimeout
	base.DialContext = safeDialContext(&net.Dialer{Timeout: defaultDialTimeout, KeepAlive: 30 * time.Second}, net.DefaultResolver)
	return newDriver(cfg, endpoint, true, base, defaultPageSize)
}

func safeDialContext(dialer *net.Dialer, resolver *net.Resolver) func(ctx context.Context, network, addr string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, storage.ErrUnavailable
		}
		var ips []net.IP
		if parsed := net.ParseIP(host); parsed != nil {
			ips = []net.IP{parsed}
		} else {
			addrs, err := resolver.LookupIPAddr(ctx, host)
			if err != nil || len(addrs) == 0 {
				return nil, storage.ErrUnavailable
			}
			for _, a := range addrs {
				ips = append(ips, a.IP)
			}
		}
		for _, ip := range ips {
			if isBlockedIP(ip) {
				return nil, fmt.Errorf("%w: target address is not allowed", storage.ErrAccessDenied)
			}
		}
		var lastErr error
		for _, ip := range ips {
			conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			if err == nil {
				return conn, nil
			}
			lastErr = err
		}
		if lastErr != nil {
			return nil, lastErr
		}
		return nil, storage.ErrUnavailable
	}
}

func isBlockedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if v4 := ip.To4(); v4 != nil {
		ip = v4
	}
	return ip.IsLoopback() || ip.IsUnspecified() || ip.IsMulticast() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast()
}

// newDriver builds a Driver with injectable transport and pageSize (used by tests for local HTTP servers).
func newDriver(cfg storage.Config, endpoint string, secure bool, base http.RoundTripper, pageSize int) (*Driver, error) {
	if hasControlChar(cfg["bucket"]) {
		return nil, fmt.Errorf("storage kind %q: bucket name is invalid", KindID)
	}
	bucket := strings.TrimSpace(cfg["bucket"])
	if err := CheckBucket(bucket); err != nil {
		return nil, err
	}
	rt := noRedirectTransport{base: base}
	c, err := minio.New(endpoint, &minio.Options{
		Creds:        credentials.NewStaticV4(cfg["accessKey"], cfg["secretKey"], ""),
		Secure:       secure,
		Region:       strings.TrimSpace(cfg["region"]),
		BucketLookup: minio.BucketLookupPath,
		Transport:    rt,
		MaxRetries:   1,
	})
	if err != nil {
		// Do not wrap the raw error in case it echoes the endpoint or credentials.
		return nil, errors.New("storage kind \"s3\": invalid client configuration")
	}
	hc := &http.Client{
		Transport: rt,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	return &Driver{client: c, http: hc, bucket: bucket, pageSize: pageSize}, nil
}

// CheckEndpoint accepts a bare host name without echoing it (it may carry credentials).
func CheckEndpoint(endpoint string) error {
	if strings.ContainsAny(endpoint, "/:@?#\\ ") || hasControlChar(endpoint) {
		return errors.New("storage kind \"s3\": endpoint must be a host name without scheme, port or path (https is always used)")
	}
	return nil
}

// CheckBucket rejects characters that can alter request routing or fail at runtime, without echoing the value.
func CheckBucket(bucket string) error {
	if bucket == "" || bucket == "." || bucket == ".." || strings.ContainsAny(bucket, "/\\?# \t\r\n") || hasControlChar(bucket) {
		return fmt.Errorf("storage kind %q: bucket name is invalid", KindID)
	}
	return nil
}

func hasControlChar(s string) bool {
	for _, r := range s {
		if r < ' ' || r == 0x7f {
			return true
		}
	}
	return false
}

type noRedirectTransport struct {
	base http.RoundTripper
}

func (t noRedirectTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.base.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 && resp.StatusCode < 400 && resp.StatusCode != http.StatusNotModified {
		_ = resp.Body.Close()
		return nil, errRedirectRefused
	}
	return resp, nil
}

// Kind implements storage.Driver.
func (d *Driver) Kind() string { return KindID }

// List implements storage.Driver, delivering objects in non-empty pages of up to pageSize.
func (d *Driver) List(ctx context.Context, prefix string, fn func(page []storage.Object) error) error {
	if !storage.ValidPrefix(prefix) {
		return storage.ErrInvalidKey
	}
	if err := ctx.Err(); err != nil {
		return mapError(err)
	}
	listCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	ch := d.client.ListObjects(listCtx, d.bucket, minio.ListObjectsOptions{
		Prefix:    prefix,
		Recursive: true,
		MaxKeys:   d.pageSize,
	})
	drain := func() {
		cancel()
		for range ch {
		}
	}

	page := make([]storage.Object, 0, d.pageSize)
	for o := range ch {
		if o.Err != nil {
			drain()
			return mapError(o.Err)
		}
		page = append(page, storage.Object{
			Key:          o.Key,
			Size:         o.Size,
			MD5:          cleanMD5(o.ETag),
			LastModified: o.LastModified,
		})
		if len(page) == d.pageSize {
			if err := fn(page); err != nil {
				drain()
				return err
			}
			page = make([]storage.Object, 0, d.pageSize)
		}
	}
	if err := ctx.Err(); err != nil {
		return mapError(err)
	}
	if len(page) > 0 {
		return fn(page)
	}
	return nil
}

// Open implements storage.Driver. When r is non-nil, only the requested byte range is fetched;
// the returned Object always carries the total object size.
func (d *Driver) Open(ctx context.Context, key string, r *storage.Range) (io.ReadCloser, storage.Object, error) {
	if !storage.ValidKey(key) {
		return nil, storage.Object{}, storage.ErrInvalidKey
	}
	if err := ctx.Err(); err != nil {
		return nil, storage.Object{}, mapError(err)
	}
	var opts minio.GetObjectOptions
	if r != nil {
		if r.Start < 0 || (r.End >= 0 && r.End < r.Start) {
			return nil, storage.Object{}, storage.ErrInvalidRange
		}
		if r.End < 0 {
			opts.Set("Range", fmt.Sprintf("bytes=%d-", r.Start))
		} else {
			opts.Set("Range", fmt.Sprintf("bytes=%d-%d", r.Start, r.End))
		}
	}
	obj, err := d.client.GetObject(ctx, d.bucket, key, opts)
	if err != nil {
		return nil, storage.Object{}, mapError(err)
	}
	info, err := obj.Stat()
	if err != nil {
		_ = obj.Close()
		return nil, storage.Object{}, mapError(err)
	}
	total := info.Size
	if r != nil {
		// minio-go reports the ranged Content-Length in info.Size on 206 responses; fetch total size when ranged.
		stat, err := d.client.StatObject(ctx, d.bucket, key, minio.StatObjectOptions{})
		if err != nil {
			_ = obj.Close()
			return nil, storage.Object{}, mapError(err)
		}
		total = stat.Size
		info.ETag = stat.ETag
		info.LastModified = stat.LastModified
	}
	return obj, storage.Object{
		Key:          key,
		Size:         total,
		MD5:          cleanMD5(info.ETag),
		LastModified: info.LastModified,
	}, nil
}

// Put implements storage.Driver using a single atomic PUT.
func (d *Driver) Put(ctx context.Context, key string, data []byte, contentType string) error {
	if !storage.ValidKey(key) {
		return storage.ErrInvalidKey
	}
	if err := ctx.Err(); err != nil {
		return mapError(err)
	}
	if contentType == "" {
		contentType = defaultContentType
	}
	_, err := d.client.PutObject(ctx, d.bucket, key, bytes.NewReader(data), int64(len(data)), minio.PutObjectOptions{
		ContentType:      contentType,
		DisableMultipart: true,
		SendContentMd5:   true,
	})
	return mapError(err)
}

// PutStream implements storage.Driver by streaming through a presigned PUT while verifying
// exact byte count and SHA-256 before the final chunk is handed to the HTTP transport.
func (d *Driver) PutStream(ctx context.Context, key string, r io.Reader, size int64, sha256Hex, contentType string) (storage.Object, error) {
	if !storage.ValidKey(key) {
		return storage.Object{}, storage.ErrInvalidKey
	}
	if size < 0 || !storage.ValidSHA256(sha256Hex) {
		return storage.Object{}, storage.ErrRefusedContent
	}
	if err := ctx.Err(); err != nil {
		return storage.Object{}, mapError(err)
	}
	if contentType == "" {
		contentType = defaultContentType
	}

	var body io.Reader
	var vr *verifyReader
	if size == 0 {
		if sha256Hex != emptySHA256Hex {
			return storage.Object{}, fmt.Errorf("%w: sha256 mismatch", storage.ErrRefusedContent)
		}
		var peek [1]byte
		n, err := r.Read(peek[:])
		if n > 0 {
			return storage.Object{}, fmt.Errorf("%w: stream longer than declared size", storage.ErrRefusedContent)
		}
		if err != nil && err != io.EOF {
			return storage.Object{}, mapError(err)
		}
		body = http.NoBody
	} else {
		vr = &verifyReader{r: r, remaining: size, wantSHA: sha256Hex, sha: sha256.New(), md: md5.New()}
		body = vr
	}

	up, err := d.PresignPut(ctx, key, streamPresignTTL, sha256Hex, contentType)
	if err != nil {
		return storage.Object{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, up.URL, body)
	if err != nil {
		return storage.Object{}, storage.ErrUnavailable
	}
	req.ContentLength = size
	for k, v := range up.Headers {
		req.Header.Set(k, v)
	}
	resp, err := d.http.Do(req)
	if err != nil {
		if vr != nil && vr.failErr != nil {
			return storage.Object{}, vr.failErr
		}
		return storage.Object{}, mapError(err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return storage.Object{}, mapStatusError(resp.StatusCode)
	}
	if vr != nil && vr.failErr != nil {
		return storage.Object{}, vr.failErr
	}

	md5Hex := cleanMD5(resp.Header.Get("ETag"))
	if md5Hex == "" {
		if vr != nil {
			md5Hex = hex.EncodeToString(vr.md.Sum(nil))
		} else {
			sum := md5.Sum(nil)
			md5Hex = hex.EncodeToString(sum[:])
		}
	}
	return storage.Object{
		Key:          key,
		Size:         size,
		MD5:          md5Hex,
		LastModified: time.Now().UTC(),
	}, nil
}

// verifyReader checks exact byte count and SHA-256 on the fly and fails before returning
// the final chunk if either mismatches, so the HTTP PUT aborts before S3 commits.
type verifyReader struct {
	r         io.Reader
	remaining int64
	wantSHA   string
	sha       hash.Hash
	md        hash.Hash
	failErr   error
}

func (v *verifyReader) Read(p []byte) (int, error) {
	if v.failErr != nil {
		return 0, v.failErr
	}
	if v.remaining == 0 {
		if err := v.finish(); err != nil {
			return 0, err
		}
		return 0, io.EOF
	}
	if int64(len(p)) > v.remaining {
		p = p[:v.remaining]
	}
	n, err := v.r.Read(p)
	if n > 0 {
		v.sha.Write(p[:n])
		v.md.Write(p[:n])
		v.remaining -= int64(n)
	}
	if err != nil && err != io.EOF {
		v.failErr = mapError(err)
		return 0, v.failErr
	}
	if v.remaining == 0 {
		if err == io.EOF {
			if ferr := v.checkSHA(); ferr != nil {
				return 0, ferr
			}
			return n, io.EOF
		}
		if ferr := v.finish(); ferr != nil {
			return 0, ferr
		}
		return n, io.EOF
	}
	if err == io.EOF {
		v.failErr = fmt.Errorf("%w: stream ended early", storage.ErrRefusedContent)
		return 0, v.failErr
	}
	return n, nil
}

func (v *verifyReader) finish() error {
	var peek [1]byte
	for {
		n, err := v.r.Read(peek[:])
		if n > 0 {
			v.failErr = fmt.Errorf("%w: stream longer than declared size", storage.ErrRefusedContent)
			return v.failErr
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			v.failErr = mapError(err)
			return v.failErr
		}
	}
	return v.checkSHA()
}

func (v *verifyReader) checkSHA() error {
	if hex.EncodeToString(v.sha.Sum(nil)) != v.wantSHA {
		v.failErr = fmt.Errorf("%w: sha256 mismatch", storage.ErrRefusedContent)
		return v.failErr
	}
	return nil
}

// Delete implements storage.Driver. Deleting a missing key returns nil.
func (d *Driver) Delete(ctx context.Context, key string) error {
	if !storage.ValidKey(key) {
		return storage.ErrInvalidKey
	}
	if err := ctx.Err(); err != nil {
		return mapError(err)
	}
	return mapError(d.client.RemoveObject(ctx, d.bucket, key, minio.RemoveObjectOptions{}))
}

// Check implements storage.Driver by verifying reachability and a write/read/delete probe.
func (d *Driver) Check(ctx context.Context) error {
	listCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	ch := d.client.ListObjects(listCtx, d.bucket, minio.ListObjectsOptions{
		Prefix:    storage.CheckPrefix,
		Recursive: true,
		MaxKeys:   1,
	})
	for o := range ch {
		if o.Err != nil {
			cancel()
			for range ch {
			}
			return &storage.CheckError{Step: storage.CheckStepConnect, Err: mapError(o.Err)}
		}
		cancel()
		for range ch {
		}
		break
	}
	if err := ctx.Err(); err != nil {
		return &storage.CheckError{Step: storage.CheckStepConnect, Err: mapError(err)}
	}

	var rnd [16]byte
	_, _ = rand.Read(rnd[:])
	key := storage.CheckPrefix + hex.EncodeToString(rnd[:])
	if err := d.Put(ctx, key, checkPayload, defaultContentType); err != nil {
		return &storage.CheckError{Step: storage.CheckStepWrite, Err: err}
	}
	rc, _, err := d.Open(ctx, key, nil)
	if err != nil {
		_ = d.Delete(ctx, key)
		return &storage.CheckError{Step: storage.CheckStepRead, Err: err}
	}
	got, err := io.ReadAll(io.LimitReader(rc, int64(len(checkPayload)+1)))
	_ = rc.Close()
	if err != nil {
		_ = d.Delete(ctx, key)
		return &storage.CheckError{Step: storage.CheckStepRead, Err: mapError(err)}
	}
	if !bytes.Equal(got, checkPayload) {
		_ = d.Delete(ctx, key)
		return &storage.CheckError{Step: storage.CheckStepRead, Err: storage.ErrRefusedContent}
	}
	if err := d.Delete(ctx, key); err != nil {
		return &storage.CheckError{Step: storage.CheckStepDelete, Err: err}
	}
	return nil
}

// PresignPut implements storage.SignedURLs.
func (d *Driver) PresignPut(ctx context.Context, key string, ttl time.Duration, sha256Hex, contentType string) (storage.DirectUpload, error) {
	if !storage.ValidKey(key) {
		return storage.DirectUpload{}, storage.ErrInvalidKey
	}
	if !storage.ValidSHA256(sha256Hex) {
		return storage.DirectUpload{}, storage.ErrRefusedContent
	}
	if contentType == "" {
		contentType = defaultContentType
	}
	raw, _ := hex.DecodeString(sha256Hex)
	b64 := base64.StdEncoding.EncodeToString(raw)
	h := http.Header{"X-Amz-Checksum-Sha256": []string{b64}, "Content-Type": []string{contentType}}
	u, err := d.client.PresignHeader(ctx, http.MethodPut, d.bucket, key, ttl, url.Values{}, h)
	if err != nil {
		return storage.DirectUpload{}, mapError(err)
	}
	return storage.DirectUpload{
		URL:     u.String(),
		Headers: map[string]string{"x-amz-checksum-sha256": b64, "content-type": contentType},
	}, nil
}

// PresignGet implements storage.SignedURLs.
func (d *Driver) PresignGet(ctx context.Context, key string, ttl time.Duration, contentType string) (string, error) {
	if !storage.ValidKey(key) {
		return "", storage.ErrInvalidKey
	}
	if contentType == "" {
		contentType = defaultContentType
	}
	u, err := d.client.PresignedGetObject(ctx, d.bucket, key, ttl, url.Values{"response-content-type": {contentType}})
	if err != nil {
		return "", mapError(err)
	}
	return u.String(), nil
}

func cleanMD5(etag string) string {
	return strings.ToLower(strings.Trim(etag, `"`))
}

func mapStatusError(status int) error {
	switch status {
	case http.StatusNotFound:
		return storage.ErrNotFound
	case http.StatusUnauthorized, http.StatusForbidden:
		return storage.ErrAccessDenied
	case http.StatusRequestedRangeNotSatisfiable:
		return storage.ErrInvalidRange
	case http.StatusBadRequest:
		return storage.ErrRefusedContent
	default:
		return storage.ErrUnavailable
	}
}

func mapError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, storage.ErrNotFound) ||
		errors.Is(err, storage.ErrRefusedContent) ||
		errors.Is(err, storage.ErrUnavailable) ||
		errors.Is(err, storage.ErrAccessDenied) ||
		errors.Is(err, storage.ErrInvalidRange) ||
		errors.Is(err, storage.ErrInvalidKey) {
		return err
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("%w: %w", storage.ErrUnavailable, err)
	}
	var resp minio.ErrorResponse
	if errors.As(err, &resp) {
		switch {
		case resp.StatusCode == http.StatusNotFound || resp.Code == "NoSuchKey" || resp.Code == "NoSuchBucket":
			return storage.ErrNotFound
		case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden ||
			resp.Code == "AccessDenied" || resp.Code == "InvalidAccessKeyId" || resp.Code == "SignatureDoesNotMatch":
			return storage.ErrAccessDenied
		case resp.StatusCode == http.StatusRequestedRangeNotSatisfiable || resp.Code == "InvalidRange":
			return storage.ErrInvalidRange
		case resp.Code == "BadDigest" || resp.Code == "InvalidDigest" || resp.Code == "XAmzContentSHA256Mismatch":
			return storage.ErrRefusedContent
		default:
			return storage.ErrUnavailable
		}
	}
	return storage.ErrUnavailable
}

var (
	_ storage.Driver     = (*Driver)(nil)
	_ storage.SignedURLs = (*Driver)(nil)
)
