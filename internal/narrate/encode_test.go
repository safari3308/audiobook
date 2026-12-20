package narrate

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFFmpegEncodesM4A(t *testing.T) {
	f := FFmpeg{}
	if !f.Available() {
		t.Skip("ffmpeg not installed")
	}
	dst := filepath.Join(t.TempDir(), "sub", "a.m4a")
	pcm := PCM{Data: Silence(24000, 2*time.Second), SampleRate: 24000}
	if err := f.Encode(context.Background(), pcm, dst); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(dst)
	if err != nil || len(b) < 100 || string(b[4:8]) != "ftyp" {
		t.Fatalf("not an mp4 container: %d bytes, %v", len(b), err)
	}
	if _, err := os.Stat(dst + ".tmp.m4a"); !os.IsNotExist(err) {
		t.Fatal("temp file must be gone")
	}
}

func TestFFmpegMissingAndFailing(t *testing.T) {
	missing := FFmpeg{Path: filepath.Join(t.TempDir(), "nope")}
	if missing.Available() {
		t.Fatal("must not be available")
	}
	err := missing.Encode(context.Background(), PCM{Data: []byte{0, 0}, SampleRate: 8000}, filepath.Join(t.TempDir(), "a.m4a"))
	if err == nil || !strings.Contains(err.Error(), "ffmpeg not found") {
		t.Fatalf("err = %v", err)
	}

	script := filepath.Join(t.TempDir(), "ffmpeg")
	_ = os.WriteFile(script, []byte("#!/bin/sh\necho boom >&2\nexit 3\n"), 0o700)
	err = FFmpeg{Path: script}.Encode(context.Background(), PCM{Data: []byte{0, 0}, SampleRate: 8000}, filepath.Join(t.TempDir(), "a.m4a"))
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("err = %v", err)
	}

	sleeper := filepath.Join(t.TempDir(), "ffmpeg")
	_ = os.WriteFile(sleeper, []byte("#!/bin/sh\nsleep 5\n"), 0o700)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if err := (FFmpeg{Path: sleeper}).Encode(ctx, PCM{Data: []byte{0, 0}, SampleRate: 8000}, filepath.Join(t.TempDir(), "a.m4a")); err == nil {
		t.Fatal("want cancellation error")
	}
	if (FFmpeg{}).bin() != "ffmpeg" {
		t.Fatal("default binary")
	}
}
