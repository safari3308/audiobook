package narrate

import (
	"testing"

	"github.com/safari3308/audiobook/internal/tts"
)

// The key of a cached passage of the Audiobook TTS API is pinned: a narrated Book is narrated again from its
// cache after an update.
func TestCacheKeyIsUnchanged(t *testing.T) {
	// sha256 of "Hải Đăng\x00vi\x001.000\x00Xin chào.", the key of Studio before there were two APIs.
	const want = "b0b078f16a3ef2fc9052f7587b19c68ce24127d6092b69b11fc5f60d831bb66a"
	if got := chunkKey("Xin chào.", "vi", "Hải Đăng", 1); got != want {
		t.Fatalf("key = %s", got)
	}
	if scopedKey("", "Xin chào.", "vi", "Hải Đăng", 1) != want || scopedKey("x", "Xin chào.", "vi", "Hải Đăng", 1) == want {
		t.Fatal("only a scope changes the key")
	}
}

type scopedSynth struct {
	fakeSynth
	scope string
}

func (s *scopedSynth) CacheScope() string { return s.scope }

// Narrating again reuses the cache of the same service and never that of another with the same voice code.
func TestServicesDoNotShareCachedAudio(t *testing.T) {
	store, m := newBook(t)
	ids := []string{m.Chapters[0].ID}
	narrateWith := func(synth Synth) {
		t.Helper()
		mgr := NewManager(store, synth, &fakeEncoder{})
		if err := mgr.Start(m.ID, ids); err != nil {
			t.Fatal(err)
		}
		mgr.Wait()
		if job := mgr.Job(m.ID); job.State != JobDone {
			t.Fatalf("%+v", job)
		}
	}
	calls := func(s *scopedSynth) int { return int(s.calls.Load()) }

	first := &scopedSynth{}
	narrateWith(first)
	again := &scopedSynth{}
	narrateWith(again)
	if calls(first) == 0 || calls(again) != 0 {
		t.Fatalf("the same service: %d then %d requests", calls(first), calls(again))
	}
	a := tts.NewOpenAI("http://127.0.0.1:1", "", "m", nil).CacheScope()
	b := tts.NewOpenAI("http://127.0.0.1:2", "", "m", nil).CacheScope()
	for _, scope := range []string{a, b} {
		other := &scopedSynth{scope: scope}
		narrateWith(other)
		if calls(other) != calls(first) {
			t.Fatalf("scope %q reused cached audio: %d requests", scope, calls(other))
		}
	}
}
