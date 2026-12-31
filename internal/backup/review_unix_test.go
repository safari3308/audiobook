//go:build unix

package backup

import (
	"context"
	"errors"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// A pipe in place of studio.db would never end when read.
func TestAPipeInPlaceOfStudioDBIsNotRead(t *testing.T) {
	data := t.TempDir()
	must(t, syscall.Mkfifo(filepath.Join(data, dbName), 0o600))
	limited, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err := Write(limited, Options{DataDir: data, File: filepath.Join(t.TempDir(), "b.zip"), Now: now})
	if !errors.Is(err, errLink) {
		t.Errorf("err = %v, want errLink", err)
	}
}
