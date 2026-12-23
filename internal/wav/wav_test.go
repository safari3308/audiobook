package wav

import (
	"encoding/binary"
	"strings"
	"testing"
	"time"
)

func file(rate, format, size int, data []byte) []byte {
	b := make([]byte, 44, 44+len(data))
	le := binary.LittleEndian
	copy(b, "RIFF")
	copy(b[8:], "WAVEfmt ")
	le.PutUint32(b[16:], 16)
	le.PutUint16(b[20:], uint16(format))
	le.PutUint16(b[22:], 1)
	le.PutUint32(b[24:], uint32(rate))
	le.PutUint16(b[34:], 16)
	copy(b[36:], "data")
	le.PutUint32(b[40:], uint32(size))
	return append(b, data...)
}

func TestParseAndExplain(t *testing.T) {
	// A streaming server writes a placeholder, or nothing, where the length belongs.
	for _, size := range []int{0, 0xFFFFFFFF, 4800} {
		p, err := Explain(file(24000, 1, size, make([]byte, 4800)), "audio/wav")
		if err != nil || p.SampleRate != 24000 || p.Duration() != 100*time.Millisecond {
			t.Errorf("%d: %v %v", size, p.Duration(), err)
		}
	}
	if (PCM{}).Duration() != 0 {
		t.Error("no rate, no duration")
	}
	for want, b := range map[string][]byte{
		"float":         file(24000, 3, 2, []byte{0, 0}),
		"not plain PCM": file(24000, 6, 2, []byte{0, 0}),
		"HTML":          []byte("<html>"),
		"JSON":          []byte("{}"),
		"MP3":           []byte("ID3"),
		"empty":         nil,
	} {
		if _, err := Explain(b, ""); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
}

func TestCheckSpeech(t *testing.T) {
	second := PCM{Data: make([]byte, 48000), SampleRate: 24000}
	if err := CheckSpeech(second, strings.Repeat("ă", 66)); err != nil {
		t.Error(err)
	}
	for want, c := range map[string]struct {
		pcm  PCM
		text string
	}{"empty": {PCM{SampleRate: 24000}, "a"}, "too short": {second, strings.Repeat("a", 67)}} {
		if err := CheckSpeech(c.pcm, c.text); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
}
