package hosting

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/safari3308/audiobook/internal/audiomove"
	"github.com/safari3308/audiobook/internal/auth"
	hostingcfg "github.com/safari3308/audiobook/internal/config/hosting"
	"github.com/safari3308/audiobook/internal/library"
	"github.com/safari3308/audiobook/internal/pairing"
	"github.com/safari3308/audiobook/internal/progress"
	"github.com/safari3308/audiobook/internal/storagesettings"
)

type rawSSEEvent struct {
	name string
	data string
}

func readRawSSEEvent(t *testing.T, br *bufio.Reader) rawSSEEvent {
	t.Helper()
	for {
		var name, data string
		for {
			line, err := br.ReadString('\n')
			if err != nil {
				t.Fatalf("stream ended before event: %v", err)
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
		if data == "" {
			continue // retry directive or ": ping" comment
		}
		return rawSSEEvent{name: name, data: data}
	}
}

func openAdminSSE(t *testing.T, srv *httptest.Server, cookie *http.Cookie) (*bufio.Reader, func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/admin/events", nil)
	if cookie != nil {
		req.AddCookie(cookie)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		cancel()
		_ = resp.Body.Close()
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if got := resp.Header.Get("Content-Type"); got != "text/event-stream" {
		t.Fatalf("Content-Type = %q", got)
	}
	if got := resp.Header.Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q", got)
	}
	if got := resp.Header.Get("X-Accel-Buffering"); got != "no" {
		t.Fatalf("X-Accel-Buffering = %q", got)
	}
	return bufio.NewReader(resp.Body), func() {
		cancel()
		_ = resp.Body.Close()
	}
}

func waitForSubs(t *testing.T, e *AdminEvents, want int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		e.mu.Lock()
		n := len(e.subs)
		e.mu.Unlock()
		if n == want {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	e.mu.Lock()
	n := len(e.subs)
	e.mu.Unlock()
	t.Fatalf("subscribers = %d, want %d", n, want)
}

func TestAdminEventsNotRegisteredWhenNil(t *testing.T) {
	lib, err := library.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h := New(hostingcfg.Config{DevNoAuth: true}, nil, "test", Deps{Library: lib})
	if rec := adminCall(h, http.MethodGet, "/api/admin/events", nil, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

func TestAdminEventsAuthGuards(t *testing.T) {
	lib, err := library.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	events := NewAdminEvents()
	admin := New(hostingcfg.Config{}, nil, "test", Deps{Library: lib, Auth: signInService("boss@example.com"), Events: events})
	basic := New(hostingcfg.Config{}, nil, "test", Deps{Library: lib, Auth: signInService("fan@example.com"), Events: events})
	closed := New(hostingcfg.Config{}, nil, "test", Deps{Library: lib, Events: events})
	dev := New(hostingcfg.Config{DevNoAuth: true}, nil, "test", Deps{Library: lib, Events: events})
	adminCookie, basicCookie := signIn(t, admin), signIn(t, basic)

	cases := []struct {
		name    string
		h       http.Handler
		cookie  *http.Cookie
		headers map[string]string
		want    int
	}{
		{"signed out", admin, nil, nil, http.StatusUnauthorized},
		{"basic role", basic, basicCookie, nil, http.StatusForbidden},
		{"cross-site", admin, adminCookie, map[string]string{"Sec-Fetch-Site": "cross-site"}, http.StatusForbidden},
		{"foreign origin", admin, adminCookie, map[string]string{"Origin": "https://evil.example"}, http.StatusForbidden},
		{"no sign-in configured", closed, nil, nil, http.StatusUnauthorized},
		{"dev cross-site", dev, nil, map[string]string{"Sec-Fetch-Site": "cross-site"}, http.StatusForbidden},
		{"dev bearer rejected", dev, nil, map[string]string{"Authorization": "Bearer tok"}, http.StatusForbidden},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := adminCall(tc.h, http.MethodGet, "/api/admin/events", tc.cookie, tc.headers)
			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d (%s)", rec.Code, tc.want, rec.Body.String())
			}
		})
	}
}

func TestAdminEventsStreamLifecycleAndPing(t *testing.T) {
	events := NewAdminEvents()
	events.ping = 10 * time.Millisecond
	rec := httptest.NewRecorder()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
	defer cancel()
	events.stream(rec, httptest.NewRequest(http.MethodGet, "/api/admin/events", nil).WithContext(ctx), "Ann")
	body := rec.Body.String()
	if !strings.HasPrefix(body, "retry: 1000\n\n") || !strings.Contains(body, ": ping\n\n") {
		t.Fatalf("unexpected body: %q", body)
	}
	// Already-expired session returns 401 without subscribing.
	expiredCtx := context.WithValue(context.Background(), sessionEndKey{}, sessionEnd{
		left: 0,
		over: func() bool { return true },
	})
	recExp := httptest.NewRecorder()
	events.stream(recExp, httptest.NewRequest(http.MethodGet, "/api/admin/events", nil).WithContext(expiredCtx), "Ann")
	if recExp.Code != http.StatusUnauthorized || recExp.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("expired status=%d cache-control=%q, want 401 no-store", recExp.Code, recExp.Header().Get("Cache-Control"))
	}
	// Already signed-out session returns 401 immediately even when left > 0.
	signedOut := make(chan struct{})
	close(signedOut)
	signedOutCtx := context.WithValue(context.Background(), sessionEndKey{}, sessionEnd{
		left:    time.Minute,
		over:    func() bool { return false },
		signOut: signedOut,
	})
	recOut := httptest.NewRecorder()
	events.stream(recOut, httptest.NewRequest(http.MethodGet, "/api/admin/events", nil).WithContext(signedOutCtx), "Ann")
	if recOut.Code != http.StatusUnauthorized || recOut.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("signed-out status=%d cache-control=%q, want 401 no-store", recOut.Code, recOut.Header().Get("Cache-Control"))
	}
	waitForSubs(t, events, 0)
}

