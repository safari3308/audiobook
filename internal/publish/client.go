package publish

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/safari3308/audiobook/internal/activity"
	"github.com/safari3308/audiobook/internal/library"
)

const (
	apiBase     = "/api/publish/v1"
	fileTimeout = 30 * time.Minute
	// controlTimeout covers sending the megabytes that describe a long Book over a home connection. It stays
	// below the 100 s after which a Cloudflare tunnel gives up, so Studio reports the timeout itself.
	controlTimeout = 90 * time.Second
	maxErrBody     = 512
	attempts       = 3
)

// errAnswerTooLarge means Hosting answered more than Studio is willing to read; asking again cannot help.
var errAnswerTooLarge = fmt.Errorf("hosting's answer is larger than %d MB", library.MaxPlanBytes>>20)

// ExistsError means the Book is already published and overwrite was not requested.
type ExistsError struct{ Existing library.Summary }

func (e *ExistsError) Error() string { return "the book is already published" }

// Client talks to Hosting's publish-receive API.
type Client struct {
	base  string
	token string
	// paired says that token is a Studio Token, which can be revoked or expire.
	paired bool
	// refusedReported is set once the Console has said that Hosting no longer accepts this token.
	refusedReported atomic.Bool
	http            *http.Client
	// Sleep is replaced in tests so backoff does not slow them down.
	Sleep func(context.Context, time.Duration) error
}

// noRedirects keeps a token and a Pairing Code from being sent to an address the author did not give.
func noRedirects(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

// NewClient returns a client for the Hosting base URL.
func NewClient(baseURL, token string) *Client {
	return &Client{base: strings.TrimRight(baseURL, "/"), token: token, http: &http.Client{CheckRedirect: noRedirects}, Sleep: sleep}
}

// NewPairedClient returns a client that sends a Studio Token.
func NewPairedClient(baseURL, token string) *Client {
	c := NewClient(baseURL, token)
	c.paired = true
	return c
}

// hide cuts the token out of a text from Hosting, which may repeat it.
func (c *Client) hide(s string) string { return activity.Hide(c.token, s) }

// Target returns the host of the base URL, the only part shown to the user.
func (c *Client) Target() string {
	u, err := url.Parse(c.base)
	if err != nil {
		return ""
	}
	return u.Host
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

type statusError struct {
	code int
	msg  string
	// reason is Hosting's name for the refusal, such as reasonStorageFull; empty for most.
	reason string
}

// Refusals of Hosting that concern a Storage. Asking again a few seconds later cannot help with either.
const (
	reasonStorageFull        = "storage_full"
	reasonStorageUnavailable = "storage_unavailable"
)

func (e *statusError) Error() string { return fmt.Sprintf("hosting answered %d: %s", e.code, e.msg) }

func (e *statusError) retryable() bool {
	if e.reason == reasonStorageFull || e.reason == reasonStorageUnavailable {
		return false
	}
	return e.code >= 500 || e.code == http.StatusTooManyRequests
}

func (c *Client) do(ctx context.Context, timeout time.Duration, method, path string, body io.Reader, size int64, header map[string]string) (*http.Response, context.CancelFunc, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	req, err := http.NewRequestWithContext(ctx, method, c.base+apiBase+path, body)
	if err != nil {
		cancel()
		return nil, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	for k, v := range header {
		req.Header.Set(k, v)
	}
	if body != nil {
		req.ContentLength = size
	}
	resp, err := c.http.Do(req)
	if err != nil {
		cancel()
		return nil, nil, err
	}
	return resp, cancel, nil
}

func (c *Client) readStatus(resp *http.Response) error {
	b, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrBody))
	var e struct {
		Error string `json:"error"`
		Code  string `json:"code"`
	}
	msg := strings.TrimSpace(string(b))
	if json.Unmarshal(b, &e) == nil && e.Error != "" {
		msg = e.Error
	}
	return &statusError{code: resp.StatusCode, msg: c.hide(msg), reason: e.Code}
}

func (c *Client) jsonCall(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	var size int64
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body, size = bytes.NewReader(b), int64(len(b))
	}
	resp, cancel, err := c.do(ctx, controlTimeout, method, path, body, size, map[string]string{"Content-Type": "application/json"})
	if err != nil {
		return err
	}
	defer cancel()
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusConflict {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
		var ex struct {
			Existing *library.Summary `json:"existing"`
			Error    string           `json:"error"`
		}
		if json.Unmarshal(b, &ex) == nil && ex.Existing != nil {
			ex.Existing.ID, ex.Existing.Title = c.hide(ex.Existing.ID), c.hide(ex.Existing.Title)
			return &ExistsError{Existing: *ex.Existing}
		}
		return &statusError{code: resp.StatusCode, msg: c.hide(ex.Error)}
	}
	if resp.StatusCode/100 != 2 {
		return c.readStatus(resp)
	}
	if out == nil || resp.StatusCode == http.StatusNoContent {
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, library.MaxPlanBytes+1))
	if err != nil {
		return err
	}
	if len(data) > library.MaxPlanBytes {
		return errAnswerTooLarge
	}
	return json.Unmarshal(data, out)
}

