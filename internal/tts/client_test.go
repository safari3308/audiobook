package tts

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func fast(c *Client) *Client {
	c.Sleep = func(context.Context, time.Duration) error { return nil }
	return c
}

func TestVoicesAndPing(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/voices":
			if r.URL.Query().Get("lang") != "vi" || r.Header.Get("Authorization") != "" {
				t.Errorf("voices request = %s auth=%q", r.URL, r.Header.Get("Authorization"))
			}
			_, _ = w.Write([]byte(`{"voices":[{"id":"a","name":"A","languages":["vi"]},{"id":"b","languages":["en"]}]}`))
		case "/health":
			_, _ = w.Write([]byte(`{"status":"ok"}`))
		}
	}))
	defer srv.Close()
	c := New(srv.URL+"/", "secret")
	v, err := c.Voices(context.Background(), "vi")
	if err != nil || len(v) != 2 || !v[0].Supports("vi") || v[1].Supports("vi") || !(Voice{}).Supports("vi") {
		t.Fatalf("voices = %+v, %v", v, err)
	}
	if err := c.Ping(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestVoicesPassOnWhatTheServiceSends(t *testing.T) {
	body := `{"voices":[
		{"id":"xiaoao","name":"xiaoao","display_name":"Tiểu Áo","gender":"female","description":"","region":{"vi":"south"},
		 "speaking_rate":{"vi":4.5,"en":2.5},"source":"service","revision":"r1","languages":["vi","en"]},
		{"id":"b","name":"B","source":"builtin","languages":["vi"]}],"default_voices":{"vi":"b","en":"xiaoao"}}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(body)) }))
	defer srv.Close()
	c := New(srv.URL, "")
	v, err := c.Voices(context.Background(), "vi")
	if err != nil || len(v) != 2 {
		t.Fatalf("voices = %+v, %v", v, err)
	}
	if v[0].DisplayName != "Tiểu Áo" || v[0].Region["vi"] != "south" || v[0].SpeakingRate["en"] != 2.5 || v[0].Source != "service" || v[0].Default || !v[1].Default {
		t.Fatalf("voices = %+v", v)
	}
	out, _ := json.Marshal(v[0])
	for _, want := range []string{`"displayName":"Tiểu Áo"`, `"region":{"vi":"south"}`, `"speakingRate":{"en":2.5,"vi":4.5}`, `"source":"service"`} {
		if !strings.Contains(string(out), want) {
			t.Errorf("%s misses %s", out, want)
		}
	}

	// An older service sends none of these: they stay out of Studio's answer too.
	body = `{"voices":[{"id":"a","name":"A","gender":"male","description":"Calm","languages":["vi"]}]}`
	if v, err = c.Voices(context.Background(), "vi"); err != nil || len(v) != 1 {
		t.Fatalf("voices = %+v, %v", v, err)
	}
	if out, _ = json.Marshal(v[0]); string(out) != `{"id":"a","name":"A","gender":"male","description":"Calm","languages":["vi"]}` {
		t.Fatalf("older service = %s", out)
	}
}

func TestVoicesAndPingErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/voices" && r.URL.Query().Get("lang") == "bad" {
			_, _ = w.Write([]byte("not json"))
			return
		}
		http.Error(w, "down", 500)
	}))
	defer srv.Close()
	c := New(srv.URL, "")
	if _, err := c.Voices(context.Background(), "vi"); err == nil {
		t.Fatal("want error")
	}
	if _, err := c.Voices(context.Background(), "bad"); err == nil {
		t.Fatal("want decode error")
	}
	if err := c.Ping(context.Background()); err == nil {
		t.Fatal("want error")
	}
	srv.Close()
	if err := c.Ping(context.Background()); err == nil {
		t.Fatal("want connection error")
	}
}

func TestSynthesizeSendsRequestAndReadsHeaders(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			t.Errorf("auth = %q", r.Header.Get("Authorization"))
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["text"] != "Xin chào." || body["lang"] != "vi" || body["voice"] != "Hải Đăng" || body["speed"] != 1.25 {
			t.Errorf("body = %v", body)
		}
		w.Header().Set("X-Audio-Sample-Rate", "24000")
		w.Header().Set("X-Audio-Duration-Seconds", "1.5")
		_, _ = w.Write([]byte("RIFFdata"))
	}))
	defer srv.Close()
	a, err := New(srv.URL, "tok").Synthesize(context.Background(), "Xin chào.", "vi", "Hải Đăng", 1.25)
	if err != nil || string(a.WAV) != "RIFFdata" || a.SampleRate != 24000 || a.Duration != 1500*time.Millisecond {
		t.Fatalf("%+v %v", a, err)
	}
}

func TestSynthesizeOmitsEmptyVoiceAndDefaultsHeaders(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if _, has := body["voice"]; has {
			t.Errorf("voice must be omitted: %v", body)
		}
		_, _ = w.Write([]byte("x"))
	}))
	defer srv.Close()
	a, err := New(srv.URL, "").Synthesize(context.Background(), "t", "en", "", 1)
	if err != nil || a.SampleRate != 48000 || a.Duration != 0 {
		t.Fatalf("%+v %v", a, err)
	}
}

func TestSynthesizeRetriesTransientErrors(t *testing.T) {
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) < 3 {
			http.Error(w, "engine loading", http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()
	var slept []time.Duration
	c := New(srv.URL, "")
	c.Sleep = func(_ context.Context, d time.Duration) error { slept = append(slept, d); return nil }
	if _, err := c.Synthesize(context.Background(), "t", "vi", "", 1); err != nil {
		t.Fatal(err)
	}
	if n.Load() != 3 || len(slept) != 2 || slept[0] != time.Second || slept[1] != 4*time.Second {
		t.Fatalf("calls=%d slept=%v", n.Load(), slept)
	}
}

func TestSynthesizeGivesUpAndDoesNotRetryClientErrors(t *testing.T) {
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		if r.URL.Query().Get("x") == "" && strings.Contains(r.Header.Get("User-Agent"), "never") {
			return
		}
		http.Error(w, "bad text", http.StatusBadRequest)
	}))
	defer srv.Close()
	_, err := fast(New(srv.URL, "")).Synthesize(context.Background(), "t", "vi", "", 1)
	se, ok := err.(*StatusError)
	if !ok || se.Code != 400 || se.Retryable() || n.Load() != 1 {
		t.Fatalf("err=%v calls=%d", err, n.Load())
	}

	n.Store(0)
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		http.Error(w, "boom", 500)
	}))
	defer down.Close()
	_, err = fast(New(down.URL, "")).Synthesize(context.Background(), "t", "vi", "", 1)
	if err == nil || n.Load() != 3 {
		t.Fatalf("err=%v calls=%d", err, n.Load())
	}
}

func TestSynthesizeStopsOnCancel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "x", 503) }))
	defer srv.Close()
	ctx, cancel := context.WithCancel(context.Background())
	c := New(srv.URL, "")
	c.Sleep = func(ctx context.Context, _ time.Duration) error { cancel(); return ctx.Err() }
	if _, err := c.Synthesize(ctx, "t", "vi", "", 1); err == nil {
		t.Fatal("want cancellation error")
	}
	cancelled, cancel2 := context.WithCancel(context.Background())
	cancel2()
	if _, err := fast(New(srv.URL, "")).Synthesize(cancelled, "t", "vi", "", 1); err == nil {
		t.Fatal("want error for cancelled context")
	}
}

func TestSleepCtx(t *testing.T) {
	if err := sleepCtx(context.Background(), time.Millisecond); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := sleepCtx(ctx, time.Hour); err == nil {
		t.Fatal("want error")
	}
}

func TestOversizedAudioIsRejected(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		buf := make([]byte, 1<<20)
		for i := 0; i < 65; i++ {
			_, _ = w.Write(buf)
		}
	}))
	defer srv.Close()
	if _, err := fast(New(srv.URL, "")).Synthesize(context.Background(), "t", "vi", "", 1); err == nil {
		t.Fatal("want oversize error")
	}
}