func TestAdminEventsCloseRejectsAndDisconnects(t *testing.T) {
	var nilEvents *AdminEvents
	nilEvents.Close()

	events := NewAdminEvents()
	ch, _, status := events.subscribe()
	if status != http.StatusOK {
		t.Fatalf("subscribe status = %d", status)
	}
	events.Close()
	if _, open := <-ch; open {
		t.Fatal("expected subscriber channel to be closed after Close")
	}
	rec := httptest.NewRecorder()
	events.stream(rec, httptest.NewRequest(http.MethodGet, "/api/admin/events", nil), "Ann")
	if rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("closed stream status=%d cache-control=%q, want 503 no-store", rec.Code, rec.Header().Get("Cache-Control"))
	}
}

func TestAdminEventsClosesOnSignOutAndExpiry(t *testing.T) {
	t.Run("sign-out", func(t *testing.T) {
		now := time.Now()
		svc := auth.NewWithProvider(auth.Config{
			Issuer: "https://id.example", PublicURL: "https://books.example",
			RoleClaim: auth.DefaultRoleClaim, AdminRole: "admin", BasicRole: "listener",
			AdminEmails: []string{"boss@example.com"},
			SessionKey:  []byte("0123456789abcdef0123456789abcdef"),
		}, stubIdP{auth.Claims{Subject: "boss@example.com", Email: "boss@example.com", Name: "Ann", EmailVerified: true}}, func() time.Time { return now })
		lib, err := library.NewStore(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		events := NewAdminEvents()
		h := New(hostingcfg.Config{}, nil, "test", Deps{Library: lib, Auth: svc, Events: events})
		srv := httptest.NewServer(h)
		defer srv.Close()
		cookie := signIn(t, h)

		streamCtx, cancelStream := context.WithCancel(context.Background())
		defer cancelStream()
		done := make(chan struct{})
		go func() {
			defer close(done)
			req, _ := http.NewRequestWithContext(streamCtx, http.MethodGet, srv.URL+"/api/admin/events", nil)
			req.AddCookie(cookie)
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				return
			}
			defer resp.Body.Close()
			buf := make([]byte, 128)
			for {
				if _, err := resp.Body.Read(buf); err != nil {
					return
				}
			}
		}()
		waitForSubs(t, events, 1)

		// Sign out must close the SSE stream promptly.
		logoutReq, _ := http.NewRequest(http.MethodPost, srv.URL+"/auth/logout", nil)
		logoutReq.AddCookie(cookie)
		logoutReq.Header.Set("Origin", "https://books.example")
		resp, err := http.DefaultClient.Do(logoutReq)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusNoContent {
			t.Fatalf("logout status = %d, want 204", resp.StatusCode)
		}

		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("stream did not close after sign-out")
		}
		waitForSubs(t, events, 0)
	})

	t.Run("expiry", func(t *testing.T) {
		events := NewAdminEvents()
		expired := atomic.Bool{}
		ctx := context.WithValue(context.Background(), sessionEndKey{}, sessionEnd{
			left: 25 * time.Millisecond,
			over: expired.Load,
		})
		done := make(chan struct{})
		go func() {
			defer close(done)
			events.stream(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/admin/events", nil).WithContext(ctx), "Ann")
		}()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("stream did not close on session expiry")
		}
	})
}

