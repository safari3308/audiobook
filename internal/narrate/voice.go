package narrate

import (
	"slices"
	"strings"

	"github.com/safari3308/audiobook/internal/book"
)

// vieneuPrefix is the engine part that Vocadock put in front of the ids of its VieNeu voices: the voice listed
// as "Hải Đăng" before is "vieneu:Hải Đăng" now. No other voice was renamed.
const vieneuPrefix = "vieneu:"

// voiceSpellings lists what records and cached passages may call the voice: its id first, then the bare name it
// had before the rename. Only the Audiobook TTS API (the one with an empty CacheScope) was renamed; codes of
// another API are the author's own, and "vieneu:x" there need not be "x".
func (m *Manager) voiceSpellings(voice string) []string {
	bare, ok := strings.CutPrefix(voice, vieneuPrefix)
	if !ok || bare == "" || strings.Contains(bare, ":") || m.synth.CacheScope() != "" {
		return []string{voice}
	}
	return []string{voice, bare}
}

// SameVoice reports whether audio recorded with the voice recorded was made with the voice voice.
func (m *Manager) SameVoice(recorded, voice string) bool {
	return slices.Contains(m.voiceSpellings(voice), recorded)
}

// stateOf is StateOf, with a renamed voice taken as the same one.
func (m *Manager) stateOf(r *Record, voice string, speed float64, paragraphs []book.Paragraph) string {
	if r != nil && m.SameVoice(r.Voice, voice) {
		voice = r.Voice
	}
	return StateOf(r, voice, speed, paragraphs)
}
