package narrate

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// Encoder turns PCM into an m4a file at dst (written atomically).
type Encoder interface {
	Encode(ctx context.Context, pcm PCM, dst string) error
}

// FFmpeg encodes AAC-LC mono at 48 kbps (ADR-0003).
type FFmpeg struct {
	// Path is the ffmpeg binary; empty means "ffmpeg" on PATH.
	Path string
}

func (f FFmpeg) bin() string {
	if f.Path != "" {
		return f.Path
	}
	return "ffmpeg"
}

// Available reports whether the ffmpeg binary can be found.
func (f FFmpeg) Available() bool {
	_, err := exec.LookPath(f.bin())
	return err == nil
}

// Encode implements Encoder.
func (f FFmpeg) Encode(ctx context.Context, pcm PCM, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	tmp := dst + ".tmp.m4a"
	defer os.Remove(tmp)
	cmd := exec.CommandContext(ctx, f.bin(), "-y", "-loglevel", "error",
		"-f", "s16le", "-ar", strconv.Itoa(pcm.SampleRate), "-ac", "1", "-i", "pipe:0",
		"-c:a", "aac", "-b:a", "48k", "-movflags", "+faststart", tmp)
	cmd.Stdin = bytes.NewReader(pcm.Data)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
			return errors.New("ffmpeg not found on PATH")
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("ffmpeg failed: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return os.Rename(tmp, dst)
}
