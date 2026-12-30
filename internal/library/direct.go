package library

import (
	"context"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/safari3308/audiobook/internal/storage"
)

const (
	// UploadRoutePrefix is the path prefix Hosting serves for signed uploads to drivers without SignedURLs.
	UploadRoutePrefix = "/api/storage/v1/"
	uploadKeyInfo     = "audiobook-storage-upload-v1"
	minSessionKeyLen  = 32
)

// ErrBadUploadSignature is returned when a signed Hosting upload URL is invalid or expired.
var ErrBadUploadSignature = errors.New("invalid or expired upload signature")

// UploadSigner builds and verifies short-lived upload URLs served by Hosting itself for drivers
// that do not implement storage.SignedURLs.
type UploadSigner interface {
	Sign(storageName, sha256Hex string, size int64, contentType string, expires time.Time) (Upload, error)
}

// HMACSigner signs and verifies Hosting upload URLs using an HMAC-SHA256 key derived from the
// session key. The base URL always comes from Hosting's configured public URL, never from a request.
type HMACSigner struct {
	publicURL string
	key       []byte
	now       func() time.Time
}

// DeriveUploadKey derives a 32-byte upload-signing key from sessionKey using HKDF-SHA256.
func DeriveUploadKey(sessionKey []byte) ([]byte, error) {
	if len(sessionKey) < minSessionKeyLen {
		return nil, fmt.Errorf("session key must be at least %d bytes", minSessionKeyLen)
	}
	return hkdf.Key(sha256.New, sessionKey, nil, uploadKeyInfo, 32)
}

// NewHMACSigner constructs an HMACSigner for publicURL (https, or plain http on loopback only)
// and a key derived from DeriveUploadKey (at least 32 bytes).
func NewHMACSigner(publicURL string, key []byte) (*HMACSigner, error) {
	clean := strings.TrimRight(strings.TrimSpace(publicURL), "/")
	if err := validatePublicURL(clean); err != nil {
		return nil, err
	}
	if len(key) < 32 {
		return nil, errors.New("upload signing key must be at least 32 bytes")
	}
	cp := make([]byte, len(key))
	copy(cp, key)
	return &HMACSigner{publicURL: clean, key: cp, now: time.Now}, nil
}

func validatePublicURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("public URL must be an https URL without credentials, query or fragment")
	}
	if u.Path != "" && u.Path != "/" {
		return errors.New("public URL must not have a path")
	}
	if u.Scheme == "https" {
		return nil
	}
	if u.Scheme == "http" && isLoopbackHost(u.Hostname()) {
		return nil
	}
	return errors.New("public URL must use https (plain http only for loopback)")
}

// SetClock overrides the clock used by Verify (for tests).
func (h *HMACSigner) SetClock(now func() time.Time) {
	if now != nil {
		h.now = now
	}
}