func TestAdminEventsStreamCapAndSlowSubscriber(t *testing.T) {
	events := NewAdminEvents()
	var cancels []func()
	for i := range adminStreamCap {
		_, cancel, status := events.subscribe()
		if status != http.StatusOK {
			t.Fatalf("subscribe #%d status = %d, want 200", i+1, status)
		}
		cancels = append(cancels, cancel)
	}
	// 33rd subscriber rejected with 429 via HTTP handler.
	rec := httptest.NewRecorder()
	events.stream(rec, httptest.NewRequest(http.MethodGet, "/api/admin/events", nil), "Ann")
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("status=%d cache-control=%q, want 429 no-store", rec.Code, rec.Header().Get("Cache-Control"))
	}
	// Cancelling one frees a slot.
	cancels[0]()
	slowCh, slowCancel, status := events.subscribe()
	if status != http.StatusOK {
		t.Fatalf("expected slot to open after cancel, got %d", status)
	}
	defer slowCancel()
	for _, c := range cancels[1:] {
		c()
	}

	fastCh, fastCancel, status := events.subscribe()
	if status != http.StatusOK {
		t.Fatalf("fast subscribe status = %d", status)
	}
	defer fastCancel()

	// Overflow slow subscriber without reading it, while draining fast subscriber.
	done := make(chan int, 1)
	go func() {
		count := 0
		for range adminStreamBuffer + 5 {
			msg, ok := <-fastCh
			if !ok {
				break
			}
			if msg.event == EventBooks {
				count++
			}
		}
		done <- count
	}()
	for i := range adminStreamBuffer + 5 {
		events.EmitInvalidation(EventBooks)
		if i == adminStreamBuffer/2 {
			time.Sleep(10 * time.Millisecond) // let fast reader drain so it never overflows
		}
	}
	if got := <-done; got != adminStreamBuffer+5 {
		t.Fatalf("fast subscriber got %d events, want %d", got, adminStreamBuffer+5)
	}
	// Slow subscriber channel must have been closed.
	for range adminStreamBuffer + 1 {
		if _, open := <-slowCh; !open {
			return
		}
	}
	t.Fatal("expected slow subscriber channel to be closed on overflow")
}

func TestAdminEventsPayloadsAndNilSafety(t *testing.T) {
	var nilEvents *AdminEvents
	nilEvents.EmitInvalidation(EventBooks)
	nilEvents.EmitMoves(nil)
	nilEvents.EmitFreeing(nil)
	nilEvents.StorageStateChanged()
	nilEvents.WakeFreeing()
	nilEvents.WatchFreeing(nil, nil, 0)

	events := NewAdminEvents()
	ch, cancel, status := events.subscribe()
	if status != http.StatusOK {
		t.Fatalf("subscribe status = %d", status)
	}
	defer cancel()

	events.EmitMoves(nil)
	msg := <-ch
	if msg.event != EventMoves || string(msg.data) != `{"moves":[]}` {
		t.Fatalf("moves nil = %s %s", msg.event, msg.data)
	}

	events.EmitFreeing(nil)
	msg = <-ch
	if msg.event != EventFreeing || string(msg.data) != `{"freeing":{}}` {
		t.Fatalf("freeing nil = %s %s", msg.event, msg.data)
	}

	events.EmitMoves([]audiomove.Move{{ID: 1, Book: "abc", State: audiomove.Copying, FilesDone: 2, FilesTotal: 5}})
	msg = <-ch
	var gotMoves struct{ Moves []audiomove.Move }
	if msg.event != EventMoves || json.Unmarshal(msg.data, &gotMoves) != nil || len(gotMoves.Moves) != 1 || gotMoves.Moves[0].FilesDone != 2 {
		t.Fatalf("moves = %s %s", msg.event, msg.data)
	}

	events.EmitFreeing(map[string]int64{"nas": 1024})
	msg = <-ch
	if msg.event != EventFreeing || string(msg.data) != `{"freeing":{"nas":1024}}` {
		t.Fatalf("freeing = %s %s", msg.event, msg.data)
	}

	events.EmitInvalidation(EventStudios)
	msg = <-ch
	if msg.event != EventStudios || string(msg.data) != `{}` {
		t.Fatalf("studios = %s %s", msg.event, msg.data)
	}
}

