package tts

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/safari3308/audiobook/internal/activity"
)

type collector struct {
	mu  sync.Mutex
	got []activity.Entry
}

func (c *collector) Report(e activity.Entry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.got = append(c.got, e)
}

func (c *collector) kinds() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []string
	for _, e := range c.got {
		out = append(out, e.Kind)
	}
	return strings.Join(out, ",")
}

func answer(status int) (*http.Response, error) { return &http.Response{StatusCode: status}, nil }

func TestMonitorReportsChangesOnly(t *testing.T) {
	c := &collector{}
	m := NewMonitor(c)
	ask := func(p probe, resp *http.Response, err error) {
		m.end(context.Background(), m.begin(p), resp, err)
	}
	public := func(status int) { r, err := answer(status); ask(probeHealth, r, err) }
	authed := func(status int) { r, err := answer(status); ask(probeAuthed, r, err) }
	down := func() { ask(probeHealth, nil, errors.New("connection refused")) }
	want := func(kinds string) {
		t.Helper()
		if c.kinds() != kinds {
			t.Fatalf("got %q, want %q", c.kinds(), kinds)
		}
	}

	public(200) // the first answer after start is good: no news
	public(200)
	want("")
	down()
	down()
	down()
	want("tts-unreachable")
	public(200)
	public(200)
	want("tts-unreachable,tts-reachable")
	authed(401)
	authed(403)
	public(200) // a public endpoint answers also with a wrong token
	want("tts-unreachable,tts-reachable,tts-refused")
	authed(503) // loading its engine
	want("tts-unreachable,tts-reachable,tts-refused")
	authed(200)
	want("tts-unreachable,tts-reachable,tts-refused,tts-reachable")
	public(503)
	want("tts-unreachable,tts-reachable,tts-refused,tts-reachable,tts-unreachable")
	refused := c.got[2]
	if refused.Count != 401 || refused.Level != activity.Error || refused.Source != activity.SourceTTS || c.got[0].Error != "connection refused" || c.got[1].Level != activity.Info || c.got[4].Count != 503 {
		t.Fatalf("%+v", c.got)
	}
}

func TestMonitorFirstCheckThatFails(t *testing.T) {
	for name, tc := range map[string]struct {
		status int
		err    error
		want   string
	}{
		"unreachable": {err: errors.New("no route"), want: KindUnreachable},
		"refused":     {status: 401, want: KindRefused},
	} {
		c := &collector{}
		m := NewMonitor(c)
		var resp *http.Response
		if tc.err == nil {
			resp, _ = answer(tc.status)
		}
		m.end(context.Background(), m.begin(probeAuthed), resp, tc.err)
		if c.kinds() != tc.want {
			t.Errorf("%s: %q", name, c.kinds())
		}
	}
}

func TestMonitorIgnoresACancelledRequestAndAStaleAnswer(t *testing.T) {
	c := &collector{}
	m := NewMonitor(c)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	m.end(ctx, m.begin(probeHealth), nil, context.Canceled)
	if c.kinds() != "" {
		t.Fatalf("the caller gave up: %q", c.kinds())
	}
	slow := m.begin(probeHealth)
	later := m.begin(probeHealth)
	ok, _ := answer(200)
	m.end(context.Background(), later, ok, nil)
	m.end(context.Background(), slow, nil, errors.New("timeout"))
	if c.kinds() != "" {
		t.Fatalf("a slow answer undid a later one: %q", c.kinds())
	}

	// A public check that started later does not hide that a synthesis was refused.
	synth := m.begin(probeAuthed)
	ping := m.begin(probeHealth)
	m.end(context.Background(), ping, ok, nil)
	refused, _ := answer(401)
	m.end(context.Background(), synth, refused, nil)
	if c.kinds() != KindRefused {
		t.Fatalf("%q", c.kinds())
	}
}

func TestMonitorUnderManyChecksAtOnce(t *testing.T) {
	c := &collector{}
	m := NewMonitor(c)
	var wg sync.WaitGroup
	for range 50 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			m.end(context.Background(), m.begin(probeHealth), nil, errors.New("down"))
		}()
	}
	wg.Wait()
	if c.kinds() != KindUnreachable {
		t.Fatalf("%q", c.kinds())
	}
}