// retry runs fn up to 3 times with 1 s / 4 s backoff for network errors and 5xx answers.
func (c *Client) retry(ctx context.Context, fn func() error) error {
	var last error
	for i := 0; i < attempts; i++ {
		if i > 0 {
			retried(ctx, i+1, last)
			if err := c.Sleep(ctx, time.Duration(1<<(2*(i-1)))*time.Second); err != nil {
				return err
			}
		}
		last = fn()
		if last == nil || ctx.Err() != nil {
			return last
		}
		var se *statusError
		if errors.As(last, &se) && !se.retryable() {
			return last
		}
		var ex *ExistsError
		if errors.As(last, &ex) || errors.Is(last, library.ErrBadUploadURL) || errors.Is(last, errAnswerTooLarge) {
			return last
		}
		var ue *library.UploadStatusError
		if errors.As(last, &ue) && !ue.Retryable() {
			return last
		}
	}
	return last
}

// Storages lists where Hosting can keep audio. A Hosting from before it could have several answers 404: the
// list is then empty.
func (c *Client) Storages(ctx context.Context) ([]library.StorageState, error) {
	var out []library.StorageState
	err := c.retry(ctx, func() error {
		out = nil
		return c.jsonCall(ctx, http.MethodGet, "/storages", nil, &out)
	})
	var se *statusError
	if errors.As(err, &se) && se.code == http.StatusNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Name, out[i].Label = c.hide(out[i].Name), c.hide(out[i].Label)
	}
	return out, nil
}

// Plan asks Hosting which files it needs. storage is the wished Audio Storage; an older Hosting refuses the
// field, so it is left out when empty.
func (c *Client) Plan(ctx context.Context, id string, files []library.File, overwrite bool, storage string) (library.PlanResult, error) {
	body := map[string]any{"files": files, "overwrite": overwrite}
	if storage != "" {
		body["audioStorage"] = storage
	}
	var res library.PlanResult
	err := c.retry(ctx, func() error {
		return c.jsonCall(ctx, http.MethodPost, "/books/"+id+"/plan", body, &res)
	})
	return res, err
}

// Book returns what Hosting holds of a Book; found is false when the Book is not published there.
func (c *Client) Book(ctx context.Context, id string) (info library.Info, found bool, err error) {
	err = c.retry(ctx, func() error {
		info = library.Info{}
		return c.jsonCall(ctx, http.MethodGet, "/books/"+id, nil, &info)
	})
	var se *statusError
	if errors.As(err, &se) && se.code == http.StatusNotFound && se.msg == "not found" {
		return library.Info{}, false, nil
	}
	if err != nil {
		return library.Info{}, false, err
	}
	info.ID, info.Title = c.hide(info.ID), c.hide(info.Title)
	return info, true, nil
}

// Upload sends one file; it is retried on network errors and 5xx answers.
//
// With a presigned target (object storage) the file goes straight to the bucket without the publish
// token; otherwise it goes through Hosting.
func (c *Client) Upload(ctx context.Context, id, rel, absPath, sha string, size int64, direct *library.Upload) error {
	return c.upload(ctx, id, rel, func() (io.ReadCloser, error) { return os.Open(absPath) }, sha, size, direct)
}

// UploadBytes sends in-memory bytes for a package entry using the same retry and presigned rules as Upload.
func (c *Client) UploadBytes(ctx context.Context, id, rel string, data []byte, sha string, size int64, direct *library.Upload) error {
	return c.upload(ctx, id, rel, func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(data)), nil }, sha, size, direct)
}

func (c *Client) upload(ctx context.Context, id, rel string, open func() (io.ReadCloser, error), sha string, size int64, direct *library.Upload) error {
	return c.retry(ctx, func() error {
		fh, err := open()
		if err != nil {
			return err
		}
		defer fh.Close()
		if direct != nil {
			return library.PutPresigned(ctx, *direct, fh, size)
		}
		resp, cancel, err := c.do(ctx, fileTimeout, http.MethodPut, "/books/"+id+"/files/"+rel, fh, size,
			map[string]string{"X-Content-SHA256": sha, "Content-Type": "application/octet-stream"})
		if err != nil {
			return err
		}
		defer cancel()
		defer resp.Body.Close()
		if resp.StatusCode/100 != 2 {
			return c.readStatus(resp)
		}
		return nil
	})
}

// Commit asks Hosting to swap the new package in; it answers with the publish time.
func (c *Client) Commit(ctx context.Context, id string, m library.Manifest, files []library.File, overwrite bool, storage string) (library.Summary, error) {
	var sum library.Summary
	err := c.jsonCall(ctx, http.MethodPost, "/books/"+id+"/commit", library.CommitRequest{Manifest: m, Files: files, Overwrite: overwrite, AudioStorage: storage}, &sum)
	return sum, err
}

// Unpublish removes the Book from Hosting. A Book that is not there counts as done.
func (c *Client) Unpublish(ctx context.Context, id string) error {
	err := c.jsonCall(ctx, http.MethodDelete, "/books/"+id, nil, nil)
	var se *statusError
	if errors.As(err, &se) && se.code == http.StatusNotFound && se.msg == "not found" {
		return nil
	}
	return err
}