// Sign builds a signed upload URL targeting <publicURL>/api/storage/v1/<name>/blobs/<sha256>.
// The signature binds storageName, sha256Hex, size, contentType, and expires (Unix seconds).
func (h *HMACSigner) Sign(storageName, sha256Hex string, size int64, contentType string, expires time.Time) (Upload, error) {
	if storageName == "" || !storage.ValidSHA256(sha256Hex) || size < 0 || size > MaxAudioBytes {
		return Upload{}, fmt.Errorf("%w: invalid upload parameters", ErrInvalid)
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	exp := expires.UTC().Unix()
	sig := h.mac(storageName, sha256Hex, size, contentType, exp)
	q := url.Values{}
	q.Set("expires", strconv.FormatInt(exp, 10))
	q.Set("size", strconv.FormatInt(size, 10))
	q.Set("type", contentType)
	q.Set("sig", sig)
	raw := h.publicURL + UploadRoutePrefix + url.PathEscape(storageName) + "/blobs/" + sha256Hex + "?" + q.Encode()
	return Upload{
		URL:     raw,
		Headers: map[string]string{"content-type": contentType},
	}, nil
}

// VerifiedUpload holds the validated parameters extracted from a signed upload request.
type VerifiedUpload struct {
	StorageName string
	SHA256      string
	Size        int64
	ContentType string
}

// Verify checks the query parameters and HMAC signature of a signed upload URL in constant time.
func (h *HMACSigner) Verify(storageName, sha256Hex string, query url.Values) (VerifiedUpload, error) {
	if storageName == "" || !storage.ValidSHA256(sha256Hex) {
		return VerifiedUpload{}, ErrBadUploadSignature
	}
	expRaw, ok1 := singleParam(query, "expires")
	sizeRaw, ok2 := singleParam(query, "size")
	contentType, ok3 := singleParam(query, "type")
	sig, ok4 := singleParam(query, "sig")
	if !ok1 || !ok2 || !ok3 || !ok4 || contentType == "" || sig == "" {
		return VerifiedUpload{}, ErrBadUploadSignature
	}
	exp, err := strconv.ParseInt(expRaw, 10, 64)
	if err != nil {
		return VerifiedUpload{}, ErrBadUploadSignature
	}
	size, err := strconv.ParseInt(sizeRaw, 10, 64)
	if err != nil || size < 0 || size > MaxAudioBytes {
		return VerifiedUpload{}, ErrBadUploadSignature
	}
	want := h.mac(storageName, sha256Hex, size, contentType, exp)
	if !hmac.Equal([]byte(sig), []byte(want)) {
		return VerifiedUpload{}, ErrBadUploadSignature
	}
	if h.now().UTC().Unix() > exp {
		return VerifiedUpload{}, ErrBadUploadSignature
	}
	return VerifiedUpload{
		StorageName: storageName,
		SHA256:      sha256Hex,
		Size:        size,
		ContentType: contentType,
	}, nil
}

func singleParam(q url.Values, key string) (string, bool) {
	vals, ok := q[key]
	if !ok || len(vals) != 1 {
		return "", false
	}
	return vals[0], true
}

func (h *HMACSigner) mac(storageName, sha256Hex string, size int64, contentType string, expires int64) string {
	m := hmac.New(sha256.New, h.key)
	writeField := func(s string) {
		_, _ = m.Write([]byte(s))
		_, _ = m.Write([]byte{0})
	}
	writeField(uploadKeyInfo)
	writeField(storageName)
	writeField(sha256Hex)
	writeField(strconv.FormatInt(size, 10))
	writeField(contentType)
	_, _ = m.Write([]byte(strconv.FormatInt(expires, 10)))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// WithUploadSigner configures the signer used by Plan when a Storage driver does not implement
// storage.SignedURLs.
func WithUploadSigner(signer UploadSigner) S3Option {
	return func(s *S3Store) {
		s.uploadSigner = signer
	}
}

// WithRequireUploadSigner instructs Plan to refuse uploads to a Storage driver without
// storage.SignedURLs when no UploadSigner is configured (used by Hosting when serving HTTP).
func WithRequireUploadSigner() S3Option {
	return func(s *S3Store) {
		s.requireUploadSigner = true
	}
}

// PutBlob stores a verified blob sent through Hosting for a Storage whose driver does not
// implement storage.SignedURLs.
func (s *S3Store) PutBlob(ctx context.Context, name, sha256Hex string, body io.Reader, size int64, contentType string) error {
	if !storage.ValidSHA256(sha256Hex) || size < 0 || size > MaxAudioBytes {
		return fmt.Errorf("%w: bad blob parameters", ErrInvalid)
	}
	b, err := s.bucketNamed(name)
	if err != nil {
		return err
	}
	if _, direct := b.drv.(storage.SignedURLs); direct {
		return ErrUnsupported
	}
	if name != mainStorage && storageName(name) != "" {
		unclaimed, err := s.identify(ctx, b)
		if err != nil {
			return err
		}
		if unclaimed {
			return foreign(b)
		}
	}
	if _, err := b.drv.PutStream(ctx, blobPrefix+sha256Hex, body, size, sha256Hex, contentType); err != nil {
		b.count(1)
		if errors.Is(err, storage.ErrRefusedContent) {
			return fmt.Errorf("%w: the upload does not match its declared size or hash", ErrInvalid)
		}
		if errors.Is(err, storage.ErrNotFound) {
			return ErrNotFound
		}
		if errors.Is(err, storage.ErrAccessDenied) || errors.Is(err, storage.ErrUnavailable) {
			return unreachable(b, err)
		}
		return err
	}
	b.count(1)
	return nil
}

// StreamFile describes a published file served directly through Hosting (drivers without SignedURLs).
type StreamFile struct {
	File        File
	ContentType string
	// Open fetches a byte range (or the full object when r is nil). Callers must close the reader.
	Open func(ctx context.Context, r *storage.Range) (io.ReadCloser, storage.Object, error)
}

// OpenStream returns a StreamFile for a published file when its Storage does not support SignedURLs.
func (s *S3Store) OpenStream(id, filePath string) (StreamFile, error) {
	f, b, err := s.file(id, filePath)
	if err != nil {
		return StreamFile{}, err
	}
	return StreamFile{
		File:        f,
		ContentType: ContentType(f.Path),
		Open: func(ctx context.Context, r *storage.Range) (io.ReadCloser, storage.Object, error) {
			key := blobPrefix + f.SHA256
			if b == s.main {
				rc, obj, err := b.drv.Open(ctx, key, r)
				b.count(1)
				return rc, obj, err
			}
			callCtx, cancel := context.WithCancel(ctx)
			late := time.AfterFunc(b.timeout, cancel)
			rc, obj, err := b.drv.Open(callCtx, key, r)
			b.count(1)
			if !late.Stop() && err == nil {
				_ = rc.Close()
				err = context.DeadlineExceeded
			}
			if err != nil {
				cancel()
				if errors.Is(err, storage.ErrNotFound) {
					return nil, storage.Object{}, err
				}
				return nil, storage.Object{}, unreachable(b, err)
			}
			return &cancelCloser{ReadCloser: rc, cancel: cancel}, obj, nil
		},
	}, nil
}
