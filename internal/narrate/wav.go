// Package narrate turns book chapters into narrated Parts: chunking, synthesis with a cache,
// Part planning, sentence timing and AAC encoding.
package narrate

import (
	"encoding/binary"
	"errors"
	"fmt"
	"time"
)

// PCM is 16-bit mono little-endian audio.
type PCM struct {
	Data       []byte
	SampleRate int
}

// Duration is the playing time of the audio.
func (p PCM) Duration() time.Duration {
	if p.SampleRate <= 0 {
		return 0
	}
	samples := len(p.Data) / 2
	return time.Duration(samples) * time.Second / time.Duration(p.SampleRate)
}

// ParseWAV extracts 16-bit mono PCM from a RIFF/WAVE file.
func ParseWAV(b []byte) (PCM, error) {
	if len(b) < 12 || string(b[0:4]) != "RIFF" || string(b[8:12]) != "WAVE" {
		return PCM{}, errors.New("not a WAV file")
	}
	var rate, channels, bits int
	pos := 12
	for pos+8 <= len(b) {
		id := string(b[pos : pos+4])
		size := int(binary.LittleEndian.Uint32(b[pos+4 : pos+8]))
		body := pos + 8
		switch id {
		case "fmt ":
			if size < 16 || body+16 > len(b) {
				return PCM{}, errors.New("truncated WAV fmt chunk")
			}
			if format := binary.LittleEndian.Uint16(b[body:]); format != 1 {
				return PCM{}, fmt.Errorf("unsupported WAV format %d (want PCM)", format)
			}
			channels = int(binary.LittleEndian.Uint16(b[body+2:]))
			rate = int(binary.LittleEndian.Uint32(b[body+4:]))
			bits = int(binary.LittleEndian.Uint16(b[body+14:]))
		case "data":
			if rate == 0 {
				return PCM{}, errors.New("WAV data before fmt chunk")
			}
			if channels != 1 || bits != 16 {
				return PCM{}, fmt.Errorf("unsupported WAV layout: %d channels, %d bits (want mono 16-bit)", channels, bits)
			}
			end := body + size
			if end > len(b) || size < 0 { // streaming writers may declare a bogus size
				end = len(b)
			}
			end -= (end - body) % 2
			return PCM{Data: b[body:end], SampleRate: rate}, nil
		}
		next := body + size + size%2
		if next <= pos || next > len(b) {
			break
		}
		pos = next
	}
	return PCM{}, errors.New("WAV has no data chunk")
}

// Silence returns zeroed PCM of the given length.
func Silence(rate int, d time.Duration) []byte {
	samples := int(int64(d) * int64(rate) / int64(time.Second))
	return make([]byte, samples*2)
}
