package server

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/safari3308/audiobook/internal/activity"
	"github.com/safari3308/audiobook/internal/config"
	"github.com/safari3308/audiobook/internal/narrate"
)

type streamEvent struct {
	name  string
	run   string
	list  []activity.Entry
	entry activity.Entry
}

// readEvent reads one SSE message (skipping comments) from the stream.
func readEvent(t *testing.T, br *bufio.Reader) streamEvent {
	t.Helper()
	for {
		var name, data string
		for {
			line, err := br.ReadString('\n')
			if err != nil {
				t.Fatalf("stream ended: %v", err)
			}
			line = strings.TrimRight(line, "\r\n")
			if line == "" {
				break
			}
			if v, ok := strings.CutPrefix(line, "event: "); ok {
				name = v
			}
			if v, ok := strings.CutPrefix(line, "data: "); ok {
				data = v
			}
		}
		if data == "" { // a comment such as ": ping", or the retry time
			continue
		}
		ev := streamEvent{name: name}
		if name == "snapshot" {
			var s snapshot
			if err := json.Unmarshal([]byte(data), &s); err != nil {
				t.Fatal(err)
			}
			ev.run, ev.list = s.Run, s.Entries
		} else if err := json.Unmarshal([]byte(data), &ev.entry); err != nil {
			t.Fatal(err)
		}
		return ev
	}
}

func openStream(t *testing.T, srv *httptest.Server) (*bufio.Reader, func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/studio/events", nil)
	// A browser that connects again sends this; the answer is the whole list all the same.
	req.Header.Set("Last-Event-ID", "2")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") || resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("%d %v", resp.StatusCode, resp.Header)
	}
	return bufio.NewReader(resp.Body), func() { cancel(); resp.Body.Close() }
}

func TestEventsStreamSendsTheListAndGoesLive(t *testing.T) {
	h, _, mgr := narrationHandler(t, &fakeTTS{}, true)
	log := mgr.Log()
	log.Report(activity.Entry{Kind: narrate.EventJobStarted})
	log.Report(activity.Entry{Kind: narrate.EventChunkStarted, Text: "Tôi đi học."})
	srv := httptest.NewServer(h)
	defer srv.Close()

	br, closeStream := openStream(t, srv)
	defer closeStream()
	first := readEvent(t, br)
	if first.name != "snapshot" || first.run != log.Run() || len(first.list) != 2 || first.list[1].Text != "Tôi đi học." {
		t.Fatalf("%+v", first)
	}
	log.Report(activity.Entry{Kind: narrate.EventChunkDone, Chunk: 1})
	if ev := readEvent(t, br); ev.name != "entry" || ev.entry.Seq != 3 || ev.entry.Kind != narrate.EventChunkDone {
		t.Fatalf("live = %+v", ev)
	}

	// A second connection gets everything, with nothing missing and nothing twice.
	br2, close2 := openStream(t, srv)
	defer close2()
	if ev := readEvent(t, br2); ev.name != "snapshot" || len(ev.list) != 3 || ev.list[2].Seq != 3 {
		t.Fatalf("%+v", ev)
	}
}

func TestEventsClearReachesEveryTab(t *testing.T) {
	h, _, mgr := narrationHandler(t, &fakeTTS{}, true)
	srv := httptest.NewServer(h)
	defer srv.Close()
	one, closeOne := openStream(t, srv)
	defer closeOne()
	two, closeTwo := openStream(t, srv)
	defer closeTwo()
	for _, br := range []*bufio.Reader{one, two} {
		if ev := readEvent(t, br); ev.name != "snapshot" || ev.list == nil || len(ev.list) != 0 {
			t.Fatalf("an empty list is a list: %+v", ev)
		}
	}
	mgr.Log().Report(activity.Entry{Kind: narrate.EventJobStarted})
	readEvent(t, one)
	readEvent(t, two)
	req, _ := http.NewRequest(http.MethodDelete, srv.URL+"/api/studio/console", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusNoContent {
		t.Fatalf("clear = %v %v", resp, err)
	}
	for _, br := range []*bufio.Reader{one, two} {
		if ev := readEvent(t, br); ev.entry.Kind != activity.KindCleared {
			t.Fatalf("event = %+v", ev)
		}
	}
	if n := len(mgr.Log().Entries()); n != 0 {
		t.Fatalf("the Console has %d entries", n)
	}
}

func TestEventsPingKeepsStreamAlive(t *testing.T) {
	h := &studioEvents{log: activity.New(activity.Secrets{}), ping: 10 * time.Millisecond}
	rec := httptest.NewRecorder()
	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()
	h.stream(rec, httptest.NewRequest(http.MethodGet, "/api/studio/events", nil).WithContext(ctx))
	if !strings.Contains(rec.Body.String(), ": ping") {
		t.Fatalf("no ping in %q", rec.Body.String())
	}
}

func TestEventsRouteIsNotRegisteredInHosting(t *testing.T) {
	h := New(config.Config{Mode: config.ModeHosting}, nil, "x", Deps{})
	for method, path := range map[string]string{http.MethodGet: "/api/studio/events", http.MethodDelete: "/api/studio/console"} {
		if rec := call(t, h, method, path, ""); rec.Code != http.StatusNotFound {
			t.Fatalf("Hosting answered %d to %s %s", rec.Code, method, path)
		}
	}
}