func TestAdminEventsWatchFreeing(t *testing.T) {
	events := NewAdminEvents()
	var mu sync.Mutex
	cur := map[string]int64{"nas": 500}
	source := func() map[string]int64 {
		mu.Lock()
		defer mu.Unlock()
		out := map[string]int64{}
		for k, v := range cur {
			out[k] = v
		}
		return out
	}

	done := make(chan struct{})
	watchDone := make(chan struct{})
	go func() {
		defer close(watchDone)
		events.WatchFreeing(done, source, 15*time.Millisecond)
	}()
	defer func() {
		close(done)
		<-watchDone
	}()

	ch, cancel, status := events.subscribe()
	if status != http.StatusOK {
		t.Fatalf("subscribe status = %d", status)
	}
	defer cancel()

	// Connecting wakes watcher and emits initial non-zero freeing.
	msg := <-ch
	if msg.event != EventFreeing || string(msg.data) != `{"freeing":{"nas":500}}` {
		t.Fatalf("initial = %s %s", msg.event, msg.data)
	}

	mu.Lock()
	cur = map[string]int64{"nas": 200}
	mu.Unlock()
	msg = <-ch
	if msg.event != EventFreeing || string(msg.data) != `{"freeing":{"nas":200}}` {
		t.Fatalf("decrease = %s %s", msg.event, msg.data)
	}

	mu.Lock()
	cur = map[string]int64{}
	mu.Unlock()
	msg = <-ch
	if msg.event != EventFreeing || string(msg.data) != `{"freeing":{}}` {
		t.Fatalf("cleared = %s %s", msg.event, msg.data)
	}
}

func TestAdminEventsDoesNotRetainStaleFreeingWithNoSubscribers(t *testing.T) {
	events := NewAdminEvents()
	// Emit non-zero freeing while 0 subscribers are connected.
	events.EmitFreeing(map[string]int64{"main": 50_000_000})
	if len(events.lastFreeing) != 0 {
		t.Fatalf("expected lastFreeing empty with 0 subs, got %v", events.lastFreeing)
	}

	done := make(chan struct{})
	watchDone := make(chan struct{})
	go func() {
		defer close(watchDone)
		events.WatchFreeing(done, func() map[string]int64 { return map[string]int64{} }, 15*time.Millisecond)
	}()
	defer func() {
		close(done)
		<-watchDone
	}()

	ch, cancel, status := events.subscribe()
	if status != http.StatusOK {
		t.Fatalf("subscribe status = %d", status)
	}
	select {
	case msg := <-ch:
		t.Fatalf("unexpected spurious freeing event on connect: %s %s", msg.event, msg.data)
	case <-time.After(40 * time.Millisecond):
	}

	// Emitting while subscribed stores lastFreeing, and cancelling the last subscriber clears it.
	events.EmitFreeing(map[string]int64{"main": 123})
	msg := <-ch
	if msg.event != EventFreeing || string(msg.data) != `{"freeing":{"main":123}}` {
		t.Fatalf("got %s %s", msg.event, msg.data)
	}
	cancel()
	events.mu.Lock()
	stale := events.lastFreeing
	events.mu.Unlock()
	if len(stale) != 0 {
		t.Fatalf("expected lastFreeing cleared when last sub disconnected, got %v", stale)
	}
}

