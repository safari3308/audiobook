// Package narrate turns book chapters into narrated Parts: chunking, synthesis with a cache,
// Part planning, sentence timing and AAC encoding.
package narrate

import (
	"time"

	"github.com/safari3308/audiobook/internal/wav"
)

// PCM is 16-bit mono little-endian audio.
type PCM = wav.PCM

// ParseWAV extracts 16-bit mono PCM from a RIFF/WAVE file.
func ParseWAV(b []byte) (PCM, error) { return wav.Parse(b) }

// Silence returns zeroed PCM of the given length.
func Silence(rate int, d time.Duration) []byte {
	samples := int(int64(d) * int64(rate) / int64(time.Second))
	return make([]byte, samples*2)
}
