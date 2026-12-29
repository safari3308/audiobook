package library

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const presignedPutTimeout = 30 * time.Minute

// uploadClient never follows redirects and carries no credentials of its own.
var uploadClient = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// ErrBadUploadURL is returned for an upload URL that is malformed or not https; retrying cannot help.
var ErrBadUploadURL = errors.New("upload URL is invalid or not https")

// PutPresigned sends body to a presigned upload URL with the signed headers. No Authorization header is
// added, so the publish token never reaches the object store. Errors do not contain the URL (it carries a
// signature). Plain http is accepted only for loopback hosts.
func PutPresigned(ctx context.Context, up Upload, body io.Reader, size int64) error {
	ctx, cancel := context.WithTimeout(ctx, presignedPutTimeout)
	defer cancel()
	return putPresigned(ctx, up, body, size)
}

// putPresigned is PutPresigned without a limit on how long one file takes: ctx has to set one.
func putPresigned(ctx context.Context, up Upload, body io.Reader, size int64) error {
	u, err := url.Parse(up.URL)
	if err != nil || u.Host == "" {
		return ErrBadUploadURL
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && isLoopbackHost(u.Hostname())) {
		return ErrBadUploadURL
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, up.URL, body)
	if err != nil {
		return ErrBadUploadURL
	}
	req.ContentLength = size
	for k, v := range up.Headers {
		lk := strings.ToLower(k)
		if !strings.HasPrefix(lk, "x-amz-") && !strings.HasPrefix(lk, "content-") {
			return ErrBadUploadURL // only signed S3 headers are ever sent
		}
		req.Header.Set(k, v)
	}
	resp, err := uploadClient.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			return fmt.Errorf("upload failed: %w", ue.Err)
		}
		return fmt.Errorf("upload failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
		return &UploadStatusError{Code: resp.StatusCode, Body: strings.TrimSpace(string(b))}
	}
	return nil
}

// UploadStatusError is a non-2xx answer from the object store.
type UploadStatusError struct {
	Code int
	Body string
}

func (e *UploadStatusError) Error() string {
	return fmt.Sprintf("object storage answered %d: %s", e.Code, e.Body)
}

// Retryable reports whether trying again may help.
func (e *UploadStatusError) Retryable() bool {
	return e.Code >= 500 || e.Code == http.StatusTooManyRequests
}

func isLoopbackHost(h string) bool {
	if h == "localhost" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}