func TestAdminEventsFreeingTotalOrderAndWiringHelpers(t *testing.T) {
	// Total order: EmitFreeing(non-zero) followed by immediate WatchFreeing({}) must never
	// deliver non-zero after {}.
	events := NewAdminEvents()
	done := make(chan struct{})
	watchDone := make(chan struct{})
	go func() {
		defer close(watchDone)
		events.WatchFreeing(done, func() map[string]int64 { return map[string]int64{} }, 5*time.Millisecond)
	}()
	defer func() {
		close(done)
		<-watchDone
	}()

	ch, cancel, status := events.subscribe()
	if status != http.StatusOK {
		t.Fatalf("subscribe status = %d", status)
	}
	defer cancel()

	for range 20 {
		events.EmitFreeing(map[string]int64{"main": 50_000})
		deadline := time.After(time.Second)
		sawZero := false
		for !sawZero {
			select {
			case msg := <-ch:
				if msg.event == EventFreeing && string(msg.data) == `{"freeing":{}}` {
					sawZero = true
				}
			case <-deadline:
				t.Fatal("timed out waiting for freeing {}")
			}
		}
		// Once {} has been delivered, no stale non-zero event may follow in the channel.
		select {
		case msg := <-ch:
			if msg.event == EventFreeing && string(msg.data) != `{"freeing":{}}` {
				t.Fatalf("out-of-order stale freeing event after {}: %s", msg.data)
			}
		default:
		}
	}

	// EmitMoves wakes WatchFreeing only when a move newly transitions to done.
	// Use a dedicated hub without a running WatchFreeing goroutine so wake assertions are deterministic.
	e2 := NewAdminEvents()
	ch2, cancel2, status := e2.subscribe()
	if status != http.StatusOK {
		t.Fatalf("subscribe status = %d", status)
	}
	defer cancel2()
	drainWake := func() bool {
		select {
		case <-e2.freeingWake:
			return true
		default:
			return false
		}
	}
	drainWake() // clear wake from subscribe()
	e2.EmitMoves([]audiomove.Move{{ID: 7, State: audiomove.Done}})
	if !drainWake() {
		t.Fatal("expected newly done move to wake freeing watcher")
	}
	// Repeating the same done move ID must not wake WatchFreeing again.
	e2.EmitMoves([]audiomove.Move{{ID: 7, State: audiomove.Done}})
	if drainWake() {
		t.Fatal("expected repeated done move not to wake freeing watcher")
	}
	// StorageStateChanged emits EventStorages and wakes WatchFreeing.
	e2.StorageStateChanged()
	if !drainWake() {
		t.Fatal("expected StorageStateChanged to wake freeing watcher")
	}
	foundStorages := false
	timeout := time.After(time.Second)
	for !foundStorages {
		select {
		case msg := <-ch2:
			if msg.event == EventStorages && string(msg.data) == "{}" {
				foundStorages = true
			}
		case <-timeout:
			t.Fatal("expected storages invalidation from StorageStateChanged")
		}
	}
}

