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

	"github.com/safari3308/audiobook/internal/config"
	"github.com/safari3308/audiobook/internal/narrate"
)

// readEvent reads one SSE message (skipping comments) from the stream.
func readEvent(t *testing.T, br *bufio.Reader) (id string, e narrate.Event) {
	t.Helper()
	for {
		var lines []string
		for {
			line, err := br.ReadString('\n')
			if err != nil {
				t.Fatalf("stream ended: %v", err)
			}
			line = strings.TrimRight(line, "\r\n")
			if line == "" {
				break
			}
			lines = append(lines, line)
		}
		var data string
		for _, l := range lines {
			switch {
			case strings.HasPrefix(l, "id: "):
				id = strings.TrimPrefix(l, "id: ")
			case strings.HasPrefix(l, "data: "):
				data = strings.TrimPrefix(l, "data: ")
			}
		}
		if data == "" { // a comment such as ": ok" or ": ping"
			continue
		}
		if err := json.Unmarshal([]byte(data), &e); err != nil {
			t.Fatal(err)
		}
		return id, e
	}
}

func openStream(t *testing.T, srv *httptest.Server, lastID string) (*bufio.Reader, func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/studio/events", nil)
	if lastID != "" {
		req.Header.Set("Last-Event-ID", lastID)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") || resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("%d %v", resp.StatusCode, resp.Header)
	}
	return bufio.NewReader(resp.Body), func() { cancel(); resp.Body.Close() }
}

func TestEventsStreamReplaysAndGoesLive(t *testing.T) {
	h, _, mgr := narrationHandler(t, &fakeTTS{}, true)
	feed := mgr.Feed()
	feed.Publish(narrate.Event{Kind: narrate.EventJobStarted})
	feed.Publish(narrate.Event{Kind: narrate.EventChunkStarted, Text: "Tôi đi học."})
	srv := httptest.NewServer(h)
	defer srv.Close()

	br, closeStream := openStream(t, srv, "")
	defer closeStream()
	if id, e := readEvent(t, br); id != "1" || e.Kind != narrate.EventJobStarted {
		t.Fatalf("first = %s %+v", id, e)
	}
	if id, e := readEvent(t, br); id != "2" || e.Text != "Tôi đi học." {
		t.Fatalf("second = %s %+v", id, e)
	}
	feed.Publish(narrate.Event{Kind: narrate.EventChunkDone, Chunk: 1})
	if id, e := readEvent(t, br); id != "3" || e.Kind != narrate.EventChunkDone {
		t.Fatalf("live = %s %+v", id, e)
	}

	// Reconnect with Last-Event-ID: only newer events replay.
	br2, close2 := openStream(t, srv, "2")
	defer close2()
	if id, _ := readEvent(t, br2); id != "3" {
		t.Fatalf("replay after 2 started at %s", id)
	}
}

func TestEventsPingAndClear(t *testing.T) {
	h, _, mgr := narrationHandler(t, &fakeTTS{}, true)
	srv := httptest.NewServer(h)
	defer srv.Close()
	br, closeStream := openStream(t, srv, "")
	defer closeStream()

	mgr.Feed().Publish(narrate.Event{Kind: narrate.EventJobStarted})
	readEvent(t, br)
	req, _ := http.NewRequest(http.MethodDelete, srv.URL+"/api/studio/narration/feed", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusNoContent {
		t.Fatalf("clear = %v %v", resp, err)
	}
	if _, e := readEvent(t, br); e.Kind != narrate.EventCleared {
		t.Fatalf("event = %+v", e)
	}
	if n := len(mgr.Feed().Since(0)); n != 0 {
		t.Fatalf("feed has %d events", n)
	}
}

func TestEventsPingKeepsStreamAlive(t *testing.T) {
	feed := narrate.NewFeed()
	h := &studioEvents{feed: feed, ping: 10 * time.Millisecond}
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
	if rec := call(t, h, http.MethodGet, "/api/studio/events", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("Hosting answered %d", rec.Code)
	}
}
