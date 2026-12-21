package book

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
)

func jpegBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for x := 0; x < w; x++ {
		img.Set(x, 0, color.RGBA{200, 100, 50, 255})
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 80}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestSetCoverReplacesImportedCover(t *testing.T) {
	s := newStore(t)
	m := mustCreate(t, s) // sample() imports a .png cover
	if m.Cover != "cover.png" {
		t.Fatalf("cover = %q", m.Cover)
	}
	data := jpegBytes(t, 60, 90)
	if err := s.SetCover(m.ID, data); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Get(m.ID)
	if got.Cover != "cover.jpg" {
		t.Fatalf("cover = %q", got.Cover)
	}
	p, err := s.CoverPath(m.ID)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); !bytes.Equal(b, data) {
		t.Fatal("stored bytes differ")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(p), "cover.png")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("old cover must be removed: %v", err)
	}
	// Replacing a .jpg cover keeps the name and leaves no temp file.
	if err := s.SetCover(m.ID, jpegBytes(t, 30, 45)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p + ".tmp"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("temp file left: %v", err)
	}
}

func TestSetCoverRejectsBadInput(t *testing.T) {
	s := newStore(t)
	m := mustCreate(t, s)
	big := bytes.Repeat([]byte{0xff}, MaxCoverBytes+1)
	for name, data := range map[string][]byte{
		"empty": nil, "not jpeg": []byte("png"), "too big": big, "too wide": jpegBytes(t, MaxCoverWidth+1, 10), "too tall": jpegBytes(t, 10, MaxCoverHeight+1),
	} {
		if err := s.SetCover(m.ID, data); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := s.SetCover("aaaaaaaaaaaa", jpegBytes(t, 10, 10)); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown book: %v", err)
	}
	if got, _ := s.Get(m.ID); got.Cover != "cover.png" {
		t.Fatalf("a rejected cover must not change the book: %q", got.Cover)
	}
}

func TestRemoveCover(t *testing.T) {
	s := newStore(t)
	m := mustCreate(t, s)
	p, _ := s.CoverPath(m.ID)
	if err := s.RemoveCover(m.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CoverPath(m.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cover path = %v", err)
	}
	if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("file left: %v", err)
	}
	if err := s.RemoveCover(m.ID); err != nil {
		t.Fatalf("second remove: %v", err)
	}
	if err := s.RemoveCover("aaaaaaaaaaaa"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown book: %v", err)
	}
}

func TestSetCoverChecksHeaderBeforeDecoding(t *testing.T) {
	s := newStore(t)
	m := mustCreate(t, s)
	data := jpegBytes(t, 16, 16)
	// Patch the SOF0 header to claim 32767x32767: a full decode would allocate about 1 GB.
	i := bytes.Index(data, []byte{0xff, 0xc0})
	if i < 0 {
		t.Fatal("no SOF0 marker")
	}
	data[i+5], data[i+6], data[i+7], data[i+8] = 0x7f, 0xff, 0x7f, 0xff
	if err := s.SetCover(m.ID, data); !errors.Is(err, ErrInvalid) {
		t.Fatalf("oversized header = %v", err)
	}
	// A valid header over truncated data is still refused.
	good := jpegBytes(t, 60, 90)
	if err := s.SetCover(m.ID, good[:len(good)/2]); !errors.Is(err, ErrInvalid) {
		t.Fatalf("truncated = %v", err)
	}
}
