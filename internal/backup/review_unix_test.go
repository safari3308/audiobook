//go:build unix

package backup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// A pipe in place of book.json would never end when read.
func TestAPipeInPlaceOfBookJSONIsNotRead(t *testing.T) {
	a := newComputer(t)
	a.add("Whole")
	id := a.add("Pipe")
	must(t, os.Remove(a.path(id, "book.json")))
	must(t, syscall.Mkfifo(a.path(id, "book.json"), 0o600))
	limited, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err := Write(limited, Options{DataDir: a.data, File: filepath.Join(t.TempDir(), "b.zip"), Now: now})
	if !errors.Is(err, errLink) {
		t.Error(err)
	}
}
