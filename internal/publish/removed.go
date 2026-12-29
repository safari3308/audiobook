package publish

// A Book that was unpublished on Hosting, and what an unpublish would free there (spec 037, FR-27 and FR-28).

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/safari3308/audiobook/internal/library"
)

const (
	// askTimeout is what the status of a Book may wait for Hosting.
	askTimeout = 3 * time.Second
	// askPause is how long Studio goes by publish.json alone after Hosting did not answer.
	askPause = 30 * time.Second
)

// noticeRemoved forgets the publish state of a Book that Hosting says it does not hold, as Unpublish does. Its
// next publish then counts as its first. Without a clear answer the state stays.
func (m *Manager) noticeRemoved(bookID, dir string) error {
	m.mu.Lock()
	client, skip := m.client, m.runsLocked(bookID) || time.Now().Before(m.quietUntil)
	m.mu.Unlock()
	if client == nil || skip {
		return nil
	}
	rec, err := LoadState(dir)
	if err != nil || rec == nil || rec.Target != client.Target() {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), askTimeout)
	defer cancel()
	found, err := client.holds(ctx, bookID)
	m.mu.Lock()
	defer m.mu.Unlock()
	if err != nil {
		m.quietUntil = time.Now().Add(askPause)
		return nil
	}
	if found || m.client != client || m.runsLocked(bookID) {
		return nil
	}
	// A publish that ended while Hosting was asked has written a newer state.
	now, err := LoadState(dir)
	if err != nil || now == nil || !now.PublishedAt.Equal(rec.PublishedAt) {
		return err
	}
	if m.job != nil && m.job.BookID == bookID {
		m.job = nil
	}
	return ClearState(dir)
}

func (m *Manager) runsLocked(bookID string) bool {
	return m.job != nil && m.job.BookID == bookID && m.job.State == JobRunning
}

// Frees says how much an unpublish of the Book frees in which Storage. It is empty when Hosting is too old to
// say or does not hold the Book.
func (m *Manager) Frees(ctx context.Context, bookID string) ([]library.Freed, error) {
	none := []library.Freed{}
	if _, err := m.books.Dir(bookID); err != nil {
		return none, err
	}
	c := m.hosting()
	if c == nil {
		return none, nil
	}
	frees, err := c.Frees(ctx, bookID)
	if err != nil {
		if refusedBy(ctx, c, err) {
			m.reportRefused(c)
			return none, ErrRefused
		}
		return none, err
	}
	return append(none, frees...), nil
}

// holds asks once whether Hosting has the Book. The record of a long Book is megabytes, so it asks with HEAD,
// which every Hosting answers on this route. A HEAD answer has no words to say whose "not found" it is, so that
// one is asked again with GET.
func (c *Client) holds(ctx context.Context, id string) (bool, error) {
	resp, cancel, err := c.do(ctx, controlTimeout, http.MethodHead, "/books/"+id, nil, 0, nil)
	if err != nil {
		return false, err
	}
	defer cancel()
	resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		return true, nil
	}
	if resp.StatusCode != http.StatusNotFound {
		return false, &statusError{code: resp.StatusCode, msg: "unexpected answer"}
	}
	var info library.Info
	err = c.jsonCall(ctx, http.MethodGet, "/books/"+id, nil, &info)
	if notHeld(err) {
		return false, nil
	}
	return err == nil, err
}

// notHeld recognises Hosting's own answer for a Book it does not have, not the 404 of something in front of it.
func notHeld(err error) bool {
	var se *statusError
	return errors.As(err, &se) && se.code == http.StatusNotFound && se.msg == "not found"
}

// Frees asks what an unpublish of the Book frees. A Hosting from before it could say answers 404.
func (c *Client) Frees(ctx context.Context, id string) ([]library.Freed, error) {
	var out struct {
		Frees []library.Freed `json:"frees"`
	}
	err := c.retry(ctx, func() error {
		out.Frees = nil
		return c.jsonCall(ctx, http.MethodGet, "/books/"+id+"/frees", nil, &out)
	})
	var se *statusError
	if errors.As(err, &se) && se.code == http.StatusNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	for i := range out.Frees {
		out.Frees[i].Storage = c.hide(out.Frees[i].Storage)
	}
	return out.Frees, nil
}