func TestAdminEventsEmittedByRESTMutations(t *testing.T) {
	db, err := progress.Open(t.TempDir() + "/app.db")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tokens, err := pairing.NewStore(db.DB(), nil)
	if err != nil {
		t.Fatal(err)
	}
	lib, err := library.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	sa := &fakeStorageAdmin{
		status: storagesettings.Status{State: library.StateReady, HasMasterKey: true},
		addRec: storagesettings.Record{Name: "nas", Label: "NAS", Kind: "folder"},
		updRec: storagesettings.Record{Name: "nas", Label: "NAS 2", Kind: "folder"},
	}
	events := NewAdminEvents()
	h := New(hostingcfg.Config{DevNoAuth: true}, nil, "test", Deps{
		Library:      lib,
		StorageAdmin: sa,
		PublishToken: "secret-tok",
		Pairing:      &HostingPairing{Codes: pairing.NewCodes(nil), Tokens: tokens},
		Events:       events,
	})
	srv := httptest.NewServer(h)
	defer srv.Close()

	br, closeStream := openAdminSSE(t, srv, nil)
	defer closeStream()
	waitForSubs(t, events, 1)

	// 1. Pairing code create -> studios
	rec := call(t, h, http.MethodPost, "/api/admin/pairing-code", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("create code = %d %s", rec.Code, rec.Body)
	}
	var codeResp struct{ Code string }
	if err := json.Unmarshal(rec.Body.Bytes(), &codeResp); err != nil {
		t.Fatal(err)
	}
	if ev := readRawSSEEvent(t, br); ev.name != EventStudios || ev.data != "{}" {
		t.Fatalf("createCode event = %+v", ev)
	}

	// 2. Pairing code redeem -> studios
	rec = call(t, h, http.MethodPost, "/api/publish/v1/pair", `{"code":"`+codeResp.Code+`","name":"Desk"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("pair = %d %s", rec.Code, rec.Body)
	}
	if ev := readRawSSEEvent(t, br); ev.name != EventStudios || ev.data != "{}" {
		t.Fatalf("pair event = %+v", ev)
	}

	// 3. Studio revoke -> studios
	list, err := tokens.List(context.Background())
	if err != nil || len(list) != 1 {
		t.Fatalf("studios list = %+v %v", list, err)
	}
	rec = call(t, h, http.MethodDelete, "/api/admin/studios/"+list[0].ID, "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("revoke = %d %s", rec.Code, rec.Body)
	}
	if ev := readRawSSEEvent(t, br); ev.name != EventStudios || ev.data != "{}" {
		t.Fatalf("revoke event = %+v", ev)
	}

	// 3b. Studio self-revoke (DELETE /api/publish/v1/token) -> studios
	rec = call(t, h, http.MethodPost, "/api/admin/pairing-code", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("create code 2 = %d %s", rec.Code, rec.Body)
	}
	if ev := readRawSSEEvent(t, br); ev.name != EventStudios || ev.data != "{}" {
		t.Fatalf("createCode 2 event = %+v", ev)
	}
	codeResp = struct{ Code string }{}
	if err := json.Unmarshal(rec.Body.Bytes(), &codeResp); err != nil {
		t.Fatal(err)
	}
	rec = call(t, h, http.MethodPost, "/api/publish/v1/pair", `{"code":"`+codeResp.Code+`","name":"Self"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("pair 2 = %d %s", rec.Code, rec.Body)
	}
	var pairResp struct{ Token string }
	if err := json.Unmarshal(rec.Body.Bytes(), &pairResp); err != nil {
		t.Fatal(err)
	}
	if ev := readRawSSEEvent(t, br); ev.name != EventStudios || ev.data != "{}" {
		t.Fatalf("pair 2 event = %+v", ev)
	}
	rec = hcall(h, http.MethodDelete, "/api/publish/v1/token", pairResp.Token, nil, nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("self-revoke = %d %s", rec.Code, rec.Body)
	}
	if ev := readRawSSEEvent(t, br); ev.name != EventStudios || ev.data != "{}" {
		t.Fatalf("self-revoke event = %+v", ev)
	}

	// 3c. Pairing code cancelled after 5th wrong guess -> studios (once, not on guesses 1-4)
	rec = call(t, h, http.MethodPost, "/api/admin/pairing-code", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("create code 3 = %d %s", rec.Code, rec.Body)
	}
	if ev := readRawSSEEvent(t, br); ev.name != EventStudios || ev.data != "{}" {
		t.Fatalf("createCode 3 event = %+v", ev)
	}
	for i := range 4 {
		rec = call(t, h, http.MethodPost, "/api/publish/v1/pair", `{"code":"WRONG-000`+string(rune('1'+i))+`","name":"Bad"}`)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("wrong guess %d = %d", i+1, rec.Code)
		}
	}
	rec = call(t, h, http.MethodPost, "/api/publish/v1/pair", `{"code":"WRONG-0005","name":"Bad"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("wrong guess 5 = %d", rec.Code)
	}
	if ev := readRawSSEEvent(t, br); ev.name != EventStudios || ev.data != "{}" {
		t.Fatalf("cancelled code event = %+v", ev)
	}

	// 4. Storage add / update / remove -> storages
	rec = call(t, h, http.MethodPost, "/api/admin/storages", `{"name":"nas","label":"NAS","kind":"folder","fields":{"folder":"nas"}}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("storage add = %d %s", rec.Code, rec.Body)
	}
	if ev := readRawSSEEvent(t, br); ev.name != EventStorages || ev.data != "{}" {
		t.Fatalf("storage add event = %+v", ev)
	}
	rec = call(t, h, http.MethodPut, "/api/admin/storages/nas", `{"label":"NAS 2","fields":{"folder":"nas"}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("storage update = %d %s", rec.Code, rec.Body)
	}
	if ev := readRawSSEEvent(t, br); ev.name != EventStorages || ev.data != "{}" {
		t.Fatalf("storage update event = %+v", ev)
	}
	rec = call(t, h, http.MethodDelete, "/api/admin/storages/nas", "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("storage remove = %d %s", rec.Code, rec.Body)
	}
	if ev := readRawSSEEvent(t, br); ev.name != EventStorages || ev.data != "{}" {
		t.Fatalf("storage remove event = %+v", ev)
	}

	// 5. Book commit (publish) -> books; Studio unpublish -> books + freeing; Admin unpublish -> books + freeing
	const id = "0123456789ab"
	const chap = "111111111111"
	pubFiles := map[string][]byte{
		"chapters/" + chap + ".json":  []byte(`{"id":"` + chap + `","paragraphs":[]}`),
		"audio/" + chap + "-01.m4a":   []byte("0123456789"),
		"timing/" + chap + "-01.json": []byte(`{"part":1,"sentences":[]}`),
	}
	var pubList []library.File
	putAll := func() {
		t.Helper()
		for p, b := range pubFiles {
			if r := hcall(h, http.MethodPut, "/api/publish/v1/books/"+id+"/files/"+p, "secret-tok", b, map[string]string{"X-Content-SHA256": shaHex(b)}); r.Code != http.StatusNoContent {
				t.Fatalf("put %s = %d %s", p, r.Code, r.Body)
			}
		}
	}
	for p, b := range pubFiles {
		pubList = append(pubList, library.File{Path: p, Size: int64(len(b)), SHA256: shaHex(b)})
	}
	manifest := library.Manifest{
		ID: id, Title: "T", Author: "A", Language: "en", DurationSeconds: 10,
		Chapters: []library.ChapterRef{{
			ID: chap, Title: "One", DurationSeconds: 10,
			Parts: []library.PartRef{{Index: 1, Audio: "audio/" + chap + "-01.m4a", Timing: "timing/" + chap + "-01.json", DurationSeconds: 10}},
		}},
	}
	commitBytes, err := json.Marshal(library.CommitRequest{Manifest: manifest, Files: pubList})
	if err != nil {
		t.Fatal(err)
	}
	putAll()
	if rec = hcall(h, http.MethodPost, "/api/publish/v1/books/"+id+"/commit", "secret-tok", commitBytes, map[string]string{"Content-Type": "application/json"}); rec.Code != http.StatusOK {
		t.Fatalf("commit = %d %s", rec.Code, rec.Body)
	}
	if ev := readRawSSEEvent(t, br); ev.name != EventBooks || ev.data != "{}" {
		t.Fatalf("commit event = %+v", ev)
	}

	if rec = hcall(h, http.MethodDelete, "/api/publish/v1/books/"+id, "secret-tok", nil, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("studio delete = %d %s", rec.Code, rec.Body)
	}
	if ev := readRawSSEEvent(t, br); ev.name != EventBooks || ev.data != "{}" {
		t.Fatalf("studio delete books event = %+v", ev)
	}
	if ev := readRawSSEEvent(t, br); ev.name != EventFreeing || ev.data != `{"freeing":{}}` {
		t.Fatalf("studio delete freeing event = %+v", ev)
	}

	// Re-publish and unpublish via Admin route.
	putAll()
	if rec = hcall(h, http.MethodPost, "/api/publish/v1/books/"+id+"/commit", "secret-tok", commitBytes, map[string]string{"Content-Type": "application/json"}); rec.Code != http.StatusOK {
		t.Fatalf("re-commit = %d %s", rec.Code, rec.Body)
	}
	if ev := readRawSSEEvent(t, br); ev.name != EventBooks || ev.data != "{}" {
		t.Fatalf("re-commit event = %+v", ev)
	}
	if rec = call(t, h, http.MethodDelete, "/api/admin/books/"+id, ""); rec.Code != http.StatusNoContent {
		t.Fatalf("admin delete = %d %s", rec.Code, rec.Body)
	}
	if ev := readRawSSEEvent(t, br); ev.name != EventBooks || ev.data != "{}" {
		t.Fatalf("admin delete books event = %+v", ev)
	}
	if ev := readRawSSEEvent(t, br); ev.name != EventFreeing || ev.data != `{"freeing":{}}` {
		t.Fatalf("admin delete freeing event = %+v", ev)
	}
}
