package tts

import (
	"context"
	"errors"
	"net"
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

// probe tells what a request shows about the service.
type probe int

const (
	probeHealth  probe = iota // the liveness endpoint
	probeListing              // another public endpoint
	probeAuthed               // a request that sent the token
	probeModels               // the model list of an OpenAI-compatible service
)

// ticket is what begin knows about one request.
type ticket struct {
	at    int64
	probe probe
}

// Monitor follows whether the TTS service answers and reports only changes of that state, from every request
// the Client makes. The first answer after start is news only when it is bad.
//
// Requests overlap and end late, and a busy service answers its liveness check late. So a request says nothing
// when the opposite was found out after it started: a failure after an answer, an answer after a failure. A
// liveness check that only ran out of time also says nothing while a synthesis is waiting for its answer. A
// refused or reset connection is taken at once.
type Monitor struct {
	report activity.Reporter

	mu    sync.Mutex
	state reach
	// clock orders the starts and ends of requests. lastAnswer and lastFailure are when the service last
	// answered and last did not; authed is the start of the latest request with the token that was used.
	clock, lastAnswer, lastFailure, authed int64
	// waiting counts the requests with the token that have no answer yet.
	waiting int
}

// NewMonitor returns a Monitor that reports to r.
func NewMonitor(r activity.Reporter) *Monitor { return &Monitor{report: r} }

func (m *Monitor) begin(p probe) ticket {
	if m == nil {
		return ticket{}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.clock++
	if p == probeAuthed {
		m.waiting++
	}
	return ticket{at: m.clock, probe: p}
}

// end takes the outcome of the request that begin gave t. Only the success of a request with the token shows
// the token is accepted, since the other endpoints are public.
func (m *Monitor) end(ctx context.Context, t ticket, resp *http.Response, err error) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	authed := t.probe == probeAuthed
	if authed {
		m.waiting--
	}
	var (
		to      reach
		status  int
		reason  string
		timeout bool
	)
	switch {
	case err != nil:
		if errors.Is(ctx.Err(), context.Canceled) {
			return // the caller gave up; that says nothing about the service
		}
		var netErr net.Error
		timeout = errors.Is(err, context.DeadlineExceeded) || errors.As(err, &netErr) && netErr.Timeout()
		to, reason = reachDown, err.Error()
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		to, status = reachRefused, resp.StatusCode
	case t.probe == probeModels:
		to = reachOK // any other answer shows that it is there
	case resp.StatusCode == http.StatusOK:
		to = reachOK
	case t.probe == probeHealth:
		to, status = reachDown, resp.StatusCode
	case authed && resp.StatusCode < 500:
		to = reachOK // it did not like the request, but it is there and took the token
	default:
		return // it answered, but it may be loading its engine
	}

	m.clock++
	if to == reachDown {
		if m.lastAnswer > t.at || (timeout && !authed && m.waiting > 0) {
			return
		}
		m.lastFailure = m.clock
	} else {
		if m.lastFailure > t.at {
			return
		}
		m.lastAnswer = m.clock
	}
	if authed {
		if t.at < m.authed {
			return
		}
		m.authed = t.at
	}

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
