// Package wav reads the mono 16-bit PCM WAV that a TTS Service answers with.
package wav

import (
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// PCM is raw mono signed 16-bit little-endian audio.
type PCM struct {
	Data       []byte
	SampleRate int
}

// Duration is the playing time of the audio.
func (p PCM) Duration() time.Duration {
	if p.SampleRate <= 0 {
		return 0
	}
	return time.Duration(int64(len(p.Data)/2) * int64(time.Second) / int64(p.SampleRate))
}

// Parse reads a mono 16-bit PCM WAV. The length of the data in the header is not trusted: a server that
// streams writes a placeholder there (0xFFFFFFFF, or nothing), and then the audio runs to the end.
func Parse(b []byte) (PCM, error) {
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
			if size <= 0 || end > len(b) {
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

// Explain reads an answer that should be a mono 16-bit PCM WAV. The error says what came instead, without
// repeating any of it.
func Explain(b []byte, contentType string) (PCM, error) {
	const need = "; a mono 16-bit PCM WAV is needed"
	if len(b) == 0 {
		return PCM{}, errors.New("the answer is empty" + need)
	}
	p, err := Parse(b)
	switch {
	case err == nil && len(p.Data) == 0:
		return PCM{}, errors.New("the WAV holds no audio" + need)
	case err == nil:
		return p, nil
	case len(b) >= 12 && string(b[0:4]) == "RIFF" && string(b[8:12]) == "WAVE":
		return PCM{}, errors.New(describe(err) + need)
	}
	return PCM{}, errors.New("the answer is " + guess(b, contentType) + need)
}

// describe turns the words of Parse into a sentence about what came.
func describe(err error) string {
	s := err.Error()
	switch {
	case strings.HasPrefix(s, "unsupported WAV format 3 "):
		return "the answer is a WAV with float samples"
	case strings.HasPrefix(s, "unsupported WAV format "):
		return "the answer is a WAV that is not plain PCM"
	case strings.HasPrefix(s, "unsupported WAV layout: "):
		layout, _, _ := strings.Cut(strings.TrimPrefix(s, "unsupported WAV layout: "), " (")
		return "the answer is a WAV with " + layout
	}
	return "the answer is a damaged WAV"
}

func guess(b []byte, contentType string) string {
	trimmed := strings.ToLower(strings.TrimSpace(string(b[:min(len(b), 64)])))
	switch {
	case strings.HasPrefix(trimmed, "<") || strings.HasPrefix(contentType, "text/html"):
		return "HTML"
	case strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "["):
		return "JSON"
	case strings.HasPrefix(string(b), "ID3") || len(b) > 1 && b[0] == 0xFF && b[1]&0xE0 == 0xE0 || strings.HasPrefix(contentType, "audio/mpeg"):
		return "MP3 audio"
	case strings.HasPrefix(string(b), "OggS"):
		return "Ogg audio"
	case strings.HasPrefix(string(b), "fLaC"):
		return "FLAC audio"
	}
	return "not a WAV file"
}

// minMsPerChar is the shortest believable speech rate (about 66 characters per second); anything shorter means
// the service returned a truncated or empty file.
const minMsPerChar = 15

// CheckSpeech refuses audio that cannot hold the text.
func CheckSpeech(p PCM, text string) error {
	if len(p.Data) == 0 {
		return errors.New("the TTS service returned empty audio")
	}
	chars := utf8.RuneCountInString(text)
	if p.Duration() < time.Duration(chars*minMsPerChar)*time.Millisecond {
		return fmt.Errorf("the TTS service returned audio that is too short (%v for %d characters)", p.Duration().Round(time.Millisecond), chars)
	}
	return nil
}
