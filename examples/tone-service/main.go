// Command tone-service is the smallest TTS Service that speaks the Audiobook TTS API (docs/tts-api.md): it
// answers with a tone instead of speech. It uses only the standard library, so copy it and replace synthesize
// with your engine.
//
//	go run ./examples/tone-service                      # listens on 127.0.0.1:8000, no token
//	TTS_TOKEN=secret go run ./examples/tone-service -addr 127.0.0.1:8001
package main

import (
	"crypto/subtle"
	"encoding/binary"
	"encoding/json"
	"flag"
	"log"
	"math"
	"net/http"
	"os"
	"strings"
	"time"
	"unicode/utf8"
)

const sampleRate = 24000

type voice struct {
	ID          string   `json:"id"`
	DisplayName string   `json:"display_name"`
	Languages   []string `json:"languages"`
	pitch       float64
}

var voices = []voice{
	{ID: "low", DisplayName: "Low tone", Languages: []string{"vi", "en"}, pitch: 220},
	{ID: "high", DisplayName: "High tone", Languages: []string{"vi", "en"}, pitch: 440},
}

func main() {
	addr := flag.String("addr", "127.0.0.1:8000", "listen address")
	flag.Parse()
	srv := &http.Server{Addr: *addr, Handler: handler(os.Getenv("TTS_TOKEN")), ReadHeaderTimeout: 10 * time.Second}
	log.Printf("tone service on http://%s", *addr)
	log.Fatal(srv.ListenAndServe())
}

// handler serves the API. With a token, speech is synthesized only for a request that sends it.
func handler(token string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		reply(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /v1/info", func(w http.ResponseWriter, _ *http.Request) {
		reply(w, http.StatusOK, map[string]string{"engine": "tone-service", "model": "sine"})
	})
	mux.HandleFunc("GET /v1/voices", func(w http.ResponseWriter, _ *http.Request) {
		reply(w, http.StatusOK, map[string]any{"voices": voices, "default_voices": map[string]string{"vi": "low", "en": "low"}})
	})
	mux.HandleFunc("POST /v1/audio/speech", func(w http.ResponseWriter, r *http.Request) {
		if token != "" && subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+token)) != 1 {
			fail(w, http.StatusUnauthorized, "invalid or missing token")
			return
		}
		in := struct {
			Text  string  `json:"text"`
			Lang  string  `json:"lang"`
			Voice string  `json:"voice"`
			Speed float64 `json:"speed"`
		}{Speed: 1} // fields that are not known are ignored
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil {
			fail(w, http.StatusBadRequest, "the body must be a JSON object")
			return
		}
		if strings.TrimSpace(in.Text) == "" {
			fail(w, http.StatusBadRequest, "text is required") // and nothing is synthesized
			return
		}
		pitch := voices[0].pitch
		found := in.Voice == ""
		for _, v := range voices {
			if v.ID == in.Voice {
				pitch, found = v.pitch, true
			}
		}
		if !found || in.Speed < 0.25 || in.Speed > 4 {
			fail(w, http.StatusBadRequest, "unknown voice, or speed out of range")
			return
		}
		w.Header().Set("Content-Type", "audio/wav")
		_, _ = w.Write(synthesize(in.Text, pitch, in.Speed))
	})
	return mux
}

// synthesize returns a mono 16-bit PCM WAV: a tone of 70 ms per character of text. Replace it with your engine.
func synthesize(text string, pitch, speed float64) []byte {
	samples := int(float64(utf8.RuneCountInString(text)) * 0.07 / speed * sampleRate)
	b := make([]byte, 44+samples*2)
	le := binary.LittleEndian
	copy(b, "RIFF")
	le.PutUint32(b[4:], uint32(36+samples*2))
	copy(b[8:], "WAVEfmt ")
	le.PutUint32(b[16:], 16)
	le.PutUint16(b[20:], 1) // PCM
	le.PutUint16(b[22:], 1) // mono
	le.PutUint32(b[24:], sampleRate)
	le.PutUint32(b[28:], sampleRate*2)
	le.PutUint16(b[32:], 2)
	le.PutUint16(b[34:], 16) // bits per sample
	copy(b[36:], "data")
	le.PutUint32(b[40:], uint32(samples*2))
	for i := range samples {
		v := int16(3000 * math.Sin(2*math.Pi*pitch*float64(i)/sampleRate))
		le.PutUint16(b[44+i*2:], uint16(v))
	}
	return b
}

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, status int, message string) {
	reply(w, status, map[string]string{"detail": message})
}
