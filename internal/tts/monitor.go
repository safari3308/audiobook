package tts

import (
	"context"
	"errors"
	"net/http"
	"sync"

	"github.com/safari3308/audiobook/internal/activity"
)

// The kinds the Console gets about the TTS service.
const (
	KindUnreachable = "tts-unreachable"
	KindReachable   = "tts-reachable"
	KindRefused     = "tts-refused"
)

type reach int

const (
	reachUnknown reach = iota
	reachOK
	reachDown
	reachRefused
)

// Monitor follows whether the TTS service answers and reports only changes of that state, from every request
// the Client makes. The first answer after start is news only when it is bad.
type Monitor struct {
	report activity.Reporter

	mu    sync.Mutex
	state reach
	// next numbers the requests as they start; any and authed are the latest whose answer was used, so that a
	// slow answer cannot undo what a later request found out.
	next, any, authed int64
}

// NewMonitor returns a Monitor that reports to r.
func NewMonitor(r activity.Reporter) *Monitor { return &Monitor{report: r} }

func (m *Monitor) begin() int64 {
	if m == nil {
		return 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.next++
	return m.next
}

// end takes the outcome of the request that begin numbered ticket. authed tells a request that sent the
// token: only its success shows the token is accepted, since the other endpoints are public.
func (m *Monitor) end(ctx context.Context, ticket int64, authed bool, resp *http.Response, err error) {
	if m == nil {
		return
	}
	var (
		to     reach
		status int
		reason string
	)
	switch {
	case err != nil:
		if errors.Is(ctx.Err(), context.Canceled) {
			return // the caller gave up; that says nothing about the service
		}
		to, reason = reachDown, err.Error()
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		to, status = reachRefused, resp.StatusCode
	case authed && resp.StatusCode >= 500:
		return // it answered, but it may be loading its engine
	case !authed && resp.StatusCode != http.StatusOK:
		to, status = reachDown, resp.StatusCode
	default:
		to = reachOK
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if authed {
		if ticket < m.authed {
			return
		}
		m.authed = ticket
	} else if ticket < m.any {
		return
	}
	m.any = max(m.any, ticket)

	from := m.state
	if to == from || (to == reachOK && from == reachRefused && !authed) {
		return
	}
	m.state = to
	e := activity.Entry{Source: activity.SourceTTS, Level: activity.Error, Error: reason, Count: status}
	switch to {
	case reachDown:
		e.Kind = KindUnreachable
	case reachRefused:
		e.Kind = KindRefused
	default:
		if from == reachUnknown {
			return
		}
		e.Kind, e.Level = KindReachable, activity.Info
	}
	// Reported under the lock, so entries keep the order of the changes. A report never blocks.
	m.report.Report(e)
}

type retryKey struct{}

// OnRetry returns a context whose requests call f before each further attempt, with the number of the attempt
// about to start and why the one before failed.
func OnRetry(ctx context.Context, f func(attempt int, why error)) context.Context {
	return context.WithValue(ctx, retryKey{}, f)
}

func retried(ctx context.Context, attempt int, why error) {
	if f, ok := ctx.Value(retryKey{}).(func(int, error)); ok {
		f(attempt, why)
	}
}