func TestMonitorDoesNotFlapOnABusyOrPartlyFailingService(t *testing.T) {
	bg := context.Background()
	ok, _ := answer(200)
	unavailable, _ := answer(503)
	late := context.DeadlineExceeded
	gone := errors.New("connection refused")
	type run func(m *Monitor)
	health := func(resp *http.Response, err error) run {
		return func(m *Monitor) { m.end(bg, m.begin(probeHealth), resp, err) }
	}
	for name, tc := range map[string]struct {
		steps []run
		want  string
	}{
		"the list fails while the liveness check is fine": {want: "", steps: []run{
			health(ok, nil), func(m *Monitor) { m.end(bg, m.begin(probeListing), unavailable, nil) },
			health(ok, nil), func(m *Monitor) { m.end(bg, m.begin(probeListing), unavailable, nil) },
		}},
		"a late liveness check while a synthesis waits": {want: "", steps: []run{func(m *Monitor) {
			synth := m.begin(probeAuthed)
			health(nil, late)(m)
			health(nil, late)(m)
			m.end(bg, synth, ok, nil)
		}}},
		"a late liveness check after a synthesis succeeded during it": {want: "", steps: []run{func(m *Monitor) {
			check := m.begin(probeHealth)
			m.end(bg, m.begin(probeAuthed), ok, nil)
			m.end(bg, check, nil, late)
		}}},
		"an old synthesis times out after a newer answer": {want: "", steps: []run{func(m *Monitor) {
			old := m.begin(probeAuthed)
			health(ok, nil)(m)
			m.end(bg, old, nil, late)
		}}},
		"an old synthesis answers after the service went away": {want: KindUnreachable, steps: []run{func(m *Monitor) {
			old := m.begin(probeAuthed)
			health(nil, gone)(m)
			m.end(bg, old, ok, nil)
		}}},
		"gone while a synthesis waits": {want: KindUnreachable, steps: []run{func(m *Monitor) {
			synth := m.begin(probeAuthed)
			health(nil, gone)(m)
			m.end(bg, synth, nil, gone)
			health(nil, gone)(m)
		}}},
		"hanging with nothing else going on": {want: KindUnreachable, steps: []run{health(nil, late), health(nil, late)}},
		"hanging with a synthesis that then times out": {want: KindUnreachable, steps: []run{func(m *Monitor) {
			synth := m.begin(probeAuthed)
			health(nil, late)(m)
			m.end(bg, synth, nil, late)
			health(nil, late)(m)
		}}},
	} {
		c := &collector{}
		m := NewMonitor(c)
		for _, step := range tc.steps {
			step(m)
		}
		if c.kinds() != tc.want {
			t.Errorf("%s: %q, want %q", name, c.kinds(), tc.want)
		}
	}
}

func TestClientFeedsItsMonitorAndTellsOfRetries(t *testing.T) {
	var status atomic.Int32
	status.Store(200)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(int(status.Load())) }))
	defer srv.Close()
	col := &collector{}
	c := New(srv.URL, "t")
	c.Monitor = NewMonitor(col)
	c.Sleep = func(context.Context, time.Duration) error { return nil }
	if err := c.Ping(context.Background()); err != nil {
		t.Fatal(err)
	}
	status.Store(503)
	var attempts []int
	ctx := OnRetry(context.Background(), func(n int, why error) {
		if why == nil {
			t.Error("no reason")
		}
		attempts = append(attempts, n)
	})
	_, _ = c.Synthesize(ctx, "x", "vi", "", 1)
	if len(attempts) != 2 || attempts[0] != 2 || attempts[1] != 3 || col.kinds() != "" {
		t.Fatalf("attempts %v, entries %q", attempts, col.kinds())
	}
	status.Store(401)
	_, _ = c.Synthesize(context.Background(), "x", "vi", "", 1)
	if col.kinds() != KindRefused {
		t.Fatalf("%q", col.kinds())
	}
}

func TestAFailedSynthesisDoesNotRepeatTheBook(t *testing.T) {
	sent := "Đêm ấy trời mưa rất to và không ai ra khỏi nhà."
	for name, body := range map[string]string{
		"validation":     `{"detail":[{"msg":"too long","input":"` + sent + `","loc":["body"]}]}`,
		"message":        `{"detail":"cannot read: ` + sent + `"}`,
		"part":           `{"error":"near: trời mưa rất to và không ai"}`,
		"plain":          "failed on " + sent,
		"cut json":       `{"detail":"` + sent[:30],
		"another object": `{"text":"` + sent + `"}`,
	} {
		if got := safeBody(body, sent); strings.Contains(got, "mưa") {
			t.Errorf("%s: %q", name, got)
		}
	}
	for body, want := range map[string]string{
		`{"detail":"engine loading"}`:                "engine loading",
		`{"detail":[{"msg":"a"},{"msg":"b"}]}`:       "a; b",
		`{"error":"unknown voice","input":"Đêm ấy"}`: "unknown voice",
		"Bad Gateway": "Bad Gateway",
		"":            "",
	} {
		if got := safeBody(body, sent); got != want {
			t.Errorf("safeBody(%q) = %q, want %q", body, got, want)
		}
	}
	if safeBody("no: Chương", "Chương") != "" || safeBody("ok a", "a") != "ok a" {
		t.Error("short texts")
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(422)
		_, _ = w.Write([]byte(`{"detail":[{"msg":"bad input","input":"` + sent + `"}]}`))
	}))
	defer srv.Close()
	_, err := New(srv.URL, "").Synthesize(context.Background(), sent, "vi", "", 1)
	if err == nil || strings.Contains(err.Error(), "mưa") || !strings.Contains(err.Error(), "bad input") {
		t.Fatalf("err = %v", err)
	}
}
